package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Project joins the tickets of a larger job, "a new server" for one customer. It is for us: the
// customer sees the tickets, not the project.
type Project struct {
	ID          int64  `json:"id"`
	Number      string `json:"number"`
	CustomerID  int64  `json:"customer_id"`
	Customer    string `json:"customer"`
	Title       string `json:"title"`
	Description string `json:"description"`
	LeadID      int64  `json:"lead_id"`
	Lead        string `json:"lead"`
	Due         string `json:"due"`
	Done        int64  `json:"done"`
	Created     int64  `json:"created"`

	// of its tickets
	Tickets     int    `json:"tickets"`
	TicketsDone int    `json:"tickets_done"`
	Planned     int    `json:"planned"` // minutes
	Worked      int    `json:"worked"`
	Next        string `json:"next"` // the day of the next appointment, "" = none
}

// ProjectNumber is what people call a project.
func ProjectNumber(id int64) string { return fmt.Sprintf("P-%d", id+firstNumber) }

// projectSelect knows what day it is: SQLite would have to guess the time zone.
func (s *Store) projectSelect() string {
	return `SELECT p.id, COALESCE(p.customer_id,0), COALESCE(c.name,''), p.title, p.description, COALESCE(p.lead_id,0), COALESCE(u.name,''), p.due, COALESCE(p.done,0), p.created,
	(SELECT COUNT(*) FROM tickets t WHERE t.project_id = p.id), (SELECT COUNT(*) FROM tickets t WHERE t.project_id = p.id AND t.status = 'done'),
	(SELECT COALESCE(SUM(t.planned),0) FROM tickets t WHERE t.project_id = p.id),
	(SELECT COALESCE(SUM(x.minutes),0) FROM times x JOIN positions q ON q.id = x.position_id JOIN tickets t ON t.id = q.ticket_id WHERE t.project_id = p.id),
	(SELECT COALESCE(MIN(a.day),'') FROM appointments a JOIN tickets t ON t.id = a.ticket_id WHERE t.project_id = p.id AND t.status <> 'done' AND a.day >= '` + s.now().Format(time.DateOnly) + `')
	FROM projects p LEFT JOIN customers c ON c.id = p.customer_id LEFT JOIN users u ON u.id = p.lead_id `
}

func scanProject(row func(...any) error, p *Project) error {
	err := row(&p.ID, &p.CustomerID, &p.Customer, &p.Title, &p.Description, &p.LeadID, &p.Lead, &p.Due, &p.Done, &p.Created, &p.Tickets, &p.TicketsDone, &p.Planned, &p.Worked, &p.Next)
	p.Number = ProjectNumber(p.ID)
	return err
}

// Projects lists projects: open, done or all; customer 0 = of everybody.
func (s *Store) Projects(ctx context.Context, state, query string, customer int64) ([]Project, error) {
	where, args := "WHERE 1=1", []any{}
	switch state {
	case "done":
		where += " AND p.done IS NOT NULL"
	case "all":
	default:
		where += " AND p.done IS NULL"
	}
	if customer > 0 {
		where, args = where+" AND p.customer_id = ?", append(args, customer)
	}
	where, args = words(where, args, query, fmt.Sprintf("'P-' || (p.id + %d) || ' ' || p.title || ' ' || COALESCE(c.name,'') || ' ' || p.description", firstNumber))
	return list(ctx, s.db, scanProject, s.projectSelect()+where+" ORDER BY p.done IS NOT NULL, p.done DESC, p.due = '', p.due, p.id LIMIT 300", args...)
}

// Project returns one.
func (s *Store) Project(ctx context.Context, id int64) (*Project, error) {
	return one(ctx, s.db, scanProject, s.projectSelect()+"WHERE p.id = ?", id)
}

// ProjectTickets are its tickets in their order.
func (s *Store) ProjectTickets(ctx context.Context, id int64) ([]Ticket, error) {
	return list(ctx, s.db, scanTicket, ticketSelect+"WHERE t.project_id = ? AND t.merged_into IS NULL ORDER BY t.project_rank, t.id", id)
}

// ProjectAppointments are those of its tickets that are still to come.
func (s *Store) ProjectAppointments(ctx context.Context, id int64) ([]Appointment, error) {
	return list(ctx, s.db, scanAppointment, appointmentSelect+"WHERE t.project_id = ? AND a.day >= ? ORDER BY a.day, a.start LIMIT 20", id, s.now().Format(time.DateOnly))
}

