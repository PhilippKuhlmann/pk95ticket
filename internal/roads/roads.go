// Package roads asks openrouteservice (HeiGIT, Heidelberg) for the way to a customer. It gets addresses
// and nothing else: no names and never where somebody is. Its terms do not allow personal data, so
// private customers are left out before anything comes here.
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

// Error is a German text for the user.
type Error struct{ Text string }

func (e *Error) Error() string { return e.Text }

func problem(text string, args ...any) error { return &Error{fmt.Sprintf(text, args...)} }

// Point is a place on the earth.
type Point struct{ Lon, Lat float64 }

// Way is a drive by car.
type Way struct {
	Meters  int
	Seconds int
	Line    [][2]float64 // longitude, latitude
}

// Client talks to one server.
type Client struct {
	URL string // https://api.heigit.org or an own one
	Key string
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

func (c Client) call(ctx context.Context, method, path string, body, out any) error {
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
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path, in)
	if err != nil {
		return problem("Die Adresse des Kartendienstes ist ungültig.")
	}
	req.Header.Set("Authorization", c.Key)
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
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return problem("Der Kartendienst lehnt den Schlüssel ab.")
	case res.StatusCode == http.StatusTooManyRequests:
		return problem("Das Kontingent beim Kartendienst ist für den Moment aufgebraucht.")
	case res.StatusCode == http.StatusNotFound && strings.Contains(path, "directions"):
		return problem("Zwischen den beiden Adressen gibt es keinen Weg mit dem Auto.")
	case res.StatusCode == http.StatusGone:
		return problem("Diese Adresse des Kartendienstes gibt es nicht mehr.")
	case res.StatusCode != http.StatusOK:
		return problem("Der Kartendienst antwortet mit Fehler %d.", res.StatusCode)
	}
	if json.Unmarshal(raw, out) != nil {
		return problem("Die Antwort des Kartendienstes war nicht lesbar.")
	}
	return nil
}

func valid(lon, lat float64) bool {
	return lon >= -180 && lon <= 180 && lat >= -90 && lat <= 90 && (lon != 0 || lat != 0)
}

// Find looks up an address. exact: down to the house or the street, not only the town.
func (c Client) Find(ctx context.Context, address string) (p Point, exact bool, err error) {
	var v struct {
		Features []struct {
			Geometry   struct{ Coordinates []float64 }
			Properties struct{ Layer string }
		}
	}
	q := url.Values{"text": {address}, "size": {"1"}, "boundary.country": {"DE,AT,CH"}}
	if err := c.call(ctx, http.MethodGet, "/pelias/v1/search?"+q.Encode(), nil, &v); err != nil {
		return p, false, err
	}
	if len(v.Features) == 0 || len(v.Features[0].Geometry.Coordinates) < 2 {
		return p, false, problem("Der Kartendienst findet die Adresse „%s“ nicht.", address)
	}
	f := v.Features[0]
	p = Point{f.Geometry.Coordinates[0], f.Geometry.Coordinates[1]}
	if !valid(p.Lon, p.Lat) {
		return p, false, problem("Die Antwort des Kartendienstes war nicht lesbar.")
	}
	switch f.Properties.Layer {
	case "address", "street", "venue", "intersection":
		exact = true
	}
	return p, exact, nil
}

// Drive asks for the way by car.
func (c Client) Drive(ctx context.Context, from, to Point) (w Way, err error) {
	var v struct {
		Features []struct {
			Geometry   struct{ Coordinates [][]float64 }
			Properties struct {
				Summary struct{ Distance, Duration float64 }
			}
		}
	}
	body := map[string]any{"coordinates": [][2]float64{{from.Lon, from.Lat}, {to.Lon, to.Lat}}, "instructions": false}
	if err := c.call(ctx, http.MethodPost, "/openrouteservice/v2/directions/driving-car/geojson", body, &v); err != nil {
		return w, err
	}
	if len(v.Features) == 0 {
		return w, problem("Zwischen den beiden Adressen gibt es keinen Weg mit dem Auto.")
	}
	f := v.Features[0]
	// both addresses at the same place: there is no summary, and nothing to drive
	w.Meters, w.Seconds = int(f.Properties.Summary.Distance+.5), int(f.Properties.Summary.Duration+.5)
	line := f.Geometry.Coordinates
	step := max(1, (len(line)+maxLine-1)/maxLine)
	for i, x := range line {
		if len(x) >= 2 && valid(x[0], x[1]) && (i%step == 0 || i == len(line)-1) {
			w.Line = append(w.Line, [2]float64{x[0], x[1]})
		}
	}
	if len(w.Line) == 0 || w.Meters < 0 || w.Seconds < 0 {
		return w, problem("Die Antwort des Kartendienstes war nicht lesbar.")
	}
	return w, nil
}
