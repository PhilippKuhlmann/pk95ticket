package worktime

import (
	"testing"
	"time"
)

func TestCalendar(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	c := Calendar{Holidays: true, Off: map[string]bool{"2026-12-31": true}}
	for i := range 5 {
		c.Week[i] = Span{"08:00", "17:00"}
	}
	c.Week[4].To = "14:00"
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, berlin)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, x := range []struct {
		start   string
		minutes int
		want    string
	}{
		{"2026-12-28 09:00", 120, "2026-12-28 11:00"},
		{"2026-12-28 05:00", 60, "2026-12-28 09:00"},  // before work begins
		{"2026-12-28 16:30", 60, "2026-12-29 08:30"},  // over night
		{"2026-12-28 08:00", 540, "2026-12-28 17:00"}, // exactly the day
		{"2026-12-30 16:00", 120, "2027-01-04 09:00"}, // a day off, New Year and the weekend
		{"2026-12-24 16:30", 60, "2026-12-28 08:30"},  // Christmas
		{"2026-03-27 13:30", 60, "2026-03-30 08:30"},  // the clocks change that weekend
		{"2026-04-02 16:30", 60, "2026-04-07 08:30"},  // Easter
	} {
		got := c.Add(at(x.start), x.minutes)
		if got.Format("2006-01-02 15:04") != x.want {
			t.Errorf("%s + %d = %s, want %s", x.start, x.minutes, got, x.want)
		}
		if n := c.Between(at(x.start), got); n != x.minutes {
			t.Errorf("%s to %s are %d minutes, want %d", x.start, got, n, x.minutes)
		}
	}
	if got := (Calendar{}).Add(at("2026-12-28 09:00"), 1); !got.IsZero() {
		t.Errorf("never open: %s", got)
	}
	if got := (Calendar{Always: true}).Add(at("2026-12-25 23:30"), 60); got.Format("02 15:04") != "26 00:30" {
		t.Errorf("around the clock: %s", got)
	}
	if (Span{"17:00", "08:00"}).Valid() || (Span{"8", ""}).Valid() || !(Span{}).Valid() {
		t.Error("spans")
	}
	if Holiday(at("2027-05-06 00:00")) != "Christi Himmelfahrt" || Holiday(at("2027-05-17 12:00")) != "Pfingstmontag" || Holiday(at("2026-12-24 00:00")) != "" {
		t.Error("holidays")
	}
}
