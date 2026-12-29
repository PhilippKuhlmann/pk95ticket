package store

import (
	"context"
	"strings"
	"time"
)

// Hint is what somebody seems to have done in a gap, by the traces it left in a ticket. It is only
// offered to that person: nothing is recorded by itself, and nobody else gets to see it.
type Hint struct {
	TicketID int64  `json:"ticket_id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Customer string `json:"customer"`
	From     int    `json:"from"` // minutes since midnight
	To       int    `json:"to"`
	At       int    `json:"at"`   // of the first trace
	What     string `json:"what"` // what it was
	More     int    `json:"more"` // further traces
	Note     string `json:"note"` // what may stand on the report, "" = the person knows better
}

const (
	hintBefore = 15 // minutes: a trace is left at the end of what it is about
	hintAfter  = 5
	hintApart  = 60 // traces of one ticket further apart are two pieces of work
	maxHints   = 6  // in one gap
)

type trace struct {
	Hint
	kind string
	made int64
}

// Hints adds to the gaps of these days what the user did in them. The days have to be the user's own.
func (s *Store) Hints(ctx context.Context, user User, days []Workday) error {
	if len(days) == 0 {
		return nil
	}
	// the history knows people by their names only
	var same int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE name = ?", user.Name).Scan(&same); err != nil || same != 1 {
		return err
	}
	here := s.now().Location()
	first, err := time.ParseInLocation(time.DateOnly, days[0].Day, here)
	if err != nil {
		return err
	}
	last, err := time.ParseInLocation(time.DateOnly, days[len(days)-1].Day, here)
	if err != nil {
		return err
	}
	traces, err := list(ctx, s.db, func(row func(...any) error, v *trace) error {
		return row(&v.TicketID, &v.Number, &v.Title, &v.Customer, &v.kind, &v.What, &v.made)
	}, `SELECT t.id, t.number, t.title, COALESCE(c.name,''), x.kind, x.text, x.created FROM (
			SELECT ticket_id, kind, text, created FROM events WHERE author = ?1 AND kind IN ('note','reply','event') AND created >= ?2 AND created < ?3
			UNION ALL SELECT e.ticket_id, 'chat', '', m.created FROM chat m JOIN events e ON e.id = m.event_id WHERE m.author = ?1 AND m.own = 1 AND m.created >= ?2 AND m.created < ?3
			UNION ALL SELECT ticket_id, 'task', '', done FROM tasks WHERE author = ?1 AND done >= ?2 AND done < ?3
		) x JOIN tickets t ON t.id = x.ticket_id LEFT JOIN customers c ON c.id = t.customer_id
		WHERE t.billed IS NULL AND t.merged_into IS NULL ORDER BY x.created`, user.Name, first.Unix(), last.AddDate(0, 0, 1).Unix())
	if err != nil {
		return err
	}
	perDay := map[string][]trace{}
	for _, v := range traces {
		at := time.Unix(v.made, 0).In(here)
		v.At = at.Hour()*60 + at.Minute()
		switch v.kind {
		case "note":
			v.What = "Notiz geschrieben"
		case "reply":
			v.What, v.Note = "E-Mail geschrieben", "E-Mail beantwortet"
		case "chat":
			v.What, v.Note = "Lösung gesucht", "Fehler eingegrenzt"
		case "task":
			v.What = "Checkliste abgehakt"
		default:
			v.What, _, _ = strings.Cut(v.What, "\n")
			if short := []rune(v.What); len(short) > 60 {
				v.What = strings.TrimSpace(string(short[:60])) + " …"
			}
		}
		day := at.Format(time.DateOnly)
		perDay[day] = append(perDay[day], v)
	}
	for i := range days {
		for k := range days[i].Blocks {
			if b := &days[i].Blocks[k]; b.Kind == BlockGap {
				b.Hints = hintsIn(b.From, b.To, perDay[days[i].Day])
			}
		}
	}
	return nil
}

// hintsIn joins the traces between two minutes to pieces of work that do not overlap.
func hintsIn(from, to int, traces []trace) []Hint {
	var out []Hint
	ends := []int{} // the last trace of each
	for _, v := range traces {
		if v.At < from || v.At >= to {
			continue
		}
		if n := len(out) - 1; n >= 0 && out[n].TicketID == v.TicketID && v.At-ends[n] <= hintApart {
			ends[n] = v.At
			out[n].More++
			if out[n].Note == "" {
				out[n].Note = v.Note
			}
			continue
		}
		if len(out) == maxHints {
			break
		}
		out, ends = append(out, v.Hint), append(ends, v.At)
	}
	for i := range out {
		h := &out[i]
		h.From = max(from, (h.At-hintBefore)/5*5)
		if i > 0 {
			h.From = max(h.From, out[i-1].To)
		}
		h.To = min(to, (ends[i]+hintAfter+4)/5*5)
		if i+1 < len(out) {
			h.To = min(h.To, max(out[i+1].At, h.From+1)) // the next one has begun by then
		}
		h.To = max(h.To, min(to, h.From+5))
	}
	return out
}
