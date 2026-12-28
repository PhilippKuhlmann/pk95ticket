package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/crypto/bcrypt"

	"pk95ticket/internal/assist"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/store"
)

type client struct {
	*testing.T
	url  string
	http *http.Client
	st   *store.Store
}

func newServer(t *testing.T) (*client, *client) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := bcrypt.GenerateFromPassword([]byte("password-1"), bcrypt.MinCost)
	for _, u := range []store.User{{Login: "admin", Name: "Chef", Role: store.Admin}, {Login: "tech", Name: "Technik", Role: store.Technician}} {
		u.Active, u.Password = true, string(hash)
		if _, err := st.AddUser(context.Background(), u); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(Config{Version: "test", Store: st, Inbox: &inbox.Worker{Store: st}, AI: &assist.Service{Store: st}, DataDir: dir, Web: fstest.MapFS{"index.html": {Data: []byte("app")}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	login := func(name string) *client {
		jar, _ := cookiejar.New(nil)
		c := &client{t, srv.URL, &http.Client{Jar: jar}, st}
		c.do("POST", "/api/login", object{"login": name, "password": "password-1"}, 200)
		return c
	}
	return login("admin"), login("tech")
}

// do sends a request, checks the status and returns the answer.
func (c *client) do(method, path string, body any, want int) map[string]any {
	c.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.url+path, bytes.NewReader(raw))
	req.Header.Set("X-PK95", "1")
	res, err := c.http.Do(req)
	if err != nil {
		c.Fatal(err)
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		c.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, want, answer)
	}
	var out map[string]any
	_ = json.Unmarshal(answer, &out)
	return out
}

func (c *client) id(method, path string, body any) int64 {
	c.Helper()
	return int64(c.do(method, path, body, 200)["id"].(float64))
}

func signature() string {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, 4, 4)))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// The whole way of an order: customer, ticket, times, material, signature, bill.
func TestOrder(t *testing.T) {
	admin, tech := newServer(t)
	customer := tech.id("POST", "/api/customers", object{"name": "Muster GmbH", "interval": 0, "mail_match": "muster.example; chef@example.org"})
	remote := admin.id("POST", "/api/services", object{"name": "Fernwartung", "unit": "hour", "price": 9000})
	trip := admin.id("POST", "/api/services", object{"name": "Anfahrt", "unit": "flat", "price": 3500})
	cable := tech.id("POST", "/api/materials", object{"number": "K1", "name": "Kabel", "unit": "m", "price": 119})
	ticket := tech.id("POST", "/api/tickets", object{"title": "Drucker", "customer_id": customer})
	path := fmt.Sprintf("/api/tickets/%d", ticket)

	// the service comes along with the first time
	tech.do("POST", path+"/times", object{"service_id": remote, "day": "2026-12-01", "start": "09:00", "end": "09:07", "billable": true}, 200)
	d := tech.do("GET", path, nil, 200)
	position := d["positions"].([]any)[0].(map[string]any)["id"]
	if d["status"] != "open" {
		t.Errorf("the first time starts the ticket, status %v", d["status"])
	}
	tech.do("POST", path+"/times", object{"position_id": position, "day": "2026-12-01", "start": "23:55", "end": "00:05", "billable": true}, 200)
	tech.do("POST", path+"/positions", object{"service_id": trip, "price": 3500, "quantity": 1000, "billable": true}, 200)
	tech.do("POST", path+"/materials", object{"material_id": cable, "price": 119, "quantity": 2500, "billable": true}, 200)
	tech.do("POST", path+"/times", object{"position_id": position, "day": "2026-12-01", "start": "08:00", "end": "08:00"}, 422)
	tech.do("POST", path+"/times", object{"service_id": trip, "day": "2026-12-01", "start": "08:00", "end": "09:00"}, 422)

	net := func() float64 { return tech.do("GET", path, nil, 200)["bill"].(map[string]any)["net"].(float64) }
	const rest = 3500 + 298
	if got := net(); got != 30*150+rest { // 7 and 10 minutes, each on its own in 15
		t.Errorf("net %v", got)
	}
	admin.do("PUT", "/api/settings", object{"interval": 5, "grouping": "day"}, 200)
	if got := net(); got != 20*150+rest { // 17 together in 5
		t.Errorf("net after new general rules %v", got)
	}
	tech.do("PUT", fmt.Sprintf("/api/customers/%d", customer), object{"name": "Muster GmbH", "interval": 60}, 200)
	if got := net(); got != 60*150+rest { // the customer's own interval wins
		t.Errorf("net with the customer's interval %v", got)
	}

	if r := tech.do("GET", path+"/report", nil, 200); r["bill"].(map[string]any)["net"].(float64) != 0 || r["prices"] != false {
		t.Error("a report without prices must not contain any")
	}
	tech.do("POST", path+"/reports", object{"signer": "Erika", "signature": "data:image/png;base64,AAAA"}, 422)
	report := tech.id("POST", path+"/reports", object{"signer": "Erika", "signature": signature()})

	tech.do("PUT", path, object{"title": "Drucker", "customer_id": customer, "status": "done", "priority": "normal"}, 200)
	tech.do("POST", "/api/billing", object{"ids": []int64{ticket}}, 403)
	admin.do("POST", "/api/billing", object{"ids": []int64{ticket}}, 200)
	admin.do("POST", "/api/billing", object{"ids": []int64{ticket}}, 409)

	// from now on nothing changes: neither the ticket nor its amounts, nor the signed report
	tech.do("POST", path+"/times", object{"position_id": position, "day": "2026-12-01", "start": "10:00", "end": "11:00"}, 409)
	tech.do("PUT", path, object{"title": "Anders", "status": "open", "priority": "normal"}, 409)
	admin.do("DELETE", path, nil, 409)
	admin.do("PUT", "/api/settings", object{"interval": 1, "vat": 0}, 200)
	tech.do("PUT", fmt.Sprintf("/api/customers/%d", customer), object{"name": "Muster AG"}, 200)
	if got := net(); got != 60*150+rest {
		t.Errorf("a billed ticket keeps its amount, got %v", got)
	}
	if r := tech.do("GET", fmt.Sprintf("/api/reports/%d", report), nil, 200); r["data"].(map[string]any)["customer"].(map[string]any)["name"] != "Muster GmbH" {
		t.Error("the signed report changed")
	}

	res, err := admin.http.Get(admin.url + "/api/billing.csv?state=billed")
	if err != nil {
		t.Fatal(err)
	}
	csv, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(csv), "Fernwartung;1,0000;Std.;90,00;90,00;19,00") || !strings.Contains(string(csv), "K1;Kabel;2,500;m;1,19;2,98;19,00") {
		t.Errorf("csv: %s", csv)
	}
	admin.do("DELETE", fmt.Sprintf("/api/billing/%d", ticket), nil, 200)
	tech.do("PUT", path, object{"title": "Anders", "status": "open", "priority": "normal"}, 200)
}

