package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"pk95ticket/internal/store"
)

// as signs in a new user with these roles.
func (c *client) as(login string, roles ...int64) *client {
	c.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password-1"), bcrypt.MinCost)
	if _, err := c.st.AddUser(context.Background(), store.User{Login: login, Name: login, Roles: roles, Active: true, Password: string(hash)}); err != nil {
		c.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	n := &client{T: c.T, url: c.url, http: &http.Client{Jar: jar}, st: c.st}
	n.do("POST", "/api/login", object{"login": login, "password": "password-1"}, 200)
	return n
}

// Who may do what, route by route. 200 stands for "let in": whatever comes after that is not about rights.
func TestRights(t *testing.T) {
	admin, tech := newServer(t)
	dispo, bill := admin.as("dispo", store.RoleDispatcher), admin.as("bill", store.RoleBilling)
	admin.id("POST", "/api/customers", object{"name": "Muster"})
	admin.id("POST", "/api/tickets", object{"title": "x", "customer_id": 1})
	for _, c := range []struct {
		method, path             string
		tech, dispo, bill, admin bool
	}{
		{"GET", "/api/tickets", true, true, true, true},
		{"POST", "/api/settings/check-microsoft", false, false, false, true},
		{"POST", "/api/microsoft/signin", false, false, false, true},
		{"GET", "/api/microsoft/signin", false, false, false, true},
		{"DELETE", "/api/microsoft/signin", false, false, false, true},
		{"GET", "/api/microsoft/setup", false, false, false, true},
		{"GET", "/api/tickets/1", true, true, true, true},
		{"GET", "/api/appointments?from=2026-01-01&to=2026-01-02", true, true, true, true},
		{"POST", "/api/tickets", true, true, false, true},
		{"PUT", "/api/tickets/1", true, true, false, true},
		{"POST", "/api/tickets/1/reply", true, true, false, true},
		{"GET", "/api/tickets/1/quote/1", true, true, false, true},
		{"GET", "/api/numbers/T-1001", true, true, true, true},
		{"POST", "/api/tickets/1/watch", true, true, false, true},
		{"PUT", "/api/positions/9", false, true, true, true},
		{"DELETE", "/api/positions/9", true, true, true, true},
		{"POST", "/api/tickets/1/reports", true, true, false, true},
		{"POST", "/api/tickets/1/times", true, true, true, true},
		{"POST", "/api/tickets/1/accept", false, true, false, true},
		{"POST", "/api/tickets/1/appointments", true, true, false, true}, // technicians only own work, see TestPlanning
		{"PUT", "/api/appointments/9", true, true, false, true},
		{"DELETE", "/api/appointments/9", true, true, false, true},
		{"GET", "/api/mails", false, true, false, true},
		{"POST", "/api/mails/9/ticket", false, true, false, true},
		{"POST", "/api/tickets/1/charge", false, false, true, true},
		{"GET", "/api/billing?state=judge", false, false, true, true},
		{"GET", "/api/handovers", false, false, true, true},
		{"POST", "/api/handovers", false, false, true, true},
		{"POST", "/api/handovers/preview", false, false, true, true},
		{"DELETE", "/api/handovers/9", false, false, true, true},
		{"PUT", "/api/customers/1", false, true, true, true},
		{"POST", "/api/services", false, true, true, true},
		{"POST", "/api/materials", false, true, true, true},
		{"POST", "/api/tickets/1/tasks", true, true, false, true},
		{"PUT", "/api/tickets/1/after", false, true, false, true},
		{"GET", "/api/customers/1/month?month=2026-12", false, true, true, true},
		{"GET", "/api/month-hours?month=2026-12", true, true, true, true},
		{"GET", "/api/month-hours.csv?month=2026-12", true, true, true, true},
		{"GET", "/api/tickets/1/again", true, true, true, true},
		{"GET", "/api/views", true, true, true, true},
		{"POST", "/api/views", true, true, true, true},
		{"PUT", "/api/views/9", true, true, true, true},
		{"DELETE", "/api/views/9", true, true, true, true},
		{"GET", "/api/trash", false, false, false, true},
		{"POST", "/api/trash/9/restore", false, false, false, true},
		{"DELETE", "/api/trash/9", false, false, false, true},
		{"DELETE", "/api/trash", false, false, false, true},
		{"GET", "/api/setup-steps", false, false, false, true},
		{"PUT", "/api/setup-steps", false, false, false, true},
		{"PUT", "/api/projects/9/sequence", false, true, false, true},
		{"POST", "/api/backups/outside", false, false, false, true},
		{"POST", "/api/settings/check-outside", false, false, false, true},
		{"PUT", "/api/tasks/9", true, true, false, true},
		{"DELETE", "/api/tasks/9", true, true, false, true},
		{"GET", "/api/customers/1/overview", true, true, true, true},
		{"GET", "/api/customers/find?q=x", true, true, true, true},
		{"GET", "/api/customers/1/persons", true, true, true, true},
		{"POST", "/api/customers/1/persons", true, true, true, true},
		{"PUT", "/api/persons/9", false, true, true, true},
		{"DELETE", "/api/persons/9", false, true, true, true},
		{"GET", "/api/plans", true, true, true, true},
		{"GET", "/api/quotas", true, true, true, true},
		{"POST", "/api/plans", false, true, false, true},
		{"PUT", "/api/plans/9", false, true, false, true},
		{"DELETE", "/api/plans/9", false, true, false, true},
		{"POST", "/api/plans/9/run", false, true, false, true},
		{"GET", "/api/stats?from=2026-01-01&to=2026-01-02", false, true, true, true},
		{"GET", "/api/customers/1/contacts", false, true, true, true},
		{"POST", "/api/customers/1/contacts", false, true, true, true},
		{"PUT", "/api/contacts/9", false, true, true, true},
		{"DELETE", "/api/contacts/9", false, true, true, true},
		{"POST", "/api/contacts/9/invite", false, true, true, true},
		{"POST", "/api/tickets/bulk", true, true, false, true},
		{"POST", "/api/tickets/9/merge", false, true, false, true},
		{"POST", "/api/tickets/9/links", true, true, false, true},
		{"DELETE", "/api/tickets/9/links/8", true, true, false, true},
		{"POST", "/api/tickets/9/solve", true, true, false, true},
		{"POST", "/api/tickets/9/summary", true, true, false, true},
		{"POST", "/api/events/9/note", true, true, false, true},
		{"PUT", "/api/events/9/solved", true, true, false, true},
		{"POST", "/api/events/9/chat", true, true, false, true},
		{"DELETE", "/api/events/9", true, true, false, true},
		{"GET", "/api/snippets", true, true, true, true},
		{"POST", "/api/snippets", false, true, true, true},
		{"PUT", "/api/snippets/9", false, true, true, true},
		{"DELETE", "/api/snippets/9", false, true, true, true},
		{"GET", "/api/templates", true, true, true, true},
		{"POST", "/api/templates", false, true, true, true},
		{"PUT", "/api/templates/9", false, true, true, true},
		{"DELETE", "/api/templates/9", false, true, true, true},
		{"GET", "/api/absences?from=2026-01-01&to=2026-01-02", true, true, true, true},
		{"GET", "/api/workdays?from=2026-01-01&to=2026-01-02", true, true, true, true},
		{"GET", "/api/users/2/hours", true, true, true, true},
		{"PUT", "/api/users/9/hours", false, true, false, true},
		{"POST", "/api/other-times", true, true, true, true},
		{"PUT", "/api/other-times/9", true, true, true, true},
		{"DELETE", "/api/other-times/9", true, true, true, true},
		{"GET", "/api/projects", true, true, true, true},
		{"GET", "/api/projects/9", true, true, true, true},
		{"POST", "/api/projects", false, true, false, true},
		{"PUT", "/api/projects/9", false, true, false, true},
		{"DELETE", "/api/projects/9", false, true, false, true},
		{"PUT", "/api/projects/9/done", false, true, false, true},
		{"PUT", "/api/projects/9/order", false, true, false, true},
		{"POST", "/api/projects/9/copy", false, true, false, true},
		{"POST", "/api/projects/9/tickets", true, true, false, true},
		{"PUT", "/api/tickets/9/project", true, true, false, true},
		{"PUT", "/api/tickets/9/planned", true, true, false, true},
		{"GET", "/api/free?user=1&minutes=60", true, true, true, true},
		{"GET", "/api/tickets/1/route", true, true, true, true},
		{"GET", "/api/appointments/9/route", true, true, true, true},
		{"POST", "/api/settings/check-map", false, false, false, true},
		{"GET", "/api/trip", true, true, true, true},
		{"POST", "/api/tickets/9/trip", true, true, false, true},
		{"POST", "/api/trip/arrive", true, true, false, true},
		{"DELETE", "/api/trip", true, true, true, true},
		{"GET", "/api/day", true, true, true, true},
		{"GET", "/api/tickets/count", true, true, true, true},
		{"POST", "/api/day/no-time", true, true, true, true},
		{"PUT", "/api/day/layout", true, true, true, true},
		{"DELETE", "/api/day/layout", true, true, true, true},
		{"GET", "/api/search?q=xy", true, true, true, true},
		{"GET", "/api/mentions", true, true, true, true},
		{"POST", "/api/mentions/seen", true, true, true, true},
		{"PUT", "/api/tickets/9/snooze", true, true, false, true},
		{"POST", "/api/calls/draft", true, true, false, true},
		{"POST", "/api/calls", true, true, false, true},
		{"DELETE", "/api/tickets/9", false, false, false, true},
		{"GET", "/api/settings", false, false, false, true},
		{"PUT", "/api/settings", false, false, false, true},
		{"POST", "/api/users", false, false, false, true},
		{"PUT", "/api/users/1", false, false, false, true},
		{"GET", "/api/roles", false, false, false, true},
		{"POST", "/api/roles", false, false, false, true},
		{"GET", "/api/ai/log?from=2026-01-01&to=2026-01-02", false, false, false, true},
		{"GET", "/api/ai/log/9", false, false, false, true},
		{"GET", "/api/backups", false, false, false, true},
		{"POST", "/api/customers/9/alert-token", false, false, false, true},
	} {
		for _, who := range []struct {
			name string
			c    *client
			may  bool
		}{{"technician", tech, c.tech}, {"dispatcher", dispo, c.dispo}, {"billing", bill, c.bill}, {"admin", admin, c.admin}} {
			req, _ := http.NewRequest(c.method, admin.url+c.path, strings.NewReader("{}"))
			req.Header.Set("X-PK95", "1")
			res, err := who.c.http.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(res.Body)
			if refused := res.StatusCode == 403 && strings.Contains(string(raw), "fehlt dir das Recht"); refused == who.may {
				t.Errorf("%s %s as %s: %d %s", c.method, c.path, who.name, res.StatusCode, raw)
			}
		}
	}
}

func TestDispatch(t *testing.T) {
	admin, tech := newServer(t)
	dispo := admin.as("dispo", store.RoleDispatcher)
	one := object{"title": "Drucker", "priority": "normal", "status": "new"}
	with := func(more object) object {
		out := object{}
		for k, v := range one {
			out[k] = v
		}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	tech.id("POST", "/api/tickets", one)
	if d := tech.do("GET", "/api/tickets/1", nil, 200); d["accepted"] != false {
		t.Error("what a technician adds is checked first")
	}
	// a technician takes a free ticket and gives it back, but assigns nobody and sets no priority
	tech.do("PUT", "/api/tickets/1", with(object{"assignee_id": 1}), 403)
	tech.do("PUT", "/api/tickets/1", with(object{"priority": "urgent"}), 403)
	tech.do("PUT", "/api/tickets/1", with(object{"due": "2026-12-31"}), 403)
	tech.do("PUT", "/api/tickets/1", with(object{"assignee_id": 2, "status": "open"}), 200)
	tech.do("PUT", "/api/tickets/1", with(object{"assignee_id": 1}), 403)
	tech.do("PUT", "/api/tickets/1", with(object{"assignee_id": 0}), 200)
	dispo.do("PUT", "/api/tickets/1", with(object{"assignee_id": 1, "priority": "high"}), 200)
	d := tech.do("GET", "/api/tickets/1", nil, 200)
	if d["accepted"] != true || d["assignee"] != "Chef" {
		t.Errorf("assigned means checked: %v", d)
	}
	tech.do("PUT", "/api/tickets/1", with(object{"assignee_id": 2, "priority": "high"}), 200) // a colleague's
	if d = tech.do("GET", "/api/tickets/1", nil, 200); d["assignee"] != "Technik" || d["events"].([]any)[0].(map[string]any)["text"] != "Zuständig: Technik" {
		t.Errorf("taken over, and everybody can see it: %v", d["assignee"])
	}
	tech.do("PUT", "/api/tickets/1", with(object{"assignee_id": 3, "priority": "high"}), 403) // but not to somebody else

	// appointments: nobody is sent to two places at once without being asked
	date := object{"user_id": 2, "day": "2026-12-30", "start": "09:00", "end": "11:00"}
	dispo.id("POST", "/api/tickets", with(object{"title": "Zweites"}))
	dispo.do("POST", "/api/tickets/2/appointments", date, 200)
	if d = tech.do("GET", "/api/tickets/2", nil, 200); d["assignee"] != "Technik" || len(d["appointments"].([]any)) != 1 {
		t.Errorf("the appointment brings the person along: %v", d["assignee"])
	}
	date["start"], date["end"] = "10:30", "12:00"
	if r := dispo.do("POST", "/api/tickets/1/appointments", date, 409); r["fields"].(map[string]any)["overlap"] == nil {
		t.Errorf("overlap: %v", r)
	}
	date["force"] = true
	dispo.do("POST", "/api/tickets/1/appointments", date, 200)
	date["force"], date["start"] = false, "12:00"
	dispo.do("POST", "/api/tickets/1/appointments", date, 422)
	date["end"] = "13:00"
	dispo.do("POST", "/api/tickets/1/appointments", date, 200) // right after it is fine
	dispo.do("DELETE", "/api/appointments/3", nil, 200)
}

func TestChargeAndJoin(t *testing.T) {
	admin, tech := newServer(t)
	bill := admin.as("bill", store.RoleBilling)
	admin.id("POST", "/api/customers", object{"name": "Muster GmbH", "number": "K-1"})
	remote := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	work := func(title string, customer int, times ...string) string {
		id := tech.id("POST", "/api/tickets", object{"title": title, "customer_id": customer})
		list := []object{}
		for i := 0; i < len(times); i += 2 {
			list = append(list, object{"day": "2026-12-01", "start": times[i], "end": times[i+1], "note": title})
		}
		path := "/api/tickets/" + fmt.Sprint(id)
		tech.do("POST", path+"/positions", object{"service_id": remote, "billable": false, "times": list}, 200)
		return path
	}
	finish := func(path, title string, customer int) {
		tech.do("PUT", path, object{"title": title, "customer_id": customer, "status": "done", "priority": "normal"}, 200)
	}
	a := work("Eins", 1, "09:00", "09:07", "10:00", "10:10")
	if tech.do("GET", a, nil, 200)["positions"].([]any)[0].(map[string]any)["billable"] != true {
		t.Error("a technician does not decide what is charged")
	}
	bill.do("POST", a+"/charge", object{"charge": "yes"}, 409) // not done
	finish(a, "Eins", 1)
	bill.do("POST", a+"/charge", object{"charge": "no"}, 422) // needs a reason
	bill.do("POST", a+"/charge", object{"charge": "back", "note": "Was genau?"}, 200)
	if d := tech.do("GET", a, nil, 200); d["status"] != "open" {
		t.Error("back to the technician")
	}
	finish(a, "Eins", 1)
	bill.do("POST", a+"/charge", object{"charge": "yes", "off_times": []int{2}}, 200)
	if d := tech.do("GET", a, nil, 200); d["bill"].(map[string]any)["billed"] != 15.0 || d["bill"].(map[string]any)["worked"] != 17.0 {
		t.Errorf("one of two times: %v", d["bill"])
	}
	// a change after the decision needs a new one
	tech.do("POST", a+"/materials", object{"name": "Kabel", "unit": "m", "quantity": 1500}, 200)
	bill.do("POST", "/api/handovers", object{"ids": []int{1}}, 409)
	bill.do("POST", a+"/charge", object{"charge": "yes", "off_times": []int{2}}, 200)

	b := work("Zwei", 1, "11:00", "11:07")
	finish(b, "Zwei", 1)
	bill.do("POST", b+"/charge", object{"charge": "yes"}, 200)
	c := work("Kulanz", 1, "12:00", "13:00")
	finish(c, "Kulanz", 1)
	bill.do("POST", c+"/charge", object{"charge": "no", "note": "Kulanz"}, 200)
	bill.do("POST", "/api/handovers", object{"ids": []int{1, 3}}, 409)
	e := work("Ohne Kunde", 0, "12:00", "13:00")
	finish(e, "Ohne Kunde", 0)
	bill.do("POST", e+"/charge", object{"charge": "yes"}, 200)
	bill.do("POST", "/api/handovers", object{"ids": []int{4}}, 409)

	res, err := bill.http.Post(bill.url+"/api/handovers/preview", "application/json", strings.NewReader(`{}`))
	if err != nil || res.StatusCode != 403 {
		t.Error("the header is needed here too")
	}
	// twice 7 minutes in 15: 30 rounded one by one, 15 rounded once
	ctx := context.Background()
	for mode, want := range map[string]int{"ticket": 30, "total": 15} {
		h, err := bill.st.PreviewHandover(ctx, []int64{1, 2, 2}, mode)
		if err != nil || len(h) != 1 || h[0].Billed != want || len(h[0].Tickets) != 2 || len(h[0].Lines) != 2 {
			t.Errorf("%s: %+v, %v", mode, h, err)
		}
	}
	bill.do("POST", "/api/handovers", object{"ids": []int{1, 2}, "mode": "total"}, 200)
	csv, err := bill.http.Get(bill.url + "/api/handovers/1/csv")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(csv.Body)
	if !strings.Contains(string(raw), "Ü-1001;") || !strings.Contains(string(raw), ";K-1;Muster GmbH;T-1001 T-1002;Zeit;;Fernwartung;T-1001: Eins | T-1002: Zwei;14;15;0,2500;Std.") || !strings.Contains(string(raw), "Material;;Kabel;;;;1,500;m") {
		t.Errorf("csv: %s", raw)
	}
	tech.do("POST", b+"/materials", object{"name": "x", "unit": "m", "quantity": 1000}, 409)
	bill.do("DELETE", "/api/handovers/1", nil, 200)
	bill.do("POST", "/api/handovers", object{"ids": []int{1, 2}}, 200)
	if h, _ := bill.st.Handovers(ctx, 0); len(h) != 2 || h[0].Number != "Ü-1002" || h[1].Undone == 0 {
		t.Errorf("a number is never used twice: %+v", h)
	}
}

func TestRoles(t *testing.T) {
	admin, tech := newServer(t)
	admin.do("PUT", "/api/roles/1", object{"name": "x", "rights": []string{"work"}}, 409)
	admin.do("POST", "/api/roles", object{"name": "Techniker", "rights": []string{"work"}}, 422)
	admin.do("POST", "/api/roles", object{"name": "Nichts", "rights": []string{"admin", "root"}}, 422) // no way to make a second administrator
	id := admin.id("POST", "/api/roles", object{"name": "Leitung", "rights": []string{"plan", "judge", "admin"}})
	user := object{"login": "tech", "name": "Technik", "active": true, "roles": []int64{2, id, 99}}
	admin.do("PUT", "/api/users/2", user, 200)
	if u := tech.do("GET", "/api/session", nil, 200)["user"].(map[string]any); len(u["rights"].([]any)) != 3 || len(u["roles"].([]any)) != 2 {
		t.Errorf("several roles add up, at once: %v", u)
	}
	tech.do("GET", "/api/billing?state=judge", nil, 200)
	tech.do("GET", "/api/settings", nil, 403)
	admin.do("DELETE", "/api/roles/5", nil, 409) // still in use
	user["roles"] = []int64{}
	admin.do("PUT", "/api/users/2", user, 422)
	user["roles"] = []int64{2}
	admin.do("PUT", "/api/users/2", user, 200)
	tech.do("GET", "/api/billing?state=judge", nil, 403)
	admin.do("DELETE", "/api/roles/5", nil, 200)
	admin.do("PUT", "/api/users/1", object{"login": "admin", "name": "Chef", "active": true, "roles": []int64{2}}, 409)
	tech.do("GET", "/api/times?from=2026-01-01&to=2026-12-31&user=1", nil, 200)
}

func TestStopwatches(t *testing.T) {
	admin, tech := newServer(t)
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	for _, title := range []string{"Eins", "Zwei"} {
		tech.id("POST", "/api/tickets", object{"title": title})
	}
	ctx := context.Background()
	watches := func() []store.Watch {
		t.Helper()
		w, err := admin.st.Watches(ctx, 2)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	// normally one runs at a time: starting the next one pauses it, and so does going on; those of others go on
	admin.do("POST", "/api/tickets/1/watch", object{}, 200)
	for i, ticket := range []string{"1", "2", "1"} {
		tech.do("POST", "/api/tickets/"+ticket+"/watch", object{}, 200)
		for _, w := range watches() {
			if w.Running != (fmt.Sprint(w.TicketID) == ticket) {
				t.Errorf("start %d: %+v", i, w)
			}
		}
	}
	if w := watches(); len(w) != 2 || len(w[0].Spans) != 2 || w[1].Spans[0].End == 0 {
		t.Errorf("paused, not thrown away: %+v", w)
	}
	if w, err := admin.st.Watches(ctx, 1); err != nil || len(w) != 1 || !w[0].Running {
		t.Errorf("the one of somebody else: %+v %v", w, err)
	}
	for _, w := range watches() {
		tech.do("DELETE", fmt.Sprintf("/api/watches/%d", w.ID), nil, 200)
	}
	admin.do("DELETE", "/api/watches/1", nil, 200)

	// who wants several at the same time allows it
	set, err := admin.st.Settings(ctx)
	if err != nil || set.WatchMany {
		t.Fatal("not by default", err)
	}
	set.WatchMany = true
	if err := admin.st.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	tech.do("POST", "/api/tickets/1/watch", object{}, 200)
	tech.do("POST", "/api/tickets/2/watch", object{}, 200)
	tech.do("POST", "/api/tickets/1/watch", object{}, 200) // runs already: nothing happens
	if w := watches(); len(w) != 2 || !w[0].Running || !w[1].Running || len(w[0].Spans) != 1 {
		t.Fatalf("one per ticket, at the same time: %+v", w)
	}
	tech.do("POST", "/api/watches/1/pause", nil, 200)
	tech.do("POST", "/api/watches/1/pause", nil, 200)
	if w := watches(); w[0].Running || !w[1].Running {
		t.Errorf("only this one pauses: %+v", w)
	}
	tech.do("POST", "/api/tickets/1/watch", object{}, 200)
	if w := watches(); !w[0].Running || len(w[0].Spans) != 2 || w[0].Spans[0].End == 0 {
		t.Errorf("going on adds to it: %+v", w[0])
	}
	// a stopwatch belongs to its owner
	admin.do("DELETE", "/api/watches/1", nil, 404)
	admin.do("POST", "/api/watches/1/pause", nil, 200)
	if !watches()[0].Running {
		t.Error("somebody else paused it")
	}

	time := object{"day": "2026-12-01", "start": "09:00", "end": "11:30", "pause": 45, "note": "Test"}
	tech.do("POST", "/api/watches/1/save", object{"times": []object{time}}, 422) // no service
	time["pause"] = 150
	tech.do("POST", "/api/watches/1/save", object{"service_id": service, "times": []object{time}}, 422)
	time["pause"] = 45
	if len(watches()) != 2 {
		t.Error("it goes on until its time is saved")
	}
	tech.do("POST", "/api/watches/1/save", object{"service_id": service, "times": []object{time}}, 200)
	d := tech.do("GET", "/api/tickets/1", nil, 200)
	x := d["positions"].([]any)[0].(map[string]any)["times"].([]any)[0].(map[string]any)
	if x["minutes"] != 105.0 || x["pause"] != 45.0 || d["bill"].(map[string]any)["billed"] != 105.0 || d["status"] != "open" {
		t.Errorf("one time without the pause: %v", x)
	}
	// each service has one of its own, beside that of the ticket; the next one pauses the one before
	set.WatchMany = false
	if err := admin.st.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	mine := d["positions"].([]any)[0].(map[string]any)["id"]
	for _, position := range []any{mine, 0, mine} {
		tech.do("POST", "/api/tickets/1/watch", object{"position_id": position}, 200)
	}
	if w := watches(); len(w) != 3 || w[0].TicketID != 2 || fmt.Sprint(w[1].PositionID) != fmt.Sprint(mine) || !w[1].Running || len(w[1].Spans) != 2 || w[1].Service != "Fernwartung" || w[2].PositionID != 0 || w[2].Running || w[0].Running {
		t.Errorf("one for each service: %+v", w)
	}
	tech.do("POST", "/api/tickets/2/watch", object{"position_id": mine}, 422) // a service of another ticket
	for _, w := range watches()[1:] {
		tech.do("DELETE", fmt.Sprintf("/api/watches/%d", w.ID), nil, 200)
	}

	// after a pause: two times in the same service
	tech.do("POST", "/api/tickets/1/watch", object{}, 200)
	again := object{}
	for _, w := range watches() {
		if w.TicketID == 1 {
			again["id"] = w.ID
		}
	}
	first := d["positions"].([]any)[0].(map[string]any)["id"]
	tech.do("POST", fmt.Sprintf("/api/watches/%v/save", again["id"]), object{"position_id": first, "times": []object{
		{"day": "2026-12-02", "start": "09:00", "end": "09:30", "note": "x"}, {"day": "2026-12-02", "start": "10:15", "end": "11:00", "note": "x"}}}, 200)
	if p := tech.do("GET", "/api/tickets/1", nil, 200)["positions"].([]any); len(p) != 1 || len(p[0].(map[string]any)["times"].([]any)) != 3 {
		t.Errorf("one service, a time for each run: %v", p)
	}
	tech.do("DELETE", "/api/watches/2", nil, 200)
	if d := tech.do("GET", "/api/tickets/2", nil, 200); len(watches()) != 0 || len(d["positions"].([]any)) != 0 {
		t.Error("thrown away means nothing is recorded")
	}
}
