package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
)

// --- checklist of a ticket ---

// Task is a point of a ticket's checklist.
type Task struct {
	ID       int64  `json:"id"`
	TicketID int64  `json:"ticket_id"`
	Text     string `json:"text"`
	Done     int64  `json:"done"`   // when, 0 = open
	Author   string `json:"author"` // who ticked it
}

const taskSelect = "SELECT id, ticket_id, text, COALESCE(done,0), author FROM tasks "

func scanTask(row func(...any) error, k *Task) error {
	return row(&k.ID, &k.TicketID, &k.Text, &k.Done, &k.Author)
}

// Task returns one point.
func (s *Store) Task(ctx context.Context, id int64) (*Task, error) {
	return one(ctx, s.db, scanTask, taskSelect+"WHERE id = ?", id)
}

func insertTasks(ctx context.Context, q querier, ticket int64, points []string) error {
	for _, p := range points {
		if _, err := q.ExecContext(ctx, "INSERT INTO tasks (ticket_id, text) VALUES (?,?)", ticket, p); err != nil {
			return err
		}
	}
	return nil
}

// plan gives a new ticket a service of the catalog, without times yet, and a checklist.
func plan(ctx context.Context, q querier, ticket, service int64, points []string) error {
	if service != 0 {
		v, err := one(ctx, q, scanService, "SELECT "+serviceColumns+" FROM services WHERE id = ?", service)
		if err != nil {
			return err
		}
		if _, err := savePosition(ctx, q, Position{TicketID: ticket, ServiceID: v.ID, Name: v.Name, Unit: v.Unit, Interval: v.Interval, Quantity: map[string]int64{"flat": 1000}[v.Unit], Billable: true}); err != nil {
			return err
		}
	}
	return insertTasks(ctx, q, ticket, points)
}

// AddTasks adds points to a ticket's checklist.
func (s *Store) AddTasks(ctx context.Context, ticket int64, points []string) error {
	return s.edit(ctx, ticket, func(tx *sql.Tx) error { return insertTasks(ctx, tx, ticket, points) })
}

// SetTask ticks a point or opens it again.
func (s *Store) SetTask(ctx context.Context, k Task, done bool, author string) error {
	return s.edit(ctx, k.TicketID, func(tx *sql.Tx) error {
		if !done {
			return changed(tx.ExecContext(ctx, "UPDATE tasks SET done = NULL, author = '' WHERE id = ?", k.ID))
		}
		if err := changed(tx.ExecContext(ctx, "UPDATE tasks SET done = ?, author = ? WHERE id = ?", s.now().Unix(), author, k.ID)); err != nil {
			return err
		}
		return s.begin(ctx, tx, k.TicketID, author)
	})
}

// DeleteTask removes a point.
func (s *Store) DeleteTask(ctx context.Context, k Task) error {
	return s.edit(ctx, k.TicketID, func(tx *sql.Tx) error {
		return changed(tx.ExecContext(ctx, "DELETE FROM tasks WHERE id = ?", k.ID))
	})
}

