package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"pk95ticket/internal/graph"
	"pk95ticket/internal/outbox"
	"pk95ticket/internal/store"
)

// signIn is a person who is about to type in a code at Microsoft. There is one at a time, and the server keeps its secret half.
type signIn struct {
	code        graph.Code
	tenant, app string
	user        int64
	until, next time.Time

	want  *graph.Wanted // an administrator signs in, to have an app made
	busy  bool          // it is being made
	over  bool
	wrong error
}

// send sends a mail the way the settings say, and returns its message id.
func (s *Server) send(ctx context.Context, set store.Settings, m outbox.Message) (string, error) {
	m.FromName, m.From = set.Company, set.Sender()
	if set.SMTPVia != store.ViaGraph {
		password, err := s.Store.Secret(ctx, store.SMTPPassword)
		if err != nil {
			return "", err
		}
		return outbox.Send(ctx, smtpAccount(set, password), m)
	}
	m.ReplyTo = set.SMTPReply
	secret, err := s.Store.Secret(ctx, store.GraphSecret)
	if err != nil {
		return "", err
	}
	return s.sendGraph(ctx, set, secret, m)
}

func (s *Server) sendGraph(ctx context.Context, set store.Settings, secret string, m outbox.Message) (string, error) {
	id, raw, err := outbox.Build(m, time.Now())
	if err != nil {
		return "", err
	}
	err = s.Inbox.Graph.Send(ctx, graph.For(s.Store, set, secret, m.From), raw)
	if e, ok := errors.AsType[*graph.Error](err); ok {
		return "", &outbox.Error{Text: e.Text, Err: errors.Join(err, e.Unwrap())}
	}
	return id, err
}

// readGraph checks what the settings say about Microsoft 365. Secret and signing in belong to the app they were made for.
func (s *Server) readGraph(r *request, c checks, in *settingsInput, old store.Settings) (err error) {
	in.GraphTenant, in.GraphClient = strings.TrimSpace(in.GraphTenant), strings.TrimSpace(in.GraphClient)
	in.SMTPReply, in.MailBox = c.email("smtp_reply", in.SMTPReply), c.email("mail_box", in.MailBox)
	// nobody but the server says who signed in and what it has made
	in.GraphAccount, in.GraphObject, in.GraphExpires, in.GraphLimited = old.GraphAccount, old.GraphObject, old.GraphExpires, old.GraphLimited
	person := in.GraphSignIn == store.GraphPerson
	c.add(in.MailVia == store.ViaIMAP || in.MailVia == store.ViaGraph, "mail_via", "Bitte wählen, wo das Postfach liegt.")
	c.add(in.SMTPVia == store.ViaSMTP || in.SMTPVia == store.ViaGraph, "smtp_via", "Bitte wählen, worüber verschickt wird.")
	c.add(person || in.GraphSignIn == store.GraphApp, "graph_sign_in", "Bitte die Art der Anmeldung wählen.")
	c.add(in.GraphTenant == "" || graph.Tenant(in.GraphTenant, person), "graph_tenant", "Bitte die Verzeichnis-ID oder eine Domain des Mandanten eingeben.")
	c.add(in.GraphClient == "" || graph.App(in.GraphClient), "graph_client", "Bitte die Anwendungs-ID eingeben, zum Beispiel 00000000-0000-0000-0000-000000000000.")
	same := strings.EqualFold(old.GraphTenant, in.GraphTenant) && strings.EqualFold(old.GraphClient, in.GraphClient)
	in.GraphSecret = strings.TrimSpace(in.GraphSecret)
	if in.GraphSecret != "" {
		in.GraphExpires = "" // a person brought a new one, and only they know how long it lasts
	}
	if in.GraphSecret == "" && same {
		if in.GraphSecret, err = s.Store.Secret(r.Context(), store.GraphSecret); err != nil {
			return err
		}
	}
	if !same {
		in.GraphAccount, in.GraphObject, in.GraphExpires, in.GraphLimited = "", "", "", false
	}
	const first = "Verbinde zuerst Microsoft 365, unter Einstellungen, Microsoft 365."
	if in.MailOn && in.MailVia == store.ViaGraph {
		c.add(connected(in), "mail_via", first)
		c.add(person || in.MailBox != "", "mail_box", "Bitte die Adresse des Postfachs eingeben.")
		c.add(in.MailFolder != "", "mail_folder", "Bitte den Ordner eingeben, meist Posteingang.")
	}
	if in.SMTPOn && in.SMTPVia == store.ViaGraph {
		c.add(connected(in), "smtp_via", first)
		c.add(person || in.SMTPFrom != "", "smtp_from", "Bitte die Absenderadresse eingeben, das Postfach muss es geben.")
	}
	return nil
}

