package api

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/text/encoding/charmap"

	"pk95ticket/internal/assist"
	"pk95ticket/internal/billing"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/notify"
	"pk95ticket/internal/roads"
	"pk95ticket/internal/store"
)

func (s *Server) routes() {
	s.handle("GET /api/health", everybody, func(*request) (any, error) { return map[string]string{"status": "ok", "version": s.Version}, nil })
	s.handle("GET /api/session", everybody, s.session)
	s.handle("POST /api/setup", everybody, s.setup)
	s.handle("POST /api/login", everybody, s.login)
	s.handle("POST /api/logout", everybody, s.logout)
	s.handle("POST /api/account/password", staff, s.changePassword)

	s.handle("POST /api/login/passkey/begin", everybody, s.passkeyLoginBegin)
	s.handle("POST /api/login/passkey", everybody, s.passkeyLogin)
	s.handle("GET /api/account/passkeys", staff, s.passkeys)
	s.handle("POST /api/account/passkeys/begin", staff, s.addPasskeyBegin)
	s.handle("POST /api/account/passkeys", staff, s.addPasskey)
	s.handle("DELETE /api/account/passkeys/{id}", staff, s.deletePasskey)
	s.handle("PUT /api/account/passkey-only", staff, s.passkeyOnly)

	s.handle("GET /api/pulse", staff, s.pulse)
	s.handle("GET /api/watches", staff, func(r *request) (any, error) { return s.Store.Watches(r.Context(), r.user.ID) })
	s.handle("POST /api/tickets/{id}/watch", workers, s.startWatch)
	s.handle("POST /api/watches/{id}/pause", staff, func(r *request) (any, error) { return done(s.Store.PauseWatch(r.Context(), r.id(), r.user.ID)) })
	s.handle("POST /api/watches/{id}/save", workers, s.saveWatch)
	s.handle("DELETE /api/watches/{id}", staff, func(r *request) (any, error) { return done(s.Store.DropWatch(r.Context(), r.id(), r.user.ID)) })
	s.handle("GET /api/tickets/{id}/similar", staff, s.similarTickets)
	s.handle("POST /api/tickets/{id}/polish", workers, s.polish)
	s.handle("POST /api/customers/{id}/senders", catalog, s.addSender)
	s.handle("POST /api/customers/{id}/alert-token", admins, s.alertToken)
	s.handle("DELETE /api/customers/{id}/alert-token", admins, func(r *request) (any, error) { return done(s.Store.SetAlertToken(r.Context(), r.id(), "")) })
	s.mux.HandleFunc("POST /api/alerts", s.alert) // with a token of its own, not from a browser
	s.handle("POST /api/settings/check-notify", admins, s.checkNotify)
	s.handle("GET /api/backups", admins, s.backups)
	s.handle("POST /api/backups", admins, s.makeBackup)
	s.handle("POST /api/backups/outside", admins, s.copyOutside)
	s.handle("POST /api/settings/check-outside", admins, s.checkOutside)

	s.handle("GET /api/overview", staff, s.overview)
	s.handle("GET /api/tickets", staff, s.tickets)
	s.handle("GET /api/tickets/count", staff, s.countTickets)
	s.handle("POST /api/tickets", workers, s.saveTicket)
	s.handle("GET /api/tickets/{id}", staff, func(r *request) (any, error) { return s.Store.Detail(r.Context(), r.id()) })
	s.handle("PUT /api/tickets/{id}", workers, s.saveTicket)
	s.handle("DELETE /api/tickets/{id}", admins, func(r *request) (any, error) { return done(s.Store.DeleteTicket(r.Context(), r.id(), r.user.Name)) })
	s.handle("POST /api/tickets/{id}/notes", staff, s.addNote)
	s.handle("POST /api/tickets/{id}/reply", workers, s.reply)
	s.handle("GET /api/tickets/{id}/quote/{event}", workers, s.quote)
	s.handle("POST /api/tickets/{id}/reply-draft", workers, s.replyDraft)
	s.handle("DELETE /api/tickets/{id}/suggestion", workers, func(r *request) (any, error) { return done(s.Store.DropSuggestion(r.Context(), r.id())) })
	s.handle("POST /api/tickets/{id}/positions", editors, s.addPosition)
	s.handle("PUT /api/positions/{id}", reviewers, s.changePosition) // a technician chooses a service, but never changes it
	s.handle("DELETE /api/positions/{id}", editors, s.deletePosition)
	s.handle("POST /api/tickets/{id}/times", editors, s.addTime)
	s.handle("PUT /api/times/{id}", editors, s.changeTime)
	s.handle("DELETE /api/times/{id}", editors, s.deleteTime)
	s.handle("POST /api/tickets/{id}/materials", editors, s.addMaterial)
	s.handle("PUT /api/ticket-materials/{id}", editors, s.changeMaterial)
	s.handle("DELETE /api/ticket-materials/{id}", editors, s.deleteMaterial)
	s.handle("POST /api/tickets/{id}/files", workers, s.addFiles)
	s.handle("GET /api/files/{id}", staff, s.file)
	s.handle("DELETE /api/files/{id}", workers, s.deleteFile)
	s.handle("GET /api/tickets/{id}/report", staff, s.reportPreview)
	s.handle("POST /api/tickets/{id}/reports", workers, s.signReport)
	s.handle("GET /api/reports/{id}", staff, func(r *request) (any, error) { return s.Store.Report(r.Context(), r.id()) })

	s.handle("GET /api/times", staff, s.times)
	s.handle("GET /api/times.csv", staff, s.timesCSV)
	s.handle("POST /api/tickets/{id}/accept", planners, s.accept)
	s.handle("GET /api/appointments", staff, s.appointments)
	s.handle("POST /api/tickets/{id}/appointments", workers, s.saveAppointment)
	s.handle("PUT /api/appointments/{id}", workers, s.saveAppointment)
	s.handle("DELETE /api/appointments/{id}", workers, s.deleteAppointment)
	s.handle("GET /api/billing", billers, s.billing)
	s.handle("POST /api/tickets/{id}/charge", judges, s.judge)
	s.handle("GET /api/handovers", billers, func(r *request) (any, error) { return s.Store.Handovers(r.Context(), r.number("customer")) })
	s.handle("POST /api/handovers/preview", handovers, s.previewHandover)
	s.handle("POST /api/handovers", handovers, s.makeHandover)
	s.handle("GET /api/handovers/{id}/csv", billers, s.handoverCSV)
	s.handle("DELETE /api/handovers/{id}", handovers, func(r *request) (any, error) { return done(s.Store.TakeBack(r.Context(), r.id(), r.user.Name)) })
	s.handle("GET /api/roles", admins, func(r *request) (any, error) { return s.Store.Roles(r.Context()) })
	s.handle("POST /api/roles", admins, s.saveRole)
	s.handle("PUT /api/roles/{id}", admins, s.saveRole)
	s.handle("DELETE /api/roles/{id}", admins, s.deleteRole)

	s.handle("GET /api/customers", staff, func(r *request) (any, error) { return s.Store.Customers(r.Context()) })
	s.handle("GET /api/customers/find", staff, func(r *request) (any, error) {
		return s.Store.FindCustomers(r.Context(), r.URL.Query().Get("q"), 30)
	})
	s.handle("GET /api/customers/{id}", staff, func(r *request) (any, error) { return s.Store.Customer(r.Context(), r.id()) })
	s.handle("GET /api/customers/{id}/overview", staff, s.customerOverview)
	s.handle("GET /api/customers/{id}/persons", staff, func(r *request) (any, error) { return s.Store.Persons(r.Context(), r.id()) })
	s.handle("POST /api/customers/{id}/persons", workers+" "+catalog, s.savePerson) // whoever works there meets them first
	s.handle("PUT /api/persons/{id}", catalog, s.savePerson)
	s.handle("DELETE /api/persons/{id}", catalog, func(r *request) (any, error) { return done(s.Store.DeletePerson(r.Context(), r.id())) })
	s.handle("POST /api/customers", catalog, s.saveCustomer)
	s.handle("PUT /api/customers/{id}", catalog, s.saveCustomer)
	s.handle("GET /api/services", staff, func(r *request) (any, error) { return s.Store.Services(r.Context()) })
	s.handle("POST /api/services", catalog, s.saveService)
	s.handle("PUT /api/services/{id}", catalog, s.saveService)
	s.handle("GET /api/materials", staff, s.materials)
	s.handle("POST /api/materials", catalog, s.saveMaterial)
	s.handle("PUT /api/materials/{id}", catalog, s.saveMaterial)
	s.handle("POST /api/materials/import", catalog, s.importMaterials)

	s.handle("GET /api/mails", planners, s.mails)
	s.handle("GET /api/mails/{id}", planners, func(r *request) (any, error) { return s.Store.Mail(r.Context(), r.id()) })
	s.handle("POST /api/mails/{id}/ticket", planners, s.mailToTicket)
	s.handle("POST /api/mails/fetch", planners, s.fetchMails)

	s.handle("GET /api/settings", admins, s.settings)
	s.handle("PUT /api/settings", admins, s.saveSettings)
	s.handle("POST /api/settings/check-mail", admins, s.checkMail)
	s.handle("POST /api/settings/check-smtp", admins, s.checkSMTP)
	s.handle("POST /api/settings/check-microsoft", admins, s.checkMicrosoft)
	s.handle("POST /api/microsoft/signin", admins, s.beginMicrosoft)
	s.handle("GET /api/microsoft/signin", admins, s.awaitMicrosoft)
	s.handle("DELETE /api/microsoft/signin", admins, s.leaveMicrosoft)
	s.handle("POST /api/microsoft/setup", admins, s.beginSetup)
	s.handle("GET /api/microsoft/setup", admins, s.awaitSetup)
	s.handle("POST /api/settings/check-ai", admins, s.checkAI)
	s.handle("GET /api/ai/log", admins, s.aiLog)
	s.handle("GET /api/ai/log.csv", admins, s.aiLogCSV)
	s.handle("GET /api/ai/log/{id}", admins, s.aiText)
	s.handle("GET /api/numbers/{number}", staff, func(r *request) (any, error) {
		id, err := s.Store.ByNumber(r.Context(), r.PathValue("number"))
		if err == nil && id == 0 {
			err = store.ErrNotFound
		}
		return object{"id": id}, err
	})
	s.handle("GET /api/users", staff, func(r *request) (any, error) { return s.Store.Users(r.Context()) })
	s.handle("POST /api/users", admins, s.saveUser)
	s.handle("PUT /api/users/{id}", admins, s.saveUser)

	s.contractRoutes()
	s.fasterRoutes()
	s.portalRoutes()
	s.dayRoutes()
	s.projectRoutes()
	s.monthRoutes()
	s.roadRoutes()
	s.workdayRoutes()

	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		s.fail(w, bad(http.StatusNotFound, "Diese Adresse gibt es nicht."))
	})
}

