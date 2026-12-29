package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pk95ticket/internal/inbox"
	"pk95ticket/internal/outbox"
	"pk95ticket/internal/store"
)

// The portal is for people outside the house. Its routes know only a Contact, never a User; what
// they answer is put together field by field here, so nothing new in a ticket gets out by itself.

const (
	portalCookie  = "pk95ticket_portal"
	portalPath    = "/api/portal"
	inviteFor     = 7 * 24 * time.Hour
	portalUpload  = 25 << 20
	portalFiles   = 10
	portalPerHour = 30 // messages of one contact
)

type visit struct {
	*request
	contact *store.Contact
}

// portal adds a route of the portal. open: also without being signed in.
func (s *Server) portal(method, path string, open bool, h func(v *visit) (any, error)) {
	s.handle(method+" "+portalPath+path, everybody, func(r *request) (any, error) {
		r.user = nil // whoever works here is nobody special there
		set, err := s.Store.Settings(r.Context())
		if err != nil {
			return nil, err
		}
		if !set.PortalOn {
			return nil, bad(http.StatusNotFound, "Das Kundenportal ist nicht eingeschaltet.")
		}
		v := &visit{request: r}
		if c, err := r.Cookie(portalCookie); err == nil {
			if v.contact, err = s.Store.SessionContact(r.Context(), c.Value); err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
		}
		if v.contact == nil && !open {
			return nil, bad(http.StatusUnauthorized, "Bitte melden Sie sich an.")
		}
		return h(v)
	})
}

func (s *Server) portalRoutes() {
	s.portal("GET", "/session", true, s.portalSession)
	s.portal("POST", "/login", true, s.portalLogin)
	s.portal("POST", "/logout", true, s.portalLogout)
	s.portal("POST", "/invite/check", true, s.portalInvited)
	s.portal("POST", "/invite", true, s.portalAccept)
	s.portal("GET", "/tickets", false, s.portalTickets)
	s.portal("POST", "/tickets", false, s.portalNew)
	s.portal("GET", "/tickets/{id}", false, s.portalTicket)
	s.portal("POST", "/tickets/{id}/messages", false, s.portalAnswer)
	s.portal("POST", "/tickets/{id}/appointments/{date}", false, s.portalDate)
	s.portal("GET", "/tickets/{id}/files/{file}", false, s.portalFile)
	s.portal("GET", "/tickets/{id}/reports/{report}", false, s.portalReport)

	s.handle("GET /api/customers/{id}/contacts", catalog, func(r *request) (any, error) { return s.Store.Contacts(r.Context(), r.id()) })
	s.handle("POST /api/customers/{id}/contacts", catalog, s.saveContact)
	s.handle("PUT /api/contacts/{id}", catalog, s.saveContact)
	s.handle("DELETE /api/contacts/{id}", catalog, func(r *request) (any, error) { return done(s.Store.DeleteContact(r.Context(), r.id())) })
	s.handle("POST /api/contacts/{id}/invite", catalog, s.invite)
}

// --- sign-in of a contact ---

func (s *Server) portalSession(v *visit) (any, error) {
	set, err := s.Store.Settings(v.Context())
	if err != nil {
		return nil, err
	}
	out := object{"company": set.Company, "demo": s.Demo}
	if v.contact != nil {
		out["contact"] = object{"name": v.contact.Name, "email": v.contact.Email, "customer": v.contact.Customer}
		out["text"], out["company_contact"] = set.PortalText, set.CompanyContact
	}
	return out, nil
}

func (s *Server) portalSignIn(v *visit, contact int64, remember bool) error {
	token := newToken()
	if err := s.Store.AddContactSession(v.Context(), token, contact, remember); err != nil {
		return err
	}
	c := &http.Cookie{Name: portalCookie, Value: token, Path: portalPath, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.https(v.Request)}
	if remember {
		c.MaxAge = 30 * 24 * 3600
	}
	http.SetCookie(v.w, c)
	return nil
}

