package store

import (
	"context"
	"time"
)

const (
	sqlAddDraft     = "INSERT INTO catalog_drafts(uuid,body,modified) VALUES(?,?,?) RETURNING id,version"
	sqlSaveDraft    = "UPDATE catalog_drafts SET body=?,modified=?,version=version+1 WHERE id=? AND version=? AND uuid=? AND length(pending)=0 RETURNING version"
	sqlDraft        = "SELECT id,version,uuid,body,revision,digest,snapshot,pending FROM catalog_drafts WHERE id=?"
	sqlListDrafts   = "SELECT id,version,uuid,json_extract(CAST(body AS TEXT),'$.name'),revision,digest FROM catalog_drafts ORDER BY modified DESC,id DESC"
	sqlDeleteDraft  = "DELETE FROM catalog_drafts WHERE id=? AND version=? AND length(pending)=0"
	sqlPendingDraft = "UPDATE catalog_drafts SET pending=?,version=version+1 WHERE id=? AND version=? AND length(pending)=0"
	sqlFinishDraft  = "UPDATE catalog_drafts SET snapshot=pending,pending=X'',digest=?,revision=?,version=version+1 WHERE id=? AND version=? AND length(pending)>0"
)

type Draft struct {
	ID, Version             int64
	UUID, Name, Digest      string
	Body, Snapshot, Pending []byte
	Revision                int32
}

func (s *Store) Drafts(ctx context.Context) ([]Draft, error) {
	rows, e := s.db.QueryContext(ctx, sqlListDrafts)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []Draft
	for rows.Next() {
		var d Draft
		if e = rows.Scan(&d.ID, &d.Version, &d.UUID, &d.Name, &d.Revision, &d.Digest); e != nil {
			return nil, e
		}
		list = append(list, d)
	}
	return list, rows.Err()
}
func (s *Store) Draft(ctx context.Context, id int64) (Draft, error) {
	var d Draft
	e := s.db.QueryRowContext(ctx, sqlDraft, id).Scan(&d.ID, &d.Version, &d.UUID, &d.Body, &d.Revision, &d.Digest, &d.Snapshot, &d.Pending)
	return d, e
}
func (s *Store) SaveDraft(ctx context.Context, d Draft) (Draft, error) {
	var err error
	now := timestamp(time.Now())
	if d.ID == unsetID {
		err = s.db.QueryRowContext(ctx, sqlAddDraft, d.UUID, d.Body, now).Scan(&d.ID, &d.Version)
	} else {
		err = s.db.QueryRowContext(ctx, sqlSaveDraft, d.Body, now, d.ID, d.Version, d.UUID).Scan(&d.Version)
	}
	return d, err
}
func (s *Store) DeleteDraft(ctx context.Context, d Draft) error {
	return catalogChanged(s.db.ExecContext(ctx, sqlDeleteDraft, d.ID, d.Version))
}
func (s *Store) StageDraft(ctx context.Context, d Draft, b []byte) error {
	return catalogChanged(s.db.ExecContext(ctx, sqlPendingDraft, b, d.ID, d.Version))
}
func (s *Store) CompleteDraft(ctx context.Context, d Draft, digest string, revision int32) error {
	return catalogChanged(s.db.ExecContext(ctx, sqlFinishDraft, digest, revision, d.ID, d.Version))
}
