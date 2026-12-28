package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"golang.org/x/crypto/bcrypt"

	"pk95ticket/internal/store"
)

// Passkeys, as in the other PK95 apps: discoverable, and with user verification, so a sign-in
// needs the device and its PIN, finger or face. Registering and signing in take two requests: the
// first hands out a challenge, the second brings the signed answer.

const (
	ceremonyTime  = 5 * time.Minute
	maxCeremonies = 2000 // anybody can begin a sign-in
	maxPasskeys   = 20
)

type ceremony struct {
	user    int64 // who registers, 0 = a sign-in
	name    string
	origin  string
	data    webauthn.SessionData
	expires time.Time
}

// ceremonies are the open ones. Each challenge is good for one answer.
type ceremonies struct {
	mu   sync.Mutex
	open map[string]ceremony
}

func (c *ceremonies) add(v ceremony) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	oldest := ""
	for id, o := range c.open {
		if now.After(o.expires) {
			delete(c.open, id)
		} else if oldest == "" || o.expires.Before(c.open[oldest].expires) {
			oldest = id
		}
	}
	if len(c.open) >= maxCeremonies {
		delete(c.open, oldest)
	}
	if c.open == nil {
		c.open = map[string]ceremony{}
	}
	v.expires = now.Add(ceremonyTime)
	id := newToken()
	c.open[id] = v
	return id
}

func (c *ceremonies) take(id string, user int64) (ceremony, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.open[id]
	delete(c.open, id)
	return v, ok && v.user == user && time.Now().Before(v.expires)
}

type passkeyUser struct {
	handle []byte
	name   string
	creds  []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return u.handle }
func (u passkeyUser) WebAuthnName() string                       { return u.name }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.name }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }

// origin is the address the browser shows the app on. It has to be the one the request came to.
func (s *Server) origin(r *request) (origin, host string, err error) {
	origin = strings.ToLower(r.Header.Get("Origin"))
	u, e := url.Parse(origin)
	if e != nil || u.Host == "" {
		return "", "", bad(http.StatusConflict, "Der Browser hat die Adresse der Seite nicht mitgeschickt.")
	}
	host = u.Hostname()
	switch {
	case net.ParseIP(host) != nil:
		return "", "", bad(http.StatusConflict, "Passkeys brauchen einen Hostnamen. Über eine IP-Adresse gehen sie nicht.")
	case u.Scheme != "https" && host != "localhost":
		return "", "", bad(http.StatusConflict, "Passkeys gehen nur über HTTPS.")
	}
	sentTo := r.Host
	if h := r.Header.Get("X-Forwarded-Host"); h != "" && s.fromProxy(r.Request) {
		sentTo = h
	}
	if !strings.EqualFold(u.Host, sentTo) {
		return "", "", bad(http.StatusConflict, "Beim Server kommt eine andere Adresse an als im Browser. Der Reverse-Proxy muss den Hostnamen weiterreichen.")
	}
	return origin, host, nil
}

