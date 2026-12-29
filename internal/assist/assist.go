// Package assist is the one place through which the app uses the AI. It knows what the AI may be
// used for, picks the model, and writes every call with its cost to the log.
//
// A new use: a constant in store, an entry in Tasks, its prompt and parser in ai/tasks.go, and a
// method here that calls run.
package assist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/store"
)

// Task describes a use of the AI for the settings and the log.
type Task struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Text string `json:"text"`
	Hint string `json:"hint"` // an example of instructions for it

	Rules   string `json:"rules"`   // built in, may be replaced
	Fixed   string `json:"fixed"`   // may not
	Version string `json:"version"` // of the built-in rules
}

func init() {
	for i := range Tasks {
		sum := sha256.Sum256([]byte(Tasks[i].Rules))
		Tasks[i].Version = hex.EncodeToString(sum[:4])
	}
}

// KeepRules checks the replaced rules of a task before they are stored: what equals the built-in ones
// is none, and what is new or was looked at again belongs to the built-in version of today.
func KeepRules(id string, t, old store.AITask) store.AITask {
	for _, k := range Tasks {
		if k.ID != id {
			continue
		}
		t.Base = strings.TrimSpace(strings.ReplaceAll(t.Base, "\r\n", "\n"))
		switch {
		case t.Base == "" || t.Base == k.Rules:
			t.Base, t.BaseOf = "", ""
		case t.Base != old.Base || t.BaseOf == k.Version:
			t.BaseOf = k.Version
		default:
			t.BaseOf = old.BaseOf
		}
	}
	return t
}

// Tasks are all uses that can be switched on and off.
var Tasks = []Task{
	{ID: store.AIMail, Name: "E-Mail zum Ticket machen", Text: "Liest jede neue E-Mail im Postfach. An die KI gehen Absendername, Betreff, Text und Bilder, dazu die Namen deiner Leistungen.",
		Hint:  "Drucker sind bei uns immer Priorität Normal.\nSchreib den Namen des Programms an den Anfang des Titels.",
		Rules: ai.TicketRules, Fixed: ai.TicketFixed},
	{ID: store.AIAsk, Name: "Rückfragen vorschlagen", Text: "Prüft nach jeder E-Mail eines Kunden, ob Angaben fehlen, und legt dann eine fertige Rückfrage ins Ticket. Du schickst sie ab, änderst oder verwirfst sie. Läuft nur, wenn unter Postfach das Antworten eingerichtet ist. An die KI geht dasselbe wie beim Entwurf.",
		Hint:  "Frag bei Störungen immer nach der TeamViewer-ID.\nHöchstens drei Fragen.",
		Rules: ai.AskRules, Fixed: ai.AskFixed},
	{ID: store.AIReply, Name: "Antwort entwerfen", Text: "Auf Knopfdruck im Ticket. An die KI gehen Titel, Beschreibung, Schriftwechsel mit dem Kunden, die Bilder aus seinen Nachrichten und deine Stichworte, keine internen Notizen.",
		Hint:  "Schreib kurz, höchstens fünf Sätze.\nBiete bei Störungen einen Rückruf an.",
		Rules: ai.ReplyRules, Fixed: ai.ReplyFixed},
	{ID: store.AIPolish, Name: "Tätigkeit ausformulieren", Text: "Auf Knopfdruck beim Eintragen einer Zeit. An die KI gehen deine Stichworte und der Titel des Tickets.",
		Hint:  "Nenne immer den Namen des Programms.\nHöchstens ein Satz.",
		Rules: ai.PolishRules, Fixed: ai.PolishFixed},
	{ID: store.AISolve, Name: "Lösung suchen", Text: "Auf Knopfdruck im Ticket: Die KI grenzt den Fehler im Gespräch mit dir ein, eine Frage nach der anderen. Es steht danach im Verlauf und lässt sich dort löschen. An die KI gehen Titel, Beschreibung, Schriftwechsel mit dem Kunden, Bilder und was schon gemacht wurde, dazu Titel, Beschreibung und Tätigkeiten von bis zu vier ähnlichen erledigten Tickets, ohne deren Kunden zu nennen. Antwortest du im Chat, geht auch das Gespräch mit.",
		Hint:  "Wir setzen überall Microsoft Defender ein.\nNenne bei Netzwerkproblemen zuerst unsere UniFi-Oberfläche.",
		Rules: ai.SolveRules, Fixed: ai.SolveFixed},
	{ID: store.AISummary, Name: "Ticket zusammenfassen", Text: "Auf Knopfdruck im Ticket. Das Ergebnis steht danach im Verlauf und lässt sich dort löschen. An die KI gehen Titel, Beschreibung, Schriftwechsel mit dem Kunden, die Tätigkeiten, offene Punkte der Checkliste und Termine, keine internen Notizen.",
		Hint:  "Höchstens vier Sätze.\nNenne immer den nächsten Schritt zuerst.",
		Rules: ai.SummaryRules, Fixed: ai.SummaryFixed},
	{ID: store.AIChatNote, Name: "Lösungssuche festhalten", Text: "Schreibt eine Kurzfassung in den Verlauf, wenn du das Chatfenster der Lösungssuche schließt. An die KI gehen der Titel des Tickets und das Gespräch.",
		Hint:  "Höchstens vier Sätze.\nNenne die Lösung im ersten Satz.",
		Rules: ai.ChatNoteRules, Fixed: ai.ChatNoteFixed},
	{ID: store.AIRemind, Name: "Nachfassen vorschlagen", Text: "Wartet ein Ticket seit einigen Tagen auf eine Antwort des Kunden, legt die KI eine freundliche Erinnerung ins Ticket. Du schickst sie ab, änderst oder verwirfst sie. Läuft nur, wenn unter Postfach das Antworten eingerichtet ist. An die KI geht dasselbe wie beim Entwurf, ohne Bilder.",
		Hint:  "Höchstens vier Sätze.\nBiete an, dass wir kurz anrufen.",
		Rules: ai.RemindRules, Fixed: ai.RemindFixed},
	{ID: store.AIPhone, Name: "Anruf zum Ticket machen", Text: "Macht aus den Stichworten, die du während eines Anrufs tippst, ein fertiges Ticket. Du prüfst es, bevor es angelegt wird. An die KI gehen deine Stichworte, Datum und Dauer des Anrufs und die Namen deiner Leistungen.",
		Hint:  "Schreib den Namen des Programms an den Anfang des Titels.\nRückrufe sind bei uns immer Priorität Hoch.",
		Rules: ai.CallRules, Fixed: ai.CallFixed},
}

