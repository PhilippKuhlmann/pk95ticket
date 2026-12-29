package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// --- merging ---

// ErrOtherCustomer: the two belong to different customers.
var ErrOtherCustomer = errors.New("tickets of different customers")

var priorityRank = map[string]int{"low": 0, "normal": 1, "high": 2, "urgent": 3}

// Merge puts everything of one ticket into another. The empty one stays under its number: it stands
// in mails, and an answer to it goes to the other.
func (s *Store) Merge(ctx context.Context, from, into int64, author string) error {
	if from == into {
		return ErrNotFound
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, id := range []int64{from, into} {
			if err := unlocked(ctx, tx, id); err != nil {
				return err
			}
		}
		a, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ?", from)
		if err != nil {
			return err
		}
		b, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ?", into)
		if err != nil {
			return err
		}
		if a.CustomerID != 0 && b.CustomerID != 0 && a.CustomerID != b.CustomerID {
			return ErrOtherCustomer
		}
		run := func(query string, args ...any) {
			if err == nil {
				_, err = tx.ExecContext(ctx, query, args...)
			}
		}
		for _, table := range []string{"events", "files", "positions", "ticket_materials", "reports", "mails", "sent", "tasks", "appointments", "ai_log", "alerts", "notices"} {
			run("UPDATE "+table+" SET ticket_id = ? WHERE ticket_id = ?", into, from)
		}
		// who has a stopwatch on both goes on with one
		run(`UPDATE watch_spans SET watch_id = (SELECT y.id FROM watches x JOIN watches y ON y.user_id = x.user_id AND y.position_id IS x.position_id AND y.ticket_id = ? WHERE x.id = watch_spans.watch_id)
			WHERE watch_id IN (SELECT x.id FROM watches x JOIN watches y ON y.user_id = x.user_id AND y.position_id IS x.position_id AND y.ticket_id = ? WHERE x.ticket_id = ?)`, into, into, from)
		run("DELETE FROM watches WHERE ticket_id = ?1 AND EXISTS (SELECT 1 FROM watches y WHERE y.ticket_id = ?2 AND y.user_id = watches.user_id AND y.position_id IS watches.position_id)", from, into)
		run("UPDATE watches SET ticket_id = ? WHERE ticket_id = ?", into, from)
		run("INSERT OR IGNORE INTO links (a, b) SELECT MIN(x, ?1), MAX(x, ?1) FROM (SELECT CASE WHEN a = ?2 THEN b ELSE a END AS x FROM links WHERE a = ?2 OR b = ?2) WHERE x <> ?1", into, from)
		run("DELETE FROM links WHERE a = ? OR b = ?", from, from)
		run("DELETE FROM suggestions WHERE ticket_id IN (?,?)", from, into)
		run("UPDATE OR IGNORE no_times SET ticket_id = ? WHERE ticket_id = ?", into, from)
		run("DELETE FROM no_times WHERE ticket_id = ?", from)
		run("UPDATE trips SET ticket_id = ? WHERE ticket_id = ?", into, from)
		run("UPDATE OR IGNORE ticket_after SET after_id = ?1 WHERE after_id = ?2 AND ticket_id <> ?1", into, from) // what waited for it waits for the other
		run("DELETE FROM ticket_after WHERE ticket_id = ?1 OR after_id = ?1", from)
		run(`WITH RECURSIVE up(id) AS (SELECT after_id FROM ticket_after WHERE ticket_id = ?1 UNION SELECT a.after_id FROM ticket_after a JOIN up ON a.ticket_id = up.id)
			DELETE FROM ticket_after WHERE after_id = ?1 AND ticket_id IN (SELECT id FROM up)`, into) // never two that wait for each other
		if b.ProjectID == 0 && a.ProjectID != 0 {
			run("UPDATE tickets SET project_id = ?, project_rank = (SELECT project_rank FROM tickets WHERE id = ?) WHERE id = ?", a.ProjectID, from, into)
		}
		run("UPDATE tickets SET planned = ? WHERE id = ?", a.Planned+b.Planned, into)
		run("UPDATE tickets SET project_id = NULL, project_rank = 0, planned = 0 WHERE id = ?", from)
		if a.Snooze == "" && a.Status != StatusDone { // one of them needs attention now
			run("UPDATE tickets SET snooze = '', snooze_note = '' WHERE id = ?", into)
		}
		run("UPDATE tickets SET merged_into = ? WHERE merged_into = ?", into, from)

		status := b.Status
		if a.Status != StatusDone && (b.Status == StatusDone || b.Status == StatusNew) {
			status = a.Status
			if b.Status == StatusDone {
				status = StatusOpen
			}
		}
		priority := b.Priority
		if a.Status != StatusDone && priorityRank[a.Priority] > priorityRank[b.Priority] {
			priority = a.Priority
		}
		due := b.Due
		if a.Due != "" && a.Status != StatusDone && (due == "" || a.Due < due) {
			due = a.Due
		}
		now := s.now().Unix()
		run(`UPDATE tickets SET customer_id = ?, contact_id = COALESCE(contact_id, ?), contact = ?, email = ?, phone = ?, status = ?, done = CASE WHEN ? = 'done' THEN done END,
			priority = ?, due = ?, charge = '', charge_note = '', updated = ? WHERE id = ?`, null(cmp.Or(b.CustomerID, a.CustomerID)), null(a.ContactID), cmp.Or(b.Contact, a.Contact), cmp.Or(b.Email, a.Email),
			cmp.Or(b.Phone, a.Phone), status, status, priority, due, now, into)
		run(`UPDATE tickets SET merged_into = ?, status = 'done', snooze = '', snooze_note = '', done = COALESCE(done, ?), responded = COALESCE(responded, ?), charge = 'no', charge_note = ?, hidden = 1, updated = ? WHERE id = ?`,
			into, now, now, "Zusammengeführt mit "+b.Number, now, from)
		if err != nil {
			return err
		}
		text := fmt.Sprintf("%s „%s“ wurde mit diesem Ticket zusammengeführt.", a.Number, a.Title)
		if a.Description != "" {
			text += "\n\n" + a.Description
		}
		if err := s.addEvent(ctx, tx, into, Event{Kind: "note", Author: author, Text: text}); err != nil {
			return err
		}
		if status != StatusNew {
			if err := s.respond(ctx, tx, into); err != nil {
				return err
			}
		}
		if err := s.addEvent(ctx, tx, from, Event{Kind: "event", Author: author, Text: "Zusammengeführt mit " + b.Number}); err != nil {
			return err
		}
		return s.follow(ctx, tx)
	})
}

