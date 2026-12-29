// Package backup writes everything into one file every night: database, files, mails and the key. On
// request another machine gets an encrypted copy of it.
package backup

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"pk95ticket/internal/store"
)

// Runner makes the backups.
type Runner struct {
	Store *store.Store
	Dir   string // where they go; best a mounted folder of another machine
	Off   bool   // demo

	mu  sync.Mutex
	out sync.Mutex // a copy outside takes its time, a new backup does not wait for it
}

// File is a finished backup.
type File struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Created int64  `json:"created"`
}

var names = regexp.MustCompile(`^pk95ticket-\d{8}-\d{6}\.zip$`)

// List returns the backups, newest first.
func (r *Runner) List() ([]File, error) {
	entries, err := os.ReadDir(r.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []File{}, nil
	}
	out := []File{}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && names.MatchString(e.Name()) && info.Mode().IsRegular() {
			out = append(out, File{e.Name(), info.Size(), info.ModTime().Unix()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, err
}

// Run makes a backup every night until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	if r.Off {
		return
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		r.step(ctx, time.Now())
		r.copyOut(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// step makes the backup of today once its hour has come. After a failure it tries again every hour.
func (r *Runner) step(ctx context.Context, now time.Time) {
	set, err := r.Store.Settings(ctx)
	if err != nil || !set.BackupOn || now.Hour() < set.BackupHour {
		return
	}
	state, err := r.Store.BackupState(ctx)
	if err != nil || state.Day == now.Format(time.DateOnly) || (state.Error != "" && now.Minute() != 0) {
		return
	}
	_ = r.Create(ctx)
}

// Create makes a backup now and removes the oldest.
func (r *Runner) Create(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	set, err := r.Store.Settings(ctx)
	if err != nil {
		return err
	}
	old, err := r.Store.BackupState(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	state := store.BackupState{Day: now.Format(time.DateOnly)}
	if err := r.write(ctx, now); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		slog.Error("backup failed", "error", err)
		state = store.BackupState{Day: old.Day, Error: "Die Sicherung nach " + r.Dir + " hat nicht geklappt. Ist der Ordner da, beschreibbar und noch Platz?"}
		if old.Error == "" {
			if err := r.Store.AddTrouble(ctx, state.Error); err != nil {
				slog.Error("backup", "error", err)
			}
		}
		return errors.Join(errors.New(state.Error), r.Store.SetBackupState(ctx, state))
	}
	files, err := r.List()
	for i := max(set.BackupKeep, 1); err == nil && i < len(files); i++ {
		err = os.Remove(filepath.Join(r.Dir, files[i].Name))
	}
	return errors.Join(err, r.Store.SetBackupState(ctx, state))
}

func (r *Runner) write(ctx context.Context, now time.Time) error {
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(r.Store.Dir(), "backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	db := filepath.Join(tmp, "pk95ticket.db")
	if err := r.Store.Snapshot(ctx, db); err != nil {
		return err
	}
	// under another name until it is complete: half a backup must not look like one
	target := filepath.Join(r.Dir, "pk95ticket-"+now.Format("20060102-150405")+".zip")
	f, err := os.OpenFile(target+".part", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(target + ".part")
	w := zip.NewWriter(f)
	err = add(w, db, "pk95ticket.db")
	if err == nil {
		err = add(w, filepath.Join(r.Store.Dir(), "secret.key"), "secret.key")
	}
	for _, sub := range []string{"files", "mails"} {
		entries, e := os.ReadDir(filepath.Join(r.Store.Dir(), sub))
		err = errors.Join(err, e)
		for _, entry := range entries {
			if err != nil || ctx.Err() != nil {
				break
			}
			if e := add(w, filepath.Join(r.Store.Dir(), sub, entry.Name()), sub+"/"+entry.Name()); !errors.Is(e, os.ErrNotExist) { // deleted meanwhile
				err = e
			}
		}
	}
	if err = errors.Join(err, ctx.Err(), w.Close(), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(target+".part", target)
}

func add(w *zip.Writer, path, name string) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := w.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return err
}
