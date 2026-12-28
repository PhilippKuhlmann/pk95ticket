package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"

	"pk95ticket/internal/inbox"
	"pk95ticket/internal/store"
)

var b64u = base64.RawURLEncoding.EncodeToString

const (
	flagUP = 0x01 // user present
	flagUV = 0x04 // user verified (PIN, biometrics)
	flagAT = 0x40 // attested credential data included
)

// fakeKey is a software authenticator with one passkey.
type fakeKey struct {
	key    *ecdsa.PrivateKey
	id     []byte
	handle string // base64url
	count  uint32
	flags  byte
	origin string // what the browser reports
	rpID   string
}

func newFakeKey(origin, rpID string) *fakeKey {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := make([]byte, 16)
	rand.Read(id)
	return &fakeKey{key: k, id: id, flags: flagUP | flagUV, origin: origin, rpID: rpID}
}

func (k *fakeKey) clientData(typ, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": k.origin, "crossOrigin": false})
	return b
}

func (k *fakeKey) authData(flags byte) []byte {
	h := sha256.Sum256([]byte(k.rpID))
	return binary.BigEndian.AppendUint32(append(h[:], flags), k.count)
}

// create answers navigator.credentials.create().
func (k *fakeKey) create(t *testing.T, challenge string) map[string]any {
	t.Helper()
	pub, err := k.key.PublicKey.Bytes() // 4 | x | y
	if err != nil {
		t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pub[1:33], -3: pub[33:]})
	if err != nil {
		t.Fatal(err)
	}
	ad := append(k.authData(k.flags|flagAT), make([]byte, 16)...)
	ad = binary.BigEndian.AppendUint16(ad, uint16(len(k.id)))
	ad = append(append(ad, k.id...), cose...)
	obj, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": ad})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"id": b64u(k.id), "rawId": b64u(k.id), "type": "public-key", "clientExtensionResults": map[string]any{},
		"response": map[string]any{"clientDataJSON": b64u(k.clientData("webauthn.create", challenge)), "attestationObject": b64u(obj), "transports": []string{"internal"}}}
}

