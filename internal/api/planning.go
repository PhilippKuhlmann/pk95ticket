package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"pk95ticket/internal/billing"
	"pk95ticket/internal/store"
)

// --- roles ---

func (s *Server) saveRole(r *request) (any, error) {
	v, err := decode[store.Role](r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "In der Demo bleiben die Rollen, wie sie sind.")
	}
	v.ID = r.id()
	if v.ID == store.RoleAdmin {
		return nil, bad(http.StatusConflict, "Die Rolle Administrator bleibt, wie sie ist.")
	}
	c := checks{}
	v.Name = c.require("name", v.Name, 60, "Bitte einen Namen eingeben.")
	v.Rights = slices.DeleteFunc(slices.Clone(store.Rights), func(x string) bool { return !slices.Contains(v.Rights, x) })
	c.add(len(v.Rights) > 0, "rights", "Bitte mindestens ein Recht wählen.")
	roles, err := s.Store.Roles(r.Context())
	if err != nil {
		return nil, err
	}
	for _, o := range roles {
		c.add(o.ID == v.ID || !strings.EqualFold(o.Name, v.Name), "name", "Diese Rolle gibt es schon.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveRole(r.Context(), v))
}

func (s *Server) deleteRole(r *request) (any, error) {
	if s.Demo {
		return nil, bad(http.StatusForbidden, "In der Demo bleiben die Rollen, wie sie sind.")
	}
	err := s.Store.DeleteRole(r.Context(), r.id())
	if errors.Is(err, store.ErrInUse) {
		return nil, bad(http.StatusConflict, "Die Rolle wird noch gebraucht. Gib ihren Benutzern zuerst eine andere.")
	}
	return done(err)
}

// allowed checks what somebody who does not plan may change on a ticket.
func (r *request) allowed(old *store.Ticket, t store.Ticket) error {
	if r.user.Can(store.RightPlan) {
		return nil
	}
	me := r.user.ID
	if old == nil {
		if t.AssigneeID != 0 && t.AssigneeID != me {
			return bad(http.StatusForbidden, "Personen ordnet die Disposition zu. Du kannst das Ticket nur selbst übernehmen.")
		}
		return nil
	}
	if t.Priority != old.Priority || t.Due != old.Due {
		return bad(http.StatusForbidden, "Priorität und Fälligkeit legt die Disposition fest.")
	}
	// whoever has the customer on the phone goes on with it, also with a colleague's ticket
	takes, returns := t.AssigneeID == me, old.AssigneeID == me && t.AssigneeID == 0
	if t.AssigneeID != old.AssigneeID && !takes && !returns {
		return bad(http.StatusForbidden, "Personen ordnet die Disposition zu. Du kannst Tickets nur selbst übernehmen und eigene abgeben.")
	}
	return nil
}

func (s *Server) accept(r *request) (any, error) {
	return done(s.Store.AcceptTicket(r.Context(), r.id(), r.user.Name))
}

// --- appointments ---

func (s *Server) appointments(r *request) (any, error) {
	from, to, err := s.period(r)
	if err != nil {
		return nil, err
	}
	return s.Store.Appointments(r.Context(), from, to, r.number("user"))
}

func (s *Server) saveAppointment(r *request) (any, error) {
	in, err := decode[struct {
		UserID int64  `json:"user_id"`
		Kind   string // visit or work
		Day    string
		Start  string
		End    string
		Note   string
		Force  bool // although the person is somewhere else then
	}](r)
	if err != nil {
		return nil, err
	}
	a := store.Appointment{Kind: kindOf(in.Kind), TicketID: r.id(), UserID: in.UserID, Day: in.Day, Start: in.Start}
	if r.Method == http.MethodPut {
		old, err := s.Store.Appointment(r.Context(), r.id())
		if err != nil {
			return nil, err
		}
		if err := r.mayPlan(*old); err != nil {
			return nil, err
		}
		a.ID, a.TicketID, a.Kind = old.ID, old.TicketID, old.Kind
	}
	if err := r.mayPlan(a); err != nil {
		return nil, err
	}
	c := checks{}
	a.Note = c.limit("note", in.Note, 1000)
	u, err := s.Store.User(r.Context(), in.UserID)
	c.add(err == nil && u.Active, "user_id", "Bitte eine Person wählen.")
	c.add(validDay(in.Day), "day", "Bitte ein Datum wählen.")
	start, err1 := time.Parse("15:04", in.Start)
	end, err2 := time.Parse("15:04", in.End)
	c.add(err1 == nil, "start", "Bitte eine Uhrzeit eingeben.")
	c.add(err2 == nil, "end", "Bitte eine Uhrzeit eingeben.")
	if err1 == nil && err2 == nil {
		a.Minutes = int(end.Sub(start).Minutes())
		c.add(a.Minutes > 0, "end", "Das Ende muss nach dem Beginn liegen.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	if !in.Force {
		away, err := s.Store.Absences(r.Context(), a.Day, a.Day, a.UserID)
		if err != nil {
			return nil, err
		}
		if len(away) > 0 {
			return nil, &problem{Status: http.StatusConflict, Text: u.Name + " ist an dem Tag nicht da (" + store.AbsenceNames[away[0].Kind] + ")", Fields: checks{"overlap": "1"}}
		}
		other, err := s.Store.Overlapping(r.Context(), a)
		if err != nil {
			return nil, err
		}
		if len(other) > 0 {
			o := other[0]
			return nil, &problem{Status: http.StatusConflict, Text: u.Name + " hat da schon etwas vor: " + o.Start + " bis " + o.End() + " Uhr, " + o.Number + " " + o.Title, Fields: checks{"overlap": "1"}}
		}
	}
	return created(s.Store.SaveAppointment(r.Context(), a, r.user.Name))
}

func (s *Server) deleteAppointment(r *request) (any, error) {
	a, err := s.Store.Appointment(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	if err := r.mayPlan(*a); err != nil {
		return nil, err
	}
	return done(s.Store.DeleteAppointment(r.Context(), *a, r.user.Name))
}

// --- charge and hand-over ---

func (s *Server) judge(r *request) (any, error) {
	d, err := decode[store.Decision](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	d.Note = c.limit("note", d.Note, 1000)
	c.add(slices.Contains([]string{store.ChargeOpen, store.ChargeYes, store.ChargeNo, store.ChargeBack}, d.Charge), "charge", "Diese Entscheidung gibt es nicht.")
	if d.Charge == store.ChargeNo || d.Charge == store.ChargeBack {
		c.add(d.Note != "", "note", "Bitte kurz begründen.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	err = s.Store.Judge(r.Context(), r.id(), d, r.user.Name)
	if errors.Is(err, store.ErrNotDone) {
		return nil, bad(http.StatusConflict, "Das Ticket ist nicht (mehr) erledigt. Lade die Seite neu.")
	}
	return done(err)
}

func (s *Server) billing(r *request) (any, error) {
	state := r.URL.Query().Get("state")
	if !slices.Contains([]string{"judge", "ready", "free"}, state) {
		return nil, bad(http.StatusBadRequest, "Diese Ansicht gibt es nicht.")
	}
	list, err := s.Store.Tickets(r.Context(), store.Filter{State: state, Customer: r.number("customer")})
	if err != nil {
		return nil, err
	}
	type row struct {
		store.Ticket
		Bill   billing.Result `json:"bill"`
		Signed bool           `json:"signed"`
	}
	out := []row{}
	for _, t := range list {
		d, err := s.Store.Detail(r.Context(), t.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, row{d.Ticket, d.Bill, len(d.Reports) > 0})
	}
	return out, nil
}

type handoverInput struct {
	IDs  []int64
	Mode string
}

func (s *Server) handOver(r *request, act func(ctx context.Context, in handoverInput) ([]*store.Handover, error)) (any, error) {
	in, err := decode[handoverInput](r)
	if err != nil {
		return nil, err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return nil, bad(http.StatusBadRequest, "Bitte wähle 1 bis 500 Tickets.")
	}
	if in.Mode != billing.RoundTotal {
		in.Mode = billing.RoundTicket
	}
	out, err := act(r.Context(), in)
	switch {
	case errors.Is(err, store.ErrLocked), errors.Is(err, store.ErrNotDone):
		return nil, bad(http.StatusConflict, "Ein Ticket ist nicht mehr freigegeben oder schon übergeben. Lade die Seite neu.")
	case errors.Is(err, store.ErrNoCustomer):
		return nil, bad(http.StatusConflict, "Ein Ticket hat keinen Kunden. Ordne es zuerst zu.")
	}
	return out, err
}

func (s *Server) previewHandover(r *request) (any, error) {
	return s.handOver(r, func(ctx context.Context, in handoverInput) ([]*store.Handover, error) {
		return s.Store.PreviewHandover(ctx, in.IDs, in.Mode)
	})
}

func (s *Server) makeHandover(r *request) (any, error) {
	return s.handOver(r, func(ctx context.Context, in handoverInput) ([]*store.Handover, error) {
		return s.Store.HandOver(ctx, in.IDs, in.Mode, r.user.Name)
	})
}

// handoverCSV is what goes to the billing system.
func (s *Server) handoverCSV(r *request) (any, error) {
	h, err := s.Store.Handover(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("\xef\xbb\xbf") // tells Excel that this is UTF-8
	w := csv.NewWriter(&b)
	w.Comma, w.UseCRLF = ';', true
	var tickets []string
	for _, t := range h.Tickets {
		tickets = append(tickets, t.Number)
	}
	_ = w.Write([]string{"Übergabe", "Datum", "Kundennummer", "Kunde", "Tickets", "Art", "Artikelnummer", "Bezeichnung", "Tätigkeit", "Gearbeitet (Min.)", "Zu berechnen (Min.)", "Menge", "Einheit"})
	kinds := map[string]string{billing.Hour: "Zeit", billing.Flat: "Pauschale", "material": "Material"}
	for _, l := range h.Lines {
		worked, billed, quantity := "", "", decimal(l.Quantity, 3)
		if l.Kind == billing.Hour { // the quantity in hours, as invoices want it
			worked, billed, quantity = strconv.Itoa(l.Worked), strconv.Itoa(l.Billed), decimal((int64(l.Billed)*10000+30)/60, 4)
		}
		_ = w.Write([]string{h.Number, time.Unix(h.Created, 0).Format("02.01.2006"), cell(h.CustomerNumber), cell(h.Customer), strings.Join(tickets, " "), kinds[l.Kind], cell(l.Number), cell(l.Name),
			cell(l.Work), worked, billed, quantity, cell(l.Unit)})
	}
	w.Flush()
	r.w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	r.w.Header().Set("Content-Disposition", `attachment; filename="uebergabe-`+strconv.FormatInt(h.ID+1000, 10)+`.csv"`)
	_, _ = r.w.Write(b.Bytes())
	return nil, w.Error()
}
