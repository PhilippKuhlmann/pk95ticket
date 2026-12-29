package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/outbox"
	"pk95ticket/internal/store"
)

// --- answers to customers ---

func smtpAccount(set store.Settings, password string) outbox.Account {
	return outbox.Account{Host: set.SMTPHost, Port: set.SMTPPort, Security: set.SMTPSecurity, User: set.SMTPUser, Password: password}
}

func (s *Server) checkSMTP(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo verbindet sich mit keinem Postfach.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if err := outbox.Check(ctx, smtpAccount(in.Settings, in.SMTPPassword)); err != nil {
		return nil, bad(http.StatusBadGateway, err.Error())
	}
	return object{"ok": true}, nil
}

// reply sends a mail to the customer and writes it to the history.
func (s *Server) reply(r *request) (any, error) {
	in, err := readReply(r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	in.To = c.require("to", in.To, 200, "Bitte die E-Mail-Adresse eingeben.")
	in.To = c.email("to", in.To)
	in.Subject = c.require("subject", in.Subject, 300, "Bitte einen Betreff eingeben.")
	in.Text = c.require("text", in.Text, 50000, "Bitte einen Text eingeben.")
	if err := c.err(); err != nil {
		return nil, err
	}
	t, err := s.Store.Ticket(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo verschickt keine E-Mails.")
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	if !set.SMTPOn {
		return nil, bad(http.StatusConflict, "Der Versand ist ausgeschaltet. Einschalten kann ihn ein Administrator unter Einstellungen, Postfach.")
	}
	password, err := s.Store.Secret(r.Context(), store.SMTPPassword)
	if err != nil {
		return nil, err
	}
	thread, err := s.Store.Thread(r.Context(), t.ID)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(in.Subject, t.Number) { // brings an answer back into this ticket
		in.Subject = "[" + t.Number + "] " + in.Subject
	}
	if in.Appointment != 0 {
		a, err := s.Store.Appointment(r.Context(), in.Appointment)
		if err != nil {
			return nil, err
		}
		if a.TicketID != t.ID || a.Kind != store.Visit {
			return nil, store.ErrNotFound
		}
		in.files = append(in.files, invitation(set, a))
	}
	text := in.Text
	if set.Signature != "" {
		text += "\n\n" + set.Signature
	}
	var files []outbox.File
	note := ""
	for _, f := range in.files {
		files = append(files, outbox.File{Name: f.Name, Mime: f.Mime, Data: f.Data})
		note += "\nAnhang: " + f.Name
	}
	// whoever closes the page now still wants it sent, and above all noted
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 90*time.Second)
	defer cancel()
	id, err := outbox.Send(ctx, smtpAccount(set, password), outbox.Message{FromName: set.Company, From: set.SMTPFrom, To: in.To, Subject: in.Subject, Text: text, Thread: thread, Files: files})
	if err != nil {
		var failed *outbox.Error
		if errors.As(err, &failed) {
			slog.Warn("reply not sent", "ticket", t.Number, "error", failed.Err)
			return nil, bad(http.StatusBadGateway, failed.Text+" Die E-Mail ist nicht verschickt.")
		}
		return nil, err
	}
	if err := s.Store.AddSent(ctx, t.ID, id, r.user.Name, "An: "+in.To+"\n"+in.Subject+note+"\n\n"+text, in.files); err != nil {
		slog.Error("reply sent but not noted", "ticket", t.Number, "error", err)
		return nil, bad(http.StatusInternalServerError, "Die E-Mail ist verschickt, steht aber nicht im Verlauf. Bitte nicht noch einmal senden.")
	}
	if in.Appointment != 0 {
		if err := s.Store.Told(ctx, in.Appointment); err != nil {
			slog.Error("appointment sent but not noted", "ticket", t.Number, "error", err)
		}
	}
	if in.Wait && t.Status != store.StatusWaiting && t.Status != store.StatusDone {
		now, err := s.Store.Ticket(ctx, t.ID)
		if err == nil {
			now.Status = store.StatusWaiting
			err = s.Store.UpdateTicket(ctx, *now, r.user.Name)
		}
		if err != nil { // the mail is out, that counts
			slog.Error("reply sent but the ticket does not wait", "ticket", t.Number, "error", err)
		}
	}
	return object{"ok": true}, nil
}

// replyDraft asks the AI for an answer. Only the conversation with the customer goes there, no
// notes, times or prices.
func (s *Server) replyDraft(r *request) (any, error) {
	in, err := decode[struct{ Notes string }](r)
	if err != nil {
		return nil, err
	}
	d, err := s.Store.Detail(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	q := assist.Conversation(set, d)
	q.Author, q.Notes = r.user.Name, in.Notes
	text, err := s.AI.Reply(r.Context(), r.user.ID, d, q)
	var failed *ai.Error
	switch {
	case errors.Is(err, assist.ErrOff):
		return nil, bad(http.StatusConflict, "Entwürfe der KI sind ausgeschaltet.")
	case errors.As(err, &failed):
		return nil, bad(http.StatusBadGateway, failed.Text)
	}
	return object{"text": text}, err
}

// --- log of the AI ---

func (s *Server) aiFilter(r *request) (store.AIFilter, error) {
	from, to, err := s.period(r)
	if err != nil {
		return store.AIFilter{}, err
	}
	a, _ := time.ParseInLocation(time.DateOnly, from, time.Local)
	b, _ := time.ParseInLocation(time.DateOnly, to, time.Local)
	return store.AIFilter{From: a.Unix(), To: b.AddDate(0, 0, 1).Unix(), Task: r.URL.Query().Get("task"), Ticket: r.number("ticket")}, nil
}

var checkTask = assist.Task{ID: store.AICheck, Name: "Test in den Einstellungen"}

func (s *Server) aiLog(r *request) (any, error) {
	f, err := s.aiFilter(r)
	if err != nil {
		return nil, err
	}
	calls, err := s.Store.AICalls(r.Context(), f, 300)
	if err != nil {
		return nil, err
	}
	sums, err := s.Store.AISums(r.Context(), f)
	return object{"items": calls, "sums": sums, "tasks": append(append([]assist.Task{}, assist.Tasks...), checkTask)}, err
}

func (s *Server) aiText(r *request) (any, error) {
	v, err := s.Store.AIText(r.Context(), r.id())
	if errors.Is(err, store.ErrNotFound) {
		return nil, bad(http.StatusNotFound, "Zu diesem Aufruf sind Frage und Antwort nicht (mehr) gespeichert.")
	}
	return v, err
}

func (s *Server) aiLogCSV(r *request) (any, error) {
	f, err := s.aiFilter(r)
	if err != nil {
		return nil, err
	}
	calls, err := s.Store.AICalls(r.Context(), f, 1_000_000)
	if err != nil {
		return nil, err
	}
	names := map[string]string{checkTask.ID: checkTask.Name}
	for _, t := range assist.Tasks {
		names[t.ID] = t.Name
	}
	var b bytes.Buffer
	b.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&b)
	w.Comma, w.UseCRLF = ';', true
	_ = w.Write([]string{"Zeit", "Funktion", "Modell", "Benutzer", "Ticket", "E-Mail", "Eingabe-Tokens", "davon aus dem Cache", "Ausgabe-Tokens", "Dauer (ms)", "Kosten netto (EUR)", "Ergebnis", "Fehler"})
	for _, c := range calls {
		cost := ""
		if c.Cost != nil {
			cost = decimal(*c.Cost, 9)
		}
		_ = w.Write([]string{time.Unix(c.Created, 0).Format("02.01.2006 15:04:05"), names[c.Task], cell(c.Model), cell(c.User), c.Number, cell(c.Subject),
			strconv.Itoa(c.Input), strconv.Itoa(c.Cached), strconv.Itoa(c.Output), strconv.FormatInt(c.Duration, 10), cost, cell(c.Result), cell(c.Error)})
	}
	w.Flush()
	r.w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	r.w.Header().Set("Content-Disposition", `attachment; filename="ki-protokoll-`+r.URL.Query().Get("from")+`.csv"`)
	_, _ = r.w.Write(b.Bytes())
	return nil, w.Error()
}
