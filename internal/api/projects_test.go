package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPlanning(t *testing.T) {
	admin, tech := newServer(t)
	customer := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	id := admin.id("POST", "/api/tickets", object{"title": "Server", "customer_id": customer})
	day := time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	path := ticketPath(id) + "/appointments"
	block := object{"kind": "work", "user_id": 2, "day": day, "start": "09:00", "end": "11:00"}

	// technicians reserve their own time, nothing else
	tech.do("POST", path, object{"kind": "visit", "user_id": 2, "day": day, "start": "09:00", "end": "11:00"}, 403)
	tech.do("POST", path, object{"user_id": 2, "day": day, "start": "09:00", "end": "11:00"}, 403) // a visit, if nobody says
	tech.do("POST", path, object{"kind": "work", "user_id": 1, "day": day, "start": "09:00", "end": "11:00"}, 403)
	mine := tech.id("POST", path, block)
	theirs := admin.id("POST", path, object{"kind": "work", "user_id": 1, "day": day, "start": "09:00", "end": "11:00"})
	visit := admin.id("POST", path, object{"kind": "visit", "user_id": 2, "day": day, "start": "12:00", "end": "13:00"})
	for _, other := range []int64{theirs, visit} {
		tech.do("PUT", fmt.Sprintf("/api/appointments/%d", other), block, 403)
		tech.do("DELETE", fmt.Sprintf("/api/appointments/%d", other), nil, 403)
	}
	tech.do("PUT", fmt.Sprintf("/api/appointments/%d", mine), object{"kind": "visit", "user_id": 2, "day": day, "start": "08:00", "end": "10:00"}, 200)
	for _, x := range tech.do("GET", ticketPath(id), nil, 200)["appointments"].([]any) {
		if a := x.(map[string]any); a["id"] == float64(mine) && a["kind"] != "work" {
			t.Error("reserved time became an appointment with the customer")
		}
	}
	tech.do("PUT", fmt.Sprintf("/api/appointments/%d", mine), object{"kind": "work", "user_id": 2, "day": day, "start": "08:00", "end": "10:00"}, 200)
	if r := tech.do("POST", path, object{"kind": "work", "user_id": 2, "day": day, "start": "12:30", "end": "14:00"}, 409); r["fields"].(map[string]any)["overlap"] == nil {
		t.Errorf("overlap: %v", r)
	}
	tech.do("PUT", ticketPath(id)+"/planned", object{"minutes": 240}, 200)
	tech.do("PUT", ticketPath(id)+"/planned", object{"minutes": -1}, 422)
	d := tech.do("GET", ticketPath(id), nil, 200)
	if d["planned"] != 240.0 || d["reserved"] != 300.0 || len(d["appointments"].([]any)) != 3 {
		t.Errorf("ticket: %v %v", d["planned"], d["reserved"])
	}
	if got := tech.do("GET", fmt.Sprintf("/api/customers/%d/overview", customer), nil, 200)["appointments"].([]any); len(got) != 1 {
		t.Errorf("appointments with the customer: %v", got)
	}

	// reserved time is no reaction
	admin.do("PUT", "/api/settings", object{"sla_on": true}, 200)
	late := admin.id("POST", "/api/tickets", object{"title": "Neu", "priority": "urgent"})
	admin.do("POST", ticketPath(late)+"/appointments", object{"kind": "work", "user_id": 1, "day": day, "start": "15:00", "end": "16:00"}, 200)
	if d := admin.do("GET", ticketPath(late), nil, 200); d["responded"] != 0.0 {
		t.Errorf("responded: %v", d["responded"])
	}

	free := tech.do("GET", "/api/free?user=2&minutes=60", nil, 200)
	if len(free["slots"].([]any)) != 5 || len(free["parts"].([]any)) != 0 {
		t.Errorf("free: %v", free)
	}
	free = tech.do("GET", "/api/free?user=2&minutes=1200", nil, 200) // 20 hours
	sum := 0.0
	for _, x := range free["parts"].([]any) {
		sum += x.(map[string]any)["minutes"].(float64)
	}
	if len(free["slots"].([]any)) != 0 || sum != 1200 {
		t.Errorf("spread: %v", free)
	}
	tech.do("GET", "/api/free?user=2&minutes=0", nil, 422)
}

