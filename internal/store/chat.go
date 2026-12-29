package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ChatMessage is a line of a conversation with the AI about how to solve a ticket. The conversation
// belongs to one entry of the history and goes with it.
type ChatMessage struct {
	ID      int64  `json:"id"`
	EventID int64  `json:"-"`
	Own     bool   `json:"own"` // of a person, not of the AI
	Author  string `json:"author"`
	Text    string `json:"text"`
	Created int64  `json:"created"`
}

func scanChat(row func(...any) error, m *ChatMessage) error {
	return row(&m.ID, &m.EventID, &m.Own, &m.Author, &m.Text, &m.Created)
}

const chatSelect = "SELECT m.id, m.event_id, m.own, m.author, m.text, m.created FROM chat m "

func addChat(ctx context.Context, q querier, m ChatMessage) error {
	_, err := q.ExecContext(ctx, "INSERT INTO chat (event_id, own, author, text, created) VALUES (?,?,?,?,?)", m.EventID, m.Own, m.Author, m.Text, m.Created)
	return err
}

// ChatHead is the first line of an entry that is a conversation; 0.7.1 wrote such entries too.
const ChatHead = "Lösungsvorschlag der KI, bitte jeden Schritt prüfen"

// Chat returns the conversation of an entry and its ticket.
func (s *Store) Chat(ctx context.Context, event int64) (ticket int64, out []ChatMessage, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		ticket, out, err = chat(ctx, tx, event)
		return err
	})
	return ticket, out, err
}

func chat(ctx context.Context, q querier, event int64) (ticket int64, out []ChatMessage, err error) {
	var text string
	var created int64
	err = q.QueryRowContext(ctx, "SELECT ticket_id, text, created FROM events WHERE id = ? AND kind = 'ai'", event).Scan(&ticket, &text, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, ErrNotFound
	}
	if err != nil {
		return 0, nil, err
	}
	if out, err = list(ctx, q, scanChat, chatSelect+"WHERE m.event_id = ? ORDER BY m.id", event); err != nil || len(out) > 0 {
		return ticket, out, err
	}
	head, first, _ := strings.Cut(text, "\n\n")
	if head != ChatHead {
		return 0, nil, ErrNotFound // a summary
	}
	return ticket, []ChatMessage{{EventID: event, Author: "KI", Text: first, Created: created}}, nil
}

// AddToChat adds a question and its answer.
func (s *Store) AddToChat(ctx context.Context, event int64, author, question, answer string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		ticket, old, err := chat(ctx, tx, event)
		if err != nil {
			return err
		}
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		now := s.now().Unix()
		add := []ChatMessage{{EventID: event, Own: true, Author: author, Text: question, Created: now}, {EventID: event, Author: "KI", Text: answer, Created: now}}
		if len(old) == 1 && old[0].ID == 0 { // the first line stood only in the entry so far
			add = append(old, add...)
		}
		for _, m := range add {
			if err := addChat(ctx, tx, m); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE tickets SET updated = ? WHERE id = ?", now, ticket)
		return err
	})
}
