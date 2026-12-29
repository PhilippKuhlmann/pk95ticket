package store

import (
	"cmp"
	"context"
	"database/sql/driver"
	"slices"
	"strings"
	"unicode"

	"modernc.org/sqlite"
)

// fold makes a text comparable: SQLite itself only knows that a is A, not that ä is Ä.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case string:
			return strings.ToLower(v), nil
		case []byte:
			return strings.ToLower(string(v)), nil
		}
		return args[0], nil
	})
}

// Place is where in a ticket something was found.
type Place struct {
	Kind    string `json:"kind"` // description, note, mail, portal, reply, event, ai, chat, time, task, material or file
	Text    string `json:"text"` // the part around it
	Created int64  `json:"created"`
}

// Hit is a ticket in which something was found.
type Hit struct {
	Ticket Ticket  `json:"ticket"`
	Places []Place `json:"places"` // none: number, title, customer or contact say it
}

// Found is what a search brings.
type Found struct {
	Customers []Customer `json:"customers"`
	Projects  []Project  `json:"projects"`
	Tickets   []Hit      `json:"tickets"`
	Mails     []Mail     `json:"mails"` // that are no ticket
	More      bool       `json:"more"`  // there are more tickets
}

const (
	maxHits   = 30
	maxPlaces = 3
	maxFound  = 1500 // texts that are looked through for the best ones
)

// everything are all texts of tickets that people write or read.
const everything = `(SELECT id AS ticket_id, 'description' AS kind, description AS text, created FROM tickets
	UNION ALL SELECT ticket_id, kind, text, created FROM events
	UNION ALL SELECT e.ticket_id, 'chat', m.text, m.created FROM chat m JOIN events e ON e.id = m.event_id
	UNION ALL SELECT p.ticket_id, 'time', x.note, CAST(strftime('%s', x.day) AS INTEGER) FROM times x JOIN positions p ON p.id = x.position_id
	UNION ALL SELECT ticket_id, 'time', name || ' ' || note, 0 FROM positions
	UNION ALL SELECT ticket_id, 'task', text, COALESCE(done,0) FROM tasks
	UNION ALL SELECT ticket_id, 'material', number || ' ' || name || ' ' || note, 0 FROM ticket_materials
	UNION ALL SELECT ticket_id, 'file', name, created FROM files)`

const ticketHead = "t.number || ' ' || t.title || ' ' || COALESCE(c.name,'') || ' ' || t.contact || ' ' || t.email || ' ' || t.phone"

// customerText is what a customer is found by, those one can talk to included.
const customerText = `name || ' ' || number || ' ' || contact || ' ' || email || ' ' || phone || ' ' || street || ' ' || zip || ' ' || city || ' ' || note
		|| ' ' || COALESCE((SELECT GROUP_CONCAT(p.name || ' ' || p.role || ' ' || p.email || ' ' || p.phone, ' ') FROM persons p WHERE p.customer_id = customers.id),'')`

// CustomerHit is a customer to choose from.
type CustomerHit struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Number string `json:"number"`
	City   string `json:"city"`
	Person string `json:"person"` // who was found, "" = the customer itself
}

// FindCustomers finds customers by what somebody types, the best first. Without words these are the ones
// that had something to do last.
func (s *Store) FindCustomers(ctx context.Context, query string, limit int) ([]CustomerHit, error) {
	scan := func(row func(...any) error, h *CustomerHit) error {
		return row(&h.ID, &h.Name, &h.Number, &h.City, &h.Person)
	}
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return list(ctx, s.db, scan, `SELECT id, name, number, city, '' FROM customers WHERE archived = 0
			ORDER BY (SELECT COALESCE(MAX(t.updated),0) FROM tickets t WHERE t.customer_id = customers.id) DESC, id DESC LIMIT ?`, limit)
	}
	where, args := words("WHERE archived = 0", nil, query, customerText)
	begin := strings.Join(terms, " ")
	args = append([]any{terms[0], terms[0]}, args...)
	return list(ctx, s.db, scan, `SELECT id, name, number, city, CASE WHEN instr(fold(name || ' ' || number || ' ' || city), ?) > 0 THEN '' ELSE
			COALESCE((SELECT p.name FROM persons p WHERE p.customer_id = customers.id AND instr(fold(p.name || ' ' || p.role || ' ' || p.email || ' ' || p.phone), ?) > 0 ORDER BY p.id LIMIT 1), contact) END
		FROM customers `+where+` ORDER BY fold(number) = ? DESC, instr(fold(name), ?) = 1 DESC, instr(fold(name), ?) = 0, name COLLATE NOCASE LIMIT ?`,
		append(args, begin, begin, terms[0], limit)...)
}

