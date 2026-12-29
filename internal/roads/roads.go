// Package roads asks for the way to a customer: the services of OpenStreetMap (osm.go) without a key, or
// openrouteservice (HeiGIT, Heidelberg) with one. They get addresses and coordinates and nothing else: no
// names and never where somebody is. All of them forbid personal data, so private customers are left
// out before anything comes here.
package roads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Error is a German text for the user. Lasting: asking again brings the same answer, so it is not done.
type Error struct {
	Text    string
	Lasting bool
	Paced   bool // it was us who did not ask, to keep to the pace
}

func (e *Error) Error() string { return e.Text }

func problem(text string, args ...any) error { return &Error{Text: fmt.Sprintf(text, args...)} }

func notFound(address string) error {
	return &Error{Text: "Der Kartendienst findet die Adresse „" + address + "“ nicht.", Lasting: true}
}
func noWay() error {
	return &Error{Text: "Zwischen den beiden Adressen gibt es keinen Weg mit dem Auto.", Lasting: true}
}
func unreadable() error { return problem("Die Antwort des Kartendienstes war nicht lesbar.") }

// Point is a place on the earth.
type Point struct{ Lon, Lat float64 }

// Way is a drive by car.
type Way struct {
	Meters  int
	Seconds int
	Line    [][2]float64 // longitude, latitude
}

// Kinds of services.
const (
	OSM = "osm" // Nominatim and OSRM
	ORS = "ors" // openrouteservice
)

// Client talks to one kind of service.
type Client struct {
	Service  string
	FindURL  string // OSM: of Nominatim
	RouteURL string // OSM: of OSRM, with the profile
	URL      string // ORS: https://api.heigit.org or an own one
	Key      string // ORS
	Agent    string // who asks, and where to write to
}

// ValidURL accepts https, and http only inside the own network: the key goes along.
func ValidURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && (ip.IsPrivate() || ip.IsLoopback()))))
}

const (
	maxAnswer = 4 << 20
	maxLine   = 400 // points that are kept: enough for a map of that size
)

func (c Client) call(ctx context.Context, method, base, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var in io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, in)
	if err != nil {
		return problem("Die Adresse des Kartendienstes ist ungültig.")
	}
	req.Header.Set("User-Agent", c.Agent)
	if c.Service == ORS {
		req.Header.Set("Authorization", c.Key)
	}
	req.Header.Set("Accept", "application/json, application/geo+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return problem("Der Kartendienst ist nicht erreichbar.")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	switch {
	case err != nil:
		return problem("Der Kartendienst hat die Antwort abgebrochen.")
	case c.Service != ORS && (res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests):
		return problem("Der Kartendienst nimmt gerade keine Anfragen von hier an.")
	case c.Service != ORS && res.StatusCode == http.StatusBadRequest && strings.Contains(path, "/route/"):
		return noWay()
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return problem("Der Kartendienst lehnt den Schlüssel ab.")
	case res.StatusCode == http.StatusTooManyRequests:
		return problem("Das Kontingent beim Kartendienst ist für den Moment aufgebraucht.")
	case res.StatusCode == http.StatusNotFound && strings.Contains(path, "directions"):
		return noWay()
	case res.StatusCode == http.StatusGone:
		return problem("Diese Adresse des Kartendienstes gibt es nicht mehr.")
	case res.StatusCode != http.StatusOK:
		return problem("Der Kartendienst antwortet mit Fehler %d.", res.StatusCode)
	}
	if json.Unmarshal(raw, out) != nil {
		return unreadable()
	}
	return nil
}

func valid(lon, lat float64) bool {
	return lon >= -180 && lon <= 180 && lat >= -90 && lat <= 90 && (lon != 0 || lat != 0)
}

// Find looks up an address. exact: down to the house or the street, not only the town.
func (c Client) Find(ctx context.Context, address string) (p Point, exact bool, err error) {
	if c.Service != ORS {
		return c.findOSM(ctx, address)
	}
	var v struct {
		Features []struct {
			Geometry   struct{ Coordinates []float64 }
			Properties struct{ Layer string }
		}
	}
	q := url.Values{"text": {address}, "size": {"1"}, "boundary.country": {"DE,AT,CH"}}
	if err := c.call(ctx, http.MethodGet, c.URL, "/pelias/v1/search?"+q.Encode(), nil, &v); err != nil {
		return p, false, err
	}
	if len(v.Features) == 0 || len(v.Features[0].Geometry.Coordinates) < 2 {
		return p, false, notFound(address)
	}
	f := v.Features[0]
	p = Point{f.Geometry.Coordinates[0], f.Geometry.Coordinates[1]}
	if !valid(p.Lon, p.Lat) {
		return p, false, unreadable()
	}
	switch f.Properties.Layer {
	case "address", "street", "venue", "intersection":
		exact = true
	}
	return p, exact, nil
}

// Drive asks for the way by car.
func (c Client) Drive(ctx context.Context, from, to Point) (w Way, err error) {
	if c.Service != ORS {
		return c.driveOSM(ctx, from, to)
	}
	var v struct {
		Features []struct {
			Geometry   struct{ Coordinates [][]float64 }
			Properties struct {
				Summary struct{ Distance, Duration float64 }
			}
		}
	}
	body := map[string]any{"coordinates": [][2]float64{{from.Lon, from.Lat}, {to.Lon, to.Lat}}, "instructions": false}
	if err := c.call(ctx, http.MethodPost, c.URL, "/openrouteservice/v2/directions/driving-car/geojson", body, &v); err != nil {
		return w, err
	}
	if len(v.Features) == 0 {
		return w, noWay()
	}
	// both addresses at the same place: there is no summary, and nothing to drive
	f := v.Features[0]
	return way(f.Properties.Summary.Distance, f.Properties.Summary.Duration, f.Geometry.Coordinates)
}

// way checks and thins out what a service answered.
func way(meters, seconds float64, line [][]float64) (w Way, err error) {
	w.Meters, w.Seconds = int(meters+.5), int(seconds+.5)
	step := max(1, (len(line)+maxLine-1)/maxLine)
	for i, x := range line {
		if len(x) >= 2 && valid(x[0], x[1]) && (i%step == 0 || i == len(line)-1) {
			w.Line = append(w.Line, [2]float64{x[0], x[1]})
		}
	}
	if len(w.Line) == 0 || w.Meters < 0 || w.Seconds < 0 {
		return Way{}, unreadable()
	}
	return w, nil
}
