# PK95 Ticket

Ticketsystem für IT-Dienstleister, im Büro und auf dem Handy beim Kunden: vom Anruf oder der E-Mail über Zeiten,
Leistungen und Material bis zum unterschriebenen Arbeitsbericht und zur Übergabe an dein Abrechnungssystem. Ein einziges Go-Programm mit
SQLite, Oberfläche im PK95-Design.

## Funktionen

- **Tickets** mit Kunde, Priorität, Zuständigem, Termin, Notizen und Dateien.
- **Leistungen und Zeiten:** Ein Ticket hat beliebig viele Leistungen, nach Zeit oder als Pauschale. Zeiten trägst du
  am Ticket ein oder zentral unter „Zeiten“. Für Kleinigkeiten gibst du sie gleich beim Hinzufügen der Leistung mit an,
  eine oder mehrere.
- **Abrechnungstakt:** minutengenau, 5, 10, 15, 30 Minuten oder volle Stunde, siehe unten.
- **Material** aus der eigenen Datenbank (CSV-Import) oder frei eingetragen.
- **Arbeitsbericht** mit Unterschrift auf dem Handy oder Tablet, zum Drucken oder als PDF. Der unterschriebene Stand
  bleibt, wie er war.
- **Rollen:** Techniker, Disposition, Abrechnung und Administrator, oder eigene aus einzelnen Rechten, siehe unten.
- **Disposition:** was hereinkommt, prüfen und annehmen, Personen zuordnen, Termine mit Kunden im **Einsatzplan**.
- **Abrechnung:** je Ticket entscheiden, was berechnet wird, Tickets eines Kunden zusammenfassen und als CSV übergeben.
  PK95 Ticket kennt nur Zeiten und Mengen, kein Geld: Preise und Rechnungen macht dein anderes System.
- **Verträge:** Wartungspläne legen ihre Tickets von selbst an, mit Checkliste zum Abhaken. Stundenkontingente je Kunde
  zeigen, wie viel verbraucht ist.
- **Reaktionszeiten** je Priorität und Kunde, gerechnet nach Geschäftszeiten, mit Warnung vor dem Ablauf. **Auswertung**
  je Kunde, Person und Monat.
- **Kundenportal:** Kunden schreiben Anliegen, sehen den Stand und antworten, mit eigenem Zugang.
- **Kundenseite** fürs Telefonat: alles Offene, Termine, Kontakt und Kontingent auf einen Blick. Im Ticket steht rechts, was
  bei diesem Kunden sonst noch offen ist; ein Klick übernimmt es oder startet dort die Stoppuhr.
- **Mein Tag:** Termine, was zuerst dran ist, Erwähnungen und fehlende Zeiten. Techniker beginnen damit, alle anderen mit der
  Übersicht.
  Unter „Anpassen“ baut sich jeder sein eigenes Dashboard: Kacheln frei platzieren, an der Ecke auf jede Breite und Höhe ziehen, ausblenden
  und eigene dazunehmen, als große Zahl (zum Beispiel offene Tickets) oder als Liste, mit eigenem Filter, Namen und eigener Farbe. Auf Wunsch
  beginnt man nach dem Anmelden dort. Am Handy stehen die Kacheln untereinander.
- **Projekte** wie „Neuer Server“ mit eigenen Tickets darunter: Fortschritt, geplanter und gebrauchter Aufwand, Reihenfolge.
  Ein Ticket kann auf andere warten: Es ruht, bis sie erledigt sind, und ist dann von selbst dran.
  Ein Projekt lässt sich als Vorlage für das nächste kopieren.
- **Zeit einplanen:** Disposition oder Techniker legen den Aufwand eines Tickets fest und reservieren dafür Zeit im
  Einsatzplan. Die App schlägt freie Zeiten vor, lange Arbeiten verteilt sie auf mehrere Tage.
