package roads

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// The services openstreetmap.org uses itself, without a key: Nominatim of the OpenStreetMap Foundation
// finds addresses, OSRM of FOSSGIS e.V. finds the way. Both are run by volunteers. Their rules are kept
// here and in api/roads.go: one request at a time, seldom, never the same twice, with a name and
// somebody to write to.
//
//	https://operations.osmfoundation.org/policies/nominatim/
//	https://www.fossgis.de/arbeitsgruppen/osm-server/nutzungsbedingungen/
const (
	Nominatim = "https://nominatim.openstreetmap.org"
	FOSSGIS   = "https://routing.openstreetmap.de/routed-car"
)

// pace keeps the requests to one server apart, and few within a minute.
type pace struct {
	mu   sync.Mutex
	last []time.Time // of the last minute
}

const (
	apart     = 1100 * time.Millisecond // one a second is allowed
	perMinute = 10                      // on average, over all users
	patience  = 12 * time.Second        // nobody looks longer at a spinner
)

var (
	paces   = map[string]*pace{}
	pacesMu sync.Mutex
)

func paceOf(host string) *pace {
	pacesMu.Lock()
	defer pacesMu.Unlock()
	if paces[host] == nil {
		paces[host] = &pace{}
	}
	return paces[host]
}

// next says when the next request may go, and books it. ok false: that would take too long.
func (p *pace) next(now time.Time) (at time.Time, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.last) > 0 && now.Sub(p.last[0]) >= time.Minute {
		p.last = p.last[1:]
	}
	at = now
	if n := len(p.last); n > 0 {
		if t := p.last[n-1].Add(apart); t.After(at) {
			at = t
		}
		if n >= perMinute {
			if t := p.last[n-perMinute].Add(time.Minute); t.After(at) {
				at = t
			}
		}
	}
	if at.Sub(now) > patience {
		return at, false
	}
	p.last = append(p.last, at)
	return at, true
}

func (p *pace) wait(ctx context.Context) error {
	at, ok := p.next(time.Now())
	if !ok {
		return &Error{Text: "Gerade werden viele Wege gesucht. Lade die Seite in einer Minute noch einmal.", Paced: true}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(at)):
		return nil
	}
}

// keepPace waits until a server may be asked. An own one in the own network has no such rules.
func keepPace(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return problem("Die Adresse des Kartendienstes ist ungültig.")
	}
	if ip := net.ParseIP(u.Hostname()); u.Hostname() == "localhost" || (ip != nil && (ip.IsPrivate() || ip.IsLoopback())) {
		return nil
	}
	return paceOf(u.Host).wait(ctx)
}

const nearby = 26 // place_rank of a street; houses have more, towns less

func (c Client) findOSM(ctx context.Context, address string) (p Point, exact bool, err error) {
	if err := keepPace(ctx, c.FindURL); err != nil {
		return p, false, err
	}
	var v []struct {
		Lat, Lon string
		Rank     int `json:"place_rank"`
	}
	q := url.Values{"q": {address}, "format": {"jsonv2"}, "limit": {"1"}, "countrycodes": {"de,at,ch"}}
	if err := c.call(ctx, http.MethodGet, c.FindURL, "/search?"+q.Encode(), nil, &v); err != nil {
		return p, false, err
	}
	if len(v) == 0 {
		return p, false, notFound(address)
	}
	lon, err1 := strconv.ParseFloat(v[0].Lon, 64)
	lat, err2 := strconv.ParseFloat(v[0].Lat, 64)
	if err1 != nil || err2 != nil || !valid(lon, lat) {
		return p, false, unreadable()
	}
	return Point{lon, lat}, v[0].Rank >= nearby, nil
}

const farOff = 3000 // meters from the address to the next street: then there is none

func (c Client) driveOSM(ctx context.Context, from, to Point) (w Way, err error) {
	if err := keepPace(ctx, c.RouteURL); err != nil {
		return w, err
	}
	var v struct {
		Code   string
		Routes []struct {
			Distance, Duration float64
			Geometry           struct{ Coordinates [][]float64 }
		}
		Waypoints []struct{ Distance float64 }
	}
	path := fmt.Sprintf("/route/v1/driving/%.6f,%.6f;%.6f,%.6f?overview=simplified&geometries=geojson&generate_hints=false", from.Lon, from.Lat, to.Lon, to.Lat)
	if err := c.call(ctx, http.MethodGet, c.RouteURL, path, nil, &v); err != nil {
		return w, err
	}
	if v.Code != "Ok" || len(v.Routes) == 0 {
		return w, noWay()
	}
	for _, x := range v.Waypoints {
		if x.Distance > farOff {
			return w, noWay()
		}
	}
	return way(v.Routes[0].Distance, v.Routes[0].Duration, v.Routes[0].Geometry.Coordinates)
}
