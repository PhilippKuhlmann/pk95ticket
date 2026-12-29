package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Kinds of notifications.
const (
	NoticeNew     = "new"
	NoticeAnswer  = "answer"
	NoticeTrouble = "trouble"
	NoticeSoon    = "soon"   // a response time runs out
	NoticeMissed  = "missed" // or did
	NoticeWake    = "wake"
	NoticeMention = "mention" // the text is who
)

// Notice is a notification on its way to the phones. It is written together with what it is about,
// so none is lost and none is about something that did not happen.
type Notice struct {
	ID       int64
	Kind     string
	TicketID int64
	Text     string // only trouble and mention
	Channel  string // "" = not handed to the channels yet
	Attempts int
}

func (s *Store) addNotice(ctx context.Context, q querier, kind string, ticket int64, text string) error {
	_, err := q.ExecContext(ctx, "INSERT INTO notices (kind, ticket_id, text, created) VALUES (?,?,?,?)", kind, null(ticket), text, s.now().Unix())
	return err
}

// AddTrouble notifies about something that keeps the app from working.
func (s *Store) AddTrouble(ctx context.Context, text string) error {
	return s.addNotice(ctx, s.db, NoticeTrouble, 0, text)
}

// Notices are those that may be sent now. What is older than a day is news to nobody and goes.
func (s *Store) Notices(ctx context.Context) ([]Notice, error) {
	now := s.now()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM notices WHERE created < ?", now.Add(-24*time.Hour).Unix()); err != nil {
		return nil, err
	}
	return list(ctx, s.db, func(row func(...any) error, n *Notice) error {
		return row(&n.ID, &n.Kind, &n.TicketID, &n.Text, &n.Channel, &n.Attempts)
	}, "SELECT id, kind, COALESCE(ticket_id,0), text, channel, attempts FROM notices WHERE next_try <= ? ORDER BY id LIMIT 50", now.Unix())
}

// SplitNotice hands a notice to the channels: each has its own attempts.
func (s *Store) SplitNotice(ctx context.Context, n Notice, channels []string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, c := range channels {
			if _, err := tx.ExecContext(ctx, "INSERT INTO notices (kind, ticket_id, text, channel, created) SELECT kind, ticket_id, text, ?, created FROM notices WHERE id = ?", c, n.ID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM notices WHERE id = ?", n.ID)
		return err
	})
}

// EndNotice removes a notice.
func (s *Store) EndNotice(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM notices WHERE id = ?", id)
	return err
}

// PostponeNotice tries again after wait.
func (s *Store) PostponeNotice(ctx context.Context, id int64, wait time.Duration) error {
	_, err := s.db.ExecContext(ctx, "UPDATE notices SET attempts = attempts + 1, next_try = ? WHERE id = ?", s.now().Add(wait).Unix(), id)
	return err
}

// --- alerts of PK95 Monitoring ---

func alertHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// SetAlertToken lets a customer's monitoring report here; "" ends it. Only the hash is stored.
func (s *Store) SetAlertToken(ctx context.Context, customer int64, token string) error {
	hash := ""
	if token != "" {
		hash = alertHash(token)
	}
	return changed(s.db.ExecContext(ctx, "UPDATE customers SET alert_hash = ? WHERE id = ?", hash, customer))
}

