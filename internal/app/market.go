package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

// RepositoryCache identifies the local icon and public metadata only.
// Membership and preferences come exclusively from active cards.
type RepositoryCache struct {
	EntryID  int64
	Repo     string
	Metadata github.Repository
}

func (a *App) repositoryCache(ctx context.Context, ids []int64) (map[int64]RepositoryCache, error) {
	rows, err := a.Store.RepositorySnapshots(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]RepositoryCache, len(rows))
	for id, row := range rows {
		r := RepositoryCache{EntryID: row.EntryID, Repo: row.Repo}
		if len(row.Metadata) != emptyCount {
			if err := json.Unmarshal(row.Metadata, &r.Metadata); err != nil {
				return nil, err
			}
			if r.Metadata.ID != id {
				r.Metadata = github.Repository{}
			}
		}
		out[id] = r
	}
	return out, nil
}

// RemovedMarketDownloads complements active library cards without adding removed
// repositories to the library, its version checks or its subscription targets.
func (a *App) RemovedMarketDownloads(ctx context.Context, view *CatalogView) (map[int64]store.Entry, error) {
	if view == nil {
		return nil, nil
	}
	return a.Store.RemovedDownloads(ctx, view.repositoryIDs())
}

func (view *CatalogView) repositoryIDs() []int64 {
	ids := make([]int64, len(view.Items))
	for n := range view.Items {
		ids[n] = view.Items[n].Package.Repository.NumericID()
	}
	return ids
}

type MarketLoad uint8

const (
	MarketCached MarketLoad = iota
	MarketStart
	MarketRefresh
	MarketResume
	marketMaintenance
	marketLocal
)

const marketFirstRetry = time.Minute

func (a *App) stopMarketRefresh() {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if a.catalog.repairCancel != nil {
		a.catalog.repairCancel()
	}
	a.stopArtworkLocked()
	// Retire pending retries before dropping their attachment constraints.
	a.catalog.marketSession++
	a.catalog.artwork = nil
	a.stopSource(unsetID)
	for _, r := range a.catalog.runs {
		if r.autoMarket {
			r.cancel()
		}
	}
}

func (a *App) marketSource(ctx context.Context) (int64, error) {
	list, err := a.Store.CatalogSources(ctx)
	if err != nil {
		return unsetID, err
	}
	for _, s := range list {
		if !s.Local && s.RepoID == store.MarketRepository {
			if !s.IsMarket() {
				return unsetID, github.ErrCatalogIdentity
			}
			return s.ID, nil
		}
	}
	return unsetID, nil
}

// Desktop maintenance only owns the built-in store. Retain legacy sources
// on disk without polling repositories the user can no longer manage.
func (a *App) refreshMarket(ctx context.Context) error {
	if !a.Preferences().Recommendations {
		return nil
	}
	list, err := a.Store.CatalogSources(ctx)
	if err != nil {
		return err
	}
	now := a.catalogNow()
	for _, s := range list {
		if s.Local || s.RepoID != store.MarketRepository {
			continue
		}
		if s.IsMarket() && catalogRefreshDue(s, now) {
			return a.RefreshCatalog(ctx, false, s.ID)
		}
		return nil
	}
	return a.bindMarket(ctx, marketMaintenance)
}

// The unbound market has no source ID yet. Share its first fetch between the
// desktop maintenance loop and the view, independently of any pending preview.
func (a *App) bindMarket(ctx context.Context, mode MarketLoad) error {
	a.catalog.mu.Lock()
	if a.catalog.closed || !a.Preferences().Recommendations {
		a.catalog.mu.Unlock()
		return context.Canceled
	}
	r := a.catalog.runs[unsetID]
	// The view can join an active fetch. A completed failure, however, starts
	// one shared cooldown for both automatic callers.
	coolingDown := r == nil && mode != MarketRefresh && a.catalogNow().Before(a.catalog.marketRetry)
	if coolingDown || r != nil && mode == marketMaintenance {
		a.catalog.mu.Unlock()
		return nil
	}
	if id, err := a.marketSource(ctx); err != nil || id != unsetID {
		a.catalog.mu.Unlock()
		return err
	}
	source := store.CatalogSource{Name: github.ProjectCatalog, Enabled: true}
	run := a.startCatalogLocked(ctx, source, mode == MarketRefresh)
	_, err := a.waitCatalog(ctx, run)
	if mode == marketMaintenance && err != nil && ctx.Err() == nil && run.viewJoined {
		// A still-attached view owns feedback, including manual refresh.
		return nil
	}
	return err
}

