// Package store keeps everything in one SQLite database. The files of tickets and the raw mails
// lie beside it (files/, mails/).
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the database driver

	"pk95ticket/internal/secret"
	"pk95ticket/internal/worktime"
)

// ErrNotFound: no such row.
var ErrNotFound = errors.New("not found")

// ErrLocked: the ticket is billed and no longer changes.
var ErrLocked = errors.New("ticket is billed")

// ErrMerged: the ticket went into another one.
var ErrMerged = errors.New("ticket is merged")

// ErrInUse: the row is still needed by others.
var ErrInUse = errors.New("still in use")

// Store is the database. It has a single connection: inside tx only the given *sql.Tx may be used.
type Store struct {
	db  *sql.DB
	dir string
	box *secret.Box
	now func() time.Time
}

// The migrations; the number of those already run is the database's user_version. Only append.
var migrations = []string{`
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE users (
  id INTEGER PRIMARY KEY, login TEXT NOT NULL UNIQUE COLLATE NOCASE, name TEXT NOT NULL, password TEXT NOT NULL,
  role TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 1, created INTEGER NOT NULL);
CREATE TABLE sessions (
  token BLOB PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created INTEGER NOT NULL, seen INTEGER NOT NULL, remember INTEGER NOT NULL);
CREATE TABLE customers (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, number TEXT NOT NULL DEFAULT '', contact TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '', phone TEXT NOT NULL DEFAULT '', street TEXT NOT NULL DEFAULT '',
  zip TEXT NOT NULL DEFAULT '', city TEXT NOT NULL DEFAULT '', mail_match TEXT NOT NULL DEFAULT '',
  interval INTEGER NOT NULL DEFAULT 0, grouping TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0);
CREATE TABLE services (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, unit TEXT NOT NULL, price INTEGER NOT NULL,
  interval INTEGER NOT NULL DEFAULT 0, archived INTEGER NOT NULL DEFAULT 0);
CREATE TABLE materials (
  id INTEGER PRIMARY KEY, number TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, unit TEXT NOT NULL DEFAULT 'Stk.',
  price INTEGER NOT NULL, archived INTEGER NOT NULL DEFAULT 0);
CREATE UNIQUE INDEX materials_number ON materials(number) WHERE number <> '';
CREATE TABLE tickets (
  id INTEGER PRIMARY KEY, customer_id INTEGER REFERENCES customers(id), title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, priority TEXT NOT NULL,
  assignee_id INTEGER REFERENCES users(id), contact TEXT NOT NULL DEFAULT '', email TEXT NOT NULL DEFAULT '',
  phone TEXT NOT NULL DEFAULT '', due TEXT NOT NULL DEFAULT '', source TEXT NOT NULL, created INTEGER NOT NULL,
  updated INTEGER NOT NULL, done INTEGER, billed INTEGER, bill TEXT);
CREATE INDEX tickets_status ON tickets(status);
CREATE INDEX tickets_customer ON tickets(customer_id);
CREATE TABLE positions (
  id INTEGER PRIMARY KEY, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  service_id INTEGER REFERENCES services(id), name TEXT NOT NULL, unit TEXT NOT NULL, price INTEGER NOT NULL,
  interval INTEGER NOT NULL DEFAULT 0, quantity INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '',
  billable INTEGER NOT NULL DEFAULT 1);
CREATE INDEX positions_ticket ON positions(ticket_id);
CREATE TABLE times (
  id INTEGER PRIMARY KEY, position_id INTEGER NOT NULL REFERENCES positions(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id), day TEXT NOT NULL, start TEXT NOT NULL, minutes INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '', billable INTEGER NOT NULL DEFAULT 1);
CREATE INDEX times_position ON times(position_id);
CREATE INDEX times_day ON times(day);
CREATE TABLE ticket_materials (
  id INTEGER PRIMARY KEY, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  material_id INTEGER REFERENCES materials(id), number TEXT NOT NULL DEFAULT '', name TEXT NOT NULL,
  unit TEXT NOT NULL, price INTEGER NOT NULL, quantity INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '',
  billable INTEGER NOT NULL DEFAULT 1);
CREATE INDEX ticket_materials_ticket ON ticket_materials(ticket_id);
CREATE TABLE events (
  id INTEGER PRIMARY KEY, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  kind TEXT NOT NULL, author TEXT NOT NULL, text TEXT NOT NULL, created INTEGER NOT NULL);
CREATE INDEX events_ticket ON events(ticket_id);
CREATE TABLE files (
  id INTEGER PRIMARY KEY, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  name TEXT NOT NULL, mime TEXT NOT NULL, size INTEGER NOT NULL, path TEXT NOT NULL, created INTEGER NOT NULL);
CREATE INDEX files_ticket ON files(ticket_id);
CREATE TABLE reports (
  id INTEGER PRIMARY KEY, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  signer TEXT NOT NULL, signature BLOB NOT NULL, data TEXT NOT NULL, created INTEGER NOT NULL);
CREATE INDEX reports_ticket ON reports(ticket_id);
CREATE TABLE mails (
  id INTEGER PRIMARY KEY, message_id TEXT NOT NULL UNIQUE, refs TEXT NOT NULL DEFAULT '[]',
  from_name TEXT NOT NULL DEFAULT '', from_email TEXT NOT NULL DEFAULT '', subject TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL DEFAULT '', received INTEGER NOT NULL, path TEXT NOT NULL DEFAULT '', state TEXT NOT NULL,
  ticket_id INTEGER REFERENCES tickets(id) ON DELETE SET NULL, info TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0, next_try INTEGER NOT NULL DEFAULT 0);
CREATE INDEX mails_state ON mails(state, next_try);
`, `
CREATE TABLE sent (
  id INTEGER PRIMARY KEY, message_id TEXT NOT NULL UNIQUE, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  created INTEGER NOT NULL);
CREATE INDEX sent_ticket ON sent(ticket_id);
CREATE TABLE ai_log (
  id INTEGER PRIMARY KEY, created INTEGER NOT NULL, task TEXT NOT NULL, model TEXT NOT NULL,
  user_id INTEGER REFERENCES users(id), ticket_id INTEGER REFERENCES tickets(id) ON DELETE SET NULL,
  mail_id INTEGER REFERENCES mails(id) ON DELETE SET NULL, input INTEGER NOT NULL, cached INTEGER NOT NULL,
  output INTEGER NOT NULL, duration INTEGER NOT NULL, error TEXT NOT NULL DEFAULT '', cost INTEGER);
CREATE INDEX ai_log_created ON ai_log(created);
CREATE INDEX ai_log_ticket ON ai_log(ticket_id);
CREATE INDEX ai_log_mail ON ai_log(mail_id);
`, `
ALTER TABLE mails ADD COLUMN follow_up INTEGER NOT NULL DEFAULT 0;
CREATE INDEX mails_follow_up ON mails(ticket_id) WHERE follow_up > 0;
CREATE TABLE suggestions (
  ticket_id INTEGER PRIMARY KEY REFERENCES tickets(id) ON DELETE CASCADE, recipient TEXT NOT NULL,
  missing TEXT NOT NULL, text TEXT NOT NULL, created INTEGER NOT NULL);
`, `
ALTER TABLE services DROP COLUMN price;
ALTER TABLE materials DROP COLUMN price;
ALTER TABLE positions DROP COLUMN price;
ALTER TABLE ticket_materials DROP COLUMN price;
`, `
CREATE TABLE notices (
  id INTEGER PRIMARY KEY, kind TEXT NOT NULL, ticket_id INTEGER REFERENCES tickets(id) ON DELETE CASCADE,
  text TEXT NOT NULL DEFAULT '', channel TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0,
  next_try INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
ALTER TABLE users ADD COLUMN handle BLOB;
ALTER TABLE users ADD COLUMN passkey_only INTEGER NOT NULL DEFAULT 0;
CREATE TABLE passkeys (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL,
  host TEXT NOT NULL, credential BLOB NOT NULL UNIQUE, data TEXT NOT NULL, created INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0);
CREATE TABLE timers (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  position_id INTEGER REFERENCES positions(id) ON DELETE SET NULL, started INTEGER NOT NULL);
ALTER TABLE customers ADD COLUMN alert_hash TEXT NOT NULL DEFAULT '';
CREATE TABLE alerts (
  customer_id INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE, key TEXT NOT NULL,
  ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE, text TEXT NOT NULL,
  PRIMARY KEY (customer_id, key));
`, `
CREATE TABLE roles (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE, rights TEXT NOT NULL);
INSERT INTO roles (id, name, rights) VALUES (1, 'Administrator', 'admin'), (2, 'Techniker', 'work'),
  (3, 'Disposition', 'work plan catalog'), (4, 'Abrechnung', 'judge handover catalog');
CREATE TABLE user_roles (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, role_id INTEGER NOT NULL REFERENCES roles(id),
  PRIMARY KEY (user_id, role_id));
INSERT INTO user_roles (user_id, role_id) SELECT id, CASE role WHEN 'admin' THEN 1 ELSE 2 END FROM users;
ALTER TABLE users DROP COLUMN role;
CREATE TABLE handovers (
  id INTEGER PRIMARY KEY, customer_id INTEGER REFERENCES customers(id), created INTEGER NOT NULL, author TEXT NOT NULL,
  data TEXT NOT NULL, undone INTEGER);
ALTER TABLE tickets ADD COLUMN accepted INTEGER NOT NULL DEFAULT 1;
ALTER TABLE tickets ADD COLUMN charge TEXT NOT NULL DEFAULT '';
ALTER TABLE tickets ADD COLUMN charge_note TEXT NOT NULL DEFAULT '';
ALTER TABLE tickets ADD COLUMN handover_id INTEGER REFERENCES handovers(id);
INSERT INTO handovers (id, customer_id, created, author, data) SELECT t.id, t.customer_id, t.billed, '', json_object(
  'created', t.billed, 'author', '', 'customer_id', COALESCE(t.customer_id, 0), 'customer', COALESCE(c.name, ''),
  'customer_number', COALESCE(c.number, ''), 'mode', 'ticket', 'lines', json(COALESCE(json_extract(t.bill, '$.lines'), '[]')),
  'worked', json_extract(t.bill, '$.worked'), 'billed', json_extract(t.bill, '$.billed'),
  'tickets', json_array(json_object('id', t.id, 'number', 'T-' || (t.id + 1000), 'title', t.title, 'done', COALESCE(t.done, 0))))
  FROM tickets t LEFT JOIN customers c ON c.id = t.customer_id WHERE t.billed IS NOT NULL;
UPDATE tickets SET handover_id = id, charge = 'yes' WHERE billed IS NOT NULL;
CREATE INDEX tickets_handover ON tickets(handover_id);
CREATE TABLE appointments (
  id INTEGER PRIMARY KEY, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id), day TEXT NOT NULL, start TEXT NOT NULL, minutes INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL);
CREATE INDEX appointments_day ON appointments(day);
CREATE INDEX appointments_ticket ON appointments(ticket_id);
ALTER TABLE times ADD COLUMN pause INTEGER NOT NULL DEFAULT 0;
CREATE TABLE watches (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  position_id INTEGER REFERENCES positions(id) ON DELETE SET NULL, UNIQUE (user_id, ticket_id));
CREATE TABLE watch_spans (
  id INTEGER PRIMARY KEY, watch_id INTEGER NOT NULL REFERENCES watches(id) ON DELETE CASCADE, start INTEGER NOT NULL, end INTEGER);
CREATE INDEX watch_spans_watch ON watch_spans(watch_id);
INSERT INTO watches (id, user_id, ticket_id, position_id) SELECT user_id, user_id, ticket_id, position_id FROM timers;
INSERT INTO watch_spans (watch_id, start) SELECT user_id, started FROM timers;
DROP TABLE timers;
`, `
ALTER TABLE files ADD COLUMN event_id INTEGER REFERENCES events(id) ON DELETE SET NULL;
CREATE INDEX files_event ON files(event_id);
UPDATE files SET event_id = (SELECT MAX(e.id) FROM events e WHERE e.ticket_id = files.ticket_id AND e.kind IN ('mail', 'reply')
  AND e.created BETWEEN files.created - 1 AND files.created + 1);
`, `
ALTER TABLE customers ADD COLUMN quota INTEGER NOT NULL DEFAULT 0;
ALTER TABLE customers ADD COLUMN quota_period TEXT NOT NULL DEFAULT 'month';
ALTER TABLE customers ADD COLUMN sla TEXT NOT NULL DEFAULT '';
CREATE TABLE plans (
  id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id), title TEXT NOT NULL,
  description TEXT NOT NULL, priority TEXT NOT NULL, assignee_id INTEGER REFERENCES users(id),
  service_id INTEGER REFERENCES services(id), unit TEXT NOT NULL, step INTEGER NOT NULL, next TEXT NOT NULL,
  anchor INTEGER NOT NULL, lead INTEGER NOT NULL, checklist TEXT NOT NULL, active INTEGER NOT NULL);
CREATE TABLE tasks (
  id INTEGER PRIMARY KEY, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE, text TEXT NOT NULL,
  done INTEGER, author TEXT NOT NULL DEFAULT '');
CREATE INDEX tasks_ticket ON tasks(ticket_id);
CREATE TABLE contacts (
  id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id), name TEXT NOT NULL,
  email TEXT NOT NULL UNIQUE COLLATE NOCASE, phone TEXT NOT NULL DEFAULT '', all_tickets INTEGER NOT NULL,
  active INTEGER NOT NULL, password TEXT NOT NULL DEFAULT '', invite BLOB, invite_until INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL, seen INTEGER NOT NULL DEFAULT 0);
CREATE INDEX contacts_customer ON contacts(customer_id);
CREATE TABLE contact_sessions (
  token BLOB PRIMARY KEY, contact_id INTEGER NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
  created INTEGER NOT NULL, seen INTEGER NOT NULL, remember INTEGER NOT NULL);
ALTER TABLE tickets ADD COLUMN plan_id INTEGER REFERENCES plans(id) ON DELETE SET NULL;
ALTER TABLE tickets ADD COLUMN contact_id INTEGER REFERENCES contacts(id) ON DELETE SET NULL;
ALTER TABLE tickets ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tickets ADD COLUMN respond_by INTEGER;
ALTER TABLE tickets ADD COLUMN responded INTEGER;
ALTER TABLE tickets ADD COLUMN respond_warned INTEGER NOT NULL DEFAULT 0;
CREATE INDEX tickets_plan ON tickets(plan_id);
CREATE INDEX tickets_contact ON tickets(contact_id);
CREATE INDEX tickets_respond ON tickets(respond_by) WHERE responded IS NULL;
`, `
ALTER TABLE ai_log ADD COLUMN result TEXT NOT NULL DEFAULT '';
CREATE TABLE ai_texts (
  call_id INTEGER PRIMARY KEY REFERENCES ai_log(id) ON DELETE CASCADE, rules TEXT NOT NULL, question TEXT NOT NULL,
  images INTEGER NOT NULL, answer TEXT NOT NULL);
`, `
ALTER TABLE tickets ADD COLUMN merged_into INTEGER REFERENCES tickets(id) ON DELETE CASCADE;
CREATE INDEX tickets_merged ON tickets(merged_into);
CREATE TABLE links (
  a INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE, b INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  PRIMARY KEY (a, b), CHECK (a < b));
CREATE INDEX links_b ON links(b);
CREATE TABLE snippets (id INTEGER PRIMARY KEY, name TEXT NOT NULL, text TEXT NOT NULL);
CREATE TABLE templates (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, title TEXT NOT NULL, description TEXT NOT NULL, priority TEXT NOT NULL,
  service_id INTEGER REFERENCES services(id), checklist TEXT NOT NULL);
CREATE TABLE absences (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, first TEXT NOT NULL, last TEXT NOT NULL,
  kind TEXT NOT NULL, note TEXT NOT NULL DEFAULT '');
CREATE INDEX absences_last ON absences(last);
ALTER TABLE users ADD COLUMN calendar BLOB;
ALTER TABLE users ADD COLUMN calendar_all INTEGER NOT NULL DEFAULT 0;
ALTER TABLE appointments ADD COLUMN told INTEGER;
ALTER TABLE appointments ADD COLUMN answer TEXT NOT NULL DEFAULT '';
ALTER TABLE appointments ADD COLUMN answer_note TEXT NOT NULL DEFAULT '';
`, `
CREATE TABLE chat (
  id INTEGER PRIMARY KEY, event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE, own INTEGER NOT NULL,
  author TEXT NOT NULL, text TEXT NOT NULL, created INTEGER NOT NULL);
CREATE INDEX chat_event ON chat(event_id);
`, `
ALTER TABLE chat ADD COLUMN options TEXT NOT NULL DEFAULT '[]';
`, `
ALTER TABLE events ADD COLUMN chat_summed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE events ADD COLUMN chat_solved INTEGER NOT NULL DEFAULT 0;
`, `
ALTER TABLE files ADD COLUMN chat_id INTEGER REFERENCES chat(id) ON DELETE SET NULL;
CREATE INDEX files_chat ON files(chat_id);
`, `
ALTER TABLE tickets ADD COLUMN snooze TEXT NOT NULL DEFAULT '';
ALTER TABLE tickets ADD COLUMN snooze_note TEXT NOT NULL DEFAULT '';
ALTER TABLE tickets ADD COLUMN woken INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tickets ADD COLUMN reminded INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tickets ADD COLUMN remind_try INTEGER NOT NULL DEFAULT 0;
ALTER TABLE suggestions ADD COLUMN kind TEXT NOT NULL DEFAULT 'ask';
CREATE TABLE mentions (
  id INTEGER PRIMARY KEY, event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, seen INTEGER NOT NULL DEFAULT 0);
CREATE INDEX mentions_user ON mentions(user_id, seen);
CREATE INDEX mentions_event ON mentions(event_id);
CREATE TABLE no_times (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  day TEXT NOT NULL, PRIMARY KEY (user_id, ticket_id, day));
CREATE INDEX no_times_ticket ON no_times(ticket_id);
`, `
CREATE TABLE projects (
  id INTEGER PRIMARY KEY AUTOINCREMENT, customer_id INTEGER REFERENCES customers(id), title TEXT NOT NULL, description TEXT NOT NULL,
  lead_id INTEGER REFERENCES users(id), due TEXT NOT NULL, done INTEGER, created INTEGER NOT NULL);
CREATE INDEX projects_customer ON projects(customer_id);
ALTER TABLE tickets ADD COLUMN project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL;
ALTER TABLE tickets ADD COLUMN project_rank INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tickets ADD COLUMN planned INTEGER NOT NULL DEFAULT 0;
CREATE INDEX tickets_project ON tickets(project_id);
ALTER TABLE appointments ADD COLUMN kind TEXT NOT NULL DEFAULT 'visit';
ALTER TABLE customers ADD COLUMN no_map INTEGER NOT NULL DEFAULT 0;
CREATE TABLE places (address TEXT PRIMARY KEY, lon REAL NOT NULL, lat REAL NOT NULL, exact INTEGER NOT NULL, created INTEGER NOT NULL);
CREATE TABLE drives (
  start TEXT NOT NULL, target TEXT NOT NULL, meters INTEGER NOT NULL, seconds INTEGER NOT NULL, line TEXT NOT NULL,
  created INTEGER NOT NULL, PRIMARY KEY (start, target));
CREATE TABLE trips (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  start INTEGER NOT NULL);
CREATE INDEX trips_ticket ON trips(ticket_id);
`, `
ALTER TABLE users ADD COLUMN hours TEXT NOT NULL DEFAULT '';
CREATE TABLE other_times (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, day TEXT NOT NULL, start TEXT NOT NULL,
  minutes INTEGER NOT NULL, note TEXT NOT NULL, work INTEGER NOT NULL);
CREATE INDEX other_times_day ON other_times(user_id, day);
`, `
ALTER TABLE tickets ADD COLUMN number TEXT NOT NULL DEFAULT '';
UPDATE tickets SET number = 'T-' || (id + 1000);
CREATE UNIQUE INDEX tickets_number ON tickets(number COLLATE NOCASE) WHERE number <> '';
`, `
CREATE TABLE persons (
  id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE, name TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT '', email TEXT NOT NULL DEFAULT '', phone TEXT NOT NULL DEFAULT '');
CREATE INDEX persons_customer ON persons(customer_id);
`, `
CREATE TABLE watches2 (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  position_id INTEGER REFERENCES positions(id) ON DELETE SET NULL);
CREATE TABLE watch_spans2 (
  id INTEGER PRIMARY KEY, watch_id INTEGER NOT NULL REFERENCES watches2(id) ON DELETE CASCADE, start INTEGER NOT NULL, end INTEGER);
INSERT INTO watches2 (id, user_id, ticket_id, position_id) SELECT id, user_id, ticket_id, position_id FROM watches;
INSERT INTO watch_spans2 (id, watch_id, start, end) SELECT id, watch_id, start, end FROM watch_spans;
DROP TABLE watch_spans;
DROP TABLE watches;
ALTER TABLE watches2 RENAME TO watches;
ALTER TABLE watch_spans2 RENAME TO watch_spans;
CREATE INDEX watch_spans_watch ON watch_spans(watch_id);
CREATE INDEX watches_user ON watches(user_id, ticket_id);
`, `
CREATE TABLE ticket_after (
  ticket_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE, after_id INTEGER NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
  PRIMARY KEY (ticket_id, after_id));
CREATE INDEX ticket_after_after ON ticket_after(after_id);
CREATE INDEX events_created ON events(created);
`, `
CREATE TABLE trash (
  ticket_id INTEGER PRIMARY KEY, number TEXT NOT NULL, title TEXT NOT NULL, customer TEXT NOT NULL, author TEXT NOT NULL,
  deleted INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE views (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL, query TEXT NOT NULL,
  shared INTEGER NOT NULL);
CREATE INDEX views_user ON views(user_id);
`, `
ALTER TABLE users ADD COLUMN layout TEXT NOT NULL DEFAULT '';
`}

