// Package graphtest is a small Microsoft 365 for tests: signing in, one mailbox with folders, and sending. It is part of no program.
package graphtest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pk95ticket/internal/graph"
)

// What the app and the mailbox are called here.
const (
	Tenant  = "11111111-2222-3333-4444-555555555555"
	App     = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	Secret  = "the secret of the app"
	Mailbox = "support@example.com"
)

// Mail lies in a folder.
type Mail struct {
	ID       string
	Folder   string
	Received time.Time
	Raw      string
}

// Server plays Microsoft. Its fields may be changed under Lock.
type Server struct {
	sync.Mutex
	T       *testing.T
	URL     string
	Folders map[string]string // the way to it, as "inbox/Rechnungen" → id
	Mails   []Mail            // in the order they came in
	Stale   bool              // it has forgotten all links, once
	Next    string            // a wrong link it hands out
	Denied  bool              // the app may do nothing
	Long    string            // the long token that is valid
	Typed   bool              // the person has typed in the code
	Tokens  int               // handed out
	Loaded  int               // mails that were loaded
	Sent    []string          // the mails as they came
	From    []string          // whose mailbox sent them
	// what an administrator had made
	Admin  bool              // the person who types in the code may do that
	Apps   map[string]string // id of an app → its secret, "" = none yet
	Rights []string
	Slow   int  // so often something just made is not known yet
	NoKey  bool // giving a secret fails
	setup  bool
	valid  string
}

// Start starts it, with a client that knows no other Microsoft.
func Start(t *testing.T) (*Server, *graph.Client) {
	s := &Server{T: t, Folders: map[string]string{"inbox": "F1", "inbox/Rechnungen": "F2", "Büro & Mehr": "F3"}, Long: "long-1", Admin: true, Apps: map[string]string{App: Secret}}
	h := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(h.Close)
	s.URL = h.URL
	c := graph.New()
	c.Login, c.API, c.Pause = h.URL+"/login", h.URL+"/v1.0", time.Millisecond
	return s, c
}

// Put lets a mail come in.
func (s *Server) Put(folder, id string, received time.Time, raw string) {
	s.Lock()
	defer s.Unlock()
	s.Mails = append(s.Mails, Mail{id, folder, received, raw})
}

