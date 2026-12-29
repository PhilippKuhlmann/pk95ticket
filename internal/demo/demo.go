// Package demo fills an empty database with sample data.
package demo

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ssh"

	"pk95ticket/internal/ai"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/store"
	"pk95ticket/internal/worktime"
)

// The login of the demo, the same in all PK95 apps.
const (
	Login    = "demo"
	Password = "pk95-demo-2026"
)

//go:embed fehler.png
var screenshot []byte

// Seed writes the sample data. All names and addresses are examples.
func Seed(ctx context.Context, st *store.Store) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	var first error
	id := func(v int64, err error) int64 {
		if err != nil && first == nil {
			first = err
		}
		return v
	}
	ok := func(err error) { id(0, err) }

	max := id(st.AddUser(ctx, store.User{Login: Login, Name: "Max Beispiel", Roles: []int64{store.RoleAdmin}, Active: true, Password: string(hash)}))
	anna := id(st.AddUser(ctx, store.User{Login: "anna", Name: "Anna Techniker", Roles: []int64{store.RoleTechnician}, Active: true, Password: string(hash)}))
	id(st.AddUser(ctx, store.User{Login: "dora", Name: "Dora Disposition", Roles: []int64{store.RoleDispatcher}, Active: true, Password: string(hash)}))
	id(st.AddUser(ctx, store.User{Login: "arne", Name: "Arne Abrechnung", Roles: []int64{store.RoleBilling}, Active: true, Password: string(hash)}))

	set, err := st.Settings(ctx)
	ok(err)
	set.Company, set.CompanyAddress, set.CompanyContact = "Beispiel IT-Service", "Musterweg 1\n12345 Musterstadt", "Tel. 030 5550100\nsupport@example.com"
	set.Grouping, set.Signature = "day", "Mit freundlichen Grüßen\nBeispiel IT-Service\nTel. 030 5550100"
	set.MapOn, set.MapMail = true, "support@example.com"
	set.SLAOn, set.PortalOn, set.PortalText = true, true, "In dringenden Fällen rufen Sie uns bitte an: 030 5550100"
	// a copy of the backups outside, as it looks when it works; the demo never connects
	key, _, err := ed25519.GenerateKey(rand.Reader)
	ok(err)
	if public, err := ssh.NewPublicKey(key); err != nil {
		ok(err)
	} else {
		set.OutsideOn, set.OutsideHost, set.OutsideUser, set.OutsideKey = true, "nas.example.com", "ticket", strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public)))
	}
	ok(st.SetSecret(ctx, store.OutsidePassword, "demo"))
	ok(st.SetSecret(ctx, store.OutsideCipher, "demo"))
	ok(st.SaveSettings(ctx, set))

	muster := id(st.SaveCustomer(ctx, store.Customer{Name: "Muster GmbH", Number: "K-1001", Contact: "Erika Muster", Email: "erika@muster.example", Phone: "030 5550110",
		Street: "Industriestraße 12", Zip: "12345", City: "Musterstadt", MailMatch: "muster.example", Quota: 15 * 60, QuotaPeriod: "month"}))
	praxis := id(st.SaveCustomer(ctx, store.Customer{Name: "Praxis Dr. Sommer", Number: "K-1002", Contact: "Petra Klein", Email: "empfang@praxis-sommer.example", Phone: "030 5550120",
		Street: "Am Markt 3", Zip: "12345", City: "Musterstadt", MailMatch: "praxis-sommer.example", Interval: 5, Grouping: "entry", Note: "Vertrag: 5-Minuten-Takt",
		Quota: 30, QuotaPeriod: "month", SLA: &store.SLA{Minutes: map[string]int{"urgent": 30, "high": 120, "normal": 240}, Always: true}}))
	bau := id(st.SaveCustomer(ctx, store.Customer{Name: "Bauer Bau KG", Number: "K-1003", Contact: "Jonas Bauer", Email: "jonas@bauer-bau.example", Phone: "030 5550130",
		Street: "Ziegelhof 7", Zip: "12349", City: "Musterstadt", MailMatch: "bauer-bau.example"}))

	for _, p := range []store.Person{
		{CustomerID: muster, Name: "Klaus Lager", Role: "Lagerleitung", Phone: "030 5550112"},
		{CustomerID: muster, Name: "Sabine Zahl", Role: "Buchhaltung", Phone: "030 5550113", Email: "buchhaltung@muster.example"},
		{CustomerID: praxis, Name: "Dr. Sommer", Role: "Praxisinhaber", Phone: "030 5550122"},
	} {
		id(st.SavePerson(ctx, p))
	}

	remote := id(st.SaveService(ctx, store.Service{Name: "Fernwartung", Unit: "hour"}))
	onsite := id(st.SaveService(ctx, store.Service{Name: "Techniker vor Ort", Unit: "hour"}))
	id(st.SaveService(ctx, store.Service{Name: "Projektarbeit", Unit: "hour", Interval: 60}))
	trip := id(st.SaveService(ctx, store.Service{Name: "Anfahrt Stadtgebiet", Unit: "flat"}))

	articles := map[string]int64{}
	for _, m := range []store.Material{
		{Number: "NW-1001", Name: "Patchkabel Cat6a 2 m", Unit: "Stk."},
		{Number: "NW-1002", Name: "Patchkabel Cat6a 5 m", Unit: "Stk."},
		{Number: "NW-2001", Name: "Switch 8-Port PoE", Unit: "Stk."},
		{Number: "NW-2010", Name: "WLAN Access Point Wi-Fi 6", Unit: "Stk."},
		{Number: "NW-3000", Name: "Verlegekabel Cat7", Unit: "m"},
		{Number: "PC-1001", Name: "SSD 1 TB NVMe", Unit: "Stk."},
		{Number: "PC-1002", Name: "Arbeitsspeicher 16 GB DDR5", Unit: "Stk."},
		{Number: "PC-2001", Name: "Dockingstation USB-C", Unit: "Stk."},
		{Number: "DR-1001", Name: "Toner schwarz", Unit: "Stk."},
	} {
		articles[m.Number] = id(st.SaveMaterial(ctx, m))
	}

	now := time.Now()
	day := func(back int) string { return now.AddDate(0, 0, -back).Format(time.DateOnly) }
	service := func(ticket, service int64, name string) store.Position {
		return store.Position{TicketID: ticket, ServiceID: service, Name: name, Unit: "hour", Billable: true}
	}
	record := func(p store.Position, user int64, back int, start string, minutes int, note string) {
		id(st.SaveTime(ctx, store.Time{UserID: user, Day: day(back), Start: start, Minutes: minutes, Note: note, Billable: true}, p, "Max Beispiel"))
	}

	t := id(st.AddTicket(ctx, store.Ticket{CustomerID: muster, Title: "WLAN im Lager bricht ab", Status: "open", Priority: "high", AssigneeID: max, Contact: "Erika Muster",
		Email: "erika@muster.example", Phone: "030 5550110", Due: day(-1), Source: "app", Accepted: true,
		Description: "Die Handscanner im Lager verlieren mehrmals am Tag die Verbindung.\n- Betroffen: Halle 2, Regale 10 bis 20\n- Seit dem Umbau der Regale"}, "Max Beispiel"))
	p := service(t, onsite, "Techniker vor Ort")
	p.ID = id(st.SavePosition(ctx, p))
	record(p, max, 1, "09:10", 70, "Ausleuchtung gemessen, Funkloch zwischen Regal 12 und 18")
	record(p, max, 1, "10:45", 25, "Montageort mit Frau Muster abgestimmt")
	record(p, max, 0, "08:30", 55, "Access Point montiert und eingebunden")
	id(st.SavePosition(ctx, store.Position{TicketID: t, ServiceID: trip, Name: "Anfahrt Stadtgebiet", Unit: "flat", Quantity: 2000, Billable: true}))
	id(st.SaveTicketMaterial(ctx, store.TicketMaterial{TicketID: t, MaterialID: articles["NW-2010"], Number: "NW-2010", Name: "WLAN Access Point Wi-Fi 6", Unit: "Stk.", Quantity: 1000, Note: "Halle 2, Säule 15", Billable: true}))
	id(st.SaveTicketMaterial(ctx, store.TicketMaterial{TicketID: t, MaterialID: articles["NW-3000"], Number: "NW-3000", Name: "Verlegekabel Cat7", Unit: "m", Quantity: 32500, Billable: true}))
	ok(st.AddNote(ctx, t, "Max Beispiel", "Kabelweg über die Deckentrasse ist mit dem Hausmeister geklärt."))

	t = id(st.AddTicket(ctx, store.Ticket{CustomerID: praxis, Title: "Neuer Arbeitsplatz am Empfang", Status: "waiting", Priority: "normal", AssigneeID: anna, Contact: "Petra Klein",
		Email: "empfang@praxis-sommer.example", Due: day(-6), Source: "app", Accepted: true, Description: "Zweiter Arbeitsplatz am Empfang mit Zugriff auf das Praxisprogramm.\n- Netzwerkdose ist vorhanden"}, "Anna Techniker"))
	record(service(t, remote, "Fernwartung"), anna, 2, "14:05", 18, "Benutzer angelegt, Lizenz bestellt")

	t = id(st.AddTicket(ctx, store.Ticket{CustomerID: bau, Title: "SSD im Notebook der Bauleitung getauscht", Status: "open", Priority: "normal", AssigneeID: anna, Contact: "Jonas Bauer",
		Email: "jonas@bauer-bau.example", Source: "app", Accepted: true, Description: "Notebook startet sehr langsam, SMART-Werte der SSD sind auffällig."}, "Anna Techniker"))
	record(service(t, onsite, "Techniker vor Ort"), anna, 3, "13:00", 95, "Daten übernommen, SSD getauscht, getestet")
	id(st.SaveTicketMaterial(ctx, store.TicketMaterial{TicketID: t, MaterialID: articles["PC-1001"], Number: "PC-1001", Name: "SSD 1 TB NVMe", Unit: "Stk.", Quantity: 1000, Billable: true}))
	if d, err := st.Ticket(ctx, t); err != nil {
		ok(err)
	} else {
		d.Status = "done"
		ok(st.UpdateTicket(ctx, *d, "Anna Techniker"))
	}

	t = id(st.AddTicket(ctx, store.Ticket{CustomerID: praxis, Title: "Praxisprogramm meldet: Datenbank nicht erreichbar", Status: "open", Priority: "high", AssigneeID: anna, Source: "app", Accepted: true,
		Description: "Nach dem Neustart des Servers findet das Praxisprogramm die Datenbank nicht."}, "Anna Techniker"))
	record(service(t, remote, "Fernwartung"), anna, 5, "08:10", 25, "Dienst der Datenbank war nicht gestartet, Starttyp auf automatisch gestellt")
	if d, err := st.Ticket(ctx, t); err != nil {
		ok(err)
	} else {
		d.Status = "done"
		ok(st.UpdateTicket(ctx, *d, "Anna Techniker"))
		ok(st.Judge(ctx, t, store.Decision{Charge: store.ChargeYes}, "Arne Abrechnung"))
		_, err := st.HandOver(ctx, []int64{t}, "ticket", "Arne Abrechnung")
		ok(err)
	}

	// two more done ones of the same customer, to join
	for i, v := range []struct {
		title, note string
		minutes     int
	}{{"Drucker im Büro neu verbunden", "Druckertreiber neu installiert und Testseite gedruckt", 12}, {"Kennwort für Bauleiter zurückgesetzt", "Kennwort zurückgesetzt, Anmeldung getestet", 7}} {
		t = id(st.AddTicket(ctx, store.Ticket{CustomerID: bau, Title: v.title, Status: "open", Priority: "normal", AssigneeID: anna, Source: "app", Accepted: true}, "Anna Techniker"))
		record(service(t, remote, "Fernwartung"), anna, 2-i, "09:30", v.minutes, v.note)
		if d, err := st.Ticket(ctx, t); err != nil {
			ok(err)
		} else {
			d.Status = "done"
			ok(st.UpdateTicket(ctx, *d, "Anna Techniker"))
			ok(st.Judge(ctx, t, store.Decision{Charge: store.ChargeYes}, "Arne Abrechnung"))
		}
	}
	for _, a := range []store.Appointment{{TicketID: 1, UserID: max, Day: day(-1), Start: "09:00", Minutes: 120, Note: "Restliche Access Points montieren"}, {TicketID: 2, UserID: anna, Day: day(-1), Start: "13:00", Minutes: 90, Note: "Arbeitsplatz aufbauen"},
		{TicketID: 1, UserID: anna, Day: day(-2), Start: "10:00", Minutes: 60, Note: "Messung wiederholen"}} {
		id(st.SaveAppointment(ctx, a, "Dora Disposition"))
	}

	// Mails: what the AI makes of them is written here, the demo asks nobody.
	raw := func(from, subject, id, text string, back time.Duration) store.Mail {
		msg := []byte("From: " + from + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + id + "@example.com>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + text)
		m, _ := inbox.Parse(msg, now.Add(-back))
		_, err := st.AddMail(ctx, m, msg, store.Cursor{Time: now.Unix()})
		ok(err)
		list, err := st.Mails(ctx, store.MailPending, 1)
		ok(err)
		if len(list) == 1 {
			return list[0]
		}
		return m
	}
	m := raw("Petra Klein <empfang@praxis-sommer.example>\r\nCc: Jana Labor <labor@praxis-sommer.example>", "Hilfe!!", "demo-1",
		"Guten Morgen,\n\nseit heute früh kommen wir alle nicht mehr ins Praxisprogramm. Es kommt die Meldung \"Datenbank nicht erreichbar\". Das Wartezimmer ist voll!\n\nBitte dringend zurückrufen: 030 5550121\n\nPetra Klein\nPraxis Dr. Sommer", 40*time.Minute)
	id(st.MailToTicket(ctx, &m, store.Ticket{CustomerID: praxis, Title: "Praxisprogramm: Datenbank nicht erreichbar, alle Arbeitsplätze betroffen", Status: "new", Priority: "urgent",
		Contact: "Petra Klein", Phone: "030 5550121", Email: m.FromEmail, Source: "ai",
		Description: "Kein Arbeitsplatz der Praxis kommt mehr in das Praxisprogramm.\n- Fehlermeldung im Screenshot: „Datenbank nicht erreichbar“, Server SRV-PRAXIS, Port 5432, Fehlercode DB-1042\n- Seit heute früh\n- Wartezimmer ist voll, Rückruf dringend erbeten"}, []store.Position{{ServiceID: remote, Name: "Fernwartung", Unit: "hour", Note: "Datenbank des Praxisprogramms prüfen", Billable: true}}, []store.Upload{inbox.Upload("Fehlermeldung.png", "image/png", screenshot)}, "Von der KI aus einer E-Mail angelegt"))
	m = raw("Sven Neu <sven@neukunde.example>", "Frage Backup", "demo-2",
		"Hallo,\n\nwir sind auf der Suche nach jemandem, der sich unsere Datensicherung ansieht. Haben Sie im Januar Zeit?\n\nGruß\nSven Neu", 3*time.Hour)
	id(st.MailToTicket(ctx, &m, store.Ticket{Title: "Anfrage: Datensicherung prüfen lassen", Status: "new", Priority: "low", Contact: "Sven Neu", Email: m.FromEmail, Source: "ai",
		Description: "Interessent sucht jemanden, der die vorhandene Datensicherung prüft.\n- Wunschtermin: im Januar"}, []store.Position{{ServiceID: onsite, Name: "Techniker vor Ort", Unit: "hour", Note: "Vorhandene Datensicherung prüfen", Billable: true}}, nil, "Von der KI aus einer E-Mail angelegt"))
	ok(st.EndFollowUp(ctx, store.FollowUp{MailID: m.ID, TicketID: 8}, &store.Suggestion{To: "sven@neukunde.example", Missing: "Was gesichert wird und womit\nWie viele Server und Arbeitsplätze\nPassende Tage im Januar",
		Text: "Guten Tag Herr Neu,\n\nvielen Dank für Ihre Anfrage. Gern sehen wir uns Ihre Datensicherung an. Damit wir uns vorbereiten können, brauchen wir noch ein paar Angaben:\n\n- Welche Daten werden heute gesichert, und mit welchem Programm oder Gerät?\n- Wie viele Server und Arbeitsplätze gibt es bei Ihnen?\n- An welchen Tagen im Januar passt es Ihnen am besten?"}, ""))
	ok(st.EndFollowUp(ctx, store.FollowUp{MailID: 1, TicketID: 7}, nil, "Keine Rückfrage nötig: Fehlermeldung, Server und Rückrufnummer stehen in der E-Mail und im Screenshot."))
	m = raw("Toner Discount <news@toner.example>", "Nur heute: 30 % auf alle Toner", "demo-3", "Jetzt zugreifen! Alle Toner 30 % günstiger.", 5*time.Hour)
	ok(st.IgnoreMail(ctx, m.ID, "Von der KI als Werbung aussortiert"))

	// contracts and the portal
	id(st.SavePlan(ctx, store.Plan{CustomerID: praxis, Title: "Monatliche Serverwartung", Priority: "normal", AssigneeID: anna, ServiceID: remote, Unit: "month", Step: 1, Next: day(-5), Lead: 7, Active: true,
		Description: "Wartung laut Vertrag, außerhalb der Sprechzeiten.", Checklist: "Updates einspielen\nDatensicherung zurückspielen und prüfen\nFreien Speicherplatz prüfen\nEreignisanzeige durchsehen"}))
	id(st.SavePlan(ctx, store.Plan{CustomerID: muster, Title: "Firewall prüfen und aktualisieren", Priority: "normal", AssigneeID: max, ServiceID: remote, Unit: "month", Step: 3, Next: day(-40), Lead: 14, Active: true,
		Checklist: "Firmware aktualisieren\nRegeln durchsehen\nVPN-Zugänge abgleichen"}))
	_, err = st.RunPlans(ctx)
	ok(err)
	if list, err := st.Tickets(ctx, store.Filter{Query: "Serverwartung"}); err != nil || len(list) != 1 {
		ok(err)
	} else if d, err := st.Detail(ctx, list[0].ID); err != nil {
		ok(err)
	} else {
		ok(st.SetTask(ctx, d.Checklist[0], true, "Anna Techniker"))
	}
	erika := id(st.SaveContact(ctx, store.Contact{CustomerID: muster, Name: "Erika Muster", Email: "erika@muster.example", Phone: "030 5550110", AllTickets: true}))
	ok(st.Invite(ctx, erika, "demo", now.Add(time.Hour)))
	k, err := st.AcceptInvite(ctx, "demo", string(hash))
	ok(err)
	if k != nil {
		t = id(st.PortalMessage(ctx, k, store.Ticket{Title: "Neuer Mitarbeiter ab Januar", Description: "Zum 15. Januar fängt Herr Beispiel im Einkauf an. Er braucht ein Notebook, ein Postfach und Zugriff auf die Warenwirtschaft.", Priority: "normal"},
			"Zum 15. Januar fängt Herr Beispiel im Einkauf an. Er braucht ein Notebook, ein Postfach und Zugriff auf die Warenwirtschaft.", nil))
		ok(st.AddSent(ctx, t, "demo-reply@example.com", "Dora Disposition", "An: erika@muster.example\n["+st.Number(ctx, t)+"] Neuer Mitarbeiter ab Januar\n\nGuten Tag Frau Muster,\n\ndas richten wir gern ein. Soll das Notebook eine Dockingstation bekommen?\n\n"+set.Signature, nil))
	}

	// what comes up often, and who is away
	id(st.SaveTemplate(ctx, store.Template{Name: "Neuer Mitarbeiter", Title: "Neuen Arbeitsplatz einrichten für ", Priority: "normal", ServiceID: onsite, Description: "Name:\nAbteilung:\nErster Tag:",
		Checklist: "Benutzer anlegen\nPostfach einrichten\nNotebook vorbereiten\nZugriffe freigeben\nEinweisung vor Ort"}))
	id(st.SaveTemplate(ctx, store.Template{Name: "Drucker einrichten", Title: "Drucker einrichten: ", Priority: "low", ServiceID: remote, Checklist: "Treiber installieren\nTestseite drucken"}))
	id(st.SaveSnippet(ctx, store.Snippet{Name: "Fernwartung vorbereiten", Text: "Guten Tag {Kontakt},\n\nfür die Fernwartung zu {Ticket} brauchen wir kurz Zugriff auf den betroffenen Computer. Bitte starten Sie dort unser Fernwartungsprogramm und nennen Sie uns die angezeigte ID am Telefon."}))
	id(st.SaveSnippet(ctx, store.Snippet{Name: "Erledigt, bitte prüfen", Text: "Guten Tag {Kontakt},\n\nwir haben „{Titel}“ erledigt. Bitte prüfen Sie kurz, ob alles funktioniert, und antworten Sie einfach auf diese E-Mail, wenn noch etwas fehlt."}))
	ok(st.AddLink(ctx, 4, 7))
	id(st.SaveAbsence(ctx, store.Absence{UserID: anna, From: day(-4), To: day(-8), Kind: "vacation"}))
	if k != nil {
		if dates, err := st.Appointments(ctx, day(-1), day(-1), max); err == nil && len(dates) == 1 {
			ok(st.AnswerAppointment(ctx, k, dates[0].TicketID, dates[0].ID, store.AnswerYes, ""))
		}
	}

	// somebody is addressed, a customer does not answer, a ticket rests, and a time is missing
	_, err = st.AddNoteTo(ctx, 1, store.User{ID: anna, Name: "Anna Techniker"}, "@Max Die Messung in Halle 2 ist fertig, die Werte liegen im Büro. Bestellst du den zweiten Access Point?")
	ok(err)
	ok(st.AddSent(ctx, 2, "demo-ask@example.com", "Anna Techniker", "An: empfang@praxis-sommer.example\n["+st.Number(ctx, 2)+"] Neuer Arbeitsplatz am Empfang\n\nGuten Tag Frau Klein,\n\nwelcher Drucker soll am neuen Arbeitsplatz der Standard sein, der am Empfang oder der im Büro?\n\n"+set.Signature, nil))
	if due, err := st.Reminders(ctx, 0); err != nil || len(due) == 0 {
		ok(err)
	} else {
		ok(st.EndReminder(ctx, due[0], "Guten Tag Frau Klein,\n\nfür den neuen Arbeitsplatz am Empfang fehlt uns noch eine kurze Antwort: Welcher Drucker soll dort der Standard sein, der am Empfang oder der im Büro?\n\nDanach können wir den Arbeitsplatz fertig einrichten.", ""))
	}
	t = id(st.AddTicket(ctx, store.Ticket{CustomerID: bau, Title: "Firewall im Büro tauschen", Status: "waiting", Priority: "normal", AssigneeID: max, Contact: "Jonas Bauer", Email: "jonas@bauer-bau.example", Source: "app", Accepted: true,
		Description: "Die alte Firewall bekommt keine Updates mehr. Das neue Gerät ist bestellt."}, "Max Beispiel"))
	ok(st.Snooze(ctx, t, day(-9), "Gerät ist bestellt, kommt Anfang der Woche", "Max Beispiel"))
	id(st.SaveAppointment(ctx, store.Appointment{TicketID: 1, UserID: max, Day: day(3), Start: "13:00", Minutes: 45, Note: "Besichtigung der Halle"}, "Dora Disposition"))

	// a larger job, and the ways to the customers
	server := id(st.SaveProject(ctx, store.Project{CustomerID: muster, Title: "Neuer Server", Description: "Der alte Server fällt Ende Januar aus der Wartung. Umstellung an einem Wochenende, damit niemand warten muss.", LeadID: max, Due: day(-30)}))
	steps, err := st.AddProjectTickets(ctx, server, []store.Ticket{
		{Title: "Server bestellen und vorbereiten", Status: "open", Priority: "normal", AssigneeID: max, Planned: 120, Accepted: true},
		{Title: "Server einrichten", Status: "open", Priority: "normal", AssigneeID: anna, Planned: 360, Accepted: true},
		{Title: "Datenübernahme", Status: "new", Priority: "normal", AssigneeID: anna, Planned: 480, Accepted: true},
		{Title: "Arbeitsplätze umstellen", Status: "new", Priority: "normal", Planned: 240, AssigneeID: max, Accepted: true},
	}, remote, "Dora Disposition")
	ok(err)
	if len(steps) == 4 {
		for i, w := range []struct {
			back, minutes int
			start, note   string
		}{{4, 105, "10:00", "Server ausgewählt, bestellt und Lieferung geprüft"}, {1, 300, "13:00", "Betriebssystem installiert, Netzwerk und Rollen eingerichtet"}} {
			d, err := st.Detail(ctx, steps[i])
			if err != nil || len(d.Positions) == 0 {
				ok(err)
				continue
			}
			record(d.Positions[0], []int64{max, anna}[i], w.back, w.start, w.minutes, w.note)
			if i == 0 {
				d.Status = "done"
				ok(st.UpdateTicket(ctx, d.Ticket, "Max Beispiel"))
				ok(st.Judge(ctx, steps[i], store.Decision{Charge: store.ChargeYes}, "Arne Abrechnung"))
			}
		}
		ok(st.Sequence(ctx, server, steps[1:], false, "Dora Disposition"))
		id(st.SaveAppointment(ctx, store.Appointment{Kind: store.Work, TicketID: steps[1], UserID: anna, Day: day(-1), Start: "08:00", Minutes: 60, Note: "Rest der Einrichtung"}, "Anna Techniker"))
		id(st.SaveAppointment(ctx, store.Appointment{Kind: store.Work, TicketID: steps[3], UserID: max, Day: day(-2), Start: "09:00", Minutes: 240}, "Dora Disposition"))
	}
	// when they work, and a day in the office
	early := worktime.Shift{From: "08:00", To: "17:00", BreakFrom: "12:00", BreakTo: "12:30"}
	for _, u := range []int64{max, anna} {
		ok(st.SetHours(ctx, u, store.Week{early, early, early, early, {From: "08:00", To: "14:00"}}))
	}
	id(st.SaveOtherTime(ctx, store.OtherTime{UserID: max, Day: day(1), Start: "08:00", Minutes: 60, Note: "Besprechung", Work: true}))
	// what was done yesterday, and forgotten to write down
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, now.Location()).AddDate(0, 0, -1)
	ok(st.SetOutsideState(ctx, store.OutsideState{Name: "pk95ticket-" + yesterday.Format("20060102") + "-020007.zip", Size: 48_317_952, At: yesterday.Add(-7*time.Hour + 2*time.Minute).Unix()}))
	for _, v := range []struct {
		after  time.Duration
		ticket int64
		text   string
	}{{75 * time.Minute, 1, "Access Point im Lager neu gestartet, Empfang ist wieder da."}, {100 * time.Minute, 1, "Zweiter Access Point ist bestellt."}, {5*time.Hour + 20*time.Minute, 5, "Mit dem Hersteller telefoniert, Rückruf morgen."}} {
		ok(st.AsOf(yesterday.Add(v.after), func() error { return st.AddNote(ctx, v.ticket, "Max Beispiel", v.text) }))
	}
	// the same trouble for the third time, filters with a name, and a ticket in the trash
	for i, title := range []string{"WLAN im Lager bricht ab", "WLAN im Lager sehr langsam, Scanner verlieren die Verbindung"} {
		ok(st.AsOf(now.AddDate(0, 0, []int{-41, -19}[i]), func() error {
			t, err := st.AddTicket(ctx, store.Ticket{CustomerID: muster, Title: title, Description: "Die Handscanner im Lager verlieren das WLAN.", Status: "done", Priority: "normal", AssigneeID: anna, Contact: "Erika Muster", Source: "app", Accepted: true}, "Anna Techniker")
			if err != nil {
				return err
			}
			return st.Judge(ctx, t, store.Decision{Charge: store.ChargeNo, Note: "Kulanz"}, "Arne Abrechnung")
		}))
	}
	id(st.SaveView(ctx, store.View{UserID: max, Name: "Dringend ohne Techniker", Query: "assignee=-1&priority=urgent", Shared: true}))
	id(st.SaveView(ctx, store.View{UserID: max, Name: "Praxis Sommer, alles", Query: fmt.Sprintf("customer=%d&state=all", praxis)}))
	ok(st.DeleteTicket(ctx, id(st.AddTicket(ctx, store.Ticket{CustomerID: muster, Title: "Tastatur klemmt", Status: "new", Priority: "low", Source: "app", Accepted: true}, "Max Beispiel")), "Max Beispiel"))
	ok(seedRoads(ctx, st, "Musterweg 1, 12345 Musterstadt", []string{"Industriestraße 12, 12345 Musterstadt", "Am Markt 3, 12345 Musterstadt", "Ziegelhof 7, 12349 Musterstadt"}))

	// the calls behind these mails
	prices := set.AIPrices
	for i, u := range []ai.Usage{{Input: 912, Output: 164}, {Input: 868, Cached: 512, Output: 131}, {Input: 840, Cached: 512, Output: 58}} {
		mail, err := st.Mail(ctx, int64(i+1))
		if err != nil {
			return err
		}
		p := ai.TicketPrompt(ai.Mail{From: mail.FromName, Subject: mail.Subject, Text: mail.Text, Received: time.Unix(mail.Received, 0), Services: []string{"Fernwartung", "Techniker vor Ort", "Projektarbeit"}}).With("", "", "")
		answer := []string{
			`{"is_request":true,"title":"Praxisprogramm: Datenbank nicht erreichbar, alle Arbeitsplätze betroffen","description":"Kein Arbeitsplatz der Praxis kommt mehr in das Praxisprogramm.","priority":"urgent","contact":"Petra Klein","phone":"030 5550121","due":"","services":[{"number":1,"note":"Datenbank des Praxisprogramms prüfen"}]}`,
			`{"is_request":true,"title":"Anfrage: Datensicherung prüfen lassen","description":"Interessent sucht jemanden, der die vorhandene Datensicherung prüft.","priority":"low","contact":"Sven Neu","phone":"","due":"","services":[{"number":2,"note":"Vorhandene Datensicherung prüfen"}]}`,
			`{"is_request":false,"title":"","description":"","priority":"low","contact":"","phone":"","due":"","services":[]}`}[i]
		ok(st.AddAICall(ctx, store.AICall{Task: store.AIMail, Model: set.AIModel, MailID: int64(i + 1), Result: []string{"", "", "Als Werbung erkannt"}[i],
			Text: &store.AIText{Rules: p.System, Question: p.User, Images: []int{1, 0, 0}[i], Answer: answer}, Input: u.Input, Cached: u.Cached, Output: u.Output,
			Duration: int64(1100 + 250*i), Cost: assist.Cost(prices, set.AIModel, u)}))
	}
	return first
}