// Open opens the database in dir and brings it up to date.
func Open(dir string) (*Store, error) {
	for _, sub := range []string{"files", "mails"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return nil, err
		}
	}
	box, err := secret.Open(filepath.Join(dir, "secret.key"))
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "pk95ticket.db")+
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, dir: dir, box: box, now: time.Now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(filepath.Join(dir, "pk95ticket.db"), 0o600)
	return s, nil
}

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("the database is from a newer version (%d)", version)
	}
	for ; version < len(migrations); version++ {
		err := s.tx(context.Background(), func(tx *sql.Tx) error {
			if _, err := tx.Exec(migrations[version]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %d: %w", version+1, err)
		}
	}
	return nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) tx(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// querier is the database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// list reads all rows; it never leaves one open, so the next query gets the connection.
func list[T any](ctx context.Context, q querier, scan func(row func(...any) error, v *T) error, query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows.Scan, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func one[T any](ctx context.Context, q querier, scan func(row func(...any) error, v *T) error, query string, args ...any) (*T, error) {
	var v T
	err := scan(q.QueryRowContext(ctx, query, args...).Scan, &v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// changed turns "no row was touched" into ErrNotFound.
func changed(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func inserted(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// null stores 0 as NULL: "nobody", "no customer".
func null(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// Settings are what the administrator sets under "Einstellungen". Secrets are kept apart.
type Settings struct {
	Company        string `json:"company"`
	CompanyAddress string `json:"company_address"`
	CompanyContact string `json:"company_contact"`

	Interval int    `json:"interval"`
	Grouping string `json:"grouping"`

	ReviewNew bool `json:"review_new"` // what comes in is checked by the dispatcher first
	// What the numbers of new tickets look like, see numbers.go.
	NumberFormat  string `json:"number_format"`
	NumberRestart string `json:"number_restart"` // the count begins anew each day, month or year; "" = never
	NumberDigits  int    `json:"number_digits"`  // at least so many digits, filled up with zeros

	WatchMany bool `json:"watch_many"` // several stopwatches of one person may run at the same time

	SLAOn    bool             `json:"sla_on"`   // new tickets get a time until which somebody has to react
	SLA      map[string]int   `json:"sla"`      // business minutes by priority, 0 = none
	SLAWarn  int              `json:"sla_warn"` // minutes before
	Hours    [7]worktime.Span `json:"hours"`    // from Monday on
	Holidays bool             `json:"holidays"`
	DaysOff  []string         `json:"days_off"` // YYYY-MM-DD

	MapOn    bool   `json:"map_on"`    // the way to a customer, from a map service
	MapKind  string `json:"map_kind"`  // osm (Nominatim and FOSSGIS, no key) or ors (openrouteservice)
	MapFind  string `json:"map_find"`  // osm: address of Nominatim
	MapRoute string `json:"map_route"` // osm: address of OSRM
	MapMail  string `json:"map_mail"`  // osm: whom the services can write to
	MapURL   string `json:"map_url"`   // ors
	MapStart string `json:"map_start"` // where the ways begin, "" = the address of the company
	MapTiles bool   `json:"map_tiles"` // the browser shows a map of OpenStreetMap

	PortalOn   bool   `json:"portal_on"` // customers may sign in under /portal
	PortalText string `json:"portal_text"`

	MailOn       bool   `json:"mail_on"`
	MailHost     string `json:"mail_host"`
	MailPort     int    `json:"mail_port"`
	MailSecurity string `json:"mail_security"` // tls or starttls; none only to this machine
	MailUser     string `json:"mail_user"`
	MailFolder   string `json:"mail_folder"`
	MailMinutes  int    `json:"mail_minutes"`
	MailMarkSeen bool   `json:"mail_mark_seen"`
	MailVia      string `json:"mail_via"` // ViaIMAP or ViaGraph
	MailBox      string `json:"mail_box"` // the address of the mailbox at Microsoft, for the app

	PublicURL     string `json:"public_url"` // address of the app, for links in notifications
	NotifyNew     bool   `json:"notify_new"`
	NotifyAnswer  bool   `json:"notify_answer"`
	NotifyTrouble bool   `json:"notify_trouble"`
	NotifyLate    bool   `json:"notify_late"`    // a response time runs out
	NotifyWake    bool   `json:"notify_wake"`    // a ticket that rested is back
	NotifyMention bool   `json:"notify_mention"` // somebody is addressed in a note
	NotifyDetails bool   `json:"notify_details"` // title and customer go along
	NtfyOn        bool   `json:"ntfy_on"`
	NtfyURL       string `json:"ntfy_url"`
	TelegramOn    bool   `json:"telegram_on"`
	TelegramChat  string `json:"telegram_chat"`

	BackupOn   bool `json:"backup_on"`
	BackupHour int  `json:"backup_hour"`
	BackupKeep int  `json:"backup_keep"`

	OutsideOn   bool   `json:"outside_on"` // an encrypted copy goes to another machine
	OutsideHost string `json:"outside_host"`
	OutsidePort int    `json:"outside_port"`
	OutsideUser string `json:"outside_user"`
	OutsideDir  string `json:"outside_dir"`
	OutsideKeep int    `json:"outside_keep"`
	OutsideKey  string `json:"outside_key"` // the public key a person has confirmed

	SMTPOn       bool   `json:"smtp_on"`
	SMTPHost     string `json:"smtp_host"`
	SMTPPort     int    `json:"smtp_port"`
	SMTPSecurity string `json:"smtp_security"` // as MailSecurity
	SMTPUser     string `json:"smtp_user"`
	SMTPFrom     string `json:"smtp_from"`
	SMTPVia      string `json:"smtp_via"`   // ViaSMTP or ViaGraph
	SMTPReply    string `json:"smtp_reply"` // where answers go, "" = to the sender
	Signature    string `json:"signature"`

	GraphSignIn  string `json:"graph_sign_in"` // GraphApp or GraphPerson
	GraphTenant  string `json:"graph_tenant"`
	GraphClient  string `json:"graph_client"`  // the id of the app at Microsoft
	GraphAccount string `json:"graph_account"` // who signed in, set by the server
	GraphObject  string `json:"graph_object"`  // of an app the server has made itself, "" = a person made it
	GraphExpires string `json:"graph_expires"` // the day its secret ends, if we know it
	GraphLimited bool   `json:"graph_limited"` // it has no rights yet: they are given in Exchange, for one mailbox

	AIOn       bool              `json:"ai_on"`
	AIURL      string            `json:"ai_url"`
	AIModel    string            `json:"ai_model"`
	AIFilter   bool              `json:"ai_filter"`   // the AI may sort out advertising
	AIServices bool              `json:"ai_services"` // the AI adds fitting services to a new ticket
	AIImages   bool              `json:"ai_images"`   // the AI sees screenshots and photos of a mail, if the model can
	AIKeep     int               `json:"ai_keep"`     // days that questions and answers are kept, 0 = not at all
	AIInfo     string            `json:"ai_info"`     // what the AI should know for every use, may be empty
	RemindDays int               `json:"remind_days"` // after which a customer who does not answer is reminded
	AITasks    map[string]AITask `json:"ai_tasks"`    // what the AI is used for
	AIPrices   map[string]Price  `json:"ai_prices"`   // by model
}

// AITask is the setting of one use of the AI.
type AITask struct {
	On     bool   `json:"on"`
	Model  string `json:"model"`   // "" = the general one
	Rules  string `json:"rules"`   // what the owner wants the AI to keep to, may be empty
	Base   string `json:"base"`    // instead of the built-in rules, "" = those
	BaseOf string `json:"base_of"` // the version of the built-in ones when it was written
}

// Price is what a model costs per million tokens, in millionths of a euro without VAT.
type Price struct {
	Input  int64 `json:"input"`
	Cached int64 `json:"cached"`
	Output int64 `json:"output"`
}

// Uses of the AI. AICheck is the test in the settings.
const (
	AIMail     = "mail_ticket"
	AIReply    = "reply_draft"
	AIAsk      = "follow_up"
	AIPolish   = "polish"
	AISolve    = "solve"
	AISummary  = "summary"
	AIChatNote = "chat_note"
	AIRemind   = "remind"
	AIPhone    = "call"
	AICheck    = "check"
)

// hetznerPrices are those of https://www.hetzner.com/ai/inference-api in December 2026.
func hetznerPrices() map[string]Price {
	return map[string]Price{
		"Aleph-Alpha/Bienenelfe-1": {70_000, 18_000, 280_000},
		"zai-org/GLM-5.3-Flash":    {100_000, 25_000, 400_000},
		"zai-org/GLM-5.3":          {630_000, 158_000, 2_520_000},
		"Qwen/Qwen4-35B-A3B":       {55_000, 10_000, 330_000},
	}
}

// Ways to fetch and to send, and ways into Microsoft 365.
const (
	ViaSMTP     = "smtp"
	ViaIMAP     = "imap"
	ViaGraph    = "graph"
	GraphApp    = "app"    // of the company, with a secret
	GraphPerson = "person" // somebody signed in once
)

// Sender is the address our mails come from.
func (s Settings) Sender() string {
	if s.SMTPVia == ViaGraph && s.GraphSignIn == GraphPerson {
		return s.GraphAccount
	}
	return s.SMTPFrom
}

// Mailbox is whose mailbox is fetched; for IMAP the name to sign in with, mostly the address.
func (s Settings) Mailbox() string {
	switch {
	case s.MailVia != ViaGraph:
		return s.MailUser
	case s.GraphSignIn == GraphPerson:
		return s.GraphAccount
	}
	return s.MailBox
}

// DefaultSettings are the settings of a new installation.
func DefaultSettings() Settings {
	day := worktime.Span{From: "08:00", To: "17:00"}
	return Settings{Interval: 15, Grouping: "entry",
		SLA: map[string]int{"urgent": 60, "high": 240, "normal": 540, "low": 1080}, SLAWarn: 30, Hours: [7]worktime.Span{day, day, day, day, day}, Holidays: true, DaysOff: []string{}, NotifyLate: true,
		MailPort: 993, MailSecurity: "tls", MailFolder: "INBOX", MailMinutes: 5,
		AIURL: "https://inference.hetzner.com/v1", AIModel: "Aleph-Alpha/Bienenelfe-1", AIFilter: true, AIServices: true, AIImages: true, AIKeep: 30, RemindDays: 5,
		SMTPPort: 465, SMTPSecurity: "tls", SMTPVia: ViaSMTP, MailVia: ViaIMAP, GraphSignIn: GraphApp, MapKind: "osm", MapFind: "https://nominatim.openstreetmap.org", MapRoute: "https://routing.openstreetmap.de/routed-car", MapURL: "https://api.heigit.org", MapTiles: true,
		AITasks:      map[string]AITask{AIMail: {On: true}, AIReply: {On: true}, AIAsk: {On: true}, AIPolish: {On: true}, AISolve: {On: true}, AISummary: {On: true}, AIChatNote: {On: true}, AIRemind: {On: true}, AIPhone: {On: true}},
		NumberFormat: DefaultNumber, ReviewNew: true, NotifyNew: true, NotifyAnswer: true, NotifyTrouble: true, NotifyWake: true, NotifyMention: true, BackupOn: true, BackupHour: 2, BackupKeep: 14, OutsidePort: 23, OutsideDir: "pk95ticket", OutsideKeep: 30}
}

// Settings reads the settings.
func (s *Store) Settings(ctx context.Context) (Settings, error) { return s.settings(ctx, s.db) }

func (s *Store) settings(ctx context.Context, q querier) (Settings, error) {
	set := DefaultSettings()
	_, err := readValue(ctx, q, "settings", &set)
	if set.AIPrices == nil { // not among the defaults: a removed model would come back
		set.AIPrices = hetznerPrices()
	}
	return set, err
}

// SaveSettings stores the settings.
func (s *Store) SaveSettings(ctx context.Context, set Settings) error {
	return s.setValue(ctx, s.db, "settings", set)
}

func (s *Store) value(ctx context.Context, key string, v any) (bool, error) {
	return readValue(ctx, s.db, key, v)
}

func readValue(ctx context.Context, q querier, key string, v any) (bool, error) {
	var raw string
	err := q.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), v)
}

func (s *Store) setValue(ctx context.Context, q querier, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, string(raw))
	return err
}

// Names of the secrets.
const (
	MailPassword  = "secret.mail_password"
	SMTPPassword  = "secret.smtp_password"
	AIToken       = "secret.ai_token"
	NtfyToken     = "secret.ntfy_token"
	TelegramToken = "secret.telegram_token"
	MapKey        = "secret.map_key"
	GraphSecret   = "secret.graph_secret" // of the app
	GraphToken    = "secret.graph_token"  // of the person who signed in

	OutsidePassword = "secret.outside_password"
	OutsideCipher   = "secret.outside_cipher" // what the copies are encrypted with
)

// Secret returns a stored secret, "" if there is none.
func (s *Store) Secret(ctx context.Context, name string) (string, error) {
	var sealed string
	ok, err := s.value(ctx, name, &sealed)
	if err != nil || !ok || sealed == "" {
		return "", err
	}
	return s.box.Unseal(name, sealed)
}

// AsOf does something as if it were another time. Only for the sample data, before anybody else is there.
func (s *Store) AsOf(at time.Time, do func() error) error {
	now := s.now
	defer func() { s.now = now }()
	s.now = func() time.Time { return at }
	return do()
}

// SetSecret stores a secret encrypted; "" removes it.
func (s *Store) SetSecret(ctx context.Context, name, value string) error {
	if value == "" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", name)
		return err
	}
	return s.setValue(ctx, s.db, name, s.box.Seal(name, value))
}
