package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"pk95ticket/internal/store"
)

// Outside is another machine that gets a copy of every backup by SFTP: a NAS or a storage box.
type Outside struct {
	Host     string
	Port     int
	User     string
	Password string
	Dir      string
	HostKey  string // as in authorized_keys; "" = not known yet
}

// NewServer is the answer of a server nobody has confirmed yet. It has not got the password.
type NewServer struct {
	HostKey     string
	Fingerprint string
}

func (e *NewServer) Error() string { return "the server is not known yet: " + e.Fingerprint }

// Error is a failure with a German text for people.
type Error struct {
	Text string
	Err  error
}

func (e *Error) Error() string { return e.Text }
func (e *Error) Unwrap() error { return e.Err }

const (
	dialTimeout = 20 * time.Second
	copyTimeout = 6 * time.Hour // everything over a slow line
	workFactor  = 16            // 64 MB of memory for a moment; the default takes 256
)

var (
	outsideNames = regexp.MustCompile(`^pk95ticket-\d{8}-\d{6}\.zip\.age$`)
	outsideParts = regexp.MustCompile(`^pk95ticket-\d{8}-\d{6}\.zip\.age\.part$`)
)

// ValidHostKey reports whether a key can be read.
func ValidHostKey(v string) bool {
	_, _, _, _, err := ssh.ParseAuthorizedKey([]byte(v))
	return err == nil
}

// Fingerprint is how people compare a key, "" if there is none.
func Fingerprint(v string) string {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(v))
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(key)
}

// connect signs in. The password goes only to a server with the known key.
func (o Outside) connect(ctx context.Context) (*sftp.Client, func(), error) {
	addr := net.JoinHostPort(o.Host, strconv.Itoa(o.Port))
	var stop error // of the check of the key; the library wraps it beyond recognition
	conf := &ssh.ClientConfig{User: o.User, Timeout: dialTimeout, ClientVersion: "SSH-2.0-PK95Ticket",
		Auth: []ssh.AuthMethod{ssh.Password(o.Password), ssh.KeyboardInteractive(func(_, _ string, questions []string, echos []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range questions {
				if !echos[i] { // asks for the password
					answers[i] = o.Password
				}
			}
			return answers, nil
		})}}
	var known ssh.PublicKey
	if o.HostKey != "" {
		var err error
		if known, _, _, _, err = ssh.ParseAuthorizedKey([]byte(o.HostKey)); err != nil {
			return nil, nil, &Error{"Der gemerkte Schlüssel des Servers ist nicht lesbar. Prüfe die Verbindung noch einmal.", err}
		}
		conf.HostKeyAlgorithms = []string{known.Type()} // a server has several, we know this one
		if known.Type() == ssh.KeyAlgoRSA {
			conf.HostKeyAlgorithms = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
		}
	}
	conf.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
		switch {
		case known == nil:
			stop = &NewServer{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), ssh.FingerprintSHA256(key)}
		case !bytes.Equal(known.Marshal(), key.Marshal()):
			stop = &Error{"Der Server " + o.Host + " weist sich anders aus als bisher. Vielleicht wurde er neu eingerichtet, vielleicht gibt sich jemand für ihn aus. Prüfe die Verbindung unter Einstellungen, Sicherung noch einmal.", errors.New("host key has changed to " + ssh.FingerprintSHA256(key))}
		}
		return stop
	}
	conn, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, &Error{"Der Server " + addr + " ist nicht erreichbar.", err}
	}
	release := context.AfterFunc(ctx, func() { conn.Close() })
	fail := func(text string, err error) (*sftp.Client, func(), error) {
		release()
		conn.Close()
		if stop != nil {
			return nil, nil, stop
		}
		return nil, nil, &Error{text, err}
	}
	_ = conn.SetDeadline(time.Now().Add(dialTimeout))
	c, channels, requests, err := ssh.NewClientConn(conn, addr, conf)
	if err != nil {
		var changed *ssh.AlgorithmNegotiationError
		switch {
		case known != nil && errors.As(err, &changed):
			return fail("Der Server "+o.Host+" weist sich anders aus als bisher. Prüfe die Verbindung unter Einstellungen, Sicherung noch einmal.", err)
		case strings.Contains(err.Error(), "unable to authenticate"):
			return fail("Der Server lehnt Benutzername oder Passwort ab.", err)
		}
		return fail("Der Server antwortet nicht wie ein SFTP-Server. Stimmt der Port?", err)
	}
	_ = conn.SetDeadline(time.Time{})
	client := ssh.NewClient(c, channels, requests)
	files, err := sftp.NewClient(client)
	if err != nil {
		client.Close()
		return fail("Die Anmeldung klappt, aber der Server erlaubt kein SFTP.", err)
	}
	return files, func() { files.Close(); client.Close(); release() }, nil
}

