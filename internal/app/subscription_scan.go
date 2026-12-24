package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	noSubscriptionApprovals = 0
	assetScanCompletePage   = 0
)

type SubscriptionResult struct {
	approvals          map[string]bool
	startMode          SubscriptionStart
	initialID          int64
	startAt            time.Time
	Historical         bool
	Scanned, Remaining int
	EntryID            int64
	Tasks              []string
	Failed             []int64
	LastEnqueue        time.Time
	Reason             SubscriptionReason
	Checked            time.Time
	Pending            []plannedAsset
}

type SubscriptionRunner struct {
	Directory func(string) (string, error)
	Notify    func(SubscriptionResult)
}

type scanCursor struct {
	Reviewed             map[int64]releaseBaseline
	FullReview           bool
	RecoveryID, ScopeKey string
	Session, AccountKey  string
	AssetDigest          string `json:"LatestDigest"` // Keep existing latest-mode cursors readable.
	LastFull             time.Time
	Frozen               bool
	FrozenThrough        time.Time
	StartAt              time.Time
	Baseline             releaseBaseline
	StartMode            SubscriptionStart
	InitialID            int64
	Early                map[int64]assetRecheck
	LastCheck            time.Time
	LastEnqueue          time.Time
	Pending              []plannedAsset
	Approvals            map[string]bool
	Page                 releasePages
	Asset                *github.AssetScan
	Selected             []github.Release
	Index                int
	Plans                []subscriptionPlan
	Recheck              bool
	NextDispatch         int
	DispatchResult       SubscriptionReason `json:",omitempty"`
	NextPending          []plannedAsset
	Failed               []int64
	FailureReason        SubscriptionReason
	RetryDispatchAt      time.Time
	RetryApprovals       map[string]bool
	Preview              bool
}

func (c *scanCursor) resetPages() {
	c.Page = releasePages{}
	c.AssetDigest = emptyString
	c.Asset = nil
	c.Selected = nil
	c.Index = firstIndex
	c.Plans = nil
	c.Recheck = false
	c.NextDispatch = firstIndex
	c.DispatchResult = SubscriptionNoReason
	c.NextPending = nil
	c.Failed = nil
	c.FailureReason = SubscriptionNoReason
	c.RetryDispatchAt = time.Time{}
	c.RetryApprovals = nil
}

func (c *scanCursor) progress() (int, int) {
	if c.Recheck && len(c.Selected) != emptyCount && c.Index == len(c.Selected) {
		return c.NextDispatch, len(c.Selected) - c.NextDispatch
	}
	return len(c.Page.Rows) + c.Index, len(c.Selected) - c.Index
}

func (c *scanCursor) resume(src *github.SubscriptionSource, session string, mode SubscriptionMode) {
	id, generation, active := src.AccountIdentity()
	account := fingerprint([]any{id, generation, active})
	if mode == ModeAll && len(c.Selected) != emptyCount {
		// A saved plan can contribute to the batch total, but cannot
		// authorize a download in a later maintenance pass.
		c.Recheck = true
		if c.AccountKey != account || c.Session != session {
			c.Asset = nil
			c.AssetDigest = emptyString
		}
	} else if c.AccountKey != account {
		c.resetPages()
	} else if mode == ModeAll && len(c.Page.Rows) != emptyCount {
		// A page checkpoint can survive an interruption before discovery
		// fills Selected. Its releases also need a live check at dispatch.
		c.Recheck = true
	} else if c.Asset != nil && c.Asset.Status == github.AssetsComplete {
		// A local planning error may have persisted a completed snapshot.
		c.Asset = nil
	}
	c.Session, c.AccountKey = session, account
}

func (c *scanCursor) retryApproval(token string) {
	if c.RetryApprovals == nil {
		c.RetryApprovals = map[string]bool{}
	}
	c.RetryApprovals[token] = true
}

func recurringID(repo int64) string { return fmt.Sprintf(recurringIDFormat, repo) }

