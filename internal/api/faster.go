package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/ics"
	"pk95ticket/internal/similar"
	"pk95ticket/internal/store"
)

func (s *Server) fasterRoutes() {
	s.handle("POST /api/tickets/bulk", workers, s.changeMany)
	s.handle("POST /api/tickets/{id}/merge", planners, s.merge)
	s.handle("POST /api/tickets/{id}/links", workers, s.addLink)
	s.handle("DELETE /api/tickets/{id}/links/{other}", workers, func(r *request) (any, error) {
		return done(s.Store.DropLink(r.Context(), r.id(), r.path("other")))
	})
	s.handle("GET /api/snippets", staff, func(r *request) (any, error) { return s.Store.Snippets(r.Context()) })
	s.handle("POST /api/snippets", catalog, s.saveSnippet)
	s.handle("PUT /api/snippets/{id}", catalog, s.saveSnippet)
	s.handle("DELETE /api/snippets/{id}", catalog, func(r *request) (any, error) { return done(s.Store.DeleteSnippet(r.Context(), r.id())) })
	s.handle("GET /api/templates", staff, func(r *request) (any, error) { return s.Store.Templates(r.Context()) })
	s.handle("POST /api/templates", catalog, s.saveTemplate)
	s.handle("PUT /api/templates/{id}", catalog, s.saveTemplate)
	s.handle("DELETE /api/templates/{id}", catalog, func(r *request) (any, error) { return done(s.Store.DeleteTemplate(r.Context(), r.id())) })

	s.handle("GET /api/absences", staff, s.absences)
	s.handle("POST /api/absences", staff, s.saveAbsence)
	s.handle("PUT /api/absences/{id}", staff, s.saveAbsence)
	s.handle("DELETE /api/absences/{id}", staff, s.deleteAbsence)
	s.handle("GET /api/account/calendar", staff, func(r *request) (any, error) {
		on, all, err := s.Store.Calendar(r.Context(), r.user.ID)
		return object{"on": on, "all": all}, err
	})
	s.handle("POST /api/account/calendar", staff, s.makeCalendar)
	s.handle("DELETE /api/account/calendar", staff, func(r *request) (any, error) { return done(s.Store.SetCalendar(r.Context(), r.user.ID, "", false)) })
	s.mux.HandleFunc("GET /api/calendar/{token}", s.calendarFeed) // for calendar programs, with a token of its own

	s.handle("POST /api/tickets/{id}/solve", workers, s.solve)
	s.handle("POST /api/tickets/{id}/summary", workers, s.summary)
	s.handle("POST /api/events/{id}/chat", workers, s.goOn)
	s.handle("POST /api/events/{id}/note", workers, s.chatNote)
	s.handle("PUT /api/events/{id}/solved", workers, s.solveChat)
	s.handle("DELETE /api/events/{id}", workers, func(r *request) (any, error) { return done(s.Store.DeleteAIEntry(r.Context(), r.id())) })
}

// --- several tickets at once, merging, links ---

const maxMany = 200