func TestProjectRoutes(t *testing.T) {
	admin, tech := newServer(t)
	a, b := admin.id("POST", "/api/customers", object{"name": "A"}), admin.id("POST", "/api/customers", object{"name": "B"})
	admin.do("POST", "/api/projects", object{"title": " "}, 422)
	admin.do("POST", "/api/projects", object{"title": "x", "customer_id": 99}, 422)
	p := admin.id("POST", "/api/projects", object{"title": "Neuer Server", "customer_id": a})
	path := fmt.Sprintf("/api/projects/%d", p)
	tech.do("POST", path+"/tickets", object{"titles": "\n"}, 422)
	tech.do("POST", path+"/tickets", object{"titles": "x", "assignee_id": 1}, 403)
	if got := tech.do("POST", path+"/tickets", object{"titles": "Einrichten\n- Daten", "planned": 60, "assignee_id": 2}, 200)["ids"].([]any); len(got) != 2 {
		t.Fatalf("tickets: %v", got)
	}
	d := tech.do("GET", path, nil, 200)
	list := d["tickets"].([]any)
	if list[1].(map[string]any)["title"] != "Daten" || list[0].(map[string]any)["accepted"] != false || d["project"].(map[string]any)["planned"] != 120.0 {
		t.Errorf("project: %v", d)
	}
	foreign := admin.id("POST", "/api/tickets", object{"title": "x", "customer_id": b})
	tech.do("PUT", ticketPath(foreign)+"/project", object{"project": p}, 409)
	admin.do("PUT", path, object{"title": "Neuer Server", "customer_id": b}, 409)
	copied := admin.id("POST", path+"/copy", object{"title": "Noch einer", "customer_id": b})
	if d := admin.do("GET", fmt.Sprintf("/api/projects/%d", copied), nil, 200); len(d["tickets"].([]any)) != 2 {
		t.Errorf("copy: %v", d)
	}
	admin.do("PUT", path+"/done", object{"done": true}, 200)
	admin.do("DELETE", path, nil, 200)
	admin.do("GET", path, nil, 404)
}

