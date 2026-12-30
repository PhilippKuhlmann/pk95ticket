package api

import (
	"cmp"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/billing"
	"pk95ticket/internal/store"
)

func (s *Server) dayRoutes() {
	s.handle("GET /api/day", staff, s.day)
	s.handle("POST /api/day/no-time", staff, s.noTime)
	s.handle("PUT /api/day/layout", staff, s.saveLayout)
	s.handle("DELETE /api/day/layout", staff, func(r *request) (any, error) { return done(s.Store.SetLayout(r.Context(), r.user.ID, nil)) })
	s.handle("GET /api/search", staff, s.search)
	s.handle("GET /api/mentions", staff, func(r *request) (any, error) { return s.Store.Mentions(r.Context(), r.user.ID) })
	s.handle("POST /api/mentions/seen", staff, s.seeMentions)
	s.handle("PUT /api/tickets/{id}/snooze", workers, s.snooze)
	s.handle("POST /api/calls/draft", workers, s.draftCall)
	s.handle("POST /api/calls", workers, s.saveCall)
}

const (
	maxTiles    = 60
	gridColumns = 12
	maxRows     = 40 // of one tile
	lastRow     = 2000
)

var (
	tileName    = regexp.MustCompile(`^([a-z]{1,30}|view:[0-9]{1,18}|own:[0-9]{1,18})$`)
	tileTones   = []string{"", "blue", "green", "yellow", "red"}
	tileSources = []string{"tickets", "today", "week", "missing", "balance", "dates"}
)

// saveLayout keeps how a user has arranged the page of the day. What the tiles mean only the page knows.
func (s *Server) saveLayout(r *request) (any, error) {
	in, err := decode[store.Layout](r)
	if err != nil {
		return nil, err
	}
	wrong := bad(http.StatusUnprocessableEntity, "Diese Anordnung lässt sich nicht speichern.")
	own := map[string]bool{}
	for i := range in.Own {
		v := &in.Own[i]
		var ok bool
		if v.Query, ok = cleanQuery(v.Query); !ok || !strings.HasPrefix(v.Key, "own:") || !tileName.MatchString(v.Key) || own[v.Key] || len(in.Own) > maxTiles ||
			!slices.Contains(tileTones, v.Tone) || !slices.Contains(tileSources, v.Source) || !slices.Contains([]string{"count", "list"}, v.Show) || (v.Show == "list" && v.Source != "tickets") {
			return nil, wrong
		}
		if v.Title = strings.TrimSpace(v.Title); v.Title == "" || len([]rune(v.Title)) > 60 {
			return nil, bad(http.StatusUnprocessableEntity, "Jede Kachel braucht einen Namen mit höchstens 60 Zeichen.")
		}
		own[v.Key] = true
	}
	seen := map[string]bool{}
	for _, v := range in.Tiles {
		if seen[v.Key] || !tileName.MatchString(v.Key) || (strings.HasPrefix(v.Key, "own:") && !own[v.Key]) || len(seen) >= maxTiles ||
			v.W < 1 || v.H < 1 || v.H > maxRows || v.X < 0 || v.X+v.W > gridColumns || v.Y < 0 || v.Y > lastRow {
			return nil, wrong
		}
		seen[v.Key] = true
	}
	listed := map[string]bool{}
	for _, key := range in.Phone {
		if !seen[key] || listed[key] {
			return nil, wrong
		}
		listed[key] = true
	}
	in.Left, in.Right, in.Off = nil, nil, nil // those are of an older version
	return done(s.Store.SetLayout(r.Context(), r.user.ID, &in))
}

