package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrStaleSubscription = errors.New(errMsgStaleSubscription)

type Subscription struct {
	EntryID, RepositoryID, Revision int64
	Enabled                         bool
	Config                          json.RawMessage
}

func (s *Store) Subscription(ctx context.Context, entry, repo int64) (Subscription, error) {
	row := Subscription{EntryID: entry, RepositoryID: repo}
	var data []byte
	err := s.db.QueryRowContext(ctx, sqlSubscription, entry, repo).Scan(&row.Enabled, &row.Revision, &data)
	row.Config = data
	return row, err
}

// SaveSubscription uses the editor's original revision, including zero for a new draft.
func (s *Store) SaveSubscription(ctx context.Context, row Subscription) error {
	args := []any{row.Enabled, row.Config, time.Now().UnixNano(), row.EntryID, row.RepositoryID}
	query := sqlInsertSubscription
	if row.Revision > initialRevision {
		query = sqlUpdateSubscription
		args = append(args, row.Revision)
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != oneRow {
		return ErrStaleSubscription
	}
	return err
}

type Authorization struct {
	ChoseDirectory                                           bool
	RedownloadTaskID                                         string
	Job, Kind                                                string
	Revision, RuleRevision, RepositoryID, ReleaseID, AssetID int64
	Tag                                                      string
	Published                                                time.Time
	Prerelease                                               bool
	Resource                                                 json.RawMessage
	Rules                                                    []string
	Fingerprint, Directory, Layout, RecoveryID               string
	State                                                    AuthorizationState
}

// RecordCandidate never overwrites dispatch state when a second job sees an asset.
func (s *Store) RecordCandidate(ctx context.Context, c Authorization) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = recordCandidate(ctx, tx, c); err != nil {
		return err
	}
	return tx.Commit()
}

func recordCandidate(ctx context.Context, tx *sql.Tx, c Authorization) error {
	rules, err := json.Marshal(c.Rules)
	if err != nil {
		return err
	}
	now := time.Now().UnixNano()
	if _, err = tx.ExecContext(ctx, sqlInsertCandidateJob, c.Job, c.RepositoryID, c.Kind, c.Revision, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, sqlInsertCandidateRelease, c.RepositoryID, c.ReleaseID, c.Tag, timestamp(c.Published), c.Prerelease, now); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, sqlInsertCandidateAsset, c.RepositoryID, c.ReleaseID, c.AssetID, c.Resource, now); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, sqlInsertJobAsset,
		c.ReleaseID, c.AssetID, c.Revision, c.RuleRevision, rules, c.Fingerprint, c.Directory, c.Layout, c.State, c.RecoveryID, now, c.Job, c.RepositoryID, c.Revision, c.Kind)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil {
		return e
	} else if n == firstIndex {
		var found bool
		if err = tx.QueryRowContext(ctx, sqlCandidateExists, c.Job, c.RepositoryID, c.Revision, c.Kind).Scan(&found); err != nil {
			return err
		}
		if !found {
			return ErrStaleSubscription
		}
	}
	return nil
}

// SupersedeOtherReleases retires only uncommitted claims from the latest-only
// scan. Linked tasks and independently approved historical jobs keep their paths.
func (s *Store) SupersedeOtherReleases(ctx context.Context, job ScanJob, latestID int64) error {
	_, err := s.db.ExecContext(ctx, sqlSupersedeOtherReleases, time.Now().UnixNano(), job.ID, job.RepositoryID, job.Revision, latestID)
	return err
}

func (s *Store) StopSubscriptionJob(ctx context.Context, job string, rev int64) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	now := time.Now().UnixNano()
	result, err := tx.ExecContext(ctx, sqlStopSubscriptionJob, now, job, rev)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil {
		return e
	} else if n != oneRow {
		return ErrStaleSubscription
	}
	if _, err = tx.ExecContext(ctx, sqlStopJobAssets, now, job); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) AssetHistory(ctx context.Context, repo, release, asset int64) (History, error) {
	var h History
	err := s.db.QueryRowContext(ctx, sqlHistoryAsset, repo, release, asset).Scan(&h.TaskID, &h.Path, &h.Size, &h.UpdatedAt, &h.SHA256, &h.FinalSHA256)
	return h, err
}