// Points are the lines of a checklist without marks and empty ones.
func Points(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*•")); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// --- maintenance plans ---

// Plan makes a ticket again and again, for example for the monthly maintenance of a server.
type Plan struct {
	ID          int64  `json:"id"`
	CustomerID  int64  `json:"customer_id"`
	Customer    string `json:"customer"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	AssigneeID  int64  `json:"assignee_id"`
	Assignee    string `json:"assignee"`
	ServiceID   int64  `json:"service_id"`
	Service     string `json:"service"`
	Unit        string `json:"unit"` // week or month
	Step        int    `json:"step"` // every so many
	Next        string `json:"next"` // the day the next ticket is due
	Lead        int    `json:"lead"` // its ticket is made that many days before
	Checklist   string `json:"checklist"`
	Active      bool   `json:"active"`
	LastID      int64  `json:"last_id"` // the latest ticket
	LastNumber  string `json:"last_number"`
	LastStatus  string `json:"last_status"`

	anchor int // the day of the month it was planned for: the 31st stays the 31st after a February
}

const planSelect = `SELECT p.id, p.customer_id, c.name, p.title, p.description, p.priority, COALESCE(p.assignee_id,0), COALESCE(u.name,''),
	COALESCE(p.service_id,0), COALESCE(v.name,''), p.unit, p.step, p.next, p.anchor, p.lead, p.checklist, p.active,
	COALESCE((SELECT MAX(id) FROM tickets WHERE plan_id = p.id),0), COALESCE((SELECT status FROM tickets WHERE plan_id = p.id ORDER BY id DESC LIMIT 1),''),
	COALESCE((SELECT number FROM tickets WHERE plan_id = p.id ORDER BY id DESC LIMIT 1),'')
	FROM plans p JOIN customers c ON c.id = p.customer_id LEFT JOIN users u ON u.id = p.assignee_id LEFT JOIN services v ON v.id = p.service_id `

func scanPlan(row func(...any) error, p *Plan) error {
	return row(&p.ID, &p.CustomerID, &p.Customer, &p.Title, &p.Description, &p.Priority, &p.AssigneeID, &p.Assignee, &p.ServiceID, &p.Service,
		&p.Unit, &p.Step, &p.Next, &p.anchor, &p.Lead, &p.Checklist, &p.Active, &p.LastID, &p.LastStatus, &p.LastNumber)
}

// Plans lists the plans, the next one first.
func (s *Store) Plans(ctx context.Context) ([]Plan, error) {
	return list(ctx, s.db, scanPlan, planSelect+"ORDER BY p.active DESC, p.next, c.name COLLATE NOCASE")
}

// SavePlan adds (ID 0) or changes a plan.
func (s *Store) SavePlan(ctx context.Context, p Plan) (int64, error) {
	d, err := time.Parse(time.DateOnly, p.Next)
	if err != nil {
		return 0, err
	}
	args := []any{p.CustomerID, p.Title, p.Description, p.Priority, null(p.AssigneeID), null(p.ServiceID), p.Unit, p.Step, p.Next, p.Lead, p.Checklist, p.Active}
	if p.ID == 0 {
		return inserted(s.db.ExecContext(ctx, `INSERT INTO plans (customer_id, title, description, priority, assignee_id, service_id, unit, step, next, lead, checklist, active, anchor)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, append(args, d.Day())...))
	}
	return p.ID, changed(s.db.ExecContext(ctx, `UPDATE plans SET customer_id=?, title=?, description=?, priority=?, assignee_id=?, service_id=?, unit=?, step=?,
		anchor = CASE WHEN next = ? THEN anchor ELSE ? END, next=?, lead=?, checklist=?, active=? WHERE id=?`, slices.Concat(args[:8], []any{p.Next, d.Day()}, args[8:], []any{p.ID})...))
}

// DeletePlan removes a plan; its tickets stay.
func (s *Store) DeletePlan(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM plans WHERE id = ?", id))
}

// after is the day of the plan that follows day.
func (p Plan) after(day string) string {
	d, _ := time.Parse(time.DateOnly, day)
	if p.Unit == "week" {
		return d.AddDate(0, 0, 7*p.Step).Format(time.DateOnly)
	}
	first := time.Date(d.Year(), d.Month()+time.Month(p.Step), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(p.anchor, last)-1).Format(time.DateOnly)
}

// RunPlans makes the tickets that are due by now and returns how many. After a long time without the
// program there is one ticket per plan, not one for every missed date.
func (s *Store) RunPlans(ctx context.Context) (int, error) {
	due, err := list(ctx, s.db, scanPlan, planSelect+"WHERE p.active = 1 AND c.archived = 0 AND p.next <= date(?, '+' || p.lead || ' days')", s.now().Format(time.DateOnly))
	if err != nil {
		return 0, err
	}
	for i, p := range due {
		if _, err := s.RunPlan(ctx, p.ID, "PK95 Ticket", false); err != nil {
			return i, err
		}
	}
	return len(due), nil
}

