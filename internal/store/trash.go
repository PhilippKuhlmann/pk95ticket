package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// TrashDays is how long a deleted ticket can be brought back.
const TrashDays = 30

// Trashed is a deleted ticket. All its rows are taken out of their tables and lie here in one piece: so
// no list, no report and no portal can show it by mistake.
type Trashed struct {
	ID       int64  `json:"id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Customer string `json:"customer"`
	Author   string `json:"author"` // who deleted it
	Deleted  int64  `json:"deleted"`
	Until    int64  `json:"until"`
}

// itself is the ticket and those merged into it.
const itself = "(SELECT id FROM tickets WHERE id = ?1 OR merged_into = ?1)"

// theirRows are the rows that belong to a ticket, those others point to first.
var theirRows = []struct{ table, where string }{
	{"tickets", "id = ?1 OR merged_into = ?1 ORDER BY id <> ?1, id"},
	{"events", "ticket_id IN " + itself + " ORDER BY id"},
	{"chat", "event_id IN (SELECT id FROM events WHERE ticket_id IN " + itself + ") ORDER BY id"},
	{"files", "ticket_id IN " + itself + " ORDER BY id"},
	{"mentions", "event_id IN (SELECT id FROM events WHERE ticket_id IN " + itself + ") ORDER BY id"},
	{"positions", "ticket_id IN " + itself + " ORDER BY id"},
	{"times", "position_id IN (SELECT id FROM positions WHERE ticket_id IN " + itself + ") ORDER BY id"},
	{"ticket_materials", "ticket_id IN " + itself + " ORDER BY id"},
	{"reports", "ticket_id IN " + itself + " ORDER BY id"},
	{"tasks", "ticket_id IN " + itself + " ORDER BY id"},
	{"appointments", "ticket_id IN " + itself + " ORDER BY id"},
	{"sent", "ticket_id IN " + itself + " ORDER BY id"},
	{"watches", "ticket_id IN " + itself + " ORDER BY id"},
	{"watch_spans", "watch_id IN (SELECT id FROM watches WHERE ticket_id IN " + itself + ") ORDER BY id"},
	{"no_times", "ticket_id IN " + itself},
	{"suggestions", "ticket_id IN " + itself},
	{"links", "a IN " + itself + " OR b IN " + itself},
	{"ticket_after", "ticket_id IN " + itself + " OR after_id IN " + itself},
}

// pointTo are tables that only mention the ticket and stay; they find it again when it comes back.
var pointTo = []string{"mails", "ai_log"}

// notKept is gone with the ticket: what was still to be sent, a way there, which alert it was about.
var notKept = []string{"notices", "trips", "alerts"}

type parcel struct {
	Tables map[string][]map[string]any `json:"tables"`
	Points map[string][]int64          `json:"points"`
}

func scanTrashed(row func(...any) error, t *Trashed) error {
	err := row(&t.ID, &t.Number, &t.Title, &t.Customer, &t.Author, &t.Deleted)
	t.Until = t.Deleted + TrashDays*24*3600
	return err
}

func scanID(row func(...any) error, v *int64) error    { return row(v) }
func scanText(row func(...any) error, v *string) error { return row(v) }

// Trash lists the deleted tickets, the latest first.
func (s *Store) Trash(ctx context.Context) ([]Trashed, error) {
	return list(ctx, s.db, scanTrashed, "SELECT ticket_id, number, title, customer, author, deleted FROM trash ORDER BY deleted DESC, ticket_id DESC")
}

// DeleteTicket puts a ticket with everything on it into the trash. What the AI was told about it is gone
// at once. A billed ticket stays, and its number is never used again.
func (s *Store) DeleteTicket(ctx context.Context, id int64, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, id); err != nil {
			return err
		}
		t, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ?", id)
		if err != nil {
			return err
		}
		now := s.now().Unix()
		if _, err := tx.ExecContext(ctx, "UPDATE watch_spans SET end = ?2 WHERE end IS NULL AND watch_id IN (SELECT id FROM watches WHERE ticket_id = ?1)", id, now); err != nil {
			return err // nobody measures time in the trash
		}
		p := parcel{Tables: map[string][]map[string]any{}, Points: map[string][]int64{}}
		for _, r := range theirRows {
			if p.Tables[r.table], err = rowsOf(ctx, tx, "SELECT * FROM "+r.table+" WHERE "+r.where, id); err != nil {
				return err
			}
		}
		for _, table := range pointTo {
			if p.Points[table], err = list(ctx, tx, scanID, "SELECT id FROM "+table+" WHERE ticket_id = ?", id); err != nil {
				return err
			}
		}
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO trash (ticket_id, number, title, customer, author, deleted, data) VALUES (?,?,?,?,?,?,?)",
			id, t.Number, t.Title, t.Customer, author, now, string(data)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM ai_texts WHERE call_id IN (SELECT id FROM ai_log WHERE ticket_id = ?1 OR mail_id IN (SELECT id FROM mails WHERE ticket_id = ?1))", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('ticket.last', (SELECT MAX(id) FROM tickets))
			ON CONFLICT (key) DO UPDATE SET value = MAX(CAST(value AS INTEGER), CAST(excluded.value AS INTEGER))`); err != nil {
			return err
		}
		if err := changed(tx.ExecContext(ctx, "DELETE FROM tickets WHERE id = ?", id)); err != nil {
			return err
		}
		return s.follow(ctx, tx)
	})
}

