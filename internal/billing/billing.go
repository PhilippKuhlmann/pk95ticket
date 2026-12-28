// Package billing turns the recorded times and materials of a ticket into the lines that are
// charged. It is pure arithmetic: money in cents, quantities in thousandths, time in minutes.
package billing

import "sort"

// Grouping says which times are added up before the sum is rounded up to the interval.
type Grouping string

const (
	PerEntry   Grouping = "entry"   // every time on its own
	PerDay     Grouping = "day"     // all times of one service on the same day
	PerService Grouping = "service" // all times of one service in the ticket
	PerTicket  Grouping = "ticket"  // all times in the ticket with the same service and price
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
	Hour = "hour" // charged by time
	Flat = "flat" // charged by quantity, for example a call-out fee
)

// Rules are the billing rules that apply to a ticket. An interval of 0 is "not set": the
// customer's wins over the service's, the service's over the general one.
type Rules struct {
	Interval         int      // general
	CustomerInterval int      // 0 = none of its own
	Grouping         Grouping // already resolved: the customer's or the general one
	VAT              int      // in hundredths of a percent: 1900 = 19 %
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
	Price     int64 // cents per hour or per piece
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
	Price    int64
	Quantity int64
	Billable bool
}

// Line is one charged line.
type Line struct {
	Kind     string `json:"kind"` // hour, flat or material
	Number   string `json:"number,omitempty"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Worked   int    `json:"worked"` // minutes, only hour
	Billed   int    `json:"billed"` // minutes, only hour
	Interval int    `json:"interval,omitempty"`
	Quantity int64  `json:"quantity"` // thousandths, not hour
	Price    int64  `json:"price"`
	Amount   int64  `json:"amount"`
}

// Result is the bill of a ticket.
type Result struct {
	Lines    []Line   `json:"lines"`
	Worked   int      `json:"worked"` // all recorded minutes, also those not charged
	Billed   int      `json:"billed"`
	Net      int64    `json:"net"`
	VAT      int64    `json:"vat"`
	Gross    int64    `json:"gross"`
	VATRate  int      `json:"vat_rate"`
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

// divRound divides two non-negative numbers, rounding half up.
func divRound(a, b int64) int64 { return (a + b/2) / b }

// Compute bills a ticket.
func Compute(rules Rules, services []Service, materials []Material) Result {
	res := Result{Lines: []Line{}, VATRate: rules.VAT, Grouping: rules.Grouping}

	// The services billed by time, joined first where the whole ticket is added up.
	type key struct {
		id              int64
		name            string
		price, interval int64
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
		k := key{s.ServiceID, s.Name, s.Price, int64(interval)}
		if rules.Grouping == PerTicket {
			g = joined[k]
		}
		if g == nil {
			g = &group{line: Line{Kind: Hour, Name: s.Name, Unit: "Std.", Interval: interval, Price: s.Price}}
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
		g.line.Amount = divRound(int64(g.line.Billed)*g.line.Price, 60)
		res.Billed += g.line.Billed
		res.Lines = append(res.Lines, g.line)
	}

	for _, s := range services {
		if s.Unit == Flat && s.Billable && s.Quantity > 0 {
			res.Lines = append(res.Lines, Line{Kind: Flat, Name: s.Name, Unit: "pauschal", Quantity: s.Quantity,
				Price: s.Price, Amount: divRound(s.Quantity*s.Price, 1000)})
		}
	}
	for _, m := range materials {
		if m.Billable && m.Quantity > 0 {
			res.Lines = append(res.Lines, Line{Kind: "material", Number: m.Number, Name: m.Name, Unit: m.Unit,
				Quantity: m.Quantity, Price: m.Price, Amount: divRound(m.Quantity*m.Price, 1000)})
		}
	}
	order := map[string]int{Hour: 0, Flat: 1, "material": 2}
	sort.SliceStable(res.Lines, func(i, j int) bool { return order[res.Lines[i].Kind] < order[res.Lines[j].Kind] })
	for _, l := range res.Lines {
		res.Net += l.Amount
	}
	res.VAT = divRound(res.Net*int64(rules.VAT), 10000)
	res.Gross = res.Net + res.VAT
	return res
}
