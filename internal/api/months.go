package api

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"pk95ticket/internal/similar"
	"pk95ticket/internal/store"
)

func (s *Server) monthRoutes() {
	s.handle("GET /api/customers/{id}/month", deciders, s.customerMonth)
	s.handle("GET /api/month-hours", staff, func(r *request) (any, error) { return s.monthHours(r) })
	s.handle("GET /api/month-hours.csv", staff, s.monthHoursCSV)
	s.handle("GET /api/tickets/{id}/again", staff, s.again)

	s.handle("GET /api/views", staff, func(r *request) (any, error) { return s.Store.Views(r.Context(), r.user.ID) })
	s.handle("POST /api/views", staff, s.saveView)
	s.handle("PUT /api/views/{id}", staff, s.saveView)
	s.handle("DELETE /api/views/{id}", staff, func(r *request) (any, error) {
		if _, err := s.ownView(r); err != nil {
			return nil, err
		}
		return done(s.Store.DeleteView(r.Context(), r.id()))
	})

	s.handle("GET /api/trash", admins, func(r *request) (any, error) { return s.Store.Trash(r.Context()) })
	s.handle("POST /api/trash/{id}/restore", admins, func(r *request) (any, error) { return done(s.Store.Restore(r.Context(), r.id(), r.user.Name)) })
	s.handle("DELETE /api/trash/{id}", admins, func(r *request) (any, error) { return done(s.Store.Purge(r.Context(), r.id(), 0)) })
	s.handle("DELETE /api/trash", admins, func(r *request) (any, error) { return done(s.Store.Purge(r.Context(), 0, time.Now().Unix()+1)) })

	s.handle("GET /api/setup-steps", admins, func(r *request) (any, error) { return s.setupSteps(r) })
	s.handle("PUT /api/setup-steps", admins, s.skipStep)
}

func (r *request) month() (time.Time, error) {
	at, err := time.Parse("2006-01", r.URL.Query().Get("month"))
	if err != nil {
		return at, bad(http.StatusBadRequest, "Bitte einen Monat wählen.")
	}
	return at, nil
}

func (s *Server) customerMonth(r *request) (any, error) {
	at, err := r.month()
	if err != nil {
		return nil, err
	}
	m, err := s.Store.CustomerMonth(r.Context(), r.id(), at)
	if err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	return object{"month": m, "company": set.Company, "company_address": set.CompanyAddress, "company_contact": set.CompanyContact}, err
}

// monthHours are the hours of a month: of everybody for those who correct times, otherwise the own.
func (s *Server) monthHours(r *request) ([]store.PersonMonth, error) {
	at, err := r.month()
	if err != nil {
		return nil, err
	}
	users, err := s.Store.Users(r.Context())
	if err != nil {
		return nil, err
	}
	out := []store.PersonMonth{}
	for _, u := range users {
		if u.ID != r.user.ID && !r.user.Can(store.RightJudge) {
			continue
		}
		m, err := s.Store.PersonMonth(r.Context(), u, at)
		if err != nil {
			return nil, err
		}
		if u.ID == r.user.ID || m.Worked > 0 || (u.Active && m.Set) {
			out = append(out, *m)
		}
	}
	return out, nil
}

func (s *Server) monthHoursCSV(r *request) (any, error) {
	list, err := s.monthHours(r)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&b)
	w.Comma, w.UseCRLF = ';', true
	_ = w.Write([]string{"Name", "Datum", "Beginn", "Ende", "Soll (Min.)", "Gearbeitet (Min.)", "Unterschied (Min.)", "Bemerkung"})
	for _, m := range list {
		for _, d := range m.Days {
			day, _ := time.Parse(time.DateOnly, d.Day)
			more := ""
			if d.Counts {
				more = fmt.Sprint(d.Worked - d.Target)
			}
			_ = w.Write([]string{cell(m.User), day.Format("02.01.2006"), d.First, d.Last, fmt.Sprint(d.Target), fmt.Sprint(d.Worked), more, cell(d.Off)})
		}
	}
	w.Flush()
	r.w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	r.w.Header().Set("Content-Disposition", `attachment; filename="arbeitszeit-`+r.URL.Query().Get("month")+`.csv"`)
	_, _ = r.w.Write(b.Bytes())
	return nil, w.Error()
}

