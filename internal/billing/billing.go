// Package billing turns the recorded times and materials of a ticket into the lines that are handed
// over to the system that writes the invoices. It is pure arithmetic: time in minutes, quantities in
// thousandths. There is no money anywhere: prices are the business of that other system.
package billing

import "sort"

// Grouping says which times are added up before the sum is rounded up to the interval.
type Grouping string

const (
	PerEntry   Grouping = "entry"   // every time on its own
	PerDay     Grouping = "day"     // all times of one service on the same day
	PerService Grouping = "service" // all times of one service in the ticket
	PerTicket  Grouping = "ticket"  // all times in the ticket with the same service
)

// ValidGrouping reports whether g is one of the four.
func ValidGrouping(g Grouping) bool {
	return g == PerEntry || g == PerDay || g == PerService || g == PerTicket
}

// Intervals are the billing intervals in minutes; 1 bills to the minute.
var Intervals = []int{1, 5, 10, 15, 30, 60}

// ValidInterval reports whether minutes is one of Intervals.
func ValidInterval(minutes int) bool {
	for _, i := range Intervals {
		if i == minutes {
			return true
		}
	}
	return false
}

// Units of a service.
const (
	Hour = "hour" // by time
	Flat = "flat" // by quantity, for example a call-out
)

// Rules are the billing rules that apply to a ticket. An interval of 0 is "not set": the
// customer's wins over the service's, the service's over the general one.
type Rules struct {
	Interval         int      // general
	CustomerInterval int      // 0 = none of its own
	Grouping         Grouping // already resolved: the customer's or the general one
}

func (r Rules) interval(service int) int {
	switch {
	case r.CustomerInterval > 0:
		return r.CustomerInterval
	case service > 0:
		return service
	case r.Interval > 0:
		return r.Interval
	}
	return 1
}

// Time is one recorded time.
type Time struct {
	Day      string // YYYY-MM-DD
	Minutes  int
	Billable bool
}

// Service is a service of the ticket with its times.
type Service struct {
	ServiceID int64 // of the catalog, 0 = entered by hand
	Name      string
	Unit      string
	Interval  int   // 0 = general
	Quantity  int64 // thousandths, only Flat
	Billable  bool
	Times     []Time
}

// Material is a material of the ticket.
type Material struct {
	Number   string
	Name     string
	Unit     string
	Quantity int64
	Billable bool
}

// Line is one line to hand over.
type Line struct {
	Kind     string `json:"kind"` // hour, flat or material
	Number   string `json:"number,omitempty"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Worked   int    `json:"worked"` // minutes, only hour
	Billed   int    `json:"billed"` // minutes, only hour
	Interval int    `json:"interval,omitempty"`
	Quantity int64  `json:"quantity"` // thousandths, not hour
}

// Result is what a ticket hands over.
type Result struct {
	Lines    []Line   `json:"lines"`
	Worked   int      `json:"worked"` // all recorded minutes, also those not charged
	Billed   int      `json:"billed"`
	Grouping Grouping `json:"grouping"`
}

// RoundUp rounds minutes up to the next multiple of interval.
func RoundUp(minutes, interval int) int {
	if minutes <= 0 {
		return 0
	}
	if interval <= 1 {
		return minutes
	}
	return (minutes + interval - 1) / interval * interval
}

// Compute bills a ticket.
func Compute(rules Rules, services []Service, materials []Material) Result {
	res := Result{Lines: []Line{}, Grouping: rules.Grouping}

	// The services billed by time, joined first where the whole ticket is added up.
	type key struct {
		id       int64
		name     string
		interval int
	}
	type group struct {
		line  Line
		times []Time
	}
	var groups []*group
	joined := map[key]*group{}
	for _, s := range services {
		if s.Unit != Hour {
			continue
		}
		interval := rules.interval(s.Interval)
		var g *group
		k := key{s.ServiceID, s.Name, interval}
		if rules.Grouping == PerTicket {
			g = joined[k]
		}
		if g == nil {
			g = &group{line: Line{Kind: Hour, Name: s.Name, Unit: "Std.", Interval: interval}}
			joined[k] = g
			groups = append(groups, g)
		}
		for _, t := range s.Times {
			res.Worked += t.Minutes
			if s.Billable && t.Billable {
				g.times = append(g.times, t)
			}
		}
	}
	for _, g := range groups {
		for _, t := range g.times {
			g.line.Worked += t.Minutes
		}
		if g.line.Worked == 0 {
			continue
		}
		switch rules.Grouping {
		case PerEntry:
			for _, t := range g.times {
				g.line.Billed += RoundUp(t.Minutes, g.line.Interval)
			}
		case PerDay:
			days := map[string]int{}
			for _, t := range g.times {
				days[t.Day] += t.Minutes
			}
			for _, m := range days {
				g.line.Billed += RoundUp(m, g.line.Interval)
			}
		default:
			g.line.Billed = RoundUp(g.line.Worked, g.line.Interval)
		}
		res.Billed += g.line.Billed
		res.Lines = append(res.Lines, g.line)
	}

	for _, s := range services {
		if s.Unit == Flat && s.Billable && s.Quantity > 0 {
			res.Lines = append(res.Lines, Line{Kind: Flat, Name: s.Name, Unit: "pauschal", Quantity: s.Quantity})
		}
	}
	for _, m := range materials {
		if m.Billable && m.Quantity > 0 {
			res.Lines = append(res.Lines, Line{Kind: "material", Number: m.Number, Name: m.Name, Unit: m.Unit, Quantity: m.Quantity})
		}
	}
	order := map[string]int{Hour: 0, Flat: 1, "material": 2}
	sort.SliceStable(res.Lines, func(i, j int) bool { return order[res.Lines[i].Kind] < order[res.Lines[j].Kind] })
	return res
}

// Ways to join the times of several tickets.
const (
	RoundTicket = "ticket" // add up what each ticket was rounded to
	RoundTotal  = "total"  // add up what was worked and round once
)

// Join adds up the lines of several tickets: the same service or material becomes one line.
func Join(results []Result, once bool) Result {
	type key struct {
		kind, number, name, unit string
		interval                 int
	}
	out := Result{Lines: []Line{}}
	at := map[key]int{}
	for _, r := range results {
		out.Worked += r.Worked
		for _, l := range r.Lines {
			k := key{l.Kind, l.Number, l.Name, l.Unit, l.Interval}
			i, ok := at[k]
			if !ok {
				at[k] = len(out.Lines)
				out.Lines = append(out.Lines, l)
				continue
			}
			out.Lines[i].Worked += l.Worked
			out.Lines[i].Billed += l.Billed
			out.Lines[i].Quantity += l.Quantity
		}
	}
	for i := range out.Lines {
		if l := &out.Lines[i]; l.Kind == Hour {
			if once {
				l.Billed = RoundUp(l.Worked, l.Interval)
			}
			out.Billed += l.Billed
		}
	}
	order := map[string]int{Hour: 0, Flat: 1, "material": 2}
	sort.SliceStable(out.Lines, func(i, j int) bool { return order[out.Lines[i].Kind] < order[out.Lines[j].Kind] })
	return out
}