// get answers navigator.credentials.get().
func (k *fakeKey) get(challenge string) map[string]any {
	ad, cd := k.authData(k.flags), k.clientData("webauthn.get", challenge)
	ch := sha256.Sum256(cd)
	sum := sha256.Sum256(append(bytes.Clone(ad), ch[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, k.key, sum[:])
	return map[string]any{"id": b64u(k.id), "rawId": b64u(k.id), "type": "public-key", "clientExtensionResults": map[string]any{},
		"response": map[string]any{"clientDataJSON": b64u(cd), "authenticatorData": b64u(ad), "signature": b64u(sig), "userHandle": k.handle}}
}

// at lets the client speak from the page of the app, as a browser does.
func (c *client) at(origin string) *client { d := *c; d.origin, d.url = origin, origin; return &d }

func (c *client) register(name, password string) *fakeKey {
	c.Helper()
	o := c.do("POST", "/api/account/passkeys/begin", object{"name": name, "password": password}, 200)
	opt := o["options"].(map[string]any)
	k := newFakeKey(c.origin, "localhost")
	k.handle = opt["user"].(map[string]any)["id"].(string)
	c.do("POST", "/api/account/passkeys", object{"id": o["id"], "credential": k.create(c.T, opt["challenge"].(string))}, 200)
	return k
}

func (c *client) passkey(k *fakeKey, want int) map[string]any {
	c.Helper()
	o := c.do("POST", "/api/login/passkey/begin", nil, 200)
	k.count++
	answer := object{"id": o["id"], "credential": k.get(o["options"].(map[string]any)["challenge"].(string))}
	c.do("POST", "/api/login/passkey", answer, want)
	return answer
}

func fresh(t *testing.T, like *client) *client {
	jar, _ := cookiejar.New(nil)
	return &client{T: t, url: like.url, origin: like.origin, http: &http.Client{Jar: jar}, st: like.st}
}

func TestPasskeys(t *testing.T) {
	admin, _ := newServer(t)
	page := strings.Replace(admin.url, "127.0.0.1", "localhost", 1)
	out := fresh(t, admin).at(page)
	out.do("POST", "/api/login", object{"login": "admin", "password": "password-1"}, 200)
	out.do("POST", "/api/account/passkeys/begin", object{"name": "Mac", "password": "wrong"}, 422)
	k := out.register("Mac", "password-1")

	// "only passkeys" needs one that has proven to work
	only := func(c *client, on bool, want int) {
		t.Helper()
		c.do("PUT", "/api/account/passkey-only", object{"on": on, "password": "password-1"}, want)
	}
	only(out, true, 409)
	b := fresh(t, out)
	if s := b.do("GET", "/api/session", nil, 200); s["passkeys"] != true {
		t.Error("the sign-in page has to offer passkeys")
	}
	used := b.passkey(k, 200)
	if s := b.do("GET", "/api/session", nil, 200); s["user"].(map[string]any)["login"] != "admin" {
		t.Error("signed in as somebody else")
	}
	only(b, true, 200)
	fresh(t, out).do("POST", "/api/login", object{"login": "admin", "password": "password-1"}, 403)
	b.do("DELETE", "/api/account/passkeys/1", nil, 409) // the last one, and the password does not do

	// what must not work
	fresh(t, out).do("POST", "/api/login/passkey", used, 401) // the same answer again
	evil := *k
	evil.origin = "https://evil.example"
	fresh(t, out).passkey(&evil, 401)
	weak := *k
	weak.flags = flagUP // without PIN or finger
	fresh(t, out).passkey(&weak, 401)
	other := newFakeKey(page, "localhost")
	other.id, other.handle = k.id, k.handle // knows the id, but not the key
	fresh(t, out).passkey(other, 401)

	// a copied key shows by its counter
	k.count = 50
	fresh(t, out).passkey(k, 200)
	k.count = 10
	fresh(t, out).passkey(k, 401)
}

func TestLostPasskeys(t *testing.T) {
	admin, tech := newServer(t)
	ctx := context.Background()
	u, _ := admin.st.UserByLogin(ctx, "tech")
	u.PasskeyOnly = true
	if err := admin.st.UpdateUser(ctx, *u, ""); err != nil {
		t.Fatal(err)
	}
	login := func(password string, want int) {
		t.Helper()
		fresh(t, admin).do("POST", "/api/login", object{"login": "tech", "password": password}, want)
	}
	login("password-1", 403)
	admin.do("PUT", "/api/users/2", object{"login": "tech", "name": "Technik", "role": "technician", "active": true}, 200)
	login("password-1", 403) // a change of the name does not open the door
	admin.do("PUT", "/api/users/2", object{"login": "tech", "name": "Technik", "role": "technician", "active": true, "password": "password-22"}, 200)
	login("password-22", 200)
	password, err := ResetLogin(ctx, admin.st, "tech")
	if err != nil {
		t.Fatal(err)
	}
	login("password-22", 401)
	login(password, 200)
	tech.do("GET", "/api/tickets", nil, 401)
}

func (c *client) alert(token string, want int, body object) string {
	c.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", c.url+"/api/alerts", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != want {
		c.Fatalf("alert: %d, want %d: %v", res.StatusCode, want, out)
	}
	id, _ := out["ticket"].(string)
	return id
}

func TestAlerts(t *testing.T) {
	admin, tech := newServer(t)
	customer := tech.id("POST", "/api/customers", object{"name": "Muster GmbH", "phone": "030 5550110"})
	path := fmt.Sprintf("/api/customers/%d", customer)
	tech.do("POST", path+"/alert-token", nil, 403)
	token := admin.do("POST", path+"/alert-token", nil, 200)["token"].(string)
	down := object{"source": "pk95monitoring", "severity": "critical", "status": "error", "title": "Kritisch: srv-01 – Festplatte", "body": "96 % belegt",
		"details": object{"link": "/devices/3/checks/disk", "facts": []object{{"label": "Gerät", "value": "srv-01"}}}}
	admin.alert("", 401, down)
	admin.alert("pk95t_wrong", 401, down)
	if id := admin.alert(token, 200, down); id != "T-1001" {
		t.Fatalf("ticket %q", id)
	}
	if id := admin.alert(token, 200, down); id != "T-1001" {
		t.Errorf("the same problem again is the same ticket, got %q", id)
	}
	d := tech.do("GET", "/api/tickets/1", nil, 200)
	if d["customer"] != "Muster GmbH" || d["priority"] != "urgent" || d["source"] != "alert" || !strings.Contains(d["description"].(string), "- Gerät: srv-01") || len(d["events"].([]any)) != 1 {
		t.Errorf("ticket: %v", d)
	}
	over := object{"severity": "info", "status": "ok", "title": "Wieder OK: srv-01 – Festplatte", "details": object{"link": "/devices/3/checks/disk"}}
	admin.alert(token, 200, over)
	if d = tech.do("GET", "/api/tickets/1", nil, 200); d["status"] != "new" || len(d["events"].([]any)) != 2 {
		t.Error("the end is noted, but somebody still has to look at the ticket")
	}
	if id := admin.alert(token, 200, over); id != "" { // reports and the like are no problems
		t.Errorf("an end without a beginning makes no ticket, got %q", id)
	}
	if id := admin.alert(token, 200, down); id != "T-1002" {
		t.Errorf("a new problem after the end is a new ticket, got %q", id)
	}
	admin.alert(token, 400, object{"text": "ntfy"})
	admin.do("DELETE", path+"/alert-token", nil, 200)
	admin.alert(token, 401, down)
}

func TestTimer(t *testing.T) {
	admin, tech := newServer(t)
	path := fmt.Sprintf("/api/tickets/%d", tech.id("POST", "/api/tickets", object{"title": "x"}))
	tech.do("POST", path+"/timer", object{}, 200)
	tech.do("POST", path+"/timer", object{}, 409)
	if v := tech.do("GET", "/api/timer", nil, 200)["timer"].(map[string]any); v["number"] != "T-1001" || v["started"].(float64) < float64(time.Now().Unix()-5) {
		t.Errorf("timer: %v", v)
	}
	if admin.do("GET", "/api/timer", nil, 200)["timer"] != nil {
		t.Error("everybody has their own stopwatch")
	}
	tech.do("DELETE", "/api/timer", nil, 200)
	if tech.do("GET", "/api/timer", nil, 200)["timer"] != nil {
		t.Error("it still runs")
	}
}

func TestSimilarAndSenders(t *testing.T) {
	_, tech := newServer(t)
	for _, title := range []string{"Outlook startet nicht mehr nach Update", "Drucker im Lager zeigt Papierstau", "Neues Notebook einrichten"} {
		id := tech.id("POST", "/api/tickets", object{"title": title, "description": "Hallo, bitte um Hilfe"})
		tech.do("PUT", fmt.Sprintf("/api/tickets/%d", id), object{"title": title, "status": "done", "priority": "normal"}, 200)
	}
	id := tech.id("POST", "/api/tickets", object{"title": "Outlook geht nach dem Update nicht auf", "description": "Hallo, bitte um Hilfe"})
	res, err := tech.http.Get(fmt.Sprintf("%s/api/tickets/%d/similar", tech.url, id))
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := io.ReadAll(res.Body); !strings.Contains(string(raw), "Outlook startet") || strings.Contains(string(raw), "Drucker") || strings.Contains(string(raw), "Notebook") {
		t.Errorf("similar: %s", raw)
	}

	path := fmt.Sprintf("/api/customers/%d", tech.id("POST", "/api/customers", object{"name": "Muster", "mail_match": "muster.example"}))
	tech.do("POST", path+"/senders", object{"sender": "chef@example.org"}, 200)
	tech.do("POST", path+"/senders", object{"sender": "muster.example"}, 200)
	tech.do("POST", path+"/senders", object{"sender": "kein domain"}, 422)
	if v := tech.do("GET", path, nil, 200); v["mail_match"] != "muster.example, chef@example.org" || v["name"] != "Muster" {
		t.Errorf("customer: %v", v)
	}
}

func TestReplyWithFiles(t *testing.T) {
	admin, tech := newServer(t)
	smtp := newSMTP(t)
	admin.do("PUT", "/api/settings", object{"smtp_on": true, "smtp_host": "127.0.0.1", "smtp_port": smtp.port, "smtp_security": "none", "smtp_user": "s", "smtp_password": "p", "smtp_from": "support@example.com"}, 200)
	path := fmt.Sprintf("/api/tickets/%d", tech.id("POST", "/api/tickets", object{"title": "x"}))
	send := func(size, want int) {
		t.Helper()
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for k, v := range map[string]string{"to": "erika@muster.example", "subject": "Anleitung", "text": "Schöne Grüße"} {
			_ = w.WriteField(k, v)
		}
		p, _ := w.CreateFormFile("files", "../Anleitung für Sie.txt")
		_, _ = p.Write(bytes.Repeat([]byte("ä"), size/2))
		w.Close()
		req, _ := http.NewRequest("POST", tech.url+path+"/reply", &b)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("X-PK95", "1")
		res, err := tech.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if raw, _ := io.ReadAll(res.Body); res.StatusCode != want {
			t.Fatalf("%d, want %d: %s", res.StatusCode, want, raw)
		}
	}
	send(21<<20, 413)
	send(3000, 200)
	if len(smtp.mails) != 1 {
		t.Fatalf("mails: %d", len(smtp.mails))
	}
	m, files := inbox.Parse([]byte(smtp.mails[0]), time.Now())
	if m.Text != "Schöne Grüße" || len(files) != 1 || files[0].Name != "Anleitung für Sie.txt" || len(files[0].Data) != 3000 {
		t.Errorf("mail: %q, files %d", m.Text, len(files))
	}
	d := tech.do("GET", path, nil, 200)
	if len(d["files"].([]any)) != 1 || !strings.Contains(fmt.Sprint(d["events"]), "Anhang: Anleitung für Sie.txt") {
		t.Errorf("ticket: %v", d["events"])
	}
}

func TestPolish(t *testing.T) {
	admin, tech := newServer(t)
	status, text, asked := 200, "Druckertreiber neu installiert.", ""
	url := aiServer(t, &status, &text, &asked)
	admin.do("PUT", "/api/settings", object{"ai_on": true, "ai_url": url, "ai_token": "x"}, 200)
	path := fmt.Sprintf("/api/tickets/%d/polish", tech.id("POST", "/api/tickets", object{"title": "Drucker", "description": "geheim"}))
	tech.do("POST", path, object{"text": " "}, 422)
	if r := tech.do("POST", path, object{"text": "treiber neu"}, 200); r["text"] != text || !strings.Contains(asked, "treiber neu") || strings.Contains(asked, "geheim") {
		t.Errorf("%v: %s", r, asked)
	}
	calls, _ := admin.st.AICalls(context.Background(), store.AIFilter{To: 1 << 40}, 5)
	if len(calls) != 1 || calls[0].Task != store.AIPolish || calls[0].TicketID != 1 {
		t.Errorf("log: %+v", calls)
	}
}