// day is everything of a user that counts today.
func (s *Server) day(r *request) (any, error) {
	ctx, me := r.Context(), r.user.ID
	now := time.Now()
	today := now.Format(time.DateOnly)
	mine, err := s.Store.Tickets(ctx, store.Filter{Assignee: me})
	if err != nil {
		return nil, err
	}
	resting, err := s.Store.Tickets(ctx, store.Filter{Assignee: me, State: "asleep"})
	if err != nil {
		return nil, err
	}
	dates, err := s.Store.Appointments(ctx, today, now.AddDate(0, 0, 7).Format(time.DateOnly), me)
	if err != nil {
		return nil, err
	}
	times, err := s.Store.Times(ctx, today, today, me, 0)
	if err != nil {
		return nil, err
	}
	gaps, err := s.Store.Gaps(ctx, me)
	if err != nil {
		return nil, err
	}
	mentions, err := s.Store.Mentions(ctx, me)
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.Counts(ctx, me)
	if err != nil {
		return nil, err
	}

	// the days of the last week with working hours nobody knows anything about
	missing := []object{}
	week, err := s.Store.Workdays(ctx, me, now.AddDate(0, 0, -7).Format(time.DateOnly), today)
	if err != nil {
		return nil, err
	}
	if err := s.Store.Hints(ctx, *r.user, week); err != nil {
		return nil, err
	}
	for _, w := range week {
		if w.Gap > 0 {
			hints := []store.Hint{}
			for _, b := range w.Blocks {
				hints = append(hints, b.Hints...)
			}
			missing = append(missing, object{"day": w.Day, "minutes": w.Gap, "hints": hints})
		}
	}

	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	first, waiting, rest := []store.Ticket{}, []store.Ticket{}, []store.Ticket{}
	for _, t := range mine {
		switch {
		case t.Priority == "urgent" && t.Status != store.StatusWaiting, t.Due != "" && t.Due <= today, t.RespondBy != 0 && t.Responded == 0, t.Woken >= midnight, t.SuggestKind != "",
			slices.ContainsFunc(dates, func(a store.Appointment) bool { return a.TicketID == t.ID && a.Day == today }):
			first = append(first, t)
		case t.Status == store.StatusWaiting:
			waiting = append(waiting, t)
		default:
			rest = append(rest, t)
		}
	}
	layout, err := s.Store.Layout(ctx, me)
	if err != nil {
		return nil, err
	}
	return object{"layout": layout, "first": first, "open": rest, "waiting": waiting, "resting": resting, "appointments": dates, "times": times, "gaps": gaps, "missing": missing, "mentions": mentions,
		"today": counts.Today, "week": counts.Week, "unassigned": counts.Unassigned}, nil
}

func (s *Server) noTime(r *request) (any, error) {
	in, err := decode[struct {
		Ticket int64
		Day    string
	}](r)
	if err != nil {
		return nil, err
	}
	if !validDay(in.Day) {
		return nil, bad(http.StatusUnprocessableEntity, "Das ist kein Datum.")
	}
	return done(s.Store.NoTime(r.Context(), r.user.ID, in.Ticket, in.Day))
}

func (s *Server) search(r *request) (any, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 200 {
		return nil, bad(http.StatusUnprocessableEntity, "Der Suchtext ist zu lang.")
	}
	return s.Store.Search(r.Context(), q, r.user.Can(store.RightPlan))
}

func (s *Server) seeMentions(r *request) (any, error) {
	in, err := decode[struct{ Ticket int64 }](r)
	if err != nil {
		return nil, err
	}
	return done(s.Store.SeeMentions(r.Context(), r.user.ID, in.Ticket))
}

const maxSnooze = 2 // years

