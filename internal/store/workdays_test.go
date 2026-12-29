package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"pk95ticket/internal/worktime"
)

func TestWorkdays(t *testing.T) {
	st, at := open(t, "2027-01-08 10:20") // Friday; the 6th is a holiday only in some states
	ctx := context.Background()
	id := must[int64](t)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	max := id(st.AddUser(ctx, User{Login: "max", Name: "Max", Active: true, Roles: []int64{RoleTechnician}}))
	tk := id(st.AddTicket(ctx, Ticket{Title: "Server", Status: StatusOpen, Priority: "normal"}, "Max"))
	p := id(st.SavePosition(ctx, Position{TicketID: tk, Name: "Fernwartung", Unit: "hour"}))
	record := func(day, start string, minutes, pause int) {
		t.Helper()
		id(st.SaveTime(ctx, Time{UserID: max, Day: day, Start: start, Minutes: minutes, Pause: pause}, Position{ID: p, TicketID: tk}, "Max"))
	}
	week := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, w := range must[[]Workday](t)(st.Workdays(ctx, max, "2027-01-04", "2027-01-10")) {
			var gaps []string
			for _, b := range w.Blocks {
				if b.Kind == BlockGap {
					gaps = append(gaps, worktime.Clock(b.From)+"-"+worktime.Clock(b.To)+map[bool]string{true: "!"}[b.TicketID != 0])
				}
			}
			out[w.Day[8:]] = strings.TrimSpace(fmt.Sprintf("%s %d/%d %s", w.Off, w.Worked, w.Target, strings.Join(gaps, " ")))
		}
		return out
	}
	record("2027-01-04", "08:00", 120, 0)
	if got := week()["04"]; got != "120/0" {
		t.Errorf("without hours there are no gaps: %q", got)
	}
	day := worktime.Shift{From: "08:00", To: "16:00", BreakFrom: "12:00", BreakTo: "13:00"}
	ok(st.SetHours(ctx, max, Week{day, day, day, day, day}))
	record("2027-01-04", "10:30", 60, 30)  // the pause is part of what is covered
	record("2027-01-05", "22:00", 9*60, 0) // into the next morning
	id(st.SaveOtherTime(ctx, OtherTime{UserID: max, Day: "2027-01-04", Start: "13:00", Minutes: 60, Note: "Besprechung", Work: true}))
	id(st.SaveOtherTime(ctx, OtherTime{UserID: max, Day: "2027-01-04", Start: "14:00", Minutes: 30, Note: "Arzt"}))
	id(st.SaveAppointment(ctx, Appointment{TicketID: tk, UserID: max, Day: "2027-01-05", Start: "13:30", Minutes: 60}, "Max"))
	id(st.SaveAbsence(ctx, Absence{UserID: max, From: "2027-01-07", To: "2027-01-07", Kind: "vacation"}))
	for d, want := range map[string]string{
		"04": "240/420 10:00-10:30 14:30-16:00",
		"05": "540/420 08:00-12:00 13:00-16:00!",
		"06": "0/420 08:00-12:00 13:00-16:00",
		"07": "Urlaub 0/0",
		"08": "0/420 08:00-10:20", // now
		"09": "0/0",
	} {
		if got := week()[d]; got != want {
			t.Errorf("%s: %q, want %q", d, got, want)
		}
	}
	at("2027-01-05 09:00")
	if got := week()["06"]; got != "0/420" {
		t.Errorf("the future has no gaps: %q", got)
	}

	// time is planned in the own hours, not in the break
	at("2027-01-11 07:00")
	slots := must[[]Slot](t)(st.Free(ctx, max, "2027-01-11", 60))
	if slots[0] != (Slot{"2027-01-11", "08:00", 240}) || slots[1] != (Slot{"2027-01-11", "13:00", 180}) {
		t.Errorf("free: %+v", slots[:2])
	}
	ok(st.SetHours(ctx, max, Week{}))
	if w := must[Week](t)(st.Hours(ctx, max)); w.Set() {
		t.Errorf("forgotten: %+v", w)
	}
	// saving a user leaves the hours alone
	ok(st.SetHours(ctx, max, Week{day}))
	id(st.AddUser(ctx, User{Login: "admin", Name: "Admin", Active: true, Roles: []int64{RoleAdmin}}))
	u := must[*User](t)(st.User(ctx, max))
	u.Name = "Max Neu"
	ok(st.UpdateUser(ctx, *u, ""))
	if w := must[Week](t)(st.Hours(ctx, max)); w[0] != day {
		t.Errorf("hours after saving: %+v", w[0])
	}
}
