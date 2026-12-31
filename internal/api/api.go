// Package api is the web server: the JSON API under /api and the embedded web interface.
package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"pk95ticket/internal/assist"
	"pk95ticket/internal/backup"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/store"
)

const (
	cookieName = "pk95ticket_session"
	maxBody    = 1 << 20
	maxUpload  = 60 << 20
)

// Config is what the server needs.
type Config struct {
	Version        string
	Store          *store.Store
	Inbox          *inbox.Worker
	AI             *assist.Service
	Backup         *backup.Runner
	Web            fs.FS
	DataDir        string
	Demo           bool
	TrustedProxies string // addresses or networks, separated by commas
}

// Server answers all requests.
type Server struct {
	Config
	mux     *http.ServeMux
	proxies []netip.Prefix
	brake   brake
	flood   brake // messages from the portal
	open    ceremonies
	static  map[string]asset
	asking  questions // to the map service

	microsoftMu sync.Mutex
	microsoft   *signIn
}

type asset struct {
	data []byte
	kind string
	etag string
}

// request is one call with its signed-in user.
type request struct {
	*http.Request
	w    http.ResponseWriter
	user *store.User
}

type handler func(r *request) (any, error)

// problem is an error for the caller: a German text, and texts for single fields.
type problem struct {
	Status int               `json:"-"`
	Text   string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
}

func (p *problem) Error() string { return p.Text }

func bad(status int, text string) error { return &problem{Status: status, Text: text} }

// access says who may call a route: everybody, staff (any signed-in user), or one of the rights,
// separated by spaces.
type access string

const (
	everybody access = "everybody"
	staff     access = "staff"
	admins    access = store.RightAdmin
	workers   access = store.RightWork + " " + store.RightPlan
	editors   access = store.RightWork + " " + store.RightPlan + " " + store.RightJudge
	planners  access = store.RightPlan
	reviewers access = store.RightPlan + " " + store.RightJudge // who may change what others chose
	catalog   access = store.RightCatalog
	judges    access = store.RightJudge
	billers   access = store.RightJudge + " " + store.RightHandover
	handovers access = store.RightHandover
	deciders  access = store.RightPlan + " " + store.RightJudge + " " + store.RightHandover
)

// New builds the server.
func New(c Config) (*Server, error) {
	s := &Server{Config: c, mux: http.NewServeMux(), brake: brake{failed: map[string][]time.Time{}, window: 15 * time.Minute, limit: 5}, flood: brake{failed: map[string][]time.Time{}, window: time.Hour, limit: portalPerHour}, static: map[string]asset{}}
	for _, p := range strings.Split(c.TrustedProxies, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(p)
		if err != nil {
			addr, err2 := netip.ParseAddr(p)
			if err2 != nil {
				return nil, errors.New("PK95_TRUSTED_PROXIES: " + p + " is neither an address nor a network")
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		s.proxies = append(s.proxies, prefix)
	}
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	err := fs.WalkDir(c.Web, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(c.Web, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		s.static[p] = asset{data, mime.TypeByExtension(path.Ext(p)), `"` + hex.EncodeToString(sum[:8]) + `"`}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.routes()
	return s, nil
}

func (s *Server) handle(pattern string, who access, h handler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, hr *http.Request) {
		r := &request{Request: hr, w: w}
		if hr.Method != http.MethodGet {
			// another site cannot set this header, so it cannot act with the user's cookie
			if hr.Header.Get("X-PK95") != "1" {
				s.fail(w, bad(http.StatusForbidden, "Die Anfrage kam nicht von PK95 Ticket."))
				return
			}
			if hr.Body != nil {
				limit := int64(maxBody)
				if strings.HasPrefix(hr.Header.Get("Content-Type"), "multipart/form-data") {
					limit = maxUpload
				}
				hr.Body = http.MaxBytesReader(w, hr.Body, limit)
			}
		}
		if c, err := hr.Cookie(cookieName); err == nil {
			u, err := s.Store.SessionUser(hr.Context(), c.Value)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				s.fail(w, err)
				return
			}
			r.user = u
		}
		if who != everybody && r.user == nil {
			s.fail(w, bad(http.StatusUnauthorized, "Bitte melde dich an."))
			return
		}
		if who != everybody && who != staff && !r.user.Can(strings.Fields(string(who))...) {
			s.fail(w, bad(http.StatusForbidden, "Dafür fehlt dir das Recht. Ein Administrator kann dir eine passende Rolle geben."))
			return
		}
		v, err := h(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if v != nil {
			reply(w, http.StatusOK, v)
		}
	})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	var p *problem
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &p):
	case errors.As(err, &tooLarge):
		p = &problem{Status: http.StatusRequestEntityTooLarge, Text: "Das ist zu groß. Erlaubt sind bis zu 60 MB auf einmal."}
	case errors.Is(err, store.ErrNotFound):
		p = &problem{Status: http.StatusNotFound, Text: "Das gibt es nicht (mehr)."}
	case errors.Is(err, store.ErrMerged):
		p = &problem{Status: http.StatusConflict, Text: "Dieses Ticket wurde mit einem anderen zusammengeführt und lässt sich nicht mehr ändern."}
	case errors.Is(err, store.ErrLocked):
		p = &problem{Status: http.StatusConflict, Text: "Das Ticket ist schon übergeben und lässt sich nicht mehr ändern."}
	default:
		slog.Error("request failed", "error", err)
		p = &problem{Status: http.StatusInternalServerError, Text: "Das hat nicht geklappt. Näheres steht im Protokoll des Servers."}
	}
	reply(w, p.Status, p)
}

