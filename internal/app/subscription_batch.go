package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

// UpdateHistory accepts only the items in the preview that the user saw.
// Re-read the stored snapshot, so edited form values never change an approval.
func (a *App) UpdateHistory(ctx context.Context, shown HistoryBatch, action HistoryAction, selected []int) (HistoryBatch, error) {
	prior, err := a.Store.ScanJob(ctx, shown.ID)
	if err != nil {
		return HistoryBatch{}, err
	}
	b, err := decodeHistory(prior)
	if err != nil {
		return b, err
	}
	if b.Revision != shown.Revision || b.Status != shown.Status {
		return b, store.ErrStaleSubscription
	}
	switch action {
	case HistoryStop:
		if b.Status == HistoryFinished || b.Status == HistoryStopped {
			return b, store.ErrStaleSubscription
		}
		if err = a.Store.StopSubscriptionJob(ctx, b.ID, b.Revision); err != nil {
			return b, err
		}
		return a.readHistory(ctx, b.ID)
	case HistoryPause:
		if b.Status != HistoryWaiting {
			return b, store.ErrStaleSubscription
		}
		b.Status = HistoryPaused
		b.resetAssets()
	case HistoryResume:
		if b.Status != HistoryPaused {
			return b, store.ErrStaleSubscription
		}
		b.Status = HistoryWaiting
		b.resetAssets()
	case HistoryApprove:
		if (b.Status != HistoryReady && b.Status != HistoryPreview) || len(selected) < historyMinSelection || fingerprint(shown.Items) != fingerprint(b.Items) {
			return b, store.ErrStaleSubscription
		}
		for i := range b.Items {
			b.Items[i].State = HistoryItemSkipped
		}
		for _, i := range selected {
			if i < historyFirstIndex || i >= len(b.Items) {
				return b, ErrSubscriptionOptions
			}
			item := &b.Items[i]
			// A manual download may have started while the preview was open.
			// Preserve any earlier binding, including a task since canceled.
			if item.Planned.LinkTaskID == emptyString {
				item.Planned.LinkTaskID = a.Downloads.SubscriptionTaskID(item.Planned.Resource)
			}
			item.State = HistoryItemApproved
		}
		b.Releases = b.Releases[:b.Index]
		b.Page = releasePages{}
		b.resetAssets()
		b.Index = historyFirstIndex
		b.Status = HistoryWaiting
	case HistoryChoose:
		if b.Status != HistoryConflict {
			return b, store.ErrStaleSubscription
		}
		for i, item := range b.Items {
			if item.State == HistoryItemConflict {
				b.Items[i].Planned.Reason = SubscriptionDestinationConflict
				b.Items[i].State = HistoryItemApproved
			}
		}
		b.Status = HistoryWaiting
	default:
		return b, ErrSubscriptionOptions
	}
	b.Revision++
	b.Reason = SubscriptionNoReason
	j, err := b.job()
	if err != nil {
		return b, err
	}
	var approvals []store.Authorization
	if action == HistoryApprove {
		for _, i := range selected {
			c, err := authorization(j, b.Config, b.Items[i].Planned, true)
			if err != nil {
				return b, err
			}
			approvals = append(approvals, c)
		}
	}
	if err = a.Store.ChangeHistoryJob(ctx, j, prior, approvals); err != nil {
		current, reloadErr := a.readHistory(ctx, shown.ID)
		return current, errors.Join(err, reloadErr)
	}
	if b.Status == HistoryWaiting {
		a.Wake()
	}
	return b, nil
}

func (a *App) RunHistoryJobs(ctx context.Context, runner SubscriptionRunner, now time.Time) error {
	jobs, err := a.Store.DueHistoryJobs(ctx, now)
	if err != nil {
		return err
	}
	for _, id := range jobs {
		if retry, ok := a.GitHub.BackgroundAPIRetryAt(); ok && retry.After(now) {
			break
		}
		b, err := a.readHistory(ctx, id)
		if err != nil {
			return err
		}
		if b.Status != HistoryWaiting {
			continue
		}
		result := SubscriptionResult{EntryID: b.EntryID, Historical: true}
		err = a.advanceHistory(ctx, &b, now, &result)
		if runner.Notify != nil {
			runner.Notify(result)
		}
		if err != nil && !errors.Is(err, store.ErrStaleSubscription) {
			return err
		}
	}
	return nil
}

