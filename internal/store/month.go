package store

import (
	"context"
	"time"

	"pk95ticket/internal/worktime"
)

// Month is what happened for a customer in a month, to show to them: no notes of ours, and no tickets
// that are hidden from them.
type Month struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	Customer *Customer     `json:"customer"`
	New      int           `json:"new"`
	Done     int           `json:"done"`
	Worked   int           `json:"worked"` // minutes
	Free     int           `json:"free"`   // of these not charged
	Tickets  []MonthTicket `json:"tickets"`
	Quota    *Quota        `json:"quota"`

	Hidden     int `json:"hidden"` // tickets left out, for the one who writes the report
	HiddenTime int `json:"hidden_time"`
}

// MonthTicket is a ticket in it.
type MonthTicket struct {
	Number  string `json:"number"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Created int64  `json:"created"`
	Done    int64  `json:"done"` // in this month, 0 = not
	Minutes int    `json:"minutes"`
	Times   []Time `json:"times"`
}

func (s *Store) monthOf(day time.Time) (first, next time.Time) {
	first = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, s.now().Location())
	return first, first.AddDate(0, 1, 0)
}

// CustomerMonth puts it together for the month a day is in.
func (s *Store) CustomerMonth(ctx context.Context, customer int64, day time.Time) (*Month, error) {
	first, next := s.monthOf(day)
	m := &Month{From: first.Format(time.DateOnly), To: next.AddDate(0, 0, -1).Format(time.DateOnly), Tickets: []MonthTicket{}}
	var err error
	if m.Customer, err = s.Customer(ctx, customer); err != nil {
		return nil, err
	}
	times, err := s.Times(ctx, m.From, m.To, 0, customer)
	if err != nil {
		return nil, err
	}
	perTicket := map[int64][]Time{}
	for i := len(times) - 1; i >= 0; i-- { // oldest first
		perTicket[times[i].TicketID] = append(perTicket[times[i].TicketID], times[i])
	}
	all, err := list(ctx, s.db, scanTicket, ticketSelect+"WHERE t.customer_id = ? AND t.merged_into IS NULL ORDER BY t.id", customer)
	if err != nil {
		return nil, err
	}
	inside := func(at int64) bool { return at >= first.Unix() && at < next.Unix() }
	for _, t := range all {
		done, mine := t.Status == StatusDone && inside(t.Done), perTicket[t.ID]
		if !inside(t.Created) && !done && len(mine) == 0 {
			continue
		}
		v := MonthTicket{Number: t.Number, Title: t.Title, Status: t.Status, Created: t.Created, Times: []Time{}}
		free := 0
		for _, x := range mine {
			v.Minutes += x.Minutes
			if x.Charged = x.Charged && t.Charge != ChargeNo; !x.Charged {
				free += x.Minutes
			}
			v.Times = append(v.Times, x)
		}
		if t.Hidden {
			m.Hidden, m.HiddenTime = m.Hidden+1, m.HiddenTime+v.Minutes
			continue
		}
		if done {
			v.Done = t.Done
			m.Done++
		}
		if inside(t.Created) {
			m.New++
		}
		m.Worked, m.Free = m.Worked+v.Minutes, m.Free+free
		m.Tickets = append(m.Tickets, v)
	}
	m.Quota, err = s.quotaUntil(ctx, customer, next.AddDate(0, 0, -1))
	return m, err
}

// quotaUntil is the quota as it was on a day, nil if there is none.
func (s *Store) quotaUntil(ctx context.Context, customer int64, day time.Time) (*Quota, error) {
	found, err := list(ctx, s.db, scanQuota, quotaSelect+"AND id = ?", customer)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	q := &found[0]
	q.at(day)
	return q, used(ctx, s.db, q, min(q.To, day.Format(time.DateOnly)))
}

// PersonMonth compares what somebody worked in a month with what they should.
type PersonMonth struct {
	UserID  int64          `json:"user_id"`
	User    string         `json:"user"`
	Set     bool           `json:"set"`    // working hours are known
	Target  int            `json:"target"` // minutes, up to yesterday if the month goes on
	Worked  int            `json:"worked"`
	Balance int            `json:"balance"` // more or less than that
	Whole   int            `json:"whole"`   // what the whole month asks for
	Gap     int            `json:"gap"`     // working hours nobody explained
	Away    map[string]int `json:"away"`    // days by kind of absence, only those with working hours
	Days    []PersonDay    `json:"days"`
}

// PersonDay is a day in it.
type PersonDay struct {
	Day    string `json:"day"`
	Off    string `json:"off"`
	Target int    `json:"target"`
	Worked int    `json:"worked"`
	First  string `json:"first"` // when work began and ended, "" = none
	Last   string `json:"last"`
	Counts bool   `json:"counts"` // over, so it is part of the sums
}

// PersonMonth puts it together for the month a day is in.
func (s *Store) PersonMonth(ctx context.Context, u User, day time.Time) (*PersonMonth, error) {
	first, next := s.monthOf(day)
	from, to := first.Format(time.DateOnly), next.AddDate(0, 0, -1).Format(time.DateOnly)
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	hours, err := s.Hours(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	days, err := s.Workdays(ctx, u.ID, from, to)
	if err != nil {
		return nil, err
	}
	away, err := s.Absences(ctx, from, to, u.ID)
	if err != nil {
		return nil, err
	}
	today, calendar := s.now().Format(time.DateOnly), set.calendar(false)
	m := &PersonMonth{UserID: u.ID, User: u.Name, Set: hours.Set(), Away: map[string]int{}, Days: []PersonDay{}}
	for i, w := range days {
		d := PersonDay{Day: w.Day, Off: w.Off, Target: w.Target, Worked: w.Worked, Counts: w.Day < today}
		begin, end := 24*60, 0
		for _, b := range w.Blocks {
			if (b.Kind == BlockTime && b.Minutes > 0) || (b.Kind == BlockOther && b.Work) {
				begin, end = min(begin, b.From), max(end, b.To)
			}
		}
		if end > 0 {
			d.First, d.Last = worktime.Clock(begin), worktime.Clock(end)
		}
		m.Whole += w.Target
		if d.Counts {
			m.Target, m.Worked, m.Gap = m.Target+w.Target, m.Worked+w.Worked, m.Gap+w.Gap
		}
		date := first.AddDate(0, 0, i)
		free := (set.Holidays && worktime.Holiday(date) != "") || calendar.Off[w.Day]
		if hours[(int(date.Weekday())+6)%7].From != "" && !free { // a free day costs no holiday
			for _, a := range away {
				if a.From <= w.Day && a.To >= w.Day {
					m.Away[a.Kind]++
					break
				}
			}
		}
		m.Days = append(m.Days, d)
	}
	m.Balance = m.Worked - m.Target
	return m, nil
}

// Earlier are the tickets of the same customer in the days before one was made. What we plan ourselves
// comes again by design and does not count.
func (s *Store) Earlier(ctx context.Context, t Ticket, days int) ([]Ticket, error) {
	if t.CustomerID == 0 || t.Source == "plan" || t.Source == "project" {
		return nil, nil
	}
	return list(ctx, s.db, scanTicket, ticketSelect+`WHERE t.customer_id = ? AND t.id <> ? AND t.created BETWEEN ? AND ? AND t.merged_into IS NULL
		AND t.source NOT IN ('plan','project') ORDER BY t.created DESC, t.id DESC LIMIT 500`, t.CustomerID, t.ID, t.Created-int64(days)*24*3600, t.Created)
}