func TestAccess(t *testing.T) {
	admin, tech := newServer(t)
	for _, p := range []string{"/api/settings", "/api/billing", "/api/billing.csv"} {
		tech.do("GET", p, nil, 403)
	}
	tech.do("POST", "/api/users", object{"login": "x", "name": "x", "role": "admin", "password": "password-12"}, 403)
	tech.do("POST", "/api/services", object{"name": "x", "unit": "hour"}, 403)

	service := admin.id("POST", "/api/services", object{"name": "Arbeit", "unit": "hour", "price": 1})
	ticket := admin.id("POST", "/api/tickets", object{"title": "x"})
	entry := admin.id("POST", fmt.Sprintf("/api/tickets/%d/times", ticket), object{"service_id": service, "day": "2026-12-01", "start": "08:00", "end": "09:00"})
	tech.do("DELETE", fmt.Sprintf("/api/times/%d", entry), nil, 403)
	tech.do("DELETE", fmt.Sprintf("/api/tickets/%d", ticket), nil, 403)

	out := &client{t, admin.url, &http.Client{}, nil}
	for _, p := range []string{"/api/tickets", "/api/customers", "/api/users", "/api/files/1", "/api/mails", "/api/reports/1"} {
		out.do("GET", p, nil, 401)
	}
	req, _ := http.NewRequest("POST", admin.url+"/api/tickets", strings.NewReader(`{"title":"x"}`))
	if res, err := admin.http.Do(req); err != nil || res.StatusCode != 403 {
		t.Error("a request without the header has to be refused")
	}

	// locking ends the session at once, and the last administrator stays
	admin.do("PUT", "/api/users/2", object{"login": "tech", "name": "Technik", "role": "technician", "active": false}, 200)
	tech.do("GET", "/api/tickets", nil, 401)
	admin.do("PUT", "/api/users/1", object{"login": "admin", "name": "Chef", "role": "technician", "active": true}, 409)
}

func TestSetup(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s, err := New(Config{Store: st, Inbox: &inbox.Worker{Store: st}, AI: &assist.Service{Store: st}, DataDir: dir, Web: fstest.MapFS{"index.html": {Data: []byte("app")}}})
	if err != nil {
		t.Fatal(err)
	}
	code, err := s.PrepareSetup(0)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "setup-code")
	if raw, _ := os.ReadFile(file); string(raw) != code+"\n" {
		t.Errorf("the file has to end with a line break: %q", raw)
	}
	if again, _ := s.PrepareSetup(0); again != code {
		t.Errorf("a restart keeps the code, got %q", again)
	}
	// a file of 0.1.0 has no line break and stays valid
	if err := os.WriteFile(file, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.PrepareSetup(0); again != code {
		t.Errorf("an old file keeps its code, got %q", again)
	}

	srv := httptest.NewServer(s)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &client{t, srv.URL, &http.Client{Jar: jar}, st}
	in := object{"code": code + "x", "name": "Chef", "login": "chef", "password": "password-1"}
	c.do("POST", "/api/setup", in, 422)
	in["code"] = " " + code + "\n"
	c.do("POST", "/api/setup", in, 200)
	c.do("GET", "/api/settings", nil, 200)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("the code is used up after the setup")
	}
	c.do("POST", "/api/setup", in, 422)
}

