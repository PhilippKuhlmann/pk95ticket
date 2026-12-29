package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pk95ticket/internal/billing"
)

// States of a ticket. "Billed" is no state of its own: a done ticket with a bill.
const (
	StatusNew     = "new"
	StatusOpen    = "open"
	StatusWaiting = "waiting"
	StatusDone    = "done"
)

// StatusNames are the German names, for the history.
var StatusNames = map[string]string{StatusNew: "Neu", StatusOpen: "In Arbeit", StatusWaiting: "Wartet", StatusDone: "Erledigt"}

// PriorityNames are the priorities with their German names.
var PriorityNames = map[string]string{"low": "Niedrig", "normal": "Normal", "high": "Hoch", "urgent": "Dringend"}

// firstNumber is added to the id: the first ticket is T-1001.
const firstNumber = 1000

// Number is the number people use for a ticket.
func Number(id int64) string { return fmt.Sprintf("T-%d", id+firstNumber) }

// IDOfNumber is the reverse for the digits of a number, 0 if it cannot be one.
func IDOfNumber(n int64) int64 { return max(n-firstNumber, 0) }

// Ticket is one order from the first message to the bill.
type Ticket struct {
	ID          int64  `json:"id"`
	Number      string `json:"number"`
	CustomerID  int64  `json:"customer_id"`
	Customer    string `json:"customer"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Priority    string `json:"priority"`
	AssigneeID  int64  `json:"assignee_id"`
	Assignee    string `json:"assignee"`
	Contact     string `json:"contact"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Due         string `json:"due"`    // YYYY-MM-DD
	Source      string `json:"source"` // app, mail or ai
	Created     int64  `json:"created"`
	Updated     int64  `json:"updated"`
	Done        int64  `json:"done"`
	Billed      int64  `json:"billed"`
	Minutes     int    `json:"minutes"`  // recorded
	Accepted    bool   `json:"accepted"` // checked by the dispatcher
	Charge      string `json:"charge"`   // decision whether it is charged
	ChargeNote  string `json:"charge_note"`
	HandoverID  int64  `json:"handover_id"`
	Suggested   bool   `json:"suggested"`  // the AI has a question ready
	PlanID      int64  `json:"plan_id"`    // the maintenance plan it comes from
	ContactID   int64  `json:"contact_id"` // who wrote it in the portal
	Hidden      bool   `json:"hidden"`     // not shown in the portal
	RespondBy   int64  `json:"respond_by"` // until when somebody has to react, 0 = no such time
	Responded   int64  `json:"responded"`
	Tasks       int    `json:"tasks"` // of the checklist
	TasksDone   int    `json:"tasks_done"`
	MergedInto  int64  `json:"merged_into"` // the ticket it went into, 0 = none
	Snooze      string `json:"snooze"`      // rests until this day, "" = does not
	SnoozeNote  string `json:"snooze_note"`
	Woken       int64  `json:"woken"`        // when it last came back
	SuggestKind string `json:"suggest_kind"` // of the mail that is ready, "" = none
	Planned     int    `json:"planned"`      // minutes it should take, 0 = nobody said
	ProjectID   int64  `json:"project_id"`
	Project     string `json:"project"`
}

const ticketSelect = `SELECT t.id, COALESCE(t.customer_id,0), COALESCE(c.name,''), t.title, t.description, t.status, t.priority,
	COALESCE(t.assignee_id,0), COALESCE(u.name,''), t.contact, t.email, t.phone, t.due, t.source, t.created, t.updated,
	COALESCE(t.done,0), COALESCE(t.billed,0),
	(SELECT COALESCE(SUM(x.minutes),0) FROM times x JOIN positions p ON p.id = x.position_id WHERE p.ticket_id = t.id),
	EXISTS (SELECT 1 FROM suggestions g WHERE g.ticket_id = t.id), t.accepted, t.charge, t.charge_note, COALESCE(t.handover_id,0),
	COALESCE(t.plan_id,0), COALESCE(t.contact_id,0), t.hidden, COALESCE(t.respond_by,0), COALESCE(t.responded,0),
	(SELECT COUNT(*) FROM tasks k WHERE k.ticket_id = t.id), (SELECT COUNT(k.done) FROM tasks k WHERE k.ticket_id = t.id), COALESCE(t.merged_into,0), t.snooze, t.snooze_note, t.woken,
	COALESCE((SELECT g.kind FROM suggestions g WHERE g.ticket_id = t.id),''), t.planned, COALESCE(t.project_id,0), COALESCE((SELECT p.title FROM projects p WHERE p.id = t.project_id),'')
	FROM tickets t LEFT JOIN customers c ON c.id = t.customer_id LEFT JOIN users u ON u.id = t.assignee_id `

func scanTicket(row func(...any) error, t *Ticket) error {
	err := row(&t.ID, &t.CustomerID, &t.Customer, &t.Title, &t.Description, &t.Status, &t.Priority, &t.AssigneeID, &t.Assignee,
		&t.Contact, &t.Email, &t.Phone, &t.Due, &t.Source, &t.Created, &t.Updated, &t.Done, &t.Billed, &t.Minutes, &t.Suggested, &t.Accepted, &t.Charge, &t.ChargeNote, &t.HandoverID,
		&t.PlanID, &t.ContactID, &t.Hidden, &t.RespondBy, &t.Responded, &t.Tasks, &t.TasksDone, &t.MergedInto, &t.Snooze, &t.SnoozeNote, &t.Woken, &t.SuggestKind, &t.Planned, &t.ProjectID, &t.Project)
	t.Number = Number(t.ID)
	return err
}

