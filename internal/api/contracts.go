package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"pk95ticket/internal/store"
)

func (s *Server) contractRoutes() {
	s.handle("GET /api/plans", staff, func(r *request) (any, error) { return s.Store.Plans(r.Context()) })
	s.handle("POST /api/plans", planners, s.savePlan)
	s.handle("PUT /api/plans/{id}", planners, s.savePlan)
	s.handle("DELETE /api/plans/{id}", planners, func(r *request) (any, error) { return done(s.Store.DeletePlan(r.Context(), r.id())) })
	s.handle("POST /api/plans/{id}/run", planners, func(r *request) (any, error) {
		return created(s.Store.RunPlan(r.Context(), r.id(), r.user.Name, true))
	})
	s.handle("GET /api/quotas", staff, func(r *request) (any, error) { return s.Store.Quotas(r.Context()) })
	s.handle("POST /api/tickets/{id}/tasks", workers, s.addTasks)
	s.handle("PUT /api/tasks/{id}", workers, s.setTask)
	s.handle("DELETE /api/tasks/{id}", workers, s.deleteTask)
	s.handle("GET /api/stats", deciders, s.stats)
}

const maxPoints = 100

func (c checks) points(name, text string) []string {
	points := store.Points(text)
	c.add(len(points) <= maxPoints, name, fmt.Sprintf("Höchstens %d Punkte.", maxPoints))
	for _, p := range points {
		c.limit(name, p, 300)
	}
	return points
}

func (s *Server) savePlan(r *request) (any, error) {
	p, err := decode[store.Plan](r)
	if err != nil {
		return nil, err
	}
	p.ID = r.id()
	c := checks{}
	p.Title = c.require("title", p.Title, 200, "Bitte einen Titel eingeben.")
	p.Description = c.limit("description", p.Description, 20000)
	p.Checklist = strings.Join(c.points("checklist", p.Checklist), "\n")
	c.add(store.PriorityNames[p.Priority] != "", "priority", "Diese Priorität gibt es nicht.")
	c.add(p.Unit == "week" || p.Unit == "month", "every", "Diesen Abstand gibt es nicht.")
	c.add(p.Step >= 1 && p.Step <= 60, "every", "Diesen Abstand gibt es nicht.")
	c.add(p.Lead >= 0 && p.Lead <= 60, "lead", "Bitte 0 bis 60 Tage eingeben.")
	c.add(validDay(p.Next), "next", "Bitte ein Datum wählen.")
	_, err = s.Store.Customer(r.Context(), p.CustomerID)
	c.add(err == nil, "customer_id", "Bitte einen Kunden wählen.")
	if p.AssigneeID != 0 {
		_, err := s.Store.User(r.Context(), p.AssigneeID)
		c.add(err == nil, "assignee_id", "Diesen Benutzer gibt es nicht.")
	}
	if p.ServiceID != 0 {
		_, err := s.Store.Service(r.Context(), p.ServiceID)
		c.add(err == nil, "service_id", "Diese Leistung gibt es nicht.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SavePlan(r.Context(), p))
}

func (s *Server) addTasks(r *request) (any, error) {
	in, err := decode[struct{ Text string }](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	points := c.points("text", in.Text)
	c.add(len(points) > 0, "text", "Bitte mindestens einen Punkt eingeben.")
	if err := c.err(); err != nil {
		return nil, err
	}
	return done(s.Store.AddTasks(r.Context(), r.id(), points))
}

func (s *Server) setTask(r *request) (any, error) {
	in, err := decode[struct{ Done bool }](r)
	if err != nil {
		return nil, err
	}
	k, err := s.Store.Task(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	return done(s.Store.SetTask(r.Context(), *k, in.Done, r.user.Name))
}

func (s *Server) deleteTask(r *request) (any, error) {
	k, err := s.Store.Task(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	return done(s.Store.DeleteTask(r.Context(), *k))
}

func (s *Server) stats(r *request) (any, error) {
	from, to, err := s.period(r)
	if err != nil {
		return nil, err
	}
	if from > to {
		return nil, bad(http.StatusBadRequest, "Das Ende liegt vor dem Beginn.")
	}
	return s.Store.Stats(r.Context(), from, to)
}

const maxResponse = 365 * 24 * 60 // minutes

// responses keeps what is known and possible.
func (c checks) responses(name string, in map[string]int) map[string]int {
	out := map[string]int{}
	for p := range store.PriorityNames {
		v := in[p]
		c.add(v >= 0 && v <= maxResponse, name+":"+p, "Bitte eine Zeit eingeben, oder das Feld leer lassen.")
		out[p] = v
	}
	return out
}

// checkHours checks the settings about response times.
func checkHours(c checks, in *store.Settings) {
	in.SLA = c.responses("sla", in.SLA)
	c.add(in.SLAWarn >= 0 && in.SLAWarn <= 1440, "sla_warn", "Bitte 0 bis 1440 Minuten eingeben.")
	open := false
	for i, h := range in.Hours {
		c.add(h.Valid(), fmt.Sprintf("to:%d", i), "Das Ende muss nach dem Beginn liegen.")
		open = open || h.From != ""
	}
	c.add(open || !in.SLAOn, "from:0", "An mindestens einem Tag muss offen sein.")
	days := []string{}
	for _, d := range in.DaysOff {
		c.add(validDay(d), "days_off", "Bitte jedes Datum so schreiben: 24.12.2026")
		if validDay(d) && !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	c.add(len(days) <= 200, "days_off", "Höchstens 200 Tage.")
	slices.Sort(days)
	in.DaysOff = slices.DeleteFunc(days, func(d string) bool { return d < time.Now().AddDate(-1, 0, 0).Format(time.DateOnly) })
}