type object map[string]any

func done(err error) (any, error) { return object{"ok": true}, err }

func created(id int64, err error) (any, error) { return object{"id": id}, err }

// checks collects what is wrong with the fields of a form.
type checks map[string]string

func (c checks) require(name, value string, limit int, text string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		c[name] = text
	}
	return c.limit(name, value, limit)
}

func (c checks) limit(name, value string, limit int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > limit {
		c[name] = fmt.Sprintf("Höchstens %d Zeichen.", limit)
	}
	return value
}

func (c checks) add(ok bool, name, text string) {
	if !ok && c[name] == "" {
		c[name] = text
	}
}

func (c checks) err() error {
	if len(c) == 0 {
		return nil
	}
	return &problem{Status: http.StatusUnprocessableEntity, Text: "Bitte prüfe die Eingaben.", Fields: c}
}

const (
	maxQuantity = 100_000_000 // 100,000 pieces
)

func (c checks) quantity(v int64) {
	c.add(v > 0 && v <= maxQuantity, "quantity", "Bitte eine Menge über 0 eingeben.")
}

func validDay(v string) bool { _, err := time.Parse(time.DateOnly, v); return err == nil }

func (c checks) email(name, value string) string {
	value = c.limit(name, value, 200)
	if value != "" {
		a, err := mail.ParseAddress(value)
		c.add(err == nil && a.Address == value, name, "Das ist keine E-Mail-Adresse. Beispiel: max@example.com")
	}
	return value
}

const maxCc = 20

// emails reads a list of addresses as people type or paste it: separated by commas, semicolons or
// lines, also with names. Each is in it once, and none of those in without.
func (c checks) emails(name, value string, without ...string) []string {
	out := []string{}
	for _, v := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '\r' }) {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		a, err := mail.ParseAddress(v)
		if err != nil || len(a.Address) > 200 {
			c.add(false, name, "„"+v+"“ ist keine E-Mail-Adresse. Mehrere trennst du mit einem Komma.")
			return nil
		}
		known := func(x string) bool { return strings.EqualFold(x, a.Address) }
		if !slices.ContainsFunc(out, known) && !slices.ContainsFunc(without, known) {
			out = append(out, a.Address)
		}
	}
	c.add(len(out) <= maxCc, name, fmt.Sprintf("Höchstens %d Adressen.", maxCc))
	return out
}

// --- session and accounts ---

func (s *Server) session(r *request) (any, error) {
	out := object{"version": s.Version, "demo": s.Demo}
	if r.user == nil {
		users, err := s.Store.Users(r.Context())
		if err != nil {
			return nil, err
		}
		out["setup"] = len(users) == 0
		host := r.Host
		if h := r.Header.Get("X-Forwarded-Host"); h != "" && s.fromProxy(r.Request) {
			host = h
		}
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		out["passkeys"], err = s.Store.HasPasskeys(r.Context(), strings.ToLower(host))
		return out, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	layout, err := s.Store.Layout(r.Context(), r.user.ID)
	out["home"] = layout != nil && layout.Home
	out["user"] = r.user
	out["settings"] = object{"company": set.Company, "number_pattern": set.NumberPattern(), "interval": set.Interval, "grouping": set.Grouping, "mail_on": set.MailOn,
		"ai_mail": assist.On(set, store.AIMail), "ai_reply": s.Demo || assist.On(set, store.AIReply), "smtp_on": s.Demo || set.SMTPOn, "ai_polish": s.Demo || assist.On(set, store.AIPolish), "ai_solve": s.Demo || assist.On(set, store.AISolve), "ai_summary": s.Demo || assist.On(set, store.AISummary), "ai_chat_note": s.Demo || assist.On(set, store.AIChatNote), "ai_call": s.callOn(set), "signature": set.Signature, "portal_on": set.PortalOn, "sla_on": set.SLAOn, "map_on": set.MapOn}
	return out, err
}

const minPassword = 10

func (c checks) password(name, v string) {
	c.add(utf8.RuneCountInString(v) >= minPassword, name, fmt.Sprintf("Mindestens %d Zeichen.", minPassword))
	c.add(len(v) <= 72, name, "Höchstens 72 Zeichen, Umlaute zählen doppelt.") // all bcrypt looks at
}

// hashCost is a variable for the tests, which would spend most of their time here.
var hashCost = bcrypt.DefaultCost

func hash(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), hashCost)
	return string(h), err
}

func (s *Server) setup(r *request) (any, error) {
	in, err := decode[struct{ Code, Name, Login, Password string }](r)
	if err != nil {
		return nil, err
	}
	if !s.brake.take("setup") {
		return nil, bad(http.StatusTooManyRequests, "Zu viele Versuche. Bitte warte 15 Minuten.")
	}
	want := s.setupCode()
	if want == "" || subtle.ConstantTimeCompare([]byte(want), []byte(strings.TrimSpace(in.Code))) != 1 {
		return nil, &problem{Status: http.StatusUnprocessableEntity, Text: "Bitte prüfe die Eingaben.", Fields: checks{"code": "Der Code stimmt nicht. Er steht im Protokoll des Servers."}}
	}
	s.brake.reset("setup")
	c := checks{}
	in.Name = c.require("name", in.Name, 120, "Bitte einen Namen eingeben.")
	in.Login = c.require("login", in.Login, 60, "Bitte einen Benutzernamen eingeben.")
	c.password("password", in.Password)
	if err := c.err(); err != nil {
		return nil, err
	}
	pw, err := hash(in.Password)
	if err != nil {
		return nil, err
	}
	id, ok, err := s.Store.AddFirstUser(r.Context(), store.User{Login: in.Login, Name: in.Name, Password: pw})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, bad(http.StatusConflict, "PK95 Ticket ist schon eingerichtet.")
	}
	_ = os.Remove(s.codeFile())
	return done(s.signIn(r, id, false))
}

// dummy makes an unknown login name take as long as a wrong password.
var dummy, _ = bcrypt.GenerateFromPassword([]byte("pk95ticket"), bcrypt.DefaultCost)

func (s *Server) login(r *request) (any, error) {
	in, err := decode[struct {
		Login, Password string
		Remember        bool
	}](r)
	if err != nil {
		return nil, err
	}
	in.Login = strings.TrimSpace(in.Login)
	keys := []string{"ip:" + s.visitor(r.Request), "login:" + strings.ToLower(in.Login)}
	if !s.Demo && !s.brake.take(keys...) {
		return nil, bad(http.StatusTooManyRequests, "Zu viele Versuche. Bitte warte 15 Minuten.")
	}
	u, err := s.Store.UserByLogin(r.Context(), in.Login)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	stored := dummy
	if u != nil {
		stored = []byte(u.Password)
	}
	if bcrypt.CompareHashAndPassword(stored, []byte(in.Password)) != nil || u == nil || !u.Active {
		return nil, bad(http.StatusUnauthorized, "Benutzername oder Passwort ist falsch.")
	}
	s.brake.reset(keys...)
	if u.PasskeyOnly { // said only to somebody who knows the password
		return nil, bad(http.StatusForbidden, "Bei diesem Konto genügt das Passwort allein nicht. Melde dich mit deinem Passkey an.")
	}
	return done(s.signIn(r, u.ID, in.Remember))
}

