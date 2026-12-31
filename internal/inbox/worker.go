// Package inbox reads the support mailbox and turns its mails into tickets.
//
// A mail is stored before anything is done with it, and it always ends as a ticket, as an addition
// to one, or visibly sorted out. If the AI fails, the mail waits and is tried again; if it stays
// that way, it becomes a ticket without the AI.
package inbox

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/billing"
	"pk95ticket/internal/graph"
	"pk95ticket/internal/notify"
	"pk95ticket/internal/store"
)

// waits before the next attempts with the AI; after the last one it goes without.
var waits = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}

// Worker fetches and processes in the background.
type Worker struct {
	Store *store.Store
	AI    *assist.Service
	Graph *graph.Client // the one for all of the program: the long token of a person changes with each use
	Off   bool          // demo: no connections to anywhere

	// One fetch and one round with the AI at a time, but neither waits for the other.
	fetching, processing sync.Mutex

	wake chan struct{}
	once sync.Once
}

func (w *Worker) signal() chan struct{} {
	w.once.Do(func() { w.wake = make(chan struct{}, 1) })
	return w.wake
}

// Wake makes the worker look at the waiting mails now.
func (w *Worker) Wake() {
	select {
	case w.signal() <- struct{}{}:
	default:
	}
}

// Run works until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	if w.Off {
		return
	}
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		w.step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-w.signal():
		}
	}
}

func (w *Worker) step(ctx context.Context) {
	set, err := w.Store.Settings(ctx)
	if err == nil && set.MailOn {
		var cur store.Cursor
		if cur, err = w.Store.Cursor(ctx); err == nil && time.Since(time.Unix(cur.Time, 0)) >= time.Duration(set.MailMinutes)*time.Minute {
			_ = w.Fetch(ctx) // the error is kept with the cursor and shown in the app
		}
	}
	if err == nil {
		err = w.Process(ctx)
	}
	if err == nil {
		err = w.FollowUp(ctx)
	}
	if err == nil {
		err = w.Remind(ctx)
	}
	if err == nil {
		err = notify.Deliver(ctx, w.Store)
	}
	if err != nil && ctx.Err() == nil {
		slog.Error("inbox", "error", err)
	}
}

// AccountOf puts the mailbox together from the settings.
func AccountOf(set store.Settings, password string) Account {
	return Account{Host: set.MailHost, Port: set.MailPort, Security: set.MailSecurity, User: set.MailUser, Password: password,
		Folder: set.MailFolder, MarkSeen: set.MailMarkSeen}
}

// Fetch gets the new mails from the mailbox and stores them.
func (w *Worker) Fetch(ctx context.Context) error {
	w.fetching.Lock()
	defer w.fetching.Unlock()
	set, err := w.Store.Settings(ctx)
	if err != nil {
		return err
	}
	password, err := w.Store.Secret(ctx, store.MailPassword)
	if err != nil {
		return err
	}
	cur, err := w.Store.Cursor(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	save := func(raw []byte, received time.Time, c store.Cursor) error {
		m, _ := Parse(raw, received)
		added, err := w.Store.AddMail(ctx, m, raw, c)
		if added {
			slog.Info("inbox: mail stored", "uid", c.UID)
		}
		return err
	}
	var next store.Cursor
	if set.MailVia == store.ViaGraph {
		secret, err2 := w.Store.Secret(ctx, store.GraphSecret)
		if err2 != nil {
			return err2
		}
		next, err = w.fetchGraph(ctx, set, secret, cur, save)
	} else {
		next, err = fetch(ctx, AccountOf(set, password), cur, now, save)
	}
	next.Time, next.Error, next.Failed = now.Unix(), "", 0
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		next.Error, next.Failed = err.Error(), cur.Failed+1
		if next.Failed == 3 { // one failure is a hiccup
			if err := w.Store.AddTrouble(ctx, "Das Support-Postfach lässt sich nicht abrufen. "+next.Error); err != nil {
				slog.Error("inbox", "error", err)
			}
		}
		var u *userError
		if errors.As(err, &u) {
			slog.Warn("inbox: fetch failed", "error", u.err)
		}
	}
	return errors.Join(err, w.Store.SetCursor(ctx, next))
}

