package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// everything of a ticket, without the ids that may change
func whole(t *testing.T, st *Store, id int64) string {
	t.Helper()
	d := *must[*Detail](t)(st.Detail(context.Background(), id))
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	_ = json.Unmarshal(raw, &v)
	var strip func(v any)
	strip = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				if k == "id" || strings.HasSuffix(k, "_id") || k == "updated" || k == "solved" {
					delete(v, k)
				} else {
					strip(x)
				}
			}
		case []any:
			for _, x := range v {
				strip(x)
			}
		}
	}
	strip(v)
	raw, _ = json.MarshalIndent(v, "", " ")
	return string(raw)
}

// A deleted ticket is gone everywhere, and comes back with all that was on it.
func TestTrash(t *testing.T) {
	st, at := open(t, "2027-01-04 10:00")
	ctx := context.Background()
	id := must[int64](t)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	customer := id(st.SaveCustomer(ctx, Customer{Name: "Kunde"}))
	max := id(st.AddUser(ctx, User{Login: "max", Name: "Max", Active: true, Roles: []int64{RoleTechnician}}))
	service := id(st.SaveService(ctx, Service{Name: "Fernwartung", Unit: "hour"}))
	project := id(st.SaveProject(ctx, Project{CustomerID: customer, Title: "Projekt"}))
	x := must[[]int64](t)(st.AddProjectTickets(ctx, project, []Ticket{{Title: "Erst", Status: StatusOpen, Priority: "normal"}, {Title: "Dann", Status: StatusNew, Priority: "normal"}}, service, "Max"))
	a := x[0]
	ok(st.Sequence(ctx, project, x, false, "Max"))
	p := must[*Detail](t)(st.Detail(ctx, a)).Positions[0]
	id(st.SaveTime(ctx, Time{UserID: max, Day: "2027-01-04", Start: "08:00", Minutes: 45, Note: "Gemacht"}, p, "Max"))
	id(st.SaveAppointment(ctx, Appointment{TicketID: a, UserID: max, Day: "2027-01-05", Start: "09:00", Minutes: 60}, "Max"))
	ok(st.AddTasks(ctx, a, []string{"Eins", "Zwei"}))
	ok(st.AddSent(ctx, a, "m1@example.com", "Max", "An: e@kunde.example\nBetreff\n\nText", []Upload{{Name: "a.txt", Mime: "text/plain", Data: []byte("Inhalt")}}))
	_, err := st.AddNoteTo(ctx, a, User{ID: max, Name: "Max"}, "@Max schau mal")
	ok(err)
	other := id(st.AddTicket(ctx, Ticket{CustomerID: customer, Title: "Anderes", Status: StatusOpen, Priority: "normal"}, "Max"))
	ok(st.AddLink(ctx, a, other))
	merged := id(st.AddTicket(ctx, Ticket{CustomerID: customer, Title: "Doppelt", Status: StatusOpen, Priority: "normal"}, "Max"))
	ok(st.Merge(ctx, merged, a, "Max"))
	ok(st.StartWatch(ctx, max, a, p.ID))
	number, before := st.Number(ctx, a), whole(t, st, a)
	file := st.FilePath(must[*Detail](t)(st.Detail(ctx, a)).Files[0].Path)

	at("2027-01-04 11:00")
	ok(st.DeleteTicket(ctx, a, "Anna"))
	if _, err := st.Detail(ctx, a); !errors.Is(err, ErrNotFound) {
		t.Errorf("still there: %v", err)
	}
	for name, n := range map[string]int{
		"times": len(must[[]Time](t)(st.Times(ctx, "2027-01-01", "2027-01-31", 0, 0))), "appointments": len(must[[]Appointment](t)(st.Appointments(ctx, "2027-01-01", "2027-01-31", 0))),
		"list": len(must[[]Ticket](t)(st.Tickets(ctx, Filter{State: "all", Query: "Erst"}))), "stopwatches": len(must[[]Watch](t)(st.Watches(ctx, max))),
	} {
		if n != 0 {
			t.Errorf("%s: %d", name, n)
		}
	}
	if k := must[*Ticket](t)(st.Ticket(ctx, x[1])); k.Snooze != "" {
		t.Error("nothing waits for a ticket in the trash")
	}
	if list := must[[]Trashed](t)(st.Trash(ctx)); len(list) != 1 || list[0].Number != number || list[0].Customer != "Kunde" || list[0].Author != "Anna" {
		t.Errorf("trash: %+v", list)
	}
	if _, err := os.Stat(file); err != nil {
		t.Error("its files wait too", err)
	}

	// meanwhile others get the ids that are free now
	fresh := id(st.AddTicket(ctx, Ticket{Title: "Neu", Status: StatusOpen, Priority: "normal"}, "Max"))
	q := id(st.SavePosition(ctx, Position{TicketID: fresh, ServiceID: service, Name: "Fernwartung", Unit: "hour"}))
	id(st.SaveTime(ctx, Time{UserID: max, Day: "2027-01-04", Start: "12:00", Minutes: 10, Note: "Fremd"}, Position{ID: q, TicketID: fresh}, "Max"))
	if fresh == a || st.Number(ctx, fresh) == number {
		t.Fatal("the number of a deleted ticket is not free")
	}
	untouched := whole(t, st, fresh)

	ok(st.Restore(ctx, a, "Anna"))
	d := must[*Detail](t)(st.Detail(ctx, a))
	if d.Number != number || d.Events[0].Text != "Aus dem Papierkorb zurückgeholt" {
		t.Errorf("number %s, history %s", d.Number, d.Events[0].Text)
	}
	if _, err := st.db.Exec("DELETE FROM events WHERE id = ?", d.Events[0].ID); err != nil {
		t.Fatal(err)
	}
	if after := whole(t, st, a); after != before {
		t.Errorf("before:\n%s\nafter:\n%s", before, after)
	}
	if whole(t, st, fresh) != untouched {
		t.Error("another ticket got something of it")
	}
	if len(d.Files) != 1 || d.Files[0].EventID == 0 {
		t.Errorf("file and its mail: %+v", d.Files)
	}
	if w := must[[]Watch](t)(st.Watches(ctx, max)); len(w) != 1 || w[0].Running || w[0].Service == "" {
		t.Errorf("the stopwatch comes back, paused: %+v", w)
	}
	if k := must[*Ticket](t)(st.Ticket(ctx, merged)); k.MergedInto != a || k.Number != "T-1004" {
		t.Errorf("the merged one leads to it: %+v", k)
	}
	var wrong int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&wrong); err != nil || wrong != 0 {
		t.Error("broken references", wrong, err)
	}

	// after 30 days, or on request, it is gone for good
	ok(st.DeleteTicket(ctx, a, "Anna"))
	at("2027-02-03 10:59")
	ok(st.EmptyTrash(ctx))
	if len(must[[]Trashed](t)(st.Trash(ctx))) != 1 {
		t.Error("too early")
	}
	at("2027-02-03 11:01")
	ok(st.EmptyTrash(ctx))
	if len(must[[]Trashed](t)(st.Trash(ctx))) != 0 {
		t.Error("still in the trash")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("its files are left", err)
	}
	if err := st.Restore(ctx, a, "Anna"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

// Whoever adds a table that belongs to a ticket has to decide what happens to it in the trash.
func TestTrashKnowsEveryTable(t *testing.T) {
	st, _ := open(t, "2027-01-04 10:00")
	known := slices.Concat(pointTo, notKept)
	for _, r := range theirRows {
		known = append(known, r.table)
	}
	tables := must[[]string](t)(list(context.Background(), st.db, scanText, `SELECT DISTINCT m.name FROM sqlite_master m, pragma_foreign_key_list(m.name) f WHERE m.type = 'table'
		AND f."table" IN ('tickets','events','chat','positions','watches','files','times')`))
	if len(tables) < 15 {
		t.Fatal("this test looks at nothing", tables)
	}
	for _, name := range tables {
		if !slices.Contains(known, name) && name != "ai_texts" {
			t.Errorf("table %s belongs to a ticket: put it into theirRows, pointTo or notKept", name)
		}
	}
}

func TestMonths(t *testing.T) {
	st, at := open(t, "2027-01-20 18:00") // Wednesday
	ctx := context.Background()
	id := must[int64](t)
	customer := id(st.SaveCustomer(ctx, Customer{Name: "Kunde", Quota: 600, QuotaPeriod: "quarter"}))
	u := User{Login: "max", Name: "Max", Active: true, Roles: []int64{RoleTechnician}}
	u.ID = id(st.AddUser(ctx, u))
	hours := Week{}
	for i := range 5 {
		hours[i].From, hours[i].To = "08:00", "16:00"
	}
	if err := st.SetHours(ctx, u.ID, hours); err != nil {
		t.Fatal(err)
	}
	make := func(created, title string, hidden bool) (int64, int64) {
		t.Helper()
		at(created + " 09:00")
		k := id(st.AddTicket(ctx, Ticket{CustomerID: customer, Title: title, Status: StatusOpen, Priority: "normal", Hidden: hidden}, "Max"))
		return k, id(st.SavePosition(ctx, Position{TicketID: k, Name: "Fernwartung", Unit: "hour", Billable: true}))
	}
	record := func(ticket, position int64, day string, minutes int, charged bool) {
		t.Helper()
		id(st.SaveTime(ctx, Time{UserID: u.ID, Day: day, Start: "08:00", Minutes: minutes, Billable: charged}, Position{ID: position, TicketID: ticket}, "Max"))
	}
	old, oldP := make("2026-12-10", "Alt", false)
	secret, secretP := make("2027-01-05", "Geheim", true)
	_, _ = make("2027-01-06", "Ohne Zeit", false)
	record(old, oldP, "2026-12-11", 120, true)
	record(old, oldP, "2027-01-04", 480, true)
	record(old, oldP, "2027-01-05", 60, false)
	record(secret, secretP, "2027-01-07", 30, true)
	record(old, oldP, "2027-02-01", 45, true)
	at("2027-01-19 09:00")
	k := *must[*Ticket](t)(st.Ticket(ctx, old))
	k.Status = StatusDone
	if err := st.UpdateTicket(ctx, k, "Max"); err != nil {
		t.Fatal(err)
	}
	at("2027-01-20 18:00")
	january := st.now()
	m := must[*Month](t)(st.CustomerMonth(ctx, customer, january))
	if m.From != "2027-01-01" || m.To != "2027-01-31" || m.New != 1 || m.Done != 1 || m.Worked != 540 || m.Free != 60 || len(m.Tickets) != 2 || m.Hidden != 1 || m.HiddenTime != 30 {
		t.Errorf("month: %+v", m)
	}
	if m.Quota == nil || m.Quota.Used != 510 || m.Quota.From != "2027-01-01" || m.Quota.To != "2027-03-31" {
		t.Errorf("the quota as it was at the end of January: %+v", m.Quota)
	}
	raw, _ := json.Marshal(m)
	if strings.Contains(string(raw), "Geheim") {
		t.Error("a hidden ticket is in the report")
	}

	id(st.SaveAbsence(ctx, Absence{UserID: u.ID, From: "2027-01-15", To: "2027-01-18", Kind: "vacation"})) // Friday to Monday
	h := must[*PersonMonth](t)(st.PersonMonth(ctx, u, january))
	// 1st is a holiday; up to the 19th there are 12 weekdays, 2 of them holidays of his own
	if h.Target != 10*480 || h.Worked != 570 || h.Balance != 570-10*480 || h.Away["vacation"] != 2 || len(h.Days) != 31 || h.Days[3].First != "08:00" || h.Days[3].Last != "16:00" || h.Days[19].Counts {
		t.Errorf("person: target %d worked %d away %v days %+v", h.Target, h.Worked, h.Away, h.Days[3])
	}
}
