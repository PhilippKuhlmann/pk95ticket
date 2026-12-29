package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"pk95ticket/internal/worktime"
)

// Week is when somebody works, from Monday on.
type Week [7]worktime.Shift

// Set reports whether anything is known about it.
func (w Week) Set() bool { return w != (Week{}) }

// Hours returns the working hours of a user.
func (s *Store) Hours(ctx context.Context, user int64) (w Week, err error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT hours FROM users WHERE id = ?", user).Scan(&raw); err != nil {
		return w, err
	}
	if raw == "" {
		return w, nil
	}
	return w, json.Unmarshal([]byte(raw), &w)
}

// SetHours changes them; a Week without any day off forgets them.
func (s *Store) SetHours(ctx context.Context, user int64, w Week) error {
	raw := []byte{}
	if w.Set() {
		var err error
		if raw, err = json.Marshal(w); err != nil {
			return err
		}
	}
	return changed(s.db.ExecContext(ctx, "UPDATE users SET hours = ? WHERE id = ?", string(raw), user))
}

// OtherTime is what somebody did in the working hours without a ticket: the office, a meeting, or a
// longer break. It only explains a gap. Nobody is charged for it, and no customer sees it.
type OtherTime struct {
	ID      int64  `json:"id"`
	UserID  int64  `json:"user_id"`
	Day     string `json:"day"`
	Start   string `json:"start"`
	Minutes int    `json:"minutes"`
	Note    string `json:"note"`
	Work    bool   `json:"work"` // false: a break
}

func scanOther(row func(...any) error, v *OtherTime) error {
	return row(&v.ID, &v.UserID, &v.Day, &v.Start, &v.Minutes, &v.Note, &v.Work)
}

const otherSelect = "SELECT id, user_id, day, start, minutes, note, work FROM other_times "

// OtherTime returns one.
func (s *Store) OtherTime(ctx context.Context, id int64) (*OtherTime, error) {
	return one(ctx, s.db, scanOther, otherSelect+"WHERE id = ?", id)
}

// SaveOtherTime adds (ID 0) or changes one.
func (s *Store) SaveOtherTime(ctx context.Context, v OtherTime) (int64, error) {
	if v.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO other_times (user_id, day, start, minutes, note, work) VALUES (?,?,?,?,?,?)", v.UserID, v.Day, v.Start, v.Minutes, v.Note, v.Work))
	}
	return v.ID, changed(s.db.ExecContext(ctx, "UPDATE other_times SET day = ?, start = ?, minutes = ?, note = ?, work = ? WHERE id = ?", v.Day, v.Start, v.Minutes, v.Note, v.Work, v.ID))
}

// DeleteOtherTime removes one.
func (s *Store) DeleteOtherTime(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM other_times WHERE id = ?", id))
}

// Kinds of blocks.
const (
	BlockTime  = "time"  // recorded on a ticket
	BlockOther = "other" // without a ticket
	BlockBreak = "break"
	BlockGap   = "gap" // working hours nobody knows anything about
)

