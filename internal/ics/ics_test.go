package ics

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestBuild(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2027, 7, 1, 9, 0, 0, 0, berlin)
	long := strings.Repeat("Größe, ", 30)
	raw := string(Build("Einsätze", []Event{
		{UID: "1@x", Start: start, End: start.Add(90 * time.Minute), Changed: start, Summary: "Muster; GmbH\nEND:VEVENT", Location: "Weg 1, Ort", Description: long, URL: "https://ticket.example.com/tickets/1"},
		{UID: "2@x", Start: start, End: start.AddDate(0, 0, 2), Changed: start, AllDay: true, Summary: "Urlaub"},
	}))
	for _, want := range []string{"DTSTART:20270701T070000Z\r\n", "DTEND:20270701T083000Z\r\n", `SUMMARY:Muster\; GmbH\nEND:VEVENT` + "\r\n", `LOCATION:Weg 1\, Ort`, "DTSTART;VALUE=DATE:20270701\r\nDTEND;VALUE=DATE:20270704\r\n"} {
		if !strings.Contains(raw, want) {
			t.Errorf("%q is missing in\n%s", want, raw)
		}
	}
	if strings.Count(raw, "\r\nEND:VEVENT\r\n") != 2 {
		t.Error("a text must not end an entry")
	}
	for _, line := range strings.Split(raw, "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) || strings.ContainsAny(line, "\r\n") {
			t.Errorf("line: %q", line)
		}
	}
	if !strings.Contains(strings.ReplaceAll(raw, "\r\n ", ""), "DESCRIPTION:"+strings.ReplaceAll(long, ",", `\,`)) {
		t.Error("folding changes the text")
	}
}
