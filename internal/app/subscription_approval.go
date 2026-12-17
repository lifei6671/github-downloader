package app

import (
	"context"
	"encoding/json"

	"github.com/lifei6671/github-downloader/internal/store"
)

// Unconfirmed returns indices into the complete, fingerprinted snapshot.
func (r SubscriptionResult) Unconfirmed() []int {
	var indices []int
	for i, item := range r.Pending {
		if len(r.approvals) == noSubscriptionApprovals || !r.approvals[fingerprint(item)] {
			indices = append(indices, i)
		}
	}
	return indices
}

// ApproveSubscription only authorizes the selected, unchanged items displayed
// in the inspector. The next check revalidates their official identities.
func (a *App) ApproveSubscription(ctx context.Context, s Subscription, shown SubscriptionResult, selected []int) error {
	job, err := a.Store.ScanJob(ctx, recurringID(s.RepositoryID))
	if err != nil {
		return err
	}
	if job.Revision != s.Revision || !s.Enabled {
		return store.ErrStaleSubscription
	}
	var c scanCursor
	if err = json.Unmarshal(job.Cursor, &c); err != nil {
		return err
	}
	if len(selected) == emptyCount || fingerprint(shown.Pending) != fingerprint(c.Pending) {
		return store.ErrStaleSubscription
	}
	if c.Approvals == nil {
		c.Approvals = map[string]bool{}
	}
	for _, i := range selected {
		if i < firstIndex || i >= len(c.Pending) {
			return store.ErrStaleSubscription
		}
		c.Approvals[fingerprint(c.Pending[i])] = true
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err = a.Store.ApproveScan(ctx, job, data); err == nil {
		a.Wake()
	}
	return err
}
