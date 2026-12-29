package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Span is a stretch a stopwatch ran, in unix seconds; End 0 = it still does.
type Span struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// Watch is a stopwatch: everybody can have one per ticket. A pause ends a span, going on starts
// the next.
type Watch struct {
	ID         int64  `json:"id"`
	UserID     int64  `json:"-"`
	TicketID   int64  `json:"ticket_id"`
	Number     string `json:"number"`
	Title      string `json:"title"`
	PositionID int64  `json:"position_id"` // the service it is for, 0 = chosen when it ends
	Service    string `json:"service"`     // what that is about
	Spans      []Span `json:"spans"`
	Running    bool   `json:"running"`
}

const watchSelect = `SELECT w.id, w.user_id, w.ticket_id, t.title, COALESCE(w.position_id,0), t.number, COALESCE(NULLIF(v.note,''), v.name, ''),
	(SELECT json_group_array(json_object('start', p.start, 'end', COALESCE(p.end,0))) FROM (SELECT * FROM watch_spans WHERE watch_id = w.id ORDER BY start, id) p)
	FROM watches w JOIN tickets t ON t.id = w.ticket_id LEFT JOIN positions v ON v.id = w.position_id `

func scanWatch(row func(...any) error, w *Watch) error {
	var spans string
	if err := row(&w.ID, &w.UserID, &w.TicketID, &w.Title, &w.PositionID, &w.Number, &w.Service, &spans); err != nil {
		return err
	}
	err := json.Unmarshal([]byte(spans), &w.Spans)
	for _, p := range w.Spans {
		w.Running = w.Running || p.End == 0
	}
	return err
}

// Watches lists the stopwatches of a user.
func (s *Store) Watches(ctx context.Context, user int64) ([]Watch, error) {
	return list(ctx, s.db, scanWatch, watchSelect+"WHERE w.user_id = ? ORDER BY w.id", user)
}

// Watch returns one of a user's; those of others do not exist for them.
func (s *Store) Watch(ctx context.Context, id, user int64) (*Watch, error) {
	return one(ctx, s.db, scanWatch, watchSelect+"WHERE w.id = ? AND w.user_id = ?", id, user)
}

// StartWatch starts the stopwatch of a service, or that of the whole ticket (position 0), or lets a paused
// one go on: there is one for each. The others of this person
// pause, unless the settings allow several at the same time.
func (s *Store) StartWatch(ctx context.Context, user, ticket, position int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		return s.startWatch(ctx, tx, user, ticket, position)
	})
}

func (s *Store) startWatch(ctx context.Context, tx *sql.Tx, user, ticket, position int64) error {
	set, err := s.settings(ctx, tx)
	if err != nil {
		return err
	}
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM watches WHERE user_id = ? AND ticket_id = ? AND position_id IS ? ORDER BY id LIMIT 1", user, ticket, null(position)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		id, err = inserted(tx.ExecContext(ctx, "INSERT INTO watches (user_id, ticket_id, position_id) VALUES (?,?,?)", user, ticket, null(position)))
	}
	if err != nil {
		return err
	}
	if !set.WatchMany {
		if _, err := tx.ExecContext(ctx, "UPDATE watch_spans SET end = ? WHERE end IS NULL AND watch_id IN (SELECT id FROM watches WHERE user_id = ? AND id <> ?)", s.now().Unix(), user, id); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO watch_spans (watch_id, start) SELECT ?1, ?2
		WHERE NOT EXISTS (SELECT 1 FROM watch_spans WHERE watch_id = ?1 AND end IS NULL)`, id, s.now().Unix())
	return err
}

// PauseWatch pauses a stopwatch.
func (s *Store) PauseWatch(ctx context.Context, id, user int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE watch_spans SET end = ? WHERE end IS NULL AND watch_id IN (SELECT id FROM watches WHERE id = ? AND user_id = ?)", s.now().Unix(), id, user)
	return err
}

// DropWatch throws a stopwatch away, its time is not recorded.
func (s *Store) DropWatch(ctx context.Context, id, user int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM watches WHERE id = ? AND user_id = ?", id, user))
}

// SaveWatch records the times of a stopwatch and ends it, in one step. With position.ID 0 the
// service is added to the ticket.
func (s *Store) SaveWatch(ctx context.Context, w Watch, position Position, times []Time, author string) error {
	return s.edit(ctx, w.TicketID, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, "DELETE FROM watches WHERE id = ?", w.ID)); err != nil {
			return err // somebody saved it a moment ago
		}
		id := position.ID
		if id == 0 {
			var err error
			if id, err = savePosition(ctx, tx, position); err != nil {
				return err
			}
		}
		for _, x := range times {
			x.PositionID = id
			if _, err := insertTime(ctx, tx, x); err != nil {
				return err
			}
		}
		return s.begin(ctx, tx, w.TicketID, author)
	})
}
