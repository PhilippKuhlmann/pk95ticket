package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// ChatMessage is a line of a conversation with the AI about how to solve a ticket. The conversation
// belongs to one entry of the history and goes with it.
type ChatMessage struct {
	ID      int64    `json:"id"`
	EventID int64    `json:"-"`
	Own     bool     `json:"own"` // of a person, not of the AI
	Author  string   `json:"author"`
	Text    string   `json:"text"`
	Created int64    `json:"created"`
	Options []string `json:"options"` // short answers to click on
	Files   []File   `json:"files"`   // what was shown to the AI with it
}

func scanChat(row func(...any) error, m *ChatMessage) error {
	var options string
	if err := row(&m.ID, &m.EventID, &m.Own, &m.Author, &m.Text, &m.Created, &options); err != nil {
		return err
	}
	return json.Unmarshal([]byte(options), &m.Options)
}

const chatSelect = "SELECT m.id, m.event_id, m.own, m.author, m.text, m.created, m.options FROM chat m "

// withFiles hands every message its files.
func withFiles(talk []ChatMessage, files []File) {
	for i := range talk {
		talk[i].Files = []File{}
		for _, f := range files {
			if f.ChatID != 0 && f.ChatID == talk[i].ID {
				talk[i].Files = append(talk[i].Files, f)
			}
		}
	}
}

func addChat(ctx context.Context, q querier, m ChatMessage) error {
	options, err := json.Marshal(append([]string{}, m.Options...))
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, "INSERT INTO chat (event_id, own, author, text, created, options) VALUES (?,?,?,?,?,?)", m.EventID, m.Own, m.Author, m.Text, m.Created, string(options))
	return err
}

// ChatHead is the first line of an entry that is a conversation. Until 0.9.0 it was oldChatHead, and
// the first answer stood only in the entry.
const (
	ChatHead    = "Lösungssuche mit der KI"
	oldChatHead = "Lösungsvorschlag der KI, bitte jeden Schritt prüfen"
)

// StartChat adds a conversation to the history, with the first answer of the AI.
func (s *Store) StartChat(ctx context.Context, ticket int64, author string, first ChatMessage) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, ticket, Event{Kind: "ai", Author: author, Text: ChatHead}); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT MAX(id) FROM events WHERE ticket_id = ?", ticket).Scan(&id); err != nil {
			return err
		}
		first.EventID, first.Author, first.Created = id, "KI", s.now().Unix()
		return addChat(ctx, tx, first)
	})
	return id, err
}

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
	if out, err = list(ctx, q, scanChat, chatSelect+"WHERE m.event_id = ? ORDER BY m.id", event); err != nil {
		return 0, nil, err
	}
	if len(out) > 0 {
		files, err := list(ctx, q, scanFile, fileSelect+"WHERE event_id = ? ORDER BY id", event)
		withFiles(out, files)
		return ticket, out, err
	}
	head, first, _ := strings.Cut(text, "\n\n")
	if head != oldChatHead {
		return 0, nil, ErrNotFound // a summary
	}
	return ticket, []ChatMessage{{EventID: event, Author: "KI", Text: first, Created: created, Files: []File{}}}, nil
}

// AddToChat adds a question with its files, and the answer.
func (s *Store) AddToChat(ctx context.Context, event int64, author, question string, uploads []Upload, answer ChatMessage) error {
	files, err := s.writeFiles(uploads)
	if err == nil {
		err = s.addToChat(ctx, event, author, question, files, answer)
	}
	if err != nil {
		s.dropFiles(pathsOf(files))
	}
	return err
}

func (s *Store) addToChat(ctx context.Context, event int64, author, question string, files []File, answer ChatMessage) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		ticket, old, err := chat(ctx, tx, event)
		if err != nil {
			return err
		}
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		now := s.now().Unix()
		add := []ChatMessage{{EventID: event, Own: true, Author: author, Text: question, Created: now}, {EventID: event, Author: "KI", Text: answer.Text, Options: answer.Options, Created: now}}
		if len(old) == 1 && old[0].ID == 0 { // the first line stood only in the entry so far
			add = append(old, add...)
		}
		for _, m := range add {
			if err := addChat(ctx, tx, m); err != nil {
				return err
			}
		}
		for _, f := range files {
			if _, err := tx.ExecContext(ctx, `INSERT INTO files (ticket_id, event_id, chat_id, name, mime, size, path, created)
				VALUES (?,?,(SELECT MAX(id) FROM chat WHERE event_id = ? AND own = 1),?,?,?,?,?)`, ticket, event, event, f.Name, f.Mime, f.Size, f.Path, now); err != nil {
				return err
			}
		}
		// whoever goes on asking has not solved it yet
		return s.chatChanged(ctx, tx, event, ticket, "chat_solved = 0")
	})
}

func (s *Store) chatChanged(ctx context.Context, tx *sql.Tx, event, ticket int64, set string, args ...any) error {
	if _, err := tx.ExecContext(ctx, "UPDATE events SET "+set+" WHERE id = ?", append(args, event)...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE tickets SET updated = ? WHERE id = ?", s.now().Unix(), ticket)
	return err
}

// SumUpChat stores what came of a conversation up to its message last. If somebody has said
// meanwhile that it is solved, or no longer, the text is out of date and not stored.
func (s *Store) SumUpChat(ctx context.Context, event, last, solved int64, text string) (stored bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		ticket, _, err := chat(ctx, tx, event)
		if err != nil {
			return err
		}
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		var now int64
		if err := tx.QueryRowContext(ctx, "SELECT chat_solved FROM events WHERE id = ?", event).Scan(&now); err != nil || now != solved {
			return err
		}
		stored = true
		return s.chatChanged(ctx, tx, event, ticket, "text = ?, chat_summed = ?", ChatHead+"\n\n"+text, last)
	})
	return stored && err == nil, err
}

// SolveChat notes that the latest answer of the AI solved the problem, or takes that back. The
// summary then says something else, so it is out of date.
func (s *Store) SolveChat(ctx context.Context, event int64, solved bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		ticket, talk, err := chat(ctx, tx, event)
		if err != nil {
			return err
		}
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		if len(talk) == 1 && talk[0].ID == 0 {
			if err := addChat(ctx, tx, talk[0]); err != nil {
				return err
			}
			if _, talk, err = chat(ctx, tx, event); err != nil {
				return err
			}
		}
		var last int64
		for _, m := range talk {
			if solved && !m.Own {
				last = m.ID
			}
		}
		return s.chatChanged(ctx, tx, event, ticket, "chat_solved = ?, chat_summed = 0", last)
	})
}

// chatNote is the summary in the text of an entry, "" if there is none.
func chatNote(text string) string {
	head, note, _ := strings.Cut(text, "\n\n")
	if head != ChatHead {
		return ""
	}
	return strings.TrimSpace(note)
}
