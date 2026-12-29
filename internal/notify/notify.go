// Package notify brings short messages to the phones, by Telegram and ntfy.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pk95ticket/internal/store"
)

// Channels.
const (
	Ntfy     = "ntfy"
	Telegram = "telegram"
)

// telegramAPI is a variable for the tests.
var telegramAPI = "https://api.telegram.org"

// Config is what the channels need.
type Config struct {
	NtfyURL       string
	NtfyToken     string
	TelegramToken string
	TelegramChat  string
}

// Message is one notification.
type Message struct {
	Title  string
	Text   string
	URL    string
	Urgent bool
}

// ValidURL accepts https, and http only inside the own network: the token goes along.
func ValidURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") == "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && (ip.IsPrivate() || ip.IsLoopback()))))
}

// Send sends to one channel. Errors are German and never contain a token.
func Send(ctx context.Context, channel string, c Config, m Message) error {
	var req *http.Request
	var err error
	if channel == Ntfy {
		text := m.Text
		if text == "" {
			text = m.Title
		}
		if req, err = http.NewRequestWithContext(ctx, http.MethodPost, c.NtfyURL, strings.NewReader(text)); err != nil {
			return errors.New("Die Adresse von ntfy ist ungültig.")
		}
		req.Header.Set("Title", mime.BEncoding.Encode("utf-8", m.Title))
		if m.Urgent {
			req.Header.Set("Priority", "5")
		}
		if m.URL != "" {
			req.Header.Set("Click", m.URL)
		}
		if c.NtfyToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.NtfyToken)
		}
	} else {
		text := strings.TrimSpace(m.Title + "\n" + m.Text)
		if m.Urgent {
			text = "❗ " + text
		}
		if m.URL != "" {
			text += "\n" + m.URL
		}
		body, _ := json.Marshal(map[string]any{"chat_id": c.TelegramChat, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}})
		if req, err = http.NewRequestWithContext(ctx, http.MethodPost, telegramAPI+"/bot"+url.PathEscape(c.TelegramToken)+"/sendMessage", bytes.NewReader(body)); err != nil {
			return errors.New("Das Token von Telegram ist ungültig.")
		}
		req.Header.Set("Content-Type", "application/json")
	}
	name := map[string]string{Ntfy: "ntfy", Telegram: "Telegram"}[channel]
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil { // the error would repeat the address, and with it the token
		return errors.New(name + " ist nicht erreichbar.")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	switch {
	case res.StatusCode < 300:
		return nil
	case res.StatusCode == 401 || res.StatusCode == 403 || (channel == Telegram && res.StatusCode == 404):
		return errors.New(name + " lehnt das Token ab.")
	case channel == Telegram && res.StatusCode == 400:
		return errors.New("Telegram kennt diesen Chat nicht. Schreib dem Bot zuerst selbst eine Nachricht.")
	}
	return fmt.Errorf("%s antwortet mit Fehler %d.", name, res.StatusCode)
}

// ConfigOf puts the channels together from the settings, and names those that are on.
func ConfigOf(ctx context.Context, st *store.Store, set store.Settings) (c Config, channels []string, err error) {
	c = Config{NtfyURL: set.NtfyURL, TelegramChat: set.TelegramChat}
	if c.NtfyToken, err = st.Secret(ctx, store.NtfyToken); err != nil {
		return c, nil, err
	}
	if c.TelegramToken, err = st.Secret(ctx, store.TelegramToken); err != nil {
		return c, nil, err
	}
	if set.NtfyOn {
		channels = append(channels, Ntfy)
	}
	if set.TelegramOn {
		channels = append(channels, Telegram)
	}
	return c, channels, nil
}

var waits = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute}

// Deliver sends what is waiting.
func Deliver(ctx context.Context, st *store.Store) error {
	due, err := st.Notices(ctx)
	if err != nil || len(due) == 0 {
		return err
	}
	set, err := st.Settings(ctx)
	if err != nil {
		return err
	}
	c, channels, err := ConfigOf(ctx, st, set)
	if err != nil {
		return err
	}
	wanted := map[string]bool{store.NoticeNew: set.NotifyNew, store.NoticeAnswer: set.NotifyAnswer, store.NoticeTrouble: set.NotifyTrouble, store.NoticeSoon: set.NotifyLate, store.NoticeMissed: set.NotifyLate, store.NoticeWake: set.NotifyWake, store.NoticeMention: set.NotifyMention}
	for _, n := range due {
		if n.Channel == "" {
			to := channels
			if !wanted[n.Kind] {
				to = nil
			}
			if err := st.SplitNotice(ctx, n, to); err != nil {
				return err
			}
			continue
		}
		m, err := compose(ctx, st, set, n)
		if errors.Is(err, store.ErrNotFound) {
			err = st.EndNotice(ctx, n.ID)
			if err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := Send(ctx, n.Channel, c, m); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("notification not sent", "channel", n.Channel, "attempt", n.Attempts+1, "error", err)
			if n.Attempts < len(waits) {
				if err := st.PostponeNotice(ctx, n.ID, waits[n.Attempts]); err != nil {
					return err
				}
				continue
			}
		}
		if err := st.EndNotice(ctx, n.ID); err != nil {
			return err
		}
	}
	return nil
}

// compose writes the message. Without details only number and kind leave the house: Telegram and
// a public ntfy server are other people's machines.
func compose(ctx context.Context, st *store.Store, set store.Settings, n store.Notice) (Message, error) {
	if n.Kind == store.NoticeTrouble {
		return Message{Title: "PK95 Ticket braucht Hilfe", Text: n.Text, URL: set.PublicURL}, nil
	}
	t, err := st.Ticket(ctx, n.TicketID)
	if err != nil {
		return Message{}, err
	}
	m := Message{Title: "Neues Ticket " + t.Number, Urgent: t.Priority == "urgent"}
	switch n.Kind {
	case store.NoticeAnswer:
		m.Title = "Antwort zu " + t.Number
	case store.NoticeWake:
		m.Title = "Wieder dran: " + t.Number
	case store.NoticeMention:
		m.Title, m.Urgent = "Erwähnt in "+t.Number, false
		if set.NotifyDetails && n.Text != "" {
			m.Title = n.Text + ", erwähnt in " + t.Number
		}
	case store.NoticeSoon, store.NoticeMissed:
		if t.Responded != 0 || t.Status == store.StatusDone { // somebody was faster than the notice
			return Message{}, store.ErrNotFound
		}
		m.Title, m.Urgent = "Reaktionszeit läuft ab: "+t.Number, true
		if n.Kind == store.NoticeMissed {
			m.Title = "Reaktionszeit überschritten: " + t.Number
		}
		if set.PublicURL != "" {
			m.URL = fmt.Sprintf("%s/tickets/%d", set.PublicURL, t.ID)
		}
		return withDetails(m, set, t), nil
	}
	if m.Urgent {
		m.Title += ", dringend"
	}
	m = withDetails(m, set, t)
	if set.PublicURL != "" {
		m.URL = fmt.Sprintf("%s/tickets/%d", set.PublicURL, t.ID)
	}
	return m, nil
}

func withDetails(m Message, set store.Settings, t *store.Ticket) Message {
	if set.NotifyDetails {
		m.Text = t.Title
		if t.Customer != "" {
			m.Text = t.Customer + ": " + t.Title
		}
	}
	return m
}