// Process turns the waiting mails into tickets.
func (w *Worker) Process(ctx context.Context) error {
	w.processing.Lock()
	defer w.processing.Unlock()
	set, err := w.Store.Settings(ctx)
	if err != nil {
		return err
	}
	due, err := w.Store.DueMails(ctx)
	if err != nil || len(due) == 0 {
		return err
	}
	for i := range due {
		if err := w.process(ctx, set, &due[i], false); err != nil {
			return err
		}
	}
	return nil
}

// FollowUp lets the AI check the latest mails for missing details. It is an extra: if it fails for
// good, the ticket simply has no suggestion.
func (w *Worker) FollowUp(ctx context.Context) error {
	w.processing.Lock()
	defer w.processing.Unlock()
	due, err := w.Store.FollowUps(ctx)
	if err != nil || len(due) == 0 {
		return err
	}
	set, err := w.Store.Settings(ctx)
	if err != nil {
		return err
	}
	for _, f := range due {
		var g *store.Suggestion
		note := ""
		if t, err := w.Store.Ticket(ctx, f.TicketID); err != nil {
			return err
		} else if assist.Asks(set) && t.Status != store.StatusDone && t.Billed == 0 {
			g, note, err = w.AI.FollowUp(ctx, f)
			var failed *ai.Error
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case errors.As(err, &failed):
				if failed.Retry && f.Attempt <= len(waits) {
					if err := w.Store.PostponeFollowUp(ctx, f, max(waits[f.Attempt-1], failed.After)); err != nil {
						return err
					}
					continue
				}
			case err != nil && !errors.Is(err, assist.ErrOff):
				return err
			}
		}
		if err := w.Store.EndFollowUp(ctx, f, g, note); err != nil {
			return err
		}
	}
	return nil
}

// Remind lets the AI write to customers who do not answer. It only puts the mail into the ticket; a
// person sends it.
func (w *Worker) Remind(ctx context.Context) error {
	w.processing.Lock()
	defer w.processing.Unlock()
	set, err := w.Store.Settings(ctx)
	if err != nil || !assist.On(set, store.AIRemind) || !set.SMTPOn || set.RemindDays <= 0 {
		return err
	}
	due, err := w.Store.Reminders(ctx, set.RemindDays)
	if err != nil {
		return err
	}
	for _, v := range due {
		text, note, err := w.AI.Remind(ctx, v)
		var failed *ai.Error
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &failed):
			wait := 24 * time.Hour
			if failed.Retry {
				wait = max(time.Hour, failed.After)
			}
			if err := w.Store.PostponeReminder(ctx, v, wait); err != nil {
				return err
			}
			continue
		case errors.Is(err, assist.ErrOff):
			return nil
		case err != nil:
			return err
		}
		if err := w.Store.EndReminder(ctx, v, text, note); err != nil {
			return err
		}
	}
	return nil
}

// MakeTicket turns a mail into a ticket because somebody asked for it, also a sorted out one. It
// does not wait for the AI: the store lets only the first of the two make a ticket of the mail.
func (w *Worker) MakeTicket(ctx context.Context, id int64) (int64, error) {
	m, err := w.Store.Mail(ctx, id)
	if err != nil {
		return 0, err
	}
	if m.State == store.MailTicket {
		return m.TicketID, nil
	}
	if err := w.process(ctx, store.Settings{}, m, true); err != nil {
		return 0, err
	}
	if m, err = w.Store.Mail(ctx, id); err != nil {
		return 0, err
	}
	return m.TicketID, nil
}

