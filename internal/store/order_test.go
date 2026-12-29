package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"pk95ticket/internal/worktime"
)

// What waits for others in its project rests, and is due by itself once they are done.
func TestProjectOrder(t *testing.T) {
	st, _ := open(t, "2027-01-04 10:00")
	ctx := context.Background()
	id := must[int64](t)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	customer := id(st.SaveCustomer(ctx, Customer{Name: "A"}))
	make := func(p int64, titles ...string) []int64 {
		t.Helper()
		var list []Ticket
		for _, title := range titles {
			list = append(list, Ticket{Title: title, Status: StatusNew, Priority: "normal"})
		}
		return must[[]int64](t)(st.AddProjectTickets(ctx, p, list, 0, "Max"))
	}
	set := must[Settings](t)(st.Settings(ctx))
	set.SLAOn = true
	ok(st.SaveSettings(ctx, set))
	p := id(st.SaveProject(ctx, Project{CustomerID: customer, Title: "Neuer Server"}))
	x := make(p, "Einrichten", "Daten", "Plätze", "Abnahme")
	awake := func(project int64) (out []string) {
		t.Helper()
		for _, v := range must[[]Ticket](t)(st.ProjectTickets(ctx, project)) {
			if v.Snooze == "" && v.Status != StatusDone {
				out = append(out, v.Title)
			}
		}
		return out
	}
	want := func(titles ...string) {
		t.Helper()
		if got := awake(p); !slices.Equal(got, titles) {
			t.Errorf("due: %v, want %v", got, titles)
		}
	}
	status := func(ticket int64, v string) {
		t.Helper()
		k := *must[*Ticket](t)(st.Ticket(ctx, ticket))
		k.Status = v
		ok(st.UpdateTicket(ctx, k, "Max"))
	}
	if k := must[*Ticket](t)(st.Ticket(ctx, x[1])); k.RespondBy != 0 {
		t.Error("nobody waits for an answer to what we have planned ourselves")
	}
	last := func(ticket int64) string { return must[*Detail](t)(st.Detail(ctx, ticket)).Events[0].Text }

	ok(st.Sequence(ctx, p, x[:3], false, "Max"))
	ok(st.SetAfter(ctx, x[3], []int64{x[1], x[0], x[1]}, "Max")) // twice is once
	want("Einrichten")
	if got := last(x[1]); got != "Ruht, bis erledigt ist: „Einrichten“" {
		t.Errorf("history: %s", got)
	}
	if c := must[Counts](t)(st.Counts(ctx, 0)); c.Asleep != 3 || c.New != 1 {
		t.Errorf("counts: %+v", c)
	}
	ok(st.WakeTickets(ctx)) // the clock has no say in it
	want("Einrichten")
	if err := st.SetAfter(ctx, x[0], []int64{x[2]}, "Max"); !errors.Is(err, ErrCircle) {
		t.Errorf("circle: %v", err)
	}
	if err := st.SetAfter(ctx, x[0], []int64{x[0]}, "Max"); !errors.Is(err, ErrCircle) {
		t.Errorf("for itself: %v", err)
	}
	foreign := id(st.AddTicket(ctx, Ticket{Title: "Fremd", Status: StatusNew, Priority: "normal"}, "Max"))
	if err := st.SetAfter(ctx, x[0], []int64{foreign}, "Max"); !errors.Is(err, ErrOtherProject) {
		t.Errorf("foreign: %v", err)
	}
	if err := st.SetAfter(ctx, x[0], []int64{999}, "Max"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	want("Einrichten")

	// a copy has the same order, of its own tickets
	q := id(st.CopyProject(ctx, p, Project{CustomerID: customer, Title: "Noch einer"}, true, "Max"))
	if got := awake(q); !slices.Equal(got, []string{"Einrichten"}) {
		t.Errorf("copy: %v", got)
	}

	status(x[0], StatusDone)
	want("Daten")
	if got := last(x[1]); got != "Jetzt dran: „Einrichten“ ist erledigt" {
		t.Errorf("history: %s", got)
	}
	status(x[0], StatusOpen) // opened again: what has begun goes on
	want("Einrichten", "Daten")
	status(x[0], StatusDone)
	ok(st.Snooze(ctx, x[2], "", "", "Max")) // somebody begins earlier
	want("Daten", "Plätze")
	status(x[1], StatusDone)
	want("Plätze", "Abnahme")

	// whatever happens to the one before, nothing waits for ever
	y := make(p, "a", "b", "c", "d", "e")
	due := func(titles ...string) { t.Helper(); want(append([]string{"Plätze", "Abnahme"}, titles...)...) }
	ok(st.Sequence(ctx, p, y, false, "Max"))
	due("a")
	ok(st.PutIntoProject(ctx, y[0], 0, "Max"))
	due("b")
	ok(st.Merge(ctx, y[1], y[3], "Max")) // c waits for b, so now for d, which waits for c: not both; and d has the work of b now
	due("c", "d")
	status(y[2], StatusDone)
	due("d")
	if err := st.DeleteTicket(ctx, y[3], "Max"); err != nil {
		t.Fatal(err)
	}
	ok(st.Follow(ctx))
	due("e")
	ok(st.Sequence(ctx, p, []int64{y[4], x[2]}, false, "Max"))
	want("Abnahme", "e")
	ok(st.Sequence(ctx, p, []int64{y[4], x[2]}, true, "Max"))
	due("e")
	ok(st.Sequence(ctx, p, []int64{y[4], x[2]}, false, "Max"))
	ok(st.DeleteProject(ctx, p))
	if k := must[*Ticket](t)(st.Ticket(ctx, x[2])); k.Snooze != "" {
		t.Errorf("without its project: %+v", k)
	}
}

// Gaps are explained by what somebody left behind in tickets, and only to them.
func TestHints(t *testing.T) {
	st, at := open(t, "2027-01-05 07:00")
	ctx := context.Background()
	id := must[int64](t)
	max := User{Name: "Max", Login: "max", Active: true, Roles: []int64{RoleTechnician}}
	max.ID = id(st.AddUser(ctx, max))
	id(st.AddUser(ctx, User{Name: "Anna", Login: "anna", Active: true, Roles: []int64{RoleTechnician}}))
	a := id(st.AddTicket(ctx, Ticket{Title: "Server", Status: StatusOpen, Priority: "normal"}, "PK95 Ticket"))
	b := id(st.AddTicket(ctx, Ticket{Title: "Drucker", Status: StatusOpen, Priority: "normal"}, "PK95 Ticket"))
	if err := st.SetHours(ctx, max.ID, Week{1: {From: "08:00", To: "16:00", BreakFrom: "12:00", BreakTo: "13:00"}}); err != nil {
		t.Fatal(err)
	}
	do := func(clock, who string, ticket int64, kind string) {
		t.Helper()
		at("2027-01-05 " + clock)
		var err error
		switch kind {
		case "note":
			err = st.AddNote(ctx, ticket, who, "Geheime Notiz")
		case "reply":
			err = st.AddSent(ctx, ticket, clock+"@example.com", who, "An: x@example.com\nBetreff\n\nText", nil)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	do("08:05", "Max", a, "note")
	do("08:40", "Max", a, "reply")
	do("08:42", "Max", b, "note")
	do("09:30", "Anna", b, "note")
	do("11:02", "Max", a, "note")  // much later: another piece
	do("12:30", "Max", b, "reply") // in the break
	at("2027-01-05 18:00")
	days := must[[]Workday](t)(st.Workdays(ctx, max.ID, "2027-01-05", "2027-01-05"))
	if err := st.Hints(ctx, max, days); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range days[0].Blocks {
		for _, h := range x.Hints {
			got = append(got, strings.Join([]string{worktime.Clock(h.From), worktime.Clock(h.To), h.Title, h.What, h.Note}, "|"))
		}
	}
	want := []string{"08:00|08:42|Server|Notiz geschrieben|E-Mail beantwortet", "08:42|08:50|Drucker|Notiz geschrieben|", "10:45|11:10|Server|Notiz geschrieben|"}
	if !slices.Equal(got, want) {
		t.Errorf("hints:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// two of the same name: nobody can tell who it was
	id(st.AddUser(ctx, User{Name: "Max", Login: "max2", Active: true, Roles: []int64{RoleTechnician}}))
	days = must[[]Workday](t)(st.Workdays(ctx, max.ID, "2027-01-05", "2027-01-05"))
	if err := st.Hints(ctx, max, days); err != nil {
		t.Fatal(err)
	}
	for _, x := range days[0].Blocks {
		if len(x.Hints) != 0 {
			t.Errorf("whose is it? %+v", x.Hints)
		}
	}
}