func (o Outside) folder(c *sftp.Client) error {
	if o.Dir == "" {
		return nil
	}
	if err := c.MkdirAll(o.Dir); err != nil {
		return &Error{"Der Ordner „" + o.Dir + "“ lässt sich auf dem Server nicht anlegen.", err}
	}
	return nil
}

// Check signs in, writes a small file, reads it and removes it again. A *NewServer says who answered
// if nobody has confirmed that server yet.
func (o Outside) Check(ctx context.Context) error {
	c, done, err := o.connect(ctx)
	if err != nil {
		return err
	}
	defer done()
	if err := o.folder(c); err != nil {
		return err
	}
	want := []byte(rand.Text())
	name := path.Join(o.Dir, "pk95ticket-test-"+rand.Text()[:8])
	failed := func(err error) error {
		return &Error{"Die Anmeldung klappt, aber im Ordner lässt sich nichts speichern. Darf der Benutzer dort schreiben?", err}
	}
	f, err := c.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return failed(err)
	}
	_, err = f.Write(want)
	if err = errors.Join(err, f.Close()); err != nil {
		return failed(err)
	}
	defer c.Remove(name)
	in, err := c.Open(name)
	if err != nil {
		return failed(err)
	}
	defer in.Close()
	if got, err := io.ReadAll(io.LimitReader(in, 1000)); err != nil || !bytes.Equal(got, want) {
		return failed(errors.Join(err, errors.New("something else came back")))
	}
	return nil
}

type counter struct {
	io.Writer
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.Writer.Write(p)
	c.n += int64(n)
	return n, err
}

