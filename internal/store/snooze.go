package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// A ticket with a day in snooze rests: open lists leave it out until that day, or until the customer
// writes. On the day the clock wakes it, not before wakeHour: nobody wants that message at midnight.
const wakeHour = 7

// Snooze lets an open ticket rest until a day; "" wakes it now.
func (s *Store) Snooze(ctx context.Context, ticket int64, until, note, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		if until == "" {
			return s.wake(ctx, tx, ticket, author, "Wieder dran")
		}
		if err := changed(tx.ExecContext(ctx, "UPDATE tickets SET snooze = ?, snooze_note = ? WHERE id = ? AND status <> 'done'", until, note, ticket)); err != nil {
			return err
		}
		text := "Ruht bis " + germanDay(until)
		if note != "" {
			text += ": " + note
		}
		return s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: text})
	})
}

// wake ends the rest of a ticket; one that is awake stays as it is.
func (s *Store) wake(ctx context.Context, tx *sql.Tx, ticket int64, author, text string) error {
	res, err := tx.ExecContext(ctx, "UPDATE tickets SET snooze = '', snooze_note = '', woken = ? WHERE id = ? AND snooze <> ''", s.now().Unix(), ticket)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: text})
}

// WakeTickets wakes the tickets whose day has come.
func (s *Store) WakeTickets(ctx context.Context) error {
	now := s.now()
	day := now
	if now.Hour() < wakeHour {
		day = now.AddDate(0, 0, -1)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		type rest struct {
			id   int64
			note string
		}
		due, err := list(ctx, tx, func(row func(...any) error, v *rest) error { return row(&v.id, &v.note) },
			"SELECT id, snooze_note FROM tickets WHERE snooze <> '' AND snooze <= ?", day.Format(time.DateOnly))
		if err != nil {
			return err
		}
		for _, v := range due {
			text := "Wiedervorlage, wieder dran"
			if v.note != "" {
				text += ": " + v.note
			}
			if err := s.wake(ctx, tx, v.id, "PK95 Ticket", text); err != nil {
				return err
			}
			if err := s.addNotice(ctx, tx, NoticeWake, v.id, ""); err != nil {
				return err
			}
		}
		return nil
	})
}

// --- reminding customers ---

// Reminder is a ticket that has been waiting for the customer since our mail Event.
type Reminder struct {
	TicketID int64
	Event    int64
	To       string
	Since    int64
}

// Reminders are the tickets waiting for the customer for some days that nobody has looked at yet. One
// that waits for something else has no mail of ours as its last word.
func (s *Store) Reminders(ctx context.Context, days int) ([]Reminder, error) {
	now := s.now()
	return list(ctx, s.db, func(row func(...any) error, v *Reminder) error {
		var text, email string
		if err := row(&v.TicketID, &v.Event, &v.Since, &text, &email); err != nil {
			return err
		}
		head, _, _ := strings.Cut(text, "\n")
		if v.To = strings.TrimPrefix(head, "An: "); v.To == head {
			v.To = email
		}
		return nil
	}, `SELECT t.id, e.id, e.created, e.text, t.email FROM tickets t JOIN events e ON e.id = (SELECT MAX(x.id) FROM events x WHERE x.ticket_id = t.id AND x.kind IN ('mail','portal','reply'))
		WHERE t.status = 'waiting' AND t.snooze = '' AND t.billed IS NULL AND t.merged_into IS NULL AND e.kind = 'reply' AND e.created <= ? AND t.reminded < e.id AND t.remind_try <= ?
		AND NOT EXISTS (SELECT 1 FROM suggestions g WHERE g.ticket_id = t.id) ORDER BY e.id LIMIT 20`, now.AddDate(0, 0, -days).Unix(), now.Unix())
}

// PostponeReminder tries again after wait.
func (s *Store) PostponeReminder(ctx context.Context, v Reminder, wait time.Duration) error {
	_, err := s.db.ExecContext(ctx, "UPDATE tickets SET remind_try = ? WHERE id = ?", s.now().Add(wait).Unix(), v.TicketID)
	return err
}

// EndReminder stores what came of it: a mail to send, or why none is needed. It is dropped if
// something happened meanwhile.
func (s *Store) EndReminder(ctx context.Context, v Reminder, text, note string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE tickets SET reminded = ?1 WHERE id = ?2 AND status = 'waiting' AND snooze = '' AND billed IS NULL
			AND ?1 = (SELECT MAX(id) FROM events WHERE ticket_id = ?2 AND kind IN ('mail','portal','reply'))`, v.Event, v.TicketID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		if text == "" {
			return s.addEvent(ctx, tx, v.TicketID, Event{Kind: "event", Author: "KI", Text: note})
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO suggestions (ticket_id, kind, recipient, missing, text, created) VALUES (?,?,?,'',?,?) ON CONFLICT DO NOTHING", v.TicketID, SuggestRemind, v.To, text, s.now().Unix())
		return err
	})
}
