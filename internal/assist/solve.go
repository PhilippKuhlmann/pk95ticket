package assist

import (
	"context"
	"fmt"
	"strings"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/store"
)

// work is what was done in a ticket, from the texts of its times: no names and no hours.
func work(d *store.Detail) (out []string) {
	for _, p := range d.Positions {
		for _, x := range p.Times {
			if note := strings.TrimSpace(x.Note); note != "" {
				out = append(out, note)
			}
		}
	}
	return out
}

// Solve suggests how to solve a ticket, with what helped in similar ones. turns is what was said since
// the first suggestion, that one included; none for a new one.
func (s *Service) Solve(ctx context.Context, user int64, d *store.Detail, similar []store.Solved, turns []ai.Turn) (out *ai.Solution, err error) {
	job := Job{Task: store.AISolve, UserID: user, TicketID: d.ID}
	if s.Demo {
		out = &ai.Solution{Assessment: "Das Programm findet seine Datenbank nicht. Weil alle Arbeitsplätze betroffen sind, liegt es wahrscheinlich am Dienst auf dem Server und nicht an den einzelnen Geräten.",
			Steps: []string{"Prüfen, ob der Server erreichbar ist und genug freien Speicherplatz hat.", "In der Dienstverwaltung nachsehen, ob der Dienst der Datenbank läuft, und ihn sonst starten.", "Startet er nicht: Ereignisanzeige und Protokoll der Datenbank zur Uhrzeit des ersten Fehlers durchsehen.",
				"Von einem Arbeitsplatz aus prüfen, ob der Port der Datenbank erreichbar ist.", "Den Starttyp des Dienstes auf automatisch stellen und einen Neustart mit der Praxis abstimmen."}}
		if len(similar) > 0 {
			out.Cases = []int{0}
		}
		if len(turns) > 0 {
			out = &ai.Solution{Assessment: "Dann ist der Dienst selbst nicht die Ursache, sondern etwas, das er beim Start braucht. Was steht zur Uhrzeit des letzten Startversuchs in der Ereignisanzeige?",
				Steps: []string{"In der Ereignisanzeige unter Anwendung die Fehler des Dienstes öffnen und den genauen Text notieren.", "Prüfen, ob das Konto, unter dem der Dienst läuft, gesperrt oder sein Kennwort abgelaufen ist."}}
		}
		return out, s.demoLog(ctx, job, d.Title, out.Assessment)
	}
	set, token, err := s.start(ctx, store.AISolve)
	if err != nil {
		return nil, err
	}
	var cases []ai.Case
	for _, v := range similar { // without the customer: it is somebody else's
		cases = append(cases, ai.Case{Title: v.Title, Problem: v.Description, Work: v.Work})
	}
	q := Conversation(set, d)
	q.Images = s.pictures(d)
	err = s.run(ctx, set, token, job, ai.SolvePrompt(q, work(d), cases, turns), func(answer string) (_ string, err error) {
		out, err = ai.ParseSolve(answer, len(cases))
		if err != nil && len(turns) > 0 { // in a conversation plain words are fine too
			if text, plain := ai.ParseReply(answer, false); plain == nil && !strings.HasPrefix(text, "{") {
				out, err = &ai.Solution{Assessment: text}, nil
			}
		}
		return "", err
	})
	return out, err
}

// Summary sums up a ticket for the colleagues.
func (s *Service) Summary(ctx context.Context, user int64, d *store.Detail) (text string, err error) {
	job := Job{Task: store.AISummary, UserID: user, TicketID: d.ID}
	if s.Demo {
		text = "Es geht um „" + d.Title + "“. Der Stand ist „" + store.StatusNames[d.Status] + "“."
		if w := work(d); len(w) > 0 {
			text += " Zuletzt gemacht: " + strings.TrimRight(w[len(w)-1], ".") + "."
		}
		return text, s.demoLog(ctx, job, d.Title, text)
	}
	set, token, err := s.start(ctx, store.AISummary)
	if err != nil {
		return "", err
	}
	var open, dates []string
	for _, k := range d.Checklist {
		if k.Done == 0 {
			open = append(open, k.Text)
		}
	}
	for _, a := range d.Appointments {
		dates = append(dates, fmt.Sprintf("%s, %s bis %s", a.Day, a.Start, a.End()))
	}
	q := Conversation(set, d)
	err = s.run(ctx, set, token, job, ai.SummaryPrompt(q, work(d), open, dates), func(answer string) (_ string, err error) {
		text, err = ai.ParseReply(answer, false)
		return "", err
	})
	return text, err
}
