package store

import (
	"context"
	"fmt"
	"testing"
)

// With hundreds of customers a few letters are enough, in any order, for the customer or who works there.
func TestFindCustomers(t *testing.T) {
	ctx := context.Background()
	st, at := open(t, "2026-12-29 10:00")
	ids := map[string]int64{}
	add := func(c Customer) {
		t.Helper()
		ids[c.Name] = must[int64](t)(st.SaveCustomer(ctx, c))
	}
	for i := range 200 {
		add(Customer{Name: fmt.Sprintf("Firma %03d", i), Number: fmt.Sprintf("K-%d", 2000+i), City: "Berlin"})
	}
	add(Customer{Name: "Ärztehaus Nord", City: "Köln", Contact: "Dr. Sommer"})
	add(Customer{Name: "Sommer Bau", Number: "77", City: "Hamburg"})
	add(Customer{Name: "Alt", City: "Köln", Archived: true})
	must[int64](t)(st.SavePerson(ctx, Person{CustomerID: ids["Firma 150"], Name: "Klaus Lager", Phone: "030 5550112"}))
	names := func(q string) (out []string) {
		t.Helper()
		for _, h := range must[[]CustomerHit](t)(st.FindCustomers(ctx, q, 30)) {
			out = append(out, h.Name+"/"+h.Person)
		}
		return out
	}
	for q, want := range map[string]string{
		"ärzte": "[Ärztehaus Nord/]", "nord ÄRZT": "[Ärztehaus Nord/]", "sommer": "[Sommer Bau/ Ärztehaus Nord/Dr. Sommer]", "klaus": "[Firma 150/Klaus Lager]", "5550112": "[Firma 150/Klaus Lager]",
		"k-2033": "[Firma 033/]", "köln": "[Ärztehaus Nord/]", "77": "[Sommer Bau/ Firma 077/ Firma 177/]", "gibtsnicht": "[]",
	} {
		if got := fmt.Sprint(names(q)); got != want {
			t.Errorf("%q: %s, want %s", q, got, want)
		}
	}
	if got := names("firma"); len(got) != 30 || got[0] != "Firma 000/" {
		t.Error("the first of many", got)
	}
	at("2026-12-29 11:00")
	must[int64](t)(st.AddTicket(ctx, Ticket{Title: "x", Status: StatusOpen, Priority: "normal", CustomerID: ids["Firma 042"]}, "Max"))
	if got := names(" "); got[0] != "Firma 042/" {
		t.Error("the last one with something to do comes first", got[0])
	}
}