// Search looks through everything. Each word has to be in the text or in the head of its ticket, so
// "sommer toner" finds the toner in a note at this customer. mails: also those that are no ticket.
func (s *Store) Search(ctx context.Context, query string, mails bool) (*Found, error) {
	out := &Found{Customers: []Customer{}, Projects: []Project{}, Tickets: []Hit{}, Mails: []Mail{}}
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return out, nil
	}
	var err error
	where, args := words("WHERE 1=1", nil, query, customerText)
	if out.Customers, err = list(ctx, s.db, scanCustomer, "SELECT "+customerColumns+" FROM customers "+where+" ORDER BY archived, name COLLATE NOCASE LIMIT 10", args...); err != nil {
		return nil, err
	}

	if out.Projects, err = s.Projects(ctx, "all", query, 0); err != nil {
		return nil, err
	}
	out.Projects = out.Projects[:min(len(out.Projects), 10)]

	type text struct {
		ticket int64
		Place
	}
	where, args = words("WHERE t.merged_into IS NULL AND s.text <> ''", nil, query, ticketHead+" || ' ' || s.text")
	var either []string
	for _, w := range terms {
		either = append(either, "instr(fold(s.text), ?) > 0")
		args = append(args, w)
	}
	texts, err := list(ctx, s.db, func(row func(...interface{}) error, v *text) error {
		return row(&v.ticket, &v.Kind, &v.Text, &v.Created)
	},
		"SELECT t.id, s.kind, s.text, s.created FROM "+everything+" s JOIN tickets t ON t.id = s.ticket_id LEFT JOIN customers c ON c.id = t.customer_id "+where+
			" AND ("+strings.Join(either, " OR ")+") ORDER BY t.updated DESC, s.created DESC LIMIT ?", append(args, maxFound)...)
	if err != nil {
		return nil, err
	}
	where, args = words("WHERE t.merged_into IS NULL", nil, query, ticketHead)
	heads, err := list(ctx, s.db, scanTicket, ticketSelect+where+" ORDER BY t.status = 'done', t.updated DESC LIMIT ?", append(args, maxHits+1)...)
	if err != nil {
		return nil, err
	}
	places, order := map[int64][]Place{}, []int64{}
	for _, v := range texts {
		if places[v.ticket] == nil {
			order = append(order, v.ticket)
		}
		if len(places[v.ticket]) < maxPlaces {
			v.Place.Text = around(v.Place.Text, terms)
			places[v.ticket] = append(places[v.ticket], v.Place)
		}
	}
	for _, t := range heads {
		out.Tickets = append(out.Tickets, Hit{Ticket: t, Places: append([]Place{}, places[t.ID]...)})
	}
	for _, id := range order {
		if len(out.Tickets) > maxHits {
			break
		}
		if slices.ContainsFunc(out.Tickets, func(h Hit) bool { return h.Ticket.ID == id }) {
			continue
		}
		t, err := s.Ticket(ctx, id)
		if err != nil {
			return nil, err
		}
		out.Tickets = append(out.Tickets, Hit{Ticket: *t, Places: places[id]})
	}
	if len(out.Tickets) > maxHits {
		out.Tickets, out.More = out.Tickets[:maxHits], true
	}
	if mails {
		where, args = words("WHERE ticket_id IS NULL", nil, query, "subject || ' ' || from_name || ' ' || from_email || ' ' || text")
		out.Mails, err = list(ctx, s.db, scanMail, mailSelect+where+" ORDER BY received DESC, id DESC LIMIT 10", args...)
	}
	return out, err
}

const window = 90 // characters on both sides of the first word found

// around cuts out of a text what is around the first of the words.
func around(text string, terms []string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	low := make([]rune, len(runes)) // rune by rune, so that the places stay the same
	for i, r := range runes {
		low[i] = unicode.ToLower(r)
	}
	at := len(runes)
	for _, w := range terms {
		if i := strings.Index(string(low), w); i >= 0 {
			at = min(at, len([]rune(string(low)[:i])))
		}
	}
	if at == len(runes) {
		at = 0
	}
	from, to := max(0, at-window), min(len(runes), at+window*2)
	part := string(runes[from:to])
	return cmp.Or(map[bool]string{true: "… "}[from > 0], "") + part + cmp.Or(map[bool]string{true: " …"}[to < len(runes)], "")
}