// ServeHTTP answers a request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https://tile.openstreetmap.org; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	if strings.HasPrefix(r.URL.Path, "/api/") {
		s.mux.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	a, ok := s.static[name]
	if !ok {
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		a = s.static["index.html"] // the pages of the app
		if name == "portal" || strings.HasPrefix(name, "portal/") {
			a = s.static["portal.html"]
		}
	}
	h.Set("Content-Type", a.kind)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", a.etag)
	if r.Header.Get("If-None-Match") == a.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(a.data)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(a.data)
	}
}

func decode[T any](r *request) (T, error) {
	var v T
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return v, err
		}
		return v, bad(http.StatusBadRequest, "Die Anfrage war nicht lesbar.")
	}
	return v, nil
}

func (r *request) id() int64 {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return n
}

func (r *request) number(name string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	return n
}

// --- sign-in ---

// brake slows down guessing (five failures per address or login name in 15 minutes) and flooding.
type brake struct {
	mu     sync.Mutex
	failed map[string][]time.Time
	window time.Duration
	limit  int
}

// take counts an attempt before the password is checked, so that parallel ones count too.
func (b *brake) take(keys ...string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	for k, v := range b.failed {
		if now.Sub(v[len(v)-1]) > b.window {
			delete(b.failed, k)
		}
	}
	for _, k := range keys {
		n := 0
		for _, t := range b.failed[k] {
			if now.Sub(t) < b.window {
				n++
			}
		}
		if n >= b.limit {
			return false
		}
	}
	for _, k := range keys {
		b.failed[k] = append(b.failed[k], now)
	}
	return true
}

func (b *brake) reset(keys ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, k := range keys {
		delete(b.failed, k)
	}
}

// visitor is the client's address; X-Forwarded-For only counts from a trusted proxy.
func (s *Server) visitor(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	trusted := func(a netip.Addr) bool {
		for _, p := range s.proxies {
			if p.Contains(a.Unmap()) {
				return true
			}
		}
		return false
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && trusted(addr); i-- {
		next, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		addr = next
	}
	return addr.Unmap().String()
}

// fromProxy reports whether a request comes straight from a trusted proxy.
func (s *Server) fromProxy(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	for _, p := range s.proxies {
		if p.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

func (s *Server) https(r *http.Request) bool {
	return r.TLS != nil || (s.fromProxy(r) && r.Header.Get("X-Forwarded-Proto") == "https")
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Server) signIn(r *request, user int64, remember bool) error {
	token := newToken()
	if err := s.Store.AddSession(r.Context(), token, user, remember); err != nil {
		return err
	}
	c := &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.https(r.Request)}
	if remember {
		c.MaxAge = 30 * 24 * 3600
	}
	http.SetCookie(r.w, c)
	return nil
}

func (r *request) token() string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// codeFile holds the code for setting up the first administrator.
func (s *Server) codeFile() string { return filepath.Join(s.DataDir, "setup-code") }

// setupCode reads the stored code, "" if there is none.
func (s *Server) setupCode() string {
	b, err := os.ReadFile(s.codeFile())
	code := strings.TrimSpace(string(b))
	if err != nil || len(code) < 16 {
		return ""
	}
	return code
}

// PrepareSetup writes a setup code if there is no user yet, and returns it. The file ends with a
// line break: without one, zsh shows a % behind the code, which then gets copied along.
func (s *Server) PrepareSetup(users int) (string, error) {
	if users > 0 {
		_ = os.Remove(s.codeFile())
		return "", nil
	}
	if code := s.setupCode(); code != "" {
		return code, nil
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	code := hex.EncodeToString(b)
	return code, os.WriteFile(s.codeFile(), []byte(code+"\n"), 0o600)
}
