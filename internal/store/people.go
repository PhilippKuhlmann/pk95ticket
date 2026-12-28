package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"strings"
	"time"
)

// Roles of users.
const (
	Admin      = "admin"
	Technician = "technician"
)

// User signs in to the app.
type User struct {
	ID          int64  `json:"id"`
	Login       string `json:"login"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	Active      bool   `json:"active"`
	PasskeyOnly bool   `json:"passkey_only"` // the password alone does not sign in
	Password    string `json:"-"`            // bcrypt
}

const userColumns = "id, login, name, role, active, passkey_only, password"

func scanUser(row func(...any) error, u *User) error {
	return row(&u.ID, &u.Login, &u.Name, &u.Role, &u.Active, &u.PasskeyOnly, &u.Password)
}

// Users lists all users by name.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	return list(ctx, s.db, scanUser, "SELECT "+userColumns+" FROM users ORDER BY name COLLATE NOCASE")
}

// User returns one user.
func (s *Store) User(ctx context.Context, id int64) (*User, error) {
	return one(ctx, s.db, scanUser, "SELECT "+userColumns+" FROM users WHERE id = ?", id)
}

// UserByLogin returns the user with this login name.
func (s *Store) UserByLogin(ctx context.Context, login string) (*User, error) {
	return one(ctx, s.db, scanUser, "SELECT "+userColumns+" FROM users WHERE login = ?", login)
}

// AddUser stores a new user.
func (s *Store) AddUser(ctx context.Context, u User) (int64, error) {
	return inserted(s.db.ExecContext(ctx, "INSERT INTO users (login, name, role, active, password, created) VALUES (?,?,?,?,?,?)",
		u.Login, u.Name, u.Role, u.Active, u.Password, s.now().Unix()))
}

// AddFirstUser stores the first administrator; false if there already is a user.
func (s *Store) AddFirstUser(ctx context.Context, u User) (int64, bool, error) {
	id, err := inserted(s.db.ExecContext(ctx, `INSERT INTO users (login, name, role, active, password, created)
		SELECT ?,?,?,1,?,? WHERE NOT EXISTS (SELECT 1 FROM users)`, u.Login, u.Name, Admin, u.Password, s.now().Unix()))
	return id, id > 0, err
}

// UpdateUser changes a user. A new password or a lock ends the user's sessions, except keep.
// The last active administrator stays one (ErrInUse).
func (s *Store) UpdateUser(ctx context.Context, u User, keep string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		old, err := one(ctx, tx, scanUser, "SELECT "+userColumns+" FROM users WHERE id = ?", u.ID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET login=?, name=?, role=?, active=?, passkey_only=?, password=? WHERE id=?",
			u.Login, u.Name, u.Role, u.Active, u.PasskeyOnly, u.Password, u.ID); err != nil {
			return err
		}
		var admins int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE role = ? AND active = 1", Admin).Scan(&admins); err != nil {
			return err
		}
		if admins == 0 {
			return ErrInUse
		}
		if old.Password != u.Password || !u.Active {
			_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token <> ?", u.ID, tokenHash(keep))
		}
		return err
	})
}

func tokenHash(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

const (
	sessionIdle = 12 * time.Hour
	rememberFor = 30 * 24 * time.Hour
)

// AddSession starts a session; only the hash of its token is stored.
func (s *Store) AddSession(ctx context.Context, token string, user int64, remember bool) error {
	now := s.now().Unix()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE (remember = 0 AND seen < ?) OR created < ?",
		now-int64(sessionIdle/time.Second), now-int64(rememberFor/time.Second)); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO sessions (token, user_id, created, seen, remember) VALUES (?,?,?,?,?)",
		tokenHash(token), user, now, now, remember)
	return err
}

// SessionUser returns the active user of a session, ErrNotFound if it is over.
func (s *Store) SessionUser(ctx context.Context, token string) (*User, error) {
	now := s.now().Unix()
	hash := tokenHash(token)
	var seen int64
	u, err := one(ctx, s.db, func(row func(...any) error, u *User) error {
		return row(&u.ID, &u.Login, &u.Name, &u.Role, &u.Active, &u.PasskeyOnly, &u.Password, &seen)
	}, `SELECT u.id, u.login, u.name, u.role, u.active, u.passkey_only, u.password, s.seen FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token = ? AND u.active = 1 AND s.created > ? AND (s.remember = 1 OR s.seen > ?)`,
		hash, now-int64(rememberFor/time.Second), now-int64(sessionIdle/time.Second))
	if err != nil {
		return nil, err
	}
	if now-seen > 60 {
		_, _ = s.db.ExecContext(ctx, "UPDATE sessions SET seen = ? WHERE token = ?", now, hash)
	}
	return u, nil
}

// EndSession signs a session out.
func (s *Store) EndSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token = ?", tokenHash(token))
	return err
}

// Customer is who the work is done for.
type Customer struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Number    string `json:"number"`
	Contact   string `json:"contact"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	Street    string `json:"street"`
	Zip       string `json:"zip"`
	City      string `json:"city"`
	MailMatch string `json:"mail_match"` // further addresses and domains, separated by commas
	Interval  int    `json:"interval"`   // 0 = general
	Grouping  string `json:"grouping"`   // "" = general
	Note      string `json:"note"`
	Archived  bool   `json:"archived"`
	Open      int    `json:"open"`   // open tickets
	Alerts    bool   `json:"alerts"` // PK95 Monitoring may report here
}