// words adds one condition per word of query: all have to be in expr.
func words(where string, args []any, query, expr string) (string, []any) {
	for _, w := range strings.Fields(query) {
		where += " AND instr(fold(" + expr + "), ?) > 0"
		args = append(args, strings.ToLower(w))
	}
	return where, args
}

// Filter narrows the list of tickets.
type Filter struct {
	Asleep   bool   // also those that rest; a search and the list of one customer always have them
	State    string // open (default), incoming, new, waiting, asleep, overdue, respond, suggested, done (not handed over), finished (all done), judge, ready, free, billed, all
	Query    string
	Customer int64
	Assignee int64 // -1 = nobody
	Limit    int
}

// Tickets lists tickets, the most urgent first; the finished ones by date.
func (s *Store) Tickets(ctx context.Context, f Filter) ([]Ticket, error) {
	where, args := "WHERE 1=1", []any{}
	order := "ORDER BY CASE t.priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'normal' THEN 2 ELSE 3 END, t.due = '', t.due, t.id"
	switch f.State {
	case "", "open":
		where += " AND t.status IN ('new','open','waiting')"
	case StatusNew, StatusWaiting:
		where += " AND t.status = ?"
		args = append(args, f.State)
	case "asleep":
		where += " AND t.snooze <> ''"
		order = "ORDER BY t.snooze, t.id"
	case "overdue":
		where += " AND t.status IN ('new','open','waiting') AND t.due <> '' AND t.due < ?"
		args = append(args, s.now().Format(time.DateOnly))
	case "respond": // nobody reacted yet
		where += " AND t.status <> 'done' AND t.responded IS NULL AND t.respond_by IS NOT NULL"
		order = "ORDER BY t.respond_by, t.id"
	case "suggested":
		where += " AND EXISTS (SELECT 1 FROM suggestions g WHERE g.ticket_id = t.id)"
	case "incoming":
		where += " AND t.accepted = 0 AND t.status <> 'done'"
	case "judge", "ready", "free": // done, by the decision about them
		where += " AND t.status = 'done' AND t.billed IS NULL AND t.charge = ?"
		args = append(args, map[string]string{"judge": ChargeOpen, "ready": ChargeYes, "free": ChargeNo}[f.State])
		order = "ORDER BY c.name COLLATE NOCASE, t.done, t.id"
	case StatusDone:
		where += " AND t.status = 'done' AND t.billed IS NULL"
		order = "ORDER BY t.done DESC, t.id DESC"
	case "finished": // done, handed over or not
		where += " AND t.status = 'done'"
		order = "ORDER BY t.done DESC, t.id DESC"
	case "billed":
		where += " AND t.billed IS NOT NULL"
		order = "ORDER BY t.billed DESC, t.id DESC"
	default:
		order = "ORDER BY t.id DESC"
	}
	if f.State != "all" {
		where += " AND t.merged_into IS NULL"
	}
	switch f.State {
	case "", "open", StatusNew, StatusWaiting:
		if !f.Asleep && f.Customer <= 0 && strings.TrimSpace(f.Query) == "" {
			where += " AND t.snooze = ''"
		}
	}
	if f.Customer > 0 {
		where += " AND t.customer_id = ?"
		args = append(args, f.Customer)
	}
	if f.Assignee > 0 {
		where += " AND t.assignee_id = ?"
		args = append(args, f.Assignee)
	} else if f.Assignee < 0 {
		where += " AND t.assignee_id IS NULL"
	}
	where, args = words(where, args, f.Query, fmt.Sprintf("'T-' || (t.id + %d) || ' ' || t.title || ' ' || COALESCE(c.name,'') || ' ' || t.contact || ' ' || t.email || ' ' || t.description", firstNumber))
	if f.Limit <= 0 {
		f.Limit = 500
	}
	return list(ctx, s.db, scanTicket, ticketSelect+where+" "+order+" LIMIT ?", append(args, f.Limit)...)
}

// Ticket returns one ticket.
func (s *Store) Ticket(ctx context.Context, id int64) (*Ticket, error) {
	return one(ctx, s.db, scanTicket, ticketSelect+"WHERE t.id = ?", id)
}

// Event is an entry of a ticket's history.
type Event struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"` // note, ai (written by the AI for us), mail or portal (from the customer), reply (to the customer) or event
	Author  string `json:"author"`
	Text    string `json:"text"`
	Created int64  `json:"created"`

	// a conversation with the AI
	Chat   []ChatMessage `json:"chat,omitempty"`
	Summed bool          `json:"summed"` // the text sums up all of it
	Solved int64         `json:"solved"` // the message that solved the problem, 0 = none
	summed int64
}

func (s *Store) addEvent(ctx context.Context, q querier, ticket int64, e Event) error {
	now := s.now().Unix()
	if _, err := q.ExecContext(ctx, "INSERT INTO events (ticket_id, kind, author, text, created) VALUES (?,?,?,?,?)",
		ticket, e.Kind, e.Author, e.Text, now); err != nil {
		return err
	}
	return changed(q.ExecContext(ctx, "UPDATE tickets SET updated = ? WHERE id = ?", now, ticket))
}

// AddNote adds a note to the history.
func (s *Store) AddNote(ctx context.Context, ticket int64, author, text string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		return s.addEvent(ctx, tx, ticket, Event{Kind: "note", Author: author, Text: text})
	})
}

