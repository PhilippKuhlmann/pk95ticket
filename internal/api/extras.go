package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/backup"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/notify"
	"pk95ticket/internal/store"
)

// --- notifications and backup ---

func (s *Server) checkNotify(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo verschickt keine Benachrichtigungen.")
	}
	c := notify.Config{NtfyURL: in.NtfyURL, NtfyToken: in.NtfyToken, TelegramToken: in.TelegramToken, TelegramChat: in.TelegramChat}
	m := notify.Message{Title: "PK95 Ticket", Text: "So kommen Benachrichtigungen bei dir an.", URL: in.PublicURL}
	sent := []string{}
	for _, ch := range []struct {
		name string
		on   bool
	}{{notify.Ntfy, in.NtfyOn}, {notify.Telegram, in.TelegramOn}} {
		if !ch.on {
			continue
		}
		if err := notify.Send(r.Context(), ch.name, c, m); err != nil {
			return nil, bad(http.StatusBadGateway, err.Error())
		}
		sent = append(sent, ch.name)
	}
	if len(sent) == 0 {
		return nil, bad(http.StatusConflict, "Schalte zuerst ntfy oder Telegram ein.")
	}
	return object{"sent": sent}, nil
}

func (s *Server) backups(r *request) (any, error) {
	list, err := s.Backup.List()
	if err != nil {
		return nil, err
	}
	state, err := s.Store.BackupState(r.Context())
	if err != nil {
		return nil, err
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	outside, err := s.Store.OutsideState(r.Context())
	return object{"items": list, "dir": s.Backup.Dir, "error": state.Error, "outside": outside, "fingerprint": backup.Fingerprint(set.OutsideKey)}, err
}

const shortestCipher = 12

// readOutside checks where the copies of the backups go. The password of that server stays with it: another
// address, user or key needs it again.
func (s *Server) readOutside(r *request, c checks, in *settingsInput, old store.Settings) error {
	in.OutsideHost, in.OutsideUser = c.limit("outside_host", in.OutsideHost, 200), c.limit("outside_user", in.OutsideUser, 200)
	in.OutsideDir = strings.TrimRight(c.limit("outside_dir", in.OutsideDir, 300), "/")
	c.add(!strings.ContainsAny(in.OutsideHost, "/: ") || net.ParseIP(in.OutsideHost) != nil, "outside_host", "Nur der Name des Servers, zum Beispiel u12345.your-storagebox.de")
	c.add(in.OutsidePort > 0 && in.OutsidePort < 65536, "outside_port", "Bitte einen Port von 1 bis 65535 eingeben.")
	c.add(in.OutsideKeep >= 1 && in.OutsideKeep <= 1000, "outside_keep", "Bitte 1 bis 1000 eingeben.")
	c.add(!strings.ContainsFunc(in.OutsideDir, unicode.IsControl) && !slices.Contains(strings.Split(in.OutsideDir, "/"), ".."), "outside_dir", "Diesen Ordner gibt es nicht.")
	c.add(in.OutsideKey == "" || (len(in.OutsideKey) < 5000 && backup.ValidHostKey(in.OutsideKey)), "outside_host", "Bitte die Verbindung noch einmal prüfen.")
	var err error
	if in.OutsidePassword == "" && old.OutsideHost == in.OutsideHost && old.OutsidePort == in.OutsidePort && old.OutsideUser == in.OutsideUser && (old.OutsideKey == in.OutsideKey || old.OutsideKey == "") {
		if in.OutsidePassword, err = s.Store.Secret(r.Context(), store.OutsidePassword); err != nil {
			return err
		}
	}
	if in.OutsideCipher == "" {
		if in.OutsideCipher, err = s.Store.Secret(r.Context(), store.OutsideCipher); err != nil {
			return err
		}
	} else {
		c.add(len([]rune(in.OutsideCipher)) >= shortestCipher && strings.TrimSpace(in.OutsideCipher) == in.OutsideCipher, "outside_cipher", fmt.Sprintf("Bitte mindestens %d Zeichen, ohne Leerzeichen am Rand.", shortestCipher))
	}
	return nil
}

// outsideReady is what it takes to switch the copies on. To try the connection less is enough.
func outsideReady(in *settingsInput) error {
	c := checks{}
	if in.OutsideOn {
		c.add(in.BackupOn, "backup_on", "Ohne die nächtliche Sicherung gibt es nichts zu kopieren.")
		c.add(in.OutsideHost != "", "outside_host", "Bitte den Server eingeben.")
		c.add(in.OutsideUser != "", "outside_user", "Bitte den Benutzernamen eingeben.")
		c.add(in.OutsidePassword != "", "outside_password", "Bitte das Passwort eingeben. Nach einer Änderung am Server ist es noch einmal nötig.")
		c.add(in.OutsideCipher != "", "outside_cipher", "Bitte ein Passwort festlegen. Unverschlüsselt geht nichts nach draußen.")
		c.add(in.OutsideHost == "" || in.OutsideKey != "", "outside_host", "Bitte zuerst die Verbindung prüfen und den Server bestätigen.")
	}
	return c.err()
}

// checkOutside tries the connection. A server nobody has confirmed only says who it is; it does not get the password.
func (s *Server) checkOutside(r *request) (any, error) {
	in, err := s.readSettings(r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	c.add(in.OutsideHost != "", "outside_host", "Bitte den Server eingeben.")
	c.add(in.OutsideUser != "", "outside_user", "Bitte den Benutzernamen eingeben.")
	c.add(in.OutsidePassword != "", "outside_password", "Bitte das Passwort eingeben. Nach einer Änderung am Server ist es noch einmal nötig.")
	if err := c.err(); err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo verbindet sich mit keinem anderen Server.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	err = backup.Outside{Host: in.OutsideHost, Port: in.OutsidePort, User: in.OutsideUser, Password: in.OutsidePassword, Dir: in.OutsideDir, HostKey: in.OutsideKey}.Check(ctx)
	var unknown *backup.NewServer
	if errors.As(err, &unknown) {
		return object{"ok": false, "key": unknown.HostKey, "fingerprint": unknown.Fingerprint}, nil
	}
	if err != nil {
		slog.Warn("backup: check of the server outside", "error", errors.Unwrap(err))
		return nil, bad(http.StatusBadGateway, err.Error())
	}
	return object{"ok": true}, nil
}

// copyOutside brings the latest backup outside now.
func (s *Server) copyOutside(r *request) (any, error) {
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo verbindet sich mit keinem anderen Server.")
	}
	err := s.Backup.CopyOut(context.WithoutCancel(r.Context()))
	var known *backup.Error
	if errors.As(err, &known) {
		return nil, bad(http.StatusBadGateway, known.Text)
	}
	return done(err)
}

func (s *Server) makeBackup(r *request) (any, error) {
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo legt keine Sicherungen an.")
	}
	if err := s.Backup.Create(context.WithoutCancel(r.Context())); err != nil {
		return nil, bad(http.StatusInternalServerError, "Die Sicherung hat nicht geklappt. Ist der Ordner da, beschreibbar und noch Platz?")
	}
	return done(nil)
}