func (s *Server) logout(r *request) (any, error) {
	http.SetCookie(r.w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	return done(s.Store.EndSession(r.Context(), r.token()))
}

func (s *Server) changePassword(r *request) (any, error) {
	in, err := decode[struct{ Old, New string }](r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "In der Demo bleibt das Passwort, wie es ist.")
	}
	key := "password:" + strconv.FormatInt(r.user.ID, 10)
	if !s.brake.take(key) {
		return nil, bad(http.StatusTooManyRequests, "Zu viele Versuche. Bitte warte 15 Minuten.")
	}
	c := checks{}
	c.password("new", in.New)
	if bcrypt.CompareHashAndPassword([]byte(r.user.Password), []byte(in.Old)) != nil {
		c["old"] = "Das bisherige Passwort stimmt nicht."
	} else {
		s.brake.reset(key)
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	u := *r.user
	if u.Password, err = hash(in.New); err != nil {
		return nil, err
	}
	return done(s.Store.UpdateUser(r.Context(), u, r.token()))
}

func (s *Server) saveUser(r *request) (any, error) {
	in, err := decode[struct {
		store.User
		Password string `json:"password"`
	}](r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "In der Demo bleiben die Benutzer, wie sie sind.")
	}
	u := in.User
	u.ID = r.id()
	c := checks{}
	u.Name = c.require("name", u.Name, 120, "Bitte einen Namen eingeben.")
	u.Login = c.require("login", u.Login, 60, "Bitte einen Benutzernamen eingeben.")
	roles, err := s.Store.Roles(r.Context())
	if err != nil {
		return nil, err
	}
	u.Roles = slices.DeleteFunc(u.Roles, func(id int64) bool { return !slices.ContainsFunc(roles, func(v store.Role) bool { return v.ID == id }) })
	c.add(len(u.Roles) > 0, "roles", "Bitte mindestens eine Rolle wählen.")
	if u.ID == 0 || in.Password != "" {
		c.password("password", in.Password)
	}
	if other, err := s.Store.UserByLogin(r.Context(), u.Login); err == nil && other.ID != u.ID {
		c["login"] = "Diesen Benutzernamen gibt es schon."
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	u.PasskeyOnly = false // a new password from an administrator is the way back in without a passkey
	if in.Password != "" {
		if u.Password, err = hash(in.Password); err != nil {
			return nil, err
		}
	}
	if u.ID == 0 {
		u.Active = true
		return created(s.Store.AddUser(r.Context(), u))
	}
	if in.Password == "" {
		old, err := s.Store.User(r.Context(), u.ID)
		if err != nil {
			return nil, err
		}
		u.Password, u.PasskeyOnly = old.Password, old.PasskeyOnly
	}
	err = s.Store.UpdateUser(r.Context(), u, r.token())
	if errors.Is(err, store.ErrInUse) {
		return nil, bad(http.StatusConflict, "Mindestens ein aktiver Administrator muss bleiben.")
	}
	return done(err)
}

// --- tickets ---

func (s *Server) overview(r *request) (any, error) {
	counts, err := s.Store.Counts(r.Context(), r.user.ID)
	if err != nil {
		return nil, err
	}
	mine, err := s.Store.Tickets(r.Context(), store.Filter{Assignee: r.user.ID, Limit: 8})
	if err != nil {
		return nil, err
	}
	free, err := s.Store.Tickets(r.Context(), store.Filter{Assignee: -1, Limit: 8})
	if err != nil {
		return nil, err
	}
	cur, err := s.Store.Cursor(r.Context())
	if err != nil {
		return nil, err
	}
	today := time.Now()
	dates, err := s.Store.Appointments(r.Context(), today.Format(time.DateOnly), today.AddDate(0, 0, 7).Format(time.DateOnly), r.user.ID)
	out := object{"counts": counts, "mine": mine, "unassigned": free, "mail_error": cur.Error, "appointments": dates}
	if err == nil && r.user.Can(store.RightAdmin) {
		var set store.Settings
		if set, err = s.Store.Settings(r.Context()); err == nil && (set.SMTPOn && set.SMTPVia == store.ViaGraph || set.MailOn && set.MailVia == store.ViaGraph) && set.GraphSignIn == store.GraphApp {
			if ends, bad := time.Parse(time.DateOnly, set.GraphExpires); bad == nil && time.Until(ends) < 30*24*time.Hour {
				out["microsoft_ends"] = set.GraphExpires
			}
		}
	}
	return out, err
}

func filterOf(r *request) store.Filter {
	q := r.URL.Query()
	return store.Filter{State: q.Get("state"), Query: q.Get("q"), Customer: r.number("customer"), Assignee: r.number("assignee"), Priority: q.Get("priority"), Asleep: q.Get("asleep") != ""}
}

func (s *Server) tickets(r *request) (any, error) { return s.Store.Tickets(r.Context(), filterOf(r)) }

// countTickets is for a tile that shows nothing but the number.
func (s *Server) countTickets(r *request) (any, error) {
	n, err := s.Store.CountTickets(r.Context(), filterOf(r))
	return object{"count": n}, err
}

func (s *Server) saveTicket(r *request) (any, error) {
	in, err := decode[struct {
		store.Ticket
		TemplateID int64 `json:"template_id"` // its service and checklist go along with a new ticket
	}](r)
	if err != nil {
		return nil, err
	}
	t := in.Ticket
	t.ID, t.Source = r.id(), "app"
	if t.Status == "" {
		t.Status = store.StatusNew
	}
	if t.Priority == "" {
		t.Priority = "normal"
	}
	c := checks{}
	t.Title = c.require("title", t.Title, 200, "Bitte einen Titel eingeben.")
	t.Description = c.limit("description", t.Description, 200000)
	t.Contact = c.limit("contact", t.Contact, 200)
	t.Phone = c.limit("phone", t.Phone, 60)
	t.Email = c.email("email", t.Email)
	c.add(store.StatusNames[t.Status] != "", "status", "Diesen Status gibt es nicht.")
	c.add(store.PriorityNames[t.Priority] != "", "priority", "Diese Priorität gibt es nicht.")
	c.add(t.Due == "" || validDay(t.Due), "due", "Das ist kein Datum.")
	if t.CustomerID != 0 {
		_, err := s.Store.Customer(r.Context(), t.CustomerID)
		c.add(err == nil, "customer_id", "Diesen Kunden gibt es nicht.")
	}
	if t.AssigneeID != 0 {
		_, err := s.Store.User(r.Context(), t.AssigneeID)
		c.add(err == nil, "assignee_id", "Diesen Benutzer gibt es nicht.")
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	if t.ID == 0 {
		if err := r.allowed(nil, t); err != nil {
			return nil, err
		}
		t.Accepted = r.user.Can(store.RightPlan) || !set.ReviewNew
		service, points := int64(0), []string(nil)
		if in.TemplateID != 0 {
			v, err := s.Store.Template(r.Context(), in.TemplateID)
			if err != nil {
				return nil, err
			}
			service, points = v.ServiceID, store.Points(v.Checklist)
		}
		return created(s.Store.AddTicketWith(r.Context(), t, service, points, r.user.Name))
	}
	old, err := s.Store.Ticket(r.Context(), t.ID)
	if err != nil {
		return nil, err
	}
	return done(s.changeTicket(r, old, t))
}

func (s *Server) changeTicket(r *request, old *store.Ticket, t store.Ticket) error {
	if err := r.allowed(old, t); err != nil {
		return err
	}
	if err := s.Store.UpdateTicket(r.Context(), t, r.user.Name); err != nil {
		return err
	}
	if !old.Accepted && t.AssigneeID != 0 && r.user.Can(store.RightPlan) { // whoever assigns it has seen it
		return s.Store.AcceptTicket(r.Context(), t.ID, r.user.Name)
	}
	return nil
}

func (s *Server) addNote(r *request) (any, error) {
	in, err := decode[struct{ Text string }](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	in.Text = c.require("text", in.Text, 50000, "Bitte einen Text eingeben.")
	if err := c.err(); err != nil {
		return nil, err
	}
	told, err := s.Store.AddNoteTo(r.Context(), r.id(), *r.user, in.Text)
	return object{"ok": true, "told": told}, err
}

func checkPosition(c checks, p *store.Position) {
	p.Name = c.require("name", p.Name, 200, "Bitte einen Namen eingeben.")
	p.Note = c.limit("note", p.Note, 5000)
	c.add(p.Unit == billing.Hour || p.Unit == billing.Flat, "unit", "Bitte die Art wählen.")
	c.add(p.Interval == 0 || billing.ValidInterval(p.Interval), "interval", "Diesen Takt gibt es nicht.")
	if p.Unit == billing.Flat {
		c.quantity(p.Quantity)
	} else {
		p.Quantity = 0
	}
}

// fromCatalog starts a position with the values of a service.
func (s *Server) fromCatalog(ctx context.Context, ticket, service int64) (store.Position, error) {
	v, err := s.Store.Service(ctx, service)
	if err != nil {
		return store.Position{}, err
	}
	return store.Position{TicketID: ticket, ServiceID: v.ID, Name: v.Name, Unit: v.Unit, Interval: v.Interval, Billable: true}, nil
}

const maxTimes = 50 // with one new service

// addPosition adds a service, on request with its times: for small jobs that is all there is to do.
func (s *Server) addPosition(r *request) (any, error) {
	in, err := decode[struct {
		store.Position
		UserID int64       `json:"user_id"` // who worked, only from an administrator
		Times  []timeInput `json:"times"`
	}](r)
	if err != nil {
		return nil, err
	}
	p := in.Position
	if in.ServiceID == 0 && !r.user.Can(store.RightPlan, store.RightJudge) {
		return nil, &problem{Status: http.StatusUnprocessableEntity, Text: "Bitte prüfe die Eingaben.", Fields: checks{"service_id": "Bitte wähle eine Leistung aus der Liste."}}
	}
	if in.ServiceID != 0 {
		if p, err = s.fromCatalog(r.Context(), r.id(), in.ServiceID); err != nil {
			return nil, err
		}
		p.Quantity, p.Note, p.Billable = in.Quantity, in.Note, in.Billable
	}
	p.ID, p.TicketID = 0, r.id()
	p.Billable = p.Billable || !r.user.Can(store.RightJudge)
	c := checks{}
	checkPosition(c, &p)
	if len(in.Times) > 0 && p.Unit != billing.Hour {
		return nil, bad(http.StatusUnprocessableEntity, "Eine Pauschale hat keine Zeiten.")
	}
	if len(in.Times) > maxTimes {
		return nil, bad(http.StatusUnprocessableEntity, fmt.Sprintf("Höchstens %d Zeiten auf einmal.", maxTimes))
	}
	var times []store.Time
	for i, t := range in.Times {
		t.UserID, t.Billable = in.UserID, true // the service decides whether it is charged
		times = append(times, s.checkTime(r, c, t, ":"+strconv.Itoa(i)))
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.AddPosition(r.Context(), p, times, r.user.Name))
}

func (s *Server) changePosition(r *request) (any, error) {
	in, err := decode[store.Position](r)
	if err != nil {
		return nil, err
	}
	p, err := s.Store.Position(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	p.Name, p.Interval, p.Quantity, p.Note = in.Name, in.Interval, in.Quantity, in.Note
	if r.user.Can(store.RightJudge) {
		p.Billable = in.Billable
	}
	c := checks{}
	checkPosition(c, p)
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SavePosition(r.Context(), *p))
}

func (s *Server) deletePosition(r *request) (any, error) {
	p, err := s.Store.Position(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	err = s.Store.DeletePosition(r.Context(), *p)
	if errors.Is(err, store.ErrInUse) {
		return nil, bad(http.StatusConflict, "Die Leistung hat noch Zeiten. Lösche zuerst die Zeiten.")
	}
	return done(err)
}

type timeInput struct {
	PositionID int64  `json:"position_id"`
	ServiceID  int64  `json:"service_id"` // instead of a position: add this service first
	UserID     int64  `json:"user_id"`
	Day        string `json:"day"`
	Start      string `json:"start"`
	End        string `json:"end"`
	Pause      int    `json:"pause"` // minutes in between that nobody worked
	Note       string `json:"note"`
	Billable   bool   `json:"billable"`
}

const maxShift = 16 * 60

// checkTime checks a time. An end before the start is on the next day. at follows the names of the
// fields where a form has more than one time.
func (s *Server) checkTime(r *request, c checks, in timeInput, at string) store.Time {
	x := store.Time{UserID: r.user.ID, Day: in.Day, Start: in.Start, Note: c.limit("note"+at, in.Note, 5000), Billable: in.Billable}
	c.add(validDay(in.Day), "day"+at, "Bitte ein Datum wählen.")
	start, err1 := time.Parse("15:04", in.Start)
	end, err2 := time.Parse("15:04", in.End)
	c.add(err1 == nil, "start"+at, "Bitte eine Uhrzeit eingeben.")
	c.add(err2 == nil, "end"+at, "Bitte eine Uhrzeit eingeben.")
	if err1 == nil && err2 == nil {
		x.Minutes = int(end.Sub(start).Minutes())
		if x.Minutes < 0 {
			x.Minutes += 24 * 60
		}
		c.add(x.Minutes > 0, "end"+at, "Das Ende ist gleich dem Beginn.")
		x.Pause = in.Pause
		c.add(in.Pause >= 0 && (in.Pause == 0 || in.Pause < x.Minutes), "pause"+at, "Die Pause ist länger als die ganze Zeit.")
		x.Minutes -= in.Pause
		c.add(x.Minutes <= maxShift, "end"+at, "Das wären mehr als 16 Stunden. Stimmen Beginn und Ende?")
	}
	if !r.user.Can(store.RightJudge) { // what is charged is decided later, by somebody else
		x.Billable = true
	}
	if r.user.Can(store.RightJudge) && in.UserID != 0 {
		_, err := s.Store.User(r.Context(), in.UserID)
		c.add(err == nil, "user_id", "Diesen Benutzer gibt es nicht.")
		x.UserID = in.UserID
	}
	return x
}

// positionFor is the service of a ticket a time belongs to: one that is there, or a new one of the catalog.
func (s *Server) positionFor(r *request, ticket, position, service int64, c checks) (p store.Position) {
	if position != 0 {
		if found, err := s.Store.Position(r.Context(), position); err == nil {
			p = *found
		}
	} else if service != 0 {
		p, _ = s.fromCatalog(r.Context(), ticket, service)
	}
	c.add(p.TicketID == ticket && p.Unit == billing.Hour, "position_id", "Bitte eine Leistung wählen, die nach Zeit geht.")
	return p
}

// readTime reads a time and the service it belongs to.
func (s *Server) readTime(r *request, ticket int64) (store.Time, store.Position, error) {
	in, err := decode[timeInput](r)
	if err != nil {
		return store.Time{}, store.Position{}, err
	}
	c := checks{}
	x := s.checkTime(r, c, in, "")
	p := s.positionFor(r, ticket, in.PositionID, in.ServiceID, c)
	return x, p, c.err()
}

func (s *Server) addTime(r *request) (any, error) {
	if _, err := s.Store.Ticket(r.Context(), r.id()); err != nil {
		return nil, err
	}
	x, p, err := s.readTime(r, r.id())
	if err != nil {
		return nil, err
	}
	return created(s.Store.SaveTime(r.Context(), x, p, r.user.Name))
}

// ownTime returns a time the user may change: technicians only their own.
func (s *Server) ownTime(r *request) (*store.Time, error) {
	x, err := s.Store.Time(r.Context(), r.id())
	if err == nil && !r.user.Can(store.RightJudge) && x.UserID != r.user.ID {
		err = bad(http.StatusForbidden, "Zeiten anderer ändert nur, wer die Abrechnung prüft.")
	}
	return x, err
}

func (s *Server) changeTime(r *request) (any, error) {
	old, err := s.ownTime(r)
	if err != nil {
		return nil, err
	}
	x, p, err := s.readTime(r, old.TicketID)
	if err != nil {
		return nil, err
	}
	x.ID = old.ID
	if !r.user.Can(store.RightJudge) {
		x.Billable = old.Billable
	}
	return created(s.Store.SaveTime(r.Context(), x, p, r.user.Name))
}

func (s *Server) deleteTime(r *request) (any, error) {
	x, err := s.ownTime(r)
	if err != nil {
		return nil, err
	}
	return done(s.Store.DeleteTime(r.Context(), *x))
}

func checkMaterial(c checks, m *store.TicketMaterial) {
	m.Name = c.require("name", m.Name, 300, "Bitte einen Namen eingeben.")
	m.Unit = c.require("unit", m.Unit, 20, "Bitte eine Einheit eingeben.")
	m.Note = c.limit("note", m.Note, 2000)
	c.quantity(m.Quantity)
}

func (s *Server) addMaterial(r *request) (any, error) {
	m, err := decode[store.TicketMaterial](r)
	if err != nil {
		return nil, err
	}
	m.ID, m.TicketID, m.Number = 0, r.id(), ""
	m.Billable = m.Billable || !r.user.Can(store.RightJudge)
	if m.MaterialID != 0 {
		a, err := s.Store.Material(r.Context(), m.MaterialID)
		if err != nil {
			return nil, err
		}
		m.Number, m.Name, m.Unit = a.Number, a.Name, a.Unit
	}
	c := checks{}
	checkMaterial(c, &m)
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveTicketMaterial(r.Context(), m))
}

func (s *Server) changeMaterial(r *request) (any, error) {
	in, err := decode[store.TicketMaterial](r)
	if err != nil {
		return nil, err
	}
	m, err := s.Store.TicketMaterial(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	m.Name, m.Unit, m.Quantity, m.Note = in.Name, in.Unit, in.Quantity, in.Note
	if r.user.Can(store.RightJudge) {
		m.Billable = in.Billable
	}
	c := checks{}
	checkMaterial(c, m)
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveTicketMaterial(r.Context(), *m))
}

func (s *Server) deleteMaterial(r *request) (any, error) {
	m, err := s.Store.TicketMaterial(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	return done(s.Store.DeleteTicketMaterial(r.Context(), *m))
}

// uploads reads the files of a multipart form.
func uploads(r *request) ([]store.Upload, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, bad(http.StatusBadRequest, "Es kam keine Datei an.")
	}
	var out []store.Upload
	for {
		p, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if p.FileName() == "" {
			continue
		}
		data, err := io.ReadAll(p)
		if err != nil {
			return nil, err
		}
		out = append(out, inbox.Upload(p.FileName(), p.Header.Get("Content-Type"), data))
	}
	if len(out) == 0 {
		return nil, bad(http.StatusBadRequest, "Es kam keine Datei an.")
	}
	return out, nil
}

func (s *Server) addFiles(r *request) (any, error) {
	list, err := uploads(r)
	if err != nil {
		return nil, err
	}
	return done(s.Store.AddFiles(r.Context(), r.id(), list))
}

func (s *Server) file(r *request) (any, error) { return s.serveFile(r, r.id()) }

func (s *Server) serveFile(r *request, id int64) (any, error) {
	f, err := s.Store.File(r.Context(), id)
	if err != nil {
		return nil, err
	}
	data, err := os.Open(s.Store.FilePath(f.Path))
	if err != nil {
		return nil, err
	}
	defer data.Close()
	h := r.w.Header()
	// files come from strangers: only pictures open in the browser, everything else is saved
	kind := "attachment"
	h.Set("Content-Type", "application/octet-stream")
	switch f.Mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		kind = "inline"
		h.Set("Content-Type", f.Mime)
	}
	h.Set("Content-Disposition", mime.FormatMediaType(kind, map[string]string{"filename": f.Name}))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	http.ServeContent(r.w, r.Request, "", time.Unix(f.Created, 0), data)
	return nil, nil
}

func (s *Server) deleteFile(r *request) (any, error) {
	f, err := s.Store.File(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	return done(s.Store.DeleteFile(r.Context(), *f))
}

// --- work report ---

// report is the content of a work report.
type report struct {
	Company        string                 `json:"company"`
	CompanyAddress string                 `json:"company_address"`
	CompanyContact string                 `json:"company_contact"`
	Number         string                 `json:"number"`
	Title          string                 `json:"title"`
	Description    string                 `json:"description"`
	Contact        string                 `json:"contact"`
	Customer       *store.Customer        `json:"customer"`
	Positions      []store.Position       `json:"positions"`
	Materials      []store.TicketMaterial `json:"materials"`
	Bill           billing.Result         `json:"bill"`
	Checklist      []store.Task           `json:"checklist"`
}

func (s *Server) buildReport(set store.Settings, customer *store.Customer) func(d *store.Detail) (any, error) {
	return func(d *store.Detail) (any, error) {
		out := report{Company: set.Company, CompanyAddress: set.CompanyAddress, CompanyContact: set.CompanyContact,
			Number: d.Number, Title: d.Title, Description: d.Description, Contact: d.Contact, Positions: d.Positions, Materials: d.Materials, Bill: d.Bill, Checklist: d.Checklist}
		if customer != nil && customer.ID == d.CustomerID {
			c := *customer
			c.Note, c.MailMatch, c.Quota, c.SLA = "", "", 0, nil // internal
			out.Customer = &c
		}
		return out, nil
	}
}

func (s *Server) reportFor(r *request) (func(d *store.Detail) (any, error), *store.Detail, error) {
	d, err := s.Store.Detail(r.Context(), r.id())
	if err != nil {
		return nil, nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, nil, err
	}
	var customer *store.Customer
	if d.CustomerID != 0 {
		if customer, err = s.Store.Customer(r.Context(), d.CustomerID); err != nil {
			return nil, nil, err
		}
	}
	return s.buildReport(set, customer), d, nil
}

func (s *Server) reportPreview(r *request) (any, error) {
	build, d, err := s.reportFor(r)
	if err != nil {
		return nil, err
	}
	return build(d)
}

func (s *Server) signReport(r *request) (any, error) {
	in, err := decode[struct{ Signer, Signature string }](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	in.Signer = c.require("signer", in.Signer, 120, "Bitte den Namen eingeben.")
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(in.Signature, "data:image/png;base64,"))
	if err == nil {
		_, err = png.DecodeConfig(bytes.NewReader(raw))
	}
	c.add(err == nil, "signature", "Bitte unterschreiben.")
	if err := c.err(); err != nil {
		return nil, err
	}
	build, _, err := s.reportFor(r)
	if err != nil {
		return nil, err
	}
	return created(s.Store.AddReport(r.Context(), r.id(), in.Signer, raw, r.user.Name, build))
}

// --- times and billing ---

func (s *Server) period(r *request) (from, to string, err error) {
	from, to = r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if !validDay(from) || !validDay(to) {
		return "", "", bad(http.StatusBadRequest, "Bitte einen Zeitraum wählen.")
	}
	return from, to, nil
}

// whose times may be listed: who only works on tickets sees the own ones.
func (r *request) whose() int64 {
	if r.user.Can(store.RightPlan, store.RightJudge, store.RightHandover) {
		return r.number("user")
	}
	return r.user.ID
}

func (s *Server) times(r *request) (any, error) {
	from, to, err := s.period(r)
	if err != nil {
		return nil, err
	}
	return s.Store.Times(r.Context(), from, to, r.whose(), r.number("customer"))
}

// cell protects against text that a spreadsheet would run as a formula.
func cell(v string) string {
	if t := strings.TrimLeft(v, " \t\r\n"); t != "" && strings.ContainsRune("=+-@", rune(t[0])) {
		return "'" + v
	}
	return v
}

func decimal(v int64, digits int) string {
	s := fmt.Sprintf("%0*d", digits+1, v)
	return s[:len(s)-digits] + "," + s[len(s)-digits:]
}

func (s *Server) customerNumbers(r *request) (map[int64]string, error) {
	customers, err := s.Store.Customers(r.Context())
	out := map[int64]string{}
	for _, c := range customers {
		out[c.ID] = c.Number
	}
	return out, err
}

// timesCSV are the single times as they were recorded, for systems that round on their own.
func (s *Server) timesCSV(r *request) (any, error) {
	from, to, err := s.period(r)
	if err != nil {
		return nil, err
	}
	list, err := s.Store.Times(r.Context(), from, to, r.whose(), r.number("customer"))
	if err != nil {
		return nil, err
	}
	numbers, err := s.customerNumbers(r)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&b)
	w.Comma, w.UseCRLF = ';', true
	_ = w.Write([]string{"Datum", "Von", "Bis", "Pause (Min.)", "Minuten", "Stunden", "Techniker", "Kundennummer", "Kunde", "Ticket", "Titel", "Leistung", "Tätigkeit", "Berechnen"})
	yes := map[bool]string{true: "Ja", false: "Nein"}
	for i := len(list) - 1; i >= 0; i-- { // oldest first
		x := list[i]
		day, _ := time.Parse(time.DateOnly, x.Day)
		start, _ := time.Parse("15:04", x.Start)
		_ = w.Write([]string{day.Format("02.01.2006"), x.Start, start.Add(time.Duration(x.Minutes+x.Pause) * time.Minute).Format("15:04"), strconv.Itoa(x.Pause), strconv.Itoa(x.Minutes), decimal((int64(x.Minutes)*10000+30)/60, 4),
			cell(x.User), cell(numbers[x.CustomerID]), cell(x.Customer), x.Number, cell(x.Ticket), cell(x.Service), cell(strings.Join(strings.Fields(x.Note), " ")), yes[x.Charged]})
	}
	w.Flush()
	r.w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	r.w.Header().Set("Content-Disposition", `attachment; filename="zeiten-`+from+`.csv"`)
	_, _ = r.w.Write(b.Bytes())
	return nil, w.Error()
}

// --- customers and catalog ---

// customerOverview is everything one needs with a customer on the phone.
func (s *Server) customerOverview(r *request) (any, error) {
	ctx, id := r.Context(), r.id()
	c, err := s.Store.Customer(ctx, id)
	if err != nil {
		return nil, err
	}
	open, err := s.Store.Tickets(ctx, store.Filter{Customer: id})
	if err != nil {
		return nil, err
	}
	finished, err := s.Store.Tickets(ctx, store.Filter{Customer: id, State: "finished", Limit: 8})
	if err != nil {
		return nil, err
	}
	dates, err := s.Store.CustomerAppointments(ctx, id)
	if err != nil {
		return nil, err
	}
	quota, err := s.Store.Quota(ctx, id)
	if err != nil {
		return nil, err
	}
	plans, err := s.Store.Plans(ctx)
	if err != nil {
		return nil, err
	}
	plans = slices.DeleteFunc(plans, func(p store.Plan) bool { return p.CustomerID != id || !p.Active })
	persons, err := s.Store.Persons(ctx, id)
	return object{"persons": persons, "customer": c, "open": open, "done": finished, "appointments": dates, "quota": quota, "plans": plans}, err
}

func (s *Server) savePerson(r *request) (any, error) {
	p, err := decode[store.Person](r)
	if err != nil {
		return nil, err
	}
	p.ID, p.CustomerID = 0, r.id()
	if r.Method == http.MethodPut {
		old, err := s.Store.Person(r.Context(), r.id())
		if err != nil {
			return nil, err
		}
		p.ID, p.CustomerID = old.ID, old.CustomerID
	} else if _, err := s.Store.Customer(r.Context(), p.CustomerID); err != nil {
		return nil, err
	}
	c := checks{}
	p.Name = c.require("name", oneLine(p.Name), 200, "Bitte einen Namen eingeben.")
	p.Role, p.Phone, p.Email = c.limit("role", oneLine(p.Role), 100), c.limit("phone", p.Phone, 60), strings.ToLower(c.email("email", p.Email))
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SavePerson(r.Context(), p))
}

func (s *Server) saveCustomer(r *request) (any, error) {
	v, err := decode[store.Customer](r)
	if err != nil {
		return nil, err
	}
	v.ID = r.id()
	c := checks{}
	v.Name = c.require("name", v.Name, 200, "Bitte einen Namen eingeben.")
	v.Number, v.Contact, v.Phone = c.limit("number", v.Number, 40), c.limit("contact", v.Contact, 200), c.limit("phone", v.Phone, 60)
	v.Street, v.Zip, v.City = c.limit("street", v.Street, 200), c.limit("zip", v.Zip, 20), c.limit("city", v.City, 120)
	v.Note, v.Email = c.limit("note", v.Note, 10000), strings.ToLower(c.email("email", v.Email))
	c.add(v.Interval == 0 || billing.ValidInterval(v.Interval), "interval", "Diesen Takt gibt es nicht.")
	c.add(v.Grouping == "" || billing.ValidGrouping(billing.Grouping(v.Grouping)), "grouping", "Diese Zusammenfassung gibt es nicht.")
	c.add(v.Quota >= 0 && v.Quota <= 100000*60, "quota", "Bitte eine Zahl von 0 bis 100000 eingeben.")
	c.add(v.QuotaPeriod == "" || slices.Contains([]string{"month", "quarter", "year"}, v.QuotaPeriod), "quota_period", "Diesen Zeitraum gibt es nicht.")
	if v.SLA != nil {
		v.SLA.Minutes = c.responses("sla", v.SLA.Minutes)
	}
	v.MailMatch = c.limit("mail_match", strings.Join(c.senders("mail_match", v.MailMatch), ", "), 2000)
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveCustomer(r.Context(), v))
}

