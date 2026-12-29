package store

import (
	"context"
	"slices"
	"strings"
)

// Person is somebody to talk to at a customer: a name in our address book and nothing more. Who may sign
// in to the portal is a Contact.
type Person struct {
	ID         int64  `json:"id"`
	CustomerID int64  `json:"customer_id"`
	Name       string `json:"name"`
	Role       string `json:"role"` // what they do there
	Email      string `json:"email"`
	Phone      string `json:"phone"`
	Source     string `json:"source"` // "main" = the one of the customer, "portal" = has access there, "" = from the list
}

const personSelect = "SELECT id, customer_id, name, role, email, phone FROM persons "

func scanPerson(row func(...any) error, p *Person) error {
	return row(&p.ID, &p.CustomerID, &p.Name, &p.Role, &p.Email, &p.Phone)
}

// Persons are all one can talk to at a customer: the main one first, then the others by name. Those with
// access to the portal belong to them, unless their address is there already.
func (s *Store) Persons(ctx context.Context, customer int64) ([]Person, error) {
	c, err := s.Customer(ctx, customer)
	if err != nil {
		return nil, err
	}
	out := []Person{}
	if c.Contact != "" || c.Email != "" || c.Phone != "" {
		out = append(out, Person{CustomerID: c.ID, Name: c.Contact, Email: c.Email, Phone: c.Phone, Source: "main"})
	}
	more, err := list(ctx, s.db, scanPerson, personSelect+"WHERE customer_id = ? ORDER BY name COLLATE NOCASE, id", customer)
	if err != nil {
		return nil, err
	}
	out = append(out, more...)
	contacts, err := s.Contacts(ctx, customer)
	if err != nil {
		return nil, err
	}
	for _, k := range contacts {
		if k.Active && !slices.ContainsFunc(out, func(p Person) bool { return strings.EqualFold(p.Email, k.Email) }) {
			out = append(out, Person{ID: k.ID, CustomerID: k.CustomerID, Name: k.Name, Email: k.Email, Phone: k.Phone, Source: "portal"})
		}
	}
	return out, nil
}

// Person returns one from the list.
func (s *Store) Person(ctx context.Context, id int64) (*Person, error) {
	return one(ctx, s.db, scanPerson, personSelect+"WHERE id = ?", id)
}

// SavePerson adds (ID 0) or changes one. The customer stays the same for good.
func (s *Store) SavePerson(ctx context.Context, p Person) (int64, error) {
	if p.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO persons (customer_id, name, role, email, phone) VALUES (?,?,?,?,?)", p.CustomerID, p.Name, p.Role, p.Email, p.Phone))
	}
	return p.ID, changed(s.db.ExecContext(ctx, "UPDATE persons SET name=?, role=?, email=?, phone=? WHERE id=?", p.Name, p.Role, p.Email, p.Phone, p.ID))
}

// DeletePerson removes one; the tickets keep what they say.
func (s *Store) DeletePerson(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM persons WHERE id = ?", id))
}

// customerOfPerson finds the customer by the address of a person, 0 = none, or more than one.
func (s *Store) customerOfPerson(ctx context.Context, address string) (int64, error) {
	ids, err := list(ctx, s.db, func(row func(...any) error, id *int64) error { return row(id) },
		"SELECT DISTINCT p.customer_id FROM persons p JOIN customers c ON c.id = p.customer_id WHERE p.email = ? COLLATE NOCASE AND p.email <> '' AND c.archived = 0", address)
	if err != nil || len(ids) != 1 {
		return 0, err
	}
	return ids[0], nil
}
