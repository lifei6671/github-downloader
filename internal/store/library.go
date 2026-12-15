package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Entry identifies one repository. Repo holds the canonical owner/name.
type Entry struct {
	ID, RepositoryID, CategoryID int64
	Repo                         string
	Tracking, Pinned             bool
	SharedPath                   bool // Another known repository, possibly removed, used this path.
	AddedAt                      time.Time
	History                      []History
}

// BindReleaseCache isolates path-based caches once GitHub confirms path reuse.
func (s *Store) BindReleaseCache(ctx context.Context, repo string, repositoryID int64) error {
	return s.Put(ctx, pathReleaseRepository+strings.ToLower(repo), repositoryID)
}

// ReleaseCacheID returns zero for paths that still use the original cache keys.
func (s *Store) ReleaseCacheID(ctx context.Context, repo string) (int64, error) {
	var id int64
	err := s.Get(ctx, pathReleaseRepository+strings.ToLower(repo), &id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// History is the immutable result of a published download. Missing identifiers
// and completion times from old task snapshots remain zero in memory.
type History struct {
	TaskID, Path, Tag, Source                    string
	AssetID, ReleaseID, Size                     int64
	CompletedAt                                  time.Time
	Verified                                     bool
	Prerelease                                   bool
	UpdatedAt, SHA256, DigestSource, FinalSHA256 string
}

// Database timestamps are UTC nanoseconds. NULL is distinct from the Unix epoch.
func timestamp(t time.Time) sql.NullInt64 {
	if t.IsZero() {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.UnixNano(), Valid: true}
}

func instant(n sql.NullInt64) time.Time {
	if !n.Valid {
		return time.Time{}
	}
	return time.Unix(0, n.Int64).UTC()
}

// RecordDownload indexes a durable Completed task. Check the task ID before
// looking up its old repository path: the repository might have moved since.
func (s *Store) RecordDownload(ctx context.Context, repo string, repositoryID int64, h History) (returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	var exists bool
	if err = tx.QueryRowContext(ctx, sqlRecordDownloadSelectDownloadHistory, h.TaskID).Scan(&exists); err != nil || exists {
		return err
	}
	id, err := downloadEntry(ctx, tx, repo, repositoryID, h.CompletedAt)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, sqlRecordDownloadInsertDownloadHistory, h.TaskID, id, timestamp(h.CompletedAt), h.Path, h.Tag, h.ReleaseID, h.AssetID, h.Size, h.Source, h.Verified, h.UpdatedAt, h.SHA256, h.DigestSource, h.FinalSHA256, h.Prerelease)
	if err != nil {
		return err
	}
	// Delayed reconciliation can include older, previously unindexed tasks.
	if _, err = tx.ExecContext(ctx, sqlRecordDownloadUpdateLibraryEntries, time.Now().UnixNano(), id, timestamp(h.CompletedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

// A known GitHub ID wins over the path. Never attach an ambiguous path-only
// task to a known repository when several repositories have used that path.
func downloadEntry(ctx context.Context, tx *sql.Tx, repo string, repositoryID int64, completedAt time.Time) (int64, error) {
	var id int64
	if repositoryID != 0 {
		err := tx.QueryRowContext(ctx, sqlEntryByRepositoryID, repositoryID).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	} else {
		// Reconciliation can visit a pre-removal download after a newer
		// provisional entry. Keep it behind the original removal boundary.
		err := tx.QueryRowContext(ctx, sqlRemovedEntryByName, repo, timestamp(completedAt)).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	err := tx.QueryRowContext(ctx, sqlUnidentifiedEntryByName, repo).Scan(&id)
	if err == nil {
		if repositoryID != 0 {
			_, err = tx.ExecContext(ctx, sqlDownloadEntryUpdateLibraryEntries, repositoryID, repo, id)
		}
		return id, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if repositoryID == 0 {
		// Only Identify can restore a removed repository from a new path-only download.
		err = tx.QueryRowContext(ctx, sqlUnambiguousEntryByName, repo).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, sqlDownloadEntryInsertLibraryEntries, repo, repositoryID, time.Now().UnixNano())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func RepositoryMetadataKey(id int64) string {
	return "repository_metadata/" + strconv.FormatInt(id, 10)
}

// AddRepository records an explicit subscription, including the validated
// identity and snapshot, without manufacturing a completed download.
func (s *Store) AddRepository(ctx context.Context, repo string, repositoryID, categoryID int64, metadata any) (id int64, returnErr error) {
	if repositoryID <= 0 {
		return 0, errors.New(errMsgMissingGitHubRepositoryID)
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &returnErr)
	now := time.Now()
	id, err = addRepository(ctx, tx, repo, repositoryID, categoryID, data, now, now)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func addRepository(ctx context.Context, tx *sql.Tx, repo string, repositoryID, categoryID int64, data []byte, now, fetched time.Time) (int64, error) {
	id, err := downloadEntry(ctx, tx, repo, repositoryID, now)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, sqlAddRepository, repo, categoryID, now.UnixNano(), id); err != nil {
		return 0, err
	}
	var shared bool
	if err = tx.QueryRowContext(ctx, sqlSharedRepositoryPath, repo, id).Scan(&shared); err != nil {
		return 0, err
	}
	if shared {
		if _, err = tx.ExecContext(ctx, sqlPutInsertSettings, pathReleaseRepository+strings.ToLower(repo), []byte(strconv.FormatInt(repositoryID, 10))); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, sqlPutInsertSettings, RepositoryMetadataKey(id), data); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, sqlSaveRefreshInsertRefreshState, id, "repository", nil, timestamp(fetched), timestamp(fetched), nil, 0, ""); err != nil {
		return 0, err
	}
	return id, nil
}

// Library uses one snapshot for the cards and their newest-first histories.
func (s *Store) Library(ctx context.Context) (result []Entry, returnErr error) {
	rows, err := s.db.QueryContext(ctx, sqlLibrarySelectLibraryEntries)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	var entries []Entry
	for rows.Next() {
		var e Entry
		var h History
		var task sql.NullString
		var added, completed sql.NullInt64
		if err = rows.Scan(&e.ID, &e.RepositoryID, &e.Repo, &e.Tracking, &e.Pinned, &e.CategoryID, &added, &e.SharedPath, &task, &h.Path, &h.Tag, &h.Source, &h.AssetID, &h.ReleaseID, &h.Size, &completed, &h.Verified, &h.UpdatedAt, &h.SHA256, &h.DigestSource, &h.FinalSHA256, &h.Prerelease); err != nil {
			return nil, err
		}
		if len(entries) == 0 || entries[len(entries)-1].ID != e.ID {
			e.AddedAt = instant(added)
			entries = append(entries, e)
		}
		if !task.Valid {
			continue
		}
		h.TaskID = task.String
		h.CompletedAt = instant(completed)
		last := &entries[len(entries)-1]
		last.History = append(last.History, h)
	}
	return entries, rows.Err()
}

func (s *Store) HasEntry(ctx context.Context, id int64) (bool, error) {
	var active bool
	err := s.db.QueryRowContext(ctx, sqlHasEntrySelectLibraryEntries, id).Scan(&active)
	return active, err
}

func (s *Store) RemoveEntry(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, sqlRemoveEntryUpdateLibraryEntries, time.Now().UnixNano(), id)
	return err
}

func (s *Store) SetTracking(ctx context.Context, id int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx, sqlSetTrackingUpdateLibraryEntries, enabled, id)
	return err
}

func (s *Store) SetPinned(ctx context.Context, id int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx, sqlSetPinnedUpdateLibraryEntries, enabled, id)
	return err
}

// Identify applies an official repository response. A transfer may reveal
// that a provisional entry belongs to a previously known repository.
func (s *Store) Identify(ctx context.Context, id, repositoryID int64, repo string) (resultID int64, returnErr error) {
	if repositoryID <= 0 {
		return 0, errors.New(errMsgMissingGitHubRepositoryID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer rollback(tx, &returnErr)
	var known int64
	if err = tx.QueryRowContext(ctx, sqlIdentifySelectLibraryEntries, id).Scan(&known); err != nil {
		return 0, err
	}
	if known != 0 && known != repositoryID {
		return 0, errors.New(errMsgGitHubRepositoryIdentityChanged)
	}
	var target int64
	err = tx.QueryRowContext(ctx, sqlEntryByRepositoryID, repositoryID).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		target = id
	} else if err != nil {
		return 0, err
	}
	if target != id {
		if err = mergeEntry(ctx, tx, id, target); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, sqlDownloadEntryUpdateLibraryEntries, repositoryID, repo, target); err != nil {
		return 0, err
	}
	return target, tx.Commit()
}

func mergeEntry(ctx context.Context, tx *sql.Tx, from, to int64) error {
	if _, err := tx.ExecContext(ctx, sqlMergeEntryUpdateLibraryEntries, from, to); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlMergeEntryUpdateDownloadHistory, to, from); err != nil {
		return err
	}
	// Keep the most recent attempt for each resource, and never shorten an
	// outstanding cooldown from either side.
	if _, err := tx.ExecContext(ctx, sqlMergeEntryInsertRefreshState, to, from); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, sqlMergeEntryDeleteLibraryEntries, from)
	return err
}
