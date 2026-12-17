package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type HistoryScopeKind string

const (
	HistoryRecent     HistoryScopeKind = "recent"
	HistorySince      HistoryScopeKind = "since"
	HistoryDates      HistoryScopeKind = "dates"
	HistoryEverything HistoryScopeKind = "everything"

	// Stop on the first page with enough eligible releases. Keep a per-click
	// limit for large ranges and channels with sparse matching releases.
	historyRecentPageLimit  = 5
	historyRecentAssetLimit = 8
	historyPreviewTimeout   = 90 * time.Second
)

type HistoryScope struct {
	Kind        HistoryScopeKind
	Count       int
	ReleaseID   int64
	From, Until time.Time
}

type HistoryItem struct {
	Planned plannedAsset
	State   HistoryItemState
	TaskID  string
}

type HistoryBatch struct {
	ID, Repo                        string
	Status                          HistoryStatus
	Reason                          SubscriptionReason
	EntryID, RepositoryID, Revision int64
	Scope                           HistoryScope
	Config                          Subscription
	Preview                         bool
	Page                            releasePages
	Releases                        []github.Release
	Index                           int
	Asset                           *github.AssetScan
	ConfirmingPages                 bool
	Items                           []HistoryItem
	Bytes                           int64
	Handled, Conflicts              int
}

func (a *App) CreateHistory(ctx context.Context, cfg Subscription, rules []assetmatch.Rule, scope HistoryScope) (HistoryBatch, error) {
	var b HistoryBatch
	if _, err := a.Subscription(ctx, cfg.EntryID, cfg.RepositoryID); err != nil {
		return b, err
	}
	var err error
	rules, err = assetmatch.NormalizeRules(rules)
	if err != nil ||
		!slices.ContainsFunc(rules, func(r assetmatch.Rule) bool { return r.Enabled }) ||
		!filepath.IsAbs(cfg.Directory) ||
		!slices.Contains([]SubscriptionLayout{LayoutFlat, LayoutRepository, LayoutRepositoryRelease}, cfg.Layout) ||
		!slices.Contains([]SubscriptionChannel{ChannelGlobal, ChannelStable, ChannelAll}, cfg.Channel) {
		return b, ErrSubscriptionOptions
	}
	switch scope.Kind {
	case HistoryRecent:
		if scope.Count <= emptyCount {
			return b, ErrSubscriptionOptions
		}
	case HistorySince:
		if scope.ReleaseID <= unsetID {
			return b, ErrSubscriptionOptions
		}
	case HistoryDates:
		if scope.From.IsZero() || !scope.Until.After(scope.From) {
			return b, ErrSubscriptionOptions
		}
	case HistoryEverything:
	default:
		return b, ErrSubscriptionOptions
	}
	repo, err := a.Store.HistoryRepository(ctx, cfg.EntryID, cfg.RepositoryID)
	if err != nil {
		return b, err
	}
	cfg.Versions = []RuleVersion{{Revision: initialRuleRevision, Rules: rules}}
	cfg.Overrides = nil
	b = HistoryBatch{ID: rand.Text(), Repo: repo, EntryID: cfg.EntryID, RepositoryID: cfg.RepositoryID, Status: HistoryPreview, Revision: initialRuleRevision, Scope: scope, Config: cfg, Preview: cfg.includesPreview(a.Preferences().Library.IncludePrereleases)}
	j, err := b.job()
	if err != nil {
		return b, err
	}
	if err = a.Store.CreateScanJob(ctx, j); err != nil {
		return b, err
	}
	return a.PreviewHistory(ctx, b.ID)
}

func (b HistoryBatch) job() (store.ScanJob, error) {
	j := store.ScanJob{ID: b.ID, RepositoryID: b.RepositoryID, Revision: b.Revision, Kind: string(jobHistorical), Status: string(b.Status), Reason: string(b.Reason)}
	var err error
	j.Scope, err = json.Marshal(b.Scope)
	if err != nil {
		return j, err
	}
	j.Cursor, err = json.Marshal(b)
	return j, err
}

