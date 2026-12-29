package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"pk95ticket/internal/billing"
	"pk95ticket/internal/roads"
	"pk95ticket/internal/store"
)

func (s *Server) roadRoutes() {
	s.handle("GET /api/tickets/{id}/route", staff, s.ticketRoute)
	s.handle("GET /api/appointments/{id}/route", staff, s.appointmentRoute)
	s.handle("POST /api/settings/check-map", admins, s.checkMap)
	s.handle("GET /api/trip", staff, func(r *request) (any, error) { return s.Store.Trip(r.Context(), r.user.ID) })
	s.handle("POST /api/tickets/{id}/trip", workers, s.startTrip)
	s.handle("POST /api/trip/arrive", workers, s.arrive)
	s.handle("DELETE /api/trip", staff, func(r *request) (any, error) { return done(s.Store.DropTrip(r.Context(), r.user.ID)) })
}

// addressLine is an address as the map service gets it, and as it is remembered.
func addressLine(address string) string {
	var parts []string
	for _, p := range strings.FieldsFunc(address, func(r rune) bool { return r == '\n' || r == ',' }) {
		if p = strings.Join(strings.Fields(p), " "); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

func addressOfCustomer(c *store.Customer) string {
	if c.Street == "" || (c.Zip == "" && c.City == "") {
		return ""
	}
	return addressLine(c.Street + ", " + c.Zip + " " + c.City)
}

// way is an answer for the page: the drive, or a reason why there is none.
type way struct {
	Off     bool         `json:"off"`     // not set up, or not wanted for this customer
	Problem string       `json:"problem"` // German
	From    string       `json:"from"`    // a name for people
	To      string       `json:"to"`      // the address
	Meters  int          `json:"meters"`
	Minutes int          `json:"minutes"`
	Line    [][2]float64 `json:"line"`
	Exact   bool         `json:"exact"`
	Tiles   bool         `json:"tiles"`
}

// drive finds the way between two addresses, from what is known or from the service.
func (s *Server) drive(ctx context.Context, set store.Settings, from, to string) (w way, err error) {
	w = way{To: to, Line: [][2]float64{}, Tiles: set.MapTiles}
	known, err := s.Store.KnownDrive(ctx, from, to)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return w, err
	}
	a, err := s.locate(ctx, set, from)
	if err != nil {
		return s.noWay(w, err)
	}
	b, err := s.locate(ctx, set, to)
	if err != nil {
		return s.noWay(w, err)
	}
	if known == nil {
		if s.Demo {
			return s.noWay(w, &roads.Error{Text: "In der Demo ist dieser Weg nicht hinterlegt."})
		}
		key, err := s.Store.Secret(ctx, store.MapKey)
		if err != nil {
			return w, err
		}
		got, err := (roads.Client{URL: set.MapURL, Key: key}).Drive(ctx, roads.Point{Lon: a.Lon, Lat: a.Lat}, roads.Point{Lon: b.Lon, Lat: b.Lat})
		if err != nil {
			return s.noWay(w, err)
		}
		known = &store.Drive{Meters: got.Meters, Seconds: got.Seconds, Line: got.Line}
		if err := s.Store.KeepDrive(ctx, from, to, *known); err != nil {
			return w, err
		}
	}
	w.Meters, w.Minutes, w.Line, w.Exact = known.Meters, int(math.Ceil(float64(known.Seconds)/60)), known.Line, a.Exact && b.Exact
	return w, nil
}

func (s *Server) noWay(w way, err error) (way, error) {
	var told *roads.Error
	if errors.As(err, &told) {
		w.Problem = told.Text
		return w, nil
	}
	return w, err
}

func (s *Server) locate(ctx context.Context, set store.Settings, address string) (*store.PlaceAt, error) {
	p, err := s.Store.KnownPlace(ctx, address)
	if !errors.Is(err, store.ErrNotFound) {
		return p, err
	}
	if s.Demo {
		return nil, &roads.Error{Text: "In der Demo ist dieser Weg nicht hinterlegt."}
	}
	key, err := s.Store.Secret(ctx, store.MapKey)
	if err != nil {
		return nil, err
	}
	at, exact, err := (roads.Client{URL: set.MapURL, Key: key}).Find(ctx, address)
	if err != nil {
		return nil, err
	}
	p = &store.PlaceAt{Lon: at.Lon, Lat: at.Lat, Exact: exact}
	return p, s.Store.KeepPlace(ctx, address, *p)
}

func startOf(set store.Settings) string {
	if v := addressLine(set.MapStart); v != "" {
		return v
	}
	return addressLine(set.CompanyAddress)
}

// target is the address of a customer, "" if there is none or it may not leave the house.
func (s *Server) target(ctx context.Context, id int64) (string, error) {
	if id == 0 {
		return "", nil
	}
	c, err := s.Store.Customer(ctx, id)
	if err != nil || c.NoMap {
		return "", err
	}
	return addressOfCustomer(c), nil
}

// wayTo is the way to a customer: from the office, or from the visit before.
func (s *Server) wayTo(ctx context.Context, customer int64, before *store.Appointment) (any, error) {
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	to, err := s.target(ctx, customer)
	if err != nil {
		return nil, err
	}
	if !set.MapOn || to == "" {
		return way{Off: true, Line: [][2]float64{}}, nil
	}
	from, name := startOf(set), "Büro"
	if before != nil {
		t, err := s.Store.Ticket(ctx, before.TicketID)
		if err != nil {
			return nil, err
		}
		if there, err := s.target(ctx, t.CustomerID); err != nil {
			return nil, err
		} else if there != "" {
			from, name = there, before.Customer
		}
	}
	if from == "" {
		return way{Problem: "Trag unter Einstellungen → Fahrweg ein, wo eure Fahrten beginnen.", Line: [][2]float64{}}, nil
	}
	// what was asked for is paid for: it is kept even if the page is gone by now
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
	defer cancel()
	w, err := s.drive(ctx, set, from, to)
	w.From = name
	return w, err
}

func (s *Server) ticketRoute(r *request) (any, error) {
	t, err := s.Store.Ticket(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	return s.wayTo(r.Context(), t.CustomerID, nil)
}

func (s *Server) appointmentRoute(r *request) (any, error) {
	a, err := s.Store.Appointment(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	if a.Kind != store.Visit {
		return way{Off: true, Line: [][2]float64{}}, nil
	}
	t, err := s.Store.Ticket(r.Context(), a.TicketID)
	if err != nil {
		return nil, err
	}
	before, err := s.Store.Before(r.Context(), *a)
	if err != nil {
		return nil, err
	}
	return s.wayTo(r.Context(), t.CustomerID, before)
}

// checkMap looks up the start of all ways with settings that need not be stored yet.
func (s *Server) checkMap(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo fragt keinen Kartendienst.")
	}
	from := startOf(in.Settings)
	if from == "" {
		return nil, bad(http.StatusUnprocessableEntity, "Trag zuerst ein, wo eure Fahrten beginnen.")
	}
	_, exact, err := (roads.Client{URL: in.MapURL, Key: in.MapKey}).Find(r.Context(), from)
	var told *roads.Error
	if errors.As(err, &told) {
		return nil, bad(http.StatusBadGateway, told.Text)
	}
	return object{"start": from, "exact": exact}, err
}

// --- on the road ---

func (s *Server) startTrip(r *request) (any, error) {
	err := s.Store.StartTrip(r.Context(), r.user.ID, r.id())
	if errors.Is(err, store.ErrInUse) {
		return nil, bad(http.StatusConflict, "Du bist schon unterwegs. Beende zuerst diese Fahrt.")
	}
	return done(err)
}

// arrive ends a trip. Its time belongs to a service by the hour, or counts as a flat one.
func (s *Server) arrive(r *request) (any, error) {
	in, err := decode[struct {
		ServiceID int64 `json:"service_id"` // 0 = nothing to record
		Watch     bool  `json:"watch"`
		timeInput
	}](r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	trip, err := s.Store.Trip(ctx, r.user.ID)
	if err != nil {
		return nil, err
	}
	if trip == nil {
		return nil, bad(http.StatusConflict, "Du bist gerade nicht unterwegs.")
	}
	var p store.Position
	var x *store.Time
	if in.ServiceID != 0 {
		c := checks{}
		if p, err = s.fromCatalog(ctx, trip.TicketID, in.ServiceID); err != nil {
			return nil, err
		}
		if p.Unit == billing.Hour {
			d, err := s.Store.Detail(ctx, trip.TicketID)
			if err != nil {
				return nil, err
			}
			for _, have := range d.Positions {
				if have.ServiceID == in.ServiceID && have.Unit == billing.Hour {
					p = have
				}
			}
			in.UserID, in.Billable = 0, true
			t := s.checkTime(r, c, in.timeInput, "")
			x = &t
		} else {
			p.Quantity, p.Note = 1000, c.limit("note", in.Note, 5000)
		}
		if err := c.err(); err != nil {
			return nil, err
		}
	}
	return done(s.Store.Arrive(ctx, r.user.ID, trip.TicketID, p, x, in.Watch, r.user.Name))
}
