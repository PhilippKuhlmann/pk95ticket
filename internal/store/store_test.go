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
	var left int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sqlite_master m, pragma_table_info(m.name) c WHERE c.name = 'price'").Scan(&left); err != nil || left != 0 {
		t.Errorf("columns with prices left: %d, %v", left, err)
	}
}
