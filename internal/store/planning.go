package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"pk95ticket/internal/billing"
	"pk95ticket/internal/worktime"
)

// --- dispatch ---

// AcceptTicket notes that the dispatcher checked a ticket that came in.
func (s *Store) AcceptTicket(ctx context.Context, id int64, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE tickets SET accepted = 1 WHERE id = ? AND accepted = 0", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // somebody was faster
		}
		return s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: "Geprüft und angenommen"})
	})
}

// Kinds of appointments.
const (
	Visit = "visit" // agreed with the customer
	Work  = "work"  // reserved for working on a ticket: the customer does not know of it
)

// Appointment is a time agreed with a customer, or reserved for work.
type Appointment struct {
	Kind     string `json:"kind"`
	ID       int64  `json:"id"`
	TicketID int64  `json:"ticket_id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Customer string `json:"customer"`
	Address  string `json:"address"`
	UserID   int64  `json:"user_id"`
	User     string `json:"user"`
	Day      string `json:"day"`
	Start    string `json:"start"`
	Minutes  int    `json:"minutes"`
	Note     string `json:"note"`
	Done     bool   `json:"done"`   // the ticket is
	Told     int64  `json:"told"`   // when it was mailed to the customer
	Answer   string `json:"answer"` // of the customer: yes, other (another time) or ""
	Wish     string `json:"wish"`   // what they wrote
}

const appointmentSelect = `SELECT a.kind, a.id, a.ticket_id, t.title, COALESCE(c.name,''), TRIM(COALESCE(c.street || ', ' || c.zip || ' ' || c.city,''), ', '),
	a.user_id, u.name, a.day, a.start, a.minutes, a.note, t.status = 'done', COALESCE(a.told,0), a.answer, a.answer_note
	FROM appointments a JOIN tickets t ON t.id = a.ticket_id JOIN users u ON u.id = a.user_id LEFT JOIN customers c ON c.id = t.customer_id `

func scanAppointment(row func(...any) error, a *Appointment) error {
	err := row(&a.Kind, &a.ID, &a.TicketID, &a.Title, &a.Customer, &a.Address, &a.UserID, &a.User, &a.Day, &a.Start, &a.Minutes, &a.Note, &a.Done, &a.Told, &a.Answer, &a.Wish)
	a.Number = Number(a.TicketID)
	return err
}

// End is when it is over, HH:MM.
func (a Appointment) End() string {
	t, _ := time.Parse("15:04", a.Start)
	return t.Add(time.Duration(a.Minutes) * time.Minute).Format("15:04")
}

// Appointments lists those of a period; user 0 = of everybody.
func (s *Store) Appointments(ctx context.Context, from, to string, user int64) ([]Appointment, error) {
	return list(ctx, s.db, scanAppointment, appointmentSelect+"WHERE a.day BETWEEN ? AND ? AND (? = 0 OR a.user_id = ?) ORDER BY a.day, a.start, u.name", from, to, user, user)
}

// CustomerAppointments are those with a customer that are still to come.
func (s *Store) CustomerAppointments(ctx context.Context, customer int64) ([]Appointment, error) {
	return list(ctx, s.db, scanAppointment, appointmentSelect+"WHERE t.customer_id = ? AND a.kind = 'visit' AND a.day >= ? ORDER BY a.day, a.start LIMIT 10", customer, s.now().Format(time.DateOnly))
}

// Appointment returns one.
func (s *Store) Appointment(ctx context.Context, id int64) (*Appointment, error) {
	return one(ctx, s.db, scanAppointment, appointmentSelect+"WHERE a.id = ?", id)
}

// Overlapping are the other appointments the same person has at that time.
func (s *Store) Overlapping(ctx context.Context, a Appointment) ([]Appointment, error) {
	day, err := s.Appointments(ctx, a.Day, a.Day, a.UserID)
	return slices.DeleteFunc(day, func(b Appointment) bool {
		return b.ID == a.ID || b.Done || b.Start >= a.End() || a.Start >= b.End()
	}), err
}

func germanDay(iso string) string {
	d, _ := time.Parse(time.DateOnly, iso)
	return [...]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}[d.Weekday()] + " " + d.Format("02.01.2006")
}

// SaveAppointment adds (ID 0) or changes one. A ticket without anybody responsible gets the person.
func (s *Store) SaveAppointment(ctx context.Context, a Appointment, author string) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, a.TicketID); err != nil {
			return err
		}
		var name string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM users WHERE id = ?", a.UserID).Scan(&name); err != nil {
			return err
		}
		if a.Kind == "" {
			a.Kind = Visit
		}
		text, again := "Termin: ", "Termin geändert: "
		if a.Kind == Work {
			text, again = "Zeit eingeplant: ", "Eingeplante Zeit geändert: "
		}
		if id = a.ID; id == 0 {
			id, err = inserted(tx.ExecContext(ctx, "INSERT INTO appointments (kind, ticket_id, user_id, day, start, minutes, note, created) VALUES (?,?,?,?,?,?,?,?)", a.Kind, a.TicketID, a.UserID, a.Day, a.Start, a.Minutes, a.Note, s.now().Unix()))
		} else {
			text = again
			err = changed(tx.ExecContext(ctx, `UPDATE appointments SET told = CASE WHEN day = ?2 AND start = ?3 AND minutes = ?4 THEN told END,
				answer = CASE WHEN day = ?2 AND start = ?3 AND minutes = ?4 THEN answer ELSE '' END, user_id = ?1, day = ?2, start = ?3, minutes = ?4, note = ?5
				WHERE id = ?6 AND ticket_id = ?7`, a.UserID, a.Day, a.Start, a.Minutes, a.Note, a.ID, a.TicketID))
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tickets SET assignee_id = ? WHERE id = ? AND assignee_id IS NULL", a.UserID, a.TicketID); err != nil {
			return err
		}
		if a.Kind == Visit { // nobody has told the customer about reserved time
			if err := s.respond(ctx, tx, a.TicketID); err != nil {
				return err
			}
		}
		return s.addEvent(ctx, tx, a.TicketID, Event{Kind: "event", Author: author, Text: fmt.Sprintf("%s%s, %s bis %s, %s", text, germanDay(a.Day), a.Start, a.End(), name)})
	})
	return id, err
}

// DeleteAppointment cancels one.
func (s *Store) DeleteAppointment(ctx context.Context, a Appointment, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, "DELETE FROM appointments WHERE id = ?", a.ID)); err != nil {
			return err
		}
		text := "Termin abgesagt"
		if a.Kind == Work {
			text = "Eingeplante Zeit entfernt"
		}
		return s.addEvent(ctx, tx, a.TicketID, Event{Kind: "event", Author: author, Text: fmt.Sprintf(text+": %s, %s, %s", germanDay(a.Day), a.Start, a.User)})
	})
}

// Plan notes how long a ticket should take, 0 = nobody knows.
func (s *Store) Plan(ctx context.Context, ticket int64, minutes int, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		var old int
		if err := tx.QueryRowContext(ctx, "SELECT planned FROM tickets WHERE id = ?", ticket).Scan(&old); err != nil || old == minutes {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tickets SET planned = ? WHERE id = ?", minutes, ticket); err != nil {
			return err
		}
		text := fmt.Sprintf("Geplanter Aufwand: %d:%02d Std.", minutes/60, minutes%60)
		if minutes == 0 {
			text = "Geplanter Aufwand entfernt"
		}
		return s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: text})
	})
}

// Slot is a stretch of a day in which somebody is free.
type Slot struct {
	Day     string `json:"day"`
	Start   string `json:"start"`
	Minutes int    `json:"minutes"`
}

const (
	slotDays = 45 // to look ahead
	slotStep = 15 // minutes: nobody begins at 9:07
)

// Free lists when a user has nothing to do in the own working hours, or without any in the business
// hours, from a day on, at least that many
// minutes in one piece. It leaves out absences and what is planned.
func (s *Store) Free(ctx context.Context, user int64, from string, least int) ([]Slot, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	first, err := time.ParseInLocation(time.DateOnly, from, now.Location())
	if err != nil {
		return nil, err
	}
	until := first.AddDate(0, 0, slotDays).Format(time.DateOnly)
	busy, err := s.Appointments(ctx, from, until, user)
	if err != nil {
		return nil, err
	}
	away, err := s.Absences(ctx, from, until, user)
	if err != nil {
		return nil, err
	}
	own, err := s.Hours(ctx, user)
	if err != nil {
		return nil, err
	}
	hours, out, minute := set.calendar(false), []Slot{}, worktime.Minute
	if own.Set() { // open whenever somebody is there; holidays and days off stay
		for i, v := range own {
			hours.Week[i] = worktime.Span{From: v.From, To: v.To}
		}
	}
	for i := range slotDays {
		date := first.AddDate(0, 0, i)
		day := date.Format(time.DateOnly)
		open, ok := hours.Open(date)
		if !ok || slices.ContainsFunc(away, func(a Absence) bool { return a.From <= day && a.To >= day }) {
			continue
		}
		at, end := minute(open.From), minute(open.To)
		if day < now.Format(time.DateOnly) {
			continue
		}
		if day == now.Format(time.DateOnly) {
			at = max(at, now.Hour()*60+now.Minute())
		}
		add := func(to int) {
			at = (at + slotStep - 1) / slotStep * slotStep
			if to-at >= least {
				out = append(out, Slot{Day: day, Start: fmt.Sprintf("%02d:%02d", at/60, at%60), Minutes: to - at})
			}
		}
		var taken []worktime.Range
		for _, b := range busy {
			if b.Day == day && !b.Done {
				taken = append(taken, worktime.Range{From: minute(b.Start), To: minute(b.Start) + b.Minutes})
			}
		}
		if v := own[(int(date.Weekday())+6)%7]; v.BreakFrom != "" {
			taken = append(taken, worktime.Range{From: minute(v.BreakFrom), To: minute(v.BreakTo)})
		}
		slices.SortFunc(taken, func(a, b worktime.Range) int { return a.From - b.From })
		for _, b := range taken {
			add(min(b.From, end))
			at = max(at, b.To)
		}
		add(end)
	}
	return out, nil
}

// --- deciding what is charged ---

// Decisions about a done ticket.
const (
	ChargeOpen = ""
	ChargeYes  = "yes"
	ChargeNo   = "no"
	ChargeBack = "back" // to the technician, only a request and never stored
)

// Decision says whether a ticket is charged, and what in it is not.
type Decision struct {
	Charge       string  `json:"charge"`
	Note         string  `json:"note"`
	OffTimes     []int64 `json:"off_times"`
	OffPositions []int64 `json:"off_positions"`
	OffMaterials []int64 `json:"off_materials"`
}

// ErrNotDone: only a done ticket can be judged or handed over.
var ErrNotDone = errors.New("ticket is not done")

// Judge stores a decision with everything that belongs to it, in one step.
func (s *Store) Judge(ctx context.Context, id int64, d Decision, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, id); err != nil {
			return err
		}
		var status string
		if err := tx.QueryRowContext(ctx, "SELECT status FROM tickets WHERE id = ?", id).Scan(&status); err != nil {
			return err
		}
		if status != StatusDone {
			return ErrNotDone
		}
		text := map[string]string{ChargeYes: "Abrechenbar", ChargeNo: "Nicht abrechenbar", ChargeOpen: "Entscheidung zur Abrechnung zurückgenommen", ChargeBack: "Zurück zur Bearbeitung"}[d.Charge]
		if d.Note != "" {
			text += ": " + d.Note
		}
		if d.Charge == ChargeBack {
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET status = 'open', done = NULL, charge = '', charge_note = '' WHERE id = ?", id); err != nil {
				return err
			}
			return s.addEvent(ctx, tx, id, Event{Kind: "note", Author: author, Text: text})
		}
		if d.Charge == ChargeYes {
			for _, q := range []struct {
				all, off string
				ids      []int64
			}{
				{"UPDATE times SET billable = 1 WHERE position_id IN (SELECT id FROM positions WHERE ticket_id = ?)", "UPDATE times SET billable = 0 WHERE position_id IN (SELECT id FROM positions WHERE ticket_id = ?) AND id = ?", d.OffTimes},
				{"UPDATE positions SET billable = 1 WHERE ticket_id = ?", "UPDATE positions SET billable = 0 WHERE ticket_id = ? AND id = ?", d.OffPositions},
				{"UPDATE ticket_materials SET billable = 1 WHERE ticket_id = ?", "UPDATE ticket_materials SET billable = 0 WHERE ticket_id = ? AND id = ?", d.OffMaterials},
			} {
				if _, err := tx.ExecContext(ctx, q.all, id); err != nil {
					return err
				}
				for _, one := range q.ids {
					if _, err := tx.ExecContext(ctx, q.off, id, one); err != nil {
						return err
					}
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tickets SET charge = ?, charge_note = ? WHERE id = ?", d.Charge, d.Note, id); err != nil {
			return err
		}
		return s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: text})
	})
}

// --- handing over ---

// HandoverNumber is the number people use for a hand-over.
func HandoverNumber(id int64) string { return fmt.Sprintf("Ü-%d", id+firstNumber) }

// HandoverTicket is a ticket in a hand-over.
type HandoverTicket struct {
	ID     int64  `json:"id"`
	Number string `json:"number"`
	Title  string `json:"title"`
	Done   int64  `json:"done"`
}

// HandoverLine is a line with what was done for it.
type HandoverLine struct {
	billing.Line
	Work string `json:"work"`
}

// Handover are the joined tickets of one customer, as they went to the billing system.
type Handover struct {
	ID             int64            `json:"id"`
	Number         string           `json:"number"`
	Created        int64            `json:"created"`
	Author         string           `json:"author"`
	Undone         int64            `json:"undone"` // taken back; the number is not used again
	CustomerID     int64            `json:"customer_id"`
	Customer       string           `json:"customer"`
	CustomerNumber string           `json:"customer_number"`
	Mode           string           `json:"mode"`
	Tickets        []HandoverTicket `json:"tickets"`
	Lines          []HandoverLine   `json:"lines"`
	Worked         int              `json:"worked"`
	Billed         int              `json:"billed"`
}

// ErrNoCustomer: a ticket without a customer cannot be charged to anybody.
var ErrNoCustomer = errors.New("ticket has no customer")

// workOf joins what was done under a service, each text once.
func workOf(d *Detail, service string) string {
	var out []string
	for _, p := range d.Positions {
		if p.Name != service || !p.Billable {
			continue
		}
		for _, x := range p.Times {
			if note := strings.Join(strings.Fields(x.Note), " "); note != "" && x.Billable && !slices.Contains(out, note) {
				out = append(out, note)
			}
		}
	}
	return strings.Join(out, "; ")
}

// joinTickets makes one hand-over per customer of the tickets.
func (s *Store) joinTickets(ctx context.Context, q querier, set Settings, ids []int64, mode string) ([]*Handover, map[int64]*Detail, error) {
	var out []*Handover
	details := map[int64]*Detail{}
	results := map[int64][]billing.Result{}
	for _, id := range ids {
		if details[id] != nil {
			continue
		}
		d, err := s.detail(ctx, q, set, id)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case d.Billed != 0:
			return nil, nil, ErrLocked
		case d.Status != StatusDone || d.Charge != ChargeYes:
			return nil, nil, ErrNotDone
		case d.CustomerID == 0:
			return nil, nil, ErrNoCustomer
		}
		details[id] = d
		i := slices.IndexFunc(out, func(h *Handover) bool { return h.CustomerID == d.CustomerID })
		if i < 0 {
			c, err := one(ctx, q, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE id = ?", d.CustomerID)
			if err != nil {
				return nil, nil, err
			}
			i = len(out)
			out = append(out, &Handover{CustomerID: c.ID, Customer: c.Name, CustomerNumber: c.Number, Mode: mode, Lines: []HandoverLine{}})
		}
		h := out[i]
		h.Tickets = append(h.Tickets, HandoverTicket{d.ID, d.Number, d.Title, d.Done})
		results[h.CustomerID] = append(results[h.CustomerID], d.Bill)
	}
	for _, h := range out {
		joined := billing.Join(results[h.CustomerID], mode == billing.RoundTotal)
		h.Worked, h.Billed = joined.Worked, joined.Billed
		for _, l := range joined.Lines {
			line := HandoverLine{Line: l}
			if l.Kind == billing.Hour {
				var work []string
				for _, t := range h.Tickets {
					if w := workOf(details[t.ID], l.Name); w != "" {
						if len(h.Tickets) > 1 {
							w = t.Number + ": " + w
						}
						work = append(work, w)
					}
				}
				line.Work = strings.Join(work, " | ")
			}
			h.Lines = append(h.Lines, line)
		}
	}
	return out, details, nil
}

// PreviewHandover shows what a hand-over would contain.
func (s *Store) PreviewHandover(ctx context.Context, ids []int64, mode string) (out []*Handover, err error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		out, _, err = s.joinTickets(ctx, tx, set, ids, mode)
		return err
	})
	return out, err
}

// HandOver joins the tickets, one hand-over per customer, and freezes them. All or none.
func (s *Store) HandOver(ctx context.Context, ids []int64, mode, author string) (out []*Handover, err error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var details map[int64]*Detail
		if out, details, err = s.joinTickets(ctx, tx, set, ids, mode); err != nil {
			return err
		}
		now := s.now().Unix()
		for _, h := range out {
			h.Created, h.Author = now, author
			raw, err := json.Marshal(h)
			if err != nil {
				return err
			}
			if h.ID, err = inserted(tx.ExecContext(ctx, "INSERT INTO handovers (customer_id, created, author, data) VALUES (?,?,?,?)", h.CustomerID, now, author, string(raw))); err != nil {
				return err
			}
			h.Number = HandoverNumber(h.ID)
			for _, t := range h.Tickets {
				bill, err := json.Marshal(details[t.ID].Bill)
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "UPDATE tickets SET billed = ?, bill = ?, handover_id = ? WHERE id = ?", now, string(bill), h.ID, t.ID); err != nil {
					return err
				}
				if err := s.addEvent(ctx, tx, t.ID, Event{Kind: "event", Author: author, Text: "Übergeben mit " + h.Number}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return out, err
}

func scanHandover(row func(...any) error, h *Handover) error {
	var raw string
	var id, undone int64
	if err := row(&id, &undone, &raw); err != nil {
		return err
	}
	err := json.Unmarshal([]byte(raw), h)
	h.ID, h.Number, h.Undone = id, HandoverNumber(id), undone
	return err
}

// Handovers lists them, the latest first; customer 0 = all.
func (s *Store) Handovers(ctx context.Context, customer int64) ([]Handover, error) {
	return list(ctx, s.db, scanHandover, "SELECT id, COALESCE(undone,0), data FROM handovers WHERE ? = 0 OR customer_id = ? ORDER BY id DESC LIMIT 500", customer, customer)
}

// Handover returns one.
func (s *Store) Handover(ctx context.Context, id int64) (*Handover, error) {
	return one(ctx, s.db, scanHandover, "SELECT id, COALESCE(undone,0), data FROM handovers WHERE id = ?", id)
}

// TakeBack undoes a hand-over: its tickets can be changed and handed over again.
func (s *Store) TakeBack(ctx context.Context, id int64, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, "UPDATE handovers SET undone = ? WHERE id = ? AND undone IS NULL", s.now().Unix(), id)); err != nil {
			return err
		}
		tickets, err := list(ctx, tx, func(row func(...any) error, t *int64) error { return row(t) }, "SELECT id FROM tickets WHERE handover_id = ?", id)
		if err != nil {
			return err
		}
		for _, t := range tickets {
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET billed = NULL, bill = NULL, handover_id = NULL WHERE id = ?", t); err != nil {
				return err
			}
			if err := s.addEvent(ctx, tx, t, Event{Kind: "event", Author: author, Text: "Übergabe " + HandoverNumber(id) + " zurückgenommen"}); err != nil {
				return err
			}
		}
		return nil
	})
}
