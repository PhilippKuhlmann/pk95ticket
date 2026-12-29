// Package ai speaks the OpenAI-compatible chat completions of the Hetzner Inference API
// (https://docs.hetzner.com/ai/inference-api/), so other compatible servers work as well. What the
// app uses it for is in tasks.go; package assist decides whether it may, and keeps the log.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Client calls the API.
type Client struct {
	URL   string // up to and including /v1
	Token string
	Model string
	HTTP  *http.Client // nil = a client of its own
}

// Error is a failed call.
type Error struct {
	Text  string        // German, for people
	Retry bool          // it may work later
	After time.Duration // what the server asks to wait, 0 = nothing said
	Code  int           // HTTP status, 0 = none
	Lost  bool          // no answer arrived: nobody knows whether the call is charged
}

func (e *Error) Error() string { return e.Text }

const (
	maxAnswer = 1 << 20
	timeout   = 2 * time.Minute
)

// effort is the lowest reasoning level of a model. GLM knows no "none" and silently takes its
// highest level for anything unknown to it.
func effort(model string) string {
	if strings.Contains(strings.ToLower(model), "glm") {
		return "low"
	}
	return "none"
}

// Prompt is one question to a model.
type Prompt struct {
	Rules  string // built in, the owner may replace them
	Fixed  string // always goes along
	System string // the whole, made by With
	User   string
	Schema any // the response_format, nil for plain text
	Images []Image
	Turns  []Turn // what was said after User, the first of them by the model
	Blind  bool   // the model cannot read pictures: none goes along
}

// Turn is a further line of a conversation.
type Turn struct {
	Own    bool // of a person
	Text   string
	Files  string  // the text of attached files, ready to read
	Images []Image // attached pictures
}

// said is the text of a turn. A picture that does not go along is named: else the model guesses.
func (t Turn) said(images bool) string {
	text := strings.TrimSpace(t.Text + t.Files)
	if !images && len(t.Images) > 0 {
		text += "\n[Du siehst das Bild dazu nicht, es ließ sich nicht übertragen. Sag das, statt zu raten.]"
	}
	return text
}

// Pictures counts what goes along.
func (p Prompt) Pictures() int {
	n := len(p.Images)
	for _, t := range p.Turns {
		n += len(t.Images)
	}
	if p.Blind {
		return 0
	}
	return n
}

// Asked is everything the model is asked, for the log.
func (p Prompt) Asked() string {
	text := p.User
	for _, t := range p.Turns {
		who := "KI"
		if t.Own {
			who = "Techniker"
		}
		text += "\n\n[" + who + "]\n" + t.said(!p.Blind)
	}
	return text
}

// Usage is what a call used. Cached tokens are part of the input, reasoning is part of the output.
type Usage struct {
	Input  int
	Cached int
	Output int
}

// Chat asks the model. The usage is also right if the answer has no text.
func (c *Client) Chat(ctx context.Context, p Prompt) (string, Usage, error) {
	body := map[string]any{
		"model": c.Model, "max_tokens": 4000, "reasoning_effort": effort(c.Model),
		"messages": p.messages(true),
	}
	if p.Schema != nil {
		body["response_format"] = p.Schema
	}
	text, usage, err := c.chat(ctx, body)
	var e *Error
	if p.Pictures() > 0 && errors.As(err, &e) && refusesImages(e.Code) {
		// the text alone is better than nothing
		body["messages"] = p.messages(false)
		text, usage, err = c.chat(ctx, body)
	}
	if errors.As(err, &e) && e.Code == http.StatusBadRequest {
		// a model that cannot do a schema or the reasoning level still understands the instructions
		delete(body, "response_format")
		delete(body, "reasoning_effort")
		return c.chat(ctx, body)
	}
	return text, usage, err
}

func refusesImages(code int) bool {
	return code == http.StatusBadRequest || code == http.StatusRequestEntityTooLarge || code == http.StatusUnsupportedMediaType || code == http.StatusUnprocessableEntity
}

func (c *Client) chat(ctx context.Context, body any) (string, Usage, error) {
	var res struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt     int `json:"prompt_tokens"`
			Completion int `json:"completion_tokens"`
			Details    struct {
				Cached int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := c.call(ctx, http.MethodPost, "/chat/completions", body, &res); err != nil {
		return "", Usage{}, err
	}
	u := Usage{Input: max(res.Usage.Prompt, 0), Output: max(res.Usage.Completion, 0)}
	u.Cached = min(max(res.Usage.Details.Cached, 0), u.Input)
	if len(res.Choices) == 0 || strings.TrimSpace(res.Choices[0].Message.Content) == "" {
		return "", u, &Error{Text: "Die KI hat keinen Text geliefert.", Retry: true}
	}
	return res.Choices[0].Message.Content, u, nil
}

// Models lists the models the token may use.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	var res struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, "/models", nil, &res); err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range res.Data {
		out = append(out, m.ID)
	}
	return out, nil
}

func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path, payload)
	if err != nil {
		return &Error{Text: "Die Adresse der KI ist ungültig."}
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		// the token must not follow a redirect to somewhere else
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		return &Error{Text: "Die KI ist nicht erreichbar.", Retry: true, Lost: true}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return &Error{Text: "Die Verbindung zur KI ist abgebrochen.", Retry: true, Lost: true}
	}
	if res.StatusCode != http.StatusOK {
		return failure(res, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &Error{Text: "Die Antwort der KI ist kein JSON. Stimmt die Adresse?"}
	}
	return nil
}

// failure explains an answer that is not 200. Errors are JSON or plain text.
func failure(res *http.Response, raw []byte) *Error {
	e := &Error{Code: res.StatusCode}
	switch code := res.StatusCode; {
	case code == http.StatusUnauthorized:
		e.Text = "Die KI lehnt das Token oder den Modellnamen ab (401)."
	case code == http.StatusNotFound:
		e.Text = "Unter dieser Adresse gibt es keine passende KI-Schnittstelle (404)."
	case code == http.StatusTooManyRequests && strings.Contains(string(raw), "token limit"):
		e.Text = "Das Ausgabenlimit des KI-Tokens ist erreicht (429)."
	case code == http.StatusTooManyRequests:
		e.Text, e.Retry = "Zu viele Anfragen an die KI (429).", true
		if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
			e.After = min(time.Duration(s)*time.Second, time.Hour)
		}
	case code >= 500:
		e.Text, e.Retry = fmt.Sprintf("Die KI ist gestört (%d).", code), true
	default:
		e.Text = fmt.Sprintf("Die KI hat die Anfrage abgelehnt (%d).", code)
	}
	return e
}

// line makes one clean line of at most n characters.
func line(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return cut(strings.Join(strings.Fields(s), " "), n)
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}
