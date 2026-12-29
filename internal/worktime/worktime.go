// Package worktime counts in business hours. It is pure arithmetic: no clock, no database.
package worktime

import "time"

// Span is when work goes on during a day, "08:00" to "17:00". Empty = closed.
type Span struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Calendar says when somebody is there. The week begins on Monday.
type Calendar struct {
	Week     [7]Span
	Holidays bool            // the nationwide German ones are free
	Off      map[string]bool // further free days, YYYY-MM-DD
	Always   bool            // around the clock, whatever the rest says
}

// Valid reports whether a span is closed or ends after it begins.
func (s Span) Valid() bool {
	if s == (Span{}) {
		return true
	}
	_, err1 := time.Parse("15:04", s.From)
	_, err2 := time.Parse("15:04", s.To)
	return err1 == nil && err2 == nil && s.From < s.To
}

const horizon = 400 // days: nobody is closed for longer

// open returns the business hours of the day t is in.
func (c Calendar) open(t time.Time) (from, to time.Time, ok bool) {
	y, m, d := t.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	s := c.Week[(int(day.Weekday())+6)%7]
	if s == (Span{}) || !s.Valid() || c.Off[day.Format(time.DateOnly)] || (c.Holidays && Holiday(day) != "") {
		return from, to, false
	}
	at := func(clock string) time.Time {
		x, _ := time.Parse("15:04", clock)
		return time.Date(y, m, d, x.Hour(), x.Minute(), 0, 0, t.Location())
	}
	return at(s.From), at(s.To), true
}

// Open returns the business hours of a day, false if it is closed.
func (c Calendar) Open(day time.Time) (Span, bool) {
	from, to, ok := c.open(day)
	return Span{From: from.Format("15:04"), To: to.Format("15:04")}, ok
}

func next(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, t.Location())
}

// Add is the moment that many business minutes after start; zero if it is never open.
func (c Calendar) Add(start time.Time, minutes int) time.Time {
	left := time.Duration(minutes) * time.Minute
	if c.Always {
		return start.Add(left)
	}
	t := start
	for range horizon {
		if from, to, ok := c.open(t); ok && t.Before(to) {
			if t.Before(from) {
				t = from
			}
			if room := to.Sub(t); left <= room {
				return t.Add(left)
			} else {
				left -= room
			}
		}
		t = next(t)
	}
	return time.Time{}
}

// Between are the business minutes from a to b.
func (c Calendar) Between(a, b time.Time) int {
	if !b.After(a) {
		return 0
	}
	if c.Always {
		return int(b.Sub(a).Minutes())
	}
	var sum time.Duration
	for t, n := a, 0; t.Before(b) && n < 3*horizon; t, n = next(t), n+1 {
		from, to, ok := c.open(t)
		if !ok {
			continue
		}
		if from.Before(a) {
			from = a
		}
		if to.After(b) {
			to = b
		}
		if to.After(from) {
			sum += to.Sub(from)
		}
	}
	return int(sum.Minutes())
}

// easter is the Sunday, by the method of Gauss as Butcher wrote it down.
func easter(year int) time.Time {
	a, b, c := year%19, year/100, year%100
	d, e := b/4, b%4
	g := (8*b + 13) / 25
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 19*l) / 433
	month := (h + l - 7*m + 90) / 25
	return time.Date(year, time.Month(month), (h+l-7*m+33*month+19)%32, 0, 0, 0, 0, time.UTC)
}

// Holiday is the name of a holiday in all of Germany, "" for any other day.
func Holiday(day time.Time) string {
	switch day.Format("01-02") {
	case "01-01":
		return "Neujahr"
	case "05-01":
		return "Tag der Arbeit"
	case "10-03":
		return "Tag der Deutschen Einheit"
	case "12-25":
		return "1. Weihnachtstag"
	case "12-26":
		return "2. Weihnachtstag"
	}
	y, m, d := day.Date()
	switch int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Sub(easter(y)).Hours() / 24) {
	case -2:
		return "Karfreitag"
	case 1:
		return "Ostermontag"
	case 39:
		return "Christi Himmelfahrt"
	case 50:
		return "Pfingstmontag"
	}
	return ""
}
