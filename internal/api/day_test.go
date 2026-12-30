package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"pk95ticket/internal/store"
)

func TestDayAndMentions(t *testing.T) {
	admin, tech := newServer(t)
	one := tech.id("POST", "/api/tickets", object{"title": "Drucker", "assignee_id": 2, "due": time.Now().Format(time.DateOnly)})
	two := tech.id("POST", "/api/tickets", object{"title": "Server", "assignee_id": 2})
	tomorrow := time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	for _, until := range []string{"nonsense", time.Now().Format(time.DateOnly), "2099-01-01"} {
		tech.do("PUT", ticketPath(two)+"/snooze", object{"until": until}, 422)
	}
	tech.do("PUT", ticketPath(two)+"/snooze", object{"until": tomorrow, "note": "Ware kommt"}, 200)
	if tech.do("POST", ticketPath(one)+"/notes", object{"text": "@Technik bin ich selbst"}, 200); len(tech.do("GET", "/api/day", nil, 200)["mentions"].([]any)) != 0 {
		t.Error("nobody has to be told what they wrote")
	}
	if got := admin.do("POST", ticketPath(one)+"/notes", object{"text": "@technik schaust du?"}, 200); fmt.Sprint(got["told"]) != "[Technik]" {
		t.Errorf("told: %v", got)
	}
	d := tech.do("GET", "/api/day", nil, 200)
	if len(d["first"].([]any)) != 1 || len(d["resting"].([]any)) != 1 || len(d["open"].([]any)) != 0 || len(d["mentions"].([]any)) != 1 {
		t.Errorf("day: %v", d)
	}
	if len(admin.do("GET", "/api/pulse", nil, 200)["mentions"].([]any)) != 0 || len(tech.do("GET", "/api/pulse", nil, 200)["mentions"].([]any)) != 1 {
		t.Error("only who is addressed is told")
	}
	admin.do("POST", "/api/mentions/seen", object{"ticket": one}, 200)
	tech.do("POST", "/api/mentions/seen", object{"ticket": two}, 200)
	if len(tech.do("GET", "/api/day", nil, 200)["mentions"].([]any)) != 1 {
		t.Error("seen by somebody else, or in another ticket")
	}
	tech.do("POST", "/api/mentions/seen", object{"ticket": one}, 200)
	if len(tech.do("GET", "/api/day", nil, 200)["mentions"].([]any)) != 0 {
		t.Error("seen")
	}
	tech.do("PUT", ticketPath(two)+"/snooze", object{"until": ""}, 200)
	if got := tech.do("GET", ticketPath(two), nil, 200); got["snooze"] != "" || got["woken"] == 0.0 {
		t.Errorf("woken: %v", got)
	}
	if got := tech.do("GET", "/api/search?q=schaust", nil, 200)["tickets"].([]any); len(got) != 1 {
		t.Errorf("search: %v", got)
	}
}

