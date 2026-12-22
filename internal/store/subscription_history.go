package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrDifferentDestination = errors.New(errMsgDestinationConflict)

const sqlSubmissionEntry = `SELECT e.repo, COALESCE(c.name, ''), e.added_at
 FROM active_library_entries e LEFT JOIN library_categories c ON c.id=e.category_id
 WHERE e.id=? AND e.repository_id=? AND e.repository_id>0`

func (s *Store) SubmissionEntry(ctx context.Context, id, repo int64) (name, category string, addedAt int64, err error) {
	err = s.db.QueryRowContext(ctx, sqlSubmissionEntry, id, repo).Scan(&name, &category, &addedAt)
	return
}

func (s *Store) HistoryRepository(ctx context.Context, id, repo int64) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, sqlHistoryRepository, id, repo).Scan(&name)
	return name, err
}

func (s *Store) LatestHistoryJob(ctx context.Context, repo int64) (ScanJob, error) {
	return scanJob(s.db.QueryRowContext(ctx, sqlLatestHistoryJob, repo))
}

func (s *Store) DueHistoryJobs(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, sqlDueHistoryJobs, now.UnixNano())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// State transitions invalidate an in-flight worker before its next commit.
func (s *Store) ChangeHistoryJob(ctx context.Context, j, prior ScanJob, approvals []Authorization) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	res, err := tx.ExecContext(ctx, sqlChangeHistoryJob, j.Status, j.Revision, []byte(j.Cursor), j.Reason, time.Now().UnixNano(), j.ID, prior.Revision, []byte(prior.Cursor))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != oneRow {
		return ErrStaleSubscription
	}
	if _, err = tx.ExecContext(ctx, sqlChangeJobRevision, j.Revision, j.ID); err != nil {
		return err
	}
	for _, c := range approvals {
		if err = recordCandidate(ctx, tx, c); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func conflictingDestination(ctx context.Context, tx *sql.Tx, c Authorization) (bool, error) {
	var conflict bool
	err := tx.QueryRowContext(ctx, sqlConflictingDestination, c.RepositoryID, c.ReleaseID, c.AssetID, c.Job, c.Directory).Scan(&conflict)
	return conflict, err
}

const (
	errMsgDestinationConflict = "subscription jobs selected different destinations"
	sqlChangeHistoryJob       = `UPDATE subscription_scan_jobs SET status=?,revision=?,cursor_json=?,retry_at=-9223372036854775808,reason=?,updated_at=? WHERE job_id=? AND revision=? AND cursor_json=? AND kind='historical' AND status NOT IN ('stopped','finished')`
	sqlChangeJobRevision      = `UPDATE subscription_job_assets SET job_revision=? WHERE job_id=? AND state IN ('approved','eligible')`
	// Waiting for a directory choice preserves the authorization. It does
	// not allow the other job to silently take ownership of the asset.
	sqlPendingAuthority = `SELECT 1 FROM subscription_job_assets a JOIN subscription_scan_jobs j ON j.job_id=a.job_id
 WHERE a.state IN ('eligible','approved') AND j.status IN ('scanning','waiting','conflict') AND a.job_revision=j.revision
 AND (j.kind='historical' OR EXISTS(SELECT 1 FROM active_subscriptions s WHERE s.repository_id=j.repository_id AND s.revision=j.revision))`
	sqlConflictingDestination = `SELECT EXISTS(` + sqlPendingAuthority + `
 AND a.repository_id=? AND a.release_id=? AND a.asset_id=? AND a.job_id<>? AND a.directory<>?)`
	sqlDueHistoryJobs    = `SELECT job_id FROM subscription_scan_jobs WHERE kind='historical' AND status='waiting' AND retry_at<=? ORDER BY updated_at LIMIT 4`
	sqlHistoryRepository = "SELECT repo FROM active_library_entries WHERE id=? AND repository_id=? AND repository_id>0"
	sqlLatestHistoryJob  = sqlJobColumns + `WHERE kind='historical' AND repository_id=? ORDER BY updated_at DESC,rowid DESC LIMIT 1`
)
