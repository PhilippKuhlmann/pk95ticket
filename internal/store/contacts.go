package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Contact is somebody at a customer who may sign in to the portal. It has nothing in common with a
// User: other tables, other sessions, other routes.
type Contact struct {
	ID         int64  `json:"id"`
	CustomerID int64  `json:"customer_id"`
	Customer   string `json:"customer"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Phone      string `json:"phone"`
	AllTickets bool   `json:"all_tickets"` // of the customer, not only the own ones
	Active     bool   `json:"active"`
	Ready      bool   `json:"ready"`   // has a password
	Invited    int64  `json:"invited"` // until when the invitation is good, 0 = none
	Seen       int64  `json:"seen"`    // last visit
	Password   string `json:"-"`       // bcrypt
}

const contactSelect = `SELECT k.id, k.customer_id, c.name, k.name, k.email, k.phone, k.all_tickets, k.active, k.password,
	CASE WHEN k.invite IS NULL THEN 0 ELSE k.invite_until END, k.seen FROM contacts k JOIN customers c ON c.id = k.customer_id `

func scanContact(row func(...any) error, k *Contact) error {
	err := row(&k.ID, &k.CustomerID, &k.Customer, &k.Name, &k.Email, &k.Phone, &k.AllTickets, &k.Active, &k.Password, &k.Invited, &k.Seen)
	k.Ready = k.Password != ""
	return err
}

// Contacts lists those of a customer.
func (s *Store) Contacts(ctx context.Context, customer int64) ([]Contact, error) {
	return list(ctx, s.db, scanContact, contactSelect+"WHERE k.customer_id = ? ORDER BY k.name COLLATE NOCASE", customer)
}

// Contact returns one.
func (s *Store) Contact(ctx context.Context, id int64) (*Contact, error) {
	return one(ctx, s.db, scanContact, contactSelect+"WHERE k.id = ?", id)
}

// ContactByEmail returns the one with this address.
func (s *Store) ContactByEmail(ctx context.Context, email string) (*Contact, error) {
	return one(ctx, s.db, scanContact, contactSelect+"WHERE k.email = ?", strings.TrimSpace(email))
}

// SaveContact adds (ID 0) or changes one. The customer stays the same for good. Another address or a
// lock ends the sessions and an open invitation: both were for somebody else.
func (s *Store) SaveContact(ctx context.Context, k Contact) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if k.ID == 0 {
			id, err = inserted(tx.ExecContext(ctx, "INSERT INTO contacts (customer_id, name, email, phone, all_tickets, active, created) VALUES (?,?,?,?,?,1,?)",
				k.CustomerID, k.Name, k.Email, k.Phone, k.AllTickets, s.now().Unix()))
			return err
		}
		id = k.ID
		old, err := one(ctx, tx, scanContact, contactSelect+"WHERE k.id = ?", k.ID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE contacts SET name=?, email=?, phone=?, all_tickets=?, active=? WHERE id=?", k.Name, k.Email, k.Phone, k.AllTickets, k.Active, k.ID); err != nil {
			return err
		}
		if strings.EqualFold(old.Email, k.Email) && k.Active {
			return nil
		}
		if !strings.EqualFold(old.Email, k.Email) {
			if _, err := tx.ExecContext(ctx, "UPDATE contacts SET password = '' WHERE id = ?", k.ID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE contacts SET invite = NULL WHERE id = ?", k.ID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM contact_sessions WHERE contact_id = ?", k.ID)
		return err
	})
	return id, err
}

// DeleteContact removes one; the tickets stay.
func (s *Store) DeleteContact(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM contacts WHERE id = ?", id))
}

// Invite lets the holder of token set a password until then. Only its hash is stored, and an earlier
// invitation is over.
func (s *Store) Invite(ctx context.Context, id int64, token string, until time.Time) error {
	return changed(s.db.ExecContext(ctx, "UPDATE contacts SET invite = ?, invite_until = ? WHERE id = ? AND active = 1", tokenHash(token), until.Unix(), id))
}

// may is what every way into the portal asks for.
const may = "k.active = 1 AND c.archived = 0"

// Invited returns whom an invitation is for.
func (s *Store) Invited(ctx context.Context, token string) (*Contact, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	return one(ctx, s.db, scanContact, contactSelect+"WHERE k.invite = ? AND k.invite_until > ? AND "+may, tokenHash(token), s.now().Unix())
}

// AcceptInvite sets the password; the invitation is used up and all sessions end.
func (s *Store) AcceptInvite(ctx context.Context, token, password string) (*Contact, error) {
	k, err := s.Invited(ctx, token)
	if err != nil {
		return nil, err
	}
	return k, s.tx(ctx, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, "UPDATE contacts SET password = ?, invite = NULL, invite_until = 0 WHERE id = ? AND invite = ?", password, k.ID, tokenHash(token))); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM contact_sessions WHERE contact_id = ?", k.ID)
		return err
	})
}

// AddContactSession signs a contact in.
func (s *Store) AddContactSession(ctx context.Context, token string, contact int64, remember bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		now := s.now().Unix()
		if _, err := tx.ExecContext(ctx, "DELETE FROM contact_sessions WHERE (remember = 0 AND seen < ?) OR created < ?", now-int64(sessionIdle/time.Second), now-int64(rememberFor/time.Second)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE contacts SET seen = ? WHERE id = ?", now, contact); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO contact_sessions (token, contact_id, created, seen, remember) VALUES (?,?,?,?,?)", tokenHash(token), contact, now, now, remember)
		return err
	})
}

// SessionContact returns who is signed in, ErrNotFound if the session is over.
func (s *Store) SessionContact(ctx context.Context, token string) (*Contact, error) {
	now, hash := s.now().Unix(), tokenHash(token)
	k, err := one(ctx, s.db, scanContact, contactSelect+"JOIN contact_sessions z ON z.contact_id = k.id WHERE z.token = ? AND "+may+" AND z.created > ? AND (z.remember = 1 OR z.seen > ?)",
		hash, now-int64(rememberFor/time.Second), now-int64(sessionIdle/time.Second))
	if err == nil {
		_, _ = s.db.ExecContext(ctx, "UPDATE contact_sessions SET seen = ? WHERE token = ? AND seen < ?", now, hash, now-60)
	}
	return k, err
}

// EndContactSession signs out.
func (s *Store) EndContactSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM contact_sessions WHERE token = ?", tokenHash(token))
	return err
}

// theirs is the only condition under which a contact gets to see a ticket.
const theirs = "t.customer_id = ? AND t.hidden = 0 AND (? OR t.contact_id = ? OR (t.email <> '' AND t.email = ? COLLATE NOCASE))"

func (k *Contact) theirs() []any { return []any{k.CustomerID, k.AllTickets, k.ID, k.Email} }

// PortalTickets are the tickets a contact may see, the latest first.
func (s *Store) PortalTickets(ctx context.Context, k *Contact) ([]Ticket, error) {
	return list(ctx, s.db, scanTicket, ticketSelect+"WHERE "+theirs+" ORDER BY t.status = 'done', t.updated DESC, t.id DESC LIMIT 300", k.theirs()...)
}

// PortalDetail is one of them with everything on it. What of that leaves the house is decided in api.
func (s *Store) PortalDetail(ctx context.Context, k *Contact, id int64) (*Detail, error) {
	if _, err := one(ctx, s.db, scanTicket, ticketSelect+"WHERE t.id = ? AND "+theirs, append([]any{id}, k.theirs()...)...); err != nil {
		return nil, err
	}
	return s.Detail(ctx, id)
}

// PortalMessage stores what a contact wrote: a new ticket (t.ID 0) or an answer in one of theirs.
func (s *Store) PortalMessage(ctx context.Context, k *Contact, t Ticket, text string, uploads []Upload) (id int64, err error) {
	files, err := s.writeFiles(uploads)
	if err == nil {
		err = s.tx(ctx, func(tx *sql.Tx) error {
			kind := NoticeAnswer
			if id = t.ID; id == 0 {
				kind = NoticeNew
				t.CustomerID, t.ContactID, t.Source, t.Status = k.CustomerID, k.ID, "portal", StatusNew
				t.Contact, t.Email, t.Phone = k.Name, k.Email, k.Phone
				if id, err = s.insertTicket(ctx, tx, t); err != nil {
					return err
				}
				if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: "PK95 Ticket", Text: "Im Kundenportal angelegt"}); err != nil {
					return err
				}
			} else {
				old, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ? AND "+theirs, append([]any{id}, k.theirs()...)...)
				if err != nil {
					return err
				}
				if old.Billed != 0 {
					return ErrLocked
				}
			}
			if err := s.addEvent(ctx, tx, id, Event{Kind: "portal", Author: k.Name + " <" + k.Email + ">", Text: text}); err != nil {
				return err
			}
			if t.ID != 0 {
				if err := s.attention(ctx, tx, id); err != nil {
					return err
				}
			}
			if err := s.insertFiles(ctx, tx, id, "portal", files); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM suggestions WHERE ticket_id = ?", id); err != nil {
				return err
			}
			return s.addNotice(ctx, tx, kind, id, "")
		})
	}
	if err != nil {
		s.dropFiles(pathsOf(files))
	}
	return id, err
}