func (w *Worker) process(ctx context.Context, set store.Settings, m *store.Mail, byHand bool) error {
	customer, err := w.Store.CustomerByMail(ctx, m.FromEmail)
	if err != nil {
		return err
	}
	var files []store.Upload
	if raw, err := w.Store.RawMail(m); err == nil {
		_, files = Parse(raw, time.Unix(m.Received, 0))
	} else {
		slog.Error("inbox: raw mail is missing, its attachments are lost", "mail", m.ID, "error", err)
	}

	ticket, err := w.Store.ThreadTicket(ctx, m, numbersIn(m.Subject), customer)
	if err != nil {
		return err
	}
	if ticket != 0 {
		return w.finish(w.Store.MailToTicket(ctx, m, store.Ticket{ID: ticket}, nil, files, "Zum Ticket hinzugefügt"))
	}

	t := store.Ticket{CustomerID: customer, Title: m.Subject, Description: m.Text, Status: store.StatusNew, Priority: "normal",
		Contact: m.FromName, Email: m.FromEmail, Source: "mail", Accepted: !set.ReviewNew}
	if t.Title == "" {
		t.Title = "E-Mail ohne Betreff"
	}
	info := "Aus E-Mail angelegt, ohne KI"
	var services []store.Position
	if assist.On(set, store.AIMail) {
		q := ai.Mail{From: m.FromName, Subject: m.Subject, Text: m.Text, Received: time.Unix(m.Received, 0)}
		var data [][]byte
		for _, f := range files {
			data = append(data, f.Data)
		}
		q.Images = ai.Pictures(data)
		var catalog []store.Service // only those by time: a call-out that never happened must not be handed over
		if set.AIServices {
			all, err := w.Store.Services(ctx)
			if err != nil {
				return err
			}
			for _, v := range all {
				if v.Unit == billing.Hour && !v.Archived {
					catalog = append(catalog, v)
					q.Services = append(q.Services, v.Name)
				}
			}
		}
		s, err := w.AI.Ticket(ctx, m.ID, q)
		var failed *ai.Error
		switch {
		case errors.As(err, &failed):
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("inbox: AI failed", "mail", m.ID, "attempt", m.Attempts+1, "error", failed.Text)
			if failed.Retry && m.Attempts < len(waits) {
				return w.Store.PostponeMail(ctx, m.ID, failed.Text, max(waits[m.Attempts], failed.After))
			}
			info += ": " + failed.Text
		case errors.Is(err, assist.ErrOff): // switched off a moment ago
		case err != nil:
			return err
		case !s.IsRequest && set.AIFilter:
			return w.Store.IgnoreMail(ctx, m.ID, "Von der KI als Werbung aussortiert")
		default:
			info = "Von der KI aus einer E-Mail angelegt"
			t.Source = "ai"
			t.Priority, t.Due, t.Phone = s.Priority, s.Due, s.Phone
			for _, x := range s.Services {
				v := catalog[x.Index]
				services = append(services, store.Position{ServiceID: v.ID, Name: v.Name, Unit: v.Unit, Interval: v.Interval, Note: x.Note, Billable: true})
			}
			if s.Title != "" {
				t.Title = s.Title
			}
			if s.Description != "" {
				t.Description = s.Description
			}
			if s.Contact != "" {
				t.Contact = s.Contact
			}
		}
	} else if byHand {
		info = "Von Hand aus einer E-Mail angelegt"
	}
	return w.finish(w.Store.MailToTicket(ctx, m, t, services, files, info))
}

func (w *Worker) finish(id int64, err error) error {
	if errors.Is(err, store.ErrMailDone) {
		return nil
	}
	if err == nil {
		slog.Info("inbox: mail is a ticket", "ticket", id)
	}
	return err
}

// headOnly is what is taken of a mail that is too large.
func headOnly(head []byte) []byte {
	raw := append([]byte("Content-Type: text/plain; charset=utf-8\r\n"), stripMIME(head)...)
	return append(raw, []byte("Diese E-Mail ist zu groß und wurde ohne Inhalt übernommen. Sie liegt weiter im Postfach.\r\n")...)
}

// stripMIME removes the content headers of a mail whose body is left out.
func stripMIME(head []byte) []byte {
	var out [][]byte
	skip := false
	for _, l := range bytes.SplitAfter(head, []byte("\n")) {
		if len(l) > 0 && l[0] != ' ' && l[0] != '\t' {
			skip = bytes.HasPrefix(bytes.ToLower(l), []byte("content-"))
		}
		if !skip {
			out = append(out, l)
		}
	}
	return bytes.Join(out, nil)
}