// AddAIEntry adds what the AI wrote for the people in here.
func (s *Store) AddAIEntry(ctx context.Context, ticket int64, author, text string) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, ticket, Event{Kind: "ai", Author: author, Text: text}); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT MAX(id) FROM events WHERE ticket_id = ?", ticket).Scan(&id)
	})
	return id, err
}

// DeleteAIEntry removes one again. Everything else in the history stays for good.
// The files that were shown to the AI in it go too.
func (s *Store) DeleteAIEntry(ctx context.Context, id int64) error {
	var files []File
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var ticket int64
		err := tx.QueryRowContext(ctx, "SELECT ticket_id FROM events WHERE id = ? AND kind = 'ai'", id).Scan(&ticket)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		if files, err = list(ctx, tx, scanFile, fileSelect+"WHERE event_id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE event_id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM events WHERE id = ?", id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE tickets SET updated = ? WHERE id = ?", s.now().Unix(), ticket)
		return err
	})
	if err == nil {
		s.dropFiles(pathsOf(files))
	}
	return err
}

func (s *Store) insertTicket(ctx context.Context, q querier, t Ticket) (int64, error) {
	now := s.now().Unix()
	var done, responded any
	if t.Status == StatusDone {
		done = now
	}
	by, err := s.respondBy(ctx, q, t, now)
	if err != nil {
		return 0, err
	}
	if t.Status != StatusNew {
		by, responded = 0, now
	}
	return inserted(q.ExecContext(ctx, `INSERT INTO tickets (id, customer_id, title, description, status, priority, assignee_id, contact, email,
		phone, due, source, created, updated, done, accepted, plan_id, contact_id, hidden, respond_by, responded)
		VALUES (1 + MAX(COALESCE((SELECT MAX(id) FROM tickets),0), COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'ticket.last'),0)), ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, null(t.CustomerID), t.Title, t.Description, t.Status,
		t.Priority, null(t.AssigneeID), t.Contact, t.Email, t.Phone, t.Due, t.Source, now, now, done, t.Accepted, null(t.PlanID), null(t.ContactID), t.Hidden, null(by), responded))
}

// AddTicket stores a new ticket.
func (s *Store) AddTicket(ctx context.Context, t Ticket, author string) (id int64, err error) {
	return s.AddTicketWith(ctx, t, 0, nil, author)
}

// AddTicketWith stores a new ticket together with a service and a checklist.
func (s *Store) AddTicketWith(ctx context.Context, t Ticket, service int64, points []string, author string) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if id, err = s.insertTicket(ctx, tx, t); err != nil {
			return err
		}
		if err := plan(ctx, tx, id, service, points); err != nil {
			return err
		}
		return s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: "Ticket angelegt"})
	})
	return id, err
}

// UpdateTicket changes the fields of a ticket and writes to the history what people look for there.
func (s *Store) UpdateTicket(ctx context.Context, t Ticket, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		old, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ?", t.ID)
		if err != nil {
			return err
		}
		if old.Billed != 0 {
			return ErrLocked
		}
		if old.MergedInto != 0 {
			return ErrMerged
		}
		done := null(old.Done)
		if t.Status != old.Status {
			done = nil
			if t.Status == StatusDone {
				done = s.now().Unix()
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tickets SET customer_id=?, title=?, description=?, status=?, priority=?, assignee_id=?,
			contact=?, email=?, phone=?, due=?, done=?, hidden=?, updated=? WHERE id=?`, null(t.CustomerID), t.Title, t.Description, t.Status, t.Priority,
			null(t.AssigneeID), t.Contact, t.Email, t.Phone, t.Due, done, t.Hidden, s.now().Unix(), t.ID); err != nil {
			return err
		}
		if t.Status != StatusNew {
			if err := s.respond(ctx, tx, t.ID); err != nil {
				return err
			}
		} else if old.Responded == 0 && (t.Priority != old.Priority || t.CustomerID != old.CustomerID) {
			by, err := s.respondBy(ctx, tx, Ticket{Source: old.Source, Priority: t.Priority, CustomerID: t.CustomerID}, old.Created)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET respond_by = ?, respond_warned = 0 WHERE id = ?", null(by), t.ID); err != nil {
				return err
			}
		}
		if t.Status != old.Status || t.CustomerID != old.CustomerID {
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET charge = '', charge_note = '' WHERE id = ?", t.ID); err != nil {
				return err
			}
		}
		if t.CustomerID != old.CustomerID && old.ProjectID != 0 {
			if err := s.leaveProject(ctx, tx, t.ID, author); err != nil {
				return err
			}
		}
		if t.Status == StatusDone && old.Snooze != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET snooze = '', snooze_note = '' WHERE id = ?", t.ID); err != nil {
				return err
			}
		}
		if t.Status != StatusWaiting { // nobody is waited for
			if _, err := tx.ExecContext(ctx, "DELETE FROM suggestions WHERE ticket_id = ? AND kind = ?", t.ID, SuggestRemind); err != nil {
				return err
			}
		}
		if t.Status == StatusDone { // nothing left to ask
			if _, err := tx.ExecContext(ctx, "DELETE FROM suggestions WHERE ticket_id = ?", t.ID); err != nil {
				return err
			}
		}
		now, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ?", t.ID)
		if err != nil {
			return err
		}
		orNone := func(v string) string {
			if v == "" {
				return "niemand"
			}
			return v
		}
		for _, c := range []struct{ old, new, text string }{
			{old.Status, now.Status, "Status: " + StatusNames[now.Status]},
			{old.Priority, now.Priority, "Priorität: " + PriorityNames[now.Priority]},
			{old.Assignee, now.Assignee, "Zuständig: " + orNone(now.Assignee)},
			{old.Customer, now.Customer, "Kunde: " + orNone(now.Customer)},
		} {
			if c.old != c.new {
				if err := s.addEvent(ctx, tx, t.ID, Event{Kind: "event", Author: author, Text: c.text}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// DeleteTicket removes a ticket with everything on it, also what the AI was told about it. A billed
// one stays. The number is not used again: it stands in mails, and customers know it.
func (s *Store) DeleteTicket(ctx context.Context, id int64) error {
	var paths []string
	err := s.tx(ctx, func(tx *sql.Tx) (err error) {
		if err = unlocked(ctx, tx, id); err != nil {
			return err
		}
		if paths, err = list(ctx, tx, func(row func(...any) error, p *string) error { return row(p) }, "SELECT path FROM files WHERE ticket_id = ?", id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM ai_texts WHERE call_id IN (SELECT id FROM ai_log WHERE ticket_id = ?
			OR mail_id IN (SELECT id FROM mails WHERE ticket_id = ?))`, id, id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('ticket.last', (SELECT MAX(id) FROM tickets))
			ON CONFLICT (key) DO UPDATE SET value = MAX(CAST(value AS INTEGER), CAST(excluded.value AS INTEGER))`); err != nil {
			return err
		}
		return changed(tx.ExecContext(ctx, "DELETE FROM tickets WHERE id = ?", id))
	})
	if err == nil {
		s.dropFiles(paths)
	}
	return err
}

// unlocked reports ErrLocked for a billed ticket, ErrMerged for a merged one and ErrNotFound for none.
func unlocked(ctx context.Context, q querier, ticket int64) error {
	var billed, merged sql.NullInt64
	err := q.QueryRowContext(ctx, "SELECT billed, merged_into FROM tickets WHERE id = ?", ticket).Scan(&billed, &merged)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case billed.Valid:
		return ErrLocked
	case merged.Valid:
		return ErrMerged
	}
	return nil
}

// edit runs f if the ticket may change, and notes the change.
func (s *Store) edit(ctx context.Context, ticket int64, f func(tx *sql.Tx) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		if err := f(tx); err != nil {
			return err
		}
		// whatever was decided about the charge was about something else
		_, err := tx.ExecContext(ctx, "UPDATE tickets SET updated = ?, charge = '', charge_note = '' WHERE id = ?", s.now().Unix(), ticket)
		return err
	})
}

