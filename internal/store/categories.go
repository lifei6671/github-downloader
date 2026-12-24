package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
)

const (
	seededKey            = "library_categories_seeded"
	previousCategorySeed = "2"
	categorySeedVersion  = "3"
)

type Category struct {
	ID                int64
	Name, Icon, Color string
	SortOrder         int
}

type CategoryPresets struct {
	Previous, Current []Category
}

// Only upgrade the original preset list. A reordered, renamed or deleted
// category reflects the user's choices, including an intentionally empty list.
func (s *Store) SeedCategories(ctx context.Context, preferred, alternate CategoryPresets) (returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	var marker []byte
	switch err := tx.QueryRowContext(ctx, sqlGetSelectSettings, seededKey).Scan(&marker); err {
	case nil:
		legacy := string(marker) == legacySeeded
		if !legacy && string(marker) != previousCategorySeed {
			return tx.Commit()
		}
		if legacy {
			for _, c := range append(preferred.Previous, alternate.Previous...) {
				if _, err := tx.ExecContext(ctx, sqlUpdateSeedAppearance, c.Icon, c.Color, c.Name); err != nil {
					return err
				}
			}
		}
		list, err := readCategories(tx.QueryContext(ctx, sqlListCategories))
		if err != nil {
			return err
		}
		for _, presets := range []CategoryPresets{preferred, alternate} {
			if presets.untouched(list) {
				if err := presets.upgrade(ctx, tx, list); err != nil {
					return err
				}
				break
			}
		}
	case sql.ErrNoRows:
		for _, c := range preferred.Current {
			if _, err := tx.ExecContext(ctx, sqlSeedCategory, c.Name, c.Icon, c.Color); err != nil {
				return err
			}
		}
	default:
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlPutInsertSettings, seededKey, []byte(categorySeedVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

func (p CategoryPresets) untouched(list []Category) bool {
	if len(list) != len(p.Previous) {
		return false
	}
	for n, c := range list {
		want := p.Previous[n]
		if c.SortOrder != n || c.Name != want.Name {
			return false
		}
		if c.Icon != want.Icon || c.Color != want.Color {
			return false
		}
	}
	return true
}

func (p CategoryPresets) upgrade(ctx context.Context, tx *sql.Tx, list []Category) error {
	next := len(p.Current)
	for _, old := range list {
		if slices.ContainsFunc(p.Current, func(c Category) bool { return strings.EqualFold(c.Name, old.Name) }) {
			continue
		}
		// Keep obsolete categories with any memberships, including removed apps.
		if _, err := tx.ExecContext(ctx, sqlRetireUnusedPreset, old.ID); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRowContext(ctx, sqlSetCategoryOrder, next, old.ID).Scan(&id); err == sql.ErrNoRows {
			continue
		} else if err != nil {
			return err
		}
		next++
	}
	for n, c := range p.Current {
		if _, err := tx.ExecContext(ctx, sqlUpgradePreset, c.Name, c.Icon, c.Color, n); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	return readCategories(s.db.QueryContext(ctx, sqlListCategories))
}

func readCategories(rows *sql.Rows, err error) ([]Category, error) {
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
	if c.Icon == emptyString {
		c.Icon = defaultCategoryIcon
	}
	if c.ID == unsetID {
		err := s.db.QueryRowContext(ctx, sqlCreateCategory, c.Name, c.Icon, c.Color).Scan(&c.ID, &c.SortOrder)
		return c, err
	}
	err := s.db.QueryRowContext(ctx, sqlUpdateCategory, c.Name, c.Icon, c.Color, c.ID).Scan(&c.SortOrder)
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
	rows, err := tx.QueryContext(ctx, sqlCategoryEntryIDs, id)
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
	err = tx.QueryRowContext(ctx, sqlDeleteCategory, id).Scan(&c.ID, &c.Name, &c.Icon, &c.Color, &c.SortOrder)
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
	if _, err = tx.ExecContext(ctx, sqlRestoreCategory, c.ID, c.Name, c.Icon, c.Color, c.SortOrder); err != nil {
		return nil, err
	}
	for _, id := range deleted.entries {
		result, err := tx.ExecContext(ctx, sqlRestoreCategoryEntry, c.ID, id)
		if err != nil {
			return nil, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n == oneRow {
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
		if err := tx.QueryRowContext(ctx, sqlSetCategoryOrder, i, c.ID).Scan(&id); err != nil {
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
		result, err := tx.ExecContext(ctx, sqlMoveEntry, m.To, m.EntryID, m.From)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != oneRow {
			return sql.ErrNoRows
		}
	}
	return tx.Commit()
}

const (
	defaultCategoryIcon = "folder"
	legacySeeded        = "true"

	sqlCategoryEntryIDs = `SELECT id FROM active_library_entries WHERE category_id=?`
	sqlMoveEntry        = `UPDATE library_entries SET category_id=?
   WHERE id=? AND removed_at=-9223372036854775808 AND category_id=?`
	sqlCreateCategory = `INSERT INTO library_categories(name,icon,color,sort_order)
 SELECT ?,?,?,COALESCE(MAX(sort_order),-1)+1 FROM library_categories WHERE id>0 RETURNING id,sort_order`
	sqlDeleteCategory       = `DELETE FROM library_categories WHERE id=? AND id>0 RETURNING id,name,icon,color,sort_order`
	sqlListCategories       = `SELECT id,name,icon,color,sort_order FROM library_categories WHERE id>0 ORDER BY sort_order,id`
	sqlRestoreCategory      = `INSERT INTO library_categories(id,name,icon,color,sort_order) VALUES(?,?,?,?,?)`
	sqlRestoreCategoryEntry = `UPDATE library_entries SET category_id=? WHERE id=? AND category_id=0 AND removed_at=-9223372036854775808`
	sqlRetireUnusedPreset   = `DELETE FROM library_categories WHERE id=? AND id>0
 AND NOT EXISTS (SELECT 1 FROM library_entries WHERE category_id=library_categories.id)`
	sqlUpgradePreset = `INSERT INTO library_categories(name,icon,color,sort_order) VALUES(?,?,?,?)
 ON CONFLICT(name) WHERE id>0 DO UPDATE SET name=excluded.name,icon=excluded.icon,color=excluded.color,sort_order=excluded.sort_order`
	sqlSeedCategory = `INSERT INTO library_categories(name,icon,color,sort_order)
 VALUES(?,?,?,(SELECT COALESCE(MAX(sort_order),-1)+1 FROM library_categories WHERE id>0))
 ON CONFLICT DO NOTHING`
	sqlSetCategoryOrder     = `UPDATE library_categories SET sort_order=? WHERE id=? AND id>0 RETURNING id`
	sqlUpdateCategory       = `UPDATE library_categories SET name=?,icon=?,color=? WHERE id=? AND id>0 RETURNING sort_order`
	sqlUpdateSeedAppearance = `UPDATE library_categories SET icon=?,color=?
 WHERE id>0 AND name=? COLLATE BINARY AND icon='folder' AND color=''`
)