// ErrOff: this use of the AI is switched off.
var ErrOff = errors.New("the AI is switched off for this")

// Service uses the AI.
type Service struct {
	Store *store.Store
	Demo  bool // answers from here, asks nobody
}

// Job says who asks and what for.
type Job struct {
	Task     string
	UserID   int64
	TicketID int64
	MailID   int64
}

// On reports whether a task is switched on in these settings.
func On(set store.Settings, task string) bool { return set.AIOn && set.AITasks[task].On }

// modelKey makes the spellings of a model equal: Hetzner lists some under two names.
func modelKey(model string) string {
	return strings.Replace(strings.ToLower(model), "z-ai/", "zai-org/", 1)
}

// Cost is what a call costs in billionths of a euro, nil if the model has no price.
func Cost(prices map[string]store.Price, model string, u ai.Usage) *int64 {
	for name, p := range prices {
		if modelKey(name) == modelKey(model) {
			sum := (int64(u.Input-u.Cached)*p.Input + int64(u.Cached)*p.Cached + int64(u.Output)*p.Output + 500) / 1000
			return &sum
		}
	}
	return nil
}

// run asks the model and logs the call, whatever comes of it. read checks the answer and says in a
// few words what came of it, if there is something to say.
func (s *Service) run(ctx context.Context, set store.Settings, token string, job Job, p ai.Prompt, read func(answer string) (string, error)) error {
	model := set.AIModel
	if m := set.AITasks[job.Task].Model; m != "" {
		model = m
	}
	if !set.AIImages { // those of mails; what somebody attaches in a conversation is meant to be seen
		p.Images = nil
	}
	p.Blind = !ai.Sees(model)
	start := time.Now()
	client := &ai.Client{URL: set.AIURL, Token: token, Model: model}
	own := set.AITasks[job.Task]
	if job.Task == store.AICheck { // tests what a mail would get
		own = set.AITasks[store.AIMail]
	}
	p = p.With(own.Base, set.AIInfo, own.Rules)
	answer, usage, err := client.Chat(ctx, p)
	result := ""
	if err == nil {
		result, err = read(answer)
	}
	call := store.AICall{Task: job.Task, Model: model, UserID: job.UserID, TicketID: job.TicketID, MailID: job.MailID,
		Input: usage.Input, Cached: usage.Cached, Output: usage.Output, Duration: time.Since(start).Milliseconds(), Cost: Cost(set.AIPrices, model, usage), Result: result,
		Text: &store.AIText{Rules: p.System, Question: p.Asked(), Images: p.Pictures(), Answer: answer}}
	var failed *ai.Error
	switch {
	case errors.As(err, &failed):
		call.Error = failed.Text
		if failed.Lost {
			call.Cost = nil
		} else if failed.Code != 0 { // refused: nothing was processed
			call.Cost = new(int64)
		}
	case err != nil:
		call.Error = err.Error()
	case usage == ai.Usage{}: // an answer without its usage is not free, it is unknown
		call.Cost = nil
	}
	// also if the caller has given up: the tokens are spent
	if e := s.Store.AddAICall(context.WithoutCancel(ctx), call); e != nil {
		slog.Error("assist: call not logged", "task", job.Task, "error", e)
	}
	return err
}