func inaccessible(err error) bool {
	var status *network.StatusError
	return errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrReleaseWithdrawn) ||
		errors.As(err, &status) && (status.Status == http.StatusNotFound || status.Status == http.StatusGone || status.Status == http.StatusForbidden && network.RetryAt(err).IsZero())
}

func (b *HistoryBatch) resetAssets() {
	b.Asset = nil
	b.ConfirmingPages = false
}

func (b *HistoryBatch) markSkipped(id int64, reason HistoryItemState) {
	for i, item := range b.Items {
		if item.State == HistoryItemApproved && (id == historyAllReleases || item.Planned.Resource.ReleaseID == id) {
			b.Items[i].State = reason
		}
	}
}

// A saved page can finish discovery, but cannot authorize a task. Once the
// complete list is known, only pass assets fetched in this call to dispatch.
func (b *HistoryBatch) approvedAssets(ctx context.Context, src *github.SubscriptionSource, r github.Release, budget *int) ([]github.Asset, bool, error) {
	for {
		var prior github.AssetScan
		if b.Asset != nil {
			id, generation, _ := src.AccountIdentity()
			if b.Asset.AccountID != id || b.Asset.AccountGeneration != generation || b.Asset.ReleaseID != r.ID || b.Asset.Tag != r.Tag {
				b.resetAssets()
			} else {
				prior = *b.Asset
			}
		}
		complete, err := b.readAssets(ctx, src, r, budget)
		if err != nil {
			if b.ConfirmingPages && b.Asset != nil {
				// Retry the uncommitted pages without losing earlier progress.
				if b.Asset.Size == prior.Size {
					b.Asset = &prior
				} else {
					b.Asset = nil
				}
			}
			return nil, false, err
		}
		offset := firstIndex
		if b.Asset.Size == prior.Size {
			offset = len(prior.Assets)
		}
		if b.ConfirmingPages {
			return b.Asset.Assets[offset:], complete, nil
		}
		if !complete {
			return nil, false, nil
		}
		if offset == firstIndex {
			return b.Asset.Assets, true, nil
		}
		b.Asset = nil
		b.ConfirmingPages = true
		if *budget == historyBudgetExhausted {
			return nil, false, nil
		}
	}
}

