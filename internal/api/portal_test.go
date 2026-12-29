package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"pk95ticket/internal/store"
)

// visitor is a browser that nobody has signed in with.
func (c *client) visitor() *client {
	jar, _ := cookiejar.New(nil)
	return &client{T: c.T, url: c.url, http: &http.Client{Jar: jar}, st: c.st}
}

func (c *client) portalOn() {
	c.Helper()
	set, err := c.st.Settings(context.Background())
	if err != nil {
		c.Fatal(err)
	}
	set.PortalOn = true
	if err := c.st.SaveSettings(context.Background(), set); err != nil {
		c.Fatal(err)
	}
}

// contact makes an access and signs in with it, all the way through the invitation.
func (c *client) contact(customer int64, name string, all bool) *client {
	c.Helper()
	id := c.id("POST", fmt.Sprintf("/api/customers/%d/contacts", customer), object{"name": name, "email": name + "@kunde.example", "all_tickets": all})
	link := c.do("POST", fmt.Sprintf("/api/contacts/%d/invite", id), object{}, 200)["link"].(string)
	_, token, _ := strings.Cut(link, "/portal/invite#")
	v := c.visitor()
	v.do("POST", "/api/portal/invite/check", object{"token": token}, 200)
	v.do("POST", "/api/portal/invite", object{"token": token, "password": "short"}, 422)
	v.do("POST", "/api/portal/invite", object{"token": token, "password": "geheim-geheim"}, 200)
	c.visitor().do("POST", "/api/portal/invite", object{"token": token, "password": "geheim-geheim"}, 404) // only once
	return v
}

