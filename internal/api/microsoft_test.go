package api

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"pk95ticket/internal/graph/graphtest"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/store"
)

// text returns an answer as it came.
func (c *client) text(path string) (int, string) {
	c.Helper()
	res, err := c.http.Get(c.url + path)
	if err != nil {
		c.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func (c *client) soon() { // Microsoft wants five seconds in between
	c.server.microsoftMu.Lock()
	defer c.server.microsoftMu.Unlock()
	if c.server.microsoft != nil {
		c.server.microsoft.next = time.Time{}
	}
}

func TestReplyOverMicrosoft(t *testing.T) {
	admin, tech := newServer(t)
	s, g := graphtest.Start(t)
	admin.server.Inbox.Graph = g
	ctx := context.Background()
	ticket := tech.id("POST", "/api/tickets", object{"title": "Drucker", "email": "erika@muster.example"})
	path := fmt.Sprintf("/api/tickets/%d", ticket)
	mail := object{"to": "erika@muster.example", "cc": "klaus@muster.example", "subject": "Drucker", "text": "Hallo Frau Müller"}

	on := object{"company": "IT-Service", "smtp_on": true, "smtp_via": "graph", "smtp_from": graphtest.Mailbox, "smtp_reply": "tickets@example.com"}
	admin.do("PUT", "/api/settings", on, 422) // nothing is connected yet
	app := object{"graph_tenant": graphtest.Tenant, "graph_client": graphtest.App, "graph_secret": graphtest.Secret}
	admin.do("PUT", "/api/settings", app, 200)
	admin.do("PUT", "/api/settings", object{"mail_on": true, "mail_via": "graph"}, 422) // whose mailbox?
	admin.do("PUT", "/api/settings", object{"mail_on": true, "mail_via": "graph", "mail_box": graphtest.Mailbox}, 200)
	admin.do("POST", "/api/settings/check-mail", object{}, 200)
	admin.do("POST", "/api/settings/check-mail", object{"mail_box": "nobody@example.com"}, 502)
	admin.do("POST", "/api/settings/check-mail", object{"mail_folder": "Gibt es nicht"}, 502)
	admin.do("PUT", "/api/settings", on, 200)
	if _, body := admin.text("/api/settings"); strings.Contains(body, graphtest.Secret) || !strings.Contains(body, `"graph_secret_set":true`) {
		t.Error("the secret is told, or nobody knows that there is one")
	}
	admin.do("POST", "/api/settings/check-microsoft", object{}, 200)
	admin.do("POST", "/api/settings/check-microsoft", object{"graph_secret": "wrong"}, 502)
	admin.do("POST", "/api/settings/check-smtp", object{}, 422) // where to?
	admin.do("POST", "/api/settings/check-smtp", object{"test_to": "du@example.com"}, 200)
	if len(s.Sent) != 1 || s.From[0] != graphtest.Mailbox {
		t.Fatal(s.Sent, s.From)
	}

	tech.do("POST", path+"/reply", mail, 200)
	got, _ := inbox.Parse([]byte(s.Sent[1]), time.Now())
	if got.Subject != "[T-1001] Drucker" || got.FromEmail != graphtest.Mailbox || got.FromName != "IT-Service" || got.Text != "Hallo Frau Müller" {
		t.Errorf("mail: %+v", got)
	}
	for _, want := range []string{"Reply-To: <tickets@example.com>", "Cc: <klaus@muster.example>"} {
		if !strings.Contains(s.Sent[1], want) {
			t.Errorf("%s is missing in %s", want, s.Sent[1])
		}
	}
	// the answer comes back into the ticket, and the next mail names it
	raw := []byte("From: erika@muster.example\r\nSubject: Re: x\r\nMessage-ID: <a@example.org>\r\nIn-Reply-To: <" + got.MessageID + ">\r\n\r\nPasst.\r\n")
	m, _ := inbox.Parse(raw, time.Now())
	if _, err := admin.st.AddMail(ctx, m, raw, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	if err := (&inbox.Worker{Store: admin.st}).Process(ctx); err != nil {
		t.Fatal(err)
	}
	s.Expire() // a short token that is worth nothing any more is replaced
	tech.do("POST", path+"/reply", mail, 200)
	if !strings.Contains(s.Sent[2], "In-Reply-To: <a@example.org>") {
		t.Error(s.Sent[2])
	}

	// what is not sent is not in the history
	events := func() int { return len(tech.do("GET", path, nil, 200)["events"].([]any)) }
	before := events()
	tech.do("POST", path+"/reply", object{"to": "erika@muster.example", "cc": "tickets@example.com", "subject": "x", "text": "x"}, 422) // our own mailbox
	s.Denied = true
	if v := tech.do("POST", path+"/reply", mail, 502); !strings.Contains(v["error"].(string), "Mail.Send") {
		t.Error(v)
	}
	s.Denied = false
	admin.do("PUT", "/api/settings", object{"smtp_from": "nobody@example.com"}, 200)
	if v := tech.do("POST", path+"/reply", mail, 502); !strings.Contains(v["error"].(string), "nobody@example.com") {
		t.Error(v)
	}
	if events() != before || len(s.Sent) != 3 {
		t.Error("a mail that was not sent is in the history")
	}
	admin.do("PUT", "/api/settings", object{"graph_tenant": "22222222-2222-3333-4444-555555555555"}, 422) // it needs its own secret
}

func TestSigningInAtMicrosoft(t *testing.T) {
	admin, _ := newServer(t)
	s, g := graphtest.Start(t)
	admin.server.Inbox.Graph = g
	ctx := context.Background()
	put := func(v object, status int) { t.Helper(); admin.do("PUT", "/api/settings", v, status) }
	put(object{"graph_tenant": "../common", "graph_client": graphtest.App}, 422)
	put(object{"graph_tenant": "common"}, 422) // no app lives there
	put(object{"graph_sign_in": "person", "graph_tenant": graphtest.Tenant, "graph_client": graphtest.App, "graph_account": "somebody@example.com"}, 200)
	if set, _ := admin.st.Settings(ctx); set.GraphAccount != "" {
		t.Fatal("somebody else than the server says who signed in:", set.GraphAccount)
	}
	admin.do("GET", "/api/microsoft/signin", nil, 409)
	if v := admin.do("POST", "/api/microsoft/signin", object{}, 200); v["code"] != "ABCD-EFGH" || strings.Contains(fmt.Sprint(v), "device_code") {
		t.Fatal(v)
	}
	admin.soon()
	if v := admin.do("GET", "/api/microsoft/signin", nil, 200); v["waiting"] != true {
		t.Fatal(v)
	}
	s.Lock()
	s.Typed = true
	s.Unlock()
	admin.soon()
	if v := admin.do("GET", "/api/microsoft/signin", nil, 200); v["account"] != "ich@example.com" {
		t.Fatal(v)
	}
	put(object{"smtp_on": true, "smtp_via": "graph", "mail_on": true, "mail_via": "graph"}, 200)
	if v := admin.do("POST", "/api/settings/check-mail", object{}, 200); v["messages"] != 0.0 {
		t.Error(v)
	}
	admin.do("POST", "/api/settings/check-smtp", object{"test_to": "du@example.com"}, 200)
	if len(s.Sent) != 1 || s.From[0] != "me" || !strings.Contains(s.Sent[0], "<ich@example.com>") {
		t.Error(s.Sent, s.From)
	}
	if _, body := admin.text("/api/settings"); strings.Contains(body, "long-1") {
		t.Error("the long token is told")
	}
	// another app: what was meant for the first one is gone
	put(object{"smtp_on": false, "mail_on": false, "graph_client": "bbbbbbbb-bbbb-cccc-dddd-eeeeeeeeeeee"}, 200)
	if long, _ := admin.st.Secret(ctx, store.GraphToken); long != "" {
		t.Error("kept", long)
	}
}

func TestAnAdministratorHasTheAppMade(t *testing.T) {
	admin, tech := newServer(t)
	s, g := graphtest.Start(t)
	admin.server.Inbox.Graph = g
	ctx := context.Background()
	run := func(limited bool, status int) string { // until it is over
		t.Helper()
		admin.do("POST", "/api/microsoft/setup", object{"read": true, "send": true, "limited": limited}, 200)
		for range 500 {
			admin.soon()
			code, body := admin.text("/api/microsoft/setup")
			if code != 200 || strings.Contains(body, "done") {
				if code != status {
					t.Fatal(code, body)
				}
				return body
			}
			s.Lock()
			s.Typed = true
			s.Unlock()
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatal("it never ends")
		return ""
	}
	admin.do("GET", "/api/microsoft/setup", nil, 409)
	admin.do("POST", "/api/microsoft/setup", object{}, 422) // what for?
	// somebody who may not do it, and something that goes wrong in the middle: nothing is left behind
	s.Admin = false
	if text := run(false, 502); !strings.Contains(text, "globaler Administrator") {
		t.Error(text)
	}
	s.Lock()
	s.Admin, s.NoKey = true, true
	s.Unlock()
	run(false, 502)
	if _, ok := s.Apps[graphtest.Made]; ok || len(s.Rights) != 0 {
		t.Error("left behind:", s.Apps, s.Rights)
	}
	s.Lock()
	s.NoKey, s.Slow = false, 3
	s.Unlock()
	run(false, 200)
	set, _ := admin.st.Settings(ctx)
	if strings.Join(s.Rights, " ") != "role-read role-send" || set.GraphTenant != graphtest.Tenant || set.GraphClient != graphtest.Made || set.GraphObject != "here" || set.GraphLimited || set.GraphExpires != time.Now().UTC().AddDate(2, 0, 0).Format(time.DateOnly) {
		t.Fatal(s.Rights, set.GraphTenant, set.GraphClient, set.GraphObject, set.GraphExpires)
	}
	// and it works at once
	admin.do("PUT", "/api/settings", object{"smtp_on": true, "smtp_via": "graph", "smtp_from": graphtest.Mailbox}, 200)
	admin.do("POST", "/api/settings/check-smtp", object{"test_to": "du@example.com"}, 200)
	// once more: a new secret for the same app, no second one and no right twice
	run(false, 200)
	if secret, _ := admin.st.Secret(ctx, store.GraphSecret); secret != "made-secretmade-secret" || len(s.Rights) != 2 || len(s.Apps) != 2 {
		t.Error(secret, s.Rights, s.Apps)
	}
	// it ends soon: administrators are told
	if v := admin.do("GET", "/api/overview", nil, 200); v["microsoft_ends"] != nil {
		t.Error("told too early")
	}
	set, _ = admin.st.Settings(ctx)
	set.GraphExpires = time.Now().AddDate(0, 0, 20).Format(time.DateOnly)
	_ = admin.st.SaveSettings(ctx, set)
	if v := admin.do("GET", "/api/overview", nil, 200); v["microsoft_ends"] != set.GraphExpires {
		t.Error("nobody is told that it ends")
	}
	if v := tech.do("GET", "/api/overview", nil, 200); v["microsoft_ends"] != nil {
		t.Error("a technician is told")
	}
	// for one address only: the rights are given in Exchange, both together would be for all
	s.Lock()
	s.Rights = nil
	s.Unlock()
	run(true, 200)
	if set, _ := admin.st.Settings(ctx); len(s.Rights) != 0 || !set.GraphLimited {
		t.Error(s.Rights, set.GraphLimited)
	}
}

// What does not fit is said before anything leaves the house.
func TestAttachmentsTooLargeForMicrosoft(t *testing.T) {
	admin, tech := newServer(t)
	s, g := graphtest.Start(t)
	admin.server.Inbox.Graph = g
	admin.do("PUT", "/api/settings", object{"graph_tenant": graphtest.Tenant, "graph_client": graphtest.App, "graph_secret": graphtest.Secret, "smtp_on": true, "smtp_via": "graph", "smtp_from": graphtest.Mailbox}, 200)
	ticket := tech.id("POST", "/api/tickets", object{"title": "Drucker", "email": "erika@muster.example"})
	send := func(size int) (int, string) {
		body := "--x\r\nContent-Disposition: form-data; name=\"to\"\r\n\r\nerika@muster.example\r\n--x\r\nContent-Disposition: form-data; name=\"subject\"\r\n\r\nx\r\n--x\r\nContent-Disposition: form-data; name=\"text\"\r\n\r\nx\r\n--x\r\nContent-Disposition: form-data; name=\"files\"; filename=\"a.bin\"\r\n\r\n" + strings.Repeat("a", size) + "\r\n--x--\r\n"
		req, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/tickets/%d/reply", tech.url, ticket), strings.NewReader(body))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
		req.Header.Set("X-PK95", "1")
		res, err := tech.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}
	if code, body := send(2 << 20); code != 200 || len(s.Sent) != 1 || !strings.Contains(strings.ReplaceAll(s.Sent[0], "\r\n", ""), base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 300)))) {
		t.Error(code, body, len(s.Sent))
	}
	if code, body := send(3 << 20); code != 502 || !strings.Contains(body, "2 MB") || len(s.Sent) != 1 {
		t.Error(code, body, len(s.Sent))
	}
}
