package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pk95ticket/internal/store"
)

func (s *Server) workdayRoutes() {
	s.handle("GET /api/workdays", staff, s.workdays)
	s.handle("GET /api/users/{id}/hours", staff, s.hours)
	s.handle("PUT /api/users/{id}/hours", planners, s.saveHours)
	s.handle("POST /api/other-times", staff, s.saveOtherTime)
	s.handle("PUT /api/other-times/{id}", staff, s.saveOtherTime)
	s.handle("DELETE /api/other-times/{id}", staff, func(r *request) (any, error) {
		if _, err := s.ownOther(r); err != nil {
			return nil, err
		}
		return done(s.Store.DeleteOtherTime(r.Context(), r.id()))
	})
}

const maxWorkdays = 62

// workdays shows the own days. Those of others see only who corrects their times.
func (s *Server) workdays(r *request) (any, error) {
	from, to, err := s.period(r)
	if err != nil {
		return nil, err
	}
	a, _ := time.Parse(time.DateOnly, from)
	if b, _ := time.Parse(time.DateOnly, to); b.Sub(a) > maxWorkdays*24*time.Hour {
		return nil, bad(http.StatusUnprocessableEntity, "Bitte höchstens zwei Monate auf einmal.")
	}
	user := r.number("user")
	if user == 0 {
		user = r.user.ID
	}
	if user != r.user.ID && !r.user.Can(store.RightJudge) {
		return nil, bad(http.StatusForbidden, "Die Lücken anderer sieht nur, wer die Abrechnung prüft.")
	}
	hours, err := s.Store.Hours(r.Context(), user)
	if err != nil {
		return nil, err
	}
	days, err := s.Store.Workdays(r.Context(), user, from, to)
	return object{"days": days, "set": hours.Set()}, err
}

func (s *Server) hours(r *request) (any, error) {
	if r.id() != r.user.ID && !r.user.Can(store.RightPlan) {
		return nil, bad(http.StatusForbidden, "Die Arbeitszeiten anderer sieht nur die Disposition.")
	}
	return s.Store.Hours(r.Context(), r.id())
}

func (s *Server) saveHours(r *request) (any, error) {
	w, err := decode[store.Week](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	for i, v := range w {
		if v.From == "" && v.To == "" {
			c.add(v.BreakFrom == "" && v.BreakTo == "", fmt.Sprintf("break_from:%d", i), "Eine Pause gibt es nur an einem Arbeitstag.")
			continue
		}
		plain := v
		plain.BreakFrom, plain.BreakTo = "", ""
		c.add(plain.Valid(), "to:"+strconv.Itoa(i), "Das Ende muss nach dem Beginn liegen.")
		c.add(!plain.Valid() || v.Valid(), "break_to:"+strconv.Itoa(i), "Die Pause muss in der Arbeitszeit liegen.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return done(s.Store.SetHours(r.Context(), r.id(), w))
}

func (s *Server) ownOther(r *request) (*store.OtherTime, error) {
	v, err := s.Store.OtherTime(r.Context(), r.id())
	if err == nil && v.UserID != r.user.ID {
		err = store.ErrNotFound
	}
	return v, err
}

// saveOtherTime explains a gap in the own day.
func (s *Server) saveOtherTime(r *request) (any, error) {
	in, err := decode[struct {
		Day, Start, End, Note string
		Work                  bool
	}](r)
	if err != nil {
		return nil, err
	}
	v := store.OtherTime{UserID: r.user.ID, Day: in.Day, Start: in.Start, Work: in.Work}
	if r.Method == http.MethodPut {
		old, err := s.ownOther(r)
		if err != nil {
			return nil, err
		}
		v.ID = old.ID
	}
	c := checks{}
	v.Note = c.require("note", in.Note, 300, "Bitte kurz sagen, was es war.")
	c.add(validDay(in.Day), "day", "Bitte ein Datum wählen.")
	start, err1 := time.Parse("15:04", in.Start)
	end, err2 := time.Parse("15:04", in.End)
	c.add(err1 == nil, "start", "Bitte eine Uhrzeit eingeben.")
	c.add(err2 == nil, "end", "Bitte eine Uhrzeit eingeben.")
	if err1 == nil && err2 == nil {
		if v.Minutes = int(end.Sub(start).Minutes()); strings.TrimSpace(in.End) == "00:00" {
			v.Minutes += 24 * 60
		}
		c.add(v.Minutes > 0, "end", "Das Ende muss nach dem Beginn liegen.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveOtherTime(r.Context(), v))
}