func say(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type m = map[string]any

func fail(w http.ResponseWriter, status int, code string) {
	say(w, status, m{"error": m{"code": code, "message": "no"}})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	if rest, ok := strings.CutPrefix(r.URL.Path, "/login/"+Tenant+"/oauth2/v2.0/"); ok {
		s.login(w, r, rest)
		return
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/login/organizations/oauth2/v2.0/"); ok {
		s.admin(w, r, rest)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/login/") {
		say(w, 400, m{"error": "invalid_request", "error_codes": []int{90002}})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+s.valid || s.valid == "" {
		fail(w, 401, "InvalidAuthenticationToken")
		return
	}
	if s.Denied {
		fail(w, 403, "ErrorAccessDenied")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1.0")
	if strings.HasPrefix(path, "/applications") || strings.HasPrefix(path, "/servicePrincipals") {
		s.make(w, r, path)
		return
	}
	if path == "/me" {
		say(w, 200, m{"mail": nil, "userPrincipalName": "ich@example.com"})
		return
	}
	whose := Mailbox
	path, ok := strings.CutPrefix(path, "/users/"+Mailbox)
	if !ok {
		whose = "me"
		if path, ok = strings.CutPrefix(path, "/me"); !ok {
			fail(w, 404, "ErrorInvalidUser")
			return
		}
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "/sendMail" && r.Method == "POST":
		raw, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, r.Body))
		if err != nil || r.Header.Get("Content-Type") != "text/plain" {
			fail(w, 400, "ErrorMimeContentInvalidBase64String")
			return
		}
		s.Sent, s.From = append(s.Sent, string(raw)), append(s.From, whose)
		w.WriteHeader(202)
	case len(parts) == 3 && parts[0] == "messages" && parts[2] == "$value":
		for _, x := range s.Mails {
			if x.ID == parts[1] {
				s.Loaded++
				_, _ = io.WriteString(w, x.Raw)
				return
			}
		}
		fail(w, 404, "ErrorItemNotFound")
	case len(parts) == 4 && parts[0] == "mailFolders" && parts[3] == "delta":
		s.delta(w, r, parts[1])
	case parts[0] == "mailFolders":
		s.folder(w, r, parts[1:])
	default:
		s.T.Error("asked for", r.Method, r.URL)
		fail(w, 400, "BadRequest")
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, what string) {
	_ = r.ParseForm()
	f := r.PostForm
	key, known := s.Apps[f.Get("client_id")]
	if !known {
		say(w, 400, m{"error": "unauthorized_client", "error_codes": []int{700016}})
		return
	}
	if what == "devicecode" {
		say(w, 200, m{"device_code": "device", "user_code": "ABCD-EFGH", "verification_uri": "https://microsoft.com/devicelogin", "expires_in": 900, "interval": 5, "message": "x"})
		return
	}
	out := m{"token_type": "Bearer", "expires_in": 3600}
	switch f.Get("grant_type") {
	case "client_credentials":
		if key == "" || f.Get("client_secret") != key {
			say(w, 401, m{"error": "invalid_client", "error_codes": []int{7000215}})
			return
		}
	case "refresh_token":
		if f.Get("refresh_token") != s.Long {
			say(w, 400, m{"error": "invalid_grant", "error_codes": []int{70043}})
			return
		}
		s.Long += "+"
		out["refresh_token"] = s.Long
	default:
		if !s.Typed {
			say(w, 400, m{"error": "authorization_pending", "error_codes": []int{70016}})
			return
		}
		out["refresh_token"] = s.Long
	}
	s.Tokens++
	s.valid = fmt.Sprintf("short-%d", s.Tokens)
	out["access_token"] = s.valid
	say(w, 200, out)
}

// Expire makes the short token worthless.
func (s *Server) Expire() { s.Lock(); s.valid = ""; s.Unlock() }

func (s *Server) count(id string) (n int) {
	for _, x := range s.Mails {
		if x.Folder == id {
			n++
		}
	}
	return n
}

func (s *Server) folder(w http.ResponseWriter, r *http.Request, way []string) {
	if len(way) == 1 {
		id := way[0]
		if id == "inbox" {
			id = s.Folders["inbox"]
		}
		say(w, 200, m{"id": id, "totalItemCount": s.count(id)})
		return
	}
	in := ""
	if len(way) == 2 && way[1] == "childFolders" {
		for name, id := range s.Folders {
			if id == way[0] || name == way[0] {
				in = name + "/"
			}
		}
	}
	name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Query().Get("$filter"), "displayName eq '"), "'")
	list := []m{}
	if id, ok := s.Folders[in+strings.ReplaceAll(name, "''", "'")]; ok {
		list = append(list, m{"id": id, "totalItemCount": s.count(id)})
	}
	say(w, 200, m{"value": list})
}

func (s *Server) delta(w http.ResponseWriter, r *http.Request, folder string) {
	q := r.URL.Query()
	at, _ := strconv.Atoi(q.Get("$token"))
	if q.Has("$token") && s.Stale {
		s.Stale = false
		fail(w, 410, "syncStateNotFound")
		return
	}
	if !q.Has("$token") && q.Get("changeType") != "created" {
		s.T.Error("it would get every change:", r.URL)
	}
	list := []m{}
	for ; at < len(s.Mails) && len(list) < 2; at++ {
		if x := s.Mails[at]; x.Folder == folder {
			list = append(list, m{"id": x.ID, "receivedDateTime": x.Received.UTC().Format(time.RFC3339)})
		}
	}
	link := fmt.Sprintf("%s%s?$token=%d", s.URL, r.URL.Path, at)
	out := m{"value": list}
	if at < len(s.Mails) {
		out["@odata.nextLink"] = link
	} else {
		out["@odata.deltaLink"] = link
	}
	if s.Next != "" {
		delete(out, "@odata.deltaLink")
		out["@odata.nextLink"] = s.Next
	}
	say(w, 200, out)
}