// form sends fields and a file as the pages do.
func (c *client) form(path string, fields map[string]string, file string, want int) map[string]any {
	c.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if file != "" {
		p, _ := w.CreateFormFile("files", file)
		_, _ = p.Write([]byte("content of " + file))
	}
	_ = w.Close()
	req, _ := http.NewRequest("POST", c.url+path, &b)
	req.Header.Set("X-PK95", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.http.Do(req)
	if err != nil {
		c.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		c.Fatalf("POST %s: %d, want %d: %s", path, res.StatusCode, want, raw)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (c *client) raw(path string) (int, string) {
	c.Helper()
	res, err := c.http.Get(c.url + path)
	if err != nil {
		c.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (c *client) portalList() (ids []int64) {
	c.Helper()
	code, raw := c.raw("/api/portal/tickets")
	var list []struct{ ID int64 }
	if code != 200 || json.Unmarshal([]byte(raw), &list) != nil {
		c.Fatalf("list: %d %s", code, raw)
	}
	for _, t := range list {
		ids = append(ids, t.ID)
	}
	return ids
}

// The most important test of the portal: nobody sees what is not theirs, and nothing internal gets out.
func TestPortalKeepsSecrets(t *testing.T) {
	admin, tech := newServer(t)
	ctx := context.Background()
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde", "mail_match": "kunde.example", "note": "SECRET customer note"})
	other := admin.id("POST", "/api/customers", object{"name": "Andere"})
	admin.visitor().do("GET", "/api/portal/session", nil, 404) // off until somebody wants it
	admin.portalOn()
	boss, clerk, stranger := admin.contact(mine, "boss", true), admin.contact(mine, "clerk", false), admin.contact(other, "stranger", true)

	ticket := tech.id("POST", "/api/tickets", object{"title": "Server", "description": "SECRET description", "customer_id": mine})
	path := fmt.Sprintf("/api/portal/tickets/%d", ticket)
	tech.do("POST", fmt.Sprintf("/api/tickets/%d/notes", ticket), object{"text": "SECRET note"}, 200)
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	tech.do("POST", fmt.Sprintf("/api/tickets/%d/positions", ticket), object{"service_id": service, "note": "SECRET plan", "times": []object{{"day": "2026-12-01", "start": "09:00", "end": "10:00", "note": "SECRET work"}}}, 200)
	tech.do("POST", fmt.Sprintf("/api/tickets/%d/tasks", ticket), object{"text": "SECRET point"}, 200)
	upload := []store.Upload{{Name: "vertrag.txt", Mime: "text/plain", Data: []byte("SECRET file")}}
	for _, err := range []error{
		admin.st.AddFiles(ctx, ticket, upload),
		admin.st.AddSent(ctx, ticket, "a@x", "Technik", "An: einkauf@lieferant.example\n[T-1001] Preis\nAnhang: vertrag.txt\n\nSECRET price request", upload),
		admin.st.AddSent(ctx, ticket, "b@x", "Technik", "An: boss@kunde.example\n[T-1001] Server\n\nHello customer", []store.Upload{{Name: "plan.txt", Mime: "text/plain", Data: []byte("for you")}}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	project := admin.id("POST", "/api/projects", object{"title": "SECRET project", "customer_id": mine})
	tech.do("PUT", fmt.Sprintf("/api/tickets/%d/project", ticket), object{"project": project}, 200)
	tech.do("POST", fmt.Sprintf("/api/tickets/%d/appointments", ticket), object{"kind": "work", "user_id": 2, "day": "2031-03-04", "start": "09:00", "end": "10:00", "note": "SECRET block"}, 200)
	chat, err := admin.st.StartChat(ctx, ticket, "KI", store.ChatMessage{Text: "SECRET step"})
	if err == nil {
		err = admin.st.AddToChat(ctx, chat, "Technik", "SECRET answer", upload, store.ChatMessage{Text: "SECRET next step"})
	}
	if err != nil {
		t.Fatal(err)
	}

	_, raw := boss.raw(path)
	if strings.Contains(raw, "SECRET") || strings.Contains(raw, "vertrag") || strings.Contains(raw, "2031-03-04") || !strings.Contains(raw, "Hello customer") || !strings.Contains(raw, "plan.txt") {
		t.Errorf("what the customer gets: %s", raw)
	}
	for id, want := range map[int]int{1: 404, 2: 404, 3: 200, 4: 404} { // uploaded inside, sent to a supplier, sent to them, shown to the AI
		if code, body := boss.raw(fmt.Sprintf("%s/files/%d", path, id)); code != want || strings.Contains(body, "SECRET") {
			t.Errorf("file %d: %d %s", id, code, body)
		}
	}

	// others: the clerk sees only the own ones, another customer nothing, and nobody anything inside
	for name, c := range map[string]*client{"clerk": clerk, "stranger": stranger, "nobody": admin.visitor()} {
		want := 404
		if name == "nobody" {
			want = 401
		}
		c.do("GET", path, nil, want)
		c.do("GET", path+"/files/3", nil, want)
		c.do("GET", path+"/reports/1", nil, want)
		if name != "nobody" {
			c.form(path+"/messages", map[string]string{"text": "x"}, "", want)
			if got := c.portalList(); len(got) != 0 {
				t.Errorf("%s sees %v", name, got)
			}
		}
	}
	for _, p := range []string{"/api/tickets", "/api/tickets/1", "/api/customers", "/api/files/1", "/api/users", "/api/settings", "/api/customers/1/contacts", "/api/stats?from=2026-01-01&to=2026-01-02"} {
		boss.do("GET", p, nil, 401)
	}
	admin.do("GET", "/api/portal/tickets", nil, 401) // and an administrator is nobody there

	// a hidden ticket is not there, not even by its number
	tech.do("PUT", fmt.Sprintf("/api/tickets/%d", ticket), object{"title": "Server", "customer_id": mine, "status": "open", "priority": "normal", "hidden": true}, 200)
	boss.do("GET", path, nil, 404)
	if got := boss.portalList(); len(got) != 0 {
		t.Errorf("hidden: %v", got)
	}
}

func TestPortalConversation(t *testing.T) {
	admin, tech := newServer(t)
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	admin.portalOn()
	clerk, boss := admin.contact(mine, "clerk", false), admin.contact(mine, "boss", true)
	clerk.form("/api/portal/tickets", map[string]string{"title": " ", "text": ""}, "", 422)
	id := int64(clerk.form("/api/portal/tickets", map[string]string{"title": "Drucker\nklemmt", "text": "Seit heute.", "blocked": "true"}, "foto.txt", 200)["id"].(float64))
	d := tech.do("GET", fmt.Sprintf("/api/tickets/%d", id), nil, 200)
	if d["title"] != "Drucker klemmt" || d["source"] != "portal" || d["priority"] != "high" || d["accepted"] != false || d["email"] != "clerk@kunde.example" || d["customer"] != "Kunde" || len(d["files"].([]any)) != 1 {
		t.Errorf("new ticket: %v", d)
	}
	path := fmt.Sprintf("/api/portal/tickets/%d", id)
	if _, body := clerk.raw(path + "/files/1"); body != "content of foto.txt" {
		t.Errorf("own file: %s", body)
	}
	if n := len(boss.portalList()); n != 1 {
		t.Errorf("the boss sees it too: %d", n)
	}
	ticket := object{"title": "Drucker klemmt", "customer_id": mine, "status": "done", "priority": "high"}
	tech.do("PUT", fmt.Sprintf("/api/tickets/%d", id), ticket, 200)
	clerk.form(path+"/messages", map[string]string{"text": "Klemmt wieder."}, "", 200)
	if d := tech.do("GET", fmt.Sprintf("/api/tickets/%d", id), nil, 200); d["status"] != "open" || d["events"].([]any)[1].(map[string]any)["kind"] != "portal" {
		t.Errorf("an answer opens it again: %v", d["status"])
	}
	due, err := admin.st.Notices(context.Background())
	if err != nil || len(due) != 2 || due[0].Kind != store.NoticeNew || due[1].Kind != store.NoticeAnswer {
		t.Errorf("notices: %+v, %v", due, err)
	}

	// a mail of a known person belongs to the customer, whatever its domain
	if got, _ := admin.st.CustomerByMail(context.Background(), "Clerk@kunde.example"); got != mine {
		t.Errorf("customer of the mail: %d", got)
	}

	// signed reports, without what we keep about the customer
	tech.do("POST", fmt.Sprintf("/api/tickets/%d/reports", id), object{"signer": "Clerk", "signature": signature()}, 200)
	if code, body := clerk.raw(path + "/reports/1"); code != 200 || !strings.Contains(body, "Drucker klemmt") || strings.Contains(body, "clerk@") {
		t.Errorf("report: %d %s", code, body)
	}

	// handed over: read only
	tech.do("PUT", fmt.Sprintf("/api/tickets/%d", id), ticket, 200)
	admin.do("POST", fmt.Sprintf("/api/tickets/%d/charge", id), object{"charge": "yes"}, 200)
	admin.do("POST", "/api/handovers", object{"ids": []int64{id}}, 200)
	clerk.form(path+"/messages", map[string]string{"text": "Noch etwas"}, "", 409)

	// flooding stops
	for i := 0; ; i++ {
		if i > portalPerHour {
			t.Fatal("no end to it")
		}
		req, _ := http.NewRequest("POST", clerk.url+"/api/portal/tickets", strings.NewReader("--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nx\r\n--b--\r\n"))
		req.Header.Set("X-PK95", "1")
		req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
		res, err := clerk.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 429 {
			break
		}
	}
}

func TestPortalSignIn(t *testing.T) {
	admin, _ := newServer(t)
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	contact := object{"name": "Clerk", "email": "clerk@kunde.example"}
	first := admin.id("POST", fmt.Sprintf("/api/customers/%d/contacts", mine), contact)
	path := fmt.Sprintf("/api/contacts/%d", first)
	admin.do("POST", path+"/invite", object{}, 409) // the portal is off
	admin.portalOn()
	admin.do("POST", fmt.Sprintf("/api/customers/%d/contacts", mine), contact, 422) // one address, one access
	login := func(c *client, password string, want int) {
		t.Helper()
		c.do("POST", "/api/portal/login", object{"email": "Clerk@Kunde.example", "password": password}, want)
	}
	login(admin.visitor(), "", 401) // without a password nobody gets in
	token := func() string {
		_, out, _ := strings.Cut(admin.do("POST", path+"/invite", object{}, 200)["link"].(string), "#")
		return out
	}
	old, valid := token(), token()
	admin.visitor().do("POST", "/api/portal/invite", object{"token": old, "password": "geheim-geheim"}, 404)
	c := admin.visitor()
	c.do("POST", "/api/portal/invite", object{"token": valid, "password": "geheim-geheim"}, 200)
	c.do("GET", "/api/portal/tickets", nil, 200)
	second := admin.visitor()
	login(second, "geheim-geheim", 200)
	second.do("POST", "/api/portal/logout", nil, 200)
	second.do("GET", "/api/portal/tickets", nil, 401)

	// without our header another site could act for them
	res, err := c.http.Post(c.url+"/api/portal/logout", "application/json", nil)
	if err != nil || res.StatusCode != 403 {
		t.Error("the header is needed here too")
	}

	// locked: out at once, and the old password no longer helps
	lock := object{"name": "Clerk", "email": "clerk@kunde.example", "active": false}
	admin.do("PUT", path, lock, 200)
	c.do("GET", "/api/portal/tickets", nil, 401)
	login(c, "geheim-geheim", 401)
	admin.do("POST", path+"/invite", object{}, 409)
	lock["active"] = true
	admin.do("PUT", path, lock, 200)
	login(c, "geheim-geheim", 200)
	// another address is another person
	lock["email"] = "new@kunde.example"
	admin.do("PUT", path, lock, 200)
	c.do("GET", "/api/portal/tickets", nil, 401)
	c.do("POST", "/api/portal/login", object{"email": "new@kunde.example", "password": "geheim-geheim"}, 401)

	// an archived customer has no portal
	other := admin.contact(mine, "boss", true)
	admin.do("PUT", fmt.Sprintf("/api/customers/%d", mine), object{"name": "Kunde", "archived": true}, 200)
	other.do("GET", "/api/portal/tickets", nil, 401)

	// guessing is slowed down
	for range 8 {
		req, _ := http.NewRequest("POST", admin.url+"/api/portal/login", strings.NewReader(`{"email":"boss@kunde.example","password":"wrong"}`))
		req.Header.Set("X-PK95", "1")
		if res, err = c.http.Do(req); err != nil {
			t.Fatal(err)
		}
	}
	if res.StatusCode != 429 {
		t.Errorf("guessing: %d", res.StatusCode)
	}
}

func TestContracts(t *testing.T) {
	admin, tech := newServer(t)
	dispo := admin.as("dispo", store.RoleDispatcher)
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde", "quota": 120, "quota_period": "month"})
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	plan := object{"title": "Wartung", "customer_id": mine, "priority": "normal", "unit": "month", "step": 1, "next": "2030-01-31", "lead": 7, "service_id": service, "checklist": "- Updates\n\n* Sicherung prüfen", "active": true}
	dispo.do("POST", "/api/plans", object{"title": "", "unit": "day"}, 422)
	id := dispo.id("POST", "/api/plans", plan)
	ticket := dispo.id("POST", fmt.Sprintf("/api/plans/%d/run", id), nil)
	path := fmt.Sprintf("/api/tickets/%d", ticket)
	d := tech.do("GET", path, nil, 200)
	if d["due"] != "2030-01-31" || d["source"] != "plan" || d["accepted"] != true || d["respond_by"] != 0.0 || len(d["checklist"].([]any)) != 2 || len(d["positions"].([]any)) != 1 {
		t.Errorf("ticket of a plan: %v", d)
	}
	tech.do("PUT", "/api/tasks/1", object{"done": true}, 200)
	if d = tech.do("GET", path, nil, 200); d["tasks_done"] != 1.0 || d["status"] != "open" || d["checklist"].([]any)[1].(map[string]any)["text"] != "Sicherung prüfen" {
		t.Errorf("ticked: %v", d["checklist"])
	}
	tech.do("DELETE", "/api/tasks/2", nil, 200)
	today := time.Now().Format(time.DateOnly)
	tech.do("POST", path+"/times", object{"service_id": service, "day": today, "start": "00:00", "end": "01:30"}, 200)
	if q := tech.do("GET", path, nil, 200)["quota"].(map[string]any); q["used"] != 90.0 || q["minutes"] != 120.0 {
		t.Errorf("quota: %v", q)
	}
	s := dispo.do("GET", "/api/stats?from="+today+"&to="+today, nil, 200)
	if s["new"] != 1.0 || s["worked"] != 90.0 || s["charged"] != 90.0 || len(s["customers"].([]any)) != 1 || len(s["users"].([]any)) != 1 {
		t.Errorf("stats: %v", s)
	}
	dispo.do("DELETE", fmt.Sprintf("/api/plans/%d", id), nil, 200)
	tech.do("GET", path, nil, 200)

	// settings of the response times
	admin.do("PUT", "/api/settings", object{"sla_on": true, "hours": []object{{"from": "17:00", "to": "08:00"}, {}, {}, {}, {}, {}, {}}}, 422)
	closed := object{"from": "", "to": ""}
	admin.do("PUT", "/api/settings", object{"sla_on": true, "hours": []object{closed, closed, closed, closed, closed, closed, closed}}, 422)
	admin.do("PUT", "/api/settings", object{"days_off": []string{"Weihnachten"}}, 422)
	admin.do("PUT", "/api/settings", object{"sla_on": true, "sla": object{"high": 60}, "days_off": []string{today, today}}, 200)
	if set, err := admin.st.Settings(context.Background()); err != nil || !set.SLAOn || set.SLA["high"] != 60 || len(set.DaysOff) != 1 {
		t.Errorf("settings: %+v, %v", set.SLA, err)
	}
	admin.do("PUT", fmt.Sprintf("/api/customers/%d", mine), object{"name": "Kunde", "sla": object{"minutes": object{"normal": 15}, "always": true}}, 200)
	n := dispo.id("POST", "/api/tickets", object{"title": "x", "customer_id": mine})
	if d := tech.do("GET", fmt.Sprintf("/api/tickets/%d", n), nil, 200); d["respond_by"].(float64)-d["created"].(float64) != 900 {
		t.Errorf("the customer's own time: %v", d["respond_by"])
	}
}