func decodeHistory(j store.ScanJob) (HistoryBatch, error) {
	var b HistoryBatch
	if j.Kind != string(jobHistorical) {
		return b, store.ErrStaleSubscription
	}
	if err := json.Unmarshal(j.Cursor, &b); err != nil {
		return b, err
	}
	b.Status = HistoryStatus(j.Status)
	b.Revision = j.Revision
	b.Reason = SubscriptionReason(j.Reason)
	b.Config.EntryID = b.EntryID
	b.Config.RepositoryID = b.RepositoryID
	return b, nil
}

func (a *App) History(ctx context.Context, repo int64) (HistoryBatch, error) {
	j, err := a.Store.LatestHistoryJob(ctx, repo)
	if errors.Is(err, sql.ErrNoRows) {
		return HistoryBatch{}, nil
	}
	if err != nil {
		return HistoryBatch{}, err
	}
	b, err := decodeHistory(j)
	if err != nil {
		return b, err
	}
	for i, item := range b.Items {
		if item.TaskID == emptyString {
			continue
		}
		r := item.Planned.Resource
		state, err := a.Store.SubscriptionAsset(ctx, repo, r.ReleaseID, r.AssetID)
		if err != nil {
			return b, err
		}
		if state.TaskID != item.TaskID {
			continue
		}
		switch state.State {
		case store.DispatchCompleted:
			b.Items[i].State = HistoryItemCompleted
		case store.DispatchFailed:
			b.Items[i].State = HistoryItemFailed
		case store.DispatchCanceled:
			b.Items[i].State = HistoryItemCanceled
		}
	}
	return b, nil
}

func (a *App) readHistory(ctx context.Context, id string) (HistoryBatch, error) {
	j, err := a.Store.ScanJob(ctx, id)
	if err != nil {
		return HistoryBatch{}, err
	}
	return decodeHistory(j)
}

// ReleaseTime supplies the displayed date. The recent scope follows the
// version menu, even when creation dates are out of order.
func (s HistoryScope) ReleaseTime(r github.Release) time.Time {
	if s.Kind == HistoryRecent && !r.CreatedAt.IsZero() {
		return r.CreatedAt
	}
	return r.PublishedAt
}

func (b *HistoryBatch) enoughRecent(rows []github.Release) bool {
	var eligible int
	for _, r := range rows {
		if b.Config.accepts(r, b.Preview) {
			eligible++
			if eligible >= b.Scope.Count {
				return true
			}
		}
	}
	return false
}

func (b *HistoryBatch) selectScope() error {
	var from, until time.Time
	switch b.Scope.Kind {
	case HistorySince:
		from = anchorTime(b.Page.Rows, b.Scope.ReleaseID)
		if from.IsZero() {
			return ErrSubscriptionOptions
		}
	case HistoryDates:
		from, until = b.Scope.From, b.Scope.Until
	}
	rows := slices.DeleteFunc(b.Page.Rows, func(r github.Release) bool {
		return !b.Config.accepts(r, b.Preview) || r.PublishedAt.Before(from) || !until.IsZero() && !r.PublishedAt.Before(until)
	})
	if b.Scope.Kind == HistoryRecent {
		// merge preserves GitHub order. Take the prefix before reversing
		// for storage, since the dialog displays approval groups last-first.
		rows = rows[:min(len(rows), b.Scope.Count)]
		slices.Reverse(rows)
	} else {
		slices.SortFunc(rows, func(left, right github.Release) int {
			return cmp.Or(left.PublishedAt.Compare(right.PublishedAt), cmp.Compare(left.ID, right.ID))
		})
	}
	b.Releases = rows
	b.Page.Rows = nil
	return nil
}

