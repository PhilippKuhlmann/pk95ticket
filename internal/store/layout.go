package store

import (
	"context"
	"encoding/json"
)

// Layout is how somebody has arranged the page of the day: tiles in a grid of twelve columns. Left, Right
// and Off are the two columns it was before 0.16; the page makes a grid of them once it is arranged again.
type Layout struct {
	Tiles []Tile    `json:"tiles,omitempty"`
	Own   []OwnTile `json:"own,omitempty"`
	Home  bool      `json:"home"`            // begin there after signing in
	Phone []string  `json:"phone,omitempty"` // the order on a phone, if it is not that of the grid

	Left  []string `json:"left,omitempty"`
	Right []string `json:"right,omitempty"`
	Off   []string `json:"off,omitempty"`
}

// Tile is where one stands and how large it is, in columns and rows.
type Tile struct {
	Key string `json:"key"`
	X   int    `json:"x"`
	Y   int    `json:"y"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

// OwnTile is one somebody has made: a number or a list.
type OwnTile struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Show   string `json:"show"`   // count or list
	Source string `json:"source"` // tickets, or a number of the day
	Query  string `json:"query"`  // of the tickets, as in the address of their list
	Tone   string `json:"tone"`   // colour, "" = none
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