func (s *Server) changeMany(r *request) (any, error) {
	in, err := decode[struct {
		IDs      []int64
		Status   string
		Priority string
		Assignee *int64 // null = as it is, 0 = nobody
	}](r)
	if err != nil {
		return nil, err
	}
	switch {
	case len(in.IDs) == 0 || len(in.IDs) > maxMany:
		return nil, bad(http.StatusBadRequest, fmt.Sprintf("Bitte wähle 1 bis %d Tickets.", maxMany))
	case in.Status != "" && store.StatusNames[in.Status] == "", in.Priority != "" && store.PriorityNames[in.Priority] == "":
		return nil, bad(http.StatusBadRequest, "Diese Auswahl gibt es nicht.")
	case in.Status == "" && in.Priority == "" && in.Assignee == nil:
		return nil, bad(http.StatusBadRequest, "Bitte wähle, was sich ändern soll.")
	}
	if in.Assignee != nil && *in.Assignee != 0 {
		if u, err := s.Store.User(r.Context(), *in.Assignee); err != nil || !u.Active {
			return nil, bad(http.StatusBadRequest, "Diesen Benutzer gibt es nicht.")
		}
	}
	changed, refused := 0, []string{}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(in.IDs))) {
		err := func() error {
			old, err := s.Store.Ticket(r.Context(), id)
			if err != nil {
				return err
			}
			t := *old
			if in.Status != "" {
				t.Status = in.Status
			}
			if in.Priority != "" {
				t.Priority = in.Priority
			}
			if in.Assignee != nil {
				t.AssigneeID = *in.Assignee
			}
			return s.changeTicket(r, old, t)
		}()
		var p *problem
		switch {
		case err == nil:
			changed++
		case errors.As(err, &p):
			refused = append(refused, s.Store.Number(r.Context(), id)+": "+p.Text)
		case errors.Is(err, store.ErrLocked):
			refused = append(refused, s.Store.Number(r.Context(), id)+": schon übergeben")
		case errors.Is(err, store.ErrMerged):
			refused = append(refused, s.Store.Number(r.Context(), id)+": zusammengeführt")
		case errors.Is(err, store.ErrNotFound):
			refused = append(refused, fmt.Sprintf("Ticket %d gibt es nicht mehr", id))
		default:
			return nil, err
		}
	}
	return object{"changed": changed, "refused": refused}, nil
}

func (s *Server) merge(r *request) (any, error) {
	in, err := decode[struct{ Into int64 }](r)
	if err != nil {
		return nil, err
	}
	err = s.Store.Merge(r.Context(), r.id(), in.Into, r.user.Name)
	if errors.Is(err, store.ErrOtherCustomer) {
		return nil, bad(http.StatusConflict, "Die beiden Tickets gehören zu verschiedenen Kunden.")
	}
	return done(err)
}

func (s *Server) addLink(r *request) (any, error) {
	in, err := decode[struct{ Ticket int64 }](r)
	if err != nil {
		return nil, err
	}
	return done(s.Store.AddLink(r.Context(), r.id(), in.Ticket))
}

// --- texts and templates ---

func (s *Server) saveSnippet(r *request) (any, error) {
	v, err := decode[store.Snippet](r)
	if err != nil {
		return nil, err
	}
	v.ID = r.id()
	c := checks{}
	v.Name = c.require("name", v.Name, 100, "Bitte einen Namen eingeben.")
	v.Text = c.require("text", v.Text, 10000, "Bitte einen Text eingeben.")
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveSnippet(r.Context(), v))
}

