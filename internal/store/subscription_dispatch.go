package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// SaveTerminalTask settles links for manual downloads too. Their task JSON
// predates the subscription when a running download was adopted.
func (s *Store) SaveTerminalTask(ctx context.Context, id string, task any, state DispatchState) error {
	return s.saveTaskWithLinks(ctx, id, task, state, sqlSaveTerminalAsset)
}

// SaveRetriedTask updates only links still owned by the failed task.
func (s *Store) SaveRetriedTask(ctx context.Context, id string, task any) error {
	return s.saveTaskWithLinks(ctx, id, task, DispatchLinked, sqlRetryFailedAsset)
}

func (s *Store) saveTaskWithLinks(ctx context.Context, id string, task any, state DispatchState, query string) (err error) {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, sqlSaveTaskInsertTasks, id, data); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, query, state, time.Now().UnixNano(), id); err != nil {
		return err
	}
	return tx.Commit()
}

// CommitDispatch validates the exact job and subscription inside the write
// transaction. An already queued or completed task is linked without rewriting it.
func (s *Store) CommitDispatch(ctx context.Context, c Authorization, intent, id string, state DispatchState, task any) (err error) {
	var payload []byte
	if task != nil {
		payload, err = json.Marshal(task)
		if err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	now := time.Now().UnixNano()
	result, err := tx.ExecContext(ctx, sqlCommitJobAsset,
		now, c.Job, c.RepositoryID, c.ReleaseID, c.AssetID, c.Revision, c.RuleRevision, c.Fingerprint, c.Directory, c.Kind)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil {
		return e
	} else if n != oneRow {
		return ErrStaleSubscription
	}
	if task != nil {
		if !c.ChoseDirectory {
			conflict, e := conflictingDestination(ctx, tx, c)
			if e != nil {
				return e
			}
			if conflict {
				return ErrDifferentDestination
			}
		}
		if _, err = tx.ExecContext(ctx, sqlInsertDispatchTask, id, payload); err != nil {
			return err
		}
	} else {
		// The job update above holds the SQLite write lock. A terminal write
		// either preceded this read or will settle the link after our commit.
		var persisted DispatchState
		err = tx.QueryRowContext(ctx, sqlDispatchTaskState, id).Scan(&persisted)
		if errors.Is(err, sql.ErrNoRows) {
			// A completed download may already have been cleared from tasks.
			if state != DispatchCompleted {
				return ErrStaleSubscription
			}
		} else if err != nil {
			return err
		} else {
			switch persisted {
			case DispatchCompleted, DispatchFailed, DispatchCanceled:
				state = persisted
			default:
				state = DispatchLinked
			}
		}
	}
	result, err = tx.ExecContext(ctx, sqlCommitAssetResource, []byte(c.Resource), id, intent, c.Fingerprint, state, now, c.RepositoryID, c.ReleaseID, c.AssetID, c.State == AuthorizationApproved, c.Kind, c.RedownloadTaskID)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil {
		return e
	} else if n != oneRow {
		return ErrStaleSubscription
	}
	return tx.Commit()
}

const (
	sqlCommitAssetResource = `UPDATE subscription_assets
	SET resource=?1, task_id=?2, intent_id=?3, accepted_fingerprint=?4, state=?5, updated_at=?6,
	    dispatch_epoch=dispatch_epoch+(task_id<>'' AND task_id<>?2)
	WHERE repository_id=?7 AND release_id=?8 AND asset_id=?9
	  AND (?11<>'historical' OR state<>'canceled' OR task_id=?12)
	  AND (task_id IN ('',?2) OR (?10 AND state IN ('completed','canceled','failed') AND accepted_fingerprint<>?4))`
	sqlCommitJobAsset = `UPDATE subscription_job_assets SET state='linked',updated_at=?1
	WHERE job_id=?2 AND repository_id=?3 AND release_id=?4 AND asset_id=?5
	  AND job_revision=?6 AND rule_revision=?7 AND candidate_fingerprint=?8 AND directory=?9
	  AND state IN ('eligible','approved','linked')
	  AND EXISTS (SELECT 1 FROM subscription_scan_jobs
	              WHERE job_id=?2 AND revision=?6 AND status IN ('scanning','waiting') AND kind=?10)
	  AND (?10='historical' OR EXISTS (
	      SELECT 1 FROM active_subscriptions WHERE repository_id=?3 AND revision=?6
	  ))`
	sqlDispatchTaskState  = "SELECT lower(json_extract(CAST(payload AS TEXT),'$.State')) FROM tasks WHERE id=?"
	sqlInsertDispatchTask = "INSERT INTO tasks(id,payload) VALUES(?,?)"
	sqlSaveTerminalAsset  = `UPDATE subscription_assets SET state=?,updated_at=? WHERE task_id=? AND task_id<>''`
	sqlRetryFailedAsset   = sqlSaveTerminalAsset + ` AND state='failed'`
)

type AuthorizationState string

const (
	AuthorizationEligible AuthorizationState = "eligible"
	AuthorizationApproved AuthorizationState = "approved"
)

type DispatchState string

const (
	DispatchLinked    DispatchState = "linked"
	DispatchCompleted DispatchState = "completed"
	DispatchFailed    DispatchState = "failed"
	DispatchCanceled  DispatchState = "canceled"
)
