package store

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
)

// Rights. A role is a set of them, a user has one or more roles.
const (
	RightWork     = "work"     // work on tickets, record own times
	RightPlan     = "plan"     // check what comes in, assign people, priority and appointments
	RightJudge    = "judge"    // decide what is charged, correct the times of others
	RightHandover = "handover" // join tickets and hand them over
	RightCatalog  = "catalog"  // customers, services and material
	RightAdmin    = "admin"    // everything; only the role Administrator has it
)

// Rights that a role can be given.
var Rights = []string{RightWork, RightPlan, RightJudge, RightHandover, RightCatalog}

// The roles of a new installation. Administrator cannot be changed, the others can.
const (
	RoleAdmin      = 1
	RoleTechnician = 2
	RoleDispatcher = 3
	RoleBilling    = 4
)

// Role is a named set of rights.
type Role struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Rights []string `json:"rights"`
	Users  int      `json:"users"`
}

// Roles lists all roles.
func (s *Store) Roles(ctx context.Context) ([]Role, error) {
	return list(ctx, s.db, func(row func(...any) error, r *Role) error {
		var rights string
		err := row(&r.ID, &r.Name, &rights, &r.Users)
		r.Rights = strings.Fields(rights)
		return err
	}, "SELECT id, name, rights, (SELECT COUNT(*) FROM user_roles x WHERE x.role_id = roles.id) FROM roles ORDER BY id")
}

// SaveRole adds (ID 0) or changes a role. Administrator stays as it is.
func (s *Store) SaveRole(ctx context.Context, r Role) (int64, error) {
	rights := strings.Join(r.Rights, " ")
	if r.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO roles (name, rights) VALUES (?,?)", r.Name, rights))
	}
	return r.ID, changed(s.db.ExecContext(ctx, "UPDATE roles SET name = ?, rights = ? WHERE id = ? AND id <> ?", r.Name, rights, r.ID, RoleAdmin))
}

// DeleteRole removes a role nobody has (otherwise ErrInUse).
func (s *Store) DeleteRole(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM user_roles WHERE role_id = ?", id).Scan(&n); err != nil {
			return err
		}
		if n > 0 || id == RoleAdmin {
			return ErrInUse
		}
		return changed(tx.ExecContext(ctx, "DELETE FROM roles WHERE id = ?", id))
	})
}

// Can reports whether the user has one of the rights.
func (u *User) Can(rights ...string) bool {
	return slices.Contains(u.Rights, RightAdmin) || slices.ContainsFunc(rights, func(r string) bool { return slices.Contains(u.Rights, r) })
}

// readRoles takes apart what rolesOf puts together.
func (u *User) readRoles(raw string) {
	u.Roles, u.RoleNames, u.Rights = []int64{}, []string{}, []string{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.SplitN(line, "|", 3)
		if len(f) != 3 {
			continue
		}
		id, _ := strconv.ParseInt(f[0], 10, 64)
		u.Roles, u.RoleNames = append(u.Roles, id), append(u.RoleNames, f[2])
		for _, r := range strings.Fields(f[1]) {
			if !slices.Contains(u.Rights, r) {
				u.Rights = append(u.Rights, r)
			}
		}
	}
}

func setRoles(ctx context.Context, tx *sql.Tx, user int64, roles []int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM user_roles WHERE user_id = ?", user); err != nil {
		return err
	}
	for _, r := range roles {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO user_roles (user_id, role_id) VALUES (?,?)", user, r); err != nil {
			return err
		}
	}
	return nil
}
