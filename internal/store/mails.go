package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// States of a mail.
const (
	MailPending = "pending" // waits for the AI
	MailTicket  = "ticket"  // became a ticket, or was added to one
	MailIgnored = "ignored" // sorted out by the AI
)

// Mail is a message fetched from the support mailbox.
type Mail struct {
	ID        int64    `json:"id"`
	MessageID string   `json:"-"`
	Refs      []string `json:"-"` // message ids it answers
	FromName  string   `json:"from_name"`
	FromEmail string   `json:"from_email"`
	Subject   string   `json:"subject"`
	Text      string   `json:"text,omitempty"`
	Received  int64    `json:"received"`
	Path      string   `json:"-"` // raw message, inside mails/
	State     string   `json:"state"`
	TicketID  int64    `json:"ticket_id"`
	Number    string   `json:"number"`
	Info      string   `json:"info"` // what happened, for people
	Attempts  int      `json:"attempts"`
}

const mailSelect = `SELECT id, message_id, refs, from_name, from_email, subject, text, received, path, state, COALESCE(ticket_id,0), info, attempts FROM mails `

func scanMail(row func(...any) error, m *Mail) error {
	var refs string
	if err := row(&m.ID, &m.MessageID, &refs, &m.FromName, &m.FromEmail, &m.Subject, &m.Text, &m.Received, &m.Path, &m.State, &m.TicketID, &m.Info, &m.Attempts); err != nil {
		return err
	}
	if m.TicketID != 0 {
		m.Number = Number(m.TicketID)
	}
	return json.Unmarshal([]byte(refs), &m.Refs)
}

// Cursor is how far the mailbox has been read.
type Cursor struct {
	Mailbox  string `json:"mailbox"` // host, user and folder it belongs to
	Validity uint32 `json:"validity"`
	UID      uint32 `json:"uid"`  // the last one read
	Time     int64  `json:"time"` // the last successful fetch
	Error    string `json:"error"`
	Failed   int    `json:"failed"` // fetches in a row
}

// Cursor returns how far the mailbox has been read.
func (s *Store) Cursor(ctx context.Context) (c Cursor, err error) {
	_, err = s.value(ctx, "mail.cursor", &c)
	return c, err
}

// SetCursor notes how far the mailbox has been read.
func (s *Store) SetCursor(ctx context.Context, c Cursor) error {
	return s.setValue(ctx, s.db, "mail.cursor", c)
}

