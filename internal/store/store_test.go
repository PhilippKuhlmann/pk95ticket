package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// A database of 0.2.0, with prices in it, comes up to date without losing anything else.
func TestUpgradeDropsOnlyPrices(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "pk95ticket.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(append([]string{}, migrations[:2]...), `PRAGMA user_version = 2;
		INSERT INTO users VALUES (1, 'max', 'Max', 'x', 'admin', 1, 1);
		INSERT INTO services VALUES (1, 'Fernwartung', 'hour', 9000, 5, 0);
		INSERT INTO materials VALUES (1, 'K1', 'Kabel', 'm', 119, 0);
		INSERT INTO tickets (id, title, status, priority, source, created, updated, done, billed, bill) VALUES
			(1, 'Offen', 'open', 'normal', 'app', 1, 1, NULL, NULL, NULL),
			(2, 'Fertig', 'done', 'normal', 'app', 1, 1, 2, 3, '{"lines":[{"kind":"hour","name":"Fernwartung","worked":7,"billed":15,"price":9000,"amount":2250}],"worked":7,"billed":15,"net":2250,"grouping":"entry"}');
		INSERT INTO positions VALUES (1, 1, 1, 'Fernwartung', 'hour', 9000, 5, 0, 'Notiz', 1);
		INSERT INTO times VALUES (1, 1, 1, '2026-12-01', '09:00', 7, 'x', 1);
		INSERT INTO ticket_materials VALUES (1, 1, 1, 'K1', 'Kabel', 'm', 119, 2500, '', 1);
		INSERT INTO settings VALUES ('settings', '{"interval":15,"vat":1900,"ai_on":true,"ai_tasks":{"mail_ticket":{"on":false,"model":"m"}}}');`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	// what 0.4.0 knew as a running stopwatch goes on
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	d, err := st.Detail(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Positions) != 1 || d.Positions[0].Note != "Notiz" || d.Positions[0].Interval != 5 || len(d.Positions[0].Times) != 1 || d.Bill.Billed != 10 || d.Materials[0].Quantity != 2500 {
		t.Errorf("ticket: %+v", d)
	}
	if old, err := st.Detail(ctx, 2); err != nil || old.Bill.Billed != 15 || len(old.Bill.Lines) != 1 {
		t.Errorf("a ticket handed over before: %+v, %v", old, err)
	}
	set, err := st.Settings(ctx)
	if err != nil || !set.AIOn || set.AITasks[AIMail].On || !set.AITasks[AIAsk].On || !set.AIServices {
		t.Errorf("settings: %+v, %v", set, err)
	}
	if d.Charge != "" || !d.Accepted {
		t.Errorf("an open ticket: %+v", d.Ticket)
	}
	if u, err := st.User(ctx, 1); err != nil || !u.Can(RightAdmin) || len(u.Roles) != 1 {
		t.Errorf("the administrator stays one: %+v, %v", u, err)
	}
	if h, err := st.Handovers(ctx, 0); err != nil || len(h) != 1 || h[0].Billed != 15 || len(h[0].Lines) != 1 || h[0].Tickets[0].Number != "T-1002" {
		t.Errorf("what was handed over before: %+v, %v", h, err)
	}
	var left int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sqlite_master m, pragma_table_info(m.name) c WHERE c.name = 'price'").Scan(&left); err != nil || left != 0 {
		t.Errorf("columns with prices left: %d, %v", left, err)
	}
}

func TestUpgradeKeepsStopwatch(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "pk95ticket.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(append([]string{}, migrations[:5]...), `PRAGMA user_version = 5;
		INSERT INTO users (id, login, name, password, role, active, created) VALUES (3, 'anna', 'Anna', 'x', 'technician', 1, 1);
		INSERT INTO tickets (id, title, status, priority, source, created, updated) VALUES (7, 'x', 'open', 'normal', 'app', 1, 1);
		INSERT INTO timers (user_id, ticket_id, started) VALUES (3, 7, 1000);`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w, err := st.Watches(context.Background(), 3)
	if err != nil || len(w) != 1 || !w[0].Running || w[0].TicketID != 7 || w[0].Spans[0].Start != 1000 {
		t.Errorf("stopwatch: %+v, %v", w, err)
	}
	if err := st.DropWatch(context.Background(), w[0].ID, 3); err != nil {
		t.Error(err)
	}
	var left int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM watch_spans").Scan(&left); err != nil || left != 0 {
		t.Error("its spans go with it, also after the tables were made anew", left, err)
	}
	if u, _ := st.User(context.Background(), 3); !u.Can(RightWork) || u.Can(RightPlan, RightJudge, RightAdmin) {
		t.Errorf("technician: %+v", u)
	}
}

func TestUpgradeFindsAttachments(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "pk95ticket.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range append(append([]string{}, migrations[:6]...), `PRAGMA user_version = 6;
		INSERT INTO tickets (id, title, status, priority, source, created, updated) VALUES (1, 'x', 'new', 'normal', 'ai', 1, 1);
		INSERT INTO events (id, ticket_id, kind, author, text, created) VALUES (1, 1, 'event', '', '', 100), (2, 1, 'mail', '', '', 100), (3, 1, 'note', '', '', 900);
		INSERT INTO files (id, ticket_id, name, mime, size, path, created) VALUES (1, 1, 'Bild.png', 'image/png', 1, 'a', 100), (2, 1, 'Foto.jpg', 'image/jpeg', 1, 'b', 900);`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d, err := st.Detail(context.Background(), 1)
	if err != nil || d.Files[0].EventID != 2 || d.Files[1].EventID != 0 {
		t.Errorf("a picture of a mail and one somebody uploaded: %+v, %v", d.Files, err)
	}
}
