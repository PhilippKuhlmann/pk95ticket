// PK95 Ticket is a ticket system for IT service providers: one Go program with SQLite and an
// embedded web interface in the PK95 design.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the container has no time zones of its own

	"pk95ticket/internal/api"
	"pk95ticket/internal/assist"
	"pk95ticket/internal/demo"
	"pk95ticket/internal/inbox"
	"pk95ticket/internal/store"
)

// version is set at build time (-ldflags "-X main.version=1.2.3").
var version = "0.2.0"

//go:embed web
var web embed.FS

func main() {
	if len(os.Args) > 1 {
		if os.Args[1] == "version" {
			fmt.Printf("pk95ticket %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
			return
		}
		fmt.Fprintln(os.Stderr, "Aufruf: pk95ticket [version]\nEinstellungen kommen aus Umgebungsvariablen, siehe README.")
		os.Exit(2)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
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
	worker := &inbox.Worker{Store: st, AI: helper, Off: isDemo}
	files, err := fs.Sub(web, "web")
	if err != nil {
		return err
	}
	server, err := api.New(api.Config{Version: version, Store: st, Inbox: worker, AI: helper, Web: files, DataDir: dir, Demo: isDemo,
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
	go func() { worker.Run(ctx); close(stopped) }()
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
