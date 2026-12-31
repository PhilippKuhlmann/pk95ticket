// Package outbox sends mails to customers. Nothing here runs by itself: every mail is one that a
// person has just sent.
package outbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-message/mail"
)

const (
	dialTimeout = 15 * time.Second
	sendTimeout = 60 * time.Second
)

// Account is the server that sends.
type Account struct {
	Host     string
	Port     int
	Security string // tls, starttls, or none to this machine
	User     string
	Password string
}

// Message is a mail in plain text.
type Message struct {
	FromName string
	From     string
	To       string
	Cc       []string // everybody sees them
	ReplyTo  string   // where answers go, if not to the sender
	Subject  string
	Text     string
	Thread   []string // message ids it answers to, oldest first
	Files    []File
}

// File goes along with a mail.
type File struct {
	Name string
	Mime string
	Data []byte
}

// Error is a failure with a German text for people.
type Error struct {
	Text string
	Err  error
}

func (e *Error) Error() string { return e.Text }
func (e *Error) Unwrap() error { return e.Err }

func connect(ctx context.Context, a Account) (*smtp.Client, error) {
	addr := net.JoinHostPort(a.Host, strconv.Itoa(a.Port))
	conf := &tls.Config{ServerName: a.Host, MinVersion: tls.VersionTLS12}
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, &Error{"Der Mailserver " + addr + " ist nicht erreichbar.", err}
	}
	_ = conn.SetDeadline(time.Now().Add(sendTimeout))
	if a.Security == "tls" {
		secured := tls.Client(conn, conf)
		if err := secured.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, &Error{"Die verschlüsselte Verbindung zum Mailserver kam nicht zustande. Stimmen Port und Zertifikat?", err}
		}
		conn = secured
	}
	c, err := smtp.NewClient(conn, a.Host)
	if err != nil {
		conn.Close()
		return nil, &Error{"Der Mailserver antwortet nicht wie ein SMTP-Server. Stimmt der Port?", err}
	}
	if a.Security == "starttls" {
		if err := c.StartTLS(conf); err != nil {
			c.Close()
			return nil, &Error{"Der Mailserver nimmt STARTTLS nicht an.", err}
		}
	}
	if err := c.Auth(smtp.PlainAuth("", a.User, a.Password, a.Host)); err != nil {
		c.Close()
		return nil, &Error{"Der Mailserver lehnt Benutzername oder Passwort ab.", err}
	}
	return c, nil
}

// Check signs in without sending anything.
func Check(ctx context.Context, a Account) error {
	c, err := connect(ctx, a)
	if err != nil {
		return err
	}
	return c.Quit()
}

// Send sends a mail and returns its message id. After an error it was not accepted.
func Send(ctx context.Context, a Account, m Message) (string, error) {
	id, raw, err := Build(m, time.Now())
	if err != nil {
		return "", err
	}
	c, err := connect(ctx, a)
	if err != nil {
		return "", err
	}
	defer c.Close()
	if err := c.Mail(m.From); err != nil {
		return "", &Error{"Der Mailserver nimmt den Absender " + m.From + " nicht an.", err}
	}
	for _, to := range append([]string{m.To}, m.Cc...) { // one that is refused, and nobody gets it
		if err := c.Rcpt(to); err != nil {
			return "", &Error{"Der Mailserver nimmt den Empfänger " + to + " nicht an.", err}
		}
	}
	w, err := c.Data()
	if err == nil {
		_, err = w.Write(raw)
		err = errors.Join(err, w.Close())
	}
	if err != nil {
		return "", &Error{"Der Mailserver hat die E-Mail nicht angenommen.", err}
	}
	_ = c.Quit() // accepted already
	return id, nil
}

func Build(m Message, now time.Time) (string, []byte, error) {
	_, domain, ok := strings.Cut(m.From, "@")
	if !ok {
		return "", nil, &Error{"Die Absenderadresse ist ungültig.", nil}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b) + "@" + domain
	var h mail.Header
	h.SetDate(now)
	h.SetAddressList("From", []*mail.Address{{Name: m.FromName, Address: m.From}})
	h.SetAddressList("To", []*mail.Address{{Address: m.To}})
	if len(m.Cc) > 0 {
		var cc []*mail.Address
		for _, to := range m.Cc {
			cc = append(cc, &mail.Address{Address: to})
		}
		h.SetAddressList("Cc", cc)
	}
	if m.ReplyTo != "" && !strings.EqualFold(m.ReplyTo, m.From) {
		h.SetAddressList("Reply-To", []*mail.Address{{Address: m.ReplyTo}})
	}
	h.SetSubject(strings.Join(strings.Fields(m.Subject), " "))
	h.SetMessageID(id)
	if n := len(m.Thread); n > 0 {
		h.SetMsgIDList("In-Reply-To", m.Thread[n-1:])
		h.SetMsgIDList("References", m.Thread)
	}
	text := strings.ReplaceAll(strings.ReplaceAll(m.Text, "\r\n", "\n"), "\n", "\r\n") + "\r\n"
	var out bytes.Buffer
	if len(m.Files) == 0 {
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("Content-Transfer-Encoding", "quoted-printable")
		w, err := mail.CreateSingleInlineWriter(&out, h)
		if err != nil {
			return "", nil, err
		}
		if _, err := io.WriteString(w, text); err != nil {
			return "", nil, err
		}
		err = w.Close()
		return id, out.Bytes(), err
	}
	w, err := mail.CreateWriter(&out, h)
	if err != nil {
		return "", nil, err
	}
	var th mail.InlineHeader
	th.Set("Content-Type", "text/plain; charset=utf-8")
	th.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := w.CreateSingleInline(th)
	if err == nil {
		_, err = io.WriteString(part, text)
		err = errors.Join(err, part.Close())
	}
	for _, f := range m.Files {
		if err != nil {
			break
		}
		var fh mail.AttachmentHeader
		fh.Set("Content-Type", f.Mime)
		fh.Set("Content-Transfer-Encoding", "base64")
		fh.SetFilename(f.Name)
		if part, err = w.CreateAttachment(fh); err == nil {
			_, err = part.Write(f.Data)
			err = errors.Join(err, part.Close())
		}
	}
	err = errors.Join(err, w.Close()) // before the bytes are read
	return id, out.Bytes(), err
}
