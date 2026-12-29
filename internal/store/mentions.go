package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"unicode"
)

// Mention is a note in which somebody was addressed.
type Mention struct {
	ID       int64  `json:"id"`
	TicketID int64  `json:"ticket_id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Text     string `json:"text"`
	Created  int64  `json:"created"`
}

// Mentioned finds who is meant by @Name in a text: by login, by the whole name, or by the first name
// if only one has it.
func Mentioned(text string, users []User) (out []User) {
	type call struct {
		name string
		user User
	}
	firsts := map[string]int{}
	first := func(u User) string { f, _, _ := strings.Cut(strings.ToLower(u.Name), " "); return f }
	for _, u := range users {
		if u.Active {
			firsts[first(u)]++
		}
	}
	var calls []call
	for _, u := range users {
		if !u.Active {
			continue
		}
		calls = append(calls, call{strings.ToLower(u.Name), u}, call{strings.ToLower(u.Login), u})
		if firsts[first(u)] == 1 {
			calls = append(calls, call{first(u), u})
		}
	}
	// the longest first: "@Anna Berg" is not Anna
	slices.SortStableFunc(calls, func(a, b call) int { return cmp.Compare(len(b.name), len(a.name)) })
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	before := ' '
	for i, r := range text {
		if r == '@' && !word(before) { // not in the middle of a mail address
			rest := strings.ToLower(text[i+1:])
			for _, c := range calls {
				after, ok := strings.CutPrefix(rest, c.name)
				if !ok || c.name == "" {
					continue
				}
				if next := []rune(after); len(next) > 0 && word(next[0]) {
					continue
				}
				if !slices.ContainsFunc(out, func(u User) bool { return u.ID == c.user.ID }) {
					out = append(out, c.user)
				}
				break
			}
		}
		before = r
	}
	return out
}

// AddNoteTo adds a note and tells those who are addressed in it. It returns their names.
func (s *Store) AddNoteTo(ctx context.Context, ticket int64, author User, text string) (told []string, err error) {
	users, err := s.Users(ctx)
	if err != nil {
		return nil, err
	}
	told = []string{}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := s.addEvent(ctx, tx, ticket, Event{Kind: "note", Author: author.Name, Text: text}); err != nil {
			return err
		}
		for _, u := range Mentioned(text, users) {
			if u.ID == author.ID {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO mentions (event_id, user_id) SELECT MAX(id), ? FROM events WHERE ticket_id = ?", u.ID, ticket); err != nil {
				return err
			}
			if err := s.addNotice(ctx, tx, NoticeMention, ticket, u.Name); err != nil {
				return err
			}
			told = append(told, u.Name)
		}
		return nil
	})
	return told, err
}

// Mentions are those a user has not seen yet, the latest first.
func (s *Store) Mentions(ctx context.Context, user int64) ([]Mention, error) {
	return list(ctx, s.db, func(row func(...any) error, m *Mention) error {
		err := row(&m.ID, &m.TicketID, &m.Title, &m.Author, &m.Text, &m.Created)
		m.Number = Number(m.TicketID)
		return err
	}, `SELECT m.id, t.id, t.title, e.author, e.text, e.created FROM mentions m JOIN events e ON e.id = m.event_id JOIN tickets t ON t.id = e.ticket_id
		WHERE m.user_id = ? AND m.seen = 0 ORDER BY m.id DESC LIMIT 50`, user)
}

// SeeMentions notes that a user has seen those of a ticket, 0 = all.
func (s *Store) SeeMentions(ctx context.Context, user, ticket int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE mentions SET seen = 1 WHERE user_id = ?1 AND seen = 0 AND (?2 = 0 OR event_id IN (SELECT id FROM events WHERE ticket_id = ?2))", user, ticket)
	return err
}
