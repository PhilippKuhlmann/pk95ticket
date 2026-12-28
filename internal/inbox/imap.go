package inbox

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"

	"pk95ticket/internal/store"
)

const (
	dialTimeout = 20 * time.Second
	cmdTimeout  = 90 * time.Second
	maxMail     = 40 << 20 // larger mails come in with their head only
	maxPerFetch = 100
)

// Account is the mailbox to read.
type Account struct {
	Host     string
	Port     int
	Security string
	User     string
	Password string
	Folder   string
	MarkSeen bool
}

func (a Account) key() string { return fmt.Sprintf("%s|%s|%s", a.Host, a.User, a.Folder) }

// userError is an error with a German text for people.
type userError struct {
	text string
	err  error
}

func (e *userError) Error() string { return e.text }
func (e *userError) Unwrap() error { return e.err }

func connect(ctx context.Context, a Account) (*client.Client, error) {
	d := &net.Dialer{Timeout: dialTimeout}
	addr := net.JoinHostPort(a.Host, strconv.Itoa(a.Port))
	conf := &tls.Config{ServerName: a.Host, MinVersion: tls.VersionTLS12}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, &userError{"Der Mailserver " + addr + " ist nicht erreichbar.", err}
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// a server that accepts and then says nothing must not hold up everything
	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	if a.Security == "tls" {
		secured := tls.Client(conn, conf)
		if err := secured.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, &userError{"Die verschlüsselte Verbindung zum Mailserver kam nicht zustande. Stimmen Port und Zertifikat?", err}
		}
		conn = secured
	}
	c, err := client.New(conn)
	if err != nil {
		conn.Close()
		return nil, &userError{"Der Mailserver antwortet nicht wie ein IMAP-Server. Stimmt der Port?", err}
	}
	c.ErrorLog = quiet{}
	c.Timeout = cmdTimeout
	_ = conn.SetDeadline(time.Time{})
	if a.Security == "starttls" {
		if err := c.StartTLS(conf); err != nil {
			_ = c.Terminate()
			return nil, &userError{"Der Mailserver nimmt STARTTLS nicht an.", err}
		}
	}
	if err := c.Login(a.User, a.Password); err != nil {
		_ = c.Terminate()
		return nil, &userError{"Der Mailserver lehnt Benutzername oder Passwort ab.", err}
	}
	return c, nil
}

type quiet struct{}

func (quiet) Printf(string, ...any) {}
func (quiet) Println(...any)        {}

func open(c *client.Client, a Account, readOnly bool) (*imap.MailboxStatus, error) {
	box, err := c.Select(a.Folder, readOnly)
	if err != nil {
		return nil, &userError{"Den Ordner „" + a.Folder + "“ gibt es im Postfach nicht.", err}
	}
	return box, nil
}

// Check signs in and opens the folder; it returns the number of messages in it.
func Check(ctx context.Context, a Account) (uint32, error) {
	c, err := connect(ctx, a)
	if err != nil {
		return 0, err
	}
	defer c.Logout() //nolint:errcheck // nothing depends on the goodbye
	box, err := open(c, a, true)
	if err != nil {
		return 0, err
	}
	return box.Messages, nil
}