func (a *App) finishInitialMarket(ctx context.Context, p CatalogPreview, err error) error {
	if !a.Preferences().Recommendations || errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	if err == nil {
		err = a.saveInitialMarket(ctx, p)
	}
	if err == nil {
		a.catalog.marketRetry = time.Time{}
		return nil
	}
	// There is no durable source to carry Due or Retry until the first success.
	delay := catalogDelay
	if a.catalog.marketRetry.IsZero() {
		delay = marketFirstRetry
	}
	a.catalog.marketRetry = a.catalogNow().Add(delay)
	if retry := catalogRetryAt(err); retry.After(a.catalog.marketRetry) {
		a.catalog.marketRetry = retry
	}
	return err
}

func (a *App) saveInitialMarket(ctx context.Context, p CatalogPreview) error {
	if !p.binding.IsMarket() {
		return github.ErrCatalogIdentity
	}
	// A user may have confirmed the same source while the fetch was in flight.
	if id, err := a.marketSource(ctx); err != nil || id != unsetID {
		return err
	}
	if err := a.recheckArtworkLocked(ctx, &p.binding, p.proof); err != nil {
		return err
	}
	if err := a.Store.ReplaceCatalog(ctx, p.binding, p.items); err != nil {
		return err
	}
	_, err := a.acceptMarketIndexLocked(ctx, p)
	a.catalog.changes.Add(singleItem)
	return err
}

// MarketCached follows local catalog changes without rebinding or refreshing the catalog.
func (a *App) MarketView(ctx context.Context, mode MarketLoad) (CatalogView, error) {
	return a.marketView(ctx, mode, false)
}

// MarketList returns the catalog without waiting for artwork I/O or decoding.
// CatalogChanges notifies the desktop when a new cache is ready.
func (a *App) MarketList(ctx context.Context, mode MarketLoad) (CatalogView, error) {
	return a.marketView(ctx, mode, true)
}

func (a *App) MarketTrace(ctx context.Context) context.Context {
	if a.dataDir == emptyString {
		return ctx
	}
	return network.WithRouteLog(ctx, emptyString, a.recordRoute)
}

func (a *App) marketView(ctx context.Context, mode MarketLoad, async bool) (result CatalogView, loadErr error) {
	if mode != MarketCached {
		ctx = a.MarketTrace(ctx)
		defer func() { network.RouteResult(ctx, network.MarketReady, loadErr) }()
	}
	if !a.Preferences().Recommendations {
		return CatalogView{}, context.Canceled
	}
	id, err := a.marketSource(ctx)
	if err != nil {
		return CatalogView{}, err
	}
	var refreshErr error
	var updatedCommit string
	if id == unsetID {
		if mode == MarketCached {
			return CatalogView{}, nil
		}
		refreshErr = a.bindMarket(ctx, mode)
		id, err = a.marketSource(ctx)
		if err != nil {
			return CatalogView{}, err
		}
		if id == unsetID {
			if refreshErr != nil {
				return CatalogView{}, refreshErr
			}
			// Maintenance already recorded the failure. The next successful
			// sync will notify the view through CatalogChanges.
			if mode != MarketRefresh {
				return CatalogView{}, nil
			}
			return CatalogView{}, store.ErrCatalogStale
		}
	} else {
		// Re-enabling an already active source follows the maintenance
		// schedule. Only a paused binding needs an explicit identity check.
		if mode == MarketResume {
			source, err := a.Store.CatalogSource(ctx, id)
			if err != nil {
				return CatalogView{}, err
			}
			if !source.Enabled && catalogRefreshReady(source, a.catalogNow()) {
				mode = MarketRefresh
			}
		}
		if mode == MarketRefresh {
			updatedCommit, refreshErr = a.refreshCatalog(ctx, true, id)
		}
	}
	step := time.Now()
	view, err := a.CatalogView(ctx, id)
	network.RouteStep(ctx, network.MarketViewRead, step, err)
	if err != nil {
		return CatalogView{}, err
	}
	if !view.Binding.IsMarket() {
		return CatalogView{}, github.ErrCatalogIdentity
	}
	a.marketArtwork(ctx, &view, mode, async)
	if err := a.loadMarketStats(ctx, view.Items); err != nil {
		return view, err
	}
	step = time.Now()
	view.Repositories, err = a.repositoryCache(ctx, view.repositoryIDs())
	network.RouteStep(ctx, network.MarketRepositories, step, err)
	if err != nil {
		return view, err
	}
	view.MarketUpdated = updatedCommit != emptyString && view.Binding.Enabled && view.Binding.Commit == updatedCommit
	return view, refreshErr
}