- **Arbeitszeiten und Lücken:** Für jeden Benutzer stehen Beginn, Ende und Pause je Wochentag fest, eingetragen im Einsatzplan unter
  „Arbeitszeiten“ (Disposition oder Administrator). Der Einsatzplan zeigt
  in einem Kalender, was geplant und was erfasst ist, und markiert, was noch fehlt. Jeder sieht zuerst seine eigene Woche. Ein Klick trägt die Zeit nach, auch gleich mit einem neuen Ticket; Büro oder Besprechung
  lassen sich ohne Ticket festhalten. Die Lücken anderer sieht nur, wer die Abrechnung prüft.
  Hast du in einer Lücke etwas in einem Ticket gemacht, schlägt die App es vor. Solche Vorschläge sieht jeder nur für sich selbst.
- **Verschieben mit der Maus:** Termine und eingeplante Zeiten im Einsatzplan auf eine andere Uhrzeit, einen anderen Tag oder auf den Namen
  eines Kollegen ziehen. Am Handy geht es über „Ändern“.
- **Arbeitszeit im Monat** (Zeiten → Monat): Soll, gearbeitet, mehr oder weniger, Urlaub und Lücken je Tag, als PDF und CSV. Jeder sieht sich
  selbst, alle anderen sieht nur, wer die Abrechnung prüft.
- **Eigene Ansichten:** Filter der Ticketliste unter einem Namen speichern, auf Wunsch für alle Kollegen.
- **Wiederkehrende Probleme:** Kommt ein Kunde zum dritten Mal in 60 Tagen mit demselben Anliegen, steht das im Ticket.
- **Monatsbericht** auf der Kundenseite: neue und erledigte Anliegen, Zeiten und Kontingent zum Speichern als PDF. Verborgene Tickets und
  interne Notizen stehen nicht darin.
- **Papierkorb** (Administrator): Gelöschte Tickets lassen sich 30 Tage lang mit allem zurückholen, danach sind sie endgültig weg. Was die KI zu
  einem Ticket gefragt wurde, wird sofort gelöscht.
- **Einrichtung** (Einstellungen → Einrichtung): was noch fehlt, mit dem Weg dorthin.
- **Fahrweg** im Ticket: Strecke, Dauer und Karte ab dem Büro, dazu wann es loszufahren gilt. „Losfahren“ und „Angekommen“
  erfassen die Fahrzeit, siehe unten.
- **Anruf annehmen:** Ein Knopf startet die Uhr, du tippst Stichworte mit. Die KI macht daraus ein Ticket mit Zeit, das du
  vor dem Anlegen prüfst. Gehört der Anruf zu einem offenen Ticket, kommt er dort hinein.
- **Suche über alles** (Taste `/`): Tickets, Verlauf, E-Mails, Gespräche mit der KI, Tätigkeiten, Dateinamen und Kunden.
- **Wiedervorlage:** Ein Ticket ruht bis zu einem Tag und ist dann von selbst wieder dran, oder sobald sich der Kunde
  meldet. Eine Reaktionszeit läuft weiter.
- **Nachfassen:** Antwortet ein Kunde tagelang nicht, legt die KI eine Erinnerung ins Ticket. Du schickst sie ab.
- **Kollegen erwähnen:** `@Anna` in einer Notiz gibt Anna Bescheid.
- **Schneller arbeiten:** doppelte Tickets zusammenführen, Tickets verknüpfen, mehrere auf einmal ändern. Ticketvorlagen
  mit Leistung und Checkliste, Textbausteine für Antworten.
- **Einsatzplan als Kalender-Abo** auf Handy und Computer, mit Urlaub und Abwesenheiten. Termine gehen als Kalenderdatei
  mit in die E-Mail, im Portal sagen Kunden zu oder wünschen einen anderen.
- **Hilfe der KI** auf Knopfdruck: Im Chatfenster grenzt sie den Fehler mit dir ein, eine Frage nach der anderen, einfache
  Dinge zuerst. Screenshots, Fotos und Protokolldateien hängst du dort an oder fügst sie ein. Dabei nutzt sie, was in ähnlichen Tickets geholfen hat. Danach
  steht eine Kurzfassung im Verlauf; was das Problem gelöst hat, hakst du an. Lange Tickets fasst sie zusammen.
  Beides steht danach als „KI“ gekennzeichnet im Verlauf und lässt sich dort löschen. Kunden sehen es nicht.