func TestGuessingIsSlowedDown(t *testing.T) {
	admin, _ := newServer(t)
	out := &client{t, admin.url, &http.Client{}, nil}
	for range 5 {
		out.do("POST", "/api/login", object{"login": "admin", "password": "wrong"}, 401)
	}
	out.do("POST", "/api/login", object{"login": "admin", "password": "password-1"}, 429)
}

func TestSecrets(t *testing.T) {
	admin, _ := newServer(t)
	mail := object{"mail_on": true, "mail_host": "mail.example.com", "mail_user": "support", "mail_password": "geheim-1"}
	admin.do("PUT", "/api/settings", mail, 200)
	raw, _ := json.Marshal(admin.do("GET", "/api/settings", nil, 200))
	if strings.Contains(string(raw), "geheim-1") || !strings.Contains(string(raw), `"mail_password_set":true`) {
		t.Errorf("the password must not come back: %s", raw)
	}
	admin.do("PUT", "/api/settings", object{"mail_folder": "Support"}, 200)
	// a stored password never goes to another server
	admin.do("PUT", "/api/settings", object{"mail_host": "evil.example.net"}, 422)
	admin.do("PUT", "/api/settings", object{"mail_security": "none"}, 422)
	admin.do("PUT", "/api/settings", object{"ai_url": "http://ai.example.com/v1"}, 422)
	if v, _ := admin.st.Secret(context.Background(), store.MailPassword); v != "geheim-1" {
		t.Errorf("stored password %q", v)
	}
}

func (c *client) upload(path, name, content string, want int) map[string]any {
	c.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	p, _ := w.CreateFormFile("file", name)
	_, _ = p.Write([]byte(content))
	w.Close()
	req, _ := http.NewRequest("POST", c.url+path, &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-PK95", "1")
	res, err := c.http.Do(req)
	if err != nil {
		c.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		c.Fatalf("upload: %d %s", res.StatusCode, raw)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func TestImport(t *testing.T) {
	admin, _ := newServer(t)
	// as Excel writes it on Windows
	r := admin.upload("/api/materials/import", "a.csv", "Artikelnummer;Bezeichnung;Einheit;Preis\r\nA1;Ger\xe4t;Stk.;1.234,50 \x80\r\nA2;Kabel;m;0,99\r\n", 200)
	if r["added"] != 2.0 || r["updated"] != 0.0 {
		t.Errorf("import: %v", r)
	}
	if r = admin.upload("/api/materials/import", "a.csv", "number,name,price\nA1,Gerät neu,99.90\n", 200); r["updated"] != 1.0 {
		t.Errorf("second import: %v", r)
	}
	list, _, _ := admin.st.Materials(context.Background(), "gerät", false, 10)
	if len(list) != 1 || list[0].Price != 9990 {
		t.Errorf("articles: %+v", list)
	}
	admin.upload("/api/materials/import", "a.csv", "Bezeichnung;Preis\nGut;1\nSchlecht;viel\n", 422)
	if _, total, _ := admin.st.Materials(context.Background(), "", true, 10); total != 2 {
		t.Errorf("a faulty file must change nothing, now %d articles", total)
	}
}

func TestFilesAreHarmless(t *testing.T) {
	admin, _ := newServer(t)
	ticket := admin.id("POST", "/api/tickets", object{"title": "x"})
	admin.upload(fmt.Sprintf("/api/tickets/%d/files", ticket), "bild.png", "<html><script>alert(1)</script></html>", 200)
	res, err := admin.http.Get(admin.url + "/api/files/1")
	if err != nil {
		t.Fatal(err)
	}
	if h := res.Header; h.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Errorf("headers: %v", h)
	}
}

func TestParsePrice(t *testing.T) {
	for in, want := range map[string]int64{"12": 1200, "12,5": 1250, "12.50": 1250, "1.234,56 €": 123456, "1,234.56": 123456, "1.234": 123400, "0,995": 100, "0": 0} {
		if got, ok := parsePrice(in); !ok || got != want {
			t.Errorf("parsePrice(%q) = %d, %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "-1", "NaN", "Inf", "1e99"} {
		if _, ok := parsePrice(in); ok {
			t.Errorf("parsePrice(%q) should fail", in)
		}
	}
}
