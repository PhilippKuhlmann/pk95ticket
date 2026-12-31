package inbox

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pk95ticket/internal/graph/graphtest"
	"pk95ticket/internal/store"
)

func letter(name string) string {
	return "From: Erika Muster <erika@muster.example>\r\nSubject: " + name + "\r\nMessage-ID: <" + strings.ReplaceAll(name, " ", "-") + "@muster.example>\r\n\r\nEs geht um " + name + ".\r\n"
}

// atMicrosoft moves the mailbox of a world to Microsoft, without the AI.
func atMicrosoft(t *testing.T, change func(*store.Settings)) (*world, *graphtest.Server) {
	x := newWorld(t)
	s, c := graphtest.Start(t)
	x.w.Graph = c
	set, err := x.st.Settings(x.ctx)
	x.ok(err)
	set.AIOn, set.MailVia, set.GraphTenant, set.GraphClient, set.MailBox = false, store.ViaGraph, graphtest.Tenant, graphtest.App, graphtest.Mailbox
	change(&set)
	x.ok(x.st.SaveSettings(x.ctx, set))
	x.ok(x.st.SetSecret(x.ctx, store.GraphSecret, graphtest.Secret))
	return x, s
}

// titles are those of all tickets, oldest first.
func (x *world) titles() string {
	x.Helper()
	var out []string
	for _, t := range x.tickets() {
		out = append([]string{t.Title}, out...)
	}
	return strings.Join(out, ",")
}

func (x *world) has(want ...string) {
	x.Helper()
	got := "," + x.titles() + ","
	if n := len(x.tickets()); n != len(want) {
		x.Fatalf("%d tickets: %s", n, got)
	}
	for _, w := range want {
		if !strings.Contains(got, ","+w+",") {
			x.Fatalf("%s is missing in %s", w, got)
		}
	}
}

func TestMailsOfMicrosoftBecomeTickets(t *testing.T) {
	x, s := atMicrosoft(t, func(*store.Settings) {})
	old, now := time.Now().AddDate(-1, 0, 0), time.Now()
	for i := range 5 {
		s.Put("F1", fmt.Sprint("alt", i), old, letter(fmt.Sprint("alt", i)))
	}
	x.run()
	if x.has(); s.Loaded != 0 {
		t.Fatal("old mails were loaded:", s.Loaded)
	}
	s.Put("F1", "neu1", now, letter("neu1"))
	s.Put("F1", "neu2", now, letter("neu2"))
	s.Put("F2", "anders", now, letter("anders")) // another folder
	x.run()
	x.run()
	if x.has("neu1", "neu2"); s.Loaded != 2 {
		t.Fatal(s.Loaded)
	}
	if v := x.tickets()[0]; v.CustomerID != x.must || v.Email != "erika@muster.example" {
		t.Errorf("%+v", v)
	}
	// somebody moves an old mail into the folder: that is what they mean by it
	s.Put("F1", "geschoben", old, letter("geschoben"))
	x.run()
	x.has("neu1", "neu2", "geschoben")
	// Microsoft forgets how far we were: what came since comes, nothing twice
	s.Lock()
	s.Stale = true
	s.Unlock()
	s.Put("F1", "danach", time.Now(), letter("danach"))
	x.run()
	x.has("neu1", "neu2", "geschoben", "danach")
	s.Expire() // the short token, before its time
	x.run()
}

func TestAnAnswerAtMicrosoftGoesToItsTicket(t *testing.T) {
	x, s := atMicrosoft(t, func(set *store.Settings) { set.MailFolder = "Posteingang/Rechnungen" })
	x.run()
	s.Put("F2", "a", time.Now(), letter("Drucker"))
	x.run()
	s.Put("F2", "b", time.Now(), strings.Replace(letter("Re: Drucker"), "\r\n\r\n", "\r\nIn-Reply-To: <Drucker@muster.example>\r\n\r\n", 1))
	x.run()
	x.has("Drucker")
}

func TestManyMailsAtMicrosoft(t *testing.T) {
	x, s := atMicrosoft(t, func(*store.Settings) {})
	x.run()
	for i := range maxPerFetch + 5 {
		s.Put("F1", fmt.Sprint("m", i), time.Now(), letter(fmt.Sprint("m", i)))
	}
	x.ok(x.w.Fetch(x.ctx))
	if s.Loaded != maxPerFetch {
		t.Fatal(s.Loaded)
	}
	x.ok(x.w.Fetch(x.ctx)) // goes on in the middle of a page
	x.ok(x.w.Fetch(x.ctx))
	if s.Loaded != maxPerFetch+5 {
		t.Fatal(s.Loaded)
	}
}

func TestProblemsAtMicrosoftAreTold(t *testing.T) {
	x, s := atMicrosoft(t, func(*store.Settings) {})
	x.run()
	told := func(want string) {
		t.Helper()
		err := x.w.Fetch(x.ctx)
		if c, _ := x.st.Cursor(x.ctx); err == nil || !strings.Contains(c.Error, want) {
			t.Error(err, c.Error)
		}
	}
	s.Lock()
	s.Denied = true
	s.Unlock()
	s.Put("F1", "neu", time.Now(), letter("neu"))
	told("Berechtigung")
	s.Lock()
	s.Denied = false
	s.Unlock()
	x.run() // nothing is lost
	x.has("neu")
	if c, _ := x.st.Cursor(x.ctx); c.Error != "" || c.Failed != 0 {
		t.Errorf("%+v", c)
	}
	// a link to somewhere else does not get the token
	thief := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { t.Error("the token went to", q.Host) }))
	defer thief.Close()
	s.Lock()
	s.Next = thief.URL + "/v1.0/x"
	s.Unlock()
	told("fremde Adresse")
	s.Lock()
	s.Next = ""
	s.Unlock()
	x.ok(x.st.SetSecret(x.ctx, store.GraphSecret, "wrong"))
	told("Clientschlüssel stimmt nicht")
}

func TestAPersonsMailboxAtMicrosoft(t *testing.T) {
	x, s := atMicrosoft(t, func(set *store.Settings) { set.GraphSignIn, set.GraphAccount = store.GraphPerson, "ich@example.com" })
	x.ok(x.st.SetSecret(x.ctx, store.GraphToken, "long-1"))
	x.run()
	s.Put("F1", "neu", time.Now(), letter("neu"))
	x.w.Graph.Forget() // an hour later: with the long token Microsoft gave us last
	x.run()
	x.has("neu")
	if long, _ := x.st.Secret(x.ctx, store.GraphToken); long != "long-1++" {
		t.Error(long)
	}
}

func TestAHugeMailAtMicrosoftComesWithoutItsContent(t *testing.T) {
	x, s := atMicrosoft(t, func(*store.Settings) {})
	x.run()
	s.Put("F1", "riesig", time.Now(), letter("riesig")+strings.Repeat("x", maxMail))
	x.run()
	x.has("riesig")
	if v := x.tickets()[0]; !strings.Contains(v.Description, "zu groß") || len(v.Description) > 1000 {
		t.Error(len(v.Description))
	}
}
