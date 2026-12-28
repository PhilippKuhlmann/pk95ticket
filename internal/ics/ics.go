// Package ics writes calendar files (RFC 5545): for the subscription of a user and for a customer who
// wants to put an appointment into the own calendar.
package ics

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Event is one entry. An all-day one lasts from the day of Start to the day of End, both included.
type Event struct {
	UID         string
	Start, End  time.Time
	AllDay      bool
	Changed     time.Time
	Summary     string
	Location    string
	Description string
	URL         string
}

var escaper = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", "")

// fold breaks a line after 75 bytes, never inside a character.
func fold(b *strings.Builder, line string) {
	limit := 75
	for len(line) > limit {
		cut := limit
		for !utf8.RuneStart(line[cut]) {
			cut--
		}
		b.WriteString(line[:cut] + "\r\n ")
		line, limit = line[cut:], 74 // the space counts
	}
	b.WriteString(line + "\r\n")
}

// Build writes a calendar.
func Build(name string, events []Event) []byte {
	var b strings.Builder
	text := func(key, value string) {
		if value != "" {
			fold(&b, key+":"+escaper.Replace(strings.ToValidUTF8(value, "")))
		}
	}
	const stamp, day = "20060102T150405Z", "20060102"
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//PK95//PK95 Ticket//DE\r\nCALSCALE:GREGORIAN\r\nMETHOD:PUBLISH\r\n")
	text("X-WR-CALNAME", name)
	for _, e := range events {
		b.WriteString("BEGIN:VEVENT\r\n")
		text("UID", e.UID)
		b.WriteString("DTSTAMP:" + e.Changed.UTC().Format(stamp) + "\r\n")
		if e.AllDay {
			b.WriteString("DTSTART;VALUE=DATE:" + e.Start.Format(day) + "\r\nDTEND;VALUE=DATE:" + e.End.AddDate(0, 0, 1).Format(day) + "\r\nTRANSP:TRANSPARENT\r\n")
		} else {
			b.WriteString("DTSTART:" + e.Start.UTC().Format(stamp) + "\r\nDTEND:" + e.End.UTC().Format(stamp) + "\r\n")
		}
		text("SUMMARY", e.Summary)
		text("LOCATION", e.Location)
		text("DESCRIPTION", e.Description)
		if e.URL != "" {
			fold(&b, "URL:"+e.URL)
		}
		b.WriteString("END:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return []byte(b.String())
}