func (s *Server) saveService(r *request) (any, error) {
	v, err := decode[store.Service](r)
	if err != nil {
		return nil, err
	}
	v.ID = r.id()
	c := checks{}
	v.Name = c.require("name", v.Name, 200, "Bitte einen Namen eingeben.")
	c.add(v.Unit == billing.Hour || v.Unit == billing.Flat, "unit", "Bitte die Art wählen.")
	c.add(v.Interval == 0 || billing.ValidInterval(v.Interval), "interval", "Diesen Takt gibt es nicht.")
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveService(r.Context(), v))
}

func (s *Server) materials(r *request) (any, error) {
	list, total, err := s.Store.Materials(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("archived") == "1", 200)
	return object{"items": list, "total": total}, err
}

func checkArticle(c checks, v *store.Material) {
	v.Number = c.limit("number", v.Number, 60)
	v.Name = c.require("name", v.Name, 300, "Bitte einen Namen eingeben.")
	if strings.TrimSpace(v.Unit) == "" {
		v.Unit = "Stk."
	}
	v.Unit = c.limit("unit", v.Unit, 20)
}

func (s *Server) saveMaterial(r *request) (any, error) {
	v, err := decode[store.Material](r)
	if err != nil {
		return nil, err
	}
	v.ID = r.id()
	c := checks{}
	checkArticle(c, &v)
	if err := c.err(); err != nil {
		return nil, err
	}
	id, err := s.Store.SaveMaterial(r.Context(), v)
	if err != nil && strings.Contains(err.Error(), "materials.number") {
		return nil, &problem{Status: http.StatusUnprocessableEntity, Text: "Bitte prüfe die Eingaben.", Fields: checks{"number": "Diese Artikelnummer gibt es schon."}}
	}
	return created(id, err)
}