// fetch hands over every message after the cursor. The first visit to a mailbox only notes where
// it ends: old mails do not become tickets.
func fetch(ctx context.Context, a Account, cur store.Cursor, now time.Time, save func(raw []byte, received time.Time, cur store.Cursor) error) (store.Cursor, error) {
	c, err := connect(ctx, a)
	if err != nil {
		return cur, err
	}
	defer c.Logout() //nolint:errcheck // nothing depends on the goodbye
	stop := context.AfterFunc(ctx, func() { _ = c.Terminate() })
	defer stop()
	box, err := open(c, a, !a.MarkSeen)
	if err != nil {
		return cur, err
	}

	criteria := imap.NewSearchCriteria()
	switch {
	case cur.Mailbox != a.key():
		last, err := lastUID(c, box)
		if err != nil {
			return cur, err
		}
		return store.Cursor{Mailbox: a.key(), Validity: box.UidValidity, UID: last}, nil
	case cur.Validity != box.UidValidity:
		// the server numbered the mails anew: take those since the last fetch, known ones are skipped
		cur.Validity, cur.UID = box.UidValidity, 0
		criteria.Since = time.Unix(cur.Time, 0).AddDate(0, 0, -1)
	default:
		criteria.Uid = new(imap.SeqSet)
		criteria.Uid.AddRange(cur.UID+1, 0)
	}
	uids, err := c.UidSearch(criteria)
	if err != nil {
		return cur, &userError{"Der Mailserver hat die Suche nach neuen Mails abgelehnt.", err}
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	n := 0
	for _, uid := range uids {
		if uid <= cur.UID { // "after the last one" always includes the last one
			continue
		}
		if n++; n > maxPerFetch {
			break
		}
		raw, received, err := load(c, uid)
		if err != nil {
			return cur, err
		}
		cur.UID = uid
		if raw == nil { // deleted in the meantime
			continue
		}
		if received.IsZero() {
			received = now
		}
		if err := save(raw, received, cur); err != nil {
			return cur, err
		}
		if a.MarkSeen {
			set := new(imap.SeqSet)
			set.AddNum(uid)
			// the mail is safe already; a flag that does not stick is no reason to stop
			_ = c.UidStore(set, imap.FormatFlagsOp(imap.AddFlags, true), []any{imap.SeenFlag}, nil)
		}
	}
	return cur, nil
}

// lastUID is the highest UID in the folder. Not every server says UIDNEXT.
func lastUID(c *client.Client, box *imap.MailboxStatus) (uint32, error) {
	if box.UidNext > 0 {
		return box.UidNext - 1, nil
	}
	uids, err := c.UidSearch(imap.NewSearchCriteria())
	if err != nil {
		return 0, &userError{"Der Mailserver hat die Suche nach neuen Mails abgelehnt.", err}
	}
	var last uint32
	for _, u := range uids {
		last = max(last, u)
	}
	return last, nil
}

// load reads one message without marking it as read; of a very large one only the head.
func load(c *client.Client, uid uint32) ([]byte, time.Time, error) {
	first, err := uidFetch(c, uid, imap.FetchRFC822Size, imap.FetchInternalDate, imap.FetchUid)
	if err != nil || first == nil {
		return nil, time.Time{}, err
	}
	section := &imap.BodySectionName{Peek: true}
	if first.Size > maxMail {
		section.Specifier = imap.HeaderSpecifier
	}
	msg, err := uidFetch(c, uid, section.FetchItem(), imap.FetchUid)
	if err != nil || msg == nil {
		return nil, time.Time{}, err
	}
	body := msg.GetBody(section)
	if body == nil {
		return nil, time.Time{}, &userError{"Der Mailserver hat eine Mail nicht geliefert.", errors.New("no body section")}
	}
	raw, err := io.ReadAll(body)
	if first.Size > maxMail {
		raw = append([]byte("Content-Type: text/plain; charset=utf-8\r\n"), stripMIME(raw)...)
		raw = append(raw, []byte("Diese E-Mail ist zu groß und wurde ohne Inhalt übernommen. Sie liegt weiter im Postfach.\r\n")...)
	}
	return raw, first.InternalDate, err
}

func uidFetch(c *client.Client, uid uint32, items ...imap.FetchItem) (*imap.Message, error) {
	set := new(imap.SeqSet)
	set.AddNum(uid)
	ch := make(chan *imap.Message, 4)
	done := make(chan error, 1)
	go func() { done <- c.UidFetch(set, items, ch) }()
	var got *imap.Message
	for m := range ch {
		if m.Uid == uid {
			got = m
		}
	}
	if err := <-done; err != nil {
		return nil, &userError{"Die Verbindung zum Mailserver ist beim Abruf abgebrochen.", err}
	}
	return got, nil
}
