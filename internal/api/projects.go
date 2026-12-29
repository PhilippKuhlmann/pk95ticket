package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"pk95ticket/internal/billing"
	"pk95ticket/internal/store"
)

func (s *Server) projectRoutes() {
	s.handle("GET /api/projects", staff, func(r *request) (any, error) {
		q := r.URL.Query()
		return s.Store.Projects(r.Context(), q.Get("state"), q.Get("q"), r.number("customer"))
	})
	s.handle("GET /api/projects/{id}", staff, s.project)
	s.handle("POST /api/projects", planners, s.saveProject)
	s.handle("PUT /api/projects/{id}", planners, s.saveProject)
	s.handle("DELETE /api/projects/{id}", planners, func(r *request) (any, error) { return done(s.Store.DeleteProject(r.Context(), r.id())) })
	s.handle("PUT /api/projects/{id}/done", planners, s.endProject)
	s.handle("PUT /api/projects/{id}/order", planners, s.orderProject)
	s.handle("PUT /api/projects/{id}/sequence", planners, s.sequence)
	s.handle("PUT /api/tickets/{id}/after", planners, s.setAfter)
	s.handle("POST /api/projects/{id}/copy", planners, s.saveProject)
	s.handle("POST /api/projects/{id}/tickets", workers, s.addProjectTickets)
	s.handle("PUT /api/tickets/{id}/project", workers, s.putIntoProject)
	s.handle("PUT /api/tickets/{id}/planned", workers, s.planTicket)
	s.handle("GET /api/free", staff, s.free)
}