// The map service gets addresses only, each once, and none of private customers.
func TestRoutes(t *testing.T) {
	admin, tech := newServer(t)
	var asked []string
	status := 200
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		asked = append(asked, r.URL.Path+" "+r.URL.Query().Get("text")+string(raw))
		if r.Header.Get("Authorization") != "key-1" || r.URL.Query().Get("api_key") != "" {
			http.Error(w, "no", 403)
			return
		}
		if status != 200 {
			http.Error(w, "no", status)
			return
		}
		switch {
		case r.URL.Path == "/pelias/v1/search" && strings.Contains(r.URL.Query().Get("text"), "Nirgends"):
			fmt.Fprint(w, `{"features":[]}`)
		case r.URL.Path == "/pelias/v1/search":
			layer := "address"
			if strings.Contains(r.URL.Query().Get("text"), "Dorf") {
				layer = "locality"
			}
			_ = json.NewEncoder(w).Encode(object{"features": []object{{"geometry": object{"coordinates": []float64{13.4 + float64(len(asked))/100, 52.5}}, "properties": object{"layer": layer}}}})
		case r.URL.Path == "/openrouteservice/v2/directions/driving-car/geojson" && r.Method == "POST":
			fmt.Fprint(w, `{"features":[{"geometry":{"coordinates":[[13.4,52.5],[13.41,52.51,34],[13.42,52.52]]},"properties":{"summary":{"distance":7766.4,"duration":1321}}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(service.Close)
	customer := func(more object) int64 {
		c := object{"name": "GEHEIMNAME", "street": "Am Markt 3", "zip": "12345", "city": "Musterstadt"}
		for k, v := range more {
			c[k] = v
		}
		return admin.id("POST", "/api/customers", c)
	}
	ticket := func(c int64) int64 {
		return admin.id("POST", "/api/tickets", object{"title": "GEHEIM", "customer_id": c})
	}
	route := func(id int64) map[string]any { t.Helper(); return tech.do("GET", ticketPath(id)+"/route", nil, 200) }
	one := ticket(customer(nil))
	if got := route(one); got["off"] != true {
		t.Errorf("not switched on: %v", got)
	}
	settings := object{"map_on": true, "map_url": service.URL, "map_key": "key-1", "map_start": "Musterweg 1\n12345 Musterstadt"}
	admin.do("PUT", "/api/settings", object{"map_on": true}, 422) // no key, no start
	admin.do("PUT", "/api/settings", object{"map_on": true, "map_url": "http://maps.example", "map_start": "x"}, 422)
	admin.do("PUT", "/api/settings", settings, 200)
	if got := admin.do("GET", "/api/settings", nil, 200); got["map_key_set"] != true || strings.Contains(fmt.Sprint(got), "key-1") {
		t.Error("the key does not come back")
	}
	got := route(one)
	if got["meters"] != 7766.0 || got["minutes"] != 23.0 || got["from"] != "Büro" || got["exact"] != true || len(got["line"].([]any)) != 3 || got["to"] != "Am Markt 3, 12345 Musterstadt" {
		t.Errorf("route: %v", got)
	}
	if len(asked) != 3 || !strings.Contains(asked[2], `"coordinates":[[13.41,52.5],[13.42,52.5]]`) {
		t.Errorf("asked: %q", asked)
	}
	route(one)
	route(ticket(customer(object{"name": "Nachbar"}))) // the same address
	if len(asked) != 3 {
		t.Errorf("known ways are asked for again: %q", asked)
	}
	if got := route(ticket(customer(object{"street": "Privat 1", "no_map": true}))); got["off"] != true || len(asked) != 3 {
		t.Errorf("a private customer: %v %q", got, asked)
	}
	if got := route(ticket(customer(object{"street": ""}))); got["off"] != true {
		t.Errorf("no address: %v", got)
	}
	if got := route(ticket(customer(object{"street": "Dorf 1"}))); got["exact"] != false {
		t.Errorf("only the town is known: %v", got)
	}
	if got := route(ticket(customer(object{"street": "Nirgends 1"}))); !strings.Contains(fmt.Sprint(got["problem"]), "Nirgends 1") {
		t.Errorf("unknown address: %v", got)
	}
	status = 429
	if got := route(ticket(customer(object{"street": "Neu 1"}))); !strings.Contains(fmt.Sprint(got["problem"]), "Kontingent") {
		t.Errorf("too many: %v", got)
	}
	status = 200
	if all := strings.Join(asked, "\n"); strings.Contains(all, "GEHEIM") || strings.Contains(all, "Privat") {
		t.Errorf("what the service gets: %s", all)
	}
	// the key stays with the server it was entered for
	admin.do("PUT", "/api/settings", object{"map_url": "https://api.heigit.org"}, 422)

	// the second visit of a day begins at the first
	day := time.Now().AddDate(0, 0, 2).Format(time.DateOnly)
	date := func(id int64, start, end string) int64 {
		return admin.id("POST", ticketPath(id)+"/appointments", object{"user_id": 2, "day": day, "start": start, "end": end})
	}
	first, second := date(one, "08:00", "09:00"), date(ticket(customer(object{"name": "Zweiter", "street": "Weg 2"})), "10:00", "11:00")
	if got := tech.do("GET", fmt.Sprintf("/api/appointments/%d/route", first), nil, 200); got["from"] != "Büro" {
		t.Errorf("first: %v", got)
	}
	if got := tech.do("GET", fmt.Sprintf("/api/appointments/%d/route", second), nil, 200); got["from"] != "GEHEIMNAME" || got["minutes"] != 23.0 {
		t.Errorf("second: %v", got)
	}
}

func TestTrip(t *testing.T) {
	admin, tech := newServer(t)
	road, flat := admin.id("POST", "/api/services", object{"name": "Fahrzeit", "unit": "hour"}), admin.id("POST", "/api/services", object{"name": "Anfahrt", "unit": "flat"})
	one, two := tech.id("POST", "/api/tickets", object{"title": "x"}), tech.id("POST", "/api/tickets", object{"title": "y"})
	tech.do("POST", "/api/trip/arrive", object{}, 409)
	tech.do("POST", ticketPath(one)+"/trip", nil, 200)
	tech.do("POST", ticketPath(two)+"/trip", nil, 409)
	admin.do("POST", ticketPath(two)+"/trip", nil, 200) // everybody has a car
	if got := tech.do("GET", "/api/trip", nil, 200); got["ticket_id"] != float64(one) {
		t.Errorf("trip: %v", got)
	}
	tech.do("POST", "/api/trip/arrive", object{"service_id": road, "day": "2026-12-28", "start": "08:00", "end": "08:00"}, 422)
	tech.do("POST", "/api/trip/arrive", object{"service_id": road, "day": "2026-12-28", "start": "08:00", "end": "08:25", "note": "Anfahrt, 12 km", "watch": true}, 200)
	d := tech.do("GET", ticketPath(one), nil, 200)
	if d["minutes"] != 25.0 || d["status"] != "open" {
		t.Errorf("ticket: %v %v", d["minutes"], d["status"])
	}
	tech.do("POST", ticketPath(two)+"/trip", nil, 200)
	tech.do("POST", "/api/trip/arrive", object{"service_id": flat}, 200)
	d = tech.do("GET", ticketPath(two), nil, 200)
	if p := d["positions"].([]any); len(p) != 1 || p[0].(map[string]any)["quantity"] != 1000.0 || d["minutes"] != 0.0 {
		t.Errorf("flat: %v", d["positions"])
	}
	tech.do("DELETE", "/api/trip", nil, 404)
	admin.do("DELETE", "/api/trip", nil, 200)
}