// --- links ---

// Link is a ticket that has to do with another one.
type Link struct {
	ID     int64  `json:"id"`
	Number string `json:"number"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

func linked(ctx context.Context, q querier, id int64) ([]Link, error) {
	return list(ctx, q, func(row func(...any) error, l *Link) error {
		err := row(&l.ID, &l.Title, &l.Status, &l.Number)
		return err
	}, "SELECT t.id, t.title, t.status, t.number FROM links l JOIN tickets t ON t.id = CASE WHEN l.a = ?1 THEN l.b ELSE l.a END WHERE l.a = ?1 OR l.b = ?1 ORDER BY t.id", id)
}

// AddLink links two tickets.
func (s *Store) AddLink(ctx context.Context, a, b int64) error {
	if a == b {
		return ErrNotFound
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tickets WHERE id IN (?,?)", a, b).Scan(&n); err != nil {
			return err
		}
		if n != 2 {
			return ErrNotFound
		}
		_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO links (a, b) VALUES (?,?)", min(a, b), max(a, b))
		return err
	})
}

// DropLink takes a link away.
func (s *Store) DropLink(ctx context.Context, a, b int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM links WHERE a = ? AND b = ?", min(a, b), max(a, b)))
}

// --- texts and tickets that come up often ---

// Snippet is a text for answers.
type Snippet struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
}

// Snippets lists the texts by name.
func (s *Store) Snippets(ctx context.Context) ([]Snippet, error) {
	return list(ctx, s.db, func(row func(...any) error, v *Snippet) error { return row(&v.ID, &v.Name, &v.Text) }, "SELECT id, name, text FROM snippets ORDER BY name COLLATE NOCASE")
}

// SaveSnippet adds (ID 0) or changes a text.
func (s *Store) SaveSnippet(ctx context.Context, v Snippet) (int64, error) {
	if v.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO snippets (name, text) VALUES (?,?)", v.Name, v.Text))
	}
	return v.ID, changed(s.db.ExecContext(ctx, "UPDATE snippets SET name=?, text=? WHERE id=?", v.Name, v.Text, v.ID))
}

// DeleteSnippet removes a text.
func (s *Store) DeleteSnippet(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM snippets WHERE id = ?", id))
}

// Template is what a kind of ticket starts with.
type Template struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	ServiceID   int64  `json:"service_id"`
	Service     string `json:"service"`
	Checklist   string `json:"checklist"`
}

const templateSelect = "SELECT x.id, x.name, x.title, x.description, x.priority, COALESCE(x.service_id,0), COALESCE(v.name,''), x.checklist FROM templates x LEFT JOIN services v ON v.id = x.service_id "

func scanTemplate(row func(...any) error, v *Template) error {
	return row(&v.ID, &v.Name, &v.Title, &v.Description, &v.Priority, &v.ServiceID, &v.Service, &v.Checklist)
}

// Templates lists the templates by name.
func (s *Store) Templates(ctx context.Context) ([]Template, error) {
	return list(ctx, s.db, scanTemplate, templateSelect+"ORDER BY x.name COLLATE NOCASE")
}

// Template returns one.
func (s *Store) Template(ctx context.Context, id int64) (*Template, error) {
	return one(ctx, s.db, scanTemplate, templateSelect+"WHERE x.id = ?", id)
}

// SaveTemplate adds (ID 0) or changes a template. Tickets made of it stay as they are.
func (s *Store) SaveTemplate(ctx context.Context, v Template) (int64, error) {
	args := []any{v.Name, v.Title, v.Description, v.Priority, null(v.ServiceID), v.Checklist}
	if v.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO templates (name, title, description, priority, service_id, checklist) VALUES (?,?,?,?,?,?)", args...))
	}
	return v.ID, changed(s.db.ExecContext(ctx, "UPDATE templates SET name=?, title=?, description=?, priority=?, service_id=?, checklist=? WHERE id=?", append(args, v.ID)...))
}

// DeleteTemplate removes a template.
func (s *Store) DeleteTemplate(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM templates WHERE id = ?", id))
}

// --- absences ---

// AbsenceNames are the kinds of absences. Being ill is nobody's business: that is "away".
var AbsenceNames = map[string]string{"vacation": "Urlaub", "training": "Schulung", "away": "Abwesend"}

// Absence is a time somebody is not there, whole days.
type Absence struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	User   string `json:"user"`
	From   string `json:"from"`
	To     string `json:"to"` // included
	Kind   string `json:"kind"`
	Note   string `json:"note"`
}

const absenceSelect = "SELECT x.id, x.user_id, u.name, x.first, x.last, x.kind, x.note FROM absences x JOIN users u ON u.id = x.user_id "

func scanAbsence(row func(...any) error, v *Absence) error {
	return row(&v.ID, &v.UserID, &v.User, &v.From, &v.To, &v.Kind, &v.Note)
}

// Absences lists those that touch a period; user 0 = of everybody.
func (s *Store) Absences(ctx context.Context, from, to string, user int64) ([]Absence, error) {
	return list(ctx, s.db, scanAbsence, absenceSelect+"WHERE x.first <= ? AND x.last >= ? AND (? = 0 OR x.user_id = ?) ORDER BY x.first, u.name", to, from, user, user)
}

// Absence returns one.
func (s *Store) Absence(ctx context.Context, id int64) (*Absence, error) {
	return one(ctx, s.db, scanAbsence, absenceSelect+"WHERE x.id = ?", id)
}

// SaveAbsence adds (ID 0) or changes one.
func (s *Store) SaveAbsence(ctx context.Context, v Absence) (int64, error) {
	if v.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO absences (user_id, first, last, kind, note) VALUES (?,?,?,?,?)", v.UserID, v.From, v.To, v.Kind, v.Note))
	}
	return v.ID, changed(s.db.ExecContext(ctx, "UPDATE absences SET user_id=?, first=?, last=?, kind=?, note=? WHERE id=?", v.UserID, v.From, v.To, v.Kind, v.Note, v.ID))
}

// DeleteAbsence removes one.
func (s *Store) DeleteAbsence(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM absences WHERE id = ?", id))
}

// --- appointments and the customer ---

// Told notes that an appointment was mailed to the customer.
func (s *Store) Told(ctx context.Context, appointment int64) error {
	return changed(s.db.ExecContext(ctx, "UPDATE appointments SET told = ? WHERE id = ?", s.now().Unix(), appointment))
}

// Answers to an appointment.
const (
	AnswerYes   = "yes"
	AnswerOther = "other"
)

// AnswerAppointment is a contact's answer in the portal. Only what is still to come can be answered.
func (s *Store) AnswerAppointment(ctx context.Context, k *Contact, ticket, appointment int64, answer, wish string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ? AND "+theirs, append([]any{ticket}, k.theirs()...)...); err != nil {
			return err
		}
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		a, err := one(ctx, tx, scanAppointment, appointmentSelect+"WHERE a.id = ? AND a.ticket_id = ? AND a.day >= ? AND a.kind = 'visit'", appointment, ticket, s.now().Format(time.DateOnly))
		if err != nil {
			return err
		}
		if a.Answer == answer && a.Wish == wish {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE appointments SET answer = ?, answer_note = ? WHERE id = ?", answer, wish, a.ID); err != nil {
			return err
		}
		when := fmt.Sprintf("%s, %s bis %s Uhr", germanDay(a.Day), a.Start, a.End())
		e := Event{Kind: "event", Author: k.Name, Text: "Termin zugesagt: " + when}
		if answer == AnswerOther {
			e = Event{Kind: "portal", Author: k.Name + " <" + k.Email + ">", Text: strings.TrimSpace("Bitte ein anderer Termin statt " + when + ".\n\n" + wish)}
			if err := s.attention(ctx, tx, ticket); err != nil {
				return err
			}
		}
		if err := s.addEvent(ctx, tx, ticket, e); err != nil {
			return err
		}
		return s.addNotice(ctx, tx, NoticeAnswer, ticket, "")
	})
}

// --- calendar subscription ---

// SetCalendar lets a calendar program read a user's appointments with token, all: those of everybody.
// "" ends it. Only the hash is stored.
func (s *Store) SetCalendar(ctx context.Context, user int64, token string, all bool) error {
	var hash any
	if token != "" {
		hash = tokenHash(token)
	}
	return changed(s.db.ExecContext(ctx, "UPDATE users SET calendar = ?, calendar_all = ? WHERE id = ?", hash, all, user))
}

// Calendar says whether a user has a subscription, and for whom.
func (s *Store) Calendar(ctx context.Context, user int64) (on, all bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT calendar IS NOT NULL, calendar_all FROM users WHERE id = ?", user).Scan(&on, &all)
	return on, all, err
}

// CalendarUser returns the active user of a subscription.
func (s *Store) CalendarUser(ctx context.Context, token string) (u *User, all bool, err error) {
	if token == "" {
		return nil, false, ErrNotFound
	}
	var id int64
	err = s.db.QueryRowContext(ctx, "SELECT id, calendar_all FROM users WHERE calendar = ? AND active = 1", tokenHash(token)).Scan(&id, &all)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	u, err = s.User(ctx, id)
	return u, all, err
}