// SaveProject adds (ID 0) or changes one. With tickets of a customer in it, it stays with them.
func (s *Store) SaveProject(ctx context.Context, p Project) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		now := s.now().Unix()
		if p.ID == 0 {
			id, err = insertProject(ctx, tx, p, now)
			return err
		}
		id = p.ID
		var foreign int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tickets WHERE project_id = ? AND customer_id IS NOT NULL AND customer_id <> ?", p.ID, p.CustomerID).Scan(&foreign); err != nil {
			return err
		}
		if foreign > 0 {
			return ErrOtherCustomer
		}
		return changed(tx.ExecContext(ctx, "UPDATE projects SET customer_id = ?, title = ?, description = ?, lead_id = ?, due = ? WHERE id = ?", null(p.CustomerID), p.Title, p.Description, null(p.LeadID), p.Due, p.ID))
	})
	return id, err
}

func insertProject(ctx context.Context, q querier, p Project, now int64) (int64, error) {
	return inserted(q.ExecContext(ctx, "INSERT INTO projects (customer_id, title, description, lead_id, due, created) VALUES (?,?,?,?,?,?)", null(p.CustomerID), p.Title, p.Description, null(p.LeadID), p.Due, now))
}

// EndProject notes that a project is done, or goes on with it.
func (s *Store) EndProject(ctx context.Context, id int64, done bool) error {
	var at any
	if done {
		at = s.now().Unix()
	}
	return changed(s.db.ExecContext(ctx, "UPDATE projects SET done = ? WHERE id = ?", at, id))
}

// DeleteProject removes a project. Its tickets stay.
func (s *Store) DeleteProject(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, "DELETE FROM projects WHERE id = ?", id)); err != nil {
			return err
		}
		return s.follow(ctx, tx)
	})
}

const nextRank = "(SELECT COALESCE(MAX(project_rank),0) + 1 FROM tickets WHERE project_id = ?)"

// AddProjectTickets makes new tickets in a project, for its customer.
func (s *Store) AddProjectTickets(ctx context.Context, project int64, tickets []Ticket, service int64, author string) (ids []int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		p, err := one(ctx, tx, scanProject, s.projectSelect()+"WHERE p.id = ?", project)
		if err != nil {
			return err
		}
		var c Customer
		if p.CustomerID != 0 {
			found, err := one(ctx, tx, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE id = ?", p.CustomerID)
			if err != nil {
				return err
			}
			c = *found
		}
		for _, t := range tickets {
			t.CustomerID, t.Contact, t.Email, t.Phone, t.Source = p.CustomerID, c.Contact, c.Email, c.Phone, "project"
			id, err := s.insertTicket(ctx, tx, t)
			if err != nil {
				return err
			}
			if err := plan(ctx, tx, id, service, nil); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET planned = ?, project_id = ?, project_rank = "+nextRank+" WHERE id = ?", t.Planned, project, project, id); err != nil {
				return err
			}
			if err := s.addEvent(ctx, tx, id, Event{Kind: "event", Author: author, Text: "Angelegt im Projekt " + p.Number + " " + p.Title}); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		_, err = tx.ExecContext(ctx, "UPDATE projects SET done = NULL WHERE id = ?", project)
		return err
	})
	return ids, err
}

// PutIntoProject moves a ticket into a project, 0 = out of its project.
func (s *Store) PutIntoProject(ctx context.Context, ticket, project int64, author string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := unlocked(ctx, tx, ticket); err != nil {
			return err
		}
		t, err := one(ctx, tx, scanTicket, ticketSelect+"WHERE t.id = ?", ticket)
		if err != nil || t.ProjectID == project {
			return err
		}
		if project == 0 {
			if _, err := tx.ExecContext(ctx, "UPDATE tickets SET project_id = NULL, project_rank = 0 WHERE id = ?", ticket); err != nil {
				return err
			}
			if err := s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: "Aus dem Projekt „" + t.Project + "“ genommen"}); err != nil {
				return err
			}
			return s.follow(ctx, tx)
		}
		p, err := one(ctx, tx, scanProject, s.projectSelect()+"WHERE p.id = ?", project)
		if err != nil {
			return err
		}
		if t.CustomerID != 0 && t.CustomerID != p.CustomerID {
			return ErrOtherCustomer
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tickets SET customer_id = ?, project_id = ?, project_rank = "+nextRank+" WHERE id = ?", null(p.CustomerID), project, project, ticket); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: "Gehört zum Projekt " + p.Number + " " + p.Title}); err != nil {
			return err
		}
		return s.follow(ctx, tx)
	})
}

