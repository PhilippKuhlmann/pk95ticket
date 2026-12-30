package store

import (
	"context"
	"encoding/json"
)

// Layout is how somebody has arranged the page of the day: the tiles in both columns, from top to bottom.
type Layout struct {
	Left  []string `json:"left"`
	Right []string `json:"right"`
	Off   []string `json:"off"`  // put away; a tile named nowhere is newer than the layout
	Home  bool     `json:"home"` // begin there after signing in
}

// Layout returns that of a user, nil if they never changed it.
func (s *Store) Layout(ctx context.Context, user int64) (*Layout, error) {
	var raw string
	if err := s.db.QueryRowContext(ctx, "SELECT layout FROM users WHERE id = ?", user).Scan(&raw); err != nil || raw == "" {
		return nil, err
	}
	var l Layout
	return &l, json.Unmarshal([]byte(raw), &l)
}

// SetLayout changes it, nil goes back to the usual one.
func (s *Store) SetLayout(ctx context.Context, user int64, l *Layout) error {
	raw := ""
	if l != nil {
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	return changed(s.db.ExecContext(ctx, "UPDATE users SET layout = ? WHERE id = ?", raw, user))
}
