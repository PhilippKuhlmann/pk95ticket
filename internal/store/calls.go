package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strconv"
	"time"
)

// Call is a telephone call that becomes a new ticket (Ticket.ID 0) or goes into an open one. Later: it
// was no call, somebody records forgotten work for which there is no ticket yet.
type Call struct {
	Later    bool
	Ticket   Ticket
	Note     string // what was typed during the call
	Position Position
	Time     *Time // nil = no time
	Solved   bool  // on the telephone; only of a new ticket
}

// AddCall stores a call with its notes and its time in one step.
func (s *Store) AddCall(ctx context.Context, c Call, author string) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		t := c.Ticket
		if id = t.ID; id == 0 {
			t.Source, t.Status = "call", StatusNew
			made := "Aus einem Anruf angelegt"
			if c.Later {
				t.Source, made = "app", "Nachgetragen, mit der Zeit vom "+germanDay(c.Time.Day)
			}
			if id, err = s.insertTicket(ctx, tx, t); err != nil {
				return err
			}
			if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: made}); err != nil {
				return err
			}
			// somebody already spoke with them
			if err := s.respond(ctx, tx, id); err != nil {
				return err
			}
		} else {
			if err := unlocked(ctx, tx, id); err != nil {
				return err
			}
			if err := s.attention(ctx, tx, id); err != nil {
				return err
			}
			if err := s.respond(ctx, tx, id); err != nil {
				return err
			}
		}
		if c.Note != "" {
			if err := s.addEvent(ctx, tx, id, Event{Kind: "note", Author: author, Text: "Notizen vom Anruf\n\n" + c.Note}); err != nil {
				return err
			}
		}
		if c.Time != nil {
			position := c.Position.ID
			if position == 0 {
				c.Position.TicketID = id
				if position, err = savePosition(ctx, tx, c.Position); err != nil {
					return err
				}
			}
			c.Time.PositionID = position
			if _, err := insertTime(ctx, tx, *c.Time); err != nil {
				return err
			}
			if err := s.begin(ctx, tx, id, author); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET charge = '', charge_note = '' WHERE id = ?", id); err != nil {
				return err
			}
		}
		if !c.Solved || c.Ticket.ID != 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tickets SET status = 'done', done = ? WHERE id = ?", s.now().Unix(), id); err != nil {
			return err
		}
		how := ", am Telefon gelöst"
		if c.Later {
			how = ""
		}
		return s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: "Status: " + StatusNames[StatusDone] + how})
	})
	return id, err
}

// --- my day ---

// Gap is work that has no time yet: an appointment that is over, or a ticket that was done.
type Gap struct {
	TicketID int64  `json:"ticket_id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Customer string `json:"customer"`
	Day      string `json:"day"`
	Start    string `json:"start"`   // of the appointment, "" = a done ticket
	Minutes  int    `json:"minutes"` // of the appointment
}

const gapDays = 14

// Gaps are the days of the last two weeks on which a user seems to have forgotten a time.
func (s *Store) Gaps(ctx context.Context, user int64) ([]Gap, error) {
	now := s.now()
	from, today := now.AddDate(0, 0, -gapDays), now.Format(time.DateOnly)
	out, err := list(ctx, s.db, func(row func(...any) error, g *Gap) error {
		err := row(&g.TicketID, &g.Title, &g.Customer, &g.Day, &g.Start, &g.Minutes)
		g.Number = Number(g.TicketID)
		return err
	}, `SELECT t.id, t.title, COALESCE(c.name,''), a.day, a.start, a.minutes FROM appointments a JOIN tickets t ON t.id = a.ticket_id LEFT JOIN customers c ON c.id = t.customer_id
		WHERE a.user_id = ?1 AND a.day BETWEEN ?2 AND ?3 AND t.billed IS NULL AND t.merged_into IS NULL
		AND NOT EXISTS (SELECT 1 FROM times x JOIN positions p ON p.id = x.position_id WHERE p.ticket_id = t.id AND x.user_id = ?1 AND x.day = a.day)
		AND NOT EXISTS (SELECT 1 FROM no_times n WHERE n.user_id = ?1 AND n.ticket_id = t.id AND n.day = a.day)
		GROUP BY t.id, a.day
		UNION ALL
		SELECT t.id, t.title, COALESCE(c.name,''), CAST(t.done AS TEXT), '', 0 FROM tickets t LEFT JOIN customers c ON c.id = t.customer_id
		WHERE t.assignee_id = ?1 AND t.status = 'done' AND t.done >= ?4 AND t.billed IS NULL AND t.merged_into IS NULL
		AND NOT EXISTS (SELECT 1 FROM times x JOIN positions p ON p.id = x.position_id WHERE p.ticket_id = t.id)
		AND NOT EXISTS (SELECT 1 FROM appointments a WHERE a.ticket_id = t.id AND a.user_id = ?1 AND a.day BETWEEN ?2 AND ?3)
		AND NOT EXISTS (SELECT 1 FROM no_times n WHERE n.user_id = ?1 AND n.ticket_id = t.id)
`, user, from.Format(time.DateOnly), today, from.Unix())
	if err != nil {
		return nil, err
	}
	kept := []Gap{}
	for i, g := range out { // the day something was done, in our time zone
		if g.Start == "" {
			at, _ := strconv.ParseInt(g.Day, 10, 64)
			out[i].Day = time.Unix(at, 0).In(now.Location()).Format(time.DateOnly)
		}
	}
	slices.SortStableFunc(out, func(a, b Gap) int { return cmp.Or(cmp.Compare(b.Day, a.Day), cmp.Compare(a.Start, b.Start)) })
	for _, g := range out { // an appointment of today counts when it is over
		if g.Day == today && g.Start != "" && (Appointment{Start: g.Start, Minutes: g.Minutes}).End() > now.Format("15:04") {
			continue
		}
		kept = append(kept, g)
	}
	return kept, nil
}

// NoTime notes that there is nothing to record for a ticket on a day.
func (s *Store) NoTime(ctx context.Context, user, ticket int64, day string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO no_times (user_id, ticket_id, day) SELECT ?, id, ? FROM tickets WHERE id = ? ON CONFLICT DO NOTHING", user, day, ticket)
	return err
}
