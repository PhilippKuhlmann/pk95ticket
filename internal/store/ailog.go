package store

import (
	"context"
	"database/sql"
	"time"
)

// AIText is what was asked and answered. It is full of what customers wrote, so it goes after some
// days, and with its ticket.
type AIText struct {
	Rules    string `json:"rules"`
	Question string `json:"question"`
	Images   int    `json:"images"` // how many went along; they are not kept here
	Answer   string `json:"answer"`
}

// AICall is one call of the AI: what it was for, what came of it and what it cost.
type AICall struct {
	ID       int64  `json:"id"`
	Created  int64  `json:"created"`
	Task     string `json:"task"`
	Model    string `json:"model"`
	UserID   int64  `json:"user_id"` // 0 = nobody, the mailbox
	User     string `json:"user"`
	TicketID int64  `json:"ticket_id"`
	Number   string `json:"number"`
	MailID   int64  `json:"mail_id"`
	Subject  string `json:"subject"` // of the mail
	Input    int    `json:"input"`   // tokens, the cached ones included
	Cached   int    `json:"cached"`
	Output   int    `json:"output"`
	Duration int64  `json:"duration"` // milliseconds
	Error    string `json:"error"`
	Result   string `json:"result"` // for people, may be empty
	HasText  bool   `json:"has_text"`
	Cost     *int64 `json:"cost"` // billionths of a euro without VAT, null = unknown

	Text *AIText `json:"-"` // to be stored with it
}

// AddAICall writes a call to the log.
func (s *Store) AddAICall(ctx context.Context, c AICall) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		id, err := inserted(tx.ExecContext(ctx, `INSERT INTO ai_log (created, task, model, user_id, ticket_id, mail_id, input, cached, output, duration, error, result, cost)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, s.now().Unix(), c.Task, c.Model, null(c.UserID), null(c.TicketID), null(c.MailID), c.Input, c.Cached, c.Output, c.Duration, c.Error, c.Result, c.Cost))
		if err != nil || c.Text == nil {
			return err
		}
		set, err := s.settings(ctx, tx)
		if err != nil || set.AIKeep <= 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO ai_texts (call_id, rules, question, images, answer) VALUES (?,?,?,?,?)", id, c.Text.Rules, c.Text.Question, c.Text.Images, c.Text.Answer)
		return err
	})
}

// AIText returns what was asked and answered in a call, ErrNotFound if it is not kept (any more).
func (s *Store) AIText(ctx context.Context, call int64) (*AIText, error) {
	return one(ctx, s.db, func(row func(...any) error, v *AIText) error { return row(&v.Rules, &v.Question, &v.Images, &v.Answer) },
		"SELECT rules, question, images, answer FROM ai_texts WHERE call_id = ?", call)
}

// DropAITexts removes the questions and answers whose time is over.
func (s *Store) DropAITexts(ctx context.Context) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	before := s.now().Add(time.Second).Unix()
	if set.AIKeep > 0 {
		before = s.now().AddDate(0, 0, -set.AIKeep).Unix()
	}
	_, err = s.db.ExecContext(ctx, "DELETE FROM ai_texts WHERE call_id IN (SELECT id FROM ai_log WHERE created < ?)", before)
	return err
}

// AIFilter narrows the log: from and to are times, task "" and ticket 0 = all.
type AIFilter struct {
	From, To int64 // To is not part of it
	Task     string
	Ticket   int64
}

const aiWhere = ` WHERE l.created >= ? AND l.created < ? AND (? = '' OR l.task = ?)
	AND (? = 0 OR COALESCE(l.ticket_id, (SELECT x.ticket_id FROM mails x WHERE x.id = l.mail_id)) = ?)`

func (f AIFilter) args() []any { return []any{f.From, f.To, f.Task, f.Task, f.Ticket, f.Ticket} }

// AICalls lists the calls, newest first. A mail leads to the ticket it became later.
func (s *Store) AICalls(ctx context.Context, f AIFilter, limit int) ([]AICall, error) {
	return list(ctx, s.db, func(row func(...any) error, c *AICall) error {
		err := row(&c.ID, &c.Created, &c.Task, &c.Model, &c.UserID, &c.User, &c.TicketID, &c.MailID, &c.Subject, &c.Input, &c.Cached, &c.Output, &c.Duration, &c.Error, &c.Result, &c.HasText, &c.Cost, &c.Number)
		return err
	}, `SELECT l.id, l.created, l.task, l.model, COALESCE(l.user_id,0), COALESCE(u.name,''), COALESCE(l.ticket_id, m.ticket_id, 0), COALESCE(l.mail_id,0),
		COALESCE(m.subject,''), l.input, l.cached, l.output, l.duration, l.error, l.result, EXISTS (SELECT 1 FROM ai_texts z WHERE z.call_id = l.id), l.cost,
		COALESCE((SELECT t.number FROM tickets t WHERE t.id = COALESCE(l.ticket_id, m.ticket_id)),'')
		FROM ai_log l LEFT JOIN users u ON u.id = l.user_id LEFT JOIN mails m ON m.id = l.mail_id`+aiWhere+" ORDER BY l.created DESC, l.id DESC LIMIT ?",
		append(f.args(), limit)...)
}

// AISum adds up the calls of one task and model.
type AISum struct {
	Task    string `json:"task"`
	Model   string `json:"model"`
	Calls   int    `json:"calls"`
	Failed  int    `json:"failed"`
	Unknown int    `json:"unknown"` // calls without a known cost
	Input   int64  `json:"input"`
	Cached  int64  `json:"cached"`
	Output  int64  `json:"output"`
	Cost    int64  `json:"cost"`
}

// AISums adds up the log, the most expensive first.
func (s *Store) AISums(ctx context.Context, f AIFilter) ([]AISum, error) {
	return list(ctx, s.db, func(row func(...any) error, v *AISum) error {
		return row(&v.Task, &v.Model, &v.Calls, &v.Failed, &v.Unknown, &v.Input, &v.Cached, &v.Output, &v.Cost)
	}, `SELECT l.task, l.model, COUNT(*), SUM(l.error <> ''), SUM(l.cost IS NULL), SUM(l.input), SUM(l.cached), SUM(l.output), COALESCE(SUM(l.cost),0)
		FROM ai_log l`+aiWhere+" GROUP BY l.task, l.model ORDER BY 9 DESC, 3 DESC", f.args()...)
}
