package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// --- ways, as the map service told them ---

// PlaceAt is an address on the map.
type PlaceAt struct {
	Lon   float64 `json:"lon"`
	Lat   float64 `json:"lat"`
	Exact bool    `json:"exact"` // the house or the street, not only the town
}

// Drive is the way by car between two addresses.
type Drive struct {
	Meters  int          `json:"meters"`
	Seconds int          `json:"seconds"`
	Line    [][2]float64 `json:"line"` // longitude, latitude
}

const (
	knownFor   = 180 * 24 * time.Hour // streets change slowly
	unknownFor = 14 * 24 * time.Hour  // what the service does not find it will not find tomorrow either
)

// Missing reports that the service was asked for this place before and does not know it.
func (p PlaceAt) Missing() bool { return p.Lon == 0 && p.Lat == 0 }

// Missing reports that there is no way.
func (d Drive) Missing() bool { return d.Meters < 0 }

// KnownPlace returns an address that was looked up before, also one that was not found (Missing), ErrNotFound otherwise.
func (s *Store) KnownPlace(ctx context.Context, address string) (*PlaceAt, error) {
	return one(ctx, s.db, func(row func(...any) error, p *PlaceAt) error { return row(&p.Lon, &p.Lat, &p.Exact) },
		"SELECT lon, lat, exact FROM places WHERE address = ? AND created > CASE WHEN lon = 0 AND lat = 0 THEN ? ELSE ? END", address, s.now().Add(-unknownFor).Unix(), s.now().Add(-knownFor).Unix())
}

// KeepPlace remembers an address.
func (s *Store) KeepPlace(ctx context.Context, address string, p PlaceAt) error {
	_, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO places (address, lon, lat, exact, created) VALUES (?,?,?,?,?)", address, p.Lon, p.Lat, p.Exact, s.now().Unix())
	return err
}

// KnownDrive returns a way that was asked for before, also if there is none (Missing), ErrNotFound otherwise.
func (s *Store) KnownDrive(ctx context.Context, from, to string) (*Drive, error) {
	return one(ctx, s.db, func(row func(...any) error, d *Drive) error {
		var line string
		if err := row(&d.Meters, &d.Seconds, &line); err != nil {
			return err
		}
		return json.Unmarshal([]byte(line), &d.Line)
	}, "SELECT meters, seconds, line FROM drives WHERE start = ? AND target = ? AND created > CASE WHEN meters < 0 THEN ? ELSE ? END", from, to, s.now().Add(-unknownFor).Unix(), s.now().Add(-knownFor).Unix())
}

// KeepDrive remembers a way.
func (s *Store) KeepDrive(ctx context.Context, from, to string, d Drive) error {
	line, err := json.Marshal(d.Line)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO drives (start, target, meters, seconds, line, created) VALUES (?,?,?,?,?,?)", from, to, d.Meters, d.Seconds, string(line), s.now().Unix())
	return err
}

// Before is the visit a person comes from on the way to an appointment, nil = from the office.
func (s *Store) Before(ctx context.Context, a Appointment) (*Appointment, error) {
	v, err := one(ctx, s.db, scanAppointment, appointmentSelect+"WHERE a.user_id = ? AND a.day = ? AND a.start < ? AND a.kind = 'visit' AND a.id <> ? AND t.customer_id IS NOT NULL ORDER BY a.start DESC LIMIT 1", a.UserID, a.Day, a.Start, a.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return v, err
}

// --- on the road ---

// Trip is somebody on the way to a customer, one at a time.
type Trip struct {
	TicketID int64  `json:"ticket_id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Customer string `json:"customer"`
	Start    int64  `json:"start"`
}

// Trip returns where a user is going, nil = nowhere.
func (s *Store) Trip(ctx context.Context, user int64) (*Trip, error) {
	t, err := one(ctx, s.db, func(row func(...any) error, t *Trip) error {
		err := row(&t.TicketID, &t.Title, &t.Customer, &t.Start)
		t.Number = Number(t.TicketID)
		return err
	}, "SELECT t.id, t.title, COALESCE(c.name,''), r.start FROM trips r JOIN tickets t ON t.id = r.ticket_id LEFT JOIN customers c ON c.id = t.customer_id WHERE r.user_id = ?", user)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return t, err
}

// StartTrip notes that a user sets off. One who is on the road already has to arrive first (ErrInUse).
func (s *Store) StartTrip(ctx context.Context, user, ticket int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO trips (user_id, ticket_id, start) VALUES (?,?,?) ON CONFLICT DO NOTHING", user, ticket, s.now().Unix())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrInUse
		}
		return nil
	})
}

// DropTrip ends it, nothing is recorded.
func (s *Store) DropTrip(ctx context.Context, user int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM trips WHERE user_id = ?", user))
}

// Arrive ends a trip and records it: as a time (x), or as the service p alone if that has a flat rate.
// p.Name "" = nothing to record. watch starts the stopwatch for the work.
func (s *Store) Arrive(ctx context.Context, user, ticket int64, p Position, x *Time, watch bool, author string) error {
	return s.edit(ctx, ticket, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, "DELETE FROM trips WHERE user_id = ? AND ticket_id = ?", user, ticket)); err != nil {
			return err
		}
		if p.Name != "" {
			id := p.ID
			if id == 0 {
				var err error
				if id, err = savePosition(ctx, tx, p); err != nil {
					return err
				}
			}
			if x != nil {
				x.PositionID = id
				if _, err := insertTime(ctx, tx, *x); err != nil {
					return err
				}
			}
		}
		if watch {
			if err := s.startWatch(ctx, tx, user, ticket, 0); err != nil {
				return err
			}
		}
		return s.begin(ctx, tx, ticket, author)
	})
}