func (b *HistoryBatch) readAssets(ctx context.Context, src *github.SubscriptionSource, r github.Release, budget *int) (bool, error) {
	scan := src.NewAssetScan(r, network.SubscriptionAssetPageSize)
	if b.Asset == nil || b.Asset.AccountID != scan.AccountID || b.Asset.AccountGeneration != scan.AccountGeneration {
		b.Asset = &scan
	}
	for *budget > historyBudgetExhausted {
		*budget--
		more, err := src.ReadAssets(ctx, b.Asset)
		if err != nil {
			if errors.Is(err, network.ErrSubscriptionPageSize) && b.Asset.Size > minPageSize {
				scan := src.NewAssetScan(r, smallerPage(b.Asset.Size))
				b.Asset = &scan
				continue
			}
			if errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrSubscriptionPage) {
				b.Asset = nil
			}
			return false, err
		}
		if !more {
			return true, nil
		}
	}
	return false, nil
}

func (a *App) PreviewHistory(ctx context.Context, id string) (HistoryBatch, error) {
	// The per-round deadline stops network reads. Local checkpoints still
	// follow the caller's lifetime, including explicit cancellation.
	scanCtx, cancel := context.WithTimeout(ctx, historyPreviewTimeout)
	defer cancel()
	b, err := a.readHistory(ctx, id)
	if err != nil {
		return b, err
	}
	if b.Status != HistoryPreview {
		return b, store.ErrStaleSubscription
	}
	owner, name, _ := strings.Cut(b.Repo, slash)
	src, err := a.GitHub.HistoryPreviewSource(scanCtx, owner, name, b.RepositoryID)
	if err != nil {
		return b, err
	}
	pageLimit, budget := maintenancePagesPerDirection, historyRequestBudget
	var enough func([]github.Release) bool
	if b.Scope.Kind == HistoryRecent {
		pageLimit, budget = historyRecentPageLimit, historyRecentAssetLimit
		enough = b.enoughRecent
	}
	if b.Releases == nil {
		more, err := b.Page.advanceBounded(scanCtx, src, pageLimit, enough, func(rows []github.Release) error {
			j, err := b.job()
			if err != nil {
				return err
			}
			return a.saveReleasePage(ctx, j, rows)
		})
		if err != nil || more {
			return b, err
		}
		if err = b.selectScope(); err != nil {
			return b, err
		}
	}
	for b.Index < len(b.Releases) {
		r := b.Releases[b.Index]
		if cached, ok := src.CachedAssets(scanCtx, r); ok {
			r = cached
		} else {
			if budget == historyBudgetExhausted {
				break
			}
			ok, err := b.readAssets(scanCtx, src, r, &budget)
			if err != nil {
				// Keep verified pages across quota interruptions and timeouts.
				return b, errors.Join(err, a.saveHistoryPreview(ctx, b))
			}
			if !ok {
				break
			}
			r.Assets = b.Asset.Assets
		}
		plan, err := b.Config.previewPlan(ctx, a, r, b.Config.Directory, jobHistorical)
		if err != nil {
			return b, err
		}
		b.Handled += plan.Handled
		for _, item := range plan.Items {
			if item.Asset.Size > math.MaxInt64-b.Bytes {
				return b, ErrSubscriptionOptions
			}
			b.Bytes += item.Asset.Size
			if item.Reason != SubscriptionNoReason {
				b.Conflicts++
			}
			b.Items = append(b.Items, HistoryItem{Planned: item, State: HistoryItemPending})
		}
		b.Asset = nil
		b.Index++
		if b.Index < len(b.Releases) {
			if err = a.saveHistoryPreview(ctx, b); err != nil {
				return b, err
			}
		}
	}
	if b.Index == len(b.Releases) {
		b.Status = HistoryReady
	}
	return b, a.saveHistoryPreview(ctx, b)
}

func (a *App) saveHistoryPreview(ctx context.Context, b HistoryBatch) error {
	j, err := b.job()
	if err != nil {
		return err
	}
	return a.Store.SaveScanJob(ctx, j)
}

const (
	initialRuleRevision = 1
	minPageSize         = 1
)
