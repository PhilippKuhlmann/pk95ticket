package worktime

import (
	"slices"
	"testing"
)

func TestShift(t *testing.T) {
	day := Shift{From: "08:00", To: "17:00", BreakFrom: "12:00", BreakTo: "12:30"}
	if day.Minutes() != 510 || !slices.Equal(day.Parts(), []Range{{480, 720}, {750, 1020}}) {
		t.Errorf("a day: %d %v", day.Minutes(), day.Parts())
	}
	for s, ok := range map[Shift]bool{
		{}: true, day: true, {From: "08:00", To: "17:00"}: true, {From: "08:00", To: "17:00", BreakFrom: "08:00", BreakTo: "09:00"}: true,
		{From: "17:00", To: "08:00"}: false, {From: "08:00"}: false, {To: "17:00"}: false, {From: "x", To: "17:00"}: false,
		{From: "08:00", To: "17:00", BreakFrom: "12:00"}: false, {From: "08:00", To: "17:00", BreakFrom: "07:00", BreakTo: "09:00"}: false, {From: "08:00", To: "17:00", BreakFrom: "13:00", BreakTo: "12:00"}: false, {BreakFrom: "12:00", BreakTo: "13:00"}: false,
	} {
		if s.Valid() != ok {
			t.Errorf("%+v: %v", s, !ok)
		}
	}
	for name, c := range map[string]struct{ taken, want []Range }{
		"nothing":      {nil, []Range{{480, 720}, {750, 1020}}},
		"all":          {[]Range{{400, 1100}}, nil},
		"overlapping":  {[]Range{{540, 700}, {480, 600}, {550, 560}}, []Range{{700, 720}, {750, 1020}}},
		"over a break": {[]Range{{480, 800}}, []Range{{800, 1020}}},
		"small ones":   {[]Range{{489, 720}, {750, 1011}}, nil},
		"just enough":  {[]Range{{490, 720}, {750, 1010}}, []Range{{480, 490}, {1010, 1020}}},
	} {
		if got := Gaps(day.Parts(), c.taken, 10); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if Clock(1440) != "24:00" || Clock(65) != "01:05" || Minute("00:00") != 0 || Minute("") != -1 {
		t.Error("clock")
	}
}