func TestCall(t *testing.T) {
	admin, tech := newServer(t)
	status, text, asked := 200, `{"title": "Drucker am Empfang druckt nicht", "description": "Papierstau.", "priority": "high", "contact": "Petra Klein", "phone": "030 1", "due": "", "work": "Störung aufgenommen.", "solved": true, "services": [{"number": 2, "note": ""}]}`, ""
	notes := object{"notes": "frau klein, drucker empfang\npapierstau", "start": time.Now().Unix() - 300, "minutes": 5}

	// without the AI nothing that was typed is lost
	if got := tech.do("POST", "/api/calls/draft", notes, 200); got["by_ai"] != false || got["title"] != "frau klein, drucker empfang" || got["description"] != notes["notes"] {
		t.Errorf("without AI: %v", got)
	}
	admin.do("PUT", "/api/settings", object{"ai_on": true, "ai_url": aiServer(t, &status, &text, &asked), "ai_token": "token"}, 200)
	customer := admin.id("POST", "/api/customers", object{"name": "GEHEIMKUNDE"})
	admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	remote := admin.id("POST", "/api/services", object{"name": "Telefon", "unit": "hour"})
	admin.id("POST", "/api/services", object{"name": "Anfahrt", "unit": "flat"})
	tech.do("POST", "/api/calls/draft", object{"notes": " "}, 422)
	got := tech.do("POST", "/api/calls/draft", notes, 200)
	if got["title"] != "Drucker am Empfang druckt nicht" || got["priority"] != "high" || got["solved"] != true || got["work"] != "Störung aufgenommen." || got["service_id"] != float64(remote) || got["by_ai"] != true {
		t.Errorf("draft: %v", got)
	}
	if strings.Contains(asked, "GEHEIMKUNDE") || strings.Contains(asked, "Anfahrt") || !strings.Contains(asked, "papierstau") {
		t.Errorf("what the AI gets: %s", asked)
	}
	if n := len(tech.do("GET", "/api/day", nil, 200)["open"].([]any)); n != 0 {
		t.Error("a draft stores nothing")
	}
	status = 500
	if got := tech.do("POST", "/api/calls/draft", notes, 200); got["by_ai"] != false || got["problem"] == "" || got["description"] != notes["notes"] {
		t.Errorf("failing AI: %v", got)
	}

	call := func(more object) object {
		out := object{"title": "Drucker", "customer_id": customer, "assignee_id": 2, "notes": "papierstau", "service_id": remote, "day": "2026-12-28", "start": "09:00", "end": "09:05", "work": "Aufgenommen"}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	tech.do("POST", "/api/calls", call(object{"title": ""}), 422)
	tech.do("POST", "/api/calls", call(object{"end": "09:00"}), 422)
	tech.do("POST", "/api/calls", call(object{"assignee_id": 1}), 403)
	id := tech.id("POST", "/api/calls", call(object{"solved": true}))
	d := tech.do("GET", ticketPath(id), nil, 200)
	if d["status"] != "done" || d["source"] != "call" || d["minutes"] != 5.0 || d["accepted"] != false || len(d["positions"].([]any)) != 1 {
		t.Errorf("ticket: %v", d)
	}
	open := tech.id("POST", "/api/calls", call(object{"service_id": 0}))
	if d := tech.do("GET", ticketPath(open), nil, 200); d["status"] != "new" || d["minutes"] != 0.0 || d["responded"] == 0.0 {
		t.Errorf("without a time: %v", d)
	}
	// about an open ticket: the notes and the time go there, twice to the same service
	for range 2 {
		if got := tech.id("POST", "/api/calls", object{"ticket_id": open, "notes": "noch mal", "service_id": remote, "day": "2026-12-28", "start": "10:00", "end": "10:10"}); got != open {
			t.Fatalf("another ticket: %d", got)
		}
	}
	if d := tech.do("GET", ticketPath(open), nil, 200); d["title"] != "Drucker" || d["minutes"] != 20.0 || len(d["positions"].([]any)) != 1 || d["status"] != "open" {
		t.Errorf("open ticket: %v", d)
	}
	admin.do("POST", ticketPath(id)+"/charge", object{"charge": "yes"}, 200)
	admin.do("POST", "/api/handovers", object{"ids": []int64{id}}, 200)
	tech.do("POST", "/api/calls", object{"ticket_id": id, "notes": "x"}, 409)
}

// Who sends a question can let the ticket wait at once.
func TestReplyWaits(t *testing.T) {
	admin, tech := newServer(t)
	smtp := newSMTP(t)
	admin.do("PUT", "/api/settings", object{"smtp_on": true, "smtp_host": "127.0.0.1", "smtp_port": smtp.port, "smtp_security": "none", "smtp_user": "s", "smtp_password": "p", "smtp_from": "support@example.com"}, 200)
	id := tech.id("POST", "/api/tickets", object{"title": "x"})
	mail := object{"to": "erika@muster.example", "subject": "x", "text": "Welcher?"}
	tech.do("POST", ticketPath(id)+"/reply", mail, 200)
	if d := tech.do("GET", ticketPath(id), nil, 200); d["status"] != "new" {
		t.Errorf("status: %v", d["status"])
	}
	mail["wait"] = true
	tech.do("POST", ticketPath(id)+"/reply", mail, 200)
	if d := tech.do("GET", ticketPath(id), nil, 200); d["status"] != "waiting" {
		t.Errorf("status: %v", d["status"])
	}
	if due, err := admin.st.Reminders(context.Background(), 0); err != nil || len(due) != 1 || due[0].To != "erika@muster.example" {
		t.Errorf("reminders: %+v, %v", due, err)
	}
}

// Everybody arranges the page of the day for themselves.
func TestLayout(t *testing.T) {
	admin, tech := newServer(t)
	get := func(c *client) string { t.Helper(); return fmt.Sprint(c.do("GET", "/api/day", nil, 200)["layout"]) }
	home := func(c *client) any { t.Helper(); return c.do("GET", "/api/session", nil, 200)["home"] }
	if get(tech) != "<nil>" || home(tech) != false {
		t.Errorf("nobody has changed it: %s", get(tech))
	}
	tile := func(key string, x, y, w, h int) object { return object{"key": key, "x": x, "y": y, "w": w, "h": h} }
	own := func(change object) object {
		o := object{"key": "own:1", "title": "Dringend", "show": "count", "source": "tickets", "query": "priority=urgent&evil=1", "tone": "red"}
		for k, v := range change {
			o[k] = v
		}
		return o
	}
	many := []object{}
	for i := range 61 {
		many = append(many, tile(fmt.Sprintf("view:%d", i), 0, i*2, 2, 2))
	}
	for name, bad := range map[string]object{
		"twice":     {"tiles": []object{tile("first", 0, 0, 6, 3), tile("first", 6, 0, 6, 3)}},
		"script":    {"tiles": []object{tile(`"><script>`, 0, 0, 6, 3)}},
		"too wide":  {"tiles": []object{tile("first", 7, 0, 6, 3)}},
		"nowhere":   {"tiles": []object{tile("first", -1, 0, 6, 3)}},
		"no height": {"tiles": []object{tile("first", 0, 0, 6, 0)}},
		"too high":  {"tiles": []object{tile("first", 0, 0, 6, 41)}},
		"unknown":   {"tiles": []object{tile("own:7", 0, 0, 6, 3)}},
		"many":      {"tiles": many},
		"phone":     {"tiles": []object{tile("first", 0, 0, 6, 3)}, "phone": []string{"open"}},
		"no name":   {"own": []object{own(object{"title": " "})}},
		"colour":    {"own": []object{own(object{"tone": "red; background: url(x)"})}},
		"source":    {"own": []object{own(object{"source": "passwords"})}},
		"list":      {"own": []object{own(object{"source": "today", "show": "list"})}},
		"name":      {"own": []object{own(object{"key": "first"})}},
	} {
		tech.do("PUT", "/api/day/layout", bad, 422)
		if get(tech) != "<nil>" {
			t.Errorf("%s was kept", name)
		}
	}
	tech.do("PUT", "/api/day/layout", object{"tiles": []object{tile("own:1", 0, 0, 3, 2), tile("today", 3, 0, 9, 5)}, "own": []object{own(nil)}, "home": true, "phone": []string{"today", "own:1"}}, 200)
	if got := get(tech); got != "map[home:true own:[map[key:own:1 query:priority=urgent show:count source:tickets title:Dringend tone:red]] phone:[today own:1] tiles:[map[h:2 key:own:1 w:3 x:0 y:0] map[h:5 key:today w:9 x:3 y:0]]]" || home(tech) != true {
		t.Errorf("layout: %s", got)
	}
	if get(admin) != "<nil>" || home(admin) != false {
		t.Error("it is that of one user only")
	}
	tech.do("DELETE", "/api/day/layout", nil, 200)
	if get(tech) != "<nil>" || home(tech) != false {
		t.Error("back to the usual one")
	}

	// the two columns of 0.15 are still understood
	if err := admin.st.SetLayout(context.Background(), 2, &store.Layout{Left: []string{"today"}, Right: []string{"first"}}); err != nil {
		t.Fatal(err)
	}
	if got := get(tech); got != "map[home:false left:[today] right:[first]]" {
		t.Errorf("an older layout: %s", got)
	}
}

// A number counts the same tickets as the list behind it.
func TestCountTickets(t *testing.T) {
	_, tech := newServer(t)
	ids := []int64{}
	for i, priority := range []string{"urgent", "normal", "normal", "low"} {
		ids = append(ids, tech.id("POST", "/api/tickets", object{"title": fmt.Sprint("Ticket ", i), "priority": priority}))
	}
	tech.do("POST", ticketPath(ids[1])+"/watch", object{}, 200)
	tech.do("PUT", ticketPath(ids[3])+"/snooze", object{"until": time.Now().AddDate(0, 0, 3).Format(time.DateOnly)}, 200)
	for query, want := range map[string]int{"": 3, "state=all": 4, "priority=urgent": 1, "state=asleep": 1, "q=ticket+2": 2, "assignee=2": 0, "state=working": -1, "state=new": -1, "state=waiting": 0} {
		n := int(tech.do("GET", "/api/tickets/count?"+query, nil, 200)["count"].(float64))
		if list := tech.list("/api/tickets?" + query); n != len(list) || (want >= 0 && n != want) {
			t.Errorf("%q: %d, the list has %d, want %d", query, n, len(list), want)
		}
	}
}
