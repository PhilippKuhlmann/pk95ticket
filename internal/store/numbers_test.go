package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"regexp"
	"testing"
)

// Numbers look as the owner wants, are never used twice, and those of old tickets stay.
func TestNumbers(t *testing.T) {
	ctx := context.Background()
	st, at := open(t, "2026-12-29 10:00")
	form := func(format, restart string, digits int) {
		t.Helper()
		if wrong := CheckNumber(format, restart, digits); wrong != "" {
			t.Fatal(format, wrong)
		}
		set := must[Settings](t)(st.Settings(ctx))
		set.NumberFormat, set.NumberRestart, set.NumberDigits = format, restart, digits
		if err := st.SaveSettings(ctx, set); err != nil {
			t.Fatal(err)
		}
	}
	var last int64
	next := func(want string) {
		t.Helper()
		last = must[int64](t)(st.AddTicket(ctx, Ticket{Title: "x", Status: StatusOpen, Priority: "normal"}, "Max"))
		if got := must[*Ticket](t)(st.Ticket(ctx, last)).Number; got != want || st.Number(ctx, last) != want {
			t.Errorf("%q, want %q", got, want)
		}
		if id, err := st.ByNumber(ctx, want); err != nil || id != last {
			t.Errorf("%s finds %d %v", want, id, err)
		}
	}
	next("T-1001")
	first := last
	form("T-{JAHR}{MONAT}{TAG}-{NR}", "", 0)
	next("T-20261229-1002")
	form("T-{JAHR}{MONAT}{TAG}-{NR}", "day", 2)
	next("T-20261229-01")
	next("T-20261229-02")
	if err := st.DeleteTicket(ctx, last, "Max"); err != nil {
		t.Fatal(err)
	}
	next("T-20261229-03") // the one of a deleted ticket stays free
	at("2026-12-30 08:00")
	next("T-20261230-01")
	form("{JJ}.{NR}", "year", 4)
	next("26.0001")
	at("2027-01-02 08:00")
	next("27.0001")
	form("T-{JAHR}{MONAT}{TAG}-{NR}", "day", 2)
	at("2026-12-30 09:00")
	next("T-20261230-02") // there was one of this day already
	if n := must[map[string]int64](t)(st.NextNumbers(ctx)); n["day"] != 3 || n["year"] != 1 || n[""] != 1010 {
		t.Error("what comes next", n)
	}
	if list := must[[]Ticket](t)(st.Tickets(ctx, Filter{Query: "20261229-03"})); len(list) != 1 {
		t.Error("a search finds the number", list)
	}
	form("T-{NR}", "", 0)
	next("T-1010")
	if got := st.Number(ctx, first); got != "T-1001" {
		t.Error("an old number changed", got)
	}
	if id, _ := st.ByNumber(ctx, "t-20261229-01"); id == 0 {
		t.Error("small letters")
	}
	if id, err := st.ByNumber(ctx, ""); id != 0 || err != nil {
		t.Error("no number finds nothing", id, err)
	}

	for format, restart := range map[string]string{"T-": "", "{NR}-{NR}": "", "T {NR}": "", "T-{NR}-": "", "[{NR}]": "", "Ü{NR}": "", "{WOCHE}-{NR}": "", "T-{JAHR}-{NR}": "month", "{MONAT}{NR}": "month", "{TAG}-{NR}": "day",
		"{NR}": "year", "SEHR-SEHR-SEHR-LANG-{JAHR}-{NR}": "", "": ""} {
		if CheckNumber(format, restart, 0) == "" {
			t.Errorf("%q %q was allowed", format, restart)
		}
	}
	for format, text := range map[string]string{"T-{NR}": "T-1001", "{JAHR}-{NR}": "2026-1001", "IT.{JJ}{MONAT}-{NR}": "IT.2612-7"} {
		p := Settings{NumberFormat: format}.NumberPattern()
		if !regexp.MustCompile("^(?:"+p+")$").MatchString(text) || !regexp.MustCompile("^(?:"+p+")$").MatchString("T-1001") {
			t.Errorf("%s: %s", format, p)
		}
	}
	if p := (Settings{NumberFormat: "{NR}"}).NumberPattern(); regexp.MustCompile("^(?:" + p + ")$").MatchString("1001") {
		t.Error("every number would be a link")
	}
}

// The numbers people already know stay when the update stores them.
func TestUpgradeKeepsNumbers(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "pk95ticket.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(append([]string{}, migrations[:17]...), `PRAGMA user_version = 17;
		INSERT INTO tickets (id, title, description, status, priority, contact, email, phone, due, source, created, updated) VALUES (1,'a','','open','normal','','','','','app',1,1), (21,'b','','open','normal','','','','','app',1,1);`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if a, b := st.Number(context.Background(), 1), st.Number(context.Background(), 21); a != "T-1001" || b != "T-1021" {
		t.Error(a, b)
	}
}