// Position is a service of a ticket. Name and interval are taken over from the catalog
// when it is added: later changes there leave the ticket alone.
type Position struct {
	ID        int64  `json:"id"`
	TicketID  int64  `json:"ticket_id"`
	ServiceID int64  `json:"service_id"`
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	Interval  int    `json:"interval"`
	Quantity  int64  `json:"quantity"` // thousandths, only flat
	Note      string `json:"note"`
	Billable  bool   `json:"billable"`
	Times     []Time `json:"times"`
}

const positionSelect = "SELECT id, ticket_id, COALESCE(service_id,0), name, unit, interval, quantity, note, billable FROM positions "

func scanPosition(row func(...any) error, p *Position) error {
	p.Times = []Time{}
	return row(&p.ID, &p.TicketID, &p.ServiceID, &p.Name, &p.Unit, &p.Interval, &p.Quantity, &p.Note, &p.Billable)
}

// Position returns one service of a ticket, without its times.
func (s *Store) Position(ctx context.Context, id int64) (*Position, error) {
	return one(ctx, s.db, scanPosition, positionSelect+"WHERE id = ?", id)
}

// AddPosition adds a service to a ticket together with its first times, all or nothing.
func (s *Store) AddPosition(ctx context.Context, p Position, times []Time, author string) (id int64, err error) {
	err = s.edit(ctx, p.TicketID, func(tx *sql.Tx) error {
		if id, err = savePosition(ctx, tx, p); err != nil {
			return err
		}
		for _, x := range times {
			x.PositionID = id
			if _, err := insertTime(ctx, tx, x); err != nil {
				return err
			}
		}
		if len(times) == 0 {
			return nil
		}
		return s.begin(ctx, tx, p.TicketID, author)
	})
	return id, err
}

func insertTime(ctx context.Context, q querier, x Time) (int64, error) {
	return inserted(q.ExecContext(ctx, "INSERT INTO times (position_id, user_id, day, start, minutes, pause, note, billable) VALUES (?,?,?,?,?,?,?,?)",
		x.PositionID, x.UserID, x.Day, x.Start, x.Minutes, x.Pause, x.Note, x.Billable))
}

// begin puts a new ticket in progress: that is what it is from its first time on.
func (s *Store) begin(ctx context.Context, tx *sql.Tx, ticket int64, author string) error {
	res, err := tx.ExecContext(ctx, "UPDATE tickets SET status = 'open' WHERE id = ? AND status = 'new'", ticket)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err := s.respond(ctx, tx, ticket); err != nil {
		return err
	}
	return s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: "Status: " + StatusNames[StatusOpen]})
}

// SavePosition adds (ID 0) or changes a service of a ticket.
func (s *Store) SavePosition(ctx context.Context, p Position) (id int64, err error) {
	err = s.edit(ctx, p.TicketID, func(tx *sql.Tx) error {
		id, err = savePosition(ctx, tx, p)
		return err
	})
	return id, err
}

