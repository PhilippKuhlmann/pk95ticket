package backup

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pk95ticket/internal/store"
)

func unzip(t *testing.T, file, dir string) {
	t.Helper()
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		in, _ := f.Open()
		data, _ := io.ReadAll(in)
		path := filepath.Join(dir, f.Name)
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A backup is only worth something if it comes back: unpacked, it is a working installation.
func TestBackupComesBack(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.AddTicket(ctx, store.Ticket{Title: "Wichtig", Status: "new", Priority: "normal", Source: "app"}, "x")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddFiles(ctx, id, []store.Upload{{Name: "a.txt", Mime: "text/plain", Data: []byte("Inhalt")}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSecret(ctx, store.MailPassword, "geheim"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Store: st, Dir: filepath.Join(t.TempDir(), "neu")}
	if err := r.Create(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := r.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("backups: %v, %v", list, err)
	}
	if info, _ := os.Stat(filepath.Join(r.Dir, list[0].Name)); info.Mode().Perm() != 0o600 {
		t.Errorf("only the app may read it: %v", info.Mode())
	}
	dir := t.TempDir()
	unzip(t, filepath.Join(r.Dir, list[0].Name), dir)
	back, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	d, err := back.Detail(ctx, id)
	if err != nil || d.Title != "Wichtig" || len(d.Files) != 1 {
		t.Fatalf("ticket: %+v, %v", d, err)
	}
	if data, _ := os.ReadFile(back.FilePath(d.Files[0].Path)); string(data) != "Inhalt" {
		t.Errorf("file: %q", data)
	}
	if v, err := back.Secret(ctx, store.MailPassword); v != "geheim" {
		t.Errorf("secret: %q, %v", v, err)
	}
}

func TestNightly(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := &Runner{Store: st, Dir: t.TempDir()}
	set, _ := st.Settings(ctx)
	set.BackupKeep = 2
	_ = st.SaveSettings(ctx, set)
	count := func() int { l, _ := r.List(); return len(l) }
	today := time.Now()
	at := func(h int) time.Time {
		return time.Date(today.Year(), today.Month(), today.Day(), h, 5, 0, 0, time.Local)
	}
	r.step(ctx, at(1))
	if count() != 0 {
		t.Error("not before its hour")
	}
	r.step(ctx, at(2))
	r.step(ctx, at(3))
	if count() != 1 {
		t.Errorf("once a day, got %d", count())
	}
	for _, old := range []string{"pk95ticket-20200101-020000.zip", "pk95ticket-20200102-020000.zip", "fremd.zip"} {
		_ = os.WriteFile(filepath.Join(r.Dir, old), nil, 0o600)
	}
	time.Sleep(1100 * time.Millisecond) // the name has seconds
	if err := r.Create(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "fremd.zip")); count() != 2 || err != nil {
		t.Errorf("the newest stay, and files of others: %d, %v", count(), err)
	}

	r.Dir = filepath.Join(r.Dir, "fremd.zip", "x") // cannot be made
	if r.Create(ctx) == nil {
		t.Error("want an error")
	}
	if b, _ := st.BackupState(ctx); b.Error == "" || b.Day == "" {
		t.Errorf("state: %+v", b)
	}
	if n, _ := st.Notices(ctx); len(n) != 1 || n[0].Kind != store.NoticeTrouble {
		t.Errorf("somebody has to hear about it: %+v", n)
	}
}