func connected(in *settingsInput) bool {
	return in.GraphTenant != "" && in.GraphClient != "" && (in.GraphSignIn == store.GraphPerson && in.GraphAccount != "" || in.GraphSignIn == store.GraphApp && in.GraphSecret != "")
}

func microsoftProblem(err error) error {
	if e, ok := errors.AsType[*graph.Error](err); ok {
		return bad(http.StatusBadGateway, e.Text)
	}
	return err
}

func (s *Server) noMicrosoftInDemo() error {
	if s.Demo {
		return bad(http.StatusForbidden, "Die Demo verbindet sich nicht mit Microsoft.")
	}
	return nil
}

// checkMicrosoft tries whether the app is let in.
func (s *Server) checkMicrosoft(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	if err := s.noMicrosoftInDemo(); err != nil {
		return nil, err
	}
	if in.GraphTenant == "" || in.GraphClient == "" {
		return nil, bad(http.StatusUnprocessableEntity, "Bitte Mandant und Anwendungs-ID eingeben.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	return done(microsoftProblem(s.Inbox.Graph.Check(ctx, graph.For(s.Store, in.Settings, in.GraphSecret, ""))))
}

// beginMicrosoft gets a code a person types in at Microsoft, for the app in the settings.
func (s *Server) beginMicrosoft(r *request) (any, error) {
	if err := s.noMicrosoftInDemo(); err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	if set.GraphSignIn != store.GraphPerson || set.GraphTenant == "" || set.GraphClient == "" {
		return nil, bad(http.StatusConflict, "Speichere zuerst Mandant und Anwendungs-ID.")
	}
	code, err := s.Inbox.Graph.Begin(r.Context(), set.GraphTenant, set.GraphClient)
	if err != nil {
		return nil, microsoftProblem(err)
	}
	now := time.Now()
	s.microsoftMu.Lock()
	if s.microsoft != nil && s.microsoft.busy {
		s.microsoftMu.Unlock()
		return nil, bad(http.StatusConflict, "Es wird gerade schon etwas eingerichtet.")
	}
	s.microsoft = &signIn{code: code, tenant: set.GraphTenant, app: set.GraphClient, user: r.user.ID, until: now.Add(time.Duration(code.Expires) * time.Second), next: now.Add(time.Duration(code.Interval) * time.Second)}
	s.microsoftMu.Unlock()
	return object{"code": code.User, "url": code.URL, "minutes": code.Expires / 60}, nil
}

// awaitMicrosoft tells whether the person has typed in the code, and keeps what Microsoft gives us then.
func (s *Server) awaitMicrosoft(r *request) (any, error) {
	s.microsoftMu.Lock()
	defer s.microsoftMu.Unlock()
	w, now := s.microsoft, time.Now()
	if w == nil || w.want != nil || w.user != r.user.ID {
		return nil, bad(http.StatusConflict, "Es läuft keine Anmeldung. Fang bitte noch einmal an.")
	}
	if now.After(w.until) {
		s.microsoft = nil
		return nil, bad(http.StatusConflict, "Der Code ist abgelaufen. Fang bitte noch einmal an.")
	}
	if now.Before(w.next) {
		return object{"waiting": true}, nil
	}
	w.next = now.Add(time.Duration(w.code.Interval) * time.Second)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 45*time.Second) // the code works once: an answer must not be lost
	defer cancel()
	long, account, err := s.Inbox.Graph.Finish(ctx, w.tenant, w.app, w.code.Device)
	if errors.Is(err, graph.ErrWaiting) {
		return object{"waiting": true}, nil
	}
	s.microsoft = nil
	if err != nil {
		return nil, microsoftProblem(err)
	}
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if set.GraphTenant != w.tenant || set.GraphClient != w.app {
		return nil, bad(http.StatusConflict, "Die Einstellungen haben sich geändert. Fang bitte noch einmal an.")
	}
	set.GraphAccount = account
	s.Inbox.Graph.Forget()
	return object{"account": account}, errors.Join(s.Store.SetSecret(ctx, store.GraphToken, long), s.Store.SaveSettings(ctx, set))
}

// leaveMicrosoft forgets the person who signed in.
func (s *Server) leaveMicrosoft(r *request) (any, error) {
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	set.GraphAccount = ""
	s.Inbox.Graph.Forget()
	return done(errors.Join(s.Store.SetSecret(r.Context(), store.GraphToken, ""), s.Store.SaveSettings(r.Context(), set)))
}

// beginSetup gets the code an administrator of the company types in, so that we may make the app ourselves.
func (s *Server) beginSetup(r *request) (any, error) {
	in, err := decode[struct {
		Read    bool `json:"read"`
		Send    bool `json:"send"`
		Limited bool `json:"limited"`
	}](r)
	if err != nil {
		return nil, err
	}
	if !in.Read && !in.Send {
		return nil, bad(http.StatusUnprocessableEntity, "Bitte wähl, wofür der Zugang ist.")
	}
	if err := s.noMicrosoftInDemo(); err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	want := graph.Wanted{Read: in.Read, Send: in.Send, Limited: in.Limited}
	if set.GraphObject != "" && set.GraphLimited == in.Limited { // the one from before gets a new secret
		want.App = set.GraphClient
	}
	code, err := s.Inbox.Graph.BeginSetup(r.Context())
	if err != nil {
		return nil, microsoftProblem(err)
	}
	now := time.Now()
	s.microsoftMu.Lock()
	defer s.microsoftMu.Unlock()
	if s.microsoft != nil && s.microsoft.busy {
		return nil, bad(http.StatusConflict, "Es wird gerade schon etwas eingerichtet.")
	}
	s.microsoft = &signIn{code: code, user: r.user.ID, want: &want, until: now.Add(time.Duration(code.Expires) * time.Second), next: now.Add(time.Duration(code.Interval) * time.Second)}
	return object{"code": code.User, "url": code.URL, "minutes": code.Expires / 60}, nil
}

// awaitSetup tells how far it is. The work goes on by itself: a page that is closed must not leave half an app behind.
func (s *Server) awaitSetup(r *request) (any, error) {
	s.microsoftMu.Lock()
	defer s.microsoftMu.Unlock()
	w, now := s.microsoft, time.Now()
	switch {
	case w == nil || w.want == nil || w.user != r.user.ID:
		return nil, bad(http.StatusConflict, "Es läuft keine Einrichtung. Fang bitte noch einmal an.")
	case w.over:
		s.microsoft = nil
		return object{"done": true}, microsoftProblem(w.wrong)
	case w.busy:
		return object{"making": true}, nil
	case now.After(w.until):
		s.microsoft = nil
		return nil, bad(http.StatusConflict, "Der Code ist abgelaufen. Fang bitte noch einmal an.")
	case now.Before(w.next):
		return object{"waiting": true}, nil
	}
	w.next = now.Add(time.Duration(w.code.Interval) * time.Second)
	w.busy = true
	known := make(chan struct{}) // whether the code was typed in
	var once sync.Once
	tell := func() { once.Do(func() { close(known) }) }
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 4*time.Minute)
	go func() {
		defer cancel()
		defer tell()
		made, err := s.Inbox.Graph.FinishSetup(ctx, w.code.Device, *w.want, tell)
		if err == nil {
			err = s.keepSetup(ctx, made, *w.want)
		}
		s.microsoftMu.Lock()
		defer s.microsoftMu.Unlock()
		w.busy = false
		if !errors.Is(err, graph.ErrWaiting) {
			w.over, w.wrong = true, err
		}
	}()
	s.microsoftMu.Unlock()
	select {
	case <-known:
	case <-r.Context().Done():
	}
	s.microsoftMu.Lock()
	return object{"waiting": !w.over && !w.busy, "making": w.busy}, nil
}

// keepSetup stores what was made, as if a person had typed it in.
func (s *Server) keepSetup(ctx context.Context, made *graph.Made, want graph.Wanted) error {
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return err
	}
	set.GraphSignIn, set.GraphTenant, set.GraphClient, set.GraphAccount = store.GraphApp, made.Tenant, made.App, ""
	set.GraphObject, set.GraphExpires, set.GraphLimited = made.Object, made.Expires.Format(time.DateOnly), want.Limited
	s.Inbox.Graph.Forget()
	return errors.Join(s.Store.SetSecret(ctx, store.GraphSecret, made.Secret), s.Store.SetSecret(ctx, store.GraphToken, ""), s.Store.SaveSettings(ctx, set))
}