// importMaterials reads a CSV file with the columns number, name and unit in any order; others are left out.
func (s *Server) importMaterials(r *request) (any, error) {
	list, err := uploads(r)
	if err != nil {
		return nil, err
	}
	data := bytes.TrimPrefix(list[0].Data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) { // what Excel writes on Windows
		if data, err = charmap.Windows1252.NewDecoder().Bytes(data); err != nil {
			return nil, bad(http.StatusUnprocessableEntity, "Die Datei ist kein Text.")
		}
	}
	head, _, _ := bytes.Cut(data, []byte("\n"))
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord, cr.LazyQuotes, cr.TrimLeadingSpace = -1, true, true
	for _, sep := range []rune{',', '\t', ';'} {
		if bytes.ContainsRune(head, sep) {
			cr.Comma = sep
		}
	}
	rows, err := cr.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, bad(http.StatusUnprocessableEntity, "Die Datei ist keine CSV-Datei mit Kopfzeile und Artikeln.")
	}
	columns := map[string]int{}
	names := map[string]string{"artikelnummer": "number", "artikelnr": "number", "artikelnr.": "number", "artnr": "number", "nummer": "number", "nr.": "number", "nr": "number", "number": "number", "sku": "number",
		"name": "name", "bezeichnung": "name", "artikel": "name", "artikelbezeichnung": "name", "beschreibung": "name",
		"einheit": "unit", "me": "unit", "unit": "unit"}
	for i, h := range rows[0] {
		if key := names[strings.ToLower(strings.TrimSpace(h))]; key != "" {
			if _, taken := columns[key]; !taken {
				columns[key] = i
			}
		}
	}
	_, hasName := columns["name"]
	if !hasName {
		return nil, bad(http.StatusUnprocessableEntity, "In der Kopfzeile fehlt die Spalte „Bezeichnung“.")
	}
	var items []store.Material
	for n, row := range rows[1:] {
		get := func(key string) string {
			if i, ok := columns[key]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		if strings.Join(row, "") == "" {
			continue
		}
		v := store.Material{Number: get("number"), Name: get("name"), Unit: get("unit")}
		c := checks{}
		checkArticle(c, &v)
		for _, text := range c {
			return nil, bad(http.StatusUnprocessableEntity, fmt.Sprintf("Zeile %d: %s Es wurde nichts übernommen.", n+2, text))
		}
		items = append(items, v)
	}
	added, updated, err := s.Store.ImportMaterials(r.Context(), items)
	return object{"added": added, "updated": updated}, err
}