const customerColumns = `id, name, number, contact, email, phone, street, zip, city, mail_match, interval, grouping, note, archived,
	(SELECT COUNT(*) FROM tickets t WHERE t.customer_id = customers.id AND t.status IN ('new','open','waiting')), alert_hash <> ''`

func scanCustomer(row func(...any) error, c *Customer) error {
	return row(&c.ID, &c.Name, &c.Number, &c.Contact, &c.Email, &c.Phone, &c.Street, &c.Zip, &c.City, &c.MailMatch,
		&c.Interval, &c.Grouping, &c.Note, &c.Archived, &c.Open, &c.Alerts)
}

// Customers lists all customers by name.
func (s *Store) Customers(ctx context.Context) ([]Customer, error) {
	return list(ctx, s.db, scanCustomer, "SELECT "+customerColumns+" FROM customers ORDER BY name COLLATE NOCASE")
}

// Customer returns one customer.
func (s *Store) Customer(ctx context.Context, id int64) (*Customer, error) {
	return one(ctx, s.db, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE id = ?", id)
}

// SaveCustomer adds (ID 0) or changes a customer.
func (s *Store) SaveCustomer(ctx context.Context, c Customer) (int64, error) {
	args := []any{c.Name, c.Number, c.Contact, c.Email, c.Phone, c.Street, c.Zip, c.City, c.MailMatch, c.Interval, c.Grouping, c.Note, c.Archived}
	if c.ID == 0 {
		return inserted(s.db.ExecContext(ctx, `INSERT INTO customers (name, number, contact, email, phone, street, zip, city, mail_match,
			interval, grouping, note, archived) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...))
	}
	return c.ID, changed(s.db.ExecContext(ctx, `UPDATE customers SET name=?, number=?, contact=?, email=?, phone=?, street=?, zip=?, city=?,
		mail_match=?, interval=?, grouping=?, note=?, archived=? WHERE id=?`, append(args, c.ID)...))
}

// CustomerByMail finds the customer an address belongs to: first the exact address, then its
// domain. 0 if there is none or more than one, for a wrong customer is worse than none.
func (s *Store) CustomerByMail(ctx context.Context, address string) (int64, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	_, domain, ok := strings.Cut(address, "@")
	if !ok {
		return 0, nil
	}
	customers, err := s.Customers(ctx)
	if err != nil {
		return 0, err
	}
	var exact, byDomain []int64
	for _, c := range customers {
		if c.Archived {
			continue
		}
		isExact, isDomain := strings.EqualFold(c.Email, address), false
		for _, m := range strings.Split(strings.ToLower(c.MailMatch), ",") {
			m = strings.TrimSpace(m)
			switch {
			case m == "":
			case m == address:
				isExact = true
			case strings.TrimPrefix(m, "@") == domain:
				isDomain = true
			}
		}
		if isExact {
			exact = append(exact, c.ID)
		}
		if isDomain {
			byDomain = append(byDomain, c.ID)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], nil
	case len(exact) == 0 && len(byDomain) == 1:
		return byDomain[0], nil
	}
	return 0, nil
}