// AddMail stores a fetched message and the cursor behind it in one step: a crash neither loses
// nor doubles a mail. One that is already there is skipped (false).
func (s *Store) AddMail(ctx context.Context, m Mail, raw []byte, c Cursor) (added bool, err error) {
	sum := sha256.Sum256(raw)
	if m.MessageID == "" {
		m.MessageID = "sha256:" + hex.EncodeToString(sum[:])
	}
	m.Path = hex.EncodeToString(sum[:16]) + ".eml"
	path := filepath.Join(s.dir, "mails", m.Path)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return false, err
	}
	refs, _ := json.Marshal(append([]string{}, m.Refs...))
	err = s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO mails (message_id, refs, from_name, from_email, subject, text, received, path, state)
			VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT (message_id) DO NOTHING`, m.MessageID, string(refs), m.FromName, m.FromEmail, m.Subject, m.Text, m.Received, m.Path, MailPending)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		added = n > 0
		return s.setValue(ctx, tx, "mail.cursor", c)
	})
	return added, err
}

// RawMail reads the raw message.
func (s *Store) RawMail(m *Mail) ([]byte, error) {
	return os.ReadFile(filepath.Join(s.dir, "mails", filepath.Base(m.Path)))
}

// Mails lists the latest mails; state "" = all.
func (s *Store) Mails(ctx context.Context, state string, limit int) ([]Mail, error) {
	return list(ctx, s.db, scanMail, mailSelect+"WHERE ? = '' OR state = ? ORDER BY received DESC, id DESC LIMIT ?", state, state, limit)
}

// Mail returns one mail.
func (s *Store) Mail(ctx context.Context, id int64) (*Mail, error) {
	return one(ctx, s.db, scanMail, mailSelect+"WHERE id = ?", id)
}

// DueMails are the mails that wait for the AI and may be tried now, oldest first.
func (s *Store) DueMails(ctx context.Context) ([]Mail, error) {
	return list(ctx, s.db, scanMail, mailSelect+"WHERE state = ? AND next_try <= ? ORDER BY id LIMIT 50", MailPending, s.now().Unix())
}

// PostponeMail notes a failed attempt; the next one is after wait.
func (s *Store) PostponeMail(ctx context.Context, id int64, info string, wait time.Duration) error {
	_, err := s.db.ExecContext(ctx, "UPDATE mails SET attempts = attempts + 1, info = ?, next_try = ? WHERE id = ? AND state = ?",
		info, s.now().Add(wait).Unix(), id, MailPending)
	return err
}

// IgnoreMail sorts a mail out.
func (s *Store) IgnoreMail(ctx context.Context, id int64, info string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE mails SET state = ?, info = ? WHERE id = ? AND state = ?", MailIgnored, info, id, MailPending)
	return err
}

// ThreadTicket finds the ticket a mail answers to: by the message ids it refers to, or by a ticket
// number in the subject. A number is easy to guess, so it only counts from the ticket's own
// sender or customer. 0 if there is none, or if the ticket is billed.
func (s *Store) ThreadTicket(ctx context.Context, m *Mail, numbers []int64, customer int64) (int64, error) {
	for _, ref := range m.Refs {
		var id int64
		err := s.db.QueryRowContext(ctx, `SELECT t.id FROM (SELECT message_id, ticket_id FROM mails UNION ALL
			SELECT message_id, ticket_id FROM sent) m JOIN tickets t ON t.id = m.ticket_id WHERE m.message_id = ? AND t.billed IS NULL`, ref).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	for _, n := range numbers {
		t, err := s.Ticket(ctx, IDOfNumber(n))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err == nil && t.MergedInto != 0 {
			t, err = s.Ticket(ctx, t.MergedInto)
		}
		if err != nil {
			return 0, err
		}
		if t.Billed == 0 && (strings.EqualFold(t.Email, m.FromEmail) || (customer != 0 && customer == t.CustomerID)) {
			return t.ID, nil
		}
	}
	return 0, nil
}

// ErrMailDone: the mail already became a ticket.
var ErrMailDone = errors.New("mail is already a ticket")

// MailToTicket makes a ticket of a mail (t.ID 0), with the given services, or adds the mail to the ticket t.ID, in one step.
func (s *Store) MailToTicket(ctx context.Context, m *Mail, t Ticket, services []Position, uploads []Upload, info string) (id int64, err error) {
	files, err := s.writeFiles(uploads)
	if err == nil {
		err = s.tx(ctx, func(tx *sql.Tx) error {
			var state string
			if err := tx.QueryRowContext(ctx, "SELECT state FROM mails WHERE id = ?", m.ID).Scan(&state); err != nil {
				return err
			}
			if state == MailTicket {
				return ErrMailDone
			}
			if id = t.ID; id == 0 {
				if id, err = s.insertTicket(ctx, tx, t); err != nil {
					return err
				}
				if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: "PK95 Ticket", Text: info}); err != nil {
					return err
				}
				for _, p := range services { // without times: whoever does the work fills them in
					p.TicketID = id
					if _, err := savePosition(ctx, tx, p); err != nil {
						return err
					}
				}
			} else if err := unlocked(ctx, tx, id); err != nil {
				return err
			}
			from := m.FromEmail
			if m.FromName != "" {
				from = m.FromName + " <" + m.FromEmail + ">"
			}
			if err := s.addEvent(ctx, tx, id, Event{Kind: "mail", Author: from, Text: strings.TrimSpace(m.Subject + "\n\n" + m.Text)}); err != nil {
				return err
			}
			if t.ID != 0 { // an answer: the ticket needs attention again
				if err := s.attention(ctx, tx, id); err != nil {
					return err
				}
			}
			if err := s.insertFiles(ctx, tx, id, "mail", files); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "UPDATE mails SET state = ?, ticket_id = ?, info = ?, follow_up = 1, next_try = 0 WHERE id = ?", MailTicket, id, info, m.ID)
			if err == nil {
				kind := NoticeNew
				if t.ID != 0 {
					kind = NoticeAnswer
				}
				err = s.addNotice(ctx, tx, kind, id, "")
			}
			if err == nil { // a question to the mail before this one is out of date
				_, err = tx.ExecContext(ctx, "DELETE FROM suggestions WHERE ticket_id = ?", id)
			}
			return err
		})
	}
	if err != nil {
		s.dropFiles(pathsOf(files))
	}
	return id, err
}

// attention opens a ticket again because the customer answered.
func (s *Store) attention(ctx context.Context, tx *sql.Tx, id int64) error {
	if err := s.wake(ctx, tx, id, "PK95 Ticket", "Wieder dran, weil sich der Kunde gemeldet hat"); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE tickets SET status = 'open', done = NULL, charge = '', charge_note = '' WHERE id = ? AND status IN ('waiting','done')", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return s.addEvent(ctx, tx, id, Event{Kind: "event", Author: "PK95 Ticket", Text: "Status: " + StatusNames[StatusOpen] + ", weil sich der Kunde gemeldet hat"})
}

// Thread are the message ids of a ticket's conversation, oldest first: an answer names them so that
// mail programs, and later the mailbox, put it where it belongs.
func (s *Store) Thread(ctx context.Context, ticket int64) ([]string, error) {
	return list(ctx, s.db, func(row func(...any) error, id *string) error { return row(id) }, `SELECT message_id FROM (
		SELECT message_id, received AS at, 1 AS theirs FROM mails WHERE ticket_id = ? AND message_id NOT LIKE 'sha256:%' UNION ALL
		SELECT message_id, created, 0 FROM sent WHERE ticket_id = ? ORDER BY at DESC, theirs DESC LIMIT 20) ORDER BY at, theirs`, ticket, ticket)
}

// AddSent notes a mail that was sent to the customer.
func (s *Store) AddSent(ctx context.Context, ticket int64, messageID, author, text string, uploads []Upload) error {
	files, err := s.writeFiles(uploads)
	if err == nil {
		err = s.addSent(ctx, ticket, messageID, author, text, files)
	}
	if err != nil {
		s.dropFiles(pathsOf(files))
	}
	return err
}

func (s *Store) addSent(ctx context.Context, ticket int64, messageID, author, text string, files []File) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO sent (message_id, ticket_id, created) VALUES (?,?,?)", messageID, ticket, s.now().Unix()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM suggestions WHERE ticket_id = ?", ticket); err != nil {
			return err
		}
		if err := s.respond(ctx, tx, ticket); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, ticket, Event{Kind: "reply", Author: author, Text: text}); err != nil {
			return err
		}
		return s.insertFiles(ctx, tx, ticket, "reply", files)
	})
}