// Block is a stretch of a day.
type Block struct {
	Kind     string `json:"kind"`
	From     int    `json:"from"` // minutes since midnight
	To       int    `json:"to"`
	ID       int64  `json:"id"`      // of the time or the other time
	Minutes  int    `json:"minutes"` // worked, without a pause in it
	TicketID int64  `json:"ticket_id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Customer string `json:"customer"`
	Note     string `json:"note"`
	Locked   bool   `json:"locked"` // handed over
	Work     bool   `json:"work"`   // of an other time
}

// Workday is what somebody did on a day, against the hours they should be there.
type Workday struct {
	Day    string         `json:"day"`
	Off    string         `json:"off"` // why there are no hours on it: a holiday, an absence
	Shift  worktime.Shift `json:"shift"`
	Target int            `json:"target"` // minutes
	Worked int            `json:"worked"` // on tickets and without
	Gap    int            `json:"gap"`
	Blocks []Block        `json:"blocks"`
}

const smallestGap = 10 // minutes: less is only the way to the printer

// Workdays looks for gaps in the recorded times of a user. Only the past has gaps, today up to now.
func (s *Store) Workdays(ctx context.Context, user int64, from, to string) ([]Workday, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	hours, err := s.Hours(ctx, user)
	if err != nil {
		return nil, err
	}
	now := s.now()
	first, err := time.ParseInLocation(time.DateOnly, from, now.Location())
	if err != nil {
		return nil, err
	}
	// what began the evening before may last into the first day
	times, err := s.Times(ctx, first.AddDate(0, 0, -1).Format(time.DateOnly), to, user, 0)
	if err != nil {
		return nil, err
	}
	others, err := list(ctx, s.db, scanOther, otherSelect+"WHERE user_id = ? AND day BETWEEN ? AND ? ORDER BY day, start, id", user, from, to)
	if err != nil {
		return nil, err
	}
	dates, err := s.Appointments(ctx, from, to, user)
	if err != nil {
		return nil, err
	}
	away, err := s.Absences(ctx, from, to, user)
	if err != nil {
		return nil, err
	}
	calendar, today := set.calendar(false), now.Format(time.DateOnly)
	out := []Workday{}
	for date := first; date.Format(time.DateOnly) <= to; date = date.AddDate(0, 0, 1) {
		day := date.Format(time.DateOnly)
		w := Workday{Day: day, Shift: hours[(int(date.Weekday())+6)%7], Blocks: []Block{}}
		if i := slices.IndexFunc(away, func(a Absence) bool { return a.From <= day && a.To >= day }); i >= 0 {
			w.Off = AbsenceNames[away[i].Kind]
		} else if name := worktime.Holiday(date); name != "" && set.Holidays {
			w.Off = name
		} else if calendar.Off[day] {
			w.Off = "Freier Tag"
		}
		if w.Off != "" {
			w.Shift = worktime.Shift{}
		}
		w.Target = w.Shift.Minutes()

		var taken []worktime.Range
		before := date.AddDate(0, 0, -1).Format(time.DateOnly)
		for _, x := range times {
			at := worktime.Minute(x.Start)
			end := at + x.Minutes + x.Pause
			b := Block{Kind: BlockTime, ID: x.ID, Minutes: x.Minutes, TicketID: x.TicketID, Number: x.Number, Title: x.Ticket, Customer: x.Customer, Note: x.Note, Locked: x.Locked}
			switch {
			case x.Day == day:
				b.From, b.To = at, min(end, 24*60)
				w.Worked += x.Minutes
			case x.Day == before && end > 24*60: // the rest of the night; its minutes count where it began
				b.From, b.To, b.Minutes = 0, end-24*60, 0
			default:
				continue
			}
			w.Blocks = append(w.Blocks, b)
			taken = append(taken, worktime.Range{From: b.From, To: b.To})
		}
		for _, x := range others {
			if x.Day != day {
				continue
			}
			at := worktime.Minute(x.Start)
			b := Block{Kind: BlockOther, ID: x.ID, From: at, To: min(at+x.Minutes, 24*60), Minutes: x.Minutes, Note: x.Note, Work: x.Work}
			if x.Work {
				w.Worked += x.Minutes
			}
			w.Blocks = append(w.Blocks, b)
			taken = append(taken, worktime.Range{From: b.From, To: b.To})
		}
		if w.Shift.BreakFrom != "" {
			w.Blocks = append(w.Blocks, Block{Kind: BlockBreak, From: worktime.Minute(w.Shift.BreakFrom), To: worktime.Minute(w.Shift.BreakTo)})
		}
		parts := w.Shift.Parts()
		if day >= today {
			until := now.Hour()*60 + now.Minute()
			if day > today {
				until = 0
			}
			for i := range parts {
				parts[i].To = min(parts[i].To, until)
			}
			parts = slices.DeleteFunc(parts, func(r worktime.Range) bool { return r.From >= r.To })
		}
		for _, g := range worktime.Gaps(parts, taken, smallestGap) {
			b := Block{Kind: BlockGap, From: g.From, To: g.To, Minutes: g.To - g.From}
			for _, a := range dates { // it was planned: that is probably what is missing
				if at := worktime.Minute(a.Start); a.Day == day && at < g.To && at+a.Minutes > g.From {
					b.TicketID, b.Number, b.Title, b.Customer = a.TicketID, a.Number, a.Title, a.Customer
					break
				}
			}
			w.Gap += b.Minutes
			w.Blocks = append(w.Blocks, b)
		}
		slices.SortStableFunc(w.Blocks, func(a, b Block) int { return a.From - b.From })
		out = append(out, w)
	}
	return out, nil
}
