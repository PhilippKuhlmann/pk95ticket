package inbox

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // mails that are not UTF-8
	"github.com/emersion/go-message/mail"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"pk95ticket/internal/store"
)

const (
	maxText        = 200000 // characters kept of a mail's text
	maxAttachments = 40
)

// Parse reads a raw message: its head, its text and the attachments. A damaged part never loses
// the mail; what can be read is kept.
func Parse(raw []byte, received time.Time) (store.Mail, []store.Upload) {
	m := store.Mail{Received: received.Unix()}
	r, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil && (r == nil || !message.IsUnknownCharset(err)) {
		m.Subject, m.Text = "Nicht lesbare E-Mail", "Diese E-Mail ist beschädigt und konnte nicht gelesen werden."
		return m, nil
	}
	defer r.Close()
	m.Subject, _ = r.Header.Subject()
	m.Subject = clean(oneLine(m.Subject), 300)
	if from, err := r.Header.AddressList("From"); err == nil && len(from) > 0 {
		m.FromName, m.FromEmail = clean(oneLine(from[0].Name), 120), clean(strings.ToLower(from[0].Address), 200)
	}
	if id, err := r.Header.MessageID(); err == nil {
		m.MessageID = clean(id, 500)
	}
	for _, field := range []string{"In-Reply-To", "References"} {
		if ids, err := r.Header.MsgIDList(field); err == nil {
			for _, id := range ids[max(0, len(ids)-50):] {
				m.Refs = append(m.Refs, id)
			}
		}
	}

	var plain, rich strings.Builder
	var files []store.Upload
	for parts := 0; parts < 200; parts++ {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && !message.IsUnknownCharset(err) && !message.IsUnknownEncoding(err) {
			break
		}
		if p == nil {
			continue
		}
		body, err := io.ReadAll(p.Body)
		if err != nil && len(body) == 0 {
			continue
		}
		switch h := p.Header.(type) {
		case *mail.InlineHeader:
			kind, params, _ := h.ContentType()
			switch {
			case kind == "text/plain" || kind == "":
				plain.WriteString(string(body) + "\n")
			case kind == "text/html":
				rich.WriteString(string(body) + "\n")
			case len(files) < maxAttachments: // pictures inside the text
				files = append(files, Upload(params["name"], kind, body))
			}
		case *mail.AttachmentHeader:
			name, _ := h.Filename()
			kind, _, _ := h.ContentType()
			if len(files) < maxAttachments {
				files = append(files, Upload(name, kind, body))
			}
		}
	}
	m.Text = tidy(plain.String())
	if m.Text == "" {
		m.Text = tidy(htmlText(rich.String()))
	}
	return m, files
}

// Copies are the addresses in CC of a raw message, as they stand there: whoever sent it wrote them.
func Copies(raw []byte) []string {
	r, err := mail.CreateReader(bytes.NewReader(raw))
	if r == nil || (err != nil && !message.IsUnknownCharset(err)) {
		return nil
	}
	defer r.Close()
	list, err := r.Header.AddressList("Cc")
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range list[:min(len(list), 100)] {
		if v := clean(oneLine(a.Address), 200); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// Upload makes a safe attachment: a plain file name and a type that comes from the content.
func Upload(name, kind string, data []byte) store.Upload {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, filepath.Base(strings.ReplaceAll(strings.ToValidUTF8(name, "_"), `\`, "/")))
	if r := []rune(name); len(r) > 150 {
		ext := []rune(filepath.Ext(name))
		if len(ext) > 10 {
			ext = nil
		}
		name = string(r[:150-len(ext)]) + string(ext)
	}
	if name == "" || name == "." || name == ".." || name == "/" {
		name = "Anhang"
		if ext, _ := mime.ExtensionsByType(kind); len(ext) > 0 {
			name += ext[0]
		}
	}
	return store.Upload{Name: name, Mime: http.DetectContentType(data), Data: data}
}

func clean(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

var blankLines = regexp.MustCompile(`\n{3,}`)

func tidy(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u00a0", " ", "\u200b", "", "\x00", "").Replace(strings.ToValidUTF8(s, ""))
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	return clean(strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")), maxText)
}

// htmlText is the readable text of an HTML mail.
func htmlText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var out strings.Builder
	skip := 0
	for {
		switch t := z.Next(); t {
		case html.ErrorToken:
			return out.String()
		case html.TextToken:
			if skip == 0 {
				text := string(z.Text())
				if words := oneLine(text); words != "" {
					if unicode.IsSpace(rune(text[0])) {
						out.WriteByte(' ')
					}
					out.WriteString(words)
					if unicode.IsSpace(rune(text[len(text)-1])) {
						out.WriteByte(' ')
					}
				} else if text != "" {
					out.WriteByte(' ')
				}
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch atom.Lookup(name) {
			case atom.Script, atom.Style, atom.Title, atom.Head:
				if t == html.StartTagToken {
					skip++
				} else if t == html.EndTagToken && skip > 0 {
					skip--
				}
			case atom.Br, atom.P, atom.Div, atom.Tr, atom.Table, atom.Ul, atom.Ol, atom.H1, atom.H2, atom.H3, atom.H4, atom.Blockquote, atom.Hr:
				out.WriteByte('\n')
			case atom.Li:
				if t == html.StartTagToken {
					out.WriteString("\n- ")
				}
			case atom.Td, atom.Th:
				out.WriteByte(' ')
			}
		}
	}
}

var (
	inBrackets = regexp.MustCompile(`\[\s*([^\[\]\s]{1,40})\s*\]`)
	oneWord    = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._-]*[A-Za-z0-9]`)
)

// numbersIn finds what may be the number of a ticket in a subject. The owner chooses what numbers look
// like, so whether it is one only the store knows. In brackets, as we send it, everything counts;
// elsewhere only what has a letter and a digit: a customer writes numbers of their own.
func numbersIn(subject string) []string {
	var out []string
	add := func(v string) {
		if len(out) < 20 && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	for _, m := range inBrackets.FindAllStringSubmatch(subject, 10) {
		add(m[1])
	}
	for _, v := range oneWord.FindAllString(subject, 40) {
		if strings.ContainsAny(v, "0123456789") && strings.ContainsFunc(v, unicode.IsLetter) {
			add(v)
		}
	}
	return out
}
