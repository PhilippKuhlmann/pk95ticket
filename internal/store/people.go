package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// User signs in to the app.
type User struct {
	ID          int64    `json:"id"`
	Login       string   `json:"login"`
	Name        string   `json:"name"`
	Roles       []int64  `json:"roles"`
	RoleNames   []string `json:"role_names"`
	Rights      []string `json:"rights"`
	Active      bool     `json:"active"`
	PasskeyOnly bool     `json:"passkey_only"` // the password alone does not sign in
	Password    string   `json:"-"`            // bcrypt
}

// rolesOf joins the roles of a user: id, rights and name, one per line.
const rolesOf = "(SELECT COALESCE(GROUP_CONCAT(r.id || '|' || r.rights || '|' || r.name, char(10)),'') FROM user_roles x JOIN roles r ON r.id = x.role_id WHERE x.user_id = users.id)"

const userColumns = "id, login, name, active, passkey_only, password, " + rolesOf

func scanUser(row func(...any) error, u *User) error {
	var roles string
	err := row(&u.ID, &u.Login, &u.Name, &u.Active, &u.PasskeyOnly, &u.Password, &roles)
	u.readRoles(roles)
	return err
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
func (s *Store) AddUser(ctx context.Context, u User) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if id, err = inserted(tx.ExecContext(ctx, "INSERT INTO users (login, name, active, password, created) VALUES (?,?,?,?,?)", u.Login, u.Name, u.Active, u.Password, s.now().Unix())); err != nil {
			return err
		}
		return setRoles(ctx, tx, id, u.Roles)
	})
	return id, err
}

// AddFirstUser stores the first administrator; false if there already is a user.
func (s *Store) AddFirstUser(ctx context.Context, u User) (id int64, ok bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO users (login, name, active, password, created)
			SELECT ?,?,1,?,? WHERE NOT EXISTS (SELECT 1 FROM users)`, u.Login, u.Name, u.Password, s.now().Unix())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		ok = true
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return setRoles(ctx, tx, id, []int64{RoleAdmin})
	})
	return id, ok, err
}

// UpdateUser changes a user. A new password or a lock ends the user's sessions, except keep.
// The last active administrator stays one (ErrInUse).
func (s *Store) UpdateUser(ctx context.Context, u User, keep string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		old, err := one(ctx, tx, scanUser, "SELECT "+userColumns+" FROM users WHERE id = ?", u.ID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET login=?, name=?, active=?, passkey_only=?, password=? WHERE id=?",
			u.Login, u.Name, u.Active, u.PasskeyOnly, u.Password, u.ID); err != nil {
			return err
		}
		if err := setRoles(ctx, tx, u.ID, u.Roles); err != nil {
			return err
		}
		var admins int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users u JOIN user_roles x ON x.user_id = u.id WHERE x.role_id = ? AND u.active = 1", RoleAdmin).Scan(&admins); err != nil {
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
		return scanUser(func(dest ...any) error { return row(append(dest, &seen)...) }, u)
	}, "SELECT "+strings.Replace(userColumns, "id, login", "users.id, login", 1)+`, s.seen FROM sessions s JOIN users ON users.id = s.user_id
		WHERE s.token = ? AND users.active = 1 AND s.created > ? AND (s.remember = 1 OR s.seen > ?)`,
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
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Number      string `json:"number"`
	Contact     string `json:"contact"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Street      string `json:"street"`
	Zip         string `json:"zip"`
	City        string `json:"city"`
	MailMatch   string `json:"mail_match"` // further addresses and domains, separated by commas
	Interval    int    `json:"interval"`   // 0 = general
	Grouping    string `json:"grouping"`   // "" = general
	Note        string `json:"note"`
	Archived    bool   `json:"archived"`
	Quota       int    `json:"quota"`        // minutes in a period that are part of a contract, 0 = none
	QuotaPeriod string `json:"quota_period"` // month, quarter or year
	SLA         *SLA   `json:"sla"`          // null = general
	Open        int    `json:"open"`         // open tickets
	Alerts      bool   `json:"alerts"`       // PK95 Monitoring may report here
	NoMap       bool   `json:"no_map"`       // a private person: the address does not go to the map service
}

const customerColumns = `id, name, number, contact, email, phone, street, zip, city, mail_match, interval, grouping, note, archived, quota, quota_period, sla,
	(SELECT COUNT(*) FROM tickets t WHERE t.customer_id = customers.id AND t.status IN ('new','open','waiting')), alert_hash <> '', no_map`

func scanCustomer(row func(...any) error, c *Customer) error {
	var sla string
	err := row(&c.ID, &c.Name, &c.Number, &c.Contact, &c.Email, &c.Phone, &c.Street, &c.Zip, &c.City, &c.MailMatch,
		&c.Interval, &c.Grouping, &c.Note, &c.Archived, &c.Quota, &c.QuotaPeriod, &sla, &c.Open, &c.Alerts, &c.NoMap)
	if err != nil {
		return err
	}
	return scanSLA(sla, c)
}

func scanSLA(raw string, c *Customer) error {
	if raw == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), &c.SLA)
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
	sla := ""
	if c.SLA != nil {
		raw, err := json.Marshal(c.SLA)
		if err != nil {
			return 0, err
		}
		sla = string(raw)
	}
	if c.QuotaPeriod == "" {
		c.QuotaPeriod = "month"
	}
	args := []any{c.Name, c.Number, c.Contact, c.Email, c.Phone, c.Street, c.Zip, c.City, c.MailMatch, c.Interval, c.Grouping, c.Note, c.Archived, c.Quota, c.QuotaPeriod, sla, c.NoMap}
	if c.ID == 0 {
		return inserted(s.db.ExecContext(ctx, `INSERT INTO customers (name, number, contact, email, phone, street, zip, city, mail_match,
			interval, grouping, note, archived, quota, quota_period, sla, no_map) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...))
	}
	return c.ID, changed(s.db.ExecContext(ctx, `UPDATE customers SET name=?, number=?, contact=?, email=?, phone=?, street=?, zip=?, city=?,
		mail_match=?, interval=?, grouping=?, note=?, archived=?, quota=?, quota_period=?, sla=?, no_map=? WHERE id=?`, append(args, c.ID)...))
}

// CustomerByMail finds the customer an address belongs to: first the exact address, then its
// domain. 0 if there is none or more than one, for a wrong customer is worse than none.
func (s *Store) CustomerByMail(ctx context.Context, address string) (int64, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	_, domain, ok := strings.Cut(address, "@")
	if !ok {
		return 0, nil
	}
	if k, err := s.ContactByEmail(ctx, address); err == nil {
		return k.CustomerID, nil // somebody we know by name
	} else if !errors.Is(err, ErrNotFound) {
		return 0, err
	}
	if id, err := s.customerOfPerson(ctx, address); err != nil || id != 0 {
		return id, err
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
