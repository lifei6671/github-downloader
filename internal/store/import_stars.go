package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// RepositoryIdentities supplies the two lookup tables used by Star imports.
func (s *Store) RepositoryIdentities(ctx context.Context) (map[int64]bool, map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, sqlRepositoryIdentities)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	ids, paths := make(map[int64]bool), make(map[string]int64)
	for rows.Next() {
		var id int64
		var repo string
		if err = rows.Scan(&id, &repo); err != nil {
			return nil, nil, err
		}
		ids[id] = true
		paths[strings.ToLower(repo)] = id
	}
	return ids, paths, rows.Err()
}

func (s *Store) WasRemoved(ctx context.Context, id int64) (bool, error) {
	var when int64
	err := s.db.QueryRowContext(ctx, sqlImportRemovedAt, id).Scan(&when)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return when != noTimestamp, err
}

type StarEntry struct {
	ID       int64
	Repo     string
	Metadata any
	Fetched  time.Time
}
type ImportResult struct{ Added, Skipped, Conflicts, Failed, Canceled int }

var ErrImportCategory = errors.New(errMsgCategoryMissing)

// ImportBatch rechecks identity and category in the same write transaction.
// Existing subscriptions are read-only even when a repository has moved.
func (s *Store) ImportBatch(ctx context.Context, items []StarEntry, category int64, valid func() bool) (result ImportResult, returnErr error) {
	return s.importEntries(ctx, items, category, valid, initialReleaseKey)
}

const MarketImport = "market_import"

func (s *Store) ImportMarket(ctx context.Context, item StarEntry) (ImportResult, error) {
	return s.importEntries(ctx, []StarEntry{item}, unsetID, func() bool { return ctx.Err() == nil }, MarketImport)
}
func (s *Store) importEntries(ctx context.Context, items []StarEntry, category int64, valid func() bool, kind string) (result ImportResult, returnErr error) {
	if len(items) > MaxImportBatch {
		return result, errors.New(errMsgBatchSize)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer rollback(tx, &returnErr)
	if category != unsetID {
		var exists bool
		if err = tx.QueryRowContext(ctx, sqlImportCategoryExists, category).Scan(&exists); err != nil {
			return result, err
		}
		if !exists {
			return result, ErrImportCategory
		}
	}
	now := time.Now()
	var batch ImportResult
	for _, item := range items {
		if item.ID <= unsetID {
			return result, errors.New(errMsgMissingGitHubRepositoryID)
		}
		var removed, personal int64
		err = tx.QueryRowContext(ctx, sqlImportPrevious, item.ID).Scan(&removed, &personal)
		existing := err == nil
		if existing && removed == noTimestamp {
			batch.Skipped++
			continue
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		var conflict bool
		if err = tx.QueryRowContext(ctx, sqlImportAlreadyAdded, item.Repo, item.ID).Scan(&conflict); err != nil {
			return result, err
		}
		if conflict {
			batch.Conflicts++
			continue
		}
		// A provisional entry can already have downloads, preferences and a
		// category. Bind its identity without replacing the user's settings.
		var provisional int64
		err = tx.QueryRowContext(ctx, sqlImportEntryID, item.Repo).Scan(&provisional)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return result, err
		}
		bind := provisional > unsetID && !existing
		if bind {
			if _, err = tx.ExecContext(ctx, sqlDownloadEntryUpdateLibraryEntries, item.ID, item.Repo, provisional); err != nil {
				return result, err
			}
			if kind != MarketImport {
				batch.Skipped++
				continue
			}
		}
		data, err := json.Marshal(item.Metadata)
		if err != nil {
			return result, err
		}
		// A restored bookmark keeps the user's category. Star imports use the explicit destination.
		destination := category
		if kind == MarketImport && existing {
			destination = personal
		}
		id := provisional
		if bind {
			// Keep the existing category, tracking preference and API cooldown.
			_, err = tx.ExecContext(ctx, sqlPutInsertSettings, RepositoryMetadataKey(id), data)
		} else {
			id, err = addRepository(ctx, tx, item.Repo, item.ID, destination, data, now, item.Fetched)
		}
		if err != nil {
			return result, err
		}
		// Keep a staggered fallback for failed anonymous first checks.
		due, observed := int64(noTimestamp), int64(noTimestamp)
		if kind == MarketImport {
			observed = timestamp(now)
		} else {
			due = timestamp(now.Add(initialDelayMinutes*time.Minute + time.Duration((id%secondsPerDay)*scheduleMultiplier%secondsPerDay)*time.Second))
		}
		if _, err = tx.ExecContext(ctx, sqlSaveRefreshInsertRefreshState, id, kind, due, noTimestamp, observed, noTimestamp, emptyCount, emptyString); err != nil {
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

const (
	errMsgBatchSize         = "oversized import batch"
	errMsgCategoryMissing   = "import category no longer exists"
	initialDelayMinutes     = 5
	initialReleaseKey       = "initial_release"
	MaxImportBatch          = 100
	scheduleMultiplier      = 7919
	secondsPerDay           = 86400
	sqlImportAlreadyAdded   = "SELECT EXISTS(SELECT 1 FROM library_entries WHERE repo=? AND repository_id>0 AND repository_id<>?)"
	sqlImportCategoryExists = "SELECT EXISTS(SELECT 1 FROM library_categories WHERE id=?)"
	sqlImportEntryID        = "SELECT id FROM active_library_entries WHERE repo=? AND repository_id=0"
	sqlImportPrevious       = "SELECT removed_at,category_id FROM library_entries WHERE repository_id=? AND repository_id>0"
	sqlImportRemovedAt      = "SELECT removed_at FROM library_entries WHERE repository_id=? AND repository_id>0"
)