- **Support-Postfach:** Neue E-Mails holt PK95 Ticket per IMAP oder aus Microsoft 365 ab, eine KI macht daraus von selbst Tickets.
- **Antworten** an den Kunden direkt an der Nachricht im Verlauf. Fehlen Angaben, legt die KI von selbst eine fertige
  Rückfrage bereit; fehlt nichts, steht der Grund im Verlauf. Verschickt wird nur, was du selbst abschickst.
- **Benachrichtigungen** aufs Handy über Telegram oder ntfy: neues Ticket, Antwort eines Kunden, Wiedervorlage, Erwähnung,
  Probleme mit Postfach oder Sicherung.
- **Ansprechpartner:** beliebig viele je Kunde. Im Ticket wechselst du mit einem Klick auf den Namen, Telefon und E-Mail kommen mit.
- **Ticketnummern** sehen aus, wie du willst, auf Wunsch mit Datum: **Einstellungen → Allgemein → Ticketnummer**, zum Beispiel
  `T-20261229-01`. Vorhandene Tickets behalten ihre Nummer, keine wird zweimal vergeben.
- **Stoppuhren:** eine je Ticket, mit Pause. Startest du die nächste, pausiert die andere; mehrere gleichzeitig erlaubst du unter
  **Einstellungen → Allgemein → Ablauf**. Beim Beenden speicherst du die Zeit oder verwirfst sie. Nach einer Pause werden es
  mehrere Zeiten in derselben Leistung, jede mit Von und Bis.
- **Ähnliche Tickets** zeigen, wie ein Problem früher gelöst wurde; gesucht wird nur auf deinem Server.
- **PK95 Monitoring:** Störungen werden von selbst zu Tickets, siehe unten.
- **Anmeldung** mit Passwort oder Passkey, auf Wunsch nur noch mit Passkey. **Sicherung** jede Nacht.
- **KI-Protokoll:** jeder Aufruf mit Zweck, Ticket, Modell, Tokens und Kosten, mit Summen und als CSV. Frage und Antwort
  sind dort nachzulesen.

## Fahrweg und Datenschutz