func (a *App) advanceHistory(ctx context.Context, b *HistoryBatch, now time.Time, result *SubscriptionResult) error {
	save := func(reason SubscriptionReason, due time.Time) error {
		b.Reason = reason
		j, err := b.job()
		if err != nil {
			return err
		}
		j.RetryAt = due
		return a.Store.SaveScanJob(ctx, j)
	}
	deferError := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if retry := network.RetryAt(err); retry.After(now) {
			return save(SubscriptionCooldown, retry)
		}
		a.RecordEvent(string(historyScanEvent), err)
		return save(SubscriptionUnavailable, now.Add(historyRetryDelay))
	}
	owner, name, _ := strings.Cut(b.Repo, slash)
	src, err := a.GitHub.SubscriptionSource(ctx, owner, name, b.RepositoryID)
	if err != nil {
		if !inaccessible(err) {
			return deferError(err)
		}
		b.markSkipped(historyAllReleases, HistoryItemInaccessible)
		b.Status = HistoryFinished
		return save(SubscriptionInaccessible, time.Time{})
	}
	budget := historyRequestBudget
	for b.Index < len(b.Releases) {
		r := b.Releases[b.Index]
		if !slices.ContainsFunc(b.Items, func(i HistoryItem) bool {
			return i.State == HistoryItemApproved && i.Planned.Resource.ReleaseID == r.ID
		}) {
			b.Index++
			b.resetAssets()
			continue
		}
		if budget < releaseAndAssetRequests {
			break
		}
		current, e := src.Release(ctx, r.ID)
		budget--
		if e != nil && !inaccessible(e) {
			return deferError(e)
		}
		if e != nil || !b.Config.accepts(current, b.Preview) || baseline(current) != baseline(r) || current.Prerelease != r.Prerelease {
			b.markSkipped(r.ID, HistoryItemInaccessible)
			b.resetAssets()
			b.Index++
			continue
		}
		assets, complete, e := b.approvedAssets(ctx, src, current, &budget)
		if errors.Is(e, github.ErrSubscriptionPage) {
			// Keep the approved snapshot. Other releases can be verified while
			// this upload is incomplete, even across maintenance windows.
			b.resetAssets()
			b.Index++
			continue
		}
		if e != nil {
			if !inaccessible(e) {
				return deferError(e)
			}
			b.markSkipped(r.ID, HistoryItemInaccessible)
			b.resetAssets()
			b.Index++
			continue
		}
		if !complete && len(assets) == emptyCount {
			break
		}
		for i := range b.Items {
			item := &b.Items[i]
			p := item.Planned
			if item.State != HistoryItemApproved || p.Resource.ReleaseID != r.ID {
				continue
			}
			index := slices.IndexFunc(assets, func(a github.Asset) bool { return a.ID == p.Asset.ID })
			if index < historyFirstIndex {
				if complete {
					item.State = HistoryItemInaccessible
				}
				continue
			}
			if fingerprint(p.Asset) != fingerprint(assets[index]) {
				item.State = HistoryItemChanged
				continue
			}
			old, e := a.Store.SubscriptionAsset(ctx, b.RepositoryID, r.ID, p.Asset.ID)
			if e != nil {
				return e
			}
			if old.State == store.DispatchCanceled && (p.RedownloadTaskID == emptyString || p.RedownloadTaskID != old.TaskID) {
				item.State = HistoryItemCanceled
				item.TaskID = old.TaskID
				continue
			}
			if _, e = b.Config.destination(b.Config.Directory, r); e != nil {
				b.resetAssets()
				return save(SubscriptionPathError, now.Add(historyResumeDelay))
			}
			j := store.ScanJob{ID: b.ID, Kind: string(jobHistorical), RepositoryID: b.RepositoryID, Revision: b.Revision}
			task, added, e := a.dispatch(ctx, j, b.Config, a.Preferences(), true, src, p, true)
			if errors.Is(e, store.ErrStaleSubscription) {
				return e
			}
			if errors.Is(e, store.ErrDifferentDestination) {
				item.State = HistoryItemConflict
				b.Status = HistoryConflict
				b.resetAssets()
				return save(SubscriptionDestinationConflict, time.Time{})
			}
			if errors.Is(e, downloader.ErrSubscriptionQueue) {
				b.resetAssets()
				return save(SubscriptionQueueFull, now.Add(historyResumeDelay))
			}
			if e != nil {
				a.RecordEvent(string(historyEnqueueEvent), e)
				var pathErr *os.PathError
				if errors.Is(e, downloader.ErrDiskSpace) || errors.Is(e, os.ErrPermission) || errors.As(e, &pathErr) {
					b.resetAssets()
					return save(SubscriptionPathError, now.Add(historyRetryDelay))
				}
				item.State = HistoryItemFailed
				continue
			}
			item.State = HistoryItemLinked
			item.TaskID = task.ID
			if item.TaskID == emptyString {
				item.TaskID = old.TaskID
			}
			if added {
				item.State = HistoryItemQueued
				result.Tasks = append(result.Tasks, task.ID)
			}
		}
		if !complete {
			break
		}
		b.Index++
		b.resetAssets()
		if err := save(SubscriptionNoReason, now.Add(historyResumeDelay)); err != nil {
			return err
		}
	}
	if b.Index == len(b.Releases) {
		if slices.ContainsFunc(b.Items, func(i HistoryItem) bool { return i.State == HistoryItemApproved }) {
			b.Index = historyFirstIndex
			return save(SubscriptionPartial, now.Add(historyRetryDelay))
		}
		b.Status = HistoryFinished
	}
	return save(SubscriptionNoReason, now.Add(historyResumeDelay))
}
