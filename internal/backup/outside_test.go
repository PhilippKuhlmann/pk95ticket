package backup

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"pk95ticket/internal/store"
)

// nas is an SFTP server with a folder.
type nas struct {
	Outside
	root string

	mu    sync.Mutex
	keys  []ssh.Signer
	tried []string // passwords it was given
}

func newKey(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newNAS(t *testing.T) *nas {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	n := &nas{root: t.TempDir(), keys: []ssh.Signer{newKey(t)}}
	n.Outside = Outside{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, User: "ticket", Password: "richtig", Dir: "sicherung/ticket"}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go n.serve(conn)
		}
	}()
	return n
}

func (n *nas) serve(conn net.Conn) {
	defer conn.Close()
	conf := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.tried = append(n.tried, string(p)); string(p) != "richtig" {
			return nil, errors.New("no")
		}
		return nil, nil
	}}
	n.mu.Lock()
	for _, k := range n.keys {
		conf.AddHostKey(k)
	}
	n.mu.Unlock()
	_, channels, requests, err := ssh.NewServerConn(conn, conf)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for c := range channels {
		channel, requests, err := c.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range requests {
				_ = r.Reply(r.Type == "subsystem", nil)
			}
		}()
		s, err := sftp.NewServer(channel, sftp.WithServerWorkingDirectory(n.root))
		if err != nil {
			return
		}
		go func() { _ = s.Serve(); channel.Close() }()
	}
}

func (n *nas) passwords() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.tried)
}

func (n *nas) names(t *testing.T) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(n.root, n.Dir))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return strings.Join(out, " ")
}

// know confirms the server, as a person does in the settings.
func (n *nas) know(t *testing.T) {
	t.Helper()
	n.HostKey = ""
	var unknown *NewServer
	if err := n.Check(context.Background()); !errors.As(err, &unknown) {
		t.Fatalf("who is it? %v", err)
	}
	n.HostKey = unknown.HostKey
}

func TestOutsideKnowsItsServer(t *testing.T) {
	ctx, n := context.Background(), newNAS(t)
	n.know(t)
	if n.passwords() != 0 {
		t.Error("a server nobody has confirmed must not get the password")
	}
	if err := n.Check(ctx); err != nil {
		t.Fatal(err, errors.Unwrap(err))
	}
	if got := n.names(t); got != "" {
		t.Errorf("the check leaves nothing behind: %s", got)
	}
	wrong := n.Outside
	wrong.Password = "falsch"
	if err := wrong.Check(ctx); err == nil || !strings.Contains(err.Error(), "lehnt Benutzername oder Passwort ab") {
		t.Errorf("wrong password: %v", err)
	}

	// a server has several keys: the one we know counts, whatever it offers besides
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ssh.NewSignerFromKey(key)
	mine := n.keys[0]
	n.mu.Lock()
	n.keys = []ssh.Signer{other, mine}
	n.mu.Unlock()
	if err := n.Check(ctx); err != nil {
		t.Errorf("another key besides: %v", err)
	}
	before := n.passwords()
	for _, keys := range [][]ssh.Signer{{newKey(t)}, {other}} { // somebody else, also with another kind of key
		n.mu.Lock()
		n.keys = keys
		n.mu.Unlock()
		if err := n.Check(ctx); err == nil || !strings.Contains(err.Error(), "weist sich anders aus") {
			t.Errorf("changed key: %v", err)
		}
	}
	if n.passwords() != before {
		t.Error("somebody else got the password")
	}
}

