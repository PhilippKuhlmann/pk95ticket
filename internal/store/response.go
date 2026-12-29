package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"pk95ticket/internal/worktime"
)

// SLA is what was agreed with a customer about response times.
type SLA struct {
	Minutes map[string]int `json:"minutes"` // by priority, 0 = none
	Always  bool           `json:"always"`  // around the clock instead of business hours
}

func (set Settings) calendar(always bool) worktime.Calendar {
	c := worktime.Calendar{Week: set.Hours, Holidays: set.Holidays, Always: always, Off: map[string]bool{}}
	for _, d := range set.DaysOff {
		c.Off[d] = true
	}
	return c
}

// respondBy is until when somebody has to react to a ticket, 0 = no such time. Maintenance has a due
// date instead, and the tickets of a project we have planned ourselves: nobody waits for an answer.
func (s *Store) respondBy(ctx context.Context, q querier, t Ticket, created int64) (int64, error) {
	if t.Source == "plan" || t.Source == "project" {
		return 0, nil
	}
	set, err := s.settings(ctx, q)
	if err != nil || !set.SLAOn {
		return 0, err
	}
	rule := SLA{Minutes: set.SLA}
	if t.CustomerID != 0 {
		c, err := one(ctx, q, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE id = ?", t.CustomerID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return 0, err
		}
		if err == nil && c.SLA != nil {
			rule = *c.SLA
		}
	}
	minutes := rule.Minutes[t.Priority]
	if minutes <= 0 {
		return 0, nil
	}
	by := set.calendar(rule.Always).Add(time.Unix(created, 0).In(s.now().Location()), minutes)
	if by.IsZero() {
		return 0, nil
	}
	return by.Unix(), nil
}

// respond notes the first reaction to a ticket.
func (s *Store) respond(ctx context.Context, tx *sql.Tx, ticket int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE tickets SET responded = ? WHERE id = ? AND responded IS NULL", s.now().Unix(), ticket)
	return err
}

// WarnResponses writes a notice for every ticket whose response time runs out or did, once each.
func (s *Store) WarnResponses(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		set, err := s.settings(ctx, tx)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		type late struct{ id, by int64 }
		due, err := list(ctx, tx, func(row func(...any) error, v *late) error { return row(&v.id, &v.by) }, `SELECT id, respond_by FROM tickets WHERE responded IS NULL
			AND respond_by IS NOT NULL AND status <> 'done' AND ((respond_warned = 0 AND respond_by <= ?) OR (respond_warned = 1 AND respond_by <= ?))`, now+int64(set.SLAWarn)*60, now)
		if err != nil {
			return err
		}
		for _, v := range due {
			kind, level := NoticeSoon, 1
			if v.by <= now {
				kind, level = NoticeMissed, 2
			}
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET respond_warned = ? WHERE id = ?", level, v.id); err != nil {
				return err
			}
			if err := s.addNotice(ctx, tx, kind, v.id, ""); err != nil {
				return err
			}
		}
		return nil
	})
}

// --- statistics ---

func byWork(rows []StatRow) {
	slices.SortStableFunc(rows, func(a, b StatRow) int {
		return cmp.Or(cmp.Compare(b.Worked, a.Worked), cmp.Compare(b.New, a.New), cmp.Compare(a.Name, b.Name))
	})
}

// StatRow are the numbers of one customer, person or month.
type StatRow struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	New     int    `json:"new"`
	Done    int    `json:"done"`
	Worked  int    `json:"worked"`  // minutes
	Charged int    `json:"charged"` // of them
}

// Response says how response times were kept with one priority.
type Response struct {
	Priority string `json:"priority"`
	Total    int    `json:"total"`
	Kept     int    `json:"kept"`
	Missed   int    `json:"missed"`
	Waiting  int    `json:"waiting"` // there is still time
	Average  int    `json:"average"` // business minutes until the reaction
}

// Stats are the numbers of a period.
type Stats struct {
	StatRow
	Customers []StatRow  `json:"customers"`
	Users     []StatRow  `json:"users"`
	Months    []StatRow  `json:"months"`
	Responses []Response `json:"responses"`
}