// --- mailbox ---

func (s *Server) mails(r *request) (any, error) {
	list, err := s.Store.Mails(r.Context(), r.URL.Query().Get("state"), 200)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Text = ""
	}
	cur, err := s.Store.Cursor(r.Context())
	return object{"items": list, "fetched": cur.Time, "error": cur.Error}, err
}

func (s *Server) mailToTicket(r *request) (any, error) {
	id, err := s.Inbox.MakeTicket(r.Context(), r.id())
	s.Inbox.Wake()
	return created(id, err)
}

func (s *Server) fetchMails(r *request) (any, error) {
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo ist mit keinem Postfach verbunden.")
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	if !set.MailOn {
		return nil, bad(http.StatusConflict, "Der Abruf ist ausgeschaltet. Einschalten kannst du ihn unter Einstellungen, Postfach.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	if err := s.Inbox.Fetch(ctx); err != nil {
		cur, _ := s.Store.Cursor(r.Context())
		if cur.Error == "" {
			cur.Error = "Der Abruf dauert ungewöhnlich lange. Er wird in Kürze fortgesetzt."
		}
		return nil, bad(http.StatusBadGateway, cur.Error)
	}
	s.Inbox.Wake()
	return object{"ok": true}, nil
}

// --- settings ---

func (s *Server) settings(r *request) (any, error) {
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	password, err := s.Store.Secret(r.Context(), store.MailPassword)
	if err != nil {
		return nil, err
	}
	token, err := s.Store.Secret(r.Context(), store.AIToken)
	if err != nil {
		return nil, err
	}
	smtp, err := s.Store.Secret(r.Context(), store.SMTPPassword)
	if err != nil {
		return nil, err
	}
	ntfy, err := s.Store.Secret(r.Context(), store.NtfyToken)
	if err != nil {
		return nil, err
	}
	mapKey, err := s.Store.Secret(r.Context(), store.MapKey)
	if err != nil {
		return nil, err
	}
	telegram, err := s.Store.Secret(r.Context(), store.TelegramToken)
	if err != nil {
		return nil, err
	}
	outside, err := s.Store.Secret(r.Context(), store.OutsidePassword)
	if err != nil {
		return nil, err
	}
	cipher, err := s.Store.Secret(r.Context(), store.OutsideCipher)
	if err != nil {
		return nil, err
	}
	app, err := s.Store.Secret(r.Context(), store.GraphSecret)
	if err != nil {
		return nil, err
	}
	next, err := s.Store.NextNumbers(r.Context())
	return object{"graph_secret_set": app != "", "number_next": next, "map_key_set": mapKey != "", "outside_password_set": outside != "", "outside_cipher_set": cipher != "", "ntfy_token_set": ntfy != "", "telegram_token_set": telegram != "", "settings": set, "tasks": assist.Tasks, "mail_password_set": password != "", "smtp_password_set": smtp != "", "ai_token_set": token != ""}, err
}

// settingsInput are the settings with new secrets; an empty secret keeps the stored one.
type settingsInput struct {
	store.Settings
	MailPassword string `json:"mail_password"`
	SMTPPassword string `json:"smtp_password"`
	AIToken      string `json:"ai_token"`
	GraphSecret  string `json:"graph_secret"`
	TestTo       string `json:"test_to"` // only for a test

	NtfyToken     string `json:"ntfy_token"`
	TelegramToken string `json:"telegram_token"`
	MapKey        string `json:"map_key"`

	OutsidePassword string `json:"outside_password"`
	OutsideCipher   string `json:"outside_cipher"`
}

// Characters of instructions for the AI, sent with every call.
const (
	maxRules = 4000
	maxBase  = 8000
)

func local(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// readSettings checks the settings and fills in the stored secrets. A stored secret is only sent
// to the server it was entered for: a new address needs it again.
func (s *Server) readSettings(r *request) (*settingsInput, error) {
	old, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	tasks := maps.Clone(old.AITasks) // decoding writes into the map
	in := settingsInput{Settings: old}
	in.AIPrices = nil // a list replaces the old one, otherwise nothing could be removed from it
	if in, err = decodeInto(r, in); err != nil {
		return nil, err
	}
	if in.AIPrices == nil {
		in.AIPrices = old.AIPrices
	}
	newMail, newSMTP := in.MailPassword != "", in.SMTPPassword != ""
	c := checks{}
	for name, p := range in.AIPrices {
		if name == "" || len(name) > 200 || min(p.Input, p.Cached, p.Output) < 0 || max(p.Input, p.Cached, p.Output) > 1_000_000_000 {
			return nil, bad(http.StatusUnprocessableEntity, "Bitte prüfe die Preise. Jede Zeile braucht ein Modell und Preise ab 0.")
		}
	}
	for id, t := range in.AITasks {
		if !slices.ContainsFunc(assist.Tasks, func(k assist.Task) bool { return k.ID == id }) || len(t.Model) > 200 {
			delete(in.AITasks, id)
		}
	}
	in.Company, in.CompanyAddress = c.limit("company", in.Company, 200), c.limit("company_address", in.CompanyAddress, 500)
	in.CompanyContact = c.limit("company_contact", in.CompanyContact, 500)
	in.NumberFormat = strings.TrimSpace(in.NumberFormat)
	c.add(slices.Contains([]string{"", "year", "month", "day"}, in.NumberRestart), "number_restart", "Das gibt es nicht.")
	c.add(in.NumberDigits >= 0 && in.NumberDigits <= 8, "number_digits", "Bitte 0 bis 8 eingeben.")
	if wrong := store.CheckNumber(in.NumberFormat, in.NumberRestart, in.NumberDigits); wrong != "" {
		c.add(false, "number_format", wrong)
	}
	c.add(billing.ValidInterval(in.Interval), "interval", "Diesen Takt gibt es nicht.")
	c.add(billing.ValidGrouping(billing.Grouping(in.Grouping)), "grouping", "Diese Zusammenfassung gibt es nicht.")

	in.MailHost, in.MailUser, in.MailFolder = c.limit("mail_host", in.MailHost, 200), c.limit("mail_user", in.MailUser, 200), c.limit("mail_folder", in.MailFolder, 200)
	c.add(!strings.ContainsAny(in.MailHost, "/: ") || net.ParseIP(in.MailHost) != nil, "mail_host", "Nur der Name des Servers, zum Beispiel mail.example.com")
	c.add(in.MailPort > 0 && in.MailPort < 65536, "mail_port", "Bitte einen Port von 1 bis 65535 eingeben.")
	c.add(in.MailMinutes >= 1 && in.MailMinutes <= 1440, "mail_minutes", "Bitte 1 bis 1440 Minuten eingeben.")
	c.add(in.MailSecurity == "tls" || in.MailSecurity == "starttls" || (in.MailSecurity == "none" && local(in.MailHost)), "mail_security", "Bitte die Verschlüsselung wählen.")
	checkHours(c, &in.Settings)
	c.add(in.RemindDays >= 1 && in.RemindDays <= 90, "remind_days", "Bitte 1 bis 90 Tage eingeben.")
	in.MapURL, in.MapStart = strings.TrimRight(c.limit("map_url", in.MapURL, 300), "/"), c.limit("map_start", in.MapStart, 300)
	in.MapFind, in.MapRoute = strings.TrimRight(c.limit("map_find", in.MapFind, 300), "/"), strings.TrimRight(c.limit("map_route", in.MapRoute, 300), "/")
	in.MapMail = c.email("map_mail", in.MapMail)
	c.add(in.MapKind == roads.OSM || in.MapKind == roads.ORS, "map_kind", "Diesen Dienst gibt es nicht.")
	for name, v := range map[string]string{"map_url": in.MapURL, "map_find": in.MapFind, "map_route": in.MapRoute} {
		c.add(v == "" || roads.ValidURL(v), name, "Bitte eine Adresse mit https:// eingeben.")
	}
	if in.MapKey = strings.TrimSpace(in.MapKey); in.MapKey == "" && old.MapURL == in.MapURL {
		if in.MapKey, err = s.Store.Secret(r.Context(), store.MapKey); err != nil {
			return nil, err
		}
	}
	if in.MapOn {
		if in.MapKind == roads.OSM {
			c.add(in.MapFind != "", "map_find", "Bitte die Adresse des Dienstes eingeben.")
			c.add(in.MapRoute != "", "map_route", "Bitte die Adresse des Dienstes eingeben.")
			c.add(in.MapMail != "", "map_mail", "Bitte eine E-Mail-Adresse eingeben. Die Dienste verlangen, dass sie jemanden erreichen.")
		} else {
			c.add(in.MapURL != "", "map_url", "Bitte die Adresse des Dienstes eingeben.")
		}
		c.add(in.MapKind != roads.ORS || in.MapKey != "" || in.MapURL != "https://api.heigit.org", "map_key", "Bitte den Schlüssel eingeben. Nach einer Änderung der Adresse ist er noch einmal nötig.")
		c.add(startOf(in.Settings) != "", "map_start", "Bitte eintragen, wo eure Fahrten beginnen.")
	}
	c.add(in.AIKeep >= 0 && in.AIKeep <= 365, "ai_keep", "Bitte 0 bis 365 Tage eingeben.")
	in.PortalText = c.limit("portal_text", in.PortalText, 2000)
	in.AIInfo = c.limit("ai_info", in.AIInfo, maxRules)
	for id, t := range in.AITasks {
		t.Rules = c.limit("rules:"+id, t.Rules, maxRules)
		t = assist.KeepRules(id, t, tasks[id])
		t.Base = c.limit("base:"+id, t.Base, maxBase)
		in.AITasks[id] = t
	}
	in.SMTPHost, in.SMTPUser = c.limit("smtp_host", in.SMTPHost, 200), c.limit("smtp_user", in.SMTPUser, 200)
	in.SMTPFrom, in.Signature = c.email("smtp_from", in.SMTPFrom), c.limit("signature", in.Signature, 2000)
	c.add(!strings.ContainsAny(in.SMTPHost, "/: ") || net.ParseIP(in.SMTPHost) != nil, "smtp_host", "Nur der Name des Servers, zum Beispiel mail.example.com")
	c.add(in.SMTPPort > 0 && in.SMTPPort < 65536, "smtp_port", "Bitte einen Port von 1 bis 65535 eingeben.")
	c.add(in.SMTPSecurity == "tls" || in.SMTPSecurity == "starttls" || (in.SMTPSecurity == "none" && local(in.SMTPHost)), "smtp_security", "Bitte die Verschlüsselung wählen.")
	in.AIURL, in.AIModel = strings.TrimRight(c.limit("ai_url", in.AIURL, 300), "/"), c.limit("ai_model", in.AIModel, 200)
	u, err := url.Parse(in.AIURL)
	c.add(err == nil && u.Host != "" && u.User == nil && (u.Scheme == "https" || (u.Scheme == "http" && local(u.Hostname()))), "ai_url", "Bitte eine Adresse mit https:// eingeben.")

	if in.MailPassword == "" && old.MailHost == in.MailHost && old.MailUser == in.MailUser && old.MailPort == in.MailPort && old.MailSecurity == in.MailSecurity {
		if in.MailPassword, err = s.Store.Secret(r.Context(), store.MailPassword); err != nil {
			return nil, err
		}
	}
	if in.SMTPPassword == "" && old.SMTPHost == in.SMTPHost && old.SMTPUser == in.SMTPUser && old.SMTPPort == in.SMTPPort && old.SMTPSecurity == in.SMTPSecurity {
		if in.SMTPPassword, err = s.Store.Secret(r.Context(), store.SMTPPassword); err != nil {
			return nil, err
		}
	}
	// the same account on the same server needs its password only once
	if !newSMTP && (newMail || in.SMTPPassword == "") && in.SMTPHost != "" && in.SMTPHost == in.MailHost && in.SMTPUser == in.MailUser {
		in.SMTPPassword = in.MailPassword
	}
	if in.AIToken = strings.TrimSpace(in.AIToken); in.AIToken == "" && old.AIURL == in.AIURL {
		if in.AIToken, err = s.Store.Secret(r.Context(), store.AIToken); err != nil {
			return nil, err
		}
	}
	in.PublicURL, in.NtfyURL, in.TelegramChat = strings.TrimRight(c.limit("public_url", in.PublicURL, 300), "/"), c.limit("ntfy_url", in.NtfyURL, 300), c.limit("telegram_chat", in.TelegramChat, 100)
	if in.PublicURL != "" {
		u, err := url.Parse(in.PublicURL)
		c.add(err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http"), "public_url", "Bitte eine Adresse mit https:// eingeben.")
	}
	c.add(in.BackupHour >= 0 && in.BackupHour <= 23, "backup_hour", "Bitte eine Stunde von 0 bis 23 eingeben.")
	c.add(in.BackupKeep >= 1 && in.BackupKeep <= 365, "backup_keep", "Bitte 1 bis 365 eingeben.")
	if err := s.readGraph(r, c, &in, old); err != nil {
		return nil, err
	}
	if err := s.readOutside(r, c, &in, old); err != nil {
		return nil, err
	}
	if in.NtfyToken = strings.TrimSpace(in.NtfyToken); in.NtfyToken == "" && old.NtfyURL == in.NtfyURL {
		if in.NtfyToken, err = s.Store.Secret(r.Context(), store.NtfyToken); err != nil {
			return nil, err
		}
	}
	if in.TelegramToken = strings.TrimSpace(in.TelegramToken); in.TelegramToken == "" {
		if in.TelegramToken, err = s.Store.Secret(r.Context(), store.TelegramToken); err != nil {
			return nil, err
		}
	}
	if in.NtfyOn {
		c.add(notify.ValidURL(in.NtfyURL), "ntfy_url", "Bitte die ganze Adresse mit Thema eingeben, zum Beispiel https://ntfy.example.com/tickets")
	}
	if in.TelegramOn {
		c.add(in.TelegramToken != "", "telegram_token", "Bitte das Token des Bots eingeben.")
		c.add(in.TelegramChat != "", "telegram_chat", "Bitte die Chat-ID eingeben.")
	}
	if in.MailOn && in.MailVia == store.ViaIMAP {
		c.add(in.MailHost != "", "mail_host", "Bitte den Mailserver eingeben.")
		c.add(in.MailUser != "", "mail_user", "Bitte den Benutzernamen eingeben.")
		c.add(in.MailFolder != "", "mail_folder", "Bitte den Ordner eingeben, meist INBOX.")
		c.add(in.MailPassword != "", "mail_password", "Bitte das Passwort eingeben. Nach einer Änderung am Server ist es noch einmal nötig.")
	}
	if in.SMTPOn && in.SMTPVia == store.ViaSMTP {
		c.add(in.SMTPHost != "", "smtp_host", "Bitte den Mailserver eingeben.")
		c.add(in.SMTPUser != "", "smtp_user", "Bitte den Benutzernamen eingeben.")
		c.add(in.SMTPFrom != "", "smtp_from", "Bitte die Absenderadresse eingeben.")
		c.add(in.SMTPPassword != "", "smtp_password", "Bitte das Passwort eingeben. Nach einer Änderung am Server ist es noch einmal nötig.")
	}
	if in.AIOn {
		c.add(in.AIModel != "", "ai_model", "Bitte ein Modell wählen.")
		c.add(in.AIToken != "", "ai_token", "Bitte das Token eingeben. Nach einer Änderung der Adresse ist es noch einmal nötig.")
	}
	return &in, c.err()
}

func decodeInto[T any](r *request, v T) (T, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, bad(http.StatusBadRequest, "Die Anfrage war nicht lesbar.")
	}
	return v, nil
}

func (s *Server) saveSettings(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	if err := outsideReady(in); err != nil {
		return nil, err
	}
	if s.Demo && (in.MailOn || in.SMTPOn || in.AIOn || in.NtfyOn || in.TelegramOn || in.MapKey != "") {
		return nil, bad(http.StatusForbidden, "Die Demo verbindet sich mit keinem Postfach, keiner KI und keinem anderen Server.")
	}
	if err := s.Store.SetSecret(r.Context(), store.MailPassword, in.MailPassword); err != nil {
		return nil, err
	}
	if err := s.Store.SetSecret(r.Context(), store.MapKey, in.MapKey); err != nil {
		return nil, err
	}
	if err := s.Store.SetSecret(r.Context(), store.NtfyToken, in.NtfyToken); err != nil {
		return nil, err
	}
	if err := s.Store.SetSecret(r.Context(), store.TelegramToken, in.TelegramToken); err != nil {
		return nil, err
	}
	if err := s.Store.SetSecret(r.Context(), store.SMTPPassword, in.SMTPPassword); err != nil {
		return nil, err
	}
	if err := s.Store.SetSecret(r.Context(), store.GraphSecret, in.GraphSecret); err != nil {
		return nil, err
	}
	if in.GraphAccount == "" { // the person belonged to another app
		if err := s.Store.SetSecret(r.Context(), store.GraphToken, ""); err != nil {
			return nil, err
		}
	}
	s.Inbox.Graph.Forget()
	if err := s.Store.SetSecret(r.Context(), store.AIToken, in.AIToken); err != nil {
		return nil, err
	}
	if err := s.Store.SetSecret(r.Context(), store.OutsidePassword, in.OutsidePassword); err != nil {
		return nil, err
	}
	if err := s.Store.SetSecret(r.Context(), store.OutsideCipher, in.OutsideCipher); err != nil {
		return nil, err
	}
	if err := s.Store.SaveSettings(r.Context(), in.Settings); err != nil {
		return nil, err
	}
	s.Inbox.Wake()
	return object{"ok": true}, nil
}

func (s *Server) checkMail(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo verbindet sich mit keinem Postfach.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if in.MailVia == store.ViaGraph {
		if in.Mailbox() == "" || !connected(in) {
			return nil, bad(http.StatusUnprocessableEntity, "Verbinde zuerst Microsoft 365 und trag die Adresse des Postfachs ein.")
		}
		n, err := s.Inbox.CheckGraph(ctx, in.Settings, in.GraphSecret)
		if err != nil {
			return nil, bad(http.StatusBadGateway, err.Error())
		}
		return object{"messages": n}, nil
	}
	n, err := inbox.Check(ctx, inbox.AccountOf(in.Settings, in.MailPassword))
	if err != nil {
		return nil, bad(http.StatusBadGateway, err.Error())
	}
	return object{"messages": n}, nil
}

func (s *Server) checkAI(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo verbindet sich mit keiner KI.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	models, sample, err := s.AI.Check(ctx, in.Settings, in.AIToken, r.user.ID)
	if models == nil && err != nil {
		return nil, bad(http.StatusBadGateway, err.Error())
	}
	out := object{"models": models}
	if err != nil {
		out["error"] = err.Error()
	} else {
		out["sample"] = sample
	}
	return out, nil
}
