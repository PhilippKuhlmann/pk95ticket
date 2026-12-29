package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"pk95ticket/internal/store"
)

func ticketPath(id int64) string { return fmt.Sprintf("/api/tickets/%d", id) }

func TestMerge(t *testing.T) {
	admin, tech := newServer(t)
	ctx := context.Background()
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	other := admin.id("POST", "/api/customers", object{"name": "Andere"})
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	into := admin.id("POST", "/api/tickets", object{"title": "Drucker", "priority": "low"})
	from := admin.id("POST", "/api/tickets", object{"title": "Drucker klemmt", "description": "Papierstau", "customer_id": mine, "priority": "high", "email": "a@kunde.example"})
	stranger := admin.id("POST", "/api/tickets", object{"title": "Server", "customer_id": other})
	linked := admin.id("POST", "/api/tickets", object{"title": "Toner"})
	tech.do("POST", ticketPath(from)+"/positions", object{"service_id": service, "times": []object{{"day": "2026-12-01", "start": "09:00", "end": "09:30", "note": "Rolle"}}}, 200)
	tech.do("POST", ticketPath(from)+"/materials", object{"name": "Rolle", "unit": "Stk.", "quantity": 1000}, 200)
	tech.do("POST", ticketPath(from)+"/tasks", object{"text": "Testseite"}, 200)
	tech.do("POST", ticketPath(from)+"/links", object{"ticket": linked}, 200)
	tech.do("POST", ticketPath(from)+"/links", object{"ticket": into}, 200)
	tech.do("POST", ticketPath(from)+"/watch", object{}, 200)
	tech.do("POST", ticketPath(into)+"/watch", object{}, 200)
	if err := admin.st.AddFiles(ctx, from, []store.Upload{{Name: "a.txt", Data: []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	if err := admin.st.AddSent(ctx, from, "sent@x", "Technik", "An: a@kunde.example\nBetreff\n\nText", nil); err != nil {
		t.Fatal(err)
	}

	admin.do("POST", ticketPath(from)+"/merge", object{"into": from}, 404)
	admin.do("POST", ticketPath(from)+"/merge", object{"into": stranger}, 409)
	admin.do("POST", ticketPath(from)+"/merge", object{"into": into}, 200)
	d := tech.do("GET", ticketPath(into), nil, 200)
	if d["customer"] != "Kunde" || d["priority"] != "high" || d["status"] != "open" || d["minutes"] != 30.0 || d["email"] != "a@kunde.example" || len(d["materials"].([]any)) != 1 || len(d["checklist"].([]any)) != 1 || len(d["files"].([]any)) != 1 {
		t.Errorf("everything is there: %v", d)
	}
	if l := d["links"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != float64(linked) {
		t.Errorf("links go along, but not to itself: %v", l)
	}
	if text := d["events"].([]any)[0].(map[string]any)["text"].(string); !strings.Contains(text, admin.st.Number(ctx, from)) || !strings.Contains(text, "Papierstau") {
		t.Errorf("history: %s", text)
	}
	if w, _ := admin.st.Watches(ctx, 2); len(w) != 1 || w[0].TicketID != into || len(w[0].Spans) != 2 {
		t.Errorf("one stopwatch with both times: %+v", w)
	}

	// the empty one is closed for good and in nobody's way
	old := tech.do("GET", ticketPath(from), nil, 200)
	if old["merged_into"] != float64(into) || old["status"] != "done" || old["minutes"] != 0.0 {
		t.Errorf("the old one: %v", old)
	}
	tech.do("PUT", ticketPath(from), object{"title": "x", "customer_id": mine, "status": "open", "priority": "high"}, 409)
	admin.do("POST", ticketPath(from)+"/charge", object{"charge": "yes"}, 409)
	admin.do("POST", ticketPath(from)+"/merge", object{"into": into}, 409)
	for _, state := range []string{"open", "done", "judge", "free"} {
		list, err := admin.st.Tickets(ctx, store.Filter{State: state})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range list {
			if x.ID == from {
				t.Errorf("listed under %s", state)
			}
		}
	}
	// an answer to the old number arrives at the other
	if got, err := admin.st.ThreadTicket(ctx, &store.Mail{FromEmail: "a@kunde.example"}, []string{admin.st.Number(ctx, from)}, mine); err != nil || got != into {
		t.Errorf("an answer goes to %d, %v", got, err)
	}
	if got, err := admin.st.ThreadTicket(ctx, &store.Mail{Refs: []string{"sent@x"}}, nil, 0); err != nil || got != into {
		t.Errorf("by the mail before: %d, %v", got, err)
	}
	// they go with the one they went into, and no number is used again
	last := admin.id("POST", "/api/tickets", object{"title": "z"})
	admin.do("POST", ticketPath(last)+"/merge", object{"into": into}, 200)
	admin.do("DELETE", ticketPath(into), nil, 200)
	tech.do("GET", ticketPath(last), nil, 404)
	if next := admin.id("POST", "/api/tickets", object{"title": "neu"}); next != last+1 {
		t.Errorf("number %d after %d", next, last)
	}
}

func TestBulkAndTemplates(t *testing.T) {
	admin, tech := newServer(t)
	var ids []int64
	for i := range 3 {
		ids = append(ids, admin.id("POST", "/api/tickets", object{"title": fmt.Sprint(i)}))
	}
	r := admin.do("POST", "/api/tickets/bulk", object{"ids": append(ids, ids[0], 99), "status": "waiting", "assignee": 1}, 200)
	if r["changed"] != 3.0 || len(r["refused"].([]any)) != 1 {
		t.Errorf("each once: %v", r)
	}
	if d := tech.do("GET", ticketPath(ids[1]), nil, 200); d["status"] != "waiting" || d["assignee"] != "Chef" || d["title"] != "1" || d["priority"] != "normal" {
		t.Errorf("only what was asked for: %v", d)
	}
	// the same rules as for a single ticket
	if r = tech.do("POST", "/api/tickets/bulk", object{"ids": ids, "priority": "urgent"}, 200); r["changed"] != 0.0 || len(r["refused"].([]any)) != 3 {
		t.Errorf("a technician sets no priority: %v", r)
	}
	if r = admin.do("POST", "/api/tickets/bulk", object{"ids": ids, "assignee": 0}, 200); r["changed"] != 3.0 {
		t.Errorf("nobody: %v", r)
	}
	admin.do("POST", "/api/tickets/bulk", object{"ids": ids}, 400)
	admin.do("POST", "/api/tickets/bulk", object{"ids": ids, "status": "gone"}, 400)
	admin.do("POST", "/api/tickets/bulk", object{"ids": ids, "assignee": 77}, 400)

	service := admin.id("POST", "/api/services", object{"name": "Vor Ort", "unit": "hour"})
	admin.do("POST", "/api/templates", object{"name": "", "priority": "x"}, 422)
	model := admin.id("POST", "/api/templates", object{"name": "Neuer Mitarbeiter", "title": "Arbeitsplatz", "priority": "normal", "service_id": service, "checklist": "- Benutzer\n- Postfach"})
	id := tech.id("POST", "/api/tickets", object{"title": "Arbeitsplatz für Max", "template_id": model})
	if d := tech.do("GET", ticketPath(id), nil, 200); len(d["checklist"].([]any)) != 2 || len(d["positions"].([]any)) != 1 || d["status"] != "new" {
		t.Errorf("made of a template: %v", d)
	}
	tech.do("POST", "/api/tickets", object{"title": "x", "template_id": 99}, 404)
	snippet := admin.id("POST", "/api/snippets", object{"name": "Gruß", "text": "Guten Tag {Kontakt}"})
	admin.do("PUT", fmt.Sprintf("/api/snippets/%d", snippet), object{"name": "Gruß", "text": ""}, 422)
	admin.do("DELETE", fmt.Sprintf("/api/snippets/%d", snippet), nil, 200)
}

func TestCalendar(t *testing.T) {
	admin, tech := newServer(t)
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde", "city": "Ort"})
	ticket := admin.id("POST", "/api/tickets", object{"title": "Server", "customer_id": mine})
	day := time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	date := func(user int, start, end string, more object, want int) map[string]any {
		t.Helper()
		in := object{"user_id": user, "day": day, "start": start, "end": end}
		for k, v := range more {
			in[k] = v
		}
		return admin.do("POST", ticketPath(ticket)+"/appointments", in, want)
	}
	date(1, "08:00", "09:00", nil, 200)
	date(2, "10:00", "11:00", nil, 200)

	// absences: everybody the own ones, and nobody is sent out on a day off
	tech.do("POST", "/api/absences", object{"user_id": 1, "from": day, "to": day, "kind": "vacation"}, 403)
	tech.do("POST", "/api/absences", object{"from": day, "to": "2020-01-01", "kind": "vacation"}, 422)
	away := tech.id("POST", "/api/absences", object{"from": day, "to": day, "kind": "vacation"})
	bosses := admin.id("POST", "/api/absences", object{"user_id": 1, "from": "2027-01-01", "to": "2027-01-02", "kind": "away"})
	tech.do("DELETE", fmt.Sprintf("/api/absences/%d", bosses), nil, 403)
	tech.do("PUT", fmt.Sprintf("/api/absences/%d", bosses), object{"user_id": 2, "from": day, "to": day, "kind": "away"}, 403)
	if r := date(2, "14:00", "15:00", nil, 409); !strings.Contains(r["error"].(string), "Urlaub") {
		t.Errorf("away: %v", r)
	}
	date(2, "14:00", "15:00", object{"force": true}, 200)

	// the subscription: a secret address, only the own, over at once
	path := func(c *client, all bool) string {
		t.Helper()
		url := c.do("POST", "/api/account/calendar", object{"all": all}, 200)["url"].(string)
		return strings.TrimPrefix(url, c.url)
	}
	own := path(tech, false)
	nobody := admin.visitor()
	code, raw := nobody.raw(own)
	if code != 200 || strings.Count(raw, "BEGIN:VEVENT") != 3 || !strings.Contains(raw, "SUMMARY:Kunde: Server") || !strings.Contains(raw, "Urlaub") || strings.Contains(raw, "Chef") {
		t.Errorf("own appointments: %d %s", code, raw)
	}
	all := path(admin, true)
	if _, raw = nobody.raw(all); !strings.Contains(raw, "Chef") || !strings.Contains(raw, "Technik") {
		t.Errorf("of everybody: %s", raw)
	}
	again := path(tech, false)
	if code, _ = nobody.raw(own); code != 404 {
		t.Errorf("the old address: %d", code)
	}
	admin.do("PUT", "/api/users/2", object{"login": "tech", "name": "Technik", "active": false, "roles": []int{2}}, 200)
	if code, _ = nobody.raw(again); code != 404 {
		t.Errorf("of a locked user: %d", code)
	}
	admin.do("DELETE", "/api/account/calendar", nil, 200)
	for _, p := range []string{all, "/api/calendar/", "/api/calendar/.ics", "/api/calendar/x.ics"} {
		if code, _ = nobody.raw(p); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}
	_ = away
}

func TestPortalDates(t *testing.T) {
	admin, tech := newServer(t)
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	other := admin.id("POST", "/api/customers", object{"name": "Andere"})
	admin.portalOn()
	boss, stranger := admin.contact(mine, "boss", true), admin.contact(other, "stranger", true)
	ticket := admin.id("POST", "/api/tickets", object{"title": "Server", "customer_id": mine, "status": "waiting"})
	add := func(days int) int64 {
		t.Helper()
		return admin.id("POST", ticketPath(ticket)+"/appointments", object{"user_id": 2, "day": time.Now().AddDate(0, 0, days).Format(time.DateOnly), "start": "10:00", "end": "11:00"})
	}
	past, next := add(-1), add(2)
	path := func(a int64) string { return fmt.Sprintf("/api/portal/tickets/%d/appointments/%d", ticket, a) }
	stranger.do("POST", path(next), object{"answer": "yes"}, 404)
	boss.do("POST", path(past), object{"answer": "yes"}, 404)
	boss.do("POST", path(next), object{"answer": "maybe"}, 422)
	boss.do("POST", path(next), object{"answer": "other"}, 422)
	boss.do("POST", path(next), object{"answer": "yes"}, 200)
	state := func() (string, string) {
		t.Helper()
		d := tech.do("GET", ticketPath(ticket), nil, 200)
		for _, x := range d["appointments"].([]any) {
			if a := x.(map[string]any); a["id"] == float64(next) {
				return a["answer"].(string), d["status"].(string)
			}
		}
		return "?", ""
	}
	if a, s := state(); a != "yes" || s != "waiting" {
		t.Errorf("a yes changes nothing else: %s %s", a, s)
	}
	boss.do("POST", path(next), object{"answer": "other", "text": "Lieber Mittwoch"}, 200)
	if a, s := state(); a != "other" || s != "open" {
		t.Errorf("somebody has to look at it: %s %s", a, s)
	}
	if _, raw := boss.raw(fmt.Sprintf("/api/portal/tickets/%d", ticket)); !strings.Contains(raw, "Lieber Mittwoch") {
		t.Error("the wish belongs to the conversation")
	}
	// a new time needs a new answer, a new note does not
	change := func(start, note string) {
		t.Helper()
		admin.do("PUT", fmt.Sprintf("/api/appointments/%d", next), object{"user_id": 2, "day": time.Now().AddDate(0, 0, 2).Format(time.DateOnly), "start": start, "end": "12:00", "note": note}, 200)
	}
	change("10:30", "")
	if a, _ := state(); a != "" {
		t.Errorf("after another time: %s", a)
	}
	boss.do("POST", path(next), object{"answer": "yes"}, 200)
	change("10:30", "Schlüssel mitnehmen")
	if a, _ := state(); a != "yes" {
		t.Errorf("after another note: %s", a)
	}
}

func TestAIHelp(t *testing.T) {
	admin, tech := newServer(t)
	status, text, asked := 200, `{"message": "Der Dienst steht.", "next": "Welche IP hat er?", "options": ["Weiß nicht", "", "Weiß nicht", "Steht dran"], "steps": ["1. Dienst prüfen", "- Dienst starten", ""], "cases": [1, 7]}`, ""
	url := aiServer(t, &status, &text, &asked)
	admin.do("PUT", "/api/settings", object{"ai_on": true, "ai_url": url, "ai_token": "token", "ai_model": "zai-org/GLM-5.3-Flash"}, 200)
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde"})
	other := admin.id("POST", "/api/customers", object{"name": "GEHEIMKUNDE"})
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour"})
	add := func(title string, customer int64, work string) int64 {
		t.Helper()
		id := tech.id("POST", "/api/tickets", object{"title": title, "description": "Datenbank nicht erreichbar", "customer_id": customer})
		tech.do("POST", ticketPath(id)+"/positions", object{"service_id": service, "times": []object{{"day": "2026-12-01", "start": "09:00", "end": "09:30", "note": work}}}, 200)
		return id
	}
	old := add("Datenbank nicht erreichbar", other, "Dienst neu gestartet")
	tech.do("PUT", ticketPath(old), object{"title": "Datenbank nicht erreichbar", "description": "Datenbank nicht erreichbar", "customer_id": other, "status": "done", "priority": "normal"}, 200)
	id := add("Datenbank nicht erreichbar", mine, "Server neu gestartet")
	tech.do("POST", ticketPath(id)+"/notes", object{"text": "INTERN"}, 200)
	tech.do("POST", ticketPath(id)+"/tasks", object{"text": "Kunden anrufen"}, 200)

	latest := func() map[string]any {
		t.Helper()
		return tech.do("GET", ticketPath(id), nil, 200)["events"].([]any)[0].(map[string]any)
	}
	entry := tech.id("POST", ticketPath(id)+"/solve", nil)
	begun := "Der Dienst steht.\n\nWelche IP hat er?\n\n- Dienst prüfen\n- Dienst starten\n\nStützt sich auf " + admin.st.Number(context.Background(), old)
	e := latest()
	if e["id"] != float64(entry) || e["kind"] != "ai" || e["text"] != store.ChatHead || e["author"] != "KI, gefragt von Technik" || len(e["chat"].([]any)) != 1 {
		t.Fatalf("the conversation stands in the history: %v", e)
	}
	if m := e["chat"].([]any)[0].(map[string]any); m["text"] != begun || fmt.Sprint(m["options"]) != "[Weiß nicht Steht dran]" {
		t.Errorf("first step: %v", m)
	}
	if !strings.Contains(asked, "Dienst neu gestartet") || !strings.Contains(asked, "Server neu gestartet") || strings.Contains(asked, "GEHEIMKUNDE") || strings.Contains(asked, "INTERN") {
		t.Errorf("what the AI gets: %s", asked)
	}
	text = "Die Datenbank fällt aus."
	tech.do("POST", ticketPath(id)+"/summary", nil, 200)
	if e := latest(); e["text"] != "Zusammenfassung der KI\n\n"+text || !strings.Contains(asked, "Kunden anrufen") || strings.Contains(asked, "INTERN") || strings.Contains(asked, "Dienst neu gestartet") {
		t.Errorf("summary: %v, %s", e, asked)
	}

	// the conversation goes on where the suggestion failed
	talk := fmt.Sprintf("/api/events/%d/chat", entry)
	tech.do("POST", talk, object{"text": " "}, 422)
	text = `{"message": "Dann fehlt ein Recht.", "next": "Ist das Konto gesperrt?", "options": ["Ja", "Nein"], "steps": [], "cases": []}`
	tech.do("POST", talk, object{"text": "Er startet nicht."}, 200)
	first, own := strings.Index(asked, "Der Dienst steht."), strings.Index(asked, "Er startet nicht.")
	if first < strings.Index(asked, "Server neu gestartet") || own < first || !strings.Contains(asked[:first], `"assistant"`) && !strings.Contains(asked, `"role":"assistant"`) {
		t.Errorf("the AI gets the ticket, its suggestion and the answer, in this order: %s", asked)
	}
	text = "Schau in die Ereignisanzeige."
	tech.do("POST", talk, object{"text": "Und nun?"}, 200) // plain words are fine too
	status = 500
	tech.do("POST", talk, object{"text": "VERLOREN"}, 502)
	status = 200
	for _, x := range tech.do("GET", ticketPath(id), nil, 200)["events"].([]any) {
		e := x.(map[string]any)
		if e["id"] != float64(entry) {
			if e["chat"] != nil {
				t.Errorf("only the suggestion is a conversation: %v", e)
			}
			continue
		}
		got := ""
		for _, y := range e["chat"].([]any) {
			m := y.(map[string]any)
			got += fmt.Sprint(m["own"], " ", m["author"], ": ", m["text"], "|")
		}
		if want := "false KI: " + begun + "|true Technik: Er startet nicht.|false KI: Dann fehlt ein Recht.\n\nIst das Konto gesperrt?|true Technik: Und nun?|false KI: Schau in die Ereignisanzeige.|"; got != want {
			t.Errorf("conversation:\n%s\nwant\n%s", got, want)
		}
	}
	tech.do("POST", fmt.Sprintf("/api/events/%d/chat", entry+1), object{"text": "x"}, 404) // the summary

	// what came of it, and what solved it
	note, solved := fmt.Sprintf("/api/events/%d/note", entry), fmt.Sprintf("/api/events/%d/solved", entry)
	state := func() map[string]any {
		t.Helper()
		for _, x := range tech.do("GET", ticketPath(id), nil, 200)["events"].([]any) {
			if e := x.(map[string]any); e["id"] == float64(entry) {
				return e
			}
		}
		return nil
	}
	text = "Der Dienst startete nicht."
	tech.do("POST", note, nil, 200)
	if e := state(); e["text"] != store.ChatHead+"\n\n"+text || e["summed"] != true || e["solved"] != 0.0 || len(e["chat"].([]any)) != 5 {
		t.Errorf("summed up: %v", e)
	}
	if !strings.Contains(asked, "Er startet nicht.") || !strings.Contains(asked, "noch nicht als gel") || strings.Contains(asked, "INTERN") {
		t.Errorf("what the AI sums up: %s", asked)
	}
	tech.do("PUT", solved, object{"solved": true}, 200)
	e = state()
	last := e["chat"].([]any)[4].(map[string]any)
	if e["solved"] != last["id"] || e["summed"] != false {
		t.Errorf("the latest answer solved it, the summary is out of date: %v", e)
	}
	tech.do("POST", note, nil, 200)
	if !strings.Contains(asked, "letzte Vorschlag hat das Problem gel") {
		t.Errorf("the AI knows that it is solved: %s", asked)
	}
	text = `{"message": "Noch was.", "next": "", "options": [], "steps": [], "cases": []}`
	tech.do("POST", talk, object{"text": "Doch nicht"}, 200)
	if e := state(); e["solved"] != 0.0 || e["summed"] != false {
		t.Errorf("whoever goes on asking has not solved it: %v", e)
	}
	tech.do("POST", fmt.Sprintf("/api/events/%d/note", entry+1), nil, 404)
	tech.do("PUT", fmt.Sprintf("/api/events/%d/solved", entry+1), object{"solved": true}, 404)
	text = "Die Datenbank fällt aus."

	// it is for us only
	admin.portalOn()
	boss := admin.contact(mine, "boss", true)
	if _, raw := boss.raw(fmt.Sprintf("/api/portal/tickets/%d", id)); strings.Contains(raw, "KI") || strings.Contains(raw, "Datenbank fällt aus") || strings.Contains(raw, "startet nicht") {
		t.Errorf("the customer sees it: %s", raw)
	}
	// nonsense may go, but nothing else of the history
	tech.do("DELETE", fmt.Sprintf("/api/events/%d", entry), nil, 200)
	tech.do("DELETE", fmt.Sprintf("/api/events/%d", entry), nil, 404)
	tech.do("POST", talk, object{"text": "Noch da?"}, 404)
	kinds := map[string]int{}
	for _, x := range tech.do("GET", ticketPath(id), nil, 200)["events"].([]any) {
		e := x.(map[string]any)
		if kinds[e["kind"].(string)]++; e["kind"] != "ai" {
			tech.do("DELETE", fmt.Sprintf("/api/events/%d", int64(e["id"].(float64))), nil, 404)
		}
	}
	if kinds["ai"] != 1 || kinds["note"] != 1 {
		t.Errorf("left: %v", kinds)
	}
	tech.do("POST", ticketPath(id)+"/solve", nil, 502) // no JSON
	admin.do("PUT", "/api/settings", object{"ai_tasks": object{"solve": object{"on": false}, "summary": object{"on": false}}}, 200)
	tech.do("POST", ticketPath(id)+"/solve", nil, 409)
	tech.do("POST", ticketPath(id)+"/summary", nil, 409)

	// handed over: the AI is not even asked
	admin.do("PUT", "/api/settings", object{"ai_tasks": object{"summary": object{"on": true}}}, 200)
	admin.do("POST", ticketPath(old)+"/charge", object{"charge": "yes"}, 200)
	admin.do("POST", "/api/handovers", object{"ids": []int64{old}}, 200)
	asked = ""
	if tech.do("POST", ticketPath(old)+"/summary", nil, 409); asked != "" {
		t.Error("tokens for nothing")
	}
}

// An appointment goes to the customer as a file for the calendar, and the ticket says so.
func TestAppointmentByMail(t *testing.T) {
	admin, tech := newServer(t)
	smtp := newSMTP(t)
	admin.do("PUT", "/api/settings", object{"company": "IT-Service", "smtp_on": true, "smtp_host": "127.0.0.1", "smtp_port": smtp.port, "smtp_security": "none", "smtp_user": "support", "smtp_password": "geheim-2", "smtp_from": "support@example.com"}, 200)
	ticket, other := admin.id("POST", "/api/tickets", object{"title": "Server"}), admin.id("POST", "/api/tickets", object{"title": "x"})
	date := admin.id("POST", ticketPath(ticket)+"/appointments", object{"user_id": 2, "day": "2027-07-01", "start": "10:00", "end": "11:00"})
	mail := map[string]string{"to": "erika@muster.example", "subject": "Termin", "text": "Wir kommen.", "appointment": fmt.Sprint(date)}
	tech.form(ticketPath(other)+"/reply", mail, "", 404) // of another ticket
	if len(smtp.mails) != 0 {
		t.Fatal("nothing may be sent")
	}
	tech.form(ticketPath(ticket)+"/reply", mail, "", 200)
	smtp.mu.Lock()
	raw := strings.Join(smtp.mails, "")
	smtp.mu.Unlock()
	if !strings.Contains(raw, "text/calendar") || !strings.Contains(raw, "PUBLISH") || !strings.Contains(raw, "Termin.ics") {
		t.Errorf("mail: %s", raw)
	}
	d := tech.do("GET", ticketPath(ticket), nil, 200)
	if d["appointments"].([]any)[0].(map[string]any)["told"] == 0.0 || len(d["files"].([]any)) != 1 {
		t.Errorf("noted: %v", d["appointments"])
	}
}

func TestCustomerOverview(t *testing.T) {
	admin, tech := newServer(t)
	mine := admin.id("POST", "/api/customers", object{"name": "Kunde", "quota": 60})
	other := admin.id("POST", "/api/customers", object{"name": "Andere"})
	add := func(customer int64, status string) int64 {
		t.Helper()
		return admin.id("POST", "/api/tickets", object{"title": status, "customer_id": customer, "status": status})
	}
	open, waiting, finished, merged := add(mine, "new"), add(mine, "waiting"), add(mine, "done"), add(mine, "new")
	add(other, "new")
	admin.do("POST", ticketPath(merged)+"/merge", object{"into": open}, 200)
	for i, days := range []int{-2, 2} {
		admin.do("POST", ticketPath(open)+"/appointments", object{"user_id": 2, "day": time.Now().AddDate(0, 0, days).Format(time.DateOnly), "start": fmt.Sprintf("1%d:00", i), "end": "13:00"}, 200)
	}
	for _, c := range []int64{mine, other} {
		admin.do("POST", "/api/plans", object{"title": "Wartung", "customer_id": c, "priority": "normal", "unit": "month", "step": 1, "next": "2030-01-31", "active": true}, 200)
	}
	d := tech.do("GET", fmt.Sprintf("/api/customers/%d/overview", mine), nil, 200)
	ids := func(key string) (out []int64) {
		for _, x := range d[key].([]any) {
			out = append(out, int64(x.(map[string]any)["id"].(float64)))
		}
		return out
	}
	if got := fmt.Sprint(ids("open")); got != fmt.Sprint([]int64{open, waiting}) {
		t.Errorf("open: %s", got)
	}
	if got := ids("done"); len(got) != 1 || got[0] != finished {
		t.Errorf("done, without merged ones: %v", got)
	}
	if len(ids("appointments")) != 1 || len(ids("plans")) != 1 || d["quota"].(map[string]any)["minutes"] != 60.0 {
		t.Errorf("only theirs, and what is still to come: %v", d)
	}
	tech.do("GET", "/api/customers/99/overview", nil, 404)
}

// Any number of persons for a customer, those of the portal among them; a ticket names one of them.
func TestPersons(t *testing.T) {
	admin, tech := newServer(t)
	ctx := context.Background()
	mine := admin.id("POST", "/api/customers", object{"name": "Muster", "contact": "Erika", "email": "erika@muster.example", "phone": "1"})
	other := admin.id("POST", "/api/customers", object{"name": "Andere"})
	path := fmt.Sprintf("/api/customers/%d/persons", mine)
	klaus := tech.id("POST", path, object{"name": " Klaus  Lager ", "role": "Lager", "phone": "2"})
	tech.id("POST", path, object{"name": "Anna", "email": "Anna@Privat.example"})
	tech.do("POST", path, object{"name": ""}, 422)
	tech.do("POST", path, object{"name": "x", "email": "kaputt"}, 422)
	tech.do("POST", "/api/customers/99/persons", object{"name": "x"}, 404)
	for _, mail := range []string{"petra@muster.example", "anna@privat.example"} {
		admin.id("POST", fmt.Sprintf("/api/customers/%d/contacts", mine), object{"name": "P", "email": mail})
	}
	names := func() (out string) {
		for _, p := range must(admin.st.Persons(ctx, mine)) {
			out += p.Name + "/" + p.Source + " "
		}
		return out
	}
	if got := names(); got != "Erika/main Anna/ Klaus Lager/ P/portal " {
		t.Error("everybody once:", got)
	}

	// a mail of a person belongs to the customer, unless two customers know them
	if id := must(admin.st.CustomerByMail(ctx, "ANNA@privat.example")); id != mine {
		t.Error("whose address is it", id)
	}
	tech.id("POST", path, object{"name": "Bote", "email": "bote@kurier.example"})
	if id := must(admin.st.CustomerByMail(ctx, "bote@kurier.example")); id != mine {
		t.Error("the only one who knows them", id)
	}
	tech.id("POST", fmt.Sprintf("/api/customers/%d/persons", other), object{"name": "Bote", "email": "bote@kurier.example"})
	if id := must(admin.st.CustomerByMail(ctx, "bote@kurier.example")); id != 0 {
		t.Error("nobody knows which one", id)
	}

	ticket := admin.id("POST", "/api/tickets", object{"title": "x", "customer_id": mine, "contact": "Erika", "email": "erika@muster.example"})
	d := tech.do("GET", ticketPath(ticket), nil, 200)
	d["contact"], d["email"], d["phone"] = "Klaus Lager", "", "2"
	tech.do("PUT", ticketPath(ticket), d, 200)
	d = tech.do("GET", ticketPath(ticket), nil, 200)
	if text := fmt.Sprint(d["events"]); d["contact"] != "Klaus Lager" || !strings.Contains(text, "Ansprechpartner: Klaus Lager") {
		t.Error("the history says it:", text)
	}
	admin.do("PUT", fmt.Sprintf("/api/persons/%d", klaus), object{"name": "Klaus", "customer_id": other}, 200)
	if got := names(); !strings.Contains(got, "Klaus/ ") {
		t.Error("stays at the customer:", got)
	}
	if f := must(admin.st.Search(ctx, "klaus", false)); len(f.Customers) != 1 {
		t.Error("a search finds the customer by a person", f.Customers)
	}
	admin.do("DELETE", fmt.Sprintf("/api/persons/%d", klaus), nil, 200)
	if d := tech.do("GET", ticketPath(ticket), nil, 200); d["contact"] != "Klaus Lager" {
		t.Error("the ticket keeps the name")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// A technician chooses a service from the list, but does not make up or change one.
func TestTechnicianChoosesServices(t *testing.T) {
	admin, tech := newServer(t)
	dispo, bill := admin.as("dispo", store.RoleDispatcher), admin.as("bill", store.RoleBilling)
	service := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour", "interval": 15})
	ticket := tech.id("POST", "/api/tickets", object{"title": "x"})
	path := ticketPath(ticket) + "/positions"

	tech.do("POST", path, object{"name": "Erfunden", "unit": "hour", "interval": 60}, 422)
	id := tech.id("POST", path, object{"service_id": service, "name": "Erfunden", "interval": 60, "note": "VMs umziehen"})
	get := func() map[string]any {
		t.Helper()
		return tech.do("GET", ticketPath(ticket), nil, 200)["positions"].([]any)[0].(map[string]any)
	}
	if p := get(); p["name"] != "Fernwartung" || p["interval"] != 15.0 || p["note"] != "VMs umziehen" {
		t.Error("name and interval come from the list:", p)
	}
	change := object{"name": "Vor Ort", "unit": "hour", "interval": 60, "note": "anders"}
	tech.do("PUT", fmt.Sprintf("/api/positions/%d", id), change, 403)
	if p := get(); p["name"] != "Fernwartung" {
		t.Error("changed anyway:", p)
	}
	for _, c := range []*client{dispo, bill, admin} {
		c.do("PUT", fmt.Sprintf("/api/positions/%d", id), change, 200)
	}
	tech.do("POST", ticketPath(ticket)+"/times", object{"position_id": id, "day": "2026-12-01", "start": "09:00", "end": "09:30"}, 200)
	tech.do("DELETE", fmt.Sprintf("/api/positions/%d", id), nil, 409) // it has a time
	wrong := tech.id("POST", path, object{"service_id": service})
	tech.do("DELETE", fmt.Sprintf("/api/positions/%d", wrong), nil, 200) // the wrong one was chosen
}