func savePosition(ctx context.Context, q querier, p Position) (int64, error) {
	if p.ID == 0 {
		return inserted(q.ExecContext(ctx, `INSERT INTO positions (ticket_id, service_id, name, unit, interval, quantity, note, billable)
			VALUES (?,?,?,?,?,?,?,?)`, p.TicketID, null(p.ServiceID), p.Name, p.Unit, p.Interval, p.Quantity, p.Note, p.Billable))
	}
	return p.ID, changed(q.ExecContext(ctx, "UPDATE positions SET name=?, interval=?, quantity=?, note=?, billable=? WHERE id=? AND ticket_id=?",
		p.Name, p.Interval, p.Quantity, p.Note, p.Billable, p.ID, p.TicketID))
}

// DeletePosition removes a service; one with recorded times stays (ErrInUse).
func (s *Store) DeletePosition(ctx context.Context, p Position) error {
	return s.edit(ctx, p.TicketID, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM times WHERE position_id = ?", p.ID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrInUse
		}
		return changed(tx.ExecContext(ctx, "DELETE FROM positions WHERE id = ?", p.ID))
	})
}

// Time is a recorded working time.
type Time struct {
	ID         int64  `json:"id"`
	PositionID int64  `json:"position_id"`
	UserID     int64  `json:"user_id"`
	User       string `json:"user"`
	Day        string `json:"day"`     // YYYY-MM-DD
	Start      string `json:"start"`   // HH:MM
	Minutes    int    `json:"minutes"` // worked, without the pause
	Pause      int    `json:"pause"`
	Note       string `json:"note"`
	Billable   bool   `json:"billable"`
	Charged    bool   `json:"charged"` // billable, and its service too

	// where it belongs, for the overview of times
	TicketID   int64  `json:"ticket_id"`
	Number     string `json:"number"`
	Ticket     string `json:"ticket"`
	CustomerID int64  `json:"customer_id"`
	Customer   string `json:"customer"`
	Service    string `json:"service"`
	Locked     bool   `json:"locked"` // the ticket is billed
}

const timeSelect = `SELECT x.id, x.position_id, x.user_id, u.name, x.day, x.start, x.minutes, x.pause, x.note, x.billable, x.billable AND p.billable,
	t.id, t.title, COALESCE(t.customer_id,0), COALESCE(c.name,''), p.name, t.billed IS NOT NULL
	FROM times x JOIN positions p ON p.id = x.position_id JOIN tickets t ON t.id = p.ticket_id
	JOIN users u ON u.id = x.user_id LEFT JOIN customers c ON c.id = t.customer_id `

func scanTime(row func(...any) error, x *Time) error {
	err := row(&x.ID, &x.PositionID, &x.UserID, &x.User, &x.Day, &x.Start, &x.Minutes, &x.Pause, &x.Note, &x.Billable, &x.Charged,
		&x.TicketID, &x.Ticket, &x.CustomerID, &x.Customer, &x.Service, &x.Locked)
	x.Number = Number(x.TicketID)
	return err
}

// Time returns one recorded time.
func (s *Store) Time(ctx context.Context, id int64) (*Time, error) {
	return one(ctx, s.db, scanTime, timeSelect+"WHERE x.id = ?", id)
}

// Times lists the times of a period; user and customer 0 = all.
func (s *Store) Times(ctx context.Context, from, to string, user, customer int64) ([]Time, error) {
	return list(ctx, s.db, scanTime, timeSelect+`WHERE x.day BETWEEN ? AND ? AND (? = 0 OR x.user_id = ?) AND (? = 0 OR t.customer_id = ?)
		ORDER BY x.day DESC, x.start DESC, x.id DESC`, from, to, user, user, customer, customer)
}

// SaveTime adds (ID 0) or changes a time. With position.ID 0 the service is added to the ticket in
// the same step.
func (s *Store) SaveTime(ctx context.Context, x Time, position Position, author string) (id int64, err error) {
	err = s.edit(ctx, position.TicketID, func(tx *sql.Tx) error {
		x.PositionID = position.ID
		if position.ID == 0 {
			if x.PositionID, err = savePosition(ctx, tx, position); err != nil {
				return err
			}
		}
		if x.ID == 0 {
			id, err = insertTime(ctx, tx, x)
		} else {
			id, err = x.ID, changed(tx.ExecContext(ctx, "UPDATE times SET position_id=?, user_id=?, day=?, start=?, minutes=?, pause=?, note=?, billable=? WHERE id=?",
				x.PositionID, x.UserID, x.Day, x.Start, x.Minutes, x.Pause, x.Note, x.Billable, x.ID))
		}
		if err != nil {
			return err
		}
		return s.begin(ctx, tx, position.TicketID, author)
	})
	return id, err
}

// DeleteTime removes a time.
func (s *Store) DeleteTime(ctx context.Context, x Time) error {
	return s.edit(ctx, x.TicketID, func(tx *sql.Tx) error {
		return changed(tx.ExecContext(ctx, "DELETE FROM times WHERE id = ?", x.ID))
	})
}

// TicketMaterial is material used in a ticket, a copy of the article.
type TicketMaterial struct {
	ID         int64  `json:"id"`
	TicketID   int64  `json:"ticket_id"`
	MaterialID int64  `json:"material_id"`
	Number     string `json:"number"`
	Name       string `json:"name"`
	Unit       string `json:"unit"`
	Quantity   int64  `json:"quantity"` // thousandths
	Note       string `json:"note"`
	Billable   bool   `json:"billable"`
}

const ticketMaterialSelect = "SELECT id, ticket_id, COALESCE(material_id,0), number, name, unit, quantity, note, billable FROM ticket_materials "