func (s *Server) portalLogin(v *visit) (any, error) {
	in, err := decode[struct {
		Email, Password string
		Remember        bool
	}](v.request)
	if err != nil {
		return nil, err
	}
	in.Email = strings.TrimSpace(in.Email)
	keys := []string{"portal-ip:" + s.visitor(v.Request), "portal:" + strings.ToLower(in.Email)}
	if !s.Demo && !s.brake.take(keys...) {
		return nil, bad(http.StatusTooManyRequests, "Zu viele Versuche. Bitte warten Sie 15 Minuten.")
	}
	k, err := s.Store.ContactByEmail(v.Context(), in.Email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	stored := dummy
	if k != nil && k.Ready {
		stored = []byte(k.Password)
	}
	if bcrypt.CompareHashAndPassword(stored, []byte(in.Password)) != nil || k == nil || !k.Ready || !k.Active {
		return nil, bad(http.StatusUnauthorized, "E-Mail-Adresse oder Passwort ist falsch.")
	}
	s.brake.reset(keys...)
	return done(s.portalSignIn(v, k.ID, in.Remember))
}

func (s *Server) portalLogout(v *visit) (any, error) {
	http.SetCookie(v.w, &http.Cookie{Name: portalCookie, Path: portalPath, MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	c, err := v.Cookie(portalCookie)
	if err != nil {
		return done(nil)
	}
	return done(s.Store.EndContactSession(v.Context(), c.Value))
}

const inviteOver = "Diese Einladung ist abgelaufen oder schon benutzt. Bitte lassen Sie sich eine neue schicken."

func (s *Server) portalInvited(v *visit) (any, error) {
	in, err := decode[struct{ Token string }](v.request)
	if err != nil {
		return nil, err
	}
	k, err := s.Store.Invited(v.Context(), in.Token)
	if errors.Is(err, store.ErrNotFound) {
		return nil, bad(http.StatusNotFound, inviteOver)
	}
	if err != nil {
		return nil, err
	}
	return object{"name": k.Name, "email": k.Email}, nil
}

func (s *Server) portalAccept(v *visit) (any, error) {
	in, err := decode[struct{ Token, Password string }](v.request)
	if err != nil {
		return nil, err
	}
	c := checks{}
	c.password("password", in.Password)
	if err := c.err(); err != nil {
		return nil, err
	}
	if _, err := s.Store.Invited(v.Context(), in.Token); errors.Is(err, store.ErrNotFound) { // before the costly hash
		return nil, bad(http.StatusNotFound, inviteOver)
	}
	pw, err := hash(in.Password)
	if err != nil {
		return nil, err
	}
	k, err := s.Store.AcceptInvite(v.Context(), in.Token, pw)
	if errors.Is(err, store.ErrNotFound) {
		return nil, bad(http.StatusNotFound, inviteOver)
	}
	if err != nil {
		return nil, err
	}
	return done(s.portalSignIn(v, k.ID, false))
}

// --- what a contact sees ---

type portalRow struct {
	ID      int64  `json:"id"`
	Number  string `json:"number"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Contact string `json:"contact"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	Closed  bool   `json:"closed"` // nothing can be added any more
}

func portalRowOf(t store.Ticket) portalRow {
	return portalRow{ID: t.ID, Number: t.Number, Title: t.Title, Status: t.Status, Contact: t.Contact, Created: t.Created, Updated: t.Updated, Closed: t.Billed != 0}
}

func (s *Server) portalTickets(v *visit) (any, error) {
	list, err := s.Store.PortalTickets(v.Context(), v.contact)
	out := []portalRow{}
	for _, t := range list {
		row := portalRowOf(t)
		row.Updated = 0 // would tell when somebody wrote an internal note
		out = append(out, row)
	}
	return out, err
}

type portalAttachment struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Mime string `json:"mime"`
	Size int64  `json:"size"`
}

type portalText struct {
	Own     bool               `json:"own"` // from the customer
	Author  string             `json:"author"`
	Text    string             `json:"text"`
	Created int64              `json:"created"`
	Files   []portalAttachment `json:"files"`
}

// portalThread is the conversation with this customer, oldest first. Internal notes and events are
// no part of it, and neither is a mail that was exchanged with somebody else, a supplier for example.
func (s *Server) portalThread(ctx context.Context, k *store.Contact, d *store.Detail) ([]portalText, error) {
	known := map[string]bool{strings.ToLower(d.Email): true, strings.ToLower(k.Email): true}
	known[""] = false // an entry that does not say whom it went to stays inside
	customers := func(address string) (bool, error) {
		address = strings.ToLower(strings.TrimSpace(address))
		if ok, seen := known[address]; seen {
			return ok, nil
		}
		id, err := s.Store.CustomerByMail(ctx, address)
		known[address] = id == k.CustomerID
		return known[address], err
	}
	out := []portalText{}
	for i := len(d.Events) - 1; i >= 0; i-- {
		e := d.Events[i]
		m := portalText{Author: e.Author, Text: e.Text, Created: e.Created, Files: []portalAttachment{}}
		address := ""
		switch e.Kind {
		case "portal":
			m.Own, m.Author, address = true, nameOf(e.Author), k.Email
		case "mail":
			m.Own, m.Author, address = true, nameOf(e.Author), addressOf(e.Author)
		case "reply":
			var head string
			head, m.Text, _ = strings.Cut(e.Text, "\n\n")
			first, _, _ := strings.Cut(head, "\n")
			address = strings.TrimPrefix(first, "An: ")
		default:
			continue
		}
		if ok, err := customers(address); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		for _, f := range d.Files {
			if f.EventID == e.ID {
				m.Files = append(m.Files, portalAttachment{f.ID, f.Name, f.Mime, f.Size})
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// addressOf is the address in "Name <address>".
func addressOf(author string) string {
	if i := strings.LastIndex(author, "<"); i >= 0 {
		return strings.TrimSuffix(author[i+1:], ">")
	}
	return author
}

func nameOf(author string) string {
	if i := strings.LastIndex(author, " <"); i > 0 {
		return author[:i]
	}
	return author
}

func (s *Server) portalTicket(v *visit) (any, error) {
	d, err := s.Store.PortalDetail(v.Context(), v.contact, v.id())
	if err != nil {
		return nil, err
	}
	thread, err := s.portalThread(v.Context(), v.contact, d)
	if err != nil {
		return nil, err
	}
	out := struct {
		portalRow
		Messages     []portalText `json:"messages"`
		Appointments []object     `json:"appointments"`
		Reports      []object     `json:"reports"`
	}{portalRowOf(d.Ticket), thread, []object{}, []object{}}
	out.Updated = 0
	for _, a := range d.Appointments {
		if a.Kind != store.Visit { // what we reserve for ourselves
			continue
		}
		out.Appointments = append(out.Appointments, object{"id": a.ID, "day": a.Day, "start": a.Start, "minutes": a.Minutes, "user": a.User, "answer": a.Answer,
			"open": !out.Closed && a.Day >= time.Now().Format(time.DateOnly)})
	}
	for _, r := range d.Reports {
		out.Reports = append(out.Reports, object{"id": r.ID, "signer": r.Signer, "created": r.Created})
	}
	return out, nil
}

func (r *request) path(name string) int64 {
	n, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return n
}

// portalFile serves an attachment, if it is part of the conversation.
func (s *Server) portalFile(v *visit) (any, error) {
	d, err := s.Store.PortalDetail(v.Context(), v.contact, v.id())
	if err != nil {
		return nil, err
	}
	thread, err := s.portalThread(v.Context(), v.contact, d)
	if err != nil {
		return nil, err
	}
	for _, m := range thread {
		for _, f := range m.Files {
			if f.ID == v.path("file") {
				return s.serveFile(v.request, f.ID)
			}
		}
	}
	return nil, store.ErrNotFound
}

// portalReport is a report the customer signed, as it was then.
func (s *Server) portalReport(v *visit) (any, error) {
	d, err := s.Store.PortalDetail(v.Context(), v.contact, v.id())
	if err != nil {
		return nil, err
	}
	for _, r := range d.Reports {
		if r.ID != v.path("report") {
			continue
		}
		full, err := s.Store.Report(v.Context(), r.ID)
		if err != nil {
			return nil, err
		}
		var data report
		if err := json.Unmarshal(full.Data, &data); err != nil {
			return nil, err
		}
		if c := data.Customer; c != nil { // what stands on the paper, not our settings for them
			data.Customer = &store.Customer{Name: c.Name, Street: c.Street, Zip: c.Zip, City: c.City}
		}
		return object{"signer": full.Signer, "created": full.Created, "signature": full.Signature, "data": data}, nil
	}
	return nil, store.ErrNotFound
}

// portalInput reads what a contact wrote, with its files.
func (s *Server) portalInput(v *visit) (map[string]string, []store.Upload, error) {
	v.Body = http.MaxBytesReader(v.w, v.Body, portalUpload)
	parts, err := v.MultipartReader()
	if err != nil {
		return nil, nil, bad(http.StatusBadRequest, "Die Anfrage war nicht lesbar.")
	}
	fields, files := map[string]string{}, []store.Upload{}
	for {
		p, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err == nil {
			var data []byte
			if data, err = io.ReadAll(p); err == nil {
				if p.FileName() == "" {
					fields[p.FormName()] = string(data)
				} else if len(data) > 0 {
					files = append(files, inbox.Upload(p.FileName(), p.Header.Get("Content-Type"), data))
				}
			}
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, nil, bad(http.StatusRequestEntityTooLarge, "Das ist zu groß. Erlaubt sind bis zu 25 MB auf einmal.")
		}
		if err != nil {
			return nil, nil, bad(http.StatusBadRequest, "Die Anfrage war nicht lesbar.")
		}
	}
	if len(files) > portalFiles {
		return nil, nil, bad(http.StatusUnprocessableEntity, fmt.Sprintf("Bitte höchstens %d Dateien auf einmal.", portalFiles))
	}
	if !s.flood.take("contact:" + strconv.FormatInt(v.contact.ID, 10)) {
		return nil, nil, bad(http.StatusTooManyRequests, "Das waren sehr viele Nachrichten in kurzer Zeit. Bitte versuchen Sie es später noch einmal.")
	}
	return fields, files, nil
}

func (s *Server) portalNew(v *visit) (any, error) {
	in, files, err := s.portalInput(v)
	if err != nil {
		return nil, err
	}
	c := checks{}
	title := c.require("title", oneLine(in["title"]), 200, "Bitte sagen Sie in wenigen Worten, worum es geht.")
	text := c.require("text", in["text"], 20000, "Bitte beschreiben Sie Ihr Anliegen.")
	if err := c.err(); err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(v.Context())
	if err != nil {
		return nil, err
	}
	t := store.Ticket{Title: title, Description: text, Priority: "normal", Accepted: !set.ReviewNew}
	if in["blocked"] == "true" {
		t.Priority = "high"
	}
	return created(s.Store.PortalMessage(v.Context(), v.contact, t, text, files))
}

func (s *Server) portalAnswer(v *visit) (any, error) {
	in, files, err := s.portalInput(v)
	if err != nil {
		return nil, err
	}
	c := checks{}
	text := c.require("text", in["text"], 20000, "Bitte schreiben Sie etwas dazu.")
	if err := c.err(); err != nil {
		return nil, err
	}
	_, err = s.Store.PortalMessage(v.Context(), v.contact, store.Ticket{ID: v.id()}, text, files)
	if errors.Is(err, store.ErrLocked) {
		return nil, bad(http.StatusConflict, "Dieses Ticket ist abgeschlossen. Bitte legen Sie ein neues an.")
	}
	return done(err)
}

// portalDate is the answer to an appointment: it suits, or another time would be better.
func (s *Server) portalDate(v *visit) (any, error) {
	in, err := decode[struct{ Answer, Text string }](v.request)
	if err != nil {
		return nil, err
	}
	c := checks{}
	c.add(in.Answer == store.AnswerYes || in.Answer == store.AnswerOther, "answer", "Diese Antwort gibt es nicht.")
	in.Text = c.limit("text", in.Text, 2000)
	if in.Answer == store.AnswerOther {
		c.add(in.Text != "", "text", "Bitte schreiben Sie, wann es Ihnen passt.")
	} else {
		in.Text = ""
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	if !s.flood.take("contact:" + strconv.FormatInt(v.contact.ID, 10)) {
		return nil, bad(http.StatusTooManyRequests, "Das waren sehr viele Nachrichten in kurzer Zeit. Bitte versuchen Sie es später noch einmal.")
	}
	err = s.Store.AnswerAppointment(v.Context(), v.contact, v.id(), v.path("date"), in.Answer, in.Text)
	if errors.Is(err, store.ErrLocked) {
		return nil, bad(http.StatusConflict, "Dieses Ticket ist abgeschlossen. Bitte legen Sie ein neues an.")
	}
	return done(err)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// --- who may sign in, from inside ---

func (s *Server) saveContact(r *request) (any, error) {
	k, err := decode[store.Contact](r)
	if err != nil {
		return nil, err
	}
	k.ID, k.CustomerID = 0, r.id()
	if r.Method == http.MethodPut {
		old, err := s.Store.Contact(r.Context(), r.id())
		if err != nil {
			return nil, err
		}
		k.ID, k.CustomerID = old.ID, old.CustomerID
	} else if _, err := s.Store.Customer(r.Context(), k.CustomerID); err != nil {
		return nil, err
	}
	c := checks{}
	k.Name = c.require("name", oneLine(strings.NewReplacer("<", "", ">", "").Replace(k.Name)), 120, "Bitte einen Namen eingeben.")
	k.Email = strings.ToLower(c.email("email", c.require("email", k.Email, 200, "Bitte die E-Mail-Adresse eingeben.")))
	k.Phone = c.limit("phone", k.Phone, 60)
	if other, err := s.Store.ContactByEmail(r.Context(), k.Email); err == nil && other.ID != k.ID {
		c.add(false, "email", "Mit dieser Adresse gibt es schon einen Zugang, bei "+other.Customer+".")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveContact(r.Context(), k))
}

// address is where the app is reached, for links.
func (s *Server) address(r *request, set store.Settings) string {
	if set.PublicURL != "" {
		return set.PublicURL
	}
	host := r.Host
	if h := r.Header.Get("X-Forwarded-Host"); h != "" && s.fromProxy(r.Request) {
		host = h
	}
	if s.https(r.Request) {
		return "https://" + host
	}
	return "http://" + host
}

// invite makes a link for setting the password. It is shown once, and mailed if the person asks for
// that. The token stands behind the #, so it reaches no server and no log on the way.
func (s *Server) invite(r *request) (any, error) {
	in, err := decode[struct{ Mail bool }](r)
	if err != nil {
		return nil, err
	}
	k, err := s.Store.Contact(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	switch {
	case !set.PortalOn:
		return nil, bad(http.StatusConflict, "Das Kundenportal ist ausgeschaltet. Einschalten kann es ein Administrator unter Einstellungen, Kundenportal.")
	case !k.Active:
		return nil, bad(http.StatusConflict, "Dieser Zugang ist gesperrt.")
	case in.Mail && s.Demo:
		return nil, bad(http.StatusForbidden, "Die Demo verschickt keine E-Mails.")
	case in.Mail && !set.SMTPOn:
		return nil, bad(http.StatusConflict, "Der Versand ist ausgeschaltet. Einschalten kann ihn ein Administrator unter Einstellungen, Postfach.")
	}
	token, until := newToken(), time.Now().Add(inviteFor)
	if err := s.Store.Invite(r.Context(), k.ID, token, until); err != nil {
		return nil, err
	}
	link := s.address(r, set) + "/portal/invite#" + token
	out := object{"link": link, "until": until.Unix()}
	if !in.Mail {
		return out, nil
	}
	password, err := s.Store.Secret(r.Context(), store.SMTPPassword)
	if err != nil {
		return nil, err
	}
	text := fmt.Sprintf("Guten Tag %s,\n\nim Kundenportal können Sie uns Anliegen schreiben und jederzeit sehen, wie weit wir sind. Mit diesem Link legen Sie Ihr Passwort fest:\n\n%s\n\nDer Link gilt bis zum %s und nur einmal. Danach melden Sie sich mit Ihrer E-Mail-Adresse %s an: %s/portal",
		k.Name, link, until.Format("02.01.2006"), k.Email, s.address(r, set))
	if set.Signature != "" {
		text += "\n\n" + set.Signature
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	subject := "Ihr Zugang zum Kundenportal"
	if set.Company != "" {
		subject += " von " + set.Company
	}
	if _, err := outbox.Send(ctx, smtpAccount(set, password), outbox.Message{FromName: set.Company, From: set.SMTPFrom, To: k.Email, Subject: subject, Text: text}); err != nil {
		var failed *outbox.Error
		if errors.As(err, &failed) {
			slog.Warn("invitation not sent", "contact", k.ID, "error", failed.Err)
			return nil, bad(http.StatusBadGateway, failed.Text+" Die Einladung ist nicht verschickt.")
		}
		return nil, err
	}
	return out, nil
}