// start loads what a call needs, ErrOff if the task is switched off.
func (s *Service) start(ctx context.Context, task string) (store.Settings, string, error) {
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return set, "", err
	}
	if !On(set, task) {
		return set, "", ErrOff
	}
	token, err := s.Store.Secret(ctx, store.AIToken)
	return set, token, err
}

// Ticket reads a mail from the mailbox.
func (s *Service) Ticket(ctx context.Context, mailID int64, m ai.Mail) (*ai.Suggestion, error) {
	set, token, err := s.start(ctx, store.AIMail)
	if err != nil {
		return nil, err
	}
	return s.ticket(ctx, set, token, Job{Task: store.AIMail, MailID: mailID}, m)
}

func (s *Service) ticket(ctx context.Context, set store.Settings, token string, job Job, m ai.Mail) (out *ai.Suggestion, err error) {
	err = s.run(ctx, set, token, job, ai.TicketPrompt(m), func(answer string) (_ string, err error) {
		if out, err = ai.ParseTicket(answer, m); err == nil && !out.IsRequest {
			return "Als Werbung erkannt", nil
		}
		return "", err
	})
	return out, err
}

// Reply drafts an answer to the customer. It is only ever a draft: a person sends it.
func (s *Service) Reply(ctx context.Context, user int64, d *store.Detail, r ai.Reply) (text string, err error) {
	job := Job{Task: store.AIReply, UserID: user, TicketID: d.ID}
	if s.Demo {
		return s.demoReply(ctx, job, r)
	}
	set, token, err := s.start(ctx, store.AIReply)
	if err != nil {
		return "", err
	}
	r.Images = s.pictures(d)
	err = s.run(ctx, set, token, job, ai.ReplyPrompt(r), func(answer string) (_ string, err error) {
		text, err = ai.ParseReply(answer, r.Signed)
		return "", err
	})
	return text, err
}

// Conversation is what the AI gets to see of a ticket: the matter and the mails with the customer, no
// notes, times or prices.
func Conversation(set store.Settings, d *store.Detail) ai.Reply {
	r := ai.Reply{Company: set.Company, Contact: d.Contact, Title: d.Title, Description: d.Description, Status: store.StatusNames[d.Status], Signed: strings.TrimSpace(set.Signature) != ""}
	for i := len(d.Events) - 1; i >= 0; i-- { // stored newest first
		if e := d.Events[i]; e.Kind == "mail" || e.Kind == "portal" || e.Kind == "reply" {
			r.Thread = append(r.Thread, ai.Message{Own: e.Kind == "reply", When: time.Unix(e.Created, 0), Text: e.Text})
		}
	}
	return r
}

