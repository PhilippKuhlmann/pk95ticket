package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T, now string) (*Store, func(string)) {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	set := func(v string) {
		at, err := time.ParseInLocation("2006-01-02 15:04", v, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		st.now = func() time.Time { return at }
	}
	set(now)
	return st, set
}

func TestPlans(t *testing.T) {
	st, at := open(t, "2027-01-20 08:00")
	ctx := context.Background()
	c, err := st.SaveCustomer(ctx, Customer{Name: "Kunde"})
	if err != nil {
		t.Fatal(err)
	}
	p := Plan{CustomerID: c, Title: "Wartung", Priority: "normal", Unit: "month", Step: 1, Next: "2027-01-31", Lead: 7, Active: true}
	if p.ID, err = st.SavePlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	run := func(want int, next string) {
		t.Helper()
		if _, err := st.RunPlans(ctx); err != nil {
			t.Fatal(err)
		}
		list, err := st.Tickets(ctx, Filter{State: "all"})
		plans, err2 := st.Plans(ctx)
		if err != nil || err2 != nil || len(list) != want || plans[0].Next != next {
			t.Errorf("%d tickets, next %s, want %d, %s (%v, %v)", len(list), plans[0].Next, want, next, err, err2)
		}
	}
	run(0, "2027-01-31") // too early
	at("2027-01-24 08:00")
	run(1, "2027-02-28")
	run(1, "2027-02-28") // not twice
	at("2027-02-21 00:01")
	run(2, "2027-03-31") // the 31st is not forgotten in February
	at("2027-07-15 08:00")
	run(3, "2027-07-31") // months without the program are one ticket
	if list, _ := st.Tickets(ctx, Filter{State: "all"}); list[0].Due != "2027-06-30" {
		t.Errorf("due: %s", list[0].Due)
	}
	p.Active = false
	p.Next = "2027-07-31"
	if _, err := st.SavePlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	at("2027-12-01 08:00")
	run(3, "2027-07-31") // stopped
	if (Plan{Unit: "week", Step: 2}).after("2027-02-20") != "2027-03-06" {
		t.Error("weeks")
	}
}

func TestResponseTimes(t *testing.T) {
	st, at := open(t, "2026-12-28 16:30") // a Monday
	ctx := context.Background()
	set, _ := st.Settings(ctx)
	add := func(priority, status string) int64 {
		t.Helper()
		id, err := st.AddTicket(ctx, Ticket{Title: "x", Priority: priority, Status: status, Source: "mail"}, "x")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	get := func(id int64) *Ticket {
		t.Helper()
		v, err := st.Ticket(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	clock := func(v int64) string { return time.Unix(v, 0).UTC().Format("02 15:04") }
	if get(add("urgent", StatusNew)).RespondBy != 0 {
		t.Error("switched off")
	}
	set.SLAOn = true
	if err := st.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	a, b := add("urgent", StatusNew), add("urgent", StatusNew)
	if clock(get(a).RespondBy) != "29 08:30" {
		t.Errorf("until %s", clock(get(a).RespondBy))
	}
	if v := get(add("urgent", StatusOpen)); v.RespondBy != 0 || v.Responded == 0 {
		t.Error("whoever starts right away has reacted")
	}
	v := get(b)
	v.Priority = "high"
	if err := st.UpdateTicket(ctx, *v, "x"); err != nil || clock(get(b).RespondBy) != "29 11:30" {
		t.Errorf("another priority: %s, %v", clock(get(b).RespondBy), err)
	}
	warned := func(want ...string) {
		t.Helper()
		if err := st.WarnResponses(ctx); err != nil {
			t.Fatal(err)
		}
		list, _ := st.Notices(ctx)
		if len(list) != len(want) {
			t.Fatalf("notices: %+v, want %v", list, want)
		}
		for i, n := range list {
			if n.Kind != want[i] {
				t.Errorf("notices: %+v, want %v", list, want)
			}
		}
	}
	warned()
	at("2026-12-29 08:05")
	warned(NoticeSoon)
	warned(NoticeSoon)
	if err := st.AddSent(ctx, b, "m@x", "x", "An: x\n\nja", nil); err != nil {
		t.Fatal(err)
	}
	at("2026-12-29 08:31")
	warned(NoticeSoon, NoticeMissed)
	at("2026-12-29 12:00")
	warned(NoticeSoon, NoticeMissed) // b was answered in time
	if c, err := st.Counts(ctx, 1); err != nil || c.Respond != 1 || c.Late != 1 {
		t.Errorf("counts: %+v, %v", c, err)
	}
	s, err := st.Stats(ctx, "2026-12-01", "2027-01-31")
	if err != nil || s.New != 4 || len(s.Months) != 2 || s.Months[0].New != 4 || len(s.Responses) != 2 || s.Responses[0].Missed != 1 || s.Responses[1].Kept != 1 || s.Responses[1].Average != 35 {
		t.Errorf("stats: %+v, %v", s, err)
	}
}

func TestQuota(t *testing.T) {
	for period, want := range map[string][2]string{"month": {"2028-02-01", "2028-02-29"}, "quarter": {"2028-01-01", "2028-03-31"}, "year": {"2028-01-01", "2028-12-31"}} {
		q := Quota{Period: period}
		if q.at(time.Date(2028, 2, 10, 0, 0, 0, 0, time.UTC)); q.From != want[0] || q.To != want[1] {
			t.Errorf("%s: %s to %s", period, q.From, q.To)
		}
	}
}

// A database of 0.5.1 with its customers and tickets gets all new things switched off.
func TestUpgradeToContracts(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "pk95ticket.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(append([]string{}, migrations[:7]...), `PRAGMA user_version = 7;
		INSERT INTO customers (id, name) VALUES (1, 'Kunde');
		INSERT INTO tickets (id, customer_id, title, status, priority, source, created, updated) VALUES (1, 1, 'x', 'new', 'urgent', 'ai', 1, 1);
		INSERT INTO settings VALUES ('settings', '{"interval":15,"sla":null}');`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	d, err := st.Detail(ctx, 1)
	if err != nil || d.RespondBy != 0 || d.Hidden || d.Quota != nil || len(d.Checklist) != 0 {
		t.Errorf("ticket: %+v, %v", d, err)
	}
	c, err := st.Customer(ctx, 1)
	if err != nil || c.SLA != nil || c.Quota != 0 || c.QuotaPeriod != "month" {
		t.Errorf("customer: %+v, %v", c, err)
	}
	if set, err := st.Settings(ctx); err != nil || set.PortalOn || set.SLAOn || set.Hours[0].From != "08:00" {
		t.Errorf("settings: %+v, %v", set, err)
	}
	if err := st.WarnResponses(ctx); err != nil {
		t.Error(err)
	}
}
