package store

import (
	"context"
	"database/sql"
)

// Service is a service of the catalog.
type Service struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Unit     string `json:"unit"` // hour or flat
	Price    int64  `json:"price"`
	Interval int    `json:"interval"` // 0 = general
	Archived bool   `json:"archived"`
}

func scanService(row func(...any) error, v *Service) error {
	return row(&v.ID, &v.Name, &v.Unit, &v.Price, &v.Interval, &v.Archived)
}

const serviceColumns = "id, name, unit, price, interval, archived"

// Services lists the catalog of services.
func (s *Store) Services(ctx context.Context) ([]Service, error) {
	return list(ctx, s.db, scanService, "SELECT "+serviceColumns+" FROM services ORDER BY unit DESC, name COLLATE NOCASE")
}

// Service returns one service.
func (s *Store) Service(ctx context.Context, id int64) (*Service, error) {
	return one(ctx, s.db, scanService, "SELECT "+serviceColumns+" FROM services WHERE id = ?", id)
}

// SaveService adds (ID 0) or changes a service. Tickets keep the price they were given.
func (s *Store) SaveService(ctx context.Context, v Service) (int64, error) {
	if v.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO services (name, unit, price, interval, archived) VALUES (?,?,?,?,?)",
			v.Name, v.Unit, v.Price, v.Interval, v.Archived))
	}
	return v.ID, changed(s.db.ExecContext(ctx, "UPDATE services SET name=?, unit=?, price=?, interval=?, archived=? WHERE id=?",
		v.Name, v.Unit, v.Price, v.Interval, v.Archived, v.ID))
}

// Material is an article of the material database.
type Material struct {
	ID       int64  `json:"id"`
	Number   string `json:"number"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Price    int64  `json:"price"`
	Archived bool   `json:"archived"`
}

func scanMaterial(row func(...any) error, v *Material) error {
	return row(&v.ID, &v.Number, &v.Name, &v.Unit, &v.Price, &v.Archived)
}

const materialColumns = "id, number, name, unit, price, archived"

// Materials searches the material database by number and name; every word has to match.
func (s *Store) Materials(ctx context.Context, query string, archived bool, limit int) ([]Material, int, error) {
	where, args := "WHERE 1=1", []any{}
	if !archived {
		where += " AND archived = 0"
	}
	where, args = words(where, args, query, "number || ' ' || name")
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM materials "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	out, err := list(ctx, s.db, scanMaterial, "SELECT "+materialColumns+" FROM materials "+where+" ORDER BY name COLLATE NOCASE LIMIT ?", append(args, limit)...)
	return out, total, err
}

// Material returns one article.
func (s *Store) Material(ctx context.Context, id int64) (*Material, error) {
	return one(ctx, s.db, scanMaterial, "SELECT "+materialColumns+" FROM materials WHERE id = ?", id)
}

// SaveMaterial adds (ID 0) or changes an article.
func (s *Store) SaveMaterial(ctx context.Context, v Material) (int64, error) {
	if v.ID == 0 {
		return inserted(s.db.ExecContext(ctx, "INSERT INTO materials (number, name, unit, price, archived) VALUES (?,?,?,?,?)",
			v.Number, v.Name, v.Unit, v.Price, v.Archived))
	}
	return v.ID, changed(s.db.ExecContext(ctx, "UPDATE materials SET number=?, name=?, unit=?, price=?, archived=? WHERE id=?",
		v.Number, v.Name, v.Unit, v.Price, v.Archived, v.ID))
}

// ImportMaterials adds the articles; one with a known number is updated instead.
func (s *Store) ImportMaterials(ctx context.Context, rows []Material) (added, updated int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, v := range rows {
			if v.Number != "" {
				res, err := tx.ExecContext(ctx, "UPDATE materials SET name=?, unit=?, price=?, archived=0 WHERE number=?", v.Name, v.Unit, v.Price, v.Number)
				if err != nil {
					return err
				}
				if n, _ := res.RowsAffected(); n > 0 {
					updated++
					continue
				}
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO materials (number, name, unit, price) VALUES (?,?,?,?)", v.Number, v.Name, v.Unit, v.Price); err != nil {
				return err
			}
			added++
		}
		return nil
	})
	return added, updated, err
}