func relyingParty(origin, host string) (*webauthn.WebAuthn, error) {
	resident := true
	return webauthn.New(&webauthn.Config{RPID: host, RPDisplayName: "PK95 Ticket", RPOrigins: []string{origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{RequireResidentKey: &resident,
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired},
		ExtensionsUnsolicitedOutputPolicy: protocol.UnsolicitedOutputPolicyIgnore})
}

type passkeyAnswer struct {
	ID         string          `json:"id"`
	Remember   bool            `json:"remember"`
	Credential json.RawMessage `json:"credential"`
}

func reason(err error) string {
	var p *protocol.Error
	text := err.Error()
	if errors.As(err, &p) {
		text = p.Details + ": " + p.DevInfo
	}
	return text[:min(len(text), 300)]
}

func (s *Server) passkeyLoginBegin(r *request) (any, error) {
	origin, host, err := s.origin(r)
	if err != nil {
		return nil, err
	}
	rp, err := relyingParty(origin, host)
	if err != nil {
		return nil, err
	}
	options, data, err := rp.BeginDiscoverableLogin()
	if err != nil {
		return nil, err
	}
	return object{"id": s.open.add(ceremony{origin: origin, data: *data}), "options": options.Response}, nil
}

func (s *Server) passkeyLogin(r *request) (any, error) {
	in, err := decode[passkeyAnswer](r)
	if err != nil {
		return nil, err
	}
	key := "ip:" + s.visitor(r.Request)
	if !s.brake.take(key) {
		return nil, bad(http.StatusTooManyRequests, "Zu viele Versuche. Bitte warte 15 Minuten.")
	}
	refuse := func(why string) (any, error) {
		slog.Warn("passkey refused", "reason", why)
		return nil, bad(http.StatusUnauthorized, "Die Anmeldung mit dem Passkey hat nicht geklappt. Bitte versuch es noch einmal.")
	}
	c, ok := s.open.take(in.ID, 0)
	if !ok {
		return refuse("unknown or expired challenge")
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(in.Credential)
	if err != nil {
		return refuse(reason(err))
	}
	p, err := s.Store.PasskeyByCredential(r.Context(), parsed.RawID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && p.Host != c.data.RelyingPartyID) {
		return refuse("unknown passkey")
	}
	if err != nil {
		return nil, err
	}
	u, err := s.Store.User(r.Context(), p.UserID)
	if err != nil {
		return nil, err
	}
	if !u.Active {
		return refuse("locked user")
	}
	handle, err := s.Store.PasskeyHandle(r.Context(), u.ID)
	if err != nil {
		return nil, err
	}
	var known webauthn.Credential
	if err := json.Unmarshal([]byte(p.Data), &known); err != nil {
		return nil, err
	}
	rp, err := relyingParty(c.origin, c.data.RelyingPartyID)
	if err != nil {
		return nil, err
	}
	owner := passkeyUser{handle: handle, name: u.Login, creds: []webauthn.Credential{known}}
	// checks challenge, origin, host, signature, user verification and whose passkey it is
	cred, err := rp.ValidateDiscoverableLogin(func(_, _ []byte) (webauthn.User, error) { return owner, nil }, c.data, parsed)
	if err != nil {
		return refuse(reason(err))
	}
	if cred.Authenticator.CloneWarning {
		return refuse("sign counter did not increase, the key may be a copy")
	}
	data, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	if err := s.Store.UsePasskey(r.Context(), p.ID, p.Data, string(data)); errors.Is(err, store.ErrNotFound) {
		return refuse("used twice at the same time")
	} else if err != nil {
		return nil, err
	}
	s.brake.reset(key)
	return done(s.signIn(r, u.ID, in.Remember))
}

func (s *Server) passkeys(r *request) (any, error) {
	list, err := s.Store.Passkeys(r.Context(), r.user.ID)
	return object{"items": list, "only": r.user.PasskeyOnly}, err
}

// ownPassword asks a signed-in user for the password again: a stolen session must not turn into
// lasting access.
func (s *Server) ownPassword(r *request, field, password string) error {
	key := "password:" + r.user.Login
	if !s.brake.take(key) {
		return bad(http.StatusTooManyRequests, "Zu viele Versuche. Bitte warte 15 Minuten.")
	}
	if bcrypt.CompareHashAndPassword([]byte(r.user.Password), []byte(password)) != nil {
		return &problem{Status: http.StatusUnprocessableEntity, Text: "Bitte prüfe die Eingaben.", Fields: checks{field: "Das Passwort stimmt nicht."}}
	}
	s.brake.reset(key)
	return nil
}

func (s *Server) addPasskeyBegin(r *request) (any, error) {
	in, err := decode[struct{ Name, Password string }](r)
	if err != nil {
		return nil, err
	}
	if s.Demo {
		return nil, bad(http.StatusForbidden, "In der Demo lassen sich keine Passkeys einrichten.")
	}
	origin, host, err := s.origin(r)
	if err != nil {
		return nil, err
	}
	c := checks{}
	in.Name = c.require("name", in.Name, 64, "Bitte einen Namen eingeben.")
	if err := c.err(); err != nil {
		return nil, err
	}
	if err := s.ownPassword(r, "password", in.Password); err != nil {
		return nil, err
	}
	list, err := s.Store.Passkeys(r.Context(), r.user.ID)
	if err != nil {
		return nil, err
	}
	if len(list) >= maxPasskeys {
		return nil, bad(http.StatusConflict, "Mehr Passkeys sind nicht möglich. Entferne zuerst einen.")
	}
	exclude := []protocol.CredentialDescriptor{}
	for _, p := range list {
		var cred webauthn.Credential
		if p.Host == host && json.Unmarshal([]byte(p.Data), &cred) == nil {
			exclude = append(exclude, cred.Descriptor())
		}
	}
	handle, err := s.Store.PasskeyHandle(r.Context(), r.user.ID)
	if err != nil {
		return nil, err
	}
	rp, err := relyingParty(origin, host)
	if err != nil {
		return nil, err
	}
	options, data, err := rp.BeginRegistration(passkeyUser{handle: handle, name: r.user.Login}, webauthn.WithExclusions(exclude))
	if err != nil {
		return nil, err
	}
	return object{"id": s.open.add(ceremony{user: r.user.ID, name: in.Name, origin: origin, data: *data}), "options": options.Response}, nil
}

func (s *Server) addPasskey(r *request) (any, error) {
	in, err := decode[passkeyAnswer](r)
	if err != nil {
		return nil, err
	}
	c, ok := s.open.take(in.ID, r.user.ID)
	if !ok {
		return nil, bad(http.StatusConflict, "Der Vorgang ist abgelaufen. Bitte versuch es noch einmal.")
	}
	refuse := func(err error) (any, error) {
		slog.Warn("new passkey refused", "reason", reason(err))
		return nil, bad(http.StatusBadRequest, "Der Passkey ließ sich nicht prüfen. Bitte versuch es noch einmal.")
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(in.Credential)
	if err != nil {
		return refuse(err)
	}
	handle, err := s.Store.PasskeyHandle(r.Context(), r.user.ID)
	if err != nil {
		return nil, err
	}
	rp, err := relyingParty(c.origin, c.data.RelyingPartyID)
	if err != nil {
		return nil, err
	}
	cred, err := rp.CreateCredential(passkeyUser{handle: handle, name: r.user.Login}, c.data, parsed)
	if err != nil {
		return refuse(err)
	}
	cred.Attestation = webauthn.CredentialAttestation{} // checked, not needed again
	data, err := json.Marshal(cred)
	if err != nil {
		return nil, err
	}
	return done(s.Store.AddPasskey(r.Context(), store.Passkey{UserID: r.user.ID, Name: c.name, Host: c.data.RelyingPartyID, Credential: cred.ID, Data: string(data)}))
}

func (s *Server) deletePasskey(r *request) (any, error) {
	err := s.Store.DeletePasskey(r.Context(), r.user.ID, r.id())
	if errors.Is(err, store.ErrInUse) {
		return nil, bad(http.StatusConflict, "Das ist dein letzter Passkey, und das Passwort allein genügt bei dir nicht. Erlaube zuerst wieder die Anmeldung mit Passwort.")
	}
	return done(err)
}

// passkeyOnly decides whether the password alone still signs the user in.
func (s *Server) passkeyOnly(r *request) (any, error) {
	in, err := decode[struct {
		On       bool
		Password string
	}](r)
	if err != nil {
		return nil, err
	}
	if err := s.ownPassword(r, "password", in.Password); err != nil {
		return nil, err
	}
	if in.On {
		_, host, err := s.origin(r)
		if err != nil {
			return nil, err
		}
		list, err := s.Store.Passkeys(r.Context(), r.user.ID)
		if err != nil {
			return nil, err
		}
		proven := false // one that never signed in might not work at all
		for _, p := range list {
			proven = proven || (p.Host == host && p.Used > 0)
		}
		if !proven {
			return nil, bad(http.StatusConflict, "Melde dich zuerst einmal mit einem Passkey an. Dann ist sicher, dass er funktioniert.")
		}
	}
	u := *r.user
	u.PasskeyOnly = in.On
	return done(s.Store.UpdateUser(r.Context(), u, r.token()))
}
