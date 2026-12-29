package assist

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"unicode/utf8"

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

// ChatNote sums up a conversation about a solution.
func (s *Service) ChatNote(ctx context.Context, user int64, d *store.Detail, turns []ai.Turn, solved bool) (text string, err error) {
	job := Job{Task: store.AIChatNote, UserID: user, TicketID: d.ID}
	if s.Demo {
		text = "Kein Arbeitsplatz erreichte die Datenbank des Praxisprogramms auf SRV-PRAXIS. Der Server wurde per Ping geprüft und die Dienste wurden durchgesehen. Als Nächstes ist der Dienst der Datenbank an der Reihe."
		if solved {
			text = "Kein Arbeitsplatz erreichte die Datenbank des Praxisprogramms auf SRV-PRAXIS. Der Server antwortete auf Ping, das Netz schied damit aus. Der Dienst der Datenbank war nach einem Neustart angehalten. Er wurde gestartet und auf verzögerten automatischen Start gestellt, danach ging das Programm wieder."
		}
		return text, s.demoLog(ctx, job, d.Title, text)
	}
	set, token, err := s.start(ctx, store.AIChatNote)
	if err != nil {
		return "", err
	}
	err = s.run(ctx, set, token, job, ai.ChatNotePrompt(d.Title, turns, solved), func(answer string) (_ string, err error) {
		text, err = ai.ParseReply(answer, false)
		return "", err
	})
	return text, err
}

const maxFileText = 20000 // characters of all files of a conversation together

// Turns is a conversation as the model gets it, with what was attached: the latest first, as much as
// fits. latest is what is said now, not stored yet.
func (s *Service) Turns(talk []store.ChatMessage, latest string, uploads []store.Upload) []ai.Turn {
	out := Talk(append(talk[:len(talk):len(talk)], store.ChatMessage{Own: true, Text: latest, Files: names(uploads)}))
	images, chars := ai.MaxImages, maxFileText
	for i := len(out) - 1; i >= 0; i-- {
		files := uploads
		if i < len(talk) {
			files = nil
			for _, f := range talk[i].Files {
				data, err := os.ReadFile(s.Store.FilePath(f.Path))
				if err != nil {
					slog.Error("assist: attachment is missing", "file", f.ID, "error", err)
					continue
				}
				files = append(files, store.Upload{Name: f.Name, Data: data})
			}
		}
		for _, f := range files {
			picture, text := ai.Read(f.Data)
			switch {
			case picture != nil && images > 0:
				out[i].Images = append(out[i].Images, *picture)
				images--
			case text != "" && chars > 0:
				text = middle(text, chars)
				chars -= utf8.RuneCountInString(text)
				out[i].Files += "\n\n=== Datei " + f.Name + " ===\n" + text + "\n=== Ende der Datei ==="
			default:
				out[i].Files += "\n[" + f.Name + " liegt nicht mehr bei. Brauchst du es noch, bitte darum.]"
			}
		}
	}
	return out
}

func names(uploads []store.Upload) (out []store.File) {
	for _, u := range uploads {
		out = append(out, store.File{Name: u.Name})
	}
	return out
}

// Talk is a conversation in words; what was attached is only named.
func Talk(talk []store.ChatMessage) []ai.Turn {
	out := make([]ai.Turn, len(talk))
	for i, m := range talk {
		var files []string
		for _, f := range m.Files {
			files = append(files, f.Name)
		}
		if len(files) > 0 {
			m.Text += "\n[Angehängt: " + strings.Join(files, ", ") + "]"
		} else if m.Text == "" {
			m.Text = "[Ein Anhang, inzwischen gelöscht]"
		}
		out[i] = ai.Turn{Own: m.Own, Text: strings.TrimSpace(m.Text)}
	}
	return out
}

// middle shortens a text to n characters. Of a log the end counts most, and the beginning says what it is.
func middle(text string, n int) string {
	r := []rune(text)
	if len(r) <= n {
		return text
	}
	return string(r[:n/4]) + "\n[… gekürzt …]\n" + string(r[len(r)-(n-n/4):])
}

// Sees reports whether the model for finding a solution can read pictures, and its name.
func (s *Service) Sees(ctx context.Context) (bool, string, error) {
	set, err := s.Store.Settings(ctx)
	model := set.AIModel
	if m := set.AITasks[store.AISolve].Model; m != "" {
		model = m
	}
	return s.Demo || ai.Sees(model), model, err
}

// Solve suggests how to solve a ticket, with what helped in similar ones. turns is what was said since
// the first suggestion, that one included; none for a new one.
func (s *Service) Solve(ctx context.Context, user int64, d *store.Detail, similar []store.Solved, turns []ai.Turn) (out *ai.Solution, err error) {
	job := Job{Task: store.AISolve, UserID: user, TicketID: d.ID}
	if s.Demo {
		step := *demoSteps[min(len(turns)/2, len(demoSteps)-1)]
		if out = &step; len(turns) > 0 && len(turns[len(turns)-1].Images)+len(turns[len(turns)-1].Files) > 0 {
			out.Message = "Dein Anhang ist angekommen. In der Demo liest ihn keine echte KI. " + out.Message
		}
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
	free := ai.MaxImages
	for _, t := range turns {
		free -= len(t.Images)
	}
	q.Images = s.pictures(d)
	q.Images = q.Images[:min(len(q.Images), max(free, 0))]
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
		if a.Kind != store.Visit {
			continue
		}
		dates = append(dates, fmt.Sprintf("%s, %s bis %s", a.Day, a.Start, a.End()))
	}
	q := Conversation(set, d)
	err = s.run(ctx, set, token, job, ai.SummaryPrompt(q, work(d), open, dates), func(answer string) (_ string, err error) {
		text, err = ai.ParseReply(answer, false)
		return "", err
	})
	return text, err
}
