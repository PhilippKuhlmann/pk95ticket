// PK95 Ticket is a ticket system for IT service providers: one Go program with SQLite and an
// embedded web interface in the PK95 design.
package main

import (
	"bufio"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // the container has no time zones of its own

	"golang.org/x/term"

	"pk95ticket/internal/api"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/backup"
	"pk95ticket/internal/demo"
	"pk95ticket/internal/graph"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/routine"
	"pk95ticket/internal/store"
)

// version is set at build time (-ldflags "-X main.version=1.2.3").
var version = "0.17.0"

//go:embed web
var web embed.FS

func main() {
	if len(os.Args) > 1 {
		if os.Args[1] == "version" {
			fmt.Printf("pk95ticket %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
			return
		}
		if os.Args[1] == "reset-login" && len(os.Args) == 3 {
			if err := resetLogin(os.Args[2]); err != nil {
				fmt.Fprintln(os.Stderr, "Fehler:", err)
				os.Exit(1)
			}
			return
		}
		if os.Args[1] == "decrypt" && len(os.Args) == 3 {
			if err := decrypt(os.Args[2]); err != nil {
				fmt.Fprintln(os.Stderr, "Fehler:", err)
				os.Exit(1)
			}
			return
		}
		fmt.Fprintln(os.Stderr, "Aufruf: pk95ticket [version | reset-login <Benutzername> | decrypt <Sicherung.zip.age>]\nEinstellungen kommen aus Umgebungsvariablen, siehe README.")
		os.Exit(2)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

// resetLogin is the way back in for somebody who lost password and passkeys.
func resetLogin(login string) error {
	st, err := store.Open(env("PK95TICKET_DATA_DIR", "data"))
	if err != nil {
		return err
	}
	defer st.Close()
	password, err := api.ResetLogin(context.Background(), st, login)
	if err != nil {
		return fmt.Errorf("Benutzer %q: %w", login, err)
	}
	fmt.Printf("Neues Passwort für %s: %s\nBitte nach der Anmeldung ändern.\n", login, password)
	return nil
}

// decrypt opens a copy of a backup that lay outside. It needs nothing but the file and its password.
func decrypt(name string) error {
	fmt.Fprint(os.Stderr, "Passwort der Sicherung: ")
	var password string
	if in := int(os.Stdin.Fd()); term.IsTerminal(in) {
		raw, err := term.ReadPassword(in)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		password = string(raw)
	} else {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		password = strings.TrimRight(line, "\r\n")
	}
	file, err := backup.DecryptFile(name, password)
	if err == nil {
		fmt.Println("Entschlüsselt:", file)
	}
	return err
}

func env(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

func run() error {
	listen, dir := env("PK95TICKET_LISTEN", ":8097"), env("PK95TICKET_DATA_DIR", "data")
	isDemo := env("PK95_DEMO", "") == "1"
	if isDemo {
		tmp, err := os.MkdirTemp("", "pk95ticket-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		dir = tmp
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	st, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer st.Close()
	if isDemo {
		if err := demo.Seed(context.Background(), st); err != nil {
			return err
		}
		slog.Info("demo with sample data", "login", demo.Login)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	helper := &assist.Service{Store: st, Demo: isDemo}
	worker := &inbox.Worker{Store: st, AI: helper, Graph: graph.New(), Off: isDemo}
	saver := &backup.Runner{Store: st, Dir: env("PK95TICKET_BACKUP_DIR", filepath.Join(dir, "backups")), Off: isDemo}
	files, err := fs.Sub(web, "web")
	if err != nil {
		return err
	}
	server, err := api.New(api.Config{Version: version, Store: st, Inbox: worker, AI: helper, Backup: saver, Web: files, DataDir: dir, Demo: isDemo,
		TrustedProxies: os.Getenv("PK95_TRUSTED_PROXIES")})
	if err != nil {
		return err
	}
	users, err := st.Users(ctx)
	if err != nil {
		return err
	}
	if code, err := server.PrepareSetup(len(users)); err != nil {
		return err
	} else if code != "" {
		slog.Info("first start: open the web interface and enter this code", "setup_code", code)
	}

	stopped := make(chan struct{})
	go func() {
		var both sync.WaitGroup
		both.Go(func() { worker.Run(ctx) })
		both.Go(func() { saver.Run(ctx) })
		both.Go(func() { routine.Run(ctx, st) })
		both.Wait()
		close(stopped)
	}()
	srv := &http.Server{Addr: listen, Handler: server, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 5 * time.Minute,
		WriteTimeout: 5 * time.Minute, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("PK95 Ticket is running", "listen", listen, "version", version)
	select {
	case <-ctx.Done():
	case err := <-failed:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	bye, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(bye)
	select { // the worker finishes the mail it is at
	case <-stopped:
	case <-bye.Done():
	}
	return err
}