func (s *Server) snooze(r *request) (any, error) {
	in, err := decode[struct{ Until, Note string }](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	in.Note = c.limit("note", in.Note, 300)
	if in.Until != "" {
		now := time.Now()
		c.add(validDay(in.Until) && in.Until > now.Format(time.DateOnly), "until", "Bitte einen Tag in der Zukunft wählen.")
		c.add(in.Until <= now.AddDate(maxSnooze, 0, 0).Format(time.DateOnly), "until", "Das ist zu weit weg, höchstens zwei Jahre.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	t, err := s.Store.Ticket(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	if in.Until != "" && t.Status == store.StatusDone && t.MergedInto == 0 {
		return nil, bad(http.StatusConflict, "Ein erledigtes Ticket kann nicht ruhen.")
	}
	return done(s.Store.Snooze(r.Context(), t.ID, in.Until, in.Note, r.user.Name))
}

// --- telephone calls ---

const maxNotes = 20000

// hourly are the services a time can be recorded for, those the user needed last first.
func (s *Server) hourly(r *request) ([]store.Service, error) {
	all, err := s.Store.Services(r.Context())
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(v store.Service) bool { return v.Unit != billing.Hour || v.Archived })
	now := time.Now()
	times, err := s.Store.Times(r.Context(), now.AddDate(0, 0, -30).Format(time.DateOnly), now.Format(time.DateOnly), r.user.ID, 0)
	if err != nil {
		return nil, err
	}
	rank := func(v store.Service) int {
		if i := slices.IndexFunc(times, func(x store.Time) bool { return x.Service == v.Name }); i >= 0 {
			return i
		}
		return len(times)
	}
	slices.SortStableFunc(all, func(a, b store.Service) int { return cmp.Compare(rank(a), rank(b)) })
	return all, nil
}

// draftCall makes a ticket of the notes of a call, to be looked at. Nothing is stored. Without the AI
// the notes come back as they are: whoever is on the telephone must not lose them.
func (s *Server) draftCall(r *request) (any, error) {
	in, err := decode[struct {
		Notes   string
		Start   int64
		Minutes int
	}](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	in.Notes = c.require("notes", in.Notes, maxNotes, "Schreib zuerst ein paar Stichworte.")
	if err := c.err(); err != nil {
		return nil, err
	}
	services, err := s.hourly(r)
	if err != nil {
		return nil, err
	}
	q := ai.Call{Notes: in.Notes, Start: time.Unix(in.Start, 0), Minutes: in.Minutes}
	for _, v := range services {
		q.Services = append(q.Services, v.Name)
	}
	service := int64(0)
	if len(services) > 0 {
		service = services[0].ID
	}
	first, _, _ := strings.Cut(in.Notes, "\n")
	if n := []rune(first); len(n) > 80 {
		first = string(n[:79]) + "…"
	}
	plain := object{"title": strings.TrimSpace(first), "description": in.Notes, "priority": "normal", "contact": "", "phone": "", "due": "", "work": "", "solved": false, "service_id": service, "by_ai": false}
	v, err := s.AI.Call(r.Context(), r.user.ID, q)
	if err != nil {
		if err = aiProblem(err, ""); err == nil {
			return plain, nil
		}
		p, ok := err.(*problem)
		if !ok {
			return nil, err
		}
		plain["problem"] = p.Text
		return plain, nil
	}
	if len(v.Services) > 0 {
		service = services[v.Services[0].Index].ID
	}
	return object{"title": v.Title, "description": v.Description, "priority": v.Priority, "contact": v.Contact, "phone": v.Phone, "due": v.Due, "work": v.Work, "solved": v.Solved, "service_id": service, "by_ai": true}, nil
}

// saveCall stores a call as a new ticket, or in an open one, together with its time.
func (s *Server) saveCall(r *request) (any, error) {
	in, err := decode[struct {
		store.Ticket
		TicketID  int64  `json:"ticket_id"` // an open one the call was about
		Notes     string `json:"notes"`
		Solved    bool   `json:"solved"`
		ServiceID int64  `json:"service_id"` // 0 = no time
		Day       string `json:"day"`
		Start     string `json:"start"`
		End       string `json:"end"`
		Work      string `json:"work"`

		Later    bool  `json:"later"` // no call: forgotten work, recorded with its ticket
		Pause    int   `json:"pause"`
		UserID   int64 `json:"user_id"` // of the time, if somebody else enters it
		NoCharge bool  `json:"no_charge"`
	}](r)
	if err != nil {
		return nil, err
	}
	ctx, c := r.Context(), checks{}
	t := in.Ticket
	if in.TicketID != 0 {
		old, err := s.Store.Ticket(ctx, in.TicketID)
		if err != nil {
			return nil, err
		}
		t = *old
	} else {
		t.ID = 0
		if t.Priority == "" {
			t.Priority = "normal"
		}
		t.Title = c.require("title", t.Title, 200, "Bitte einen Titel eingeben.")
		t.Description = c.limit("description", t.Description, 200000)
		t.Contact, t.Phone, t.Email = c.limit("contact", t.Contact, 200), c.limit("phone", t.Phone, 60), c.email("email", t.Email)
		c.add(store.PriorityNames[t.Priority] != "", "priority", "Diese Priorität gibt es nicht.")
		c.add(t.Due == "" || validDay(t.Due), "due", "Das ist kein Datum.")
		if t.CustomerID != 0 {
			_, err := s.Store.Customer(ctx, t.CustomerID)
			c.add(err == nil, "customer_id", "Diesen Kunden gibt es nicht.")
		}
		if t.AssigneeID != 0 {
			_, err := s.Store.User(ctx, t.AssigneeID)
			c.add(err == nil, "assignee_id", "Diesen Benutzer gibt es nicht.")
		}
		if err := r.allowed(nil, t); err != nil {
			return nil, err
		}
		set, err := s.Store.Settings(ctx)
		if err != nil {
			return nil, err
		}
		t.Accepted = r.user.Can(store.RightPlan) || !set.ReviewNew
	}
	if in.Later {
		c.add(in.ServiceID != 0, "service_id", "Bitte eine Leistung wählen.")
		c.add(in.TicketID == 0, "ticket", "Das geht nur mit einem neuen Ticket.")
	}
	call := store.Call{Later: in.Later, Ticket: t, Note: c.limit("notes", in.Notes, maxNotes), Solved: in.Solved}
	if in.ServiceID != 0 {
		x := s.checkTime(r, c, timeInput{UserID: in.UserID, Day: in.Day, Start: in.Start, End: in.End, Pause: in.Pause, Note: in.Work, Billable: !in.NoCharge}, "")
		if msg := c["note"]; msg != "" {
			c["work"] = msg
		}
		p, err := s.fromCatalog(ctx, t.ID, in.ServiceID)
		c.add(err == nil && p.Unit == billing.Hour, "service_id", "Bitte eine Leistung wählen, die nach Zeit geht.")
		if t.ID != 0 { // the ticket may have this service already
			d, err := s.Store.Detail(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			for _, have := range d.Positions {
				if have.ServiceID == in.ServiceID && have.Unit == billing.Hour {
					p = have
				}
			}
		}
		call.Time, call.Position = &x, p
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.AddCall(ctx, call, r.user.Name))
}

func (s *Server) callOn(set store.Settings) bool { return s.Demo || assist.On(set, store.AIPhone) }