// put writes file encrypted, and removes all but the latest keep copies.
func (o Outside) put(ctx context.Context, file, cipher string, keep int) (int64, error) {
	in, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	c, done, err := o.connect(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	if err := o.folder(c); err != nil {
		return 0, err
	}
	name := filepath.Base(file) + ".age"
	target := path.Join(o.Dir, name)
	failed := func(err error) error {
		return &Error{"Die Kopie ist nicht vollständig angekommen. Ist auf dem Server noch Platz?", errors.Join(err, ctx.Err())}
	}
	// under another name until it is complete: half a backup must not look like one
	f, err := c.OpenFile(target+".part", os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return 0, failed(err)
	}
	out := &counter{Writer: f}
	err = Encrypt(out, in, cipher)
	if err = errors.Join(err, f.Close()); err != nil {
		return 0, failed(err)
	}
	if info, err := c.Stat(target + ".part"); err != nil || info.Size() != out.n {
		return 0, failed(errors.Join(err, errors.New("the size is another one")))
	}
	_ = c.Remove(target) // from an attempt before: not every server replaces a file
	if err := c.Rename(target+".part", target); err != nil {
		return 0, failed(err)
	}
	entries, err := c.ReadDir(cmpDir(o.Dir))
	if err != nil {
		return out.n, nil // the copy is there, that counts
	}
	var old []string
	for _, e := range entries {
		switch {
		case !e.Mode().IsRegular():
		case outsideNames.MatchString(e.Name()):
			old = append(old, e.Name())
		case outsideParts.MatchString(e.Name()):
			_ = c.Remove(path.Join(o.Dir, e.Name())) // a copy that broke off
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(old)))
	for _, name := range old[min(max(keep, 1), len(old)):] {
		if err := c.Remove(path.Join(o.Dir, name)); err != nil {
			slog.Warn("backup: an old copy stays outside", "name", name, "error", err)
		}
	}
	return out.n, nil
}

func cmpDir(dir string) string {
	if dir == "" {
		return "."
	}
	return dir
}

// Encrypt writes in to out so that only who knows the password can read it. The format is that of age
// (age-encryption.org): the copy can be opened without this program.
func Encrypt(out io.Writer, in io.Reader, password string) error {
	to, err := age.NewScryptRecipient(password)
	if err != nil {
		return err
	}
	to.SetWorkFactor(workFactor)
	w, err := age.Encrypt(out, to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, in); err != nil {
		return err
	}
	return w.Close()
}

// ErrPassword: the password does not open the copy.
var ErrPassword = errors.New("wrong password")

// Decrypt is the way back. What it has written is only good if there is no error.
func Decrypt(out io.Writer, in io.Reader, password string) error {
	id, err := age.NewScryptIdentity(password)
	if err != nil {
		return err
	}
	r, err := age.Decrypt(in, id)
	var wrong *age.NoIdentityMatchError
	if errors.As(err, &wrong) {
		return ErrPassword
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return err
}

// DecryptFile opens a copy from outside; the result lies beside it, without ".age".
func DecryptFile(name, password string) (string, error) {
	target, ok := strings.CutSuffix(name, ".age")
	if !ok {
		return "", fmt.Errorf("%s endet nicht auf .age", name)
	}
	in, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never over another one
	if err != nil {
		return "", err
	}
	err = Decrypt(out, in, password)
	if err = errors.Join(err, out.Close()); err != nil {
		os.Remove(target)
		if errors.Is(err, ErrPassword) {
			return "", errors.New("Das Passwort passt nicht zu dieser Sicherung.")
		}
		return "", err
	}
	return target, nil
}

// Target is where the settings say the copies go, and the password they are encrypted with.
func Target(ctx context.Context, st *store.Store, set store.Settings) (o Outside, cipher string, err error) {
	o = Outside{Host: set.OutsideHost, Port: set.OutsidePort, User: set.OutsideUser, Dir: set.OutsideDir, HostKey: set.OutsideKey}
	if o.Password, err = st.Secret(ctx, store.OutsidePassword); err != nil {
		return o, "", err
	}
	cipher, err = st.Secret(ctx, store.OutsideCipher)
	return o, cipher, err
}

// copyOut brings the latest backup outside if it is not there yet. After a failure it tries again every hour.
func (r *Runner) copyOut(ctx context.Context, now time.Time) {
	set, err := r.Store.Settings(ctx)
	if err != nil || !set.OutsideOn {
		return
	}
	list, err := r.List()
	if err != nil || len(list) == 0 {
		return
	}
	state, err := r.Store.OutsideState(ctx)
	if err != nil || state.Name == list[0].Name || (state.Error != "" && now.Minute() != 0) {
		return
	}
	if err := r.CopyOut(ctx); err != nil && ctx.Err() == nil {
		slog.Error("backup: copy outside failed", "error", err)
	}
}

// CopyOut brings the latest backup outside now.
func (r *Runner) CopyOut(ctx context.Context) error {
	r.out.Lock()
	defer r.out.Unlock()
	set, err := r.Store.Settings(ctx)
	if err != nil {
		return err
	}
	list, err := r.List()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return &Error{"Es gibt noch keine Sicherung zum Kopieren.", nil}
	}
	old, err := r.Store.OutsideState(ctx)
	if err != nil {
		return err
	}
	o, cipher, err := Target(ctx, r.Store, set)
	if err != nil {
		return err
	}
	if o.HostKey == "" || cipher == "" { // never to somebody unknown, never open
		return &Error{"Die Kopie nach draußen ist noch nicht fertig eingerichtet.", nil}
	}
	limited, cancel := context.WithTimeout(ctx, copyTimeout)
	defer cancel()
	size, err := o.put(limited, filepath.Join(r.Dir, list[0].Name), cipher, set.OutsideKeep)
	if err == nil {
		return r.Store.SetOutsideState(ctx, store.OutsideState{Name: list[0].Name, Size: size, At: time.Now().Unix()})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	state := old
	state.Error = "Die Kopie der Sicherung nach draußen hat nicht geklappt."
	var known *Error
	if errors.As(err, &known) {
		state.Error = known.Text
		slog.Error("backup: copy outside", "error", known.Err)
	}
	if old.Error == "" {
		if err := r.Store.AddTrouble(ctx, "Sicherung nach draußen: "+state.Error); err != nil {
			slog.Error("backup", "error", err)
		}
	}
	return errors.Join(err, r.Store.SetOutsideState(ctx, state))
}