const againDays = 60

// again tells whether the customer had the same trouble lately: the tickets like this one before it.
func (s *Server) again(r *request) (any, error) {
	t, err := s.Store.Ticket(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	before, err := s.Store.Earlier(r.Context(), *t, againDays)
	if err != nil {
		return nil, err
	}
	docs := make([]similar.Doc, len(before))
	for i, v := range before {
		docs[i] = similar.Doc{Title: v.Title, Text: v.Description}
	}
	found := similar.Find(similar.Doc{Title: t.Title, Text: t.Description}, docs, 20)
	slices.SortFunc(found, func(a, b similar.Match) int { return a.Index - b.Index }) // the latest first
	list := []object{}
	for _, m := range found {
		v := before[m.Index]
		list = append(list, object{"id": v.ID, "number": v.Number, "title": v.Title, "created": v.Created, "status": v.Status})
	}
	return object{"days": againDays, "tickets": list}, nil
}

// --- views ---

var viewKeys = []string{"state", "q", "customer", "assignee", "priority"}

// cleanQuery leaves of a filter what the list of tickets knows: it becomes a link in a browser.
func cleanQuery(raw string) (string, bool) {
	q, err := url.ParseQuery(raw)
	if err != nil || len(raw) > 1000 {
		return "", false
	}
	for key := range q {
		if !slices.Contains(viewKeys, key) {
			q.Del(key)
		}
	}
	return q.Encode(), true
}

// ownView is one the user may change: the own ones, and for administrators those of everybody.
func (s *Server) ownView(r *request) (*store.View, error) {
	v, err := s.Store.View(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	if v.UserID != r.user.ID && !(v.Shared && r.user.Can(store.RightAdmin)) {
		return nil, store.ErrNotFound
	}
	return v, nil
}

func (s *Server) saveView(r *request) (any, error) {
	in, err := decode[store.View](r)
	if err != nil {
		return nil, err
	}
	v := &store.View{UserID: r.user.ID}
	if r.Method == http.MethodPut {
		if v, err = s.ownView(r); err != nil {
			return nil, err
		}
	}
	c := checks{}
	v.Name = c.require("name", in.Name, 60, "Bitte einen Namen eingeben.")
	query, ok := cleanQuery(in.Query)
	c.add(ok, "name", "Diesen Filter gibt es nicht.")
	v.Query = query
	c.add(!in.Shared || r.user.Can(store.RightPlan), "shared", "Ansichten für alle legt die Disposition an.")
	v.Shared = in.Shared
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveView(r.Context(), *v))
}

// --- what is still to set up ---

type step struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Link    string `json:"link"`
	Done    bool   `json:"done"`
	Skipped bool   `json:"skipped"`
	Extra   bool   `json:"extra"` // nice to have
}