// rowsOf reads whole rows, whatever columns there are.
func rowsOf(ctx context.Context, q querier, query string, args ...any) ([]map[string]any, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		values, into := make([]any, len(names)), make([]any, len(names))
		for i := range values {
			into[i] = &values[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, name := range names {
			if raw, ok := values[i].([]byte); ok { // JSON has no bytes
				row[name] = map[string]any{"base64": base64.StdEncoding.EncodeToString(raw)}
			} else {
				row[name] = values[i]
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func readParcel(data string) (p parcel, err error) {
	d := json.NewDecoder(strings.NewReader(data))
	d.UseNumber() // a float would round large numbers
	if err = d.Decode(&p); err != nil {
		return p, err
	}
	for _, rows := range p.Tables {
		for _, row := range rows {
			for name, v := range row {
				switch v := v.(type) {
				case json.Number:
					if n, err := v.Int64(); err == nil {
						row[name] = n
					} else if f, err := v.Float64(); err == nil {
						row[name] = f
					}
				case map[string]any:
					text, _ := v["base64"].(string)
					if row[name], err = base64.StdEncoding.DecodeString(text); err != nil {
						return p, err
					}
				}
			}
		}
	}
	return p, nil
}

// shape is what a table looks like today; the parcel may be of an older version.
type shape struct {
	optional map[string]bool // every column, and whether it may be empty
	foreign  map[string]struct{ table, column string }
	numbered bool // has an id of its own
}

func shapeOf(ctx context.Context, q querier, table string) (s shape, err error) {
	s = shape{optional: map[string]bool{}, foreign: map[string]struct{ table, column string }{}}
	columns, err := rowsOf(ctx, q, `SELECT name, "notnull" AS must, pk FROM pragma_table_info(?)`, table)
	if err != nil {
		return s, err
	}
	for _, c := range columns {
		name := c["name"].(string)
		s.optional[name] = c["must"].(int64) == 0 && c["pk"].(int64) == 0
		s.numbered = s.numbered || name == "id"
	}
	keys, err := rowsOf(ctx, q, `SELECT "from" AS name, "table" AS parent, "to" AS key FROM pragma_foreign_key_list(?)`, table)
	for _, k := range keys {
		s.foreign[k["name"].(string)] = struct{ table, column string }{k["parent"].(string), k["key"].(string)}
	}
	return s, err
}

// Restore brings a ticket back from the trash, with its number and everything that was on it.
func (s *Store) Restore(ctx context.Context, id int64, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var data string
		if err := tx.QueryRowContext(ctx, "SELECT data FROM trash WHERE ticket_id = ?", id).Scan(&data); err != nil {
			return missing(err)
		}
		p, err := readParcel(data)
		if err != nil {
			return err
		}
		// the ticket keeps its id; that of a time or a note may belong to another one by now
		now := map[string]map[int64]int64{}
		for _, r := range theirRows {
			look, err := shapeOf(ctx, tx, r.table)
			if err != nil {
				return err
			}
			now[r.table] = map[int64]int64{}
			for _, row := range p.Tables[r.table] {
				if err := putBack(ctx, tx, r.table, look, row, now); err != nil {
					return fmt.Errorf("%s: %w", r.table, err)
				}
			}
		}
		// columns that point to a row without saying so
		for _, e := range p.Tables["events"] {
			for _, name := range []string{"chat_summed", "chat_solved"} {
				if old, _ := e[name].(int64); old != 0 {
					if _, err := tx.ExecContext(ctx, "UPDATE events SET "+name+" = ? WHERE id = ?", now["chat"][old], now["events"][e["id"].(int64)]); err != nil {
						return err
					}
				}
			}
		}
		for _, t := range p.Tables["tickets"] {
			if old, _ := t["reminded"].(int64); old != 0 {
				if _, err := tx.ExecContext(ctx, "UPDATE tickets SET reminded = ? WHERE id = ?", now["events"][old], t["id"]); err != nil {
					return err
				}
			}
		}
		for _, table := range pointTo {
			for _, row := range p.Points[table] {
				if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET ticket_id = ? WHERE id = ? AND ticket_id IS NULL", id, row); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM trash WHERE ticket_id = ?", id); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: "Aus dem Papierkorb zurückgeholt"}); err != nil {
			return err
		}
		return s.follow(ctx, tx)
	})
}

// putBack inserts one row. What it points to outside of the ticket may be gone meanwhile: then the
// column stays empty, or the row is left out if it makes no sense without.
func putBack(ctx context.Context, tx *sql.Tx, table string, look shape, row map[string]any, now map[string]map[int64]int64) error {
	var names, marks []string
	var values []any
	for _, name := range slices.Sorted(maps.Keys(row)) {
		v := row[name]
		optional, known := look.optional[name]
		if !known || (name == "id" && table != "tickets") {
			continue
		}
		if to, ok := look.foreign[name]; ok && v != nil {
			ref, _ := v.(int64)
			there := false
			if inside, own := now[to.table]; own && to.table != "tickets" {
				if v = inside[ref]; inside[ref] != 0 {
					there = true
				}
			} else if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+to.table+" WHERE "+to.column+" = ?)", v).Scan(&there); err != nil {
				return err
			}
			if !there {
				if v = nil; !optional {
					return nil
				}
			}
		}
		names, marks, values = append(names, `"`+name+`"`), append(marks, "?"), append(values, v)
	}
	res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO "+table+" ("+strings.Join(names, ",")+") VALUES ("+strings.Join(marks, ",")+")", values...)
	if err != nil || !look.numbered {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, errors.New("a row could not be brought back"))
	}
	made, err := res.LastInsertId()
	old, _ := row["id"].(int64)
	now[table][old] = made
	return err
}

// Purge removes tickets from the trash for good, with their files: one, or (0) all that were deleted before a time.
func (s *Store) Purge(ctx context.Context, id, before int64) error {
	var paths []string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		where, arg := "ticket_id = ?", id
		if id == 0 {
			where, arg = "deleted < ?", before
		}
		all, err := list(ctx, tx, scanText, "SELECT data FROM trash WHERE "+where, arg)
		if err != nil {
			return err
		}
		if id != 0 && len(all) == 0 {
			return ErrNotFound
		}
		for _, data := range all {
			p, err := readParcel(data)
			if err != nil {
				return err
			}
			for _, f := range p.Tables["files"] {
				if path, _ := f["path"].(string); path != "" {
					paths = append(paths, path)
				}
			}
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM trash WHERE "+where, arg)
		return err
	})
	if err == nil {
		s.dropFiles(paths)
	}
	return err
}

// EmptyTrash forgets what has been in the trash for too long.
func (s *Store) EmptyTrash(ctx context.Context) error {
	return s.Purge(ctx, 0, s.now().AddDate(0, 0, -TrashDays).Unix())
}
