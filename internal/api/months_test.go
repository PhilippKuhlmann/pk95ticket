package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"pk95ticket/internal/store"
)

func TestViews(t *testing.T) {
	admin, tech := newServer(t)
	dispo := admin.as("dispo", store.RoleDispatcher)
	names := func(c *client) string {
		t.Helper()
		var out []string
		for _, v := range c.list("/api/views") {
			out = append(out, fmt.Sprint(v["name"], "?", v["query"]))
		}
		return strings.Join(out, " ")
	}
	tech.do("POST", "/api/views", object{"name": " ", "query": ""}, 422)
	tech.do("POST", "/api/views", object{"name": "x", "shared": true}, 422)
	own := tech.id("POST", "/api/views", object{"name": "Meine", "query": "state=waiting&evil=%22onload&assignee=2"})
	all := dispo.id("POST", "/api/views", object{"name": "Dringend", "query": "priority=urgent&assignee=-1", "shared": true})
	if got := names(tech); got != "Meine?assignee=2&state=waiting Dringend?assignee=-1&priority=urgent" {
		t.Errorf("own and shared, only with what the list knows: %s", got)
	}
	if got := names(admin); got != "Dringend?assignee=-1&priority=urgent" {
		t.Errorf("not those of others: %s", got)
	}
	change := object{"name": "Neu", "query": "state=all", "shared": true}
	tech.do("PUT", fmt.Sprintf("/api/views/%d", all), change, 404)
	tech.do("DELETE", fmt.Sprintf("/api/views/%d", all), nil, 404)
	admin.do("PUT", fmt.Sprintf("/api/views/%d", own), change, 404)
	admin.do("PUT", fmt.Sprintf("/api/views/%d", all), change, 200)
	if got := names(dispo); got != "Neu?state=all" {
		t.Errorf("changed by an administrator: %s", got)
	}
	tech.do("DELETE", fmt.Sprintf("/api/views/%d", own), nil, 200)

	tech.id("POST", "/api/tickets", object{"title": "eilig", "priority": "urgent"})
	tech.id("POST", "/api/tickets", object{"title": "normal"})
	if list := tech.list("/api/tickets?priority=urgent"); len(list) != 1 || list[0]["title"] != "eilig" {
		t.Errorf("by priority: %v", list)
	}
}

func TestSetupSteps(t *testing.T) {
	admin, _ := newServer(t)
	state := func(key string) (done, skipped any) {
		t.Helper()
		for _, v := range admin.list("/api/setup-steps") {
			if v["key"] == key {
				return v["done"], v["skipped"]
			}
		}
		t.Fatal("no such step", key)
		return
	}
	if done, _ := state("services"); done != false {
		t.Error("there is no service yet")
	}
	admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	if done, _ := state("services"); done != true {
		t.Error("now there is one")
	}
	admin.do("PUT", "/api/setup-steps", object{"key": "quatsch", "skip": true}, 404)
	for _, skip := range []bool{true, true, false} {
		admin.do("PUT", "/api/setup-steps", object{"key": "outside", "skip": skip}, 200)
		if done, skipped := state("outside"); done != false || skipped != skip {
			t.Errorf("outside: %v %v, want %v", done, skipped, skip)
		}
	}
}

// Hours of others are for those who correct them; the report for a customer names no notes of ours.
func TestMonthPages(t *testing.T) {
	admin, tech := newServer(t)
	customer := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	ticket := tech.id("POST", "/api/tickets", object{"title": "Drucker", "customer_id": customer})
	tech.do("POST", ticketPath(ticket)+"/notes", object{"text": "INTERN"}, 200)
	for _, c := range []*client{admin, tech} {
		c.do("POST", ticketPath(ticket)+"/times", object{"service_id": service, "day": "2026-12-01", "start": "10:00", "end": "10:30", "note": "Treiber erneuert"}, 200)
	}
	if n := len(tech.list("/api/month-hours?month=2026-12")); n != 1 {
		t.Errorf("a technician sees the own hours only: %d", n)
	}
	if n := len(admin.list("/api/month-hours?month=2026-12")); n != 2 {
		t.Errorf("everybody: %d", n)
	}
	admin.do("GET", "/api/month-hours?month=12", nil, 400)
	d := fmt.Sprint(admin.do("GET", fmt.Sprintf("/api/customers/%d/month?month=2026-12", customer), nil, 200))
	if strings.Contains(d, "INTERN") || !strings.Contains(d, "Treiber erneuert") || !strings.Contains(d, "worked:60") {
		t.Errorf("report: %s", d)
	}
	admin.do("GET", "/api/customers/99/month?month=2026-12", nil, 404)

	// the same trouble again
	for range 2 {
		tech.id("POST", "/api/tickets", object{"title": "Drucker druckt Streifen im Empfang", "customer_id": customer})
	}
	last := tech.id("POST", "/api/tickets", object{"title": "Drucker im Empfang druckt wieder Streifen", "customer_id": customer})
	if got := tech.do("GET", ticketPath(last)+"/again", nil, 200)["tickets"].([]any); len(got) != 2 {
		t.Errorf("again: %v", got)
	}

	// deleted by an administrator, and back
	admin.do("DELETE", ticketPath(ticket), nil, 200)
	admin.do("GET", ticketPath(ticket), nil, 404)
	admin.do("POST", fmt.Sprintf("/api/trash/%d/restore", ticket), nil, 200)
	admin.do("GET", ticketPath(ticket), nil, 200)
	admin.do("DELETE", fmt.Sprintf("/api/trash/%d", ticket), nil, 404)
	admin.do("DELETE", ticketPath(ticket), nil, 200)
	admin.do("DELETE", "/api/trash", nil, 200)
	admin.do("POST", fmt.Sprintf("/api/trash/%d/restore", ticket), nil, 404)
}

// list reads an answer that is a list.
func (c *client) list(path string) []map[string]any {
	c.Helper()
	status, raw := c.raw(path)
	var out []map[string]any
	if err := json.Unmarshal([]byte(raw), &out); status != 200 || err != nil {
		c.Fatalf("%s: %d %s %v", path, status, raw, err)
	}
	return out
}