func scanTicketMaterial(row func(...any) error, m *TicketMaterial) error {
	return row(&m.ID, &m.TicketID, &m.MaterialID, &m.Number, &m.Name, &m.Unit, &m.Quantity, &m.Note, &m.Billable)
}

// TicketMaterial returns one material of a ticket.
func (s *Store) TicketMaterial(ctx context.Context, id int64) (*TicketMaterial, error) {
	return one(ctx, s.db, scanTicketMaterial, ticketMaterialSelect+"WHERE id = ?", id)
}

// SaveTicketMaterial adds (ID 0) or changes a material of a ticket.
func (s *Store) SaveTicketMaterial(ctx context.Context, m TicketMaterial) (id int64, err error) {
	err = s.edit(ctx, m.TicketID, func(tx *sql.Tx) error {
		if m.ID == 0 {
			id, err = inserted(tx.ExecContext(ctx, `INSERT INTO ticket_materials (ticket_id, material_id, number, name, unit, quantity, note, billable)
				VALUES (?,?,?,?,?,?,?,?)`, m.TicketID, null(m.MaterialID), m.Number, m.Name, m.Unit, m.Quantity, m.Note, m.Billable))
			return err
		}
		id = m.ID
		return changed(tx.ExecContext(ctx, "UPDATE ticket_materials SET name=?, unit=?, quantity=?, note=?, billable=? WHERE id=? AND ticket_id=?",
			m.Name, m.Unit, m.Quantity, m.Note, m.Billable, m.ID, m.TicketID))
	})
	return id, err
}

// DeleteTicketMaterial removes a material from its ticket.
func (s *Store) DeleteTicketMaterial(ctx context.Context, m TicketMaterial) error {
	return s.edit(ctx, m.TicketID, func(tx *sql.Tx) error {
		return changed(tx.ExecContext(ctx, "DELETE FROM ticket_materials WHERE id = ?", m.ID))
	})
}

// File is an attachment of a ticket.
type File struct {
	ID       int64  `json:"id"`
	TicketID int64  `json:"ticket_id"`
	EventID  int64  `json:"event_id"` // the mail it came or went with, 0 = uploaded
	ChatID   int64  `json:"chat_id"`  // the line of a conversation with the AI it belongs to
	Name     string `json:"name"`
	Mime     string `json:"mime"`
	Size     int64  `json:"size"`
	Path     string `json:"-"` // inside files/
	Created  int64  `json:"created"`
}

const fileSelect = "SELECT id, ticket_id, COALESCE(event_id,0), COALESCE(chat_id,0), name, mime, size, path, created FROM files "

func scanFile(row func(...any) error, f *File) error {
	return row(&f.ID, &f.TicketID, &f.EventID, &f.ChatID, &f.Name, &f.Mime, &f.Size, &f.Path, &f.Created)
}

// Upload is a file on its way into a ticket.
type Upload struct {
	Name string
	Mime string
	Data []byte
}

