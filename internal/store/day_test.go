package store

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func must[T any](t *testing.T) func(v T, err error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func numbers(list []Ticket) (out []int64) {
	for _, t := range list {
		out = append(out, t.ID)
	}
	slices.Sort(out)
	return out
}

// A resting ticket is out of the way until its day, until the customer writes or somebody wakes it.
func TestSnooze(t *testing.T) {
	st, at := open(t, "2027-01-04 10:00")
	ctx := context.Background()
	id, tickets := must[int64](t), must[[]Ticket](t)
	customer := id(st.SaveCustomer(ctx, Customer{Name: "Kunde"}))
	k := &Contact{ID: id(st.SaveContact(ctx, Contact{CustomerID: customer, Name: "Erika", Email: "e@kunde.example", AllTickets: true})), CustomerID: customer, Name: "Erika", Email: "e@kunde.example", AllTickets: true}
	a := id(st.AddTicket(ctx, Ticket{CustomerID: customer, Title: "Firewall", Status: StatusWaiting, Priority: "normal"}, "Max"))
	b := id(st.AddTicket(ctx, Ticket{Title: "Anderes", Status: StatusOpen, Priority: "normal"}, "Max"))
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(st.Snooze(ctx, a, "2027-01-07", "Ware kommt", "Max"))
	if got := numbers(tickets(st.Tickets(ctx, Filter{}))); !slices.Equal(got, []int64{b}) {
		t.Errorf("open: %v", got)
	}
	for name, f := range map[string]Filter{"asleep": {State: "asleep"}, "customer": {Customer: customer}, "search": {Query: "FIREWALL"}} {
		if got := numbers(tickets(st.Tickets(ctx, f))); !slices.Equal(got, []int64{a}) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if c := must[Counts](t)(st.Counts(ctx, 0)); c.Asleep != 1 || c.Waiting != 0 || c.Open != 1 || c.Unassigned != 1 {
		t.Errorf("counts: %+v", c)
	}
	for _, v := range []struct {
		now   string
		awake bool
	}{{"2027-01-06 23:00", false}, {"2027-01-07 06:59", false}, {"2027-01-07 07:00", true}} {
		at(v.now)
		ok(st.WakeTickets(ctx))
		if x := must[*Ticket](t)(st.Ticket(ctx, a)); (x.Snooze == "") != v.awake || (x.Woken != 0) != v.awake || x.Status != StatusWaiting {
			t.Errorf("%s: %+v", v.now, x)
		}
	}
	if n := must[[]Notice](t)(st.Notices(ctx)); len(n) != 1 || n[0].Kind != NoticeWake {
		t.Errorf("notices: %+v", n)
	}
	ok(st.WakeTickets(ctx))
	if n := must[[]Notice](t)(st.Notices(ctx)); len(n) != 1 {
		t.Error("it wakes once")
	}

	ok(st.Snooze(ctx, a, "2027-02-01", "", "Max"))
	id(st.PortalMessage(ctx, k, Ticket{ID: a}, "Ist da!", nil))
	if x := must[*Ticket](t)(st.Ticket(ctx, a)); x.Snooze != "" || x.Status != StatusOpen {
		t.Errorf("the customer wrote: %+v", x)
	}
	ok(st.Snooze(ctx, a, "2027-02-01", "", "Max"))
	x := must[*Ticket](t)(st.Ticket(ctx, a))
	x.Status = StatusDone
	ok(st.UpdateTicket(ctx, *x, "Max"))
	if x := must[*Ticket](t)(st.Ticket(ctx, a)); x.Snooze != "" {
		t.Error("done and resting at once")
	}
	if st.Snooze(ctx, a, "2027-02-01", "", "Max") == nil {
		t.Error("a done ticket does not rest")
	}

	// merged: one of them needs attention now, so the whole does
	ok(st.Snooze(ctx, b, "2027-02-01", "", "Max"))
	c := id(st.AddTicket(ctx, Ticket{Title: "Dazu", Status: StatusOpen, Priority: "normal"}, "Max"))
	ok(st.Merge(ctx, c, b, "Max"))
	if x := must[*Ticket](t)(st.Ticket(ctx, b)); x.Snooze != "" {
		t.Error("the merged ticket still rests")
	}
}

func TestReminders(t *testing.T) {
	st, at := open(t, "2027-01-04 10:00")
	ctx := context.Background()
	id := must[int64](t)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	tk := id(st.AddTicket(ctx, Ticket{Title: "x", Status: StatusWaiting, Priority: "normal", Email: "a@x.example"}, "Max"))
	due := func(want int) []Reminder {
		t.Helper()
		got := must[[]Reminder](t)(st.Reminders(ctx, 5))
		if len(got) != want {
			t.Fatalf("due: %+v, want %d", got, want)
		}
		return got
	}
	at("2027-01-20 10:00")
	due(0) // nobody asked anything
	ok(st.AddSent(ctx, tk, "1@x", "Max", "An: b@x.example\nBetreff\n\nWelcher?", nil))
	at("2027-01-24 10:00")
	due(0)
	at("2027-01-25 10:00")
	v := due(1)[0]
	if v.To != "b@x.example" {
		t.Errorf("to whom we wrote: %+v", v)
	}
	ok(st.PostponeReminder(ctx, v, 3600e9))
	due(0)
	at("2027-01-25 12:00")
	ok(st.EndReminder(ctx, due(1)[0], "Denken Sie daran?", ""))
	if x := must[*Detail](t)(st.Detail(ctx, tk)); x.Suggestion == nil || x.Suggestion.Kind != SuggestRemind || x.Suggestion.To != "b@x.example" || x.SuggestKind != SuggestRemind {
		t.Errorf("suggestion: %+v", x.Suggestion)
	}
	ok(st.DropSuggestion(ctx, tk))
	at("2027-02-25 12:00")
	due(0) // thrown away: not again for the same mail

	ok(st.AddSent(ctx, tk, "2@x", "Max", "An: b@x.example\nBetreff\n\nNoch da?", nil))
	at("2027-03-10 12:00")
	v = due(1)[0]
	ok(st.EndReminder(ctx, v, "Hallo?", ""))
	x := must[*Ticket](t)(st.Ticket(ctx, tk))
	x.Status = StatusOpen
	ok(st.UpdateTicket(ctx, *x, "Max"))
	if x := must[*Ticket](t)(st.Ticket(ctx, tk)); x.Suggested {
		t.Error("nobody is waited for any more")
	}
	// something happened while the AI was writing
	x.Status = StatusWaiting
	ok(st.UpdateTicket(ctx, *x, "Max"))
	ok(st.AddSent(ctx, tk, "3@x", "Max", "An: b@x.example\nBetreff\n\nAlso?", nil))
	ok(st.EndReminder(ctx, v, "Veraltet", ""))
	if x := must[*Ticket](t)(st.Ticket(ctx, tk)); x.Suggested {
		t.Error("an outdated reminder is dropped")
	}
}

func TestMentioned(t *testing.T) {
	users := []User{{ID: 1, Login: "anna", Name: "Anna Berg", Active: true}, {ID: 2, Login: "ab2", Name: "Anna Klein", Active: true}, {ID: 3, Login: "max", Name: "Max Öztürk", Active: true}, {ID: 4, Login: "weg", Name: "Weg Gegangen"}}
	for text, want := range map[string][]int64{
		"@Anna Klein, schau mal":         {2},
		"@anna":                          {1}, // her login; the first name alone has two
		"@Max und @max":                  {3},
		"@MAX ÖZTÜRK: bitte":             {3},
		"(@Max) @Anna Berg":              {3, 1},
		"mail an a@max.example":          nil,
		"@Maximal @weg @niemand @ @max2": nil,
	} {
		var got []int64
		for _, u := range Mentioned(text, users) {
			got = append(got, u.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func TestSearch(t *testing.T) {
	st, _ := open(t, "2027-01-04 10:00")
	ctx := context.Background()
	id := must[int64](t)
	praxis := id(st.SaveCustomer(ctx, Customer{Name: "Praxis Sömmer", City: "Musterstadt"}))
	a := id(st.AddTicket(ctx, Ticket{CustomerID: praxis, Title: "Drucker", Status: StatusOpen, Priority: "normal"}, "Max"))
	b := id(st.AddTicket(ctx, Ticket{Title: "Server", Description: "Nichts Besonderes", Status: StatusDone, Priority: "normal"}, "Max"))
	if err := st.AddNote(ctx, a, "Max", strings.Repeat("Vorspann ", 60)+"der ÖLWECHSEL am Gerät "+strings.Repeat("danach ", 60)); err != nil {
		t.Fatal(err)
	}
	chat := id(st.StartChat(ctx, b, "KI", ChatMessage{Text: "Prüf den Kerberos-Schlüssel 100%"}))
	_ = chat
	find := func(q string) *Found { t.Helper(); return must[*Found](t)(st.Search(ctx, q, true)) }
	for q, want := range map[string][]int64{"ölwechsel": {a}, "sömmer ölwechsel": {a}, "SÖMMER": {a}, "kerberos": {b}, "100%": {b}, "kerberos sömmer": nil, "t-1002": {b}, "xyz": nil, "_": nil, "": nil} {
		var got []int64
		for _, h := range find(q).Tickets {
			got = append(got, h.Ticket.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
	h := find("ölwechsel").Tickets[0]
	if len(h.Places) != 1 || h.Places[0].Kind != "note" || !strings.Contains(h.Places[0].Text, "der ÖLWECHSEL am") || len([]rune(h.Places[0].Text)) > 300 {
		t.Errorf("place: %+v", h.Places)
	}
	if f := find("musterstadt"); len(f.Customers) != 1 || len(f.Tickets) != 0 {
		t.Errorf("customers: %+v", f)
	}
}

func TestGaps(t *testing.T) {
	st, at := open(t, "2027-01-04 10:00")
	ctx := context.Background()
	id := must[int64](t)
	max := id(st.AddUser(ctx, User{Login: "max", Name: "Max", Active: true, Roles: []int64{RoleTechnician}}))
	tk := id(st.AddTicket(ctx, Ticket{Title: "x", Status: StatusOpen, Priority: "normal", AssigneeID: max}, "Max"))
	id(st.SaveAppointment(ctx, Appointment{TicketID: tk, UserID: max, Day: "2027-01-05", Start: "09:00", Minutes: 60}, "Max"))
	gaps := func(want int) []Gap {
		t.Helper()
		got := must[[]Gap](t)(st.Gaps(ctx, max))
		if len(got) != want {
			t.Fatalf("gaps: %+v, want %d", got, want)
		}
		return got
	}
	gaps(0)
	at("2027-01-05 09:30")
	gaps(0) // still there
	at("2027-01-05 10:00")
	if g := gaps(1)[0]; g.Start != "09:00" || g.Minutes != 60 || g.Day != "2027-01-05" {
		t.Errorf("gap: %+v", g)
	}
	if err := st.NoTime(ctx, max, tk, "2027-01-05"); err != nil {
		t.Fatal(err)
	}
	gaps(0)
	done := id(st.AddTicket(ctx, Ticket{Title: "y", Status: StatusDone, Priority: "normal", AssigneeID: max}, "Max"))
	if g := gaps(1)[0]; g.TicketID != done || g.Start != "" {
		t.Errorf("gap: %+v", g)
	}
	id(st.SaveTime(ctx, Time{UserID: max, Day: "2027-01-05", Start: "10:00", Minutes: 5}, Position{TicketID: done, Name: "Hilfe", Unit: "hour"}, "Max"))
	gaps(0)
	at("2027-02-05 10:00")
	gaps(0)
}
