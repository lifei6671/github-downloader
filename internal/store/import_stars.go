package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type StarEntry struct {
	ID       int64
	Repo     string
	Metadata any
	Fetched  time.Time
}
type ImportResult struct{ Added, Skipped, Conflicts, Failed, Canceled int }

var ErrImportCategory = errors.New("import category no longer exists")

// ImportBatch rechecks identity and category in the same write transaction.
// Existing subscriptions are read-only even when a repository has moved.
func (s *Store) ImportBatch(ctx context.Context, items []StarEntry, category int64, valid func() bool) (result ImportResult, returnErr error) {
	if len(items) > 100 {
		return result, errors.New("oversized import batch")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer rollback(tx, &returnErr)
	if category != 0 {
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM library_categories WHERE id=?)", category).Scan(&exists); err != nil {
			return result, err
		}
		if !exists {
			return result, ErrImportCategory
		}
	}
	now := time.Now()
	var batch ImportResult
	for _, item := range items {
		if item.ID <= 0 {
			return result, errors.New(errMsgMissingGitHubRepositoryID)
		}
		var removed sql.NullInt64
		err = tx.QueryRowContext(ctx, "SELECT removed_at FROM library_entries WHERE repository_id=?", item.ID).Scan(&removed)
		if err == nil && !removed.Valid {
			batch.Skipped++
			continue
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		var conflict bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM library_entries WHERE repo=? AND repository_id<>?)", item.Repo, item.ID).Scan(&conflict); err != nil {
			return result, err
		}
		if conflict {
			batch.Conflicts++
			continue
		}
		// A provisional entry can already have downloads, preferences and a
		// category. Bind its identity without replacing the user's settings.
		var provisional int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM library_entries WHERE repo=? AND repository_id IS NULL AND removed_at IS NULL", item.Repo).Scan(&provisional)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		if provisional > 0 && !removed.Valid {
			if _, err = tx.ExecContext(ctx, sqlDownloadEntryUpdateLibraryEntries, item.ID, item.Repo, provisional); err != nil {
				return result, err
			}
			batch.Skipped++
			continue
		}
		data, err := json.Marshal(item.Metadata)
		if err != nil {
			return result, err
		}
		id, err := addRepository(ctx, tx, item.Repo, item.ID, category, data, now, item.Fetched)
		if err != nil {
			return result, err
		}
		// Keep a staggered fallback for failed anonymous first checks.
		due := now.Add(5*time.Minute + time.Duration((id%86400)*7919%86400)*time.Second)
		if _, err = tx.ExecContext(ctx, sqlSaveRefreshInsertRefreshState, id, "initial_release", timestamp(due), nil, nil, nil, 0, ""); err != nil {
			return result, err
		}
		batch.Added++
	}
	if !valid() {
		return result, context.Canceled
	}
	if err = tx.Commit(); err != nil {
		return result, err
	}
	return batch, nil
}