// --- stopwatch, pulse ---

func (s *Server) startWatch(r *request) (any, error) {
	in, err := decode[struct {
		PositionID int64 `json:"position_id"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.PositionID != 0 {
		if p, err := s.Store.Position(r.Context(), in.PositionID); err != nil || p.TicketID != r.id() {
			return nil, bad(http.StatusUnprocessableEntity, "Diese Leistung gehört nicht zum Ticket.")
		}
	}
	return done(s.Store.StartWatch(r.Context(), r.user.ID, r.id(), in.PositionID))
}

// saveWatch records what a stopwatch measured, as it was corrected in the form, and ends it.
func (s *Server) saveWatch(r *request) (any, error) {
	in, err := decode[struct {
		PositionID int64       `json:"position_id"`
		ServiceID  int64       `json:"service_id"`
		Times      []timeInput `json:"times"`
	}](r)
	if err != nil {
		return nil, err
	}
	w, err := s.Store.Watch(r.Context(), r.id(), r.user.ID)
	if err != nil {
		return nil, err
	}
	c := checks{}
	p := s.positionFor(r, w.TicketID, in.PositionID, in.ServiceID, c)
	if len(in.Times) == 0 || len(in.Times) > maxTimes {
		return nil, bad(http.StatusUnprocessableEntity, "Es ist keine Zeit zum Speichern da.")
	}
	var times []store.Time
	for i, t := range in.Times {
		t.UserID, t.Billable = 0, true
		times = append(times, s.checkTime(r, c, t, ":"+strconv.Itoa(i)))
	}
	if err := c.err(); err != nil {
		return nil, err
	}
	return done(s.Store.SaveWatch(r.Context(), *w, p, times, r.user.Name))
}

func (s *Server) pulse(r *request) (any, error) {
	rev, err := s.Store.Pulse(r.Context())
	if err != nil {
		return nil, err
	}
	mentions, err := s.Store.Mentions(r.Context(), r.user.ID)
	return object{"rev": rev, "mentions": mentions}, err
}

// --- similar tickets, wording ---

const maxSolved = 3000 // done tickets that are searched, the latest

func (s *Server) similarTickets(r *request) (any, error) {
	t, err := s.Store.Ticket(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	list, err := s.alike(r, *t, 3, func(store.Solved) bool { return true })
	if err != nil {
		return nil, err
	}
	out := []object{}
	for _, v := range list {
		out = append(out, object{"id": v.ID, "number": v.Number, "title": v.Title, "customer": v.Customer, "done": v.Done, "work": v.Work})
	}
	return out, nil
}

func (s *Server) polish(r *request) (any, error) {
	in, err := decode[struct{ Text string }](r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	in.Text = c.require("note", in.Text, 5000, "Schreib zuerst ein paar Stichworte.")
	if err := c.err(); err != nil {
		return nil, err
	}
	t, err := s.Store.Ticket(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	text, err := s.AI.Polish(r.Context(), r.user.ID, t.ID, t.Title, in.Text)
	var failed *ai.Error
	switch {
	case errors.Is(err, assist.ErrOff):
		return nil, bad(http.StatusConflict, "Das Ausformulieren ist ausgeschaltet.")
	case errors.As(err, &failed):
		return nil, bad(http.StatusBadGateway, failed.Text)
	}
	return object{"text": text}, err
}

// --- senders of a customer ---

// senders reads addresses and domains, separated by commas, spaces or lines.
func (c checks) senders(name, text string) []string {
	var out []string
	for _, m := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return strings.ContainsRune(", ;\n\t", r) }) {
		local, domain, ok := strings.Cut(m, "@")
		if !ok {
			domain = local
		}
		c.add(strings.Contains(domain, ".") && !strings.ContainsAny(domain, "@/"), name, "„"+m+"“ ist weder eine Adresse noch eine Domain. Beispiel: example.com")
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

func (s *Server) addSender(r *request) (any, error) {
	in, err := decode[struct{ Sender string }](r)
	if err != nil {
		return nil, err
	}
	v, err := s.Store.Customer(r.Context(), r.id())
	if err != nil {
		return nil, err
	}
	c := checks{}
	list := c.senders("sender", v.MailMatch+","+in.Sender)
	v.MailMatch = c.limit("sender", strings.Join(list, ", "), 2000)
	if err := c.err(); err != nil {
		return nil, err
	}
	return created(s.Store.SaveCustomer(r.Context(), *v))
}

// --- PK95 Monitoring ---

func (s *Server) alertToken(r *request) (any, error) {
	if s.Demo {
		return nil, bad(http.StatusForbidden, "Die Demo nimmt keine Störungen an.")
	}
	token := "pk95t_" + newToken()
	return object{"token": token}, s.Store.SetAlertToken(r.Context(), r.id(), token)
}

// alert takes a message of the JSON webhook of PK95 Monitoring. The token says which customer it is.
func (s *Server) alert(w http.ResponseWriter, r *http.Request) {
	key := "alert:" + s.visitor(r)
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	customer, err := s.Store.AlertCustomer(r.Context(), token)
	if errors.Is(err, store.ErrNotFound) {
		if !s.brake.take(key) {
			s.fail(w, bad(http.StatusTooManyRequests, "Zu viele Versuche. Bitte warte 15 Minuten."))
			return
		}
		s.fail(w, bad(http.StatusUnauthorized, "Das Token gilt nicht (mehr)."))
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	var in struct {
		Severity string `json:"severity"`
		Status   string `json:"status"`
		Title    string `json:"title"`
		Body     string `json:"body"`
		Details  *struct {
			Link  string                          `json:"link"`
			Facts []struct{ Label, Value string } `json:"facts"`
		} `json:"details"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil || json.Unmarshal(raw, &in) != nil || strings.TrimSpace(in.Title) == "" {
		s.fail(w, bad(http.StatusBadRequest, "Das ist keine Meldung von PK95 Monitoring. Stell dort den Webhook auf JSON."))
		return
	}
	set, err := s.Store.Settings(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	a := readAlert(in.Severity, in.Status, in.Title, in.Body, in.Details)
	a.Accepted = !set.ReviewNew
	id, err := s.Store.AddAlert(r.Context(), customer, a)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Inbox.Wake()
	out := object{"ok": true}
	if id != 0 {
		out["ticket"] = s.Store.Number(r.Context(), id)
	}
	reply(w, http.StatusOK, out)
}

func readAlert(severity, status, title, body string, details *struct {
	Link  string                          `json:"link"`
	Facts []struct{ Label, Value string } `json:"facts"`
}) store.Alert {
	c := checks{} // only to cut, a long message is no reason to lose it
	cut := func(v string, n int) string {
		v = strings.ToValidUTF8(strings.ReplaceAll(v, "\x00", ""), "")
		if r := []rune(v); len(r) > n {
			v = string(r[:n-1]) + "…"
		}
		return c.limit("", v, n)
	}
	a := store.Alert{Title: cut(strings.Join(strings.Fields(title), " "), 200), Over: status == "ok" || (status == "" && severity == "info"), Priority: "high"}
	if severity == "critical" || status == "error" {
		a.Priority = "urgent"
	}
	text := []string{body}
	// "Kritisch: Server – Check" and "Wieder OK: Server – Check" are about the same
	_, subject, ok := strings.Cut(a.Title, ": ")
	if !ok {
		subject = a.Title
	}
	a.Key = subject
	if details != nil {
		for _, f := range details.Facts {
			text = append(text, "- "+f.Label+": "+f.Value)
		}
		// the page of one check is a better key than words; lists and reports are the same for all
		if l := details.Link; strings.Count(l, "/") >= 2 && !strings.HasPrefix(l, "/reports") {
			a.Key = l
		}
	}
	a.Key, a.Text = cut(a.Key, 500), cut(strings.TrimSpace(strings.Join(text, "\n")), 8000)
	return a
}

// --- a reply with files ---

const maxReplyFiles = 20 << 20 // together; many mail servers take no more

type replyInput struct {
	To, Subject, Text string
	Cc                string // any number of addresses, separated by commas
	Appointment       int64  // goes along as a file for the calendar
	Wait              bool   // the ticket then waits for the customer
	Quote             int64  // the entry of the history it answers: what the customer wrote goes back with it
	files             []store.Upload
}

// readReply reads JSON, or a form if files go along.
func readReply(r *request) (replyInput, error) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return decode[replyInput](r)
	}
	fields, files, err := readForm(r, maxReplyFiles, "Die Anhänge sind zusammen größer als 20 MB. So große E-Mails nehmen viele Server nicht an.")
	in := replyInput{To: fields["to"], Cc: fields["cc"], Subject: fields["subject"], Text: fields["text"], Wait: fields["wait"] != "", files: files}
	in.Appointment, _ = strconv.ParseInt(fields["appointment"], 10, 64)
	in.Quote, _ = strconv.ParseInt(fields["quote"], 10, 64)
	return in, err
}

// readForm reads the fields and files of a form. limit is for all files together.
func readForm(r *request, limit int, tooLarge string) (map[string]string, []store.Upload, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, nil, bad(http.StatusBadRequest, "Die Anfrage war nicht lesbar.")
	}
	fields, files, size := map[string]string{}, []store.Upload{}, 0
	for {
		p, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			return fields, files, nil
		}
		if err != nil {
			return nil, nil, err
		}
		data, err := io.ReadAll(p)
		if err != nil {
			return nil, nil, err
		}
		if p.FileName() == "" {
			fields[p.FormName()] = string(data)
			continue
		}
		if size += len(data); size > limit {
			return nil, nil, bad(http.StatusRequestEntityTooLarge, tooLarge)
		}
		files = append(files, inbox.Upload(p.FileName(), p.Header.Get("Content-Type"), data))
	}
}

// ResetLogin lets a user back in who lost password or passkeys, from the command line of the server.
func ResetLogin(ctx context.Context, st *store.Store, login string) (password string, err error) {
	u, err := st.UserByLogin(ctx, login)
	if err != nil {
		return "", err
	}
	password = newToken()[:16]
	if u.Password, err = hash(password); err != nil {
		return "", err
	}
	u.PasskeyOnly, u.Active = false, true
	return password, st.UpdateUser(ctx, *u, "")
}
