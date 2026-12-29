package api

import (
	"fmt"
	"strings"
	"testing"

	"pk95ticket/internal/store"
)

func TestHoursAndGaps(t *testing.T) {
	admin, tech := newServer(t)
	dispo, bill := admin.as("dispo", store.RoleDispatcher), admin.as("bill", store.RoleBilling)
	week := func(first object) []object {
		out := []object{first}
		for range 6 {
			out = append(out, object{})
		}
		return out
	}
	good := object{"from": "08:00", "to": "17:00", "break_from": "12:00", "break_to": "13:00"}
	tech.do("PUT", "/api/users/2/hours", week(good), 403)
	for _, bad := range []object{{"from": "08:00"}, {"from": "17:00", "to": "08:00"}, {"break_from": "12:00", "break_to": "13:00"}, {"from": "08:00", "to": "12:00", "break_from": "12:00", "break_to": "13:00"}} {
		dispo.do("PUT", "/api/users/2/hours", week(bad), 422)
	}
	dispo.do("PUT", "/api/users/2/hours", week(good), 200)
	dispo.do("PUT", "/api/users/99/hours", week(good), 404)
	tech.do("GET", "/api/users/1/hours", nil, 403)

	const days = "/api/workdays?from=2026-12-07&to=2026-12-13" // a week in the past, from Monday on
	d := tech.do("GET", days, nil, 200)
	monday := d["days"].([]any)[0].(map[string]any)
	if d["set"] != true || monday["target"] != 480.0 || monday["gap"] != 480.0 {
		t.Errorf("monday: %v", monday)
	}
	// the times and gaps of others are for those who correct them; what is planned sees everybody
	ticket := admin.id("POST", "/api/tickets", object{"title": "x"})
	admin.do("POST", ticketPath(ticket)+"/appointments", object{"kind": "work", "user_id": 2, "day": "2026-12-07", "start": "10:00", "end": "11:00"}, 200)
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	tech.do("POST", ticketPath(ticket)+"/times", object{"service_id": service, "day": "2026-12-07", "start": "10:00", "end": "10:30", "note": "GEHEIM"}, 200)
	for name, v := range map[string]struct {
		c    *client
		user string
		all  bool
	}{"own": {tech, "", true}, "billing": {bill, "&user=2", true}, "admin": {admin, "&user=2", true}, "dispatcher": {dispo, "&user=2", false}, "everybody": {admin, "&user=all", false}} {
		d := v.c.do("GET", days+v.user, nil, 200)
		text := fmt.Sprint(d["days"])
		if d["plans"] == v.all || strings.Contains(text, "GEHEIM") != v.all || strings.Contains(text, "kind:gap") != v.all || !strings.Contains(text, "kind:plan") || (!v.all && strings.Contains(text, "recorded:true")) {
			t.Errorf("%s: %v", name, d)
		}
	}
	admin.do("DELETE", "/api/times/1", nil, 200)
	admin.do("DELETE", "/api/appointments/1", nil, 200)
	tech.do("GET", "/api/workdays?from=2026-01-01&to=2026-12-31", nil, 422)

	tech.do("POST", "/api/other-times", object{"day": "2026-12-07", "start": "08:00", "end": "09:00", "note": " "}, 422)
	tech.do("POST", "/api/other-times", object{"day": "2026-12-07", "start": "09:00", "end": "08:00", "note": "Büro"}, 422)
	id := tech.id("POST", "/api/other-times", object{"day": "2026-12-07", "start": "08:00", "end": "09:00", "note": "Büro", "work": true})
	path := fmt.Sprintf("/api/other-times/%d", id)
	admin.do("PUT", path, object{"day": "2026-12-07", "start": "08:00", "end": "09:00", "note": "x"}, 404)
	admin.do("DELETE", path, nil, 404)
	tech.do("PUT", path, object{"day": "2026-12-07", "start": "08:00", "end": "10:00", "note": "Büro", "work": true}, 200)
	if m := tech.do("GET", days, nil, 200)["days"].([]any)[0].(map[string]any); m["gap"] != 360.0 || m["worked"] != 120.0 {
		t.Errorf("explained: %v", m)
	}
	tech.do("DELETE", path, nil, 200)
}

// Forgotten work makes its ticket and its time in one step.
func TestForgottenWork(t *testing.T) {
	admin, tech := newServer(t)
	customer := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	in := func(more object) object {
		out := object{"later": true, "title": "Drucker vergessen", "customer_id": customer, "assignee_id": 2, "service_id": service, "day": "2026-12-07", "start": "09:00", "end": "10:00", "pause": 15, "work": "Treiber erneuert", "solved": true}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	tech.do("POST", "/api/calls", in(object{"service_id": 0}), 422) // without a time it is only a ticket
	tech.do("POST", "/api/calls", in(object{"title": ""}), 422)
	tech.do("POST", "/api/calls", in(object{"start": "x"}), 422)
	if n := len(tech.do("GET", "/api/search?q=vergessen", nil, 200)["tickets"].([]any)); n != 0 {
		t.Errorf("a refused one left %d tickets", n)
	}
	id := tech.id("POST", "/api/calls", in(nil))
	tech.do("POST", "/api/calls", in(object{"ticket_id": id}), 422)
	d := tech.do("GET", ticketPath(id), nil, 200)
	if d["status"] != "done" || d["source"] != "app" || d["minutes"] != 45.0 || d["customer"] != "Kunde" || d["assignee"] != "Technik" {
		t.Errorf("ticket: %v", d)
	}
	for _, x := range d["events"].([]any) {
		if text := fmt.Sprint(x.(map[string]any)["text"]); strings.Contains(text, "Anruf") || strings.Contains(text, "Telefon") {
			t.Errorf("it was no call: %s", text)
		}
	}
	if d := tech.do("GET", ticketPath(tech.id("POST", "/api/calls", in(object{"solved": false}))), nil, 200); d["status"] != "open" {
		t.Errorf("not done yet: %v", d["status"])
	}
	// who corrects times enters them for others; a technician cannot
	theirs := func(c *client) string {
		d := c.do("GET", ticketPath(c.id("POST", "/api/calls", in(object{"assignee_id": 0, "user_id": 2, "no_charge": true}))), nil, 200)
		x := d["positions"].([]any)[0].(map[string]any)["times"].([]any)[0].(map[string]any)
		return fmt.Sprint(x["user"], " ", x["billable"])
	}
	if got := theirs(admin); got != "Technik false" {
		t.Errorf("by an administrator: %s", got)
	}
	if got := theirs(tech); got != "Technik true" {
		t.Errorf("technicians do not decide what is charged: %s", got)
	}
}