// writeFiles puts the uploads on the disk under random names.
func (s *Store) writeFiles(uploads []Upload) ([]File, error) {
	var out []File
	for _, u := range uploads {
		f, err := os.CreateTemp(filepath.Join(s.dir, "files"), "f-*")
		if err != nil {
			return out, err
		}
		out = append(out, File{Name: u.Name, Mime: u.Mime, Size: int64(len(u.Data)), Path: filepath.Base(f.Name())})
		_, err = f.Write(u.Data)
		if err = errors.Join(err, f.Close()); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *Store) dropFiles(paths []string) {
	for _, p := range paths {
		_ = os.Remove(s.FilePath(p))
	}
}

func pathsOf(files []File) (out []string) {
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

// insertFiles attaches files. kind names the entry of the history they belong to, the latest of that
// kind; "" is none.
func (s *Store) insertFiles(ctx context.Context, q querier, ticket int64, kind string, files []File) error {
	for _, f := range files {
		if _, err := q.ExecContext(ctx, "INSERT INTO files (ticket_id, event_id, name, mime, size, path, created) VALUES (?,(SELECT MAX(id) FROM events WHERE ticket_id = ? AND kind = ?),?,?,?,?,?)",
			ticket, ticket, kind, f.Name, f.Mime, f.Size, f.Path, s.now().Unix()); err != nil {
			return err
		}
	}
	return nil
}

// AddFiles attaches files to a ticket.
func (s *Store) AddFiles(ctx context.Context, ticket int64, uploads []Upload) error {
	files, err := s.writeFiles(uploads)
	if err == nil {
		err = s.tx(ctx, func(tx *sql.Tx) error {
			if err := changed(tx.ExecContext(ctx, "UPDATE tickets SET updated = ? WHERE id = ?", s.now().Unix(), ticket)); err != nil {
				return err
			}
			return s.insertFiles(ctx, tx, ticket, "", files)
		})
	}
	if err != nil {
		s.dropFiles(pathsOf(files))
	}
	return err
}

// File returns one attachment.
func (s *Store) File(ctx context.Context, id int64) (*File, error) {
	return one(ctx, s.db, scanFile, fileSelect+"WHERE id = ?", id)
}

// FilePath is where an attachment lies.
func (s *Store) FilePath(path string) string {
	return filepath.Join(s.dir, "files", filepath.Base(path))
}

// DeleteFile removes an attachment.
func (s *Store) DeleteFile(ctx context.Context, f File) error {
	err := s.edit(ctx, f.TicketID, func(tx *sql.Tx) error {
		return changed(tx.ExecContext(ctx, "DELETE FROM files WHERE id = ?", f.ID))
	})
	if err == nil {
		s.dropFiles([]string{f.Path})
	}
	return err
}

// Detail is a ticket with everything on it.
type Detail struct {
	Ticket
	Positions    []Position       `json:"positions"`
	Materials    []TicketMaterial `json:"materials"`
	Events       []Event          `json:"events"`
	Files        []File           `json:"files"`
	Reports      []Report         `json:"reports"`
	Bill         billing.Result   `json:"bill"`
	Appointments []Appointment    `json:"appointments"`
	Reserved     int              `json:"reserved"` // minutes in the calendar that are still to come
	Checklist    []Task           `json:"checklist"`
	Quota        *Quota           `json:"quota"` // of the customer, null = none
	Links        []Link           `json:"links"`

	Suggestion *Suggestion `json:"suggestion"` // null = none
}

// Detail returns a ticket with everything on it, and its bill: the stored one if it is billed,
// otherwise computed with the rules of today.
func (s *Store) Detail(ctx context.Context, id int64) (*Detail, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	var d *Detail
	err = s.tx(ctx, func(tx *sql.Tx) (err error) {
		d, err = s.detail(ctx, tx, set, id)
		return err
	})
	return d, err
}

func (s *Store) detail(ctx context.Context, q querier, set Settings, id int64) (*Detail, error) {
	t, err := one(ctx, q, scanTicket, ticketSelect+"WHERE t.id = ?", id)
	if err != nil {
		return nil, err
	}
	d := &Detail{Ticket: *t}
	if d.Positions, err = list(ctx, q, scanPosition, positionSelect+"WHERE ticket_id = ? ORDER BY id", id); err != nil {
		return nil, err
	}
	all, err := list(ctx, q, scanTime, timeSelect+"WHERE p.ticket_id = ? ORDER BY x.day, x.start, x.id", id)
	if err != nil {
		return nil, err
	}
	for i := range d.Positions {
		for _, x := range all {
			if x.PositionID == d.Positions[i].ID {
				d.Positions[i].Times = append(d.Positions[i].Times, x)
			}
		}
	}
	if d.Materials, err = list(ctx, q, scanTicketMaterial, ticketMaterialSelect+"WHERE ticket_id = ? ORDER BY id", id); err != nil {
		return nil, err
	}
	if d.Events, err = list(ctx, q, func(row func(...any) error, e *Event) error {
		return row(&e.ID, &e.Kind, &e.Author, &e.Text, &e.Created, &e.summed, &e.Solved)
	}, "SELECT id, kind, author, text, created, chat_summed, chat_solved FROM events WHERE ticket_id = ? ORDER BY id DESC", id); err != nil {
		return nil, err
	}
	talk, err := list(ctx, q, scanChat, chatSelect+"JOIN events e ON e.id = m.event_id WHERE e.ticket_id = ? ORDER BY m.id", id)
	if err != nil {
		return nil, err
	}
	for i := range d.Events {
		for _, m := range talk {
			if m.EventID == d.Events[i].ID {
				d.Events[i].Chat = append(d.Events[i].Chat, m)
				d.Events[i].Summed = d.Events[i].summed >= m.ID
			}
		}
	}
	if d.Files, err = list(ctx, q, scanFile, fileSelect+"WHERE ticket_id = ? ORDER BY id", id); err != nil {
		return nil, err
	}
	for i := range d.Events {
		withFiles(d.Events[i].Chat, d.Files)
	}
	if d.Reports, err = list(ctx, q, scanReport, "SELECT id, ticket_id, signer, created FROM reports WHERE ticket_id = ? ORDER BY id DESC", id); err != nil {
		return nil, err
	}
	if d.Appointments, err = list(ctx, q, scanAppointment, appointmentSelect+"WHERE a.ticket_id = ? ORDER BY a.day, a.start", id); err != nil {
		return nil, err
	}
	now := s.now().Format("2006-01-02 15:04")
	for _, a := range d.Appointments {
		if a.Day+" "+a.Start > now {
			d.Reserved += a.Minutes
		}
	}
	if d.Checklist, err = list(ctx, q, scanTask, taskSelect+"WHERE ticket_id = ? ORDER BY id", id); err != nil {
		return nil, err
	}
	if d.Links, err = linked(ctx, q, id); err != nil {
		return nil, err
	}
	if d.Quota, err = s.quota(ctx, q, t.CustomerID); err != nil {
		return nil, err
	}
	if t.Suggested {
		if d.Suggestion, err = one(ctx, q, scanSuggestion, "SELECT kind, recipient, missing, text, created FROM suggestions WHERE ticket_id = ?", id); err != nil {
			return nil, err
		}
	}
	if t.Billed != 0 {
		var raw string
		if err := q.QueryRowContext(ctx, "SELECT bill FROM tickets WHERE id = ?", id).Scan(&raw); err != nil {
			return nil, err
		}
		return d, json.Unmarshal([]byte(raw), &d.Bill)
	}
	rules := billing.Rules{Interval: set.Interval, Grouping: billing.Grouping(set.Grouping)}
	if t.CustomerID != 0 {
		c, err := one(ctx, q, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE id = ?", t.CustomerID)
		if err != nil {
			return nil, err
		}
		rules.CustomerInterval = c.Interval
		if c.Grouping != "" {
			rules.Grouping = billing.Grouping(c.Grouping)
		}
	}
	d.Bill = bill(rules, d)
	return d, nil
}

func bill(rules billing.Rules, d *Detail) billing.Result {
	var services []billing.Service
	for _, p := range d.Positions {
		v := billing.Service{ServiceID: p.ServiceID, Name: p.Name, Unit: p.Unit, Interval: p.Interval, Quantity: p.Quantity, Billable: p.Billable}
		for _, x := range p.Times {
			v.Times = append(v.Times, billing.Time{Day: x.Day, Minutes: x.Minutes, Billable: x.Billable})
		}
		services = append(services, v)
	}
	var materials []billing.Material
	for _, m := range d.Materials {
		materials = append(materials, billing.Material{Number: m.Number, Name: m.Name, Unit: m.Unit, Quantity: m.Quantity, Billable: m.Billable})
	}
	return billing.Compute(rules, services, materials)
}

// Report is a work report the customer signed. It keeps what the ticket looked like then.
type Report struct {
	ID       int64  `json:"id"`
	TicketID int64  `json:"ticket_id"`
	Signer   string `json:"signer"`
	Created  int64  `json:"created"`

	Signature []byte          `json:"signature,omitempty"` // PNG
	Data      json.RawMessage `json:"data,omitempty"`
}

func scanReport(row func(...any) error, r *Report) error {
	return row(&r.ID, &r.TicketID, &r.Signer, &r.Created)
}

// AddReport stores a signed report. build makes its content from the ticket as it is now.
func (s *Store) AddReport(ctx context.Context, ticket int64, signer string, signature []byte, author string, build func(d *Detail) (any, error)) (id int64, err error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return 0, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		d, err := s.detail(ctx, tx, set, ticket)
		if err != nil {
			return err
		}
		content, err := build(d)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(content)
		if err != nil {
			return err
		}
		if id, err = inserted(tx.ExecContext(ctx, "INSERT INTO reports (ticket_id, signer, signature, data, created) VALUES (?,?,?,?,?)",
			ticket, signer, signature, string(raw), s.now().Unix())); err != nil {
			return err
		}
		return s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: "Arbeitsbericht unterschrieben von " + signer})
	})
	return id, err
}