func removedRelease(err error) bool {
	var status *network.StatusError
	return errors.Is(err, github.ErrReleaseWithdrawn) ||
		errors.As(err, &status) && (status.Status == http.StatusNotFound || status.Status == http.StatusGone) && network.RetryAt(err).IsZero()
}

// Keep the release in its original position without authorizing any of
// its assets. Other complete plans still share the archive limits.
func (c *scanCursor) deferRelease(id int64, now time.Time) subscriptionPlan {
	c.Asset = nil
	c.AssetDigest = emptyString
	delete(c.Reviewed, id)
	check := c.Early[id]
	check.consume(now)
	check.schedule(now, true)
	c.Early[id] = check
	return subscriptionPlan{Missing: true, Reason: SubscriptionPartial}
}

// A list assembled across maintenance passes needs a matching second
// traversal. On drift the most recent list becomes the new reference.
func (c *scanCursor) confirmAssets(src *github.SubscriptionSource, r github.Release, continued bool) bool {
	if !continued && c.AssetDigest == emptyString {
		return true
	}
	digest := fingerprint(c.Asset.Assets)
	if digest == c.AssetDigest {
		c.AssetDigest = emptyString
		return true
	}
	c.AssetDigest = digest
	fresh := src.NewAssetScan(r, c.Asset.Size)
	c.Asset = &fresh
	return false
}

// refreshPlan advances only the current release. Previously dispatched plans
// remain in the total even after their downloads have appeared in history.
func (c *scanCursor) refreshPlan(ctx context.Context, src *github.SubscriptionSource, cfg Subscription, a *App, base string, budget *int) (bool, error) {
	if *budget < releaseAndAssetRequests {
		return false, nil
	}
	i := c.NextDispatch
	r := c.Selected[i]
	*budget--
	current, err := src.Release(ctx, r.ID)
	if err != nil && !removedRelease(err) {
		return false, err
	}
	if err == nil && cfg.accepts(current, c.Preview) && baseline(current) == baseline(r) && current.Prerelease == r.Prerelease {
		for {
			continued := c.Asset != nil && c.Asset.Next > releaseFirstPage
			scan := HistoryBatch{Asset: c.Asset}
			complete, e := scan.readAssets(ctx, src, current, budget)
			c.Asset = scan.Asset
			if removedRelease(e) {
				break
			}
			if e != nil || !complete {
				return false, e
			}
			if !c.confirmAssets(src, current, continued) {
				continue
			}
			current.Assets = c.Asset.Assets
			c.Asset = nil
			plan, e := cfg.previewPlan(ctx, a, current, base, jobRecurring)
			if e != nil {
				return false, e
			}
			plan.holdChanges(c.Plans[i])
			c.Plans[i] = plan
			return true, nil
		}
	}
	c.Asset = nil
	c.AssetDigest = emptyString
	c.Plans[i] = subscriptionPlan{Missing: true}
	return true, nil
}

func (r *SubscriptionResult) setProgress(c *scanCursor) {
	r.approvals = c.Approvals
	r.startMode, r.initialID, r.startAt = c.StartMode, c.InitialID, c.StartAt
	r.Pending, r.Checked, r.LastEnqueue = c.Pending, c.LastCheck, c.LastEnqueue
	r.Scanned, r.Remaining = c.progress()
}

func (a *App) SubscriptionStatus(ctx context.Context, repo int64) (SubscriptionResult, error) {
	j, err := a.Store.ScanJob(ctx, recurringID(repo))
	if errors.Is(err, sql.ErrNoRows) {
		return SubscriptionResult{}, nil
	}
	if err != nil {
		return SubscriptionResult{}, err
	}
	var cursor scanCursor
	if len(j.Cursor) == emptyCount {
		return SubscriptionResult{}, nil
	}
	if err = json.Unmarshal(j.Cursor, &cursor); err != nil {
		return SubscriptionResult{}, err
	}
	result := SubscriptionResult{Reason: SubscriptionReason(j.Reason)}
	result.setProgress(&cursor)
	return result, nil
}

