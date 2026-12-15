package store

import (
	"context"
	"database/sql"
)

const sqlCreateCategories = `CREATE TABLE library_categories (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL COLLATE NOCASE UNIQUE,
 sort_order INTEGER NOT NULL
);
ALTER TABLE library_entries ADD COLUMN category_id INTEGER REFERENCES library_categories(id) ON DELETE SET NULL;`

const sqlCategoryAppearance = `ALTER TABLE library_categories ADD COLUMN icon TEXT NOT NULL DEFAULT 'folder';
ALTER TABLE library_categories ADD COLUMN color TEXT;`

type Category struct {
	ID                int64
	Name, Icon, Color string
	SortOrder         int
}

// SeedCategories appends missing defaults once, including for existing v4
// libraries. An empty list after the user removes every category is intentional.
func (s *Store) SeedCategories(ctx context.Context, defaults, legacy []Category) (returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	const seededKey = "library_categories_seeded"
	const version = "2"
	var marker []byte
	switch err := tx.QueryRowContext(ctx, sqlGetSelectSettings, seededKey).Scan(&marker); err {
	case nil:
		// The original boolean marker predates preset artwork. Only fill in
		// untouched folder icons, without re-adding removed or renamed presets.
		if string(marker) != "true" {
			return tx.Commit()
		}
		for _, c := range legacy {
			if _, err := tx.ExecContext(ctx, `UPDATE library_categories SET icon=?,color=NULLIF(?,'')
 WHERE name=? COLLATE BINARY AND icon='folder' AND color IS NULL`, c.Icon, c.Color, c.Name); err != nil {
				return err
			}
		}
	case sql.ErrNoRows:
		for _, c := range defaults {
			if _, err := tx.ExecContext(ctx, `INSERT INTO library_categories(name,icon,color,sort_order)
 VALUES(?,?,NULLIF(?,''),(SELECT COALESCE(MAX(sort_order),-1)+1 FROM library_categories))
 ON CONFLICT(name) DO NOTHING`, c.Name, c.Icon, c.Color); err != nil {
				return err
			}
		}
	default:
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlPutInsertSettings, seededKey, []byte(version)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,icon,COALESCE(color,''),sort_order FROM library_categories ORDER BY sort_order,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Icon, &c.Color, &c.SortOrder); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s *Store) SaveCategory(ctx context.Context, c Category) (Category, error) {
	if c.Icon == "" {
		c.Icon = "folder"
	}
	if c.ID == 0 {
		err := s.db.QueryRowContext(ctx, `INSERT INTO library_categories(name,icon,color,sort_order)
 SELECT ?,?,NULLIF(?,''),COALESCE(MAX(sort_order),-1)+1 FROM library_categories RETURNING id,sort_order`, c.Name, c.Icon, c.Color).Scan(&c.ID, &c.SortOrder)
		return c, err
	}
	err := s.db.QueryRowContext(ctx, `UPDATE library_categories SET name=?,icon=?,color=NULLIF(?,'') WHERE id=? RETURNING sort_order`, c.Name, c.Icon, c.Color, c.ID).Scan(&c.SortOrder)
	return c, err
}

// CategoryDeletion lives only while the UI offers Undo. Read the actual
// membership in the same transaction as the delete, not from a UI snapshot.
type CategoryDeletion struct {
	Category Category
	entries  []int64
}

func (s *Store) DeleteCategory(ctx context.Context, id int64) (deleted CategoryDeletion, returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return deleted, err
	}
	defer rollback(tx, &returnErr)
	rows, err := tx.QueryContext(ctx, `SELECT id FROM library_entries WHERE category_id=? AND removed_at IS NULL`, id)
	if err != nil {
		return deleted, err
	}
	for rows.Next() {
		var entry int64
		if err = rows.Scan(&entry); err != nil {
			rows.Close()
			return deleted, err
		}
		deleted.entries = append(deleted.entries, entry)
	}
	if err = rows.Err(); err != nil {
		return deleted, err
	}
	c := &deleted.Category
	err = tx.QueryRowContext(ctx, `DELETE FROM library_categories WHERE id=? RETURNING id,name,icon,COALESCE(color,''),sort_order`, id).Scan(&c.ID, &c.Name, &c.Icon, &c.Color, &c.SortOrder)
	if err != nil {
		return deleted, err
	}
	return deleted, tx.Commit()
}

// Restore only still-unassigned entries. A later assignment or removal wins.
func (s *Store) RestoreCategory(ctx context.Context, deleted CategoryDeletion) (moves []CategoryMove, returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &returnErr)
	c := deleted.Category
	if _, err = tx.ExecContext(ctx, `INSERT INTO library_categories(id,name,icon,color,sort_order) VALUES(?,?,?,NULLIF(?,''),?)`, c.ID, c.Name, c.Icon, c.Color, c.SortOrder); err != nil {
		return nil, err
	}
	for _, id := range deleted.entries {
		result, err := tx.ExecContext(ctx, `UPDATE library_entries SET category_id=? WHERE id=? AND category_id IS NULL AND removed_at IS NULL`, c.ID, id)
		if err != nil {
			return nil, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n == 1 {
			moves = append(moves, CategoryMove{EntryID: id, To: c.ID})
		}
	}
	return moves, tx.Commit()
}

func (s *Store) OrderCategories(ctx context.Context, list []Category) (returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	for i, c := range list {
		var id int64
		if err := tx.QueryRowContext(ctx, `UPDATE library_categories SET sort_order=? WHERE id=? RETURNING id`, i, c.ID).Scan(&id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CategoryMove also describes an undo. A stale selection must never overwrite a newer move.
type CategoryMove struct{ EntryID, From, To int64 }

func (s *Store) MoveApps(ctx context.Context, moves []CategoryMove) (returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	for _, m := range moves {
		result, err := tx.ExecContext(ctx, `UPDATE library_entries SET category_id=NULLIF(?,0)
   WHERE id=? AND removed_at IS NULL AND COALESCE(category_id,0)=?`, m.To, m.EntryID, m.From)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return sql.ErrNoRows
		}
	}
	return tx.Commit()
}