// RunPlan makes the next ticket of a plan. now: also before its time.
func (s *Store) RunPlan(ctx context.Context, planID int64, author string, now bool) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		p, err := one(ctx, tx, scanPlan, planSelect+"WHERE p.id = ?", planID)
		if err != nil {
			return err
		}
		today := s.now()
		if !now && p.Next > today.AddDate(0, 0, p.Lead).Format(time.DateOnly) {
			return nil // somebody was faster
		}
		day, next := p.Next, p.after(p.Next)
		for next <= today.Format(time.DateOnly) {
			day, next = next, p.after(next)
		}
		c, err := one(ctx, tx, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE id = ?", p.CustomerID)
		if err != nil {
			return err
		}
		if id, err = s.insertTicket(ctx, tx, Ticket{CustomerID: p.CustomerID, Title: p.Title, Description: p.Description, Status: StatusNew, Priority: p.Priority, AssigneeID: p.AssigneeID,
			Contact: c.Contact, Email: c.Email, Phone: c.Phone, Due: day, Source: "plan", Accepted: true, PlanID: p.ID}); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: "Aus dem Wartungsplan angelegt"}); err != nil {
			return err
		}
		if err := plan(ctx, tx, id, p.ServiceID, Points(p.Checklist)); err != nil {
			return err
		}
		if err := s.addNotice(ctx, tx, NoticeNew, id, ""); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE plans SET next = ? WHERE id = ?", next, p.ID)
		return err
	})
	return id, err
}

// --- hours of a contract ---

// Quota is how much of a customer's hours is used in the current period.
type Quota struct {
	CustomerID int64  `json:"customer_id"`
	Customer   string `json:"customer"`
	Period     string `json:"period"` // month, quarter or year
	From       string `json:"from"`
	To         string `json:"to"`
	Minutes    int    `json:"minutes"`
	Used       int    `json:"used"` // worked and charged, not rounded
}

func (q *Quota) at(now time.Time) {
	y, m := now.Year(), now.Month()
	months := 1
	switch q.Period {
	case "quarter":
		m, months = (m-1)/3*3+1, 3
	case "year":
		m, months = time.January, 12
	}
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	q.From, q.To = first.Format(time.DateOnly), first.AddDate(0, months, -1).Format(time.DateOnly)
}

func (s *Store) usage(ctx context.Context, db querier, q *Quota) error {
	q.at(s.now())
	return used(ctx, db, q, q.To)
}

// used counts what is used of a quota up to a day.
func used(ctx context.Context, db querier, q *Quota, to string) error {
	return db.QueryRowContext(ctx, `SELECT COALESCE(SUM(x.minutes),0) FROM times x JOIN positions p ON p.id = x.position_id JOIN tickets t ON t.id = p.ticket_id
		WHERE t.customer_id = ? AND x.day BETWEEN ? AND ? AND x.billable = 1 AND p.billable = 1 AND t.charge <> 'no'`, q.CustomerID, q.From, to).Scan(&q.Used)
}

func scanQuota(row func(...any) error, q *Quota) error {
	return row(&q.CustomerID, &q.Customer, &q.Period, &q.Minutes)
}

const quotaSelect = "SELECT id, name, quota_period, quota FROM customers WHERE quota > 0 AND archived = 0 "

// Quotas are those of all customers with a contract.
func (s *Store) Quotas(ctx context.Context) ([]Quota, error) {
	out, err := list(ctx, s.db, scanQuota, quotaSelect+"ORDER BY name COLLATE NOCASE")
	for i := range out {
		if err == nil {
			err = s.usage(ctx, s.db, &out[i])
		}
	}
	return out, err
}

// Quota is that of one customer, nil if there is none.
func (s *Store) Quota(ctx context.Context, customer int64) (*Quota, error) {
	return s.quota(ctx, s.db, customer)
}

// quota is that of one customer, nil if there is none.
func (s *Store) quota(ctx context.Context, db querier, customer int64) (*Quota, error) {
	found, err := list(ctx, db, scanQuota, quotaSelect+"AND id = ?", customer)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], s.usage(ctx, db, &found[0])
}