const sqlHistoryAsset = `SELECT h.task_id,h.path,h.size,h.updated_at,h.sha256,h.final_sha256
	FROM library_entries e JOIN download_history h ON h.entry_id=e.id
	WHERE e.repository_id=? AND e.repository_id>0 AND h.release_id=? AND h.asset_id=?
	ORDER BY h.completed_at DESC LIMIT 1`

const (
	errMsgStaleSubscription = "subscription changed or repository no longer available"
	sqlCandidateExists      = `SELECT EXISTS(SELECT 1 FROM subscription_scan_jobs WHERE job_id=? AND repository_id=? AND revision=? AND kind=? AND status IN ('scanning','waiting'))`
	sqlInsertCandidateAsset = `INSERT INTO subscription_assets(repository_id,release_id,asset_id,resource,state,updated_at)
 VALUES(?,?,?,?,'discovered',?) ON CONFLICT DO NOTHING`
	sqlInsertCandidateJob = `INSERT INTO subscription_scan_jobs(job_id,repository_id,kind,revision,status,updated_at)
 VALUES(?,?,?,?,'scanning',?) ON CONFLICT(job_id) DO NOTHING`
	sqlInsertCandidateRelease = `INSERT INTO subscription_releases(repository_id,release_id,tag,published_at,prerelease,first_seen_at)
 VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING`
	sqlInsertJobAsset = `INSERT INTO subscription_job_assets(job_id,repository_id,release_id,asset_id,job_revision,rule_revision,matched_rule_ids,candidate_fingerprint,directory,directory_layout,state,recovery_id,updated_at)
 SELECT job_id,repository_id,?,?,?,?,?,?,?,?,?,?,? FROM subscription_scan_jobs
 WHERE job_id=? AND repository_id=? AND revision=? AND kind=? AND status IN ('scanning','waiting')
 ON CONFLICT(job_id,repository_id,release_id,asset_id) DO UPDATE SET
 job_revision=excluded.job_revision,rule_revision=excluded.rule_revision,matched_rule_ids=excluded.matched_rule_ids,
 candidate_fingerprint=excluded.candidate_fingerprint,directory=excluded.directory,directory_layout=excluded.directory_layout,
 state=excluded.state,recovery_id=excluded.recovery_id,updated_at=excluded.updated_at,approval_fingerprint='',confirmed_at=-9223372036854775808
 WHERE subscription_job_assets.job_revision<excluded.job_revision OR subscription_job_assets.state='superseded' OR
 (subscription_job_assets.candidate_fingerprint<>excluded.candidate_fingerprint AND subscription_job_assets.state NOT IN ('skipped','revoked'))`
	sqlSupersedeOtherReleases = `UPDATE subscription_job_assets SET state='superseded',updated_at=?1
 WHERE job_id=?2 AND repository_id=?3 AND job_revision=?4 AND release_id<>?5 AND state IN ('eligible','approved')
 AND EXISTS(SELECT 1 FROM subscription_scan_jobs WHERE job_id=?2 AND repository_id=?3 AND revision=?4 AND kind='recurring')`
	sqlInsertSubscription = `INSERT INTO release_subscriptions(enabled,config,updated_at,entry_id,repository_id,revision)
 SELECT ?,?,?,id,repository_id,1 FROM active_library_entries WHERE id=? AND repository_id=? AND repository_id>0
 ON CONFLICT(entry_id) DO NOTHING`
	sqlStopJobAssets       = `UPDATE subscription_job_assets SET state='revoked',updated_at=? WHERE job_id=? AND state<>'linked'`
	sqlStopSubscriptionJob = `UPDATE subscription_scan_jobs SET status='stopped',revision=revision+1,updated_at=? WHERE job_id=? AND revision=?`
	sqlSubscription        = `SELECT coalesce(s.enabled,0),coalesce(s.revision,0),s.config
 FROM active_library_entries e LEFT JOIN release_subscriptions s ON s.entry_id=e.id AND s.repository_id=e.repository_id
 WHERE e.id=? AND e.repository_id=? AND e.repository_id>0`
	sqlUpdateSubscription = `UPDATE release_subscriptions SET enabled=?,config=?,updated_at=?,revision=revision+1
 WHERE entry_id=? AND repository_id=? AND revision=? AND EXISTS(SELECT 1 FROM active_library_entries e
 WHERE e.id=entry_id AND e.repository_id=release_subscriptions.repository_id)`
)