Voreingestellt sind die Dienste, die auch openstreetmap.org benutzt, ohne Schlüssel: Adressen findet
[Nominatim](https://operations.osmfoundation.org/policies/nominatim/) der OpenStreetMap Foundation, den Weg rechnet der Server des
[FOSSGIS e. V.](https://www.fossgis.de/arbeitsgruppen/osm-server/nutzungsbedingungen/). **Lies die Regeln beider Dienste, bevor du sie einschaltest:**
Du bist für die Einhaltung verantwortlich.

- Nominatim erlaubt höchstens eine Anfrage je Sekunde, FOSSGIS im Schnitt zehn je Minute über alle Benutzer. Die App hält beides ein.
- Gewerbliche Nutzung ist nur als Nebensache erlaubt. Es gibt keine Garantie, und der Zugang kann jederzeit entzogen werden.
- Jede Anfrage nennt die App, die Adresse deiner Installation und deine E-Mail-Adresse für Rückfragen.
- Jeder Weg wird 180 Tage aufgehoben, eine unbekannte Adresse 14 Tage, und so lange nicht noch einmal gefragt.

Beide Server lassen sich in den Einstellungen gegen eigene tauschen. Stattdessen geht auch
[openrouteservice](https://openrouteservice.org) (HeiGIT, Heidelberg) mit einem kostenlosen Schlüssel.

An die Dienste gehen nur Anschriften und Koordinaten, keine Namen und nie der Standort eurer Leute. Personenbezogene Daten
verbieten sie alle: Setz deshalb bei Privatkunden das Häkchen „Privatkunde“ im Kundenformular. Die Karte lädt der Browser
direkt bei OpenStreetMap.

## Ausprobieren

```bash
make demo
```

Dann <http://localhost:8097> öffnen, Anmeldung `demo` / `pk95-demo-2026`. Das Kundenportal steht unter
<http://localhost:8097/portal>, Anmeldung `erika@muster.example`. Mit demselben Passwort zeigen `anna` (Techniker),
`dora` (Disposition) und `arne` (Abrechnung) die anderen Rollen. Die Demo beginnt bei jedem Start von vorn
und verbindet sich mit keinem Postfach, keiner KI und keinem Kartendienst; nur die Bilder der Karte kommen von OpenStreetMap.

## Betreiben

```bash
docker compose up -d --build
```

```bash
docker compose logs pk95ticket
```

Im Protokoll steht der Code, mit dem du im Browser den ersten Administrator anlegst. PK95 Ticket spricht nur HTTP:
Davor gehört ein Reverse-Proxy mit HTTPS, zum Beispiel PK95 Proxy.

| Variable | Standard | Bedeutung |
|---|---|---|
| `PK95TICKET_LISTEN` | `:8097` | Adresse und Port |
| `PK95TICKET_DATA_DIR` | `data`, im Container `/data` | Datenbank, Dateien, E-Mails und Schlüssel |
| `PK95TICKET_BACKUP_DIR` | `backups` im Datenordner | Ordner für die nächtlichen Sicherungen |
| `PK95_TRUSTED_PROXIES` | – | Adressen oder Netze des Reverse-Proxys, mit Komma getrennt. Nur von dort zählen `X-Forwarded-For` und `X-Forwarded-Proto` |
| `PK95_DEMO` | – | `1` = Demo mit Beispieldaten |
| `TZ` | im Container `Europe/Berlin` | Zeitzone |

**Passwort oder Passkeys verloren?** Ein Administrator setzt unter **Einstellungen → Benutzer** ein neues Passwort, dann
geht auch die Anmeldung mit Passwort wieder. Ist keiner mehr da, hilft auf dem Server, mit den Umgebungsvariablen des
Dienstes:

```bash
pk95ticket reset-login <Benutzername>
```

## Sicherung

Jede Nacht ab 2 Uhr schreibt PK95 Ticket alles in eine Datei: Datenbank, Dateien, E-Mails und `secret.key`, ohne die sich
die gespeicherten Passwörter nicht lesen lassen. Uhrzeit und Anzahl stehen unter **Einstellungen → Sicherung**. Die Datei
enthält alle Zugangsdaten, behandle sie wie ein Passwort.

**Kopie nach draußen:** Auf demselben Gerät schützt eine Sicherung nur vor Versehen. Unter **Einstellungen → Sicherung → Kopie nach
draußen** geht nach jeder Sicherung eine verschlüsselte Kopie per SFTP auf ein NAS oder eine Hetzner Storage Box.

- **Server bestätigen:** Beim ersten „Verbindung prüfen“ zeigt die App den Fingerabdruck des Servers. Erst nach deiner Bestätigung bekommt
  er das Passwort. Weist er sich später anders aus, bricht die App ab und meldet es.
- **Passwort der Sicherung:** Damit wird verschlüsselt, mindestens 12 Zeichen. Schreib es außerhalb von PK95 Ticket auf. Ohne dieses
  Passwort lässt sich keine Kopie öffnen.
- **Eigener Ordner:** Jede Installation braucht ihren eigenen. Dort werden nur die eigenen Kopien aufgeräumt, andere Dateien bleiben liegen.
- **Klappt es nicht,** kommt eine Benachrichtigung, danach versucht es die App jede Stunde wieder.

**Eine Kopie öffnen:** `pk95ticket decrypt pk95ticket-20260101-020007.zip.age` fragt nach dem Passwort und legt die Zip-Datei daneben. Das Format
ist [age](https://age-encryption.org), es geht also auch ohne PK95 Ticket: `age -d -o sicherung.zip pk95ticket-20260101-020007.zip.age`.

Ein Ordner eines anderen Geräts lässt sich auch einbinden und in `PK95TICKET_BACKUP_DIR` nennen. Läuft PK95 Ticket als systemd-Dienst mit `ProtectSystem=strict`, muss der Ordner dort zusätzlich
unter `ReadWritePaths=` stehen.

**Zurückspielen:** Dienst anhalten, den Datenordner beiseitelegen, die Datei in einen neuen Datenordner entpacken, dem
Benutzer des Dienstes geben und wieder starten.

## Rollen und Ablauf

| Rolle | Darf |
|---|---|
| Techniker | Tickets anlegen und bearbeiten, Leistungen aus der Liste auswählen, aber nicht ändern, eigene Zeiten eintragen, Tickets übernehmen, auch von Kollegen |
| Disposition | dazu den Eingang prüfen, Personen zuordnen, Priorität, Fälligkeit, Kundentermine, Postfach, Stammdaten |
| Abrechnung | entscheiden, was berechnet wird, Zeiten anderer berichtigen, zusammenfassen und übergeben, Stammdaten |
| Administrator | alles, dazu Einstellungen, KI, Benutzer und Rollen |

Jeder Benutzer kann mehrere Rollen haben. Unter **Einstellungen → Rollen** änderst du sie oder legst eigene an, zum
Beispiel getrennte für „Entscheiden“ und „Übergeben“. Administrator bleibt, wie er ist.

1. **Eingang:** Tickets aus E-Mail, Monitoring und von Technikern sind „ungeprüft“, bis die Disposition sie annimmt.
   Bearbeiten kann man sie trotzdem schon. Abschalten: Einstellungen → Allgemein → Ablauf.
2. **Verteilen:** Zuständigen festlegen, auf Wunsch gleich mit Termin. Ist jemand schon verplant, fragt PK95 Ticket nach.
3. **Bearbeiten:** Zeiten, Material, Bericht. Ob etwas berechnet wird, sehen und entscheiden Techniker nicht.
4. **Prüfen:** Ist das Ticket erledigt, entscheidet die Abrechnung: abrechenbar, nicht abrechenbar oder zurück an den
   Techniker, bei Bedarf Zeile für Zeile. Ändert sich danach etwas am Ticket, muss sie neu entscheiden.
5. **Übergeben:** Freigegebene Tickets eines Kunden werden ein Vorgang mit eigener Nummer (Ü-1001) und einer CSV-Datei.
   Gleiche Leistungen werden ein Posten: entweder die gerundeten Zeiten der Tickets zusammengezählt, oder erst alles
   zusammengezählt und dann einmal aufgerundet.

## Verträge, Reaktionszeiten und Kundenportal

**Wartungsplan** (Verträge): Kunde, Rhythmus, nächste Fälligkeit und Checkliste. Das Ticket entsteht so viele Tage vor der
Fälligkeit, wie du einstellst. War das Programm länger aus, entsteht je Plan ein Ticket und nicht eins für jeden
verpassten Termin.

**Kontingent** (Kunden → Kunde): Stunden je Monat, Quartal oder Jahr. Gezählt wird die eingetragene, berechenbare Zeit
ohne Aufrunden. Übriges geht nicht in den nächsten Zeitraum über.

**Reaktionszeit** (Einstellungen → Reaktionszeiten, anfangs aus): Gilt für Tickets, die danach entstehen. Als Reaktion zählt
eine Antwort an den Kunden, ein Termin oder dass jemand anfängt zu arbeiten. Bundesweite Feiertage sind frei, die der
Länder trägst du ein.

**Kundenportal** unter `/portal` (Einstellungen → Kundenportal, anfangs aus): Unter Kunden legst du mit dem Schlüssel fest, wer
hinein darf, und schickst einen Link. Er gilt sieben Tage und nur einmal. Wer sein Passwort vergisst, bekommt von euch
einen neuen Link, von selbst verschickt PK95 Ticket nichts.

| Kunden sehen | Kunden sehen nicht |
|---|---|
| Titel, Status, Termine | Tickets anderer Kunden und verborgene Tickets |
| Schriftwechsel mit ihnen, samt Anhängen | interne Notizen, Beschreibung, Checkliste, Kontingent |
| unterschriebene Arbeitsberichte | Schriftwechsel mit anderen, etwa Lieferanten |

Bevor du jemandem „Sieht alle Tickets des Kunden“ gibst, sieh die Titel der alten Tickets durch: Auch sie erscheinen dann.

## Zusammenführen und Kalender

**Zusammenführen** (im Ticket unter „Mehr“): Verlauf, Zeiten, Material, Dateien und Termine wandern in das andere Ticket. Das
leere bleibt unter seiner Nummer stehen und verweist darauf, Antworten auf die alte Nummer kommen im anderen an. Das geht nur
bei Tickets desselben Kunden und lässt sich nicht rückgängig machen.

**Kalender-Abo** (Einstellungen → Mein Konto): Jeder erstellt sich eine eigene Adresse. Wer sie kennt, sieht die Termine mit
Kundennamen und Adressen, sie gehört also in kein Rundschreiben. Eine neue Adresse macht die alte ungültig. Damit das Handy
sie unterwegs erreicht, muss PK95 Ticket aus dem Internet erreichbar sein.

## So wird die Zeit berechnet

Unter **Einstellungen → Allgemein** stehen Takt und Zusammenfassung für alle. Aufgerundet wird immer auf den vollen Takt.

- **Takt:** Hat der Kunde einen eigenen, gilt der. Sonst der Takt der Leistung, sonst der allgemeine.
- **Zusammenfassen** legt fest, was vor dem Aufrunden zusammengezählt wird. Ein Kunde kann davon abweichen.

Beispiel im 15-Minuten-Takt: Fernwartung am Montag 7 und 7 Minuten, am Dienstag 7 Minuten, dazu im selben Ticket eine
zweite Fernwartung mit 12 Minuten. Gearbeitet sind 33 Minuten.

| Zusammenfassen | Berechnet |
|---|---|
| Jede Zeit einzeln | 15 + 15 + 15 + 15 = 60 Minuten |
| Je Leistung und Tag | 15 + 15 + 15 = 45 Minuten |
| Je Leistung im Ticket | 30 + 15 = 45 Minuten |
| Gleiche Leistungen im ganzen Ticket | 45 Minuten |

Den Takt einer Leistung übernimmt das Ticket beim Hinzufügen; spätere Änderungen am Katalog lassen es in Ruhe.

**Zwei CSV-Dateien** gibt es für das andere System: unter **Abrechnung** je Übergabe die Posten mit der gerundeten Zeit,
Pauschalen und Material, unter **Zeiten** jede einzelne Zeit ungerundet mit Datum, Uhrzeit, Pause und Techniker.

## Postfach und KI einrichten

1. **Einstellungen → Postfach:** IMAP-Server, Benutzername und Passwort eintragen und „Verbindung prüfen“. Beim ersten
   Abruf bleibt liegen, was schon im Postfach ist. Liegt das Postfach bei
   Microsoft 365, siehe [unten](#postfach-bei-microsoft-365).
2. In der [Hetzner Console](https://console.hetzner.com/) im Projekt unter **Inference** ein Inference-Token anlegen.
   Ein niedriges Ausgabenlimit genügt.
3. **Einstellungen → KI:** Token eintragen, „KI testen“, einschalten.
4. **Kunden:** unter „Absender im Postfach“ die Domains der Kunden eintragen, dann ist der Kunde gleich zugeordnet.

Was mit einer E-Mail passiert:

- Antwortet sie auf eine E-Mail, aus der schon ein Ticket wurde, kommt sie in dieses Ticket und öffnet es wieder.
  Ebenso mit der Ticketnummer im Betreff, wenn der Absender zum Ticket oder zum Kunden gehört.
- Sonst schreibt die KI Titel, Beschreibung, Priorität, Ansprechpartner, Rückrufnummer und Termin. Die E-Mail selbst
  und ihre Anhänge stehen immer mit am Ticket.
- Dazu legt sie passende Leistungen aus deinem Katalog an, nur solche nach Zeit. Du trägst dann nur noch die Zeit ein.
  Eine Leistung ohne Zeit wird nicht übergeben.
- Werbung sortiert die KI aus (abschaltbar). Aussortiertes bleibt unter „Postfach“ sichtbar.
- Antwortet die KI nicht, folgen drei weitere Versuche in rund 20 Minuten. Danach wird die E-Mail ohne KI zum Ticket.

## Antworten verschicken

Unter **Einstellungen → Postfach → Antworten verschicken** den SMTP-Server eintragen. Danach lässt sich im Ticket unter
„Verlauf“ zwischen interner Notiz und Antwort an den Kunden wechseln. „KI-Entwurf“ macht aus Stichworten einen Text;
ohne Stichworte bestätigt er das Anliegen und fragt nach, was fehlt. Was die KI nicht weiß, steht als Platzhalter wie
[Termin] im Entwurf, und vor dem Senden fragt PK95 Ticket danach. Antwortet der Kunde, landet das wieder im Ticket.

Nach jeder E-Mail eines Kunden prüft die KI außerdem, ob Angaben fehlen. Wenn ja, steht im Ticket eine fertige Rückfrage:
abschicken, ändern oder verwerfen. In der Ticketliste erkennst du sie an „Rückfrage bereit“. Der Vorschlag verschwindet,
sobald jemand antwortet, der Kunde wieder schreibt oder das Ticket erledigt ist.

Eine Kopie steht im Verlauf, beim Versand über SMTP nicht im Gesendet-Ordner des Postfachs.

**„Antworten“ an einer Nachricht** verhält sich wie im Mailprogramm: Betreff mit „Re:“, und die Nachricht des Kunden geht unter Text
und Signatur wieder mit. Vorher ist zu sehen, was mitgeht, und das Häkchen lässt sich entfernen. Geht die E-Mail an jemand anderen als
den Absender, ist es von selbst aus. Anhänge des Kunden gehen nicht mit zurück.

**CC:** bis zu 20 Adressen, getippt oder aus den Ansprechpartnern des Kunden gewählt. Wen der Kunde selbst in CC hatte, der steht beim
Antworten schon da. Lehnt der Mailserver eine davon ab, geht die E-Mail an
niemanden. Das eigene Support-Postfach geht nicht, sonst käme die E-Mail von dort zurück ins Ticket.

**Farben im Verlauf:** Nachricht des Kunden blau, Antwort grün, interne Notiz gelb, KI violett.

## Postfach bei Microsoft 365

Microsoft lässt fremde Programme nicht mehr mit Benutzername und Passwort in ein Postfach. PK95 Ticket benutzt deshalb **Microsoft Graph**, zum Abrufen und zum
Verschicken. Verbunden wird einmal unter **Einstellungen → Microsoft 365**. Danach wählst du unter **Postfach** bei „Wo liegt das Postfach?“ und bei „Versand über“
jeweils Microsoft 365, beides unabhängig voneinander.

| Zugang | Wofür | Was du brauchst |
|---|---|---|
| **App-Zugang der Firma** | Firmen, auch gemeinsame Postfächer wie support@firma.de | einmal die Anmeldung eines globalen Administrators |
| **Mit einem Konto anmelden** | ein einzelnes Postfach, auch ein privates bei Outlook.com | App-Registrierung ohne Schlüssel, einmal anmelden mit einem Code |

- **Automatisch einrichten:** Ein globaler Administrator meldet sich einmal mit einem Code bei Microsoft an. PK95 Ticket legt die App „PK95 Ticket“ mit den
  Rechten `Mail.Read` und `Mail.Send` und einem Schlüssel für zwei Jahre an. Die Anmeldung wird nicht gespeichert; geht etwas schief, wird die angefangene App
  wieder gelöscht. 30 Tage bevor der Schlüssel abläuft, steht es in der Übersicht.
- **Nur bestimmte Postfächer:** Die Rechte dafür vergibt Exchange. PK95 Ticket zeigt die fertigen Befehle für die PowerShell.
- **Abrufen:** Beim ersten Mal bleibt liegen, was schon da ist. Danach wird alles Neue im Ordner zum Ticket, auch eine ältere E-Mail, die du dorthin verschiebst.
  Das Postfach bleibt unverändert, als gelesen markiert wird dort nichts.
- **Antworten gehen an:** nur nötig, wenn PK95 Ticket ein anderes Postfach abruft als das, mit dem es verschickt.
- **Anhänge** in Antworten gehen nur bis zusammen etwa 2 MB, mehr erlaubt Microsoft mit diesem Recht nicht. Eine Kopie jeder Antwort liegt unter „Gesendet“.
- Der Server muss `login.microsoftonline.com` und `graph.microsoft.com` erreichen (Port 443).

## Die KI und ihre Kosten

Alles, wofür die KI benutzt wird, steht unter **Einstellungen → KI → Funktionen**: einzeln abschaltbar und auf Wunsch mit
eigenem Modell. Zu jeder Funktion kannst du **eigene Anweisungen** schreiben, zum Beispiel „Höchstens fünf Sätze“. Was
die KI überall wissen soll, etwa Öffnungszeiten, steht unter **Infos für die KI**. Beides geht bei jedem Aufruf mit und
kostet ein paar Tokens. Auch die **eingebauten Regeln** jeder Funktion kannst du dort ändern und wieder zurücksetzen. Fest
bleiben nur die Form der Antwort und der Schutz davor, dass jemand der KI in einer E-Mail Befehle gibt. Steht unter Postfach eine Signatur, entfernt PK95 Ticket Gruß und Signatur aus Entwürfen der KI.

Das **KI-Protokoll** (nur für Administratoren) zeigt jeden Aufruf. Die Kosten rechnet PK95 Ticket aus den
Tokens, die Hetzner meldet, und den Preisen in den Einstellungen. Die Preise ruft es nicht selbst ab. Die Rechnung von
Hetzner fällt etwas höher aus, weil dort jeder Posten auf volle Cent aufgerundet wird und die Mehrwertsteuer dazukommt.
Mit dem Auge siehst du, was an die KI ging und was sie geantwortet hat, zu einem Ticket auch über **Mehr → KI-Aufrufe
ansehen**. Das wird 30 Tage aufbewahrt (einstellbar, 0 = gar nicht) und mit dem Ticket gelöscht.

An die KI gehen bei einer E-Mail Absendername, Betreff, Text, Bilder und die Namen deiner Leistungen, bei Entwurf und Rückfrage Titel, Beschreibung, der
Schriftwechsel, die Bilder aus den Nachrichten des Kunden und deine Stichworte. Bilder liest nur ein Modell, das sie versteht (bei Hetzner GLM 5.3
Flash und Qwen4 35B); abschalten: **Einstellungen → KI → Bilder aus E-Mails mitlesen**. Nie dorthin gehen andere Anhänge, interne Notizen, Arbeitszeiten oder die Kundenliste. Beim Lösungsvorschlag kommen die Tätigkeiten
aus diesem und bis zu vier ähnlichen erledigten Tickets dazu, ohne deren Kunden zu nennen. Hetzner verarbeitet laut
[eigener Dokumentation](https://docs.hetzner.com/ai/inference-api/data-protection/) in Deutschland und Finnland und
speichert Anfragen und Antworten nicht. Den Vertrag zur Auftragsverarbeitung schließt du im Hetzner-Konto ab.

## PK95 Monitoring

Beim Kunden (**Kunden → Kunde öffnen → PK95 Monitoring**) einen Zugang erstellen und im PK95 Monitoring dieses Kunden unter
Benachrichtigungen als Webhook der Art **JSON** eintragen. Jede Störung wird dann ein Ticket dieses Kunden, kritische sind
dringend. Meldet sich dieselbe Störung noch einmal, bleibt es ein Ticket. Ist sie vorbei, steht das im Verlauf; das Ticket
bleibt offen, damit jemand nach der Ursache sieht.

## Entwickeln

`make check` und `make test`. Der Test des Postfachs läuft gegen einen echten IMAP-Server im Test und eine
nachgebaute KI. `web/ui` ist die unveränderte Kopie des Pakets aus `pk95design`.
