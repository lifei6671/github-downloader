package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
)

type SubscriptionEntry struct {
	ID, RepositoryID int64
	Repo             string
}

func (s *Store) SubscriptionEntries(ctx context.Context, id int64, manual bool, now time.Time) ([]SubscriptionEntry, error) {
	query := sqlSubscriptionEntries
	args := []any{manual, now.UnixNano()}
	if id != unsetID {
		query = sqlSubscriptionEntry
		args = append(args, id)
	} else if !manual {
		query = sqlSubscriptionBatch
		args = append(args, scanJobBatchSize)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []SubscriptionEntry
	for rows.Next() {
		var item SubscriptionEntry
		if err = rows.Scan(&item.ID, &item.RepositoryID, &item.Repo); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

type ScanJob struct {
	RecoveryID               string
	ID, Kind, Status, Reason string
	RepositoryID, Revision   int64
	RetryAt                  time.Time
	Cursor, Scope            json.RawMessage
}

func (s *Store) ScanJob(ctx context.Context, id string) (j ScanJob, err error) {
	return scanJob(s.db.QueryRowContext(ctx, sqlScanJob, id))
}

func scanJob(row *sql.Row) (j ScanJob, err error) {
	var retry int64
	var cursor, scope []byte
	err = row.Scan(&j.ID, &j.RepositoryID, &j.Revision, &j.Kind, &j.Status, &j.Reason, &retry, &cursor, &scope, &j.RecoveryID)
	if err != nil {
		return ScanJob{}, err
	}
	j.Cursor = cursor
	j.Scope = scope
	j.RetryAt = instant(retry)
	return j, err
}

func (s *Store) CreateScanJob(ctx context.Context, j ScanJob) error {
	return writeScanJob(ctx, s.db, j, j.insertQuery())
}

func (j ScanJob) insertQuery() string {
	if j.Kind == historicalScanKind {
		return sqlInsertHistoryJob
	}
	return sqlInsertScanJob
}

func (s *Store) SaveScanJob(ctx context.Context, j ScanJob) error {
	return writeScanJob(ctx, s.db, j, sqlUpdateScanJob, j.insertQuery())
}

// ClaimScanJob must not overwrite an approval made since the scanner read
// the job. Approvals change the cursor but not the subscription revision.
func (s *Store) ClaimScanJob(ctx context.Context, j ScanJob, prior json.RawMessage) error {
	args := append(scanJobArgs(j), blob(prior))
	result, err := s.db.ExecContext(ctx, sqlClaimScanJob, args...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != oneRow {
		return ErrStaleSubscription
	}
	return nil
}

type DiscoveredRelease struct {
	ID          int64
	Tag         string
	PublishedAt time.Time
	Prerelease  bool
}

func (s *Store) SaveScanPage(ctx context.Context, j ScanJob, rows []DiscoveredRelease) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if err = writeScanJob(ctx, tx, j, sqlUpdateScanJob, j.insertQuery()); err != nil {
		return err
	}
	now := time.Now().UnixNano()
	for _, r := range rows {
		if _, err = tx.ExecContext(ctx, sqlInsertDiscoveredRelease, j.RepositoryID, r.ID, r.Tag, timestamp(r.PublishedAt), r.Prerelease, now, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// A nil byte slice is bound as SQL NULL by the driver.
func blob(data []byte) []byte {
	if data == nil {
		return []byte{}
	}
	return data
}

func scanJobArgs(j ScanJob) []any {
	return []any{j.ID, j.RepositoryID, j.Revision, j.Kind, j.Status, j.Reason, timestamp(j.RetryAt), blob(j.Cursor), blob(j.Scope), j.RecoveryID, time.Now().UnixNano()}
}

func writeScanJob(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, j ScanJob, queries ...string) error {
	args := scanJobArgs(j)
	// Most saves advance an existing cursor. Only the first save needs an
	// insert. Either statement must independently reject a stale authorization.
	for _, query := range queries {
		result, err := db.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == oneRow {
			return nil
		}
	}
	return ErrStaleSubscription
}

type AssetState struct {
	State               DispatchState
	TaskID, Fingerprint string
	Resource            json.RawMessage
}

func (s *Store) SubscriptionAsset(ctx context.Context, repo, release, asset int64) (a AssetState, err error) {
	var data []byte
	err = s.db.QueryRowContext(ctx, sqlSubscriptionAsset, repo, release, asset).Scan(&a.State, &a.TaskID, &a.Fingerprint, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return AssetState{}, nil
	}
	a.Resource = data
	return a, err
}

// HasOtherReleaseTag ignores discoveries and uncommitted candidates. Only
// an accepted task or a published download establishes prior use of a tag.
func (s *Store) HasOtherReleaseTag(ctx context.Context, repo, release int64, tag string) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, sqlOtherReleaseTag, repo, release, tag).Scan(&found)
	return found, err
}

// ReleaseNames is loaded once per release when a candidate needs a
// replacement check. GitHub names are exact; paths retain SQLite LIKE's
// ASCII case folding and support files downloaded on either platform.
type ReleaseNames struct {
	names map[string]int64
	files map[string]bool
}

func foldFilename(name string) string {
	return strings.Map(func(r rune) rune {
		if r <= unicode.MaxASCII {
			return unicode.ToLower(r)
		}
		return r
	}, name)
}

// ContainsOther excludes the candidate's own pending retry. The caller
// has already ruled out an exact download history match by asset ID.
func (n ReleaseNames) ContainsOther(name string, assetID int64) bool {
	id, found := n.names[name]
	return found && id != assetID || n.files[foldFilename(name)]
}

func (s *Store) ReleaseNames(ctx context.Context, repo, release int64) (ReleaseNames, error) {
	var result ReleaseNames
	rows, err := s.db.QueryContext(ctx, sqlReleaseNames, repo, release)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, path string
		var id int64
		if err = rows.Scan(&name, &path, &id); err != nil {
			return result, err
		}
		if name != emptyString {
			if result.names == nil {
				result.names = make(map[string]int64)
			}
			if previous, ok := result.names[name]; ok && previous != id {
				// Multiple IDs mean there is always another owner of this name.
				id = unsetID
			}
			result.names[name] = id
		} else if i := strings.LastIndexAny(path, pathSeparators); i >= firstIndex {
			if result.files == nil {
				result.files = make(map[string]bool)
			}
			result.files[foldFilename(path[i+oneSeparator:])] = true
		}
	}
	return result, rows.Err()
}

const (
	historicalScanKind         = "historical"
	pathSeparators             = `/\`
	oneSeparator               = 1
	scanJobBatchSize           = 4
	sqlInsertDiscoveredRelease = `INSERT INTO subscription_releases(repository_id,release_id,tag,published_at,prerelease,first_seen_at,last_confirmed_at)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(repository_id,release_id) DO UPDATE SET tag=excluded.tag,published_at=excluded.published_at,prerelease=excluded.prerelease,last_confirmed_at=excluded.last_confirmed_at`
	sqlOtherReleaseTag = `SELECT EXISTS(
	SELECT 1 FROM subscription_releases r JOIN subscription_assets a USING(repository_id,release_id)
	WHERE r.repository_id=?1 AND r.release_id<>?2 AND r.tag=?3 AND a.accepted_fingerprint<>''
	UNION ALL
	SELECT 1 FROM library_entries e JOIN download_history h ON h.entry_id=e.id
	WHERE e.repository_id=?1 AND e.repository_id>0 AND h.release_id>0 AND h.release_id<>?2 AND h.tag=?3
	)`
	sqlReleaseNames = `SELECT COALESCE(json_extract(CAST(resource AS TEXT),'$.name'),''),'',asset_id
	FROM subscription_assets r
	WHERE r.repository_id=?1 AND r.release_id=?2 AND (accepted_fingerprint<>'' OR EXISTS(` + sqlPendingAuthority + `
	  AND a.repository_id=r.repository_id AND a.release_id=r.release_id AND a.asset_id=r.asset_id))
	UNION ALL
	SELECT '',h.path,h.asset_id FROM library_entries e JOIN download_history h ON h.entry_id=e.id
	WHERE e.repository_id=?1 AND e.repository_id>0 AND h.release_id=?2 AND h.asset_id>0`
	sqlAuthorizedJob = `(?4='historical' OR EXISTS(
		SELECT 1 FROM active_subscriptions WHERE repository_id=?2 AND revision=?3
	))`
	sqlUpdateScanJob = `UPDATE subscription_scan_jobs
	SET revision=?3,status=?5,reason=?6,retry_at=?7,cursor_json=?8,scope_json=?9,recovery_id=?10,updated_at=?11
	WHERE job_id=?1 AND repository_id=?2 AND kind=?4 AND revision<=?3 AND status<>'stopped'
	AND ` + sqlAuthorizedJob
	sqlClaimScanJob     = sqlUpdateScanJob + ` AND cursor_json=?12`
	sqlInsertJobColumns = `INSERT INTO subscription_scan_jobs(
		job_id,repository_id,revision,kind,status,reason,retry_at,cursor_json,scope_json,recovery_id,updated_at)
	`
	sqlInsertHistoryJob = sqlInsertJobColumns + `VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(job_id) DO NOTHING`
	sqlInsertScanJob    = sqlInsertJobColumns + `SELECT ?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11 WHERE ` + sqlAuthorizedJob + `
	ON CONFLICT(job_id) DO NOTHING`
	sqlJobColumns = `SELECT job_id,repository_id,revision,kind,status,reason,retry_at,cursor_json,scope_json,recovery_id
	FROM subscription_scan_jobs `
	sqlScanJob           = sqlJobColumns + `WHERE job_id=?`
	sqlSubscriptionAsset = `SELECT state,task_id,accepted_fingerprint,resource FROM subscription_assets
	WHERE repository_id=? AND release_id=? AND asset_id=?`
	sqlDueSubscriptions = `SELECT s.id,s.repository_id,s.repo
	FROM active_subscriptions s
	LEFT JOIN subscription_scan_jobs j ON j.repository_id=s.repository_id AND j.kind='recurring'
	WHERE (? OR j.job_id IS NULL OR j.retry_at<=? OR j.revision<>s.revision) `
	sqlSubscriptionEntries = sqlDueSubscriptions + `ORDER BY COALESCE(j.updated_at,0),s.id`
	sqlSubscriptionBatch   = sqlSubscriptionEntries + ` LIMIT ?`
	sqlSubscriptionEntry   = sqlDueSubscriptions + `AND s.id=?`
)
