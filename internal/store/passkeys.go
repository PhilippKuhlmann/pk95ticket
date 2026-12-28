package store

import (
	"context"
	"crypto/rand"
	"database/sql"
)

// Passkey signs a user in on one address.
type Passkey struct {
	ID         int64  `json:"id"`
	UserID     int64  `json:"-"`
	Name       string `json:"name"`
	Host       string `json:"host"` // it only works there
	Credential []byte `json:"-"`
	Data       string `json:"-"` // of the WebAuthn library
	Created    int64  `json:"created"`
	Used       int64  `json:"used"`
}

const passkeySelect = "SELECT id, user_id, name, host, credential, data, created, used FROM passkeys "

func scanPasskey(row func(...any) error, p *Passkey) error {
	return row(&p.ID, &p.UserID, &p.Name, &p.Host, &p.Credential, &p.Data, &p.Created, &p.Used)
}

// Passkeys lists those of a user.
func (s *Store) Passkeys(ctx context.Context, user int64) ([]Passkey, error) {
	return list(ctx, s.db, scanPasskey, passkeySelect+"WHERE user_id = ? ORDER BY id", user)
}

// PasskeyByCredential finds the passkey a browser answered with.
func (s *Store) PasskeyByCredential(ctx context.Context, credential []byte) (*Passkey, error) {
	return one(ctx, s.db, scanPasskey, passkeySelect+"WHERE credential = ?", credential)
}

// HasPasskeys reports whether anybody can sign in with a passkey on this host.
func (s *Store) HasPasskeys(ctx context.Context, host string) (has bool, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM passkeys WHERE host = ?)", host).Scan(&has)
	return has, err
}

// PasskeyHandle is the random name of an account for the authenticators.
func (s *Store) PasskeyHandle(ctx context.Context, user int64) (handle []byte, err error) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	if _, err := s.db.ExecContext(ctx, "UPDATE users SET handle = ? WHERE id = ? AND handle IS NULL", b, user); err != nil {
		return nil, err
	}
	err = s.db.QueryRowContext(ctx, "SELECT handle FROM users WHERE id = ?", user).Scan(&handle)
	return handle, err
}

// AddPasskey stores a new one.
func (s *Store) AddPasskey(ctx context.Context, p Passkey) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO passkeys (user_id, name, host, credential, data, created) VALUES (?,?,?,?,?,?)",
		p.UserID, p.Name, p.Host, p.Credential, p.Data, s.now().Unix())
	return err
}

// UsePasskey notes a sign-in. old is the state it was checked against: of two at the same time only
// one counts, so a copied key cannot slip by.
func (s *Store) UsePasskey(ctx context.Context, id int64, old, data string) error {
	return changed(s.db.ExecContext(ctx, "UPDATE passkeys SET data = ?, used = ? WHERE id = ? AND data = ?", data, s.now().Unix(), id, old))
}

// DeletePasskey removes one of a user's. The last one stays while the password alone does not sign in.
func (s *Store) DeletePasskey(ctx context.Context, user, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, "DELETE FROM passkeys WHERE id = ? AND user_id = ?", id, user)); err != nil {
			return err
		}
		var stuck bool
		if err := tx.QueryRowContext(ctx, "SELECT passkey_only = 1 AND NOT EXISTS (SELECT 1 FROM passkeys WHERE user_id = users.id) FROM users WHERE id = ?", user).Scan(&stuck); err != nil {
			return err
		}
		if stuck {
			return ErrInUse
		}
		return nil
	})
}
