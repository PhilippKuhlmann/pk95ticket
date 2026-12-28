package billing

import "testing"

func times(list ...Time) []Time {
	for i := range list {
		list[i].Billable = true
	}
	return list
}

func TestRoundUp(t *testing.T) {
	for _, c := range []struct{ minutes, interval, want int }{
		{0, 15, 0}, {1, 1, 1}, {7, 1, 7}, {1, 5, 5}, {5, 5, 5}, {6, 5, 10}, {15, 15, 15}, {16, 15, 30},
		{61, 60, 120}, {60, 60, 60}, {-3, 15, 0}, {7, 0, 7},
	} {
		if got := RoundUp(c.minutes, c.interval); got != c.want {
			t.Errorf("RoundUp(%d, %d) = %d, want %d", c.minutes, c.interval, got, c.want)
		}
	}
}

// Four calls: twice 7 minutes on one day, 7 on the next, and 7 under a second service of the same kind.
func TestGrouping(t *testing.T) {
	services := []Service{
		{ServiceID: 1, Name: "Fernwartung", Unit: Hour, Price: 9000, Billable: true,
			Times: times(Time{Day: "2026-12-01", Minutes: 7}, Time{Day: "2026-12-01", Minutes: 7}, Time{Day: "2026-12-02", Minutes: 7})},
		{ServiceID: 1, Name: "Fernwartung", Unit: Hour, Price: 9000, Billable: true,
			Times: times(Time{Day: "2026-12-02", Minutes: 7})},
	}
	for _, c := range []struct {
		grouping Grouping
		billed   int
		lines    int
	}{{PerEntry, 60, 2}, {PerDay, 45, 2}, {PerService, 45, 2}, {PerTicket, 30, 1}} {
		r := Compute(Rules{Interval: 15, Grouping: c.grouping}, services, nil)
		if r.Billed != c.billed || len(r.Lines) != c.lines || r.Worked != 28 {
			t.Errorf("%s: billed %d in %d lines (worked %d), want %d in %d", c.grouping, r.Billed, len(r.Lines), r.Worked, c.billed, c.lines)
		}
		if want := int64(c.billed) * 9000 / 60; r.Net != want {
			t.Errorf("%s: net %d, want %d", c.grouping, r.Net, want)
		}
	}
}

func TestPerTicketKeepsPricesApart(t *testing.T) {
	r := Compute(Rules{Interval: 15, Grouping: PerTicket}, []Service{
		{ServiceID: 1, Name: "Fernwartung", Unit: Hour, Price: 9000, Billable: true, Times: times(Time{Minutes: 5})},
		{ServiceID: 1, Name: "Fernwartung", Unit: Hour, Price: 12000, Billable: true, Times: times(Time{Minutes: 5})},
	}, nil)
	if len(r.Lines) != 2 || r.Billed != 30 {
		t.Errorf("got %d lines, %d minutes", len(r.Lines), r.Billed)
	}
}

func TestIntervalPrecedence(t *testing.T) {
	billed := func(general, customer, service int) int {
		return Compute(Rules{Interval: general, CustomerInterval: customer, Grouping: PerEntry},
			[]Service{{Unit: Hour, Interval: service, Billable: true, Times: times(Time{Minutes: 3})}}, nil).Billed
	}
	if billed(15, 0, 0) != 15 || billed(15, 0, 60) != 60 || billed(15, 5, 60) != 5 || billed(0, 0, 0) != 3 {
		t.Error("the customer's interval wins over the service's, the service's over the general one")
	}
}

func TestTotals(t *testing.T) {
	r := Compute(Rules{Interval: 15, Grouping: PerEntry, VAT: 1900},
		[]Service{
			{Name: "Vor Ort", Unit: Hour, Price: 9500, Billable: true, Times: []Time{{Minutes: 50, Billable: true}, {Minutes: 30, Billable: false}}},
			{Name: "Kulanz", Unit: Hour, Price: 9500, Billable: false, Times: times(Time{Minutes: 60})},
			{Name: "Anfahrt", Unit: Flat, Price: 3500, Quantity: 1000, Billable: true},
		},
		[]Material{{Name: "Kabel", Unit: "m", Price: 119, Quantity: 2500, Billable: true}, {Name: "Geschenkt", Price: 999, Quantity: 1000}})
	// 60 min at 95.00 = 95.00, 35.00 flat, 2.5 m at 1.19 = 2.975, rounded 2.98
	if r.Worked != 140 || r.Billed != 60 || r.Net != 9500+3500+298 || r.VAT != 2527 || r.Gross != r.Net+r.VAT || len(r.Lines) != 3 {
		t.Errorf("got %+v", r)
	}
}