// Report returns a signed report with its content.
func (s *Store) Report(ctx context.Context, id int64) (*Report, error) {
	return one(ctx, s.db, func(row func(...any) error, r *Report) error {
		var data string
		err := row(&r.ID, &r.TicketID, &r.Signer, &r.Created, &r.Signature, &data)
		r.Data = json.RawMessage(data)
		return err
	}, "SELECT id, ticket_id, signer, created, signature, data FROM reports WHERE id = ?", id)
}

// Counts are the numbers of the overview.
type Counts struct {
	New        int `json:"new"`
	Open       int `json:"open"`
	Waiting    int `json:"waiting"`
	Overdue    int `json:"overdue"`
	Respond    int `json:"respond"` // nobody reacted yet
	Late       int `json:"late"`    // and the time for it is over
	Mine       int `json:"mine"`
	Unassigned int `json:"unassigned"`
	Incoming   int `json:"incoming"` // not checked yet
	Judge      int `json:"judge"`    // done, nobody decided about the charge
	Ready      int `json:"ready"`    // to hand over
	NoCustomer int `json:"no_customer"`
	MailsBad   int `json:"mails_bad"`
	Suggested  int `json:"suggested"`
	Asleep     int `json:"asleep"`
	Today      int `json:"today"` // minutes of the user
	Week       int `json:"week"`
}

// Counts counts for the overview of a user.
func (s *Store) Counts(ctx context.Context, user int64) (Counts, error) {
	var c Counts
	now := s.now()
	today := now.Format(time.DateOnly)
	monday := now.AddDate(0, 0, -(int(now.Weekday())+6)%7).Format(time.DateOnly)
	err := s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(status='new' AND snooze=''),0), COALESCE(SUM(status='open' AND snooze=''),0), COALESCE(SUM(status='waiting' AND snooze=''),0),
		COALESCE(SUM(status<>'done' AND due<>'' AND due<?),0), COALESCE(SUM(status<>'done' AND responded IS NULL AND respond_by IS NOT NULL),0),
		COALESCE(SUM(status<>'done' AND responded IS NULL AND respond_by<?),0), COALESCE(SUM(status<>'done' AND snooze='' AND assignee_id=?),0),
		COALESCE(SUM(status<>'done' AND snooze='' AND assignee_id IS NULL),0), COALESCE(SUM(status<>'done' AND accepted=0),0),
		COALESCE(SUM(status='done' AND billed IS NULL AND charge=''),0), COALESCE(SUM(status='done' AND billed IS NULL AND charge='yes'),0),
		COALESCE(SUM(status<>'done' AND customer_id IS NULL),0), COALESCE(SUM(snooze<>''),0),
		(SELECT COUNT(*) FROM mails WHERE state='pending' AND attempts>0), (SELECT COUNT(*) FROM suggestions),
		(SELECT COALESCE(SUM(minutes),0) FROM times WHERE user_id=? AND day=?),
		(SELECT COALESCE(SUM(minutes),0) FROM times WHERE user_id=? AND day BETWEEN ? AND ?) FROM tickets WHERE merged_into IS NULL`,
		today, now.Unix(), user, user, today, user, monday, today).
		Scan(&c.New, &c.Open, &c.Waiting, &c.Overdue, &c.Respond, &c.Late, &c.Mine, &c.Unassigned, &c.Incoming, &c.Judge, &c.Ready, &c.NoCustomer, &c.Asleep, &c.MailsBad, &c.Suggested, &c.Today, &c.Week)
	return c, err
}