func TestCopyOutside(t *testing.T) {
	ctx, n := context.Background(), newNAS(t)
	n.know(t)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.AddTicket(ctx, store.Ticket{Title: "Wichtig", Status: "new", Priority: "normal", Source: "app"}, "x")
	if err != nil {
		t.Fatal(err)
	}
	set, _ := st.Settings(ctx)
	set.OutsideOn, set.OutsideHost, set.OutsidePort, set.OutsideUser, set.OutsideDir, set.OutsideKeep = true, n.Host, n.Port, n.User, n.Dir, 2
	save := func() {
		t.Helper()
		if err := st.SaveSettings(ctx, set); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if err := st.SetSecret(ctx, store.OutsidePassword, "richtig"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Store: st, Dir: t.TempDir()}
	if err := r.Create(ctx); err != nil {
		t.Fatal(err)
	}
	before := n.passwords()
	if err := r.CopyOut(ctx); err == nil || n.passwords() != before {
		t.Error("neither to an unknown server nor without a password for the copy")
	}
	set.OutsideKey = n.HostKey
	save()
	if err := r.CopyOut(ctx); err == nil || n.passwords() != before {
		t.Error("nothing leaves the house unencrypted")
	}
	const cipher = "ein langes Passwort"
	if err := st.SetSecret(ctx, store.OutsideCipher, cipher); err != nil {
		t.Fatal(err)
	}

	folder := filepath.Join(n.root, n.Dir)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pk95ticket-20200101-020000.zip.age", "pk95ticket-20200102-020000.zip.age", "pk95ticket-20200103-020000.zip.age.part", "urlaub.jpg"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 1, 1, 10, 30, 0, 0, time.Local)
	r.copyOut(ctx, at)
	list, _ := r.List()
	name := list[0].Name + ".age"
	if got := n.names(t); got != "pk95ticket-20200102-020000.zip.age "+name+" urlaub.jpg" {
		t.Errorf("the latest two, and nothing that is not ours: %s", got)
	}
	state, _ := st.OutsideState(ctx)
	if state.Name != list[0].Name || state.Error != "" || state.Size == 0 {
		t.Errorf("state: %+v", state)
	}
	tries := n.passwords()
	if r.copyOut(ctx, at); n.passwords() != tries {
		t.Error("it is there already")
	}

	// what lies there says nothing, and comes back with its password only
	raw, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil || bytes.Contains(raw, []byte("secret.key")) || bytes.Contains(raw, []byte("Wichtig")) || !bytes.HasPrefix(raw, []byte("age-encryption.org/v1\n")) {
		t.Errorf("not encrypted: %v", err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, name)
	_ = os.WriteFile(file, raw, 0o600)
	if _, err := DecryptFile(file, "ein falsches Passwort"); err == nil {
		t.Error("opened with a wrong password")
	}
	broken := filepath.Join(dir, "kaputt.zip.age")
	_ = os.WriteFile(broken, raw[:len(raw)-10], 0o600)
	if _, err := DecryptFile(broken, cipher); err == nil {
		t.Error("half a copy must not pass for one")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.zip")); len(left) != 0 {
		t.Errorf("nothing stays of a failure: %v", left)
	}
	opened, err := DecryptFile(file, cipher)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecryptFile(file, cipher); err == nil {
		t.Error("never over a file that is there")
	}
	data := filepath.Join(dir, "daten")
	unzip(t, opened, data)
	back, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	if d, err := back.Detail(ctx, id); err != nil || d.Title != "Wichtig" {
		t.Errorf("ticket: %+v, %v", d, err)
	}

	// it fails: said once, tried again every hour, and the last good copy stays known
	_ = st.SetSecret(ctx, store.OutsidePassword, "falsch")
	_ = os.Remove(filepath.Join(r.Dir, list[0].Name))
	_ = os.WriteFile(filepath.Join(r.Dir, "pk95ticket-20300101-020000.zip"), []byte("neu"), 0o600)
	tries = n.passwords()
	r.copyOut(ctx, at)
	if r.copyOut(ctx, at); n.passwords() == tries {
		t.Error("not tried")
	}
	once := n.passwords()
	if r.copyOut(ctx, at); n.passwords() != once {
		t.Error("not every minute")
	}
	r.copyOut(ctx, at.Add(30*time.Minute))
	if n.passwords() == once {
		t.Error("again after an hour")
	}
	if state, _ = st.OutsideState(ctx); state.Name != list[0].Name || !strings.Contains(state.Error, "Passwort") {
		t.Errorf("state: %+v", state)
	}
	_ = st.SetSecret(ctx, store.OutsidePassword, "richtig")
	r.copyOut(ctx, at.Add(30*time.Minute))
	if state, _ = st.OutsideState(ctx); state.Name != "pk95ticket-20300101-020000.zip" || state.Error != "" {
		t.Errorf("state: %+v", state)
	}
}