// Stats counts what happened from one day to another, both included.
func (s *Store) Stats(ctx context.Context, from, to string) (*Stats, error) {
	loc := s.now().Location()
	a, err := time.ParseInLocation(time.DateOnly, from, loc)
	if err != nil {
		return nil, err
	}
	b, err := time.ParseInLocation(time.DateOnly, to, loc)
	if err != nil {
		return nil, err
	}
	b = b.AddDate(0, 0, 1)
	out := &Stats{Customers: []StatRow{}, Users: []StatRow{}, Months: []StatRow{}, Responses: []Response{}}
	customers, users, months := map[int64]*StatRow{}, map[int64]*StatRow{}, map[string]*StatRow{}
	var order struct{ customers, users []int64 }
	of := func(m map[int64]*StatRow, keys *[]int64, id int64, name string) *StatRow {
		if m[id] == nil {
			m[id] = &StatRow{ID: id, Name: name}
			*keys = append(*keys, id)
		}
		return m[id]
	}
	for m := time.Date(a.Year(), a.Month(), 1, 0, 0, 0, 0, loc); m.Before(b) && len(out.Months) < 120; m = m.AddDate(0, 1, 0) {
		out.Months = append(out.Months, StatRow{Name: m.Format("2006-01")})
	}
	for i := range out.Months {
		months[out.Months[i].Name] = &out.Months[i]
	}
	month := func(name string) *StatRow {
		if months[name] == nil {
			return &StatRow{}
		}
		return months[name]
	}

	type ticket struct {
		customer, assignee        int64
		name, who, priority       string
		created, done, by, answer int64
		sla                       string
		isDone                    bool
	}
	tickets, err := list(ctx, s.db, func(row func(...any) error, t *ticket) error {
		return row(&t.customer, &t.name, &t.assignee, &t.who, &t.priority, &t.created, &t.done, &t.by, &t.answer, &t.sla, &t.isDone)
	}, `SELECT COALESCE(t.customer_id,0), COALESCE(c.name,''), COALESCE(t.assignee_id,0), COALESCE(u.name,''), t.priority, t.created, COALESCE(t.done,0),
		COALESCE(t.respond_by,0), COALESCE(t.responded,0), COALESCE(c.sla,''), t.status = 'done'
		FROM tickets t LEFT JOIN customers c ON c.id = t.customer_id LEFT JOIN users u ON u.id = t.assignee_id
		WHERE t.merged_into IS NULL AND (t.created BETWEEN ? AND ? OR t.done BETWEEN ? AND ?)`, a.Unix(), b.Unix()-1, a.Unix(), b.Unix()-1)
	if err != nil {
		return nil, err
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	responses, sums := map[string]*Response{}, map[string]int{}
	now := s.now().Unix()
	inside := func(at int64) bool { return at >= a.Unix() && at < b.Unix() }
	for _, t := range tickets {
		add := func(at int64, count func(r *StatRow)) {
			count(&out.StatRow)
			count(of(customers, &order.customers, t.customer, t.name))
			count(month(time.Unix(at, 0).In(loc).Format("2006-01")))
			if t.assignee != 0 {
				count(of(users, &order.users, t.assignee, t.who))
			}
		}
		if inside(t.created) {
			add(t.created, func(r *StatRow) { r.New++ })
		}
		if t.isDone && inside(t.done) {
			add(t.done, func(r *StatRow) { r.Done++ })
		}
		if t.by == 0 || !inside(t.created) {
			continue
		}
		r := responses[t.priority]
		if r == nil {
			r = &Response{Priority: t.priority}
			responses[t.priority] = r
		}
		r.Total++
		switch {
		case t.answer != 0 && t.answer <= t.by:
			r.Kept++
		case t.answer != 0 || now > t.by:
			r.Missed++
		default:
			r.Waiting++
		}
		if t.answer != 0 {
			var c Customer
			if err := scanSLA(t.sla, &c); err != nil {
				return nil, err
			}
			sums[t.priority] += set.calendar(c.SLA != nil && c.SLA.Always).Between(time.Unix(t.created, 0).In(loc), time.Unix(t.answer, 0).In(loc))
			r.Average++ // counted here, divided below
		}
	}
	for _, p := range []string{"urgent", "high", "normal", "low"} {
		if r := responses[p]; r != nil {
			if r.Average > 0 {
				r.Average = sums[p] / r.Average
			}
			out.Responses = append(out.Responses, *r)
		}
	}

	times, err := s.Times(ctx, from, to, 0, 0)
	if err != nil {
		return nil, err
	}
	for _, x := range times {
		for _, r := range []*StatRow{&out.StatRow, of(customers, &order.customers, x.CustomerID, x.Customer), of(users, &order.users, x.UserID, x.User), month(x.Day[:7])} {
			r.Worked += x.Minutes
			if x.Charged {
				r.Charged += x.Minutes
			}
		}
	}
	for _, id := range order.customers {
		out.Customers = append(out.Customers, *customers[id])
	}
	for _, id := range order.users {
		out.Users = append(out.Users, *users[id])
	}
	byWork(out.Customers)
	byWork(out.Users)
	return out, nil
}
