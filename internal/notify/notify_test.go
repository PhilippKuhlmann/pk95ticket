package notify

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pk95ticket/internal/store"
)

type phone struct {
	status int
	got    []string
	heads  []http.Header
}

func (p *phone) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	p.got, p.heads = append(p.got, r.URL.Path+" "+string(raw)), append(p.heads, r.Header)
	w.WriteHeader(p.status)
}

func TestDeliver(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ntfy, telegram := &phone{status: 200}, &phone{status: 200}
	a, b := httptest.NewServer(ntfy), httptest.NewServer(telegram)
	defer a.Close()
	defer b.Close()
	saved, savedWaits := telegramAPI, waits
	telegramAPI, waits = b.URL, []time.Duration{0, 0, 0}
	defer func() { telegramAPI, waits = saved, savedWaits }()

	mail := func(id, title string, ticket int64) {
		raw := []byte("From: erika@muster.example\r\nSubject: " + title + "\r\nMessage-ID: <" + id + ">\r\n\r\nText")
		_, err := st.AddMail(ctx, store.Mail{MessageID: id, FromEmail: "erika@muster.example", Subject: title}, raw, store.Cursor{})
		ok(err)
		list, err := st.Mails(ctx, store.MailPending, 1)
		ok(err)
		_, err = st.MailToTicket(ctx, &list[0], store.Ticket{ID: ticket, Title: title, Status: "new", Priority: "urgent", Source: "mail"}, nil, nil, "")
		ok(err)
	}
	set, err := st.Settings(ctx)
	ok(err)
	mail("1", "Vorher", 0)
	ok(Deliver(ctx, st)) // no channel: the notice goes, it must not come later

	set.NtfyOn, set.NtfyURL, set.TelegramOn, set.TelegramChat, set.PublicURL = true, a.URL+"/tickets", true, "42", "https://ticket.example.com"
	ok(st.SaveSettings(ctx, set))
	ok(st.SetSecret(ctx, store.TelegramToken, "123:abc"))
	ok(st.SetSecret(ctx, store.NtfyToken, "tk"))
	deliver := func() { t.Helper(); ok(Deliver(ctx, st)); ok(Deliver(ctx, st)) } // split, then sent
	mail("2", "Server der Kanzlei steht", 0)
	deliver()
	deliver()
	if len(ntfy.got) != 1 || len(telegram.got) != 1 {
		t.Fatalf("each channel once: %v %v", ntfy.got, telegram.got)
	}
	title, _ := new(mime.WordDecoder).DecodeHeader(ntfy.heads[0].Get("Title"))
	if title != "Neues Ticket T-1002, dringend" || ntfy.heads[0].Get("Authorization") != "Bearer tk" || ntfy.heads[0].Get("Click") != "https://ticket.example.com/tickets/2" || ntfy.heads[0].Get("Priority") != "5" {
		t.Errorf("ntfy: %q %v", title, ntfy.heads[0])
	}
	if !strings.HasPrefix(telegram.got[0], "/bot123:abc/sendMessage") || !strings.Contains(telegram.got[0], `"chat_id":"42"`) {
		t.Errorf("telegram: %s", telegram.got[0])
	}
	if strings.Contains(ntfy.got[0]+telegram.got[0], "Kanzlei") {
		t.Error("title and customer only go along if that is switched on")
	}

	set.NotifyDetails, set.NotifyNew = true, false
	ok(st.SaveSettings(ctx, set))
	mail("3", "Nicht gemeldet", 0)
	mail("4", "Es geht wieder", 2)
	deliver()
	if len(ntfy.got) != 2 || !strings.Contains(ntfy.got[1], "Server") && !strings.Contains(ntfy.got[1], "Es geht") {
		t.Errorf("only the answer, with details: %v", ntfy.got)
	}

	// one channel down: the other gets it once, the broken one is tried again and then given up
	ntfy.status = 500
	mail("5", "Noch etwas", 2)
	for range 8 {
		ok(Deliver(ctx, st))
	}
	if len(telegram.got) != 3 || len(ntfy.got) != 2+4 {
		t.Errorf("telegram %d, ntfy %d", len(telegram.got), len(ntfy.got))
	}
}

func TestErrorsKeepTheToken(t *testing.T) {
	saved := telegramAPI
	telegramAPI = "http://127.0.0.1:1"
	defer func() { telegramAPI = saved }()
	err := Send(context.Background(), Telegram, Config{TelegramToken: "123:geheim", TelegramChat: "1"}, Message{Title: "x"})
	if err == nil || strings.Contains(err.Error(), "geheim") {
		t.Errorf("error: %v", err)
	}
}

func TestValidURL(t *testing.T) {
	for raw, want := range map[string]bool{"https://ntfy.example.com/tickets": true, "http://192.168.1.5/tickets": true, "http://ntfy.example.com/tickets": false,
		"https://ntfy.example.com": false, "https://u:p@ntfy.example.com/x": false, "file:///etc/passwd": false, "": false} {
		if got := ValidURL(raw); got != want {
			t.Errorf("ValidURL(%q) = %v", raw, got)
		}
	}
}

// Names of colleagues leave the house only if details may.
func TestMention(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.AddTicket(ctx, store.Ticket{Title: "Geheim", Status: store.StatusOpen, Priority: "urgent"}, "Max")
	if err != nil {
		t.Fatal(err)
	}
	for _, details := range []bool{false, true} {
		m, err := compose(ctx, st, store.Settings{NotifyDetails: details}, store.Notice{Kind: store.NoticeMention, TicketID: id, Text: "Anna Berg"})
		if err != nil || strings.Contains(m.Title+m.Text, "Anna") != details || strings.Contains(m.Title+m.Text, "Geheim") != details || !strings.Contains(m.Title, "T-1001") {
			t.Errorf("details %v: %+v, %v", details, m, err)
		}
	}
}