func (s *Server) saveTemplate(r *request) (any, error) {
	v, err := decode[store.Template](r)
	if err != nil {
		return nil, err
	}
	v.ID = r.id()
	c := checks{}
	v.Name = c.require("name", v.Name, 100, "Bitte einen Namen eingeben.")
	v.Title = c.limit("title", v.Title, 200)
	v.Description = c.limit("description", v.Description, 20000)
	v.Checklist = strings.Join(c.points("checklist", v.Checklist), "\n")
	c.add(store.PriorityNames[v.Priority] != "", "priority", "Diese Priorität gibt es nicht.")
	if v.ServiceID != 0 {
		_, err := s.Store.Service(r.Context(), v.ServiceID)
		c.add(err == nil, "service_id", "Diese Leistung gibt es nicht.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveTemplate(r.Context(), v))
}

// --- absences ---

func (s *Server) absences(r *request) (any, error) {
	from, to, err := s.period(r)
	if err != nil {
		return nil, err
	}
	return s.Store.Absences(r.Context(), from, to, r.number("user"))
}

// mine: who does not plan only enters the own absences.
func (r *request) mine(user int64) error {
	if user != r.user.ID && !r.user.Can(store.RightPlan) {
		return bad(http.StatusForbidden, "Abwesenheiten anderer trägt die Disposition ein.")
	}
	return nil
}

func (s *Server) saveAbsence(r *request) (any, error) {
	v, err := decode[store.Absence](r)
	if err != nil {
		return nil, err
	}
	v.ID = r.id()
	if v.ID != 0 {
		old, err := s.Store.Absence(r.Context(), v.ID)
		if err != nil {
			return nil, err
		}
		if err := r.mine(old.UserID); err != nil {
			return nil, err
		}
	}
	if v.UserID == 0 {
		v.UserID = r.user.ID
	}
	if err := r.mine(v.UserID); err != nil {
		return nil, err
	}
	c := checks{}
	_, err = s.Store.User(r.Context(), v.UserID)
	c.add(err == nil, "user_id", "Bitte eine Person wählen.")
	c.add(validDay(v.From), "from", "Bitte ein Datum wählen.")
	c.add(validDay(v.To), "to", "Bitte ein Datum wählen.")
	c.add(v.From <= v.To, "to", "Das Ende liegt vor dem Beginn.")
	c.add(store.AbsenceNames[v.Kind] != "", "kind", "Bitte die Art wählen.")
	v.Note = c.limit("note", v.Note, 300)
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveAbsence(r.Context(), v))
}

func (s *Server) deleteAbsence(r *request) (any, error) {
	v, err := s.Store.Absence(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	if err := r.mine(v.UserID); err != nil {
		return nil, err
	}
	return done(s.Store.DeleteAbsence(r.Context(), v.ID))
}

// --- calendar ---

func (s *Server) makeCalendar(r *request) (any, error) {
	in, err := decode[struct{ All bool }](r)
	if err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	token := newToken()
	if err := s.Store.SetCalendar(r.Context(), r.user.ID, token, in.All); err != nil {
		return nil, err
	}
	return object{"url": s.address(r, set) + "/api/calendar/" + token + ".ics"}, nil
}

func at(day, clock string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", day+" "+clock, time.Local)
	return t
}

func (s *Server) calendarFeed(w http.ResponseWriter, hr *http.Request) {
	ctx := hr.Context()
	u, all, err := s.Store.CalendarUser(ctx, strings.TrimSuffix(hr.PathValue("token"), ".ics"))
	if err != nil {
		s.fail(w, err)
		return
	}
	set, err := s.Store.Settings(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	now, who := time.Now(), u.ID
	if all {
		who = 0
	}
	from, to := now.AddDate(0, 0, -60).Format(time.DateOnly), now.AddDate(1, 0, 0).Format(time.DateOnly)
	dates, err := s.Store.Appointments(ctx, from, to, who)
	if err != nil {
		s.fail(w, err)
		return
	}
	away, err := s.Store.Absences(ctx, from, to, who)
	if err != nil {
		s.fail(w, err)
		return
	}
	var events []ics.Event
	for _, a := range dates {
		e := ics.Event{UID: fmt.Sprintf("appointment-%d@pk95ticket", a.ID), Start: at(a.Day, a.Start), Changed: now, Summary: a.Title, Location: a.Address, Description: a.Number}
		e.End = e.Start.Add(time.Duration(a.Minutes) * time.Minute)
		if a.Customer != "" {
			e.Summary = a.Customer + ": " + a.Title
		}
		if all {
			e.Summary = a.User + ", " + e.Summary
		}
		if a.Kind == store.Work {
			e.Location, e.Description = "", e.Description+"\nEingeplante Arbeitszeit"
		}
		if a.Note != "" {
			e.Description += "\n" + a.Note
		}
		if set.PublicURL != "" {
			e.URL = fmt.Sprintf("%s/tickets/%d", set.PublicURL, a.TicketID)
		}
		events = append(events, e)
	}
	for _, v := range away {
		events = append(events, ics.Event{UID: fmt.Sprintf("absence-%d@pk95ticket", v.ID), AllDay: true, Start: at(v.From, "00:00"), End: at(v.To, "00:00"), Changed: now, Summary: v.User + ": " + store.AbsenceNames[v.Kind], Description: v.Note})
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(ics.Build(strings.TrimSpace(set.Company+" Einsatzplan"), events))
}

// invitation is an appointment as a file for the customer's calendar.
func invitation(set store.Settings, a *store.Appointment) store.Upload {
	start := at(a.Day, a.Start)
	raw := ics.Build("Termin", []ics.Event{{UID: fmt.Sprintf("appointment-%d@pk95ticket", a.ID), Start: start, End: start.Add(time.Duration(a.Minutes) * time.Minute), Changed: time.Now(),
		Summary: "Termin mit " + cmp.Or(set.Company, "der IT") + ": " + a.Title, Location: a.Address, Description: a.Number + "\n" + a.User}})
	return store.Upload{Name: "Termin.ics", Mime: "text/calendar; charset=utf-8; method=PUBLISH", Data: raw}
}

// --- help of the AI ---

const maxCases = 4

// alike are the done tickets most like this one, the best first.
func (s *Server) alike(r *request, t store.Ticket, limit int, solved func(v store.Solved) bool) ([]store.Solved, error) {
	list, err := s.Store.Solved(r.Context(), maxSolved)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(v store.Solved) bool { return v.ID == t.ID || !solved(v) })
	docs := make([]similar.Doc, len(list))
	for i, v := range list {
		docs[i] = similar.Doc{Title: v.Title, Text: v.Description}
	}
	out := []store.Solved{}
	for _, m := range similar.Find(similar.Doc{Title: t.Title, Text: t.Description}, docs, limit) {
		out = append(out, list[m.Index])
	}
	return out, nil
}

func aiProblem(err error, off string) error {
	var failed *ai.Error
	switch {
	case errors.Is(err, assist.ErrOff):
		return bad(http.StatusConflict, off)
	case errors.As(err, &failed):
		return bad(http.StatusBadGateway, failed.Text)
	}
	return err
}

// openTicket is a ticket the AI may still help with: nothing is asked for one that is closed for good.
func (s *Server) openTicket(r *request, id int64) (*store.Detail, error) {
	d, err := s.Store.Detail(r.Context(), id)
	switch {
	case err != nil:
		return nil, err
	case d.Billed != 0:
		return nil, store.ErrLocked
	case d.MergedInto != 0:
		return nil, store.ErrMerged
	}
	return d, nil
}

// noteAI writes into the history what the AI answered. It is paid for, so it is kept even if the
// browser is gone by now.
func (s *Server) noteAI(r *request, ticket int64, text string) (any, error) {
	return created(s.Store.AddAIEntry(context.WithoutCancel(r.Context()), ticket, "KI, gefragt von "+r.user.Name, text))
}

// suggest asks the AI for the next step towards a solution and writes the answer down.
func (s *Server) suggest(r *request, d *store.Detail, turns []ai.Turn) (m store.ChatMessage, err error) {
	cases, err := s.alike(r, d.Ticket, maxCases, func(v store.Solved) bool { return v.Work != "" })
	if err != nil {
		return m, err
	}
	v, err := s.AI.Solve(r.Context(), r.user.ID, d, cases, turns)
	if err != nil {
		return m, aiProblem(err, "Die Lösungssuche mit der KI ist ausgeschaltet.")
	}
	var parts []string
	for _, p := range []string{v.Message, v.Next} {
		if p != "" {
			parts = append(parts, strings.ReplaceAll("\n"+p, "\n- ", "\n– ")[1:]) // only steps begin like that
		}
	}
	if len(v.Steps) > 0 {
		parts = append(parts, "- "+strings.Join(v.Steps, "\n- "))
	}
	var used []string
	for _, i := range v.Cases {
		if i < len(cases) {
			used = append(used, cases[i].Number)
		}
	}
	if len(used) > 0 {
		parts = append(parts, "Stützt sich auf "+strings.Join(used, ", "))
	}
	return store.ChatMessage{Text: strings.Join(parts, "\n\n"), Options: v.Options}, nil
}

func (s *Server) solve(r *request) (any, error) {
	d, err := s.openTicket(r, r.id())
	if err != nil {
		return nil, err
	}
	first, err := s.suggest(r, d, nil)
	if err != nil {
		return nil, err
	}
	return created(s.Store.StartChat(context.WithoutCancel(r.Context()), d.ID, "KI, gefragt von "+r.user.Name, first))
}

const (
	maxChat      = 300 // lines of one conversation
	maxChatFiles = 4   // with one message
)

// readChat reads what somebody says to the AI: JSON, or a form if files go along. What the AI cannot
// read is refused here, so nobody waits for an answer to something it never saw.
func (s *Server) readChat(r *request) (text string, files []store.Upload, err error) {
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		var fields map[string]string
		fields, files, err = readForm(r, maxReplyFiles, "Die Anhänge sind zusammen größer als 20 MB.")
		text = fields["text"]
	} else {
		var in struct{ Text string }
		in, err = decode[struct{ Text string }](r)
		text = in.Text
	}
	if err != nil {
		return "", nil, err
	}
	c := checks{}
	if text = c.limit("text", text, 4000); len(files) == 0 {
		text = c.require("text", text, 4000, "Schreib, was herauskam oder was du wissen willst.")
	}
	c.add(len(files) <= maxChatFiles, "files", fmt.Sprintf("Bitte höchstens %d Anhänge auf einmal.", maxChatFiles))
	for _, f := range files {
		picture, words := ai.Read(f.Data)
		c.add(picture != nil || words != "", "files", "„"+f.Name+"“ kann die KI nicht lesen. Sie versteht Bilder (PNG und JPEG, bis 5 MB) und Textdateien wie Protokolle. Von allem anderen hilft ein Screenshot.")
		if picture == nil {
			continue
		}
		sees, model, err := s.AI.Sees(r.Context())
		if err != nil {
			return "", nil, err
		}
		c.add(sees, "files", "Das Modell „"+model+"“ kann keine Bilder lesen. Beschreib, was darauf steht, oder lass unter Einstellungen → KI ein anderes Modell eintragen.")
	}
	return text, files, c.err()
}

// goOn answers a technician who tried the suggestion. Question and answer are stored together: if the
// AI fails, the question is still in the browser.
func (s *Server) goOn(r *request) (any, error) {
	text, files, err := s.readChat(r)
	if err != nil {
		return nil, err
	}
	ticket, talk, err := s.Store.Chat(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	if len(talk) >= maxChat {
		return nil, bad(http.StatusConflict, "Dieses Gespräch ist sehr lang geworden. Fang ein neues an.")
	}
	d, err := s.openTicket(r, ticket)
	if err != nil {
		return nil, err
	}
	answer, err := s.suggest(r, d, s.AI.Turns(talk, text, files))
	if err != nil {
		return nil, err
	}
	if err := s.Store.AddToChat(context.WithoutCancel(r.Context()), r.id(), r.user.Name, text, files, answer); err != nil {
		return nil, err
	}
	_, talk, err = s.Store.Chat(r.Context(), r.id())
	return talk, err
}

// chatNote sums up a conversation for the history.
func (s *Server) chatNote(r *request) (any, error) {
	ticket, talk, err := s.Store.Chat(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	d, err := s.openTicket(r, ticket)
	if err != nil {
		return nil, err
	}
	var solved int64
	for _, e := range d.Events {
		if e.ID == r.id() {
			solved = e.Solved
		}
	}
	last := talk[len(talk)-1].ID
	if last == 0 || (len(talk) < 3 && solved == 0) {
		return nil, bad(http.StatusConflict, "In diesem Gespräch gibt es noch nichts zusammenzufassen.")
	}
	text, err := s.AI.ChatNote(r.Context(), r.user.ID, d, assist.Talk(talk), solved != 0)
	if err != nil {
		return nil, aiProblem(err, "Die Kurzfassung der Lösungssuche ist ausgeschaltet.")
	}
	stored, err := s.Store.SumUpChat(context.WithoutCancel(r.Context()), r.id(), last, solved, text)
	return object{"text": text, "last": last, "stored": stored}, err
}

func (s *Server) solveChat(r *request) (any, error) {
	in, err := decode[struct{ Solved bool }](r)
	if err != nil {
		return nil, err
	}
	return done(s.Store.SolveChat(r.Context(), r.id(), in.Solved))
}

func (s *Server) summary(r *request) (any, error) {
	d, err := s.openTicket(r, r.id())
	if err != nil {
		return nil, err
	}
	text, err := s.AI.Summary(r.Context(), r.user.ID, d)
	if err != nil {
		return nil, aiProblem(err, "Zusammenfassungen der KI sind ausgeschaltet.")
	}
	return s.noteAI(r, d.ID, "Zusammenfassung der KI\n\n"+text)
}
