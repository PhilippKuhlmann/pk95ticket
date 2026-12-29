package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
)

// SnoozeAfter in Ticket.Snooze: it rests until the tickets of its project it waits for are done. It is
// larger than any day, so the clock leaves it alone; everything else treats it like one that rests.
const SnoozeAfter = "after"

var (
	// ErrCircle: a ticket cannot wait for one that waits for it.
	ErrCircle = errors.New("tickets wait for each other")
	// ErrOtherProject: only tickets of one project wait for each other.
	ErrOtherProject = errors.New("ticket of another project")
)

// ProjectOrder says for each ticket of a project which ones come before it.
func (s *Store) ProjectOrder(ctx context.Context, project int64) (map[int64][]int64, error) {
	pairs, err := list(ctx, s.db, func(row func(...any) error, v *[2]int64) error { return row(&v[0], &v[1]) },
		"SELECT a.ticket_id, a.after_id FROM ticket_after a JOIN tickets t ON t.id = a.ticket_id JOIN tickets b ON b.id = a.after_id WHERE t.project_id = ? ORDER BY b.project_rank, b.id", project)
	out := map[int64][]int64{}
	for _, p := range pairs {
		out[p[0]] = append(out[p[0]], p[1])
	}
	return out, err
}

// SetAfter says which tickets have to be done before this one is. Until then it rests.
func (s *Store) SetAfter(ctx context.Context, ticket int64, after []int64, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := s.setAfter(ctx, tx, ticket, after, author); err != nil {
			return err
		}
		return s.follow(ctx, tx)
	})
}

// Sequence lets each of these tickets of a project wait for the one before it, or for none (off).
func (s *Store) Sequence(ctx context.Context, project int64, tickets []int64, off bool, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, id := range tickets { // the old order would stand in the way of the new one
			if _, err := tx.ExecContext(ctx, "DELETE FROM ticket_after WHERE ticket_id = ?1 AND EXISTS (SELECT 1 FROM tickets WHERE id = ?1 AND project_id = ?2)", id, project); err != nil {
				return err
			}
		}
		for i, id := range tickets {
			var in bool
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(project_id,0) = ? FROM tickets WHERE id = ?", project, id).Scan(&in); err != nil {
				return missing(err)
			}
			if !in {
				return ErrOtherProject
			}
			var before []int64
			if i > 0 && !off {
				before = tickets[i-1 : i]
			}
			if err := s.setAfter(ctx, tx, id, before, author); err != nil {
				return err
			}
		}
		return s.follow(ctx, tx)
	})
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *Store) setAfter(ctx context.Context, tx *sql.Tx, ticket int64, after []int64, author string) error {
	if err := unlocked(ctx, tx, ticket); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM ticket_after WHERE ticket_id = ?", ticket); err != nil {
		return err
	}
	after = slices.Compact(slices.Sorted(slices.Values(after)))
	for _, before := range after {
		var together, circle bool
		err := tx.QueryRowContext(ctx, `WITH RECURSIVE up(id) AS (SELECT ?2 UNION SELECT a.after_id FROM ticket_after a JOIN up ON a.ticket_id = up.id)
			SELECT COALESCE((SELECT project_id FROM tickets WHERE id = ?1) = b.project_id, 0), EXISTS (SELECT 1 FROM up WHERE id = ?1)
			FROM tickets b WHERE b.id = ?2 AND b.merged_into IS NULL`, ticket, before).Scan(&together, &circle)
		if err != nil {
			return missing(err)
		}
		if circle {
			return ErrCircle
		}
		if !together {
			return ErrOtherProject
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO ticket_after (ticket_id, after_id) VALUES (?,?)", ticket, before); err != nil {
			return err
		}
	}
	return s.restAfter(ctx, tx, ticket, author)
}

// restAfter lets a ticket rest if something before it is still open.
func (s *Store) restAfter(ctx context.Context, tx *sql.Tx, ticket int64, author string) error {
	open, err := list(ctx, tx, func(row func(...any) error, v *string) error { return row(v) },
		"SELECT b.title FROM ticket_after a JOIN tickets b ON b.id = a.after_id WHERE a.ticket_id = ? AND b.status <> 'done' ORDER BY b.project_rank, b.id", ticket)
	if err != nil || len(open) == 0 {
		return err
	}
	names := "„" + strings.Join(open, "“, „") + "“"
	res, err := tx.ExecContext(ctx, "UPDATE tickets SET snooze = ?1, snooze_note = ?2 WHERE id = ?3 AND status <> 'done' AND NOT (snooze = ?1 AND snooze_note = ?2)", SnoozeAfter, names, ticket)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	return s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: "Ruht, bis erledigt ist: " + names})
}

// follow wakes the tickets that wait for nothing any more, whatever the reason: the one before is done,
// deleted, merged, or in another project by now.
func (s *Store) follow(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM ticket_after WHERE NOT EXISTS
		(SELECT 1 FROM tickets a JOIN tickets b ON b.project_id = a.project_id WHERE a.id = ticket_after.ticket_id AND b.id = ticket_after.after_id)`); err != nil {
		return err
	}
	type next struct {
		id     int64
		before string
	}
	free, err := list(ctx, tx, func(row func(...any) error, v *next) error { return row(&v.id, &v.before) }, `SELECT t.id,
		COALESCE((SELECT b.title FROM ticket_after a JOIN tickets b ON b.id = a.after_id WHERE a.ticket_id = t.id ORDER BY b.done DESC, b.id DESC LIMIT 1),'')
		FROM tickets t WHERE t.snooze = ? AND NOT EXISTS (SELECT 1 FROM ticket_after a JOIN tickets b ON b.id = a.after_id WHERE a.ticket_id = t.id AND b.status <> 'done')`, SnoozeAfter)
	if err != nil {
		return err
	}
	for _, v := range free {
		text := "Wieder dran, es wartet auf nichts mehr"
		if v.before != "" {
			text = "Jetzt dran: „" + v.before + "“ ist erledigt"
		}
		if err := s.wake(ctx, tx, v.id, "PK95 Ticket", text); err != nil {
			return err
		}
		if v.before != "" {
			if err := s.addNotice(ctx, tx, NoticeWake, v.id, ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// Follow does it by the clock, for whatever changed a ticket without asking.
func (s *Store) Follow(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return s.follow(ctx, tx) })
}
