package store

import (
	"context"
	"database/sql"
	"time"
)

// Suggestion is a question to the customer that the AI has ready. A person sends it, changes it or
// throws it away. It goes when an answer is sent, the customer writes again or the ticket is done.
type Suggestion struct {
	Kind    string `json:"kind"` // SuggestAsk or SuggestRemind
	To      string `json:"to"`
	Missing string `json:"missing"` // what is missing, one per line
	Text    string `json:"text"`
	Created int64  `json:"created"`
}

// What a suggestion is for.
const (
	SuggestAsk    = "ask"    // details are missing
	SuggestRemind = "remind" // the customer does not answer
)

func scanSuggestion(row func(...any) error, g *Suggestion) error {
	return row(&g.Kind, &g.To, &g.Missing, &g.Text, &g.Created)
}

// FollowUp is the latest mail of a ticket that nobody has checked for missing details yet.
type FollowUp struct {
	MailID   int64
	TicketID int64
	To       string
	Attempt  int // 1 = the first
}

// FollowUps are the checks that may run now.
func (s *Store) FollowUps(ctx context.Context) ([]FollowUp, error) {
	return list(ctx, s.db, func(row func(...any) error, f *FollowUp) error { return row(&f.MailID, &f.TicketID, &f.To, &f.Attempt) },
		`SELECT m.id, m.ticket_id, m.from_email, m.follow_up FROM mails m WHERE m.follow_up > 0 AND m.next_try <= ? AND m.ticket_id IS NOT NULL
			AND m.id = (SELECT MAX(x.id) FROM mails x WHERE x.ticket_id = m.ticket_id) ORDER BY m.id LIMIT 50`, s.now().Unix())
}

// PostponeFollowUp tries again after wait.
func (s *Store) PostponeFollowUp(ctx context.Context, f FollowUp, wait time.Duration) error {
	_, err := s.db.ExecContext(ctx, "UPDATE mails SET follow_up = follow_up + 1, next_try = ? WHERE id = ? AND follow_up > 0", s.now().Add(wait).Unix(), f.MailID)
	return err
}

// EndFollowUp closes the check of a mail and the older ones of its ticket. g is what came of it, nil
// for nothing to ask; note then says so in the history. It is dropped if there is an answer or a newer mail by now, or the ticket is done.
func (s *Store) EndFollowUp(ctx context.Context, f FollowUp, g *Suggestion, note string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE mails SET follow_up = 0 WHERE ticket_id = ? AND id <= ?", f.TicketID, f.MailID); err != nil {
			return err
		}
		if g == nil {
			if note == "" {
				return nil
			}
			return s.addEvent(ctx, tx, f.TicketID, Event{Kind: "event", Author: "KI", Text: note})
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO suggestions (ticket_id, recipient, missing, text, created)
			SELECT t.id, ?, ?, ?, ? FROM tickets t WHERE t.id = ? AND t.status <> 'done' AND t.billed IS NULL
			AND NOT EXISTS (SELECT 1 FROM mails m WHERE m.ticket_id = t.id AND m.id > ?)
			AND NOT EXISTS (SELECT 1 FROM events a WHERE a.ticket_id = t.id AND a.kind = 'reply'
				AND a.id > (SELECT MAX(b.id) FROM events b WHERE b.ticket_id = t.id AND b.kind = 'mail'))
			ON CONFLICT (ticket_id) DO UPDATE SET kind = excluded.kind, recipient = excluded.recipient, missing = excluded.missing, text = excluded.text, created = excluded.created`,
			g.To, g.Missing, g.Text, s.now().Unix(), f.TicketID, f.MailID)
		return err
	})
}

// DropSuggestion throws a suggestion away.
func (s *Store) DropSuggestion(ctx context.Context, ticket int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM suggestions WHERE ticket_id = ?", ticket)
	return err
}