func (s *Server) setupSteps(r *request) ([]step, error) {
	ctx := r.Context()
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	users, err := s.Store.Users(ctx)
	if err != nil {
		return nil, err
	}
	services, err := s.Store.Services(ctx)
	if err != nil {
		return nil, err
	}
	customers, err := s.Store.Customers(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := s.Store.Passkeys(ctx, r.user.ID)
	if err != nil {
		return nil, err
	}
	skipped, err := s.Store.Skipped(ctx)
	if err != nil {
		return nil, err
	}
	active, missing := 0, []string{}
	for _, u := range users {
		if !u.Active {
			continue
		}
		active++
		if u.Can(store.RightWork) {
			w, err := s.Store.Hours(ctx, u.ID)
			if err != nil {
				return nil, err
			}
			if !w.Set() {
				missing = append(missing, u.Name)
			}
		}
	}
	hours := "Damit zeigt der Einsatzplan Lücken und die Monatsübersicht das Soll."
	if len(missing) > 0 {
		hours += " Es fehlen: " + strings.Join(missing, ", ") + "."
	}
	steps := []step{
		{Key: "company", Title: "Firmendaten", Text: "Name und Anschrift stehen auf Arbeitsbericht und Monatsbericht.", Link: "/settings", Done: set.Company != "" && set.CompanyAddress != ""},
		{Key: "services", Title: "Leistungen", Text: "Ohne Leistung lässt sich keine Zeit eintragen.", Link: "/services", Done: slices.ContainsFunc(services, func(v store.Service) bool { return !v.Archived })},
		{Key: "customers", Title: "Kunden", Text: "Mit ihrer Mail-Domain landen neue E-Mails gleich beim richtigen Kunden.", Link: "/customers", Done: slices.ContainsFunc(customers, func(v store.Customer) bool { return !v.Archived })},
		{Key: "hours", Title: "Arbeitszeiten", Text: hours, Link: "/settings/users", Done: active > 0 && len(missing) == 0},
		{Key: "outside", Title: "Sicherung nach draußen", Text: "Sonst liegen Daten und Sicherungen auf demselben Gerät. Fällt es aus, ist beides weg.", Link: "/settings/backup", Done: set.OutsideOn},
		{Key: "passkey", Title: "Passkey für dein Konto", Text: "Anmelden mit Fingerabdruck, Gesicht oder PIN statt nur mit Passwort.", Link: "/settings/account", Done: len(keys) > 0},
		{Key: "notify", Title: "Meldungen aufs Handy", Text: "Neue Tickets, Antworten und Probleme über Telegram oder ntfy.", Link: "/settings/notify", Done: set.NtfyOn || set.TelegramOn},
		{Key: "mailbox", Title: "Support-Postfach", Text: "Aus E-Mails werden von selbst Tickets.", Link: "/settings/mailbox", Done: set.MailOn},
		{Key: "smtp", Title: "Antworten verschicken", Text: "Damit antwortest du Kunden direkt aus dem Ticket.", Link: "/settings/mailbox", Done: set.SMTPOn},
		{Key: "ai", Title: "KI", Text: "Liest E-Mails, schlägt Rückfragen vor und hilft bei der Fehlersuche.", Link: "/settings/ai", Done: set.AIOn, Extra: true},
		{Key: "users", Title: "Weitere Benutzer", Text: "Techniker, Disposition und Abrechnung mit eigenen Rechten.", Link: "/settings/users", Done: active > 1, Extra: true},
		{Key: "map", Title: "Fahrweg", Text: "Strecke, Fahrzeit und Karte zum Kunden.", Link: "/settings/map", Done: set.MapOn, Extra: true},
		{Key: "response", Title: "Reaktionszeiten", Text: "Warnt, bevor eine zugesagte Frist abläuft.", Link: "/settings/response", Done: set.SLAOn, Extra: true},
		{Key: "portal", Title: "Kundenportal", Text: "Kunden sehen den Stand ihrer Tickets und schreiben euch dort.", Link: "/settings/portal", Done: set.PortalOn, Extra: true},
	}
	for i := range steps {
		steps[i].Skipped = !steps[i].Done && slices.Contains(skipped, steps[i].Key)
	}
	return steps, nil
}

func (s *Server) skipStep(r *request) (any, error) {
	in, err := decode[struct {
		Key  string
		Skip bool
	}](r)
	if err != nil {
		return nil, err
	}
	steps, err := s.setupSteps(r)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(steps, func(v step) bool { return v.Key == in.Key }) {
		return nil, store.ErrNotFound
	}
	now, err := s.Store.Skipped(r.Context())
	if err != nil {
		return nil, err
	}
	now = slices.DeleteFunc(now, func(v string) bool { return v == in.Key })
	if in.Skip {
		now = append(now, in.Key)
	}
	return done(s.Store.SetSkipped(r.Context(), now))
}
