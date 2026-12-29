package worktime

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// Shift is when somebody works on a day, with one break: "08:00" to "17:00", the break from "12:00" to
// "12:30". No From = a day off, no BreakFrom = no break.
type Shift struct {
	From      string `json:"from"`
	To        string `json:"to"`
	BreakFrom string `json:"break_from"`
	BreakTo   string `json:"break_to"`
}

// Range is a stretch of a day in minutes since midnight, up to 1440.
type Range struct{ From, To int }

// Minute reads "08:30" as 510; -1 if it is no time.
func Minute(clock string) int {
	t, err := time.Parse("15:04", clock)
	if err != nil {
		return -1
	}
	return t.Hour()*60 + t.Minute()
}

// Clock is the reverse. The end of a day is 24:00.
func Clock(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }

// Valid reports whether a shift is off, or ends after it begins with the break in between.
func (s Shift) Valid() bool {
	if s == (Shift{}) {
		return true
	}
	from, to := Minute(s.From), Minute(s.To)
	if from < 0 || to <= from {
		return false
	}
	if s.BreakFrom == "" && s.BreakTo == "" {
		return true
	}
	a, b := Minute(s.BreakFrom), Minute(s.BreakTo)
	return a >= from && b > a && b <= to
}

// Parts are the stretches of work, before and after the break.
func (s Shift) Parts() []Range {
	if s.From == "" || !s.Valid() {
		return nil
	}
	from, to := Minute(s.From), Minute(s.To)
	if s.BreakFrom == "" {
		return []Range{{from, to}}
	}
	return slices.DeleteFunc([]Range{{from, Minute(s.BreakFrom)}, {Minute(s.BreakTo), to}}, func(r Range) bool { return r.From >= r.To })
}

// Minutes is how long a shift is without its break.
func (s Shift) Minutes() (n int) {
	for _, p := range s.Parts() {
		n += p.To - p.From
	}
	return n
}

// Gaps are the stretches of parts that nothing in taken covers, those of at least min minutes.
func Gaps(parts, taken []Range, min int) []Range {
	taken = slices.Clone(taken)
	slices.SortFunc(taken, func(a, b Range) int { return cmp.Compare(a.From, b.From) })
	var out []Range
	for _, p := range parts {
		at := p.From
		add := func(to int) {
			if to-at >= min {
				out = append(out, Range{at, to})
			}
		}
		for _, t := range taken {
			if t.To <= at || t.From >= p.To {
				continue
			}
			add(t.From)
			at = max(at, t.To)
		}
		if at < p.To {
			add(p.To)
		}
	}
	return out
}