// pictures are those the customer sent, the latest first: a screenshot of the first mail still counts
// after the third.
func (s *Service) pictures(d *store.Detail) []ai.Image {
	var files [][]byte
	for _, e := range d.Events { // newest first
		if e.Kind != "mail" && e.Kind != "portal" {
			continue
		}
		for _, f := range d.Files {
			if f.EventID != e.ID || !strings.HasPrefix(f.Mime, "image/") {
				continue
			}
			data, err := os.ReadFile(s.Store.FilePath(f.Path))
			if err != nil {
				slog.Error("assist: attachment is missing", "file", f.ID, "error", err)
				continue
			}
			files = append(files, data)
		}
	}
	return ai.Pictures(files)
}

// Asks reports whether tickets are checked for missing details: a question nobody can send is not
// worth its tokens.
func Asks(set store.Settings) bool { return On(set, store.AIAsk) && set.SMTPOn }

// FollowUp checks whether details are missing after a mail, and suggests the question. nil = nothing to ask,
// and the note says why.
func (s *Service) FollowUp(ctx context.Context, f store.FollowUp) (out *store.Suggestion, note string, err error) {
	set, token, err := s.start(ctx, store.AIAsk)
	if err != nil {
		return nil, "", err
	}
	d, err := s.Store.Detail(ctx, f.TicketID)
	if err != nil {
		return nil, "", err
	}
	q := Conversation(set, d)
	q.Images = s.pictures(d)
	err = s.run(ctx, set, token, Job{Task: store.AIAsk, TicketID: f.TicketID, MailID: f.MailID}, ai.AskPrompt(q), func(answer string) (string, error) {
		a, err := ai.ParseAsk(answer, q.Signed)
		if err != nil {
			return "", err
		}
		if a.Text != "" {
			out = &store.Suggestion{To: f.To, Missing: strings.Join(a.Missing, "\n"), Text: a.Text}
			return "Rückfrage vorgeschlagen", nil
		}
		if note = "Keine Rückfrage nötig"; a.Reason != "" {
			note += ": " + a.Reason
		}
		return note, nil
	})
	return out, note, err
}

// Remind writes a friendly reminder for a customer who does not answer. An empty text means that none
// is needed, and the note says why.
func (s *Service) Remind(ctx context.Context, v store.Reminder) (text, note string, err error) {
	set, token, err := s.start(ctx, store.AIRemind)
	if err != nil {
		return "", "", err
	}
	d, err := s.Store.Detail(ctx, v.TicketID)
	if err != nil {
		return "", "", err
	}
	q := Conversation(set, d)
	err = s.run(ctx, set, token, Job{Task: store.AIRemind, TicketID: v.TicketID}, ai.RemindPrompt(q, time.Unix(v.Since, 0), s.now()), func(answer string) (string, error) {
		var reason string
		var err error
		if text, reason, err = ai.ParseRemind(answer, q.Signed); err != nil {
			return "", err
		}
		if text != "" {
			return "Erinnerung vorgeschlagen", nil
		}
		if note = "Nachfassen nicht nötig"; reason != "" {
			note += ": " + reason
		}
		return note, nil
	})
	return text, note, err
}

func (s *Service) now() time.Time { return time.Now() }

// Call makes a ticket of what somebody typed on the telephone.
func (s *Service) Call(ctx context.Context, user int64, c ai.Call) (out *ai.CallTicket, err error) {
	job := Job{Task: store.AIPhone, UserID: user}
	if s.Demo {
		out = demoCall(c)
		return out, s.demoLog(ctx, job, c.Notes, out.Title+"\n"+out.Description)
	}
	set, token, err := s.start(ctx, store.AIPhone)
	if err != nil {
		return nil, err
	}
	err = s.run(ctx, set, token, job, ai.CallPrompt(c), func(answer string) (_ string, err error) {
		out, err = ai.ParseCall(answer, c)
		return "", err
	})
	return out, err
}

