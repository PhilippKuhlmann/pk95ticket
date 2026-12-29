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

// demoSteps is a conversation as the AI would lead it; the demo asks nobody.
var demoSteps = []*ai.Solution{
	{Message: "Wenn kein Arbeitsplatz ins Programm kommt, liegt es am Server mit der Datenbank oder am Weg dorthin. Auf dem Screenshot steht der Server SRV-PRAXIS.",
		Next: "Welche IP-Adresse hat SRV-PRAXIS? Falls du sie nicht kennst, zeigt sie `nslookup SRV-PRAXIS` an einem Arbeitsplatz der Praxis."},
	{Message: "Danke, damit können wir gezielt prüfen, ob der Server überhaupt läuft.",
		Next: "Ruf an einem Arbeitsplatz `ping` mit dieser Adresse auf. Kommt eine Antwort?", Options: []string{"Ja, er antwortet", "Nein, Zeitüberschreitung", "Zielhost nicht erreichbar"}},
	{Message: "Das grenzt es ein. Als Nächstes sehen wir uns die Datenbank selbst an.",
		Next: "Öffne auf dem Server die Dienste mit `services.msc`. In welchem Zustand ist der Dienst der Datenbank?", Options: []string{"Er läuft", "Er ist angehalten", "Startet und hört wieder auf"}},
	{Message: "Damit ist die Ursache klar: Der Dienst der Datenbank ist nach dem Neustart des Servers nicht richtig gestartet. In T-1004 war es genauso.", Cases: []int{0},
		Steps: []string{"Den Dienst der Datenbank von Hand starten.", "Den Starttyp auf automatisch, verzögerter Start stellen.", "An zwei Arbeitsplätzen das Praxisprogramm öffnen und eine Patientenakte aufrufen."}},
}

// Solve suggests how to solve a ticket, with what helped in similar ones. turns is what was said since
// the first suggestion, that one included; none for a new one.
func (s *Service) Solve(ctx context.Context, user int64, d *store.Detail, similar []store.Solved, turns []ai.Turn) (out *ai.Solution, err error) {
	job := Job{Task: store.AISolve, UserID: user, TicketID: d.ID}
	if s.Demo {
		out = demoSteps[min(len(turns)/2, len(demoSteps)-1)]
		return out, s.demoLog(ctx, job, d.Title, out.Message)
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
				out, err = &ai.Solution{Message: text}, nil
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
