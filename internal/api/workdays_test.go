package api

import (
	"fmt"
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
	// the gaps of others are for those who correct their times
	dispo.do("GET", days+"&user=2", nil, 403)
	bill.do("GET", days+"&user=2", nil, 200)
	admin.do("GET", days+"&user=2", nil, 200)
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
