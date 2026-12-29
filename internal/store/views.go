package store

import "context"

// View is a filter of the list of tickets with a name.
type View struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Query  string `json:"query"`  // as in the address of the list
	Shared bool   `json:"shared"` // everybody has it
}

func scanView(row func(...any) error, v *View) error {
	return row(&v.ID, &v.UserID, &v.Name, &v.Query, &v.Shared)
}

// Views are those of a user and the shared ones.
func (s *Store) Views(ctx context.Context, user int64) ([]View, error) {
	return list(ctx, s.db, scanView, "SELECT id, user_id, name, query, shared FROM views WHERE user_id = ? OR shared = 1 ORDER BY shared, name COLLATE NOCASE, id", user)
}

// View returns one.
func (s *Store) View(ctx context.Context, id int64) (*View, error) {
	return one(ctx, s.db, scanView, "SELECT id, user_id, name, query, shared FROM views WHERE id = ?", id)
}

// SaveView adds (ID 0) or changes one.
func (s *Store) SaveView(ctx context.Context, v View) (int64, error) {
	if v.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO views (user_id, name, query, shared) VALUES (?,?,?,?)", v.UserID, v.Name, v.Query, v.Shared))
	}
	return v.ID, changed(s.db.ExecContext(ctx, "UPDATE views SET name = ?, query = ?, shared = ? WHERE id = ?", v.Name, v.Query, v.Shared, v.ID))
}

// DeleteView removes one.
func (s *Store) DeleteView(ctx context.Context, id int64) error {
	return changed(s.db.ExecContext(ctx, "DELETE FROM views WHERE id = ?", id))
}

// Skipped are the steps of the setup the owner does not need.
func (s *Store) Skipped(ctx context.Context) (steps []string, err error) {
	_, err = s.value(ctx, "setup.skipped", &steps)
	return steps, err
}

// SetSkipped changes them.
func (s *Store) SetSkipped(ctx context.Context, steps []string) error {
	return s.setValue(ctx, s.db, "setup.skipped", steps)
}