func (a *App) CheckSubscriptions(ctx context.Context, id int64, manual bool, runner SubscriptionRunner, now time.Time) error {
	if !a.Preferences().allowsSubscriptionCheck(manual) {
		return nil
	}
	entries, err := a.Store.SubscriptionEntries(ctx, id, manual, now)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err = ctx.Err(); err != nil {
			return err
		}
		prefs := a.subscriptionPreferences()
		p := prefs.Preferences
		if !p.allowsSubscriptionCheck(manual) {
			break
		}
		if retry, ok := a.GitHub.BackgroundAPIRetryAt(); ok && retry.After(now) {
			break
		}
		cfg, err := a.Subscription(ctx, entry.ID, entry.RepositoryID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if !cfg.checkEnabled(p, manual, true) {
			continue
		}
		cfg.PreviewFrom = cfg.previewBoundary(prefs.PreviewEnabledAt)
		result, err := a.scanSubscription(ctx, entry, cfg, p, manual, runner, now)
		if runner.Notify != nil {
			runner.Notify(result)
		}
		if errors.Is(err, store.ErrStaleSubscription) {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *scanCursor) configure(cfg Subscription, p Preferences) {
	key := cfg.scanScope(p)
	if c.ScopeKey != key {
		c.ScopeKey = key
		c.RecoveryID = emptyString
		c.Frozen = false
		c.FrozenThrough = time.Time{}
		c.Reviewed = nil
		c.LastFull = time.Time{}
		if c.InitialID != cfg.InitialReleaseID {
			c.StartAt = time.Time{}
		}
		c.resetPages()
		// Keep pending restrictions until the new plan filters out assets
		// outside its scope. Prior approvals belong to the old scope.
		c.Approvals = nil
		c.Preview = cfg.includesPreview(p.Library.IncludePrereleases)
		if cfg.Start != StartCurrent || c.StartMode != StartCurrent {
			c.InitialID = cfg.InitialReleaseID
		}
	}
	c.StartMode = cfg.Start
	if cfg.Mode == ModeAll && c.RecoveryID == emptyString {
		c.RecoveryID = rand.Text()
	}
	if c.Early == nil {
		c.Early = map[int64]assetRecheck{}
	}
}

// If approval wins the race, reload it once before starting any requests.
// A changed configuration still has to pass the store's revision check.
func (a *App) claimScan(ctx context.Context, cfg Subscription, p Preferences, now time.Time) (store.ScanJob, scanCursor, error) {
	job := store.ScanJob{ID: recurringID(cfg.RepositoryID), Kind: string(jobRecurring), Revision: cfg.Revision,
		RepositoryID: cfg.RepositoryID, Status: scanStatusScanning, Reason: string(SubscriptionChecking), RetryAt: now.Add(time.Minute)}
	for range scanClaimAttempts {
		prior, err := a.Store.ScanJob(ctx, job.ID)
		create := errors.Is(err, sql.ErrNoRows)
		var c scanCursor
		if err != nil && !create {
			return job, c, err
		}
		if len(prior.Cursor) != emptyCount {
			if err = json.Unmarshal(prior.Cursor, &c); err != nil {
				return job, c, err
			}
		}
		c.configure(cfg, p)
		job.Scope = prior.Scope
		job.RecoveryID = c.RecoveryID
		job.Cursor, err = json.Marshal(c)
		if err != nil {
			return job, c, err
		}
		if create {
			err = a.Store.CreateScanJob(ctx, job)
		} else {
			err = a.Store.ClaimScanJob(ctx, job, prior.Cursor)
		}
		if !errors.Is(err, store.ErrStaleSubscription) {
			return job, c, err
		}
	}
	return job, scanCursor{}, store.ErrStaleSubscription
}

func (a *App) scanSubscription(ctx context.Context, entry store.SubscriptionEntry, cfg Subscription, p Preferences, manual bool, runner SubscriptionRunner, now time.Time) (SubscriptionResult, error) {
	result := SubscriptionResult{EntryID: entry.ID}
	job, c, err := a.claimScan(ctx, cfg, p, now)
	if err != nil {
		return result, err
	}
	result.Reason = SubscriptionChecking
	result.setProgress(&c)
	save := func(reason SubscriptionReason, next time.Time) error {
		job.RecoveryID = c.RecoveryID
		job.Reason = string(reason)
		job.RetryAt = next
		result.Reason = reason
		result.setProgress(&c)
		job.Cursor, err = json.Marshal(c)
		if err != nil {
			return err
		}
		return a.Store.SaveScanJob(ctx, job)
	}
	fail := func(e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		due := now.Add(historyRetryDelay)
		reason := SubscriptionUnavailable
		if retry := network.RetryAt(e); retry.After(now) {
			due = retry
			reason = SubscriptionCooldown
		}
		if errors.Is(e, github.ErrSubscriptionIdentity) {
			reason = SubscriptionIdentityError
		}
		if errors.Is(e, github.ErrSubscriptionPage) {
			reason = SubscriptionPageError
		}
		if errors.Is(e, network.ErrSubscriptionPageSize) {
			reason = SubscriptionOversize
		}
		a.RecordEvent(scanEvent, e)
		return save(reason, due)
	}
	owner, name, _ := strings.Cut(entry.Repo, slash)
	due := now.Add(time.Duration(p.Library.CheckHours) * time.Hour)
	if due.Equal(now) {
		due = now.Add(DefaultCheckHours * time.Hour)
	}
	fullDue := c.LastFull.Add(fullReviewDays * hoursPerDay * time.Hour)
	fullReview := manual || c.LastFull.IsZero() || !now.Before(fullDue)
	skipAssets := func() error {
		c.LastCheck = now
		c.resetPages()
		if fullDue.Before(due) {
			due = fullDue
		}
		return save(SubscriptionUnchanged, due)
	}
	if cfg.Mode == ModeLatest && !fullReview {
		head, e := a.GitHub.ProbeSubscriptionHead(ctx, owner, name, entry.RepositoryID, c.Preview)
		if e != nil {
			return result, fail(e)
		}
		if head.Tag == c.Baseline.Tag && (head.ID == unsetID || baseline(head) == c.Baseline) {
			return result, skipAssets()
		}
	}
	// Only a completed, fully handled latest plan may take the fast path.
	// A failed or interrupted scan must resume even if the tag is unchanged.
	lastFull := c.LastFull
	if cfg.Mode == ModeLatest {
		c.LastFull = time.Time{}
	}
	src, err := a.GitHub.SubscriptionSource(ctx, owner, name, entry.RepositoryID)
	if err != nil {
		return result, fail(err)
	}
	c.resume(src, a.scanSession, cfg.Mode)
	remaining := scanRequestBudget
	more, err := c.discover(ctx, src, cfg, &remaining, func(rows []github.Release) error {
		job.Cursor, err = json.Marshal(c)
		if err != nil {
			return err
		}
		return a.saveReleasePage(ctx, job, rows)
	})
	if err != nil {
		return result, fail(err)
	}
	if more {
		return result, save(SubscriptionScanning, now.Add(time.Minute))
	}
	if cfg.Mode == ModeLatest && len(c.Selected) == singleItem {
		head := c.Selected[firstIndex]
		if err = a.Store.SupersedeOtherReleases(ctx, job, head.ID); err != nil {
			return result, err
		}
		cfg.InitialReleaseID = c.InitialID
		if !cfg.inRange(head) {
			if c.Baseline.ID == unsetID {
				c.Baseline = baseline(head)
			}
			c.Selected = nil
		} else if !fullReview && baseline(head) == c.Baseline {
			c.LastFull = lastFull
			return result, skipAssets()
		}
	}
	emptyReason := SubscriptionNoRelease
	if cfg.Mode == ModeAll && c.Index == firstIndex && c.Asset == nil {
		c.FullReview = fullReview
		if !c.FullReview && len(c.Selected) > emptyCount {
			emptyReason = SubscriptionUnchanged
			c.Selected = slices.DeleteFunc(c.Selected, func(r github.Release) bool { return c.Reviewed[r.ID] == baseline(r) })
		}
	}
	if len(c.Selected) == emptyCount {
		if cfg.Mode == ModeAll && c.FullReview {
			c.LastFull = now
		}
		c.LastCheck = now
		c.Pending = nil
		c.resetPages()
		return result, save(emptyReason, due)
	}
	base := cfg.Directory
	if base == emptyString {
		if runner.Directory == nil {
			return result, save(SubscriptionPathError, now.Add(historyRetryDelay))
		}
		base, err = runner.Directory(p.Directory)
		if err != nil {
			return result, save(SubscriptionPathError, now.Add(historyRetryDelay))
		}
	}
scanReleases:
	for c.Index < len(c.Selected) {
		r := c.Selected[c.Index]
		if c.Asset == nil || c.Asset.ReleaseID != r.ID || c.Asset.Tag != r.Tag {
			c.AssetDigest = emptyString
			scan := src.NewAssetScan(r, network.SubscriptionAssetPageSize)
			if len(c.Approvals) == noSubscriptionApprovals {
				if assets, ok := src.CheckedAssets(ctx, r); ok {
					scan.Assets, scan.Status, scan.Next = assets, github.AssetsComplete, assetScanCompletePage
					check := c.Early[r.ID]
					check.consume(now)
					c.Early[r.ID] = check
				}
			}
			c.Asset = &scan
		}
		continued := c.Asset.Next > releaseFirstPage
		for c.Asset.Status != github.AssetsComplete {
			if remaining == historyBudgetExhausted {
				return result, save(SubscriptionScanning, now.Add(time.Minute))
			}
			remaining--
			check := c.Early[r.ID]
			more, e := src.ReadAssets(ctx, c.Asset)
			if !errors.Is(e, network.ErrBackgroundBudget) {
				check.consume(now)
				c.Early[r.ID] = check
			}
			if e != nil {
				if removedRelease(e) {
					// A removed release consumes a request and advances the scan,
					// even when it was the last request in this maintenance window.
					delete(c.Reviewed, r.ID)
					delete(c.Early, r.ID)
					c.Asset = nil
					c.Selected = slices.Delete(c.Selected, c.Index, c.Index+indexStep)
					if len(c.Selected) == emptyCount {
						c.resetPages()
						c.Pending = nil
						c.Approvals = nil
						return result, save(SubscriptionInaccessible, now.Add(historyRetryDelay))
					}
					continue scanReleases
				}
				if errors.Is(e, network.ErrSubscriptionPageSize) && c.Asset.Size > minPageSize {
					fresh := src.NewAssetScan(r, smallerPage(c.Asset.Size))
					c.Asset = &fresh
					return result, save(SubscriptionScanning, now.Add(time.Minute))
				}
				if errors.Is(e, github.ErrSubscriptionPage) || errors.Is(e, github.ErrSubscriptionIdentity) {
					c.Asset = nil
					if errors.Is(e, github.ErrSubscriptionPage) {
						if cfg.Mode == ModeAll {
							c.Plans = append(c.Plans, c.deferRelease(r.ID, now))
							c.Index++
							continue scanReleases
						}
						check.schedule(now, true)
						c.Early[r.ID] = check
						if !check.Due.IsZero() {
							due = check.Due
						}
						return result, save(SubscriptionPartial, due)
					}
				}
				return result, fail(e)
			}
			if !more && (cfg.Mode != ModeLatest || c.confirmAssets(src, r, continued)) {
				break
			}
		}
		r.Assets = c.Asset.Assets
		plan, e := cfg.previewPlan(ctx, a, r, base, jobRecurring)
		if e != nil {
			if errors.Is(e, github.ErrSubscriptionPage) {
				return result, fail(e)
			}
			return result, save(SubscriptionPathError, now.Add(historyRetryDelay))
		}
		if cfg.Mode == ModeLatest && c.Baseline.needsReview(r) {
			plan.Reason = SubscriptionRollback
		}
		c.Plans = append(c.Plans, plan)
		c.Asset = nil
		c.Index++
	}
	if !src.Valid() {
		return result, store.ErrStaleSubscription
	}
	type releaseFilename struct {
		releaseID int64
		name      string
	}
	held := map[[assetIdentityFields]int64]SubscriptionReason{}
	// A pending item can be held before RecordCandidate has reserved its name.
	pendingNames := make(map[releaseFilename]int64, len(c.Pending))
	for _, item := range c.Pending {
		pendingNames[releaseFilename{item.Resource.ReleaseID, item.Asset.Name}] = item.Asset.ID
		if item.Reason == SubscriptionSelectionChanged || item.Reason == SubscriptionUnexpectedAsset {
			continue // Re-evaluate incomplete uploads against the current release.
		}
		held[[assetIdentityFields]int64{item.Resource.ReleaseID, item.Asset.ID}] = item.Reason
	}
	reason := SubscriptionNoMatches
	result.Failed = c.Failed
	if cfg.Mode == ModeAll && (c.NextDispatch == firstIndex || c.Frozen && c.FrozenThrough.IsZero()) {
		c.checkRecoveryLimit()
	}
	if c.Recheck && c.NextDispatch == firstIndex && c.Asset == nil && remaining >= releaseAndAssetRequests {
		// Retain the original batch limit even if the app exits between
		// committing a task and saving the next dispatch position.
		if err = save(SubscriptionChecking, now.Add(time.Minute)); err != nil {
			return result, err
		}
	}
	if c.Reviewed == nil {
		c.Reviewed = map[int64]releaseBaseline{}
	}
	for c.NextDispatch < len(c.Plans) {
		index := c.NextDispatch
		plan := c.Plans[index]
		if c.Recheck && plan.Reason != SubscriptionPartial {
			done, e := c.refreshPlan(ctx, src, cfg, a, base, &remaining)
			if errors.Is(e, github.ErrSubscriptionPage) {
				c.Plans[index] = c.deferRelease(c.Selected[index].ID, now)
			} else if e != nil {
				return result, fail(e)
			} else if !done {
				return result, save(SubscriptionScanning, now.Add(time.Minute))
			}
			fresh := c.Plans[index]
			if fresh.newFiles() > plan.newFiles() || fresh.Bytes > plan.Bytes {
				c.checkRecoveryLimit()
			}
			plan = fresh
		}
		if plan.Reason == SubscriptionPartial {
			c.NextDispatch++
			continue
		}
		// Only the final snapshot can rule out an early recheck. A later
		// archive pass may still find an upload in progress.
		release := c.Selected[index]
		id := release.ID
		if release.Prerelease && release.PublishedAt.Before(cfg.PreviewFrom) && plan.Reason == SubscriptionNoReason {
			plan.Reason = SubscriptionPreviewBackfill
		}
		check := c.Early[id]
		check.schedule(now, plan.Missing)
		c.Early[id] = check
		if cfg.Mode == ModeAll && c.frozenRelease(release) {
			plan.Reason = SubscriptionBatchLimit
		}
		pendingCount, failureCount := len(c.NextPending), len(result.Failed)
		for _, item := range plan.Items {
			prior := held[[assetIdentityFields]int64{id, item.Asset.ID}]
			if item.LinkTaskID != emptyString {
				item.Reason = SubscriptionNoReason
			} else if prior == SubscriptionDestinationConflict {
				item.Reason = SubscriptionDestinationConflict
			} else if plan.Reason != SubscriptionNoReason {
				item.Reason = plan.Reason
			} else if item.Reason == SubscriptionNoReason {
				item.Reason = prior
				if oldID := pendingNames[releaseFilename{id, item.Asset.Name}]; oldID != unsetID && oldID != item.Asset.ID {
					item.Reason = SubscriptionChanged
				}
			}
			token := fingerprint(item)
			approved := c.Approvals[token]
			if item.Reason != SubscriptionNoReason && !approved {
				c.NextPending = append(c.NextPending, item)
				reason = item.Reason
				continue
			}
			t, added, e := a.dispatch(ctx, job, cfg, p, manual, src, item, approved)
			if e != nil {
				if errors.Is(e, store.ErrStaleSubscription) {
					return result, e
				}
				if errors.Is(e, downloader.ErrAssetChanged) && !approved {
					item.Reason = SubscriptionChanged
					c.NextPending = append(c.NextPending, item)
					continue
				}
				a.RecordEvent(enqueueEvent, e)
				if errors.Is(e, store.ErrDifferentDestination) {
					item.Reason = SubscriptionDestinationConflict
					c.NextPending = append(c.NextPending, item)
					continue
				}
				result.Failed = append(result.Failed, item.Asset.ID)
				c.Failed = result.Failed
				if approved {
					// The confirmation reason (notably the selected directory)
					// is part of the fingerprint needed on the next attempt.
					c.NextPending = append(c.NextPending, item)
					c.retryApproval(token)
				}
				reason = SubscriptionPathError
				if errors.Is(e, downloader.ErrSubscriptionQueue) {
					reason = SubscriptionQueueFull
				}
				if c.RetryDispatchAt.IsZero() {
					c.RetryDispatchAt = now.Add(scanBusyMinutes * time.Minute)
					c.FailureReason = reason
				}
				continue
			}
			if added {
				result.Tasks = append(result.Tasks, t.ID)
				c.LastEnqueue = now
				c.DispatchResult = SubscriptionQueued
			} else if t.ID != emptyString && t.State != downloader.StateCompleted && t.State != downloader.StateFailed && t.State != downloader.StateCanceled {
				plan.InQueue = true
			} else {
				plan.Handled++
			}
		}
		if plan.InQueue && c.DispatchResult != SubscriptionQueued {
			c.DispatchResult = SubscriptionInQueue
		} else if plan.Handled > emptyCount && c.DispatchResult == SubscriptionNoReason {
			c.DispatchResult = SubscriptionHandled
		}
		if cfg.Mode == ModeAll {
			if len(c.NextPending) == pendingCount && len(result.Failed) == failureCount && !plan.Missing {
				c.Reviewed[release.ID] = baseline(release)
			} else {
				delete(c.Reviewed, release.ID)
			}
		}
		c.NextDispatch++
	}
	c.LastCheck = now
	if cfg.Mode == ModeAll && c.FullReview {
		c.LastFull = now
	}
	partial := make(map[int64]bool)
	for i, r := range c.Selected {
		if c.Plans[i].Reason == SubscriptionPartial {
			partial[r.ID] = true
			if reason == SubscriptionNoMatches {
				reason = SubscriptionPartial
			}
		}
		check := c.Early[r.ID]
		if !check.Due.IsZero() && check.Due.Before(due) {
			due = check.Due
		}
	}
	// A partial list cannot retire either a restriction or a confirmation.
	// Keep the previous snapshot until a complete plan can replace it.
	for _, item := range c.Pending {
		if partial[item.Resource.ReleaseID] {
			c.NextPending = append(c.NextPending, item)
		}
	}
	// Only an approval received after dispatch needs an immediate revisit.
	// Failed attempts and incomplete uploads retain their retry deadlines.
	if len(c.Approvals) != noSubscriptionApprovals {
		for _, item := range c.NextPending {
			token := fingerprint(item)
			if c.Approvals[token] {
				if !c.RetryApprovals[token] && !partial[item.Resource.ReleaseID] {
					due = now
				}
				c.retryApproval(token)
			}
		}
	}
	c.Pending, c.Approvals = c.NextPending, c.RetryApprovals
	// A later dispatch window can succeed even while earlier assets still
	// need a retry. Keep the first failure's deadline across those windows.
	if !c.RetryDispatchAt.IsZero() {
		reason = c.FailureReason
		if c.RetryDispatchAt.Before(due) {
			due = c.RetryDispatchAt
		}
	}
	if cfg.Mode == ModeLatest {
		plan := c.Plans[firstIndex]
		// An empty or partially approved rollback cannot become the new baseline.
		if plan.Reason != SubscriptionRollback || len(plan.Items) != emptyCount && len(c.Pending) == emptyCount && len(result.Failed) == emptyCount {
			c.Baseline = baseline(c.Selected[firstIndex])
			if !plan.Missing && c.DispatchResult != SubscriptionNoReason && len(c.Pending) == emptyCount && len(result.Failed) == emptyCount {
				c.LastFull = now
			}
		}
	}
	if reason == SubscriptionNoMatches && c.DispatchResult != SubscriptionNoReason {
		reason = c.DispatchResult
	}
	c.resetPages()
	if len(c.Pending) == emptyCount && len(result.Failed) == emptyCount && len(c.Approvals) == noSubscriptionApprovals {
		c.RecoveryID = emptyString
		c.Frozen = false
		c.FrozenThrough = time.Time{}
	}
	for _, item := range c.Pending {
		if len(c.Approvals) == noSubscriptionApprovals || !c.Approvals[fingerprint(item)] {
			reason = item.Reason
			break
		}
	}
	return result, save(reason, due)
}

func authorization(j store.ScanJob, cfg Subscription, item plannedAsset, approved bool) (store.Authorization, error) {
	r := item.Resource
	data, err := json.Marshal(item.Asset)
	if err != nil {
		return store.Authorization{}, err
	}
	c := store.Authorization{Job: j.ID, Kind: j.Kind, Revision: j.Revision, RepositoryID: r.RepositoryID, ReleaseID: r.ReleaseID, AssetID: r.AssetID, RuleRevision: item.RuleRevision, Rules: item.Rules, Tag: r.Tag, Prerelease: r.Prerelease, Resource: data, Directory: item.Directory, Layout: string(cfg.Layout), Fingerprint: fingerprint(item), State: store.AuthorizationEligible}
	if approved {
		c.State = store.AuthorizationApproved
		c.ChoseDirectory = item.Reason == SubscriptionDestinationConflict
	}
	c.RecoveryID = j.RecoveryID
	if item.RedownloadTaskID != emptyString {
		c.RedownloadTaskID = item.RedownloadTaskID
		c.Fingerprint = fingerprint([]string{j.ID, c.Fingerprint})
	}
	return c, nil
}

func (a *App) dispatch(ctx context.Context, j store.ScanJob, cfg Subscription, p Preferences, manual bool, src *github.SubscriptionSource, item plannedAsset, approved bool) (downloader.Task, bool, error) {
	r := item.Resource
	c, err := authorization(j, cfg, item, approved)
	if err != nil {
		return downloader.Task{}, false, err
	}
	if err = a.Store.RecordCandidate(ctx, c); err != nil {
		return downloader.Task{}, false, err
	}
	a.prefs.mu.RLock()
	defer a.prefs.mu.RUnlock()
	live := a.prefs.value.Preferences
	if !src.Valid() || j.Kind == string(jobRecurring) && (!cfg.checkEnabled(live, manual, true) ||
		cfg.effectiveDirectory(p) != cfg.effectiveDirectory(live) || cfg.includesPreview(p.Library.IncludePrereleases) != cfg.includesPreview(live.Library.IncludePrereleases) ||
		cfg.previewBoundary(a.prefs.value.PreviewEnabledAt) != cfg.PreviewFrom) {
		return downloader.Task{}, false, store.ErrStaleSubscription
	}
	return a.Downloads.EnqueueSubscription(ctx, c, downloader.Selection{Resource: r, Name: item.Asset.Name}, item.LinkTaskID)
}

const (
	assetIdentityFields     = 2
	enqueueEvent            = "enqueue_result"
	fullReviewDays          = 7
	hoursPerDay             = 24
	recurringIDFormat       = "recurring:%d"
	scanBusyMinutes         = 5
	scanClaimAttempts       = 2
	scanEvent               = "subscription_scan"
	scanRequestBudget       = 4
	releaseAndAssetRequests = 2

	scanStatusScanning = "scanning"
)
