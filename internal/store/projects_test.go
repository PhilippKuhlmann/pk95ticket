package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"pk95ticket/internal/worktime"
)

func TestProjects(t *testing.T) {
	st, _ := open(t, "2027-01-04 10:00")
	ctx := context.Background()
	id := must[int64](t)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a, b := id(st.SaveCustomer(ctx, Customer{Name: "A", Contact: "Erika", Email: "e@a.example"})), id(st.SaveCustomer(ctx, Customer{Name: "B"}))
	service := id(st.SaveService(ctx, Service{Name: "Fernwartung", Unit: "hour"}))
	max := id(st.AddUser(ctx, User{Login: "max", Name: "Max", Active: true, Roles: []int64{RoleTechnician}}))
	p := id(st.SaveProject(ctx, Project{CustomerID: a, Title: "Neuer Server"}))
	ids := must[[]int64](t)(st.AddProjectTickets(ctx, p, []Ticket{{Title: "Einrichten", Status: StatusNew, Priority: "normal", Planned: 120}, {Title: "Daten", Status: StatusNew, Priority: "normal"}}, service, "Max"))
	first := must[*Detail](t)(st.Detail(ctx, ids[0]))
	if first.CustomerID != a || first.Email != "e@a.example" || first.Planned != 120 || first.Project != "Neuer Server" || len(first.Positions) != 1 {
		t.Errorf("ticket: %+v", first.Ticket)
	}
	id(st.SaveTime(ctx, Time{UserID: max, Day: "2027-01-04", Start: "08:00", Minutes: 30}, first.Positions[0], "Max"))
	ok(st.AddTasks(ctx, ids[0], []string{"Updates"}))
	order := func(project int64) (out []int64) {
		for _, x := range must[[]Ticket](t)(st.ProjectTickets(ctx, project)) {
			out = append(out, x.ID)
		}
		return out
	}
	ok(st.OrderProject(ctx, p, []int64{ids[1], ids[0]}))
	if got := order(p); !slices.Equal(got, []int64{ids[1], ids[0]}) {
		t.Errorf("order: %v", got)
	}
	if err := st.OrderProject(ctx, p, []int64{ids[1], 99}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a foreign ticket in the order: %v", err)
	}

	// only tickets of the customer
	foreign, free := id(st.AddTicket(ctx, Ticket{CustomerID: b, Title: "x", Status: StatusNew, Priority: "normal"}, "Max")), id(st.AddTicket(ctx, Ticket{Title: "y", Status: StatusNew, Priority: "normal"}, "Max"))
	if err := st.PutIntoProject(ctx, foreign, p, "Max"); !errors.Is(err, ErrOtherCustomer) {
		t.Errorf("another customer: %v", err)
	}
	ok(st.PutIntoProject(ctx, free, p, "Max"))
	if x := must[*Ticket](t)(st.Ticket(ctx, free)); x.CustomerID != a || x.ProjectID != p {
		t.Errorf("a ticket of nobody gets the customer: %+v", x)
	}
	if _, err := st.SaveProject(ctx, Project{ID: p, CustomerID: b, Title: "Neuer Server"}); !errors.Is(err, ErrOtherCustomer) {
		t.Errorf("the project changes its customer: %v", err)
	}
	x := must[*Ticket](t)(st.Ticket(ctx, free))
	x.CustomerID = b
	ok(st.UpdateTicket(ctx, *x, "Max"))
	if x := must[*Ticket](t)(st.Ticket(ctx, free)); x.ProjectID != 0 {
		t.Error("a ticket of another customer is still in the project")
	}

	got := must[*Project](t)(st.Project(ctx, p))
	if got.Tickets != 2 || got.TicketsDone != 0 || got.Planned != 120 || got.Worked != 30 {
		t.Errorf("sums: %+v", got)
	}

	// like another one, but nothing that happened
	copied := id(st.CopyProject(ctx, p, Project{CustomerID: b, Title: "Server für B"}, true, "Max"))
	list := must[[]Ticket](t)(st.ProjectTickets(ctx, copied))
	if len(list) != 2 || list[0].Title != "Daten" || list[1].Planned != 120 || list[1].CustomerID != b || list[1].Minutes != 0 || list[1].Status != StatusNew || list[1].Tasks != 1 || list[1].TasksDone != 0 {
		t.Errorf("copy: %+v", list)
	}

	// merged: the project goes along, the empty ticket is no part of it
	other := id(st.AddTicket(ctx, Ticket{CustomerID: a, Title: "z", Status: StatusOpen, Priority: "normal"}, "Max"))
	ok(st.Merge(ctx, ids[0], other, "Max"))
	if got := order(p); !slices.Contains(got, other) || slices.Contains(got, ids[0]) || len(got) != 2 {
		t.Errorf("after merging: %v", got)
	}
	ok(st.EndProject(ctx, p, true))
	if open := must[[]Project](t)(st.Projects(ctx, "", "", 0)); len(open) != 1 || open[0].ID != copied {
		t.Errorf("open: %+v", open)
	}
	if found := must[*Found](t)(st.Search(ctx, "neuer server", false)); len(found.Projects) != 1 {
		t.Errorf("search: %+v", found.Projects)
	}
	ok(st.DeleteProject(ctx, p))
	if x := must[*Ticket](t)(st.Ticket(ctx, other)); x.ProjectID != 0 {
		t.Error("the tickets stay, without the project")
	}
	if again := id(st.SaveProject(ctx, Project{Title: "Neu"})); again <= copied {
		t.Errorf("a number was used twice: %d", again)
	}
}

func TestFree(t *testing.T) {
	st, at := open(t, "2027-01-04 10:07") // Monday
	ctx := context.Background()
	id := must[int64](t)
	set := must[Settings](t)(st.Settings(ctx))
	day := worktime.Span{From: "08:00", To: "12:00"}
	set.Hours = [7]worktime.Span{day, day, day, day, day}
	if err := st.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	max := id(st.AddUser(ctx, User{Login: "max", Name: "Max", Active: true, Roles: []int64{RoleTechnician}}))
	tk := id(st.AddTicket(ctx, Ticket{Title: "x", Status: StatusOpen, Priority: "normal"}, "Max"))
	id(st.SaveAppointment(ctx, Appointment{TicketID: tk, UserID: max, Day: "2027-01-05", Start: "09:00", Minutes: 60}, "Max"))
	id(st.SaveAppointment(ctx, Appointment{Kind: Work, TicketID: tk, UserID: max, Day: "2027-01-05", Start: "09:30", Minutes: 50}, "Max"))
	id(st.SaveAbsence(ctx, Absence{UserID: max, From: "2027-01-06", To: "2027-01-07", Kind: "vacation"}))
	got := must[[]Slot](t)(st.Free(ctx, max, "2027-01-04", 60))
	want := []Slot{{"2027-01-04", "10:15", 105}, {"2027-01-05", "08:00", 60}, {"2027-01-05", "10:30", 90}, {"2027-01-08", "08:00", 240}, {"2027-01-11", "08:00", 240}}
	if len(got) < 5 || !slices.Equal(got[:5], want) {
		t.Errorf("free: %+v", got)
	}
	at("2027-01-04 13:00")
	if got := must[[]Slot](t)(st.Free(ctx, max, "2027-01-04", 60)); got[0].Day != "2027-01-05" {
		t.Errorf("after hours: %+v", got[0])
	}
}
