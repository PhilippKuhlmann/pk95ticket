package store

import (
	"context"
	"errors"
	"testing"
)

func TestAITexts(t *testing.T) {
	st, at := open(t, "2027-01-04 08:00")
	ctx := context.Background()
	add := func(ticket int64) int64 {
		t.Helper()
		if err := st.AddAICall(ctx, AICall{Task: AIAsk, TicketID: ticket, Result: "ok", Text: &AIText{Question: "Frage", Answer: "Antwort", Images: 1}}); err != nil {
			t.Fatal(err)
		}
		list, err := st.AICalls(ctx, AIFilter{To: 1 << 40}, 1)
		if err != nil {
			t.Fatal(err)
		}
		return list[0].ID
	}
	kept := func(call int64) bool {
		v, err := st.AIText(ctx, call)
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		return err == nil && v.Question == "Frage" && v.Answer == "Antwort" && v.Images == 1
	}
	ticket := func() int64 {
		t.Helper()
		id, err := st.AddTicket(ctx, Ticket{Title: "x", Status: StatusNew, Priority: "normal"}, "x")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	one, two := ticket(), ticket()
	a, b := add(one), add(two)
	if !kept(a) || !kept(b) {
		t.Fatal("stored with the call")
	}
	if list, err := st.AICalls(ctx, AIFilter{To: 1 << 40, Ticket: one}, 9); err != nil || len(list) != 1 || list[0].ID != a || !list[0].HasText || list[0].Result != "ok" {
		t.Errorf("of one ticket: %+v, %v", list, err)
	}
	// with the ticket goes what the AI was told about it, but not its cost, and the number stays taken
	if err := st.DeleteTicket(ctx, two); err != nil {
		t.Fatal(err)
	}
	if kept(b) || !kept(a) {
		t.Error("only that of the ticket")
	}
	if list, _ := st.AICalls(ctx, AIFilter{To: 1 << 40}, 9); len(list) != 2 {
		t.Error("the cost stays")
	}
	if id := ticket(); id != two+1 {
		t.Errorf("a number is used twice: %d", id)
	}

	drop := func() {
		t.Helper()
		if err := st.DropAITexts(ctx); err != nil {
			t.Fatal(err)
		}
	}
	at("2027-02-03 07:00")
	if drop(); !kept(a) {
		t.Error("not yet 30 days")
	}
	at("2027-02-03 09:00")
	if drop(); kept(a) {
		t.Error("30 days are over")
	}
	c := add(one)
	set, _ := st.Settings(ctx)
	set.AIKeep = 0
	if err := st.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	if d := add(one); kept(d) || !kept(c) {
		t.Error("switched off: nothing new is stored")
	}
	if drop(); kept(c) {
		t.Error("and the old goes too")
	}
}

// A suggestion that 0.7.1 wrote into the history can be answered as well.
func TestOldSuggestionGoesOn(t *testing.T) {
	st, _ := open(t, "2027-01-04 08:00")
	ctx := context.Background()
	ticket, err := st.AddTicket(ctx, Ticket{Title: "x", Status: StatusNew, Priority: "normal"}, "x")
	if err != nil {
		t.Fatal(err)
	}
	old, err := st.AddAIEntry(ctx, ticket, "KI", oldChatHead+"\n\nDer Dienst steht.")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddToChat(ctx, old, "Max", "Er läuft.", ChatMessage{Text: "Dann das Netz.", Options: []string{"Ja", "Nein"}}); err != nil {
		t.Fatal(err)
	}
	_, talk, err := st.Chat(ctx, old)
	if err != nil || len(talk) != 3 || talk[0].Text != "Der Dienst steht." || talk[0].Own || len(talk[0].Options) != 0 || !talk[1].Own || len(talk[2].Options) != 2 {
		t.Errorf("conversation: %+v, %v", talk, err)
	}
	summary, _ := st.AddAIEntry(ctx, ticket, "KI", "Zusammenfassung der KI\n\nText")
	if _, _, err := st.Chat(ctx, summary); !errors.Is(err, ErrNotFound) {
		t.Errorf("a summary is no conversation: %v", err)
	}
}
