package store

import "context"

// AICall is one call of the AI. The log says what it was for and what it cost, but not what was
// asked or answered.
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
	Cost     *int64 `json:"cost"` // billionths of a euro without VAT, null = unknown
}

// AddAICall writes a call to the log.
func (s *Store) AddAICall(ctx context.Context, c AICall) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO ai_log (created, task, model, user_id, ticket_id, mail_id, input, cached, output, duration, error, cost)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, s.now().Unix(), c.Task, c.Model, null(c.UserID), null(c.TicketID), null(c.MailID), c.Input, c.Cached, c.Output, c.Duration, c.Error, c.Cost)
	return err
}

// AIFilter narrows the log: from and to are times, task "" = all.
type AIFilter struct {
	From, To int64 // To is not part of it
	Task     string
}

const aiWhere = " WHERE l.created >= ? AND l.created < ? AND (? = '' OR l.task = ?)"

func (f AIFilter) args() []any { return []any{f.From, f.To, f.Task, f.Task} }

// AICalls lists the calls, newest first. A mail leads to the ticket it became later.
func (s *Store) AICalls(ctx context.Context, f AIFilter, limit int) ([]AICall, error) {
	return list(ctx, s.db, func(row func(...any) error, c *AICall) error {
		err := row(&c.ID, &c.Created, &c.Task, &c.Model, &c.UserID, &c.User, &c.TicketID, &c.MailID, &c.Subject, &c.Input, &c.Cached, &c.Output, &c.Duration, &c.Error, &c.Cost)
		if c.TicketID != 0 {
			c.Number = Number(c.TicketID)
		}
		return err
	}, `SELECT l.id, l.created, l.task, l.model, COALESCE(l.user_id,0), COALESCE(u.name,''), COALESCE(l.ticket_id, m.ticket_id, 0), COALESCE(l.mail_id,0),
		COALESCE(m.subject,''), l.input, l.cached, l.output, l.duration, l.error, l.cost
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