func (s *Server) project(r *request) (any, error) {
	p, err := s.Store.Project(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	tickets, err := s.Store.ProjectTickets(r.Context(), p.ID)
	if err != nil {
		return nil, err
	}
	dates, err := s.Store.ProjectAppointments(r.Context(), p.ID)
	if err != nil {
		return nil, err
	}
	after, err := s.Store.ProjectOrder(r.Context(), p.ID)
	return object{"project": p, "tickets": tickets, "appointments": dates, "after": after}, err
}

const otherCustomer = "Das Ticket gehört einem anderen Kunden als das Projekt."

// saveProject makes a new one, changes one, or makes one like another (…/copy).
func (s *Server) saveProject(r *request) (any, error) {
	p, err := decode[store.Project](r)
	if err != nil {
		return nil, err
	}
	copied := int64(0)
	if p.ID = r.id(); r.Method == http.MethodPost {
		copied, p.ID = p.ID, 0
	}
	c := checks{}
	p.Title = c.require("title", p.Title, 200, "Bitte einen Namen eingeben.")
	p.Description = c.limit("description", p.Description, 20000)
	c.add(p.Due == "" || validDay(p.Due), "due", "Das ist kein Datum.")
	if p.CustomerID != 0 {
		_, err := s.Store.Customer(r.Context(), p.CustomerID)
		c.add(err == nil, "customer_id", "Diesen Kunden gibt es nicht.")
	}
	if p.LeadID != 0 {
		_, err := s.Store.User(r.Context(), p.LeadID)
		c.add(err == nil, "lead_id", "Diesen Benutzer gibt es nicht.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	var id int64
	if copied != 0 {
		id, err = s.Store.CopyProject(r.Context(), copied, p, true, r.user.Name)
	} else {
		id, err = s.Store.SaveProject(r.Context(), p)
	}
	if errors.Is(err, store.ErrOtherCustomer) {
		return nil, bad(http.StatusConflict, "In dem Projekt sind schon Tickets des bisherigen Kunden. Ein anderer Kunde geht erst, wenn sie heraus sind.")
	}
	return created(id, err)
}

func (s *Server) endProject(r *request) (any, error) {
	in, err := decode[struct{ Done bool }](r)
	if err != nil {
		return nil, err
	}
	return done(s.Store.EndProject(r.Context(), r.id(), in.Done))
}

func (s *Server) orderProject(r *request) (any, error) {
	in, err := decode[struct{ IDs []int64 }](r)
	if err != nil {
		return nil, err
	}
	return done(s.Store.OrderProject(r.Context(), r.id(), in.IDs))
}

// orderError explains why a ticket cannot wait for another.
func orderError(err error) error {
	switch {
	case errors.Is(err, store.ErrCircle):
		return bad(http.StatusConflict, "Das geht im Kreis: Die Tickets würden aufeinander warten.")
	case errors.Is(err, store.ErrOtherProject):
		return bad(http.StatusConflict, "Warten geht nur auf Tickets im selben Projekt.")
	}
	return err
}

// setAfter says which tickets come before one.
func (s *Server) setAfter(r *request) (any, error) {
	in, err := decode[struct{ After []int64 }](r)
	if err != nil {
		return nil, err
	}
	if len(in.After) > maxWaits {
		return nil, bad(http.StatusUnprocessableEntity, "Das sind zu viele.")
	}
	return done(orderError(s.Store.SetAfter(r.Context(), r.id(), in.After, r.user.Name)))
}

// sequence lets tickets of a project follow one another, or takes that back.
func (s *Server) sequence(r *request) (any, error) {
	in, err := decode[struct {
		IDs []int64
		Off bool
	}](r)
	if err != nil {
		return nil, err
	}
	if len(in.IDs) > maxWaits {
		return nil, bad(http.StatusUnprocessableEntity, "Das sind zu viele Tickets auf einmal.")
	}
	return done(orderError(s.Store.Sequence(r.Context(), r.id(), in.IDs, in.Off, r.user.Name)))
}

const (
	maxWaits          = 300
	maxProjectTickets = 50
	maxPlanned        = 1000 * 60 // minutes
)

// addProjectTickets makes a ticket of every line.
func (s *Server) addProjectTickets(r *request) (any, error) {
	in, err := decode[struct {
		Titles     string
		AssigneeID int64 `json:"assignee_id"`
		ServiceID  int64 `json:"service_id"`
		Planned    int
	}](r)
	if err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	c := checks{}
	titles := store.Points(in.Titles)
	c.add(len(titles) > 0, "titles", "Bitte mindestens ein Ticket eingeben.")
	c.add(len(titles) <= maxProjectTickets, "titles", fmt.Sprintf("Höchstens %d Tickets auf einmal.", maxProjectTickets))
	c.add(in.Planned >= 0 && in.Planned <= maxPlanned, "planned", "Bitte eine Zeit eingeben.")
	if in.AssigneeID != 0 {
		_, err := s.Store.User(r.Context(), in.AssigneeID)
		c.add(err == nil, "assignee_id", "Diesen Benutzer gibt es nicht.")
	}
	if in.ServiceID != 0 {
		p, err := s.fromCatalog(r.Context(), 0, in.ServiceID)
		c.add(err == nil && p.Unit == billing.Hour, "service_id", "Bitte eine Leistung wählen, die nach Zeit geht.")
	}
	var tickets []store.Ticket
	for _, title := range titles {
		c.limit("titles", title, 200)
		t := store.Ticket{Title: title, Status: store.StatusNew, Priority: "normal", AssigneeID: in.AssigneeID, Planned: in.Planned, Accepted: r.user.Can(store.RightPlan) || !set.ReviewNew}
		if err := r.allowed(nil, t); err != nil {
			return nil, err
		}
		tickets = append(tickets, t)
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	ids, err := s.Store.AddProjectTickets(r.Context(), r.id(), tickets, in.ServiceID, r.user.Name)
	return object{"ids": ids}, err
}

func (s *Server) putIntoProject(r *request) (any, error) {
	in, err := decode[struct{ Project int64 }](r)
	if err != nil {
		return nil, err
	}
	err = s.Store.PutIntoProject(r.Context(), r.id(), in.Project, r.user.Name)
	if errors.Is(err, store.ErrOtherCustomer) {
		return nil, bad(http.StatusConflict, otherCustomer)
	}
	return done(err)
}

func (s *Server) planTicket(r *request) (any, error) {
	in, err := decode[struct{ Minutes int }](r)
	if err != nil {
		return nil, err
	}
	if in.Minutes < 0 || in.Minutes > maxPlanned {
		return nil, bad(http.StatusUnprocessableEntity, "Bitte höchstens 1000 Stunden eingeben.")
	}
	return done(s.Store.Plan(r.Context(), r.id(), in.Minutes, r.user.Name))
}

const (
	shortest = 30 // minutes: a smaller piece of a day is not worth beginning
	maxSlots = 5
	maxParts = 12
)

// free suggests when somebody has time: in one piece, and spread over several days if it takes longer.
func (s *Server) free(r *request) (any, error) {
	user, minutes, from := r.number("user"), int(r.number("minutes")), r.URL.Query().Get("from")
	if today := time.Now().Format(time.DateOnly); !validDay(from) || from < today {
		from = today
	}
	if user <= 0 || minutes <= 0 || minutes > maxPlanned {
		return nil, bad(http.StatusUnprocessableEntity, "Bitte Person und Dauer wählen.")
	}
	all, err := s.Store.Free(r.Context(), user, from, min(minutes, shortest))
	if err != nil {
		return nil, err
	}
	whole, parts, left := []store.Slot{}, []store.Slot{}, minutes
	for _, v := range all {
		if v.Minutes >= minutes && len(whole) < maxSlots && !slices.ContainsFunc(whole, func(w store.Slot) bool { return w.Day == v.Day }) {
			whole = append(whole, store.Slot{Day: v.Day, Start: v.Start, Minutes: minutes})
		}
		if left > 0 && len(parts) < maxParts {
			take := min(left, v.Minutes)
			if rest := left - take; rest > 0 && rest < shortest { // no crumbs at the end
				take -= shortest - rest
			}
			if take >= min(shortest, left) {
				parts = append(parts, store.Slot{Day: v.Day, Start: v.Start, Minutes: take})
				left -= take
			}
		}
	}
	if left > 0 || len(parts) < 2 {
		parts = []store.Slot{}
	}
	return object{"slots": whole, "parts": parts}, nil
}

// mayPlan: a dispatcher plans everything, everybody else reserves time for the own work.
func (r *request) mayPlan(a store.Appointment) error {
	if r.user.Can(store.RightPlan) || (a.Kind == store.Work && a.UserID == r.user.ID) {
		return nil
	}
	return bad(http.StatusForbidden, "Termine mit Kunden und die Zeit anderer plant die Disposition. Du kannst dir selbst Arbeitszeit einplanen.")
}

var kindsOfAppointments = []string{store.Visit, store.Work}

func kindOf(v string) string {
	if v = strings.TrimSpace(v); slices.Contains(kindsOfAppointments, v) {
		return v
	}
	return store.Visit
}
