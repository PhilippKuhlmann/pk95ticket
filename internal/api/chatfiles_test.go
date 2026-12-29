package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"

	"pk95ticket/internal/store"
)

type attached struct {
	name string
	data []byte
}

func (c *client) say(path, text string, want int, files ...attached) string {
	c.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("text", text)
	for _, f := range files {
		p, _ := w.CreateFormFile("files", f.name)
		_, _ = p.Write(f.data)
	}
	_ = w.Close()
	req, _ := http.NewRequest("POST", c.url+path, &b)
	req.Header.Set("X-PK95", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.http.Do(req)
	if err != nil {
		c.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		c.Fatalf("%d, want %d: %s", res.StatusCode, want, raw)
	}
	return string(raw)
}

func screenshot(width int) attached {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, width, 40)))
	return attached{fmt.Sprintf("bild%d.png", width), b.Bytes()}
}

// asking is what went to the model: the texts of all messages and the number of pictures in each.
func asking(t *testing.T, asked string) (texts []string, pictures []int) {
	t.Helper()
	var body struct {
		Messages []struct{ Content json.RawMessage }
	}
	if err := json.Unmarshal([]byte(asked), &body); err != nil {
		t.Fatal(err)
	}
	for _, m := range body.Messages {
		var text string
		var parts []struct{ Type, Text string }
		n := 0
		if json.Unmarshal(m.Content, &text) != nil {
			_ = json.Unmarshal(m.Content, &parts)
			for _, p := range parts {
				if text += p.Text; p.Type == "image_url" {
					n++
				}
			}
		}
		texts, pictures = append(texts, text), append(pictures, n)
	}
	return texts, pictures
}

// Screenshots and logs go into the conversation with the AI: it sees them, also later on, and they
// stay with the message.
func TestChatFiles(t *testing.T) {
	admin, tech := newServer(t)
	status, text, asked := 200, `{"message": "Aha.", "next": "Und?", "options": [], "steps": [], "cases": []}`, ""
	admin.do("PUT", "/api/settings", object{"ai_on": true, "ai_images": false, "ai_url": aiServer(t, &status, &text, &asked), "ai_token": "token", "ai_model": "zai-org/GLM-5.3-Flash"}, 200)
	id := tech.id("POST", "/api/tickets", object{"title": "Drucker"})
	entry := tech.id("POST", ticketPath(id)+"/solve", nil)
	talk := fmt.Sprintf("/api/events/%d/chat", entry)

	// a picture alone is an answer; it goes along although those of mails do not
	tech.say(talk, " ", 422)
	tech.say(talk, "", 200, screenshot(300))
	if texts, n := asking(t, asked); len(n) != 4 || n[1] != 0 || n[3] != 1 || !strings.Contains(texts[3], "bild300.png") || !strings.Contains(texts[0], "im Gespräch anhängt") {
		t.Errorf("the picture stands at its message: %v %q", n, texts)
	}
	// a log as Windows writes it, and one with old umlauts
	utf16 := []byte{0xff, 0xfe}
	for _, r := range "Störung 0x11b" {
		utf16 = append(utf16, byte(r), byte(r>>8))
	}
	raw := tech.say(talk, "Hier das Protokoll", 200, attached{"system.log", utf16}, attached{"alt.txt", []byte("L\xfcfter")})
	texts, n := asking(t, asked)
	if n[3] != 1 || !strings.Contains(texts[5], "=== Datei system.log ===\nStörung 0x11b") || !strings.Contains(texts[5], "Lüfter") {
		t.Errorf("texts of files: %v %q", n, texts)
	}
	var list []store.ChatMessage
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list) != 5 || len(list[1].Files) != 1 || len(list[3].Files) != 2 || list[1].Files[0].Mime != "image/png" || len(list[4].Files) != 0 {
		t.Fatalf("they stay with their message: %s, %v", raw, err)
	}

	// only the latest four pictures go along, and the AI knows that one is missing
	tech.say(talk, "Mehr", 200, screenshot(301), screenshot(302), screenshot(303), screenshot(304))
	if texts, n = asking(t, asked); n[3] != 0 || n[7] != 4 || !strings.Contains(texts[3], "liegt nicht mehr bei") {
		t.Errorf("too many: %v %q", n, texts)
	}
	// of a long log the end counts
	tech.say(talk, "", 200, attached{"lang.log", []byte("ANFANG" + strings.Repeat("x", 30000) + "MITTE" + strings.Repeat("y", 16000) + "ENDE")})
	if last := asked; !strings.Contains(last, "ANFANG") || !strings.Contains(last, "yENDE") || strings.Contains(last, "MITTE") {
		t.Error("a long log is shortened in the middle")
	}

	// what the AI cannot read is refused before it is asked
	asked = ""
	tech.say(talk, "x", 422, attached{"plan.pdf", []byte("%PDF-1.7 x")})
	tech.say(talk, "x", 422, attached{"leer.txt", nil})
	tech.say(talk, "x", 422, attached{"kaputt.png", []byte("\x89PNG\r\n\x1a\nx")})
	tech.say(talk, "x", 422, screenshot(20), screenshot(21), screenshot(22), screenshot(23), screenshot(24))
	admin.do("PUT", "/api/settings", object{"ai_model": "Aleph-Alpha/Bienenelfe-1"}, 200)
	if got := tech.say(talk, "x", 422, screenshot(300)); !strings.Contains(got, "Bienenelfe-1") {
		t.Errorf("says which model is blind: %s", got)
	}
	if asked != "" {
		t.Error("tokens for nothing")
	}
	// the old pictures are not sent to it, and it is told so
	tech.say(talk, "Weiter", 200)
	if texts, n = asking(t, asked); fmt.Sprint(n) != fmt.Sprint(make([]int, len(n))) || !strings.Contains(texts[7], "Du siehst das Bild dazu nicht") {
		t.Errorf("blind: %v %q", n, texts)
	}

	// if the AI fails, nothing is left behind; and with the entry its files go, also from the disk
	files := func() []store.File {
		t.Helper()
		d, err := admin.st.Detail(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Files
	}
	before := files()
	status = 500
	tech.say(talk, "x", 502, attached{"a.txt", []byte("a")})
	tech.upload(ticketPath(id)+"/files", "bleibt.txt", "x", 200)
	if got := files(); len(got) != len(before)+1 {
		t.Errorf("%d files, before %d", len(got), len(before))
	}
	tech.do("DELETE", fmt.Sprintf("/api/events/%d", entry), nil, 200)
	if got := files(); len(got) != 1 || got[0].Name != "bleibt.txt" {
		t.Errorf("left: %+v", got)
	}
	for _, f := range before {
		if _, err := os.Stat(admin.st.FilePath(f.Path)); !os.IsNotExist(err) {
			t.Errorf("%s still lies on the disk: %v", f.Name, err)
		}
	}
}