// AlertCustomer returns the customer a token belongs to.
func (s *Store) AlertCustomer(ctx context.Context, token string) (*Customer, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	return one(ctx, s.db, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE alert_hash = ?", alertHash(token))
}

// Alert is a message of the monitoring.
type Alert struct {
	Key      string // the same for a problem and its end
	Over     bool
	Title    string
	Text     string
	Priority string
	Accepted bool // nobody has to check it first
}

// AddAlert makes a ticket of a new problem, notes changes of a known one and its end. The ticket
// stays open at the end: somebody should look why it happened. 0 = nothing to do.
func (s *Store) AddAlert(ctx context.Context, c *Customer, a Alert) (id int64, err error) {
	const author = "PK95 Monitoring"
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var last string
		err := tx.QueryRowContext(ctx, `SELECT a.ticket_id, a.text FROM alerts a JOIN tickets t ON t.id = a.ticket_id
			WHERE a.customer_id = ? AND a.key = ? AND t.status <> 'done' AND t.billed IS NULL`, c.ID, a.Key).Scan(&id, &last)
		known := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		text := a.Title
		if a.Text != "" {
			text += "\n\n" + a.Text
		}
		if a.Over || (known && last != text) {
			if known {
				if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: text}); err != nil {
					return err
				}
			}
			if a.Over {
				_, err = tx.ExecContext(ctx, "DELETE FROM alerts WHERE customer_id = ? AND key = ?", c.ID, a.Key)
				return err
			}
		}
		if known && !a.Over { // it is not resting any more
			if err := s.wake(ctx, tx, id, author, "Wieder dran, die Störung besteht weiter"); err != nil {
				return err
			}
		}
		if !known {
			if id, err = s.insertTicket(ctx, tx, Ticket{CustomerID: c.ID, Title: a.Title, Description: a.Text, Status: StatusNew, Priority: a.Priority, Contact: c.Contact, Phone: c.Phone, Source: "alert", Accepted: a.Accepted}); err != nil {
				return err
			}
			if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: "Störung gemeldet"}); err != nil {
				return err
			}
			if err := s.addNotice(ctx, tx, NoticeNew, id, ""); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO alerts (customer_id, key, ticket_id, text) VALUES (?,?,?,?)
			ON CONFLICT (customer_id, key) DO UPDATE SET ticket_id = excluded.ticket_id, text = excluded.text`, c.ID, a.Key, id, text)
		return err
	})
	return id, err
}

// Pulse changes whenever something changed that a page shows.
func (s *Store) Pulse(ctx context.Context) (rev string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT (SELECT COALESCE(MAX(id),0) FROM events) || '-' || (SELECT COALESCE(MAX(updated),0) || '-' || COUNT(*) FROM tickets)
		|| '-' || (SELECT COALESCE(MAX(created),0) || '-' || COUNT(*) FROM suggestions) || '-' || (SELECT COUNT(*) || '-' || COALESCE(MAX(id),0) || '-' || COALESCE(SUM(LENGTH(answer)),0) FROM appointments) || '-' || (SELECT COUNT(*) || '-' || COALESCE(MAX(id),0) FROM absences) || '-' || (SELECT COUNT(*) || '-' || COALESCE(SUM(state = 'pending'),0) || '-' || COALESCE(SUM(attempts),0) FROM mails)`).Scan(&rev)
	return rev, err
}

// Solved are the texts of done tickets, the latest first, to find similar ones.
type Solved struct {
	Ticket
	Work string `json:"work"` // what was done
}

// Solved returns the done tickets with what was done.
func (s *Store) Solved(ctx context.Context, limit int) ([]Solved, error) {
	return list(ctx, s.db, func(row func(...any) error, v *Solved) error {
		var found string
		if err := row(&v.ID, &v.Title, &v.Description, &v.Customer, &v.Done, &v.Work, &found, &v.Number); err != nil {
			return err
		}
		if note := chatNote(found); note != "" { // found together with the AI, and it helped
			v.Work = strings.TrimPrefix(v.Work+"; "+note, "; ")
		}
		return nil
	}, `SELECT t.id, t.title, t.description, COALESCE(c.name,''), COALESCE(t.done,0), COALESCE((SELECT GROUP_CONCAT(note, '; ') FROM
		(SELECT x.note FROM times x JOIN positions p ON p.id = x.position_id WHERE p.ticket_id = t.id AND x.note <> '' ORDER BY x.day, x.start)), ''),
		COALESCE((SELECT e.text FROM events e WHERE e.ticket_id = t.id AND e.kind = 'ai' AND e.chat_solved > 0 AND e.chat_summed > 0 ORDER BY e.id DESC LIMIT 1), ''), t.number
		FROM tickets t LEFT JOIN customers c ON c.id = t.customer_id WHERE t.status = 'done' AND t.merged_into IS NULL ORDER BY t.done DESC LIMIT ?`, limit)
}

// Snapshot writes a consistent copy of the database to path, while everybody goes on working.
func (s *Store) Snapshot(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

// Dir is where everything lies.
func (s *Store) Dir() string { return s.dir }

// BackupState is what came of the last backup.
type BackupState struct {
	Day   string `json:"day"` // of the last good one
	Error string `json:"error"`
}

// BackupState reads what came of the last backup.
func (s *Store) BackupState(ctx context.Context) (b BackupState, err error) {
	_, err = s.value(ctx, "backup.state", &b)
	return b, err
}

// SetBackupState notes what came of a backup.
func (s *Store) SetBackupState(ctx context.Context, b BackupState) error {
	return s.setValue(ctx, s.db, "backup.state", b)
}

// OutsideState is what came of the last copy outside.
type OutsideState struct {
	Name  string `json:"name"` // of the last backup that arrived
	Size  int64  `json:"size"`
	At    int64  `json:"at"`
	Error string `json:"error"`
}

// OutsideState reads what came of the last copy.
func (s *Store) OutsideState(ctx context.Context) (o OutsideState, err error) {
	_, err = s.value(ctx, "backup.outside", &o)
	return o, err
}

// SetOutsideState notes what came of a copy.
func (s *Store) SetOutsideState(ctx context.Context, o OutsideState) error {
	return s.setValue(ctx, s.db, "backup.outside", o)
}
