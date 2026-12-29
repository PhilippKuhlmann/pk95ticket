package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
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
	Kind    string       `json:"kind"` // of the service, for its credits
}

// guide is what a question to the map service needs.
type guide struct {
	set    store.Settings
	client roads.Client
}

// guideFor reads the settings. The services of OpenStreetMap want to know who asks and whom they can
// write to if something is wrong.
func (s *Server) guideFor(r *request, set store.Settings, key string) guide {
	agent := "PK95Ticket/" + s.Version + " (+" + s.address(r, set)
	if set.MapMail != "" {
		agent += "; contact: " + set.MapMail
	}
	return guide{set, roads.Client{Service: set.MapKind, FindURL: set.MapFind, RouteURL: set.MapRoute, URL: set.MapURL, Key: key, Agent: agent + ")"}}
}

// questions lets only one question go out at a time, and none for a while after a service refused one.
type questions struct {
	sync.Mutex
	until time.Time
}

const pauseAfter = 5 * time.Minute

// drive finds the way between two addresses, from what is known or from the service. What the service
// does not know is remembered too: the same question again and again is what gets an app blocked.
func (s *Server) drive(ctx context.Context, g guide, from, to string) (w way, err error) {
	w = way{To: to, Line: [][2]float64{}, Tiles: g.set.MapTiles, Kind: g.set.MapKind}
	if known, err := s.known(ctx, &w, from, to); known || err != nil {
		return w, err
	}
	if s.Demo {
		w.Problem = "In der Demo ist dieser Weg nicht hinterlegt."
		return w, nil
	}
	s.asking.Lock()
	defer s.asking.Unlock()
	// somebody else may have asked the same just now
	if known, err := s.known(ctx, &w, from, to); known || err != nil {
		return w, err
	}
	if time.Now().Before(s.asking.until) {
		w.Problem = "Der Kartendienst macht gerade nicht mit. Die App fragt in ein paar Minuten wieder."
		return w, nil
	}
	err = s.ask(ctx, g, from, to)
	var told *roads.Error
	if errors.As(err, &told) {
		if !told.Lasting && !told.Paced {
			s.asking.until = time.Now().Add(pauseAfter)
		}
		w.Problem = told.Text
		return w, nil
	}
	if err != nil {
		return w, err
	}
	_, err = s.known(ctx, &w, from, to)
	return w, err
}

// known fills in what was asked for before; false if something is missing.
func (s *Server) known(ctx context.Context, w *way, from, to string) (bool, error) {
	exact := true
	for _, address := range []string{from, to} {
		p, err := s.Store.KnownPlace(ctx, address)
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if p.Missing() {
			w.Problem = "Der Kartendienst findet die Adresse „" + address + "“ nicht."
			return true, nil
		}
		exact = exact && p.Exact
	}
	d, err := s.Store.KnownDrive(ctx, from, to)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	case d.Missing():
		w.Problem = "Zwischen den beiden Adressen gibt es keinen Weg mit dem Auto."
		return true, nil
	}
	w.Meters, w.Minutes, w.Line, w.Exact = d.Meters, int(math.Ceil(float64(d.Seconds)/60)), d.Line, exact
	return true, nil
}

// ask gets what is not known yet and stores it.
func (s *Server) ask(ctx context.Context, g guide, from, to string) error {
	var told *roads.Error
	at := map[string]*store.PlaceAt{}
	for _, address := range []string{from, to} {
		p, err := s.Store.KnownPlace(ctx, address)
		if errors.Is(err, store.ErrNotFound) {
			found, exact, err := g.client.Find(ctx, address)
			if err != nil && !(errors.As(err, &told) && told.Lasting) {
				return err
			}
			p = &store.PlaceAt{Lon: found.Lon, Lat: found.Lat, Exact: exact} // nothing: Missing
			if err := s.Store.KeepPlace(ctx, address, *p); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if p.Missing() {
			return nil // no way without it
		}
		at[address] = p
	}
	a, b := at[from], at[to]
	got, err := g.client.Drive(ctx, roads.Point{Lon: a.Lon, Lat: a.Lat}, roads.Point{Lon: b.Lon, Lat: b.Lat})
	if err != nil && !(errors.As(err, &told) && told.Lasting) {
		return err
	}
	d := store.Drive{Meters: got.Meters, Seconds: got.Seconds, Line: got.Line}
	if err != nil {
		d = store.Drive{Meters: -1, Line: [][2]float64{}}
	}
	return s.Store.KeepDrive(ctx, from, to, d)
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
func (s *Server) wayTo(r *request, customer int64, before *store.Appointment) (any, error) {
	ctx := r.Context()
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
	key := ""
	if set.MapKind == roads.ORS {
		if key, err = s.Store.Secret(ctx, store.MapKey); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	w, err := s.drive(ctx, s.guideFor(r, set, key), from, to)
	w.From = name
	return w, err
}

func (s *Server) ticketRoute(r *request) (any, error) {
	t, err := s.Store.Ticket(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	return s.wayTo(r, t.CustomerID, nil)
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
	return s.wayTo(r, t.CustomerID, before)
}

// checkMap asks both services for the start of all ways, with settings that need not be stored yet.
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
	client := s.guideFor(r, in.Settings, in.MapKey).client
	s.asking.Lock()
	defer s.asking.Unlock()
	at, exact, err := client.Find(r.Context(), from)
	if err == nil { // the way from there to there: does the other service answer too?
		_, err = client.Drive(r.Context(), at, at)
	}
	var told *roads.Error
	if errors.As(err, &told) {
		return nil, bad(http.StatusBadGateway, told.Text)
	}
	if err == nil {
		s.asking.until = time.Time{}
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
