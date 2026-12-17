package store

import (
	"context"
	"time"
)

func (s *Store) ApproveScan(ctx context.Context, j ScanJob, cursor []byte) error {
	result, err := s.db.ExecContext(ctx, sqlApproveScan,
		cursor, time.Now().UnixNano(), j.ID, j.Revision, []byte(j.Cursor), j.RepositoryID, j.Revision)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil {
		return e
	} else if n != oneRow {
		return ErrStaleSubscription
	}
	return nil
}

const (
	sqlApproveScan = `UPDATE subscription_scan_jobs SET cursor_json=?,retry_at=-9223372036854775808,reason='sub_confirmed',updated_at=?
 WHERE job_id=? AND revision=? AND cursor_json=? AND status='scanning' AND reason<>'sub_checking'
 AND EXISTS(SELECT 1 FROM release_subscriptions s WHERE s.repository_id=? AND enabled=1 AND revision=?)`
)