// OrderProject puts the tickets of a project into this order.
func (s *Store) OrderProject(ctx context.Context, project int64, tickets []int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for i, id := range tickets {
			if err := changed(tx.ExecContext(ctx, "UPDATE tickets SET project_rank = ? WHERE id = ? AND project_id = ?", i+1, id, project)); err != nil {
				return err
			}
		}
		return nil
	})
}

// CopyProject makes a new project like another one: the same tickets with their checklists, services
// and planned times, but nothing that happened in them.
func (s *Store) CopyProject(ctx context.Context, from int64, p Project, accepted bool, author string) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := one(ctx, tx, scanProject, s.projectSelect()+"WHERE p.id = ?", from); err != nil {
			return err
		}
		if id, err = insertProject(ctx, tx, p, s.now().Unix()); err != nil {
			return err
		}
		var c Customer
		if p.CustomerID != 0 {
			found, err := one(ctx, tx, scanCustomer, "SELECT "+customerColumns+" FROM customers WHERE id = ?", p.CustomerID)
			if err != nil {
				return err
			}
			c = *found
		}
		old, err := list(ctx, tx, scanTicket, ticketSelect+"WHERE t.project_id = ? AND t.merged_into IS NULL ORDER BY t.project_rank, t.id", from)
		if err != nil {
			return err
		}
		copies := map[int64]int64{}
		for i, t := range old {
			made, err := s.insertTicket(ctx, tx, Ticket{CustomerID: p.CustomerID, Title: t.Title, Description: t.Description, Status: StatusNew, Priority: t.Priority, Contact: c.Contact, Email: c.Email, Phone: c.Phone, Source: "project", Accepted: accepted})
			if err != nil {
				return err
			}
			for _, copy := range []struct {
				query string
				args  []any
			}{
				{"UPDATE tickets SET planned = ?, project_id = ?, project_rank = ? WHERE id = ?", []any{t.Planned, id, i + 1, made}},
				{"INSERT INTO tasks (ticket_id, text) SELECT ?, text FROM tasks WHERE ticket_id = ? ORDER BY id", []any{made, t.ID}},
				{`INSERT INTO positions (ticket_id, service_id, name, unit, interval, quantity, note, billable)
					SELECT ?, service_id, name, unit, interval, quantity, note, billable FROM positions WHERE ticket_id = ? AND unit = 'hour' ORDER BY id`, []any{made, t.ID}},
			} {
				if _, err := tx.ExecContext(ctx, copy.query, copy.args...); err != nil {
					return err
				}
			}
			if err := s.addEvent(ctx, tx, made, Event{Kind: "event", Author: author, Text: "Angelegt im Projekt " + ProjectNumber(id) + " " + p.Title}); err != nil {
				return err
			}
			copies[t.ID] = made
		}
		order, err := list(ctx, tx, func(row func(...any) error, v *[2]int64) error { return row(&v[0], &v[1]) },
			"SELECT a.ticket_id, a.after_id FROM ticket_after a JOIN tickets t ON t.id = a.ticket_id WHERE t.project_id = ?", from)
		if err != nil {
			return err
		}
		for _, v := range order {
			if copies[v[0]] == 0 || copies[v[1]] == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO ticket_after (ticket_id, after_id) VALUES (?,?)", copies[v[0]], copies[v[1]]); err != nil {
				return err
			}
		}
		for _, t := range old {
			if err := s.restAfter(ctx, tx, copies[t.ID], author); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// leaveProject takes a ticket out of a project that is not its customer's any more.
func (s *Store) leaveProject(ctx context.Context, tx *sql.Tx, ticket int64, author string) error {
	var title string
	err := tx.QueryRowContext(ctx, "SELECT p.title FROM tickets t JOIN projects p ON p.id = t.project_id WHERE t.id = ? AND COALESCE(t.customer_id,0) <> COALESCE(p.customer_id,0)", ticket).Scan(&title)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE tickets SET project_id = NULL, project_rank = 0 WHERE id = ?", ticket); err != nil {
		return err
	}
	return s.addEvent(ctx, tx, ticket, Event{Kind: "event", Author: author, Text: "Aus dem Projekt „" + strings.TrimSpace(title) + "“ genommen, es gehört einem anderen Kunden"})
}