// demoCall sorts the notes without an AI: the first line is the title.
func demoCall(c ai.Call) *ai.CallTicket {
	first, rest, _ := strings.Cut(strings.TrimSpace(c.Notes), "\n")
	upper := func(v string) string {
		r := []rune(strings.TrimSpace(v))
		if len(r) == 0 {
			return ""
		}
		return strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	out := &ai.CallTicket{Suggestion: ai.Suggestion{Title: upper(first), Priority: "normal"}}
	var points []string
	for _, l := range strings.Split(rest, "\n") {
		if l = upper(strings.TrimLeft(l, "-* ")); l != "" {
			points = append(points, "- "+l)
		}
	}
	out.Description = strings.Join(append([]string{upper(first) + "."}, points...), "\n")
	low := strings.ToLower(c.Notes)
	if strings.Contains(low, "dringend") || strings.Contains(low, "eilt") {
		out.Priority = "urgent"
	}
	out.Solved = strings.Contains(low, "geht wieder") || strings.Contains(low, "gelöst")
	out.Work = "Anliegen am Telefon aufgenommen."
	if out.Solved {
		out.Work = "Problem am Telefon gelöst."
	}
	if len(c.Services) > 0 {
		out.Services = []ai.Work{{Index: 0}}
	}
	return out
}

// Polish makes a clean sentence of a technician's keywords.
func (s *Service) Polish(ctx context.Context, user, ticket int64, title, notes string) (text string, err error) {
	job := Job{Task: store.AIPolish, UserID: user, TicketID: ticket}
	if s.Demo {
		first := []rune(strings.TrimRight(notes, ". "))
		text = strings.ToUpper(string(first[:1])) + string(first[1:]) + "."
		return text, s.demoLog(ctx, job, notes, text)
	}
	set, token, err := s.start(ctx, store.AIPolish)
	if err != nil {
		return "", err
	}
	err = s.run(ctx, set, token, job, ai.PolishPrompt(title, notes), func(answer string) (_ string, err error) {
		text, err = ai.ParseReply(answer, false)
		return "", err
	})
	return text, err
}

// Check tests settings that need not be stored yet, with a sample mail.
func (s *Service) Check(ctx context.Context, set store.Settings, token string, user int64) (models []string, title string, err error) {
	if models, err = (&ai.Client{URL: set.AIURL, Token: token}).Models(ctx); err != nil {
		return nil, "", err
	}
	out, err := s.ticket(ctx, set, token, Job{Task: store.AICheck, UserID: user}, ai.Mail{From: "Erika Muster", Subject: "Drucker druckt nicht", Received: time.Now(),
		Text: "Hallo,\n\nseit heute Morgen druckt der Drucker im Empfang nicht mehr, er zeigt Papierstau. Papier ist keins drin.\n\nViele Grüße\nErika Muster"})
	if err != nil {
		return models, "", err
	}
	return models, out.Title, nil
}

func (s *Service) demoReply(ctx context.Context, job Job, r ai.Reply) (string, error) {
	text := "Guten Tag,\n\nvielen Dank für Ihre Nachricht. Wir haben Ihr Anliegen „" + r.Title + "“ aufgenommen und kümmern uns darum.\n\nDamit wir schneller helfen können: Seit wann besteht das Problem, und wer ist alles betroffen? Passt Ihnen für einen Rückruf [Termin]?"
	if notes := strings.TrimSpace(r.Notes); notes != "" {
		text = "Guten Tag,\n\nvielen Dank für Ihre Nachricht zu „" + r.Title + "“.\n\n" + notes + "\n\nBei Fragen melden Sie sich gern."
	}
	return text, s.demoLog(ctx, job, r.Notes, text)
}

func (s *Service) demoLog(ctx context.Context, job Job, in, out string) error {
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return err
	}
	u := ai.Usage{Input: 900 + len(in)/4, Output: len(out) / 4}
	return s.Store.AddAICall(ctx, store.AICall{Task: job.Task, Model: set.AIModel, UserID: job.UserID, TicketID: job.TicketID, Input: u.Input, Output: u.Output, Duration: 1200, Cost: Cost(set.AIPrices, set.AIModel, u),
		Text: &store.AIText{Rules: "In der Demo antwortet keine KI.", Question: in, Answer: out}})
}