// Made is the app an administrator had made.
const Made = "99999999-8888-7777-6666-555555555555"

func (s *Server) admin(w http.ResponseWriter, r *http.Request, what string) {
	_ = r.ParseForm()
	if !strings.HasPrefix(r.PostForm.Get("client_id"), "14d82eec-") {
		s.T.Error("signing in with", r.PostForm)
	}
	if what == "devicecode" {
		if !strings.Contains(r.PostForm.Get("scope"), "Application.ReadWrite.All") || strings.Contains(r.PostForm.Get("scope"), "offline_access") {
			s.T.Error("asked for", r.PostForm.Get("scope")) // a long token of an administrator is the last thing we want
		}
		say(w, 200, m{"device_code": "admin", "user_code": "ADMI-NNNN", "verification_uri": "https://microsoft.com/devicelogin", "expires_in": 900, "interval": 5})
		return
	}
	if !s.Typed {
		say(w, 400, m{"error": "authorization_pending"})
		return
	}
	s.Tokens++
	s.valid = fmt.Sprintf("short-%d", s.Tokens)
	id := base64.RawURLEncoding.EncodeToString([]byte(`{"tid":"` + Tenant + `","preferred_username":"admin@example.com"}`))
	say(w, 200, m{"access_token": s.valid, "expires_in": 3600, "id_token": "x." + id + ".y"})
}

func (s *Server) make(w http.ResponseWriter, r *http.Request, path string) {
	in := m{}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if !s.Admin {
		fail(w, 403, "Authorization_RequestDenied")
		return
	}
	later := func() bool {
		if s.Slow > 0 {
			s.Slow--
			fail(w, 404, "Request_ResourceNotFound")
			return true
		}
		return false
	}
	_, exists := s.Apps[Made]
	switch r.Method + " " + path {
	case "GET /servicePrincipals(appId='00000003-0000-0000-c000-000000000000')":
		say(w, 200, m{"id": "graph", "appId": "x", "appRoles": []m{{"id": "role-read", "value": "Mail.Read"}, {"id": "role-write", "value": "Mail.ReadWrite"}, {"id": "role-send", "value": "Mail.Send"}}})
	case "GET /applications(appId='" + Made + "')":
		if !exists {
			fail(w, 404, "Request_ResourceNotFound")
			return
		}
		say(w, 200, m{"id": "object", "appId": Made})
	case "POST /applications":
		if in["signInAudience"] != "AzureADMyOrg" {
			s.T.Error("an app for everybody:", in)
		}
		s.Apps[Made] = ""
		say(w, 201, m{"id": "object", "appId": Made})
	case "GET /servicePrincipals(appId='" + Made + "')":
		if !s.setup {
			fail(w, 404, "Request_ResourceNotFound")
			return
		}
		say(w, 200, m{"id": "here", "appId": Made})
	case "POST /servicePrincipals":
		if !later() {
			s.setup = true
			say(w, 201, m{"id": "here", "appId": Made})
		}
	case "GET /servicePrincipals/here/appRoleAssignments":
		list := []m{}
		for _, x := range s.Rights {
			list = append(list, m{"appRoleId": x})
		}
		say(w, 200, m{"value": list})
	case "POST /servicePrincipals/graph/appRoleAssignedTo":
		if !later() {
			if in["principalId"] != "here" || in["resourceId"] != "graph" {
				s.T.Error(in)
			}
			s.Rights = append(s.Rights, in["appRoleId"].(string))
			say(w, 201, m{})
		}
	case "POST /applications/object/addPassword":
		if s.NoKey {
			fail(w, 500, "InternalServerError")
			return
		}
		s.Apps[Made] += "made-secret"
		say(w, 200, m{"secretText": s.Apps[Made]})
	case "DELETE /applications/object":
		delete(s.Apps, Made)
		s.setup, s.Rights = false, nil
		w.WriteHeader(204)
	default:
		s.T.Error("asked for", r.Method, r.URL)
		fail(w, 400, "BadRequest")
	}
}
