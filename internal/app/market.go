package app

import (
	"context"
	"encoding/json"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

// RepositoryCache identifies the local icon and public metadata only.
// Membership, history and preferences come exclusively from active cards.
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

type MarketLoad uint8

const (
	MarketCached MarketLoad = iota
	MarketStart
	MarketRefresh
)

func (a *App) stopMarketRefresh() {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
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
	prefs := a.Preferences()
	if !prefs.Recommendations || !prefs.Library.Auto {
		return nil
	}
	list, err := a.Store.CatalogSources(ctx)
	if err != nil {
		return err
	}
	now := a.catalogNow()
	for _, s := range list {
		if s.IsMarket() && s.Enabled && !now.Before(s.Due) && !now.Before(s.Retry) {
			return a.RefreshCatalog(ctx, false, s.ID)
		}
	}
	return nil
}

// Initial binding is independent of the user's pending source preview. Recheck
// under the catalog lock in case the same source was added while fetching.
func (a *App) bindMarket(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	p, err := a.previewSource(ctx, github.ProjectCatalog, store.CatalogSource{Enabled: true})
	if err != nil {
		return unsetID, err
	}
	if !p.binding.IsMarket() {
		return unsetID, github.ErrCatalogIdentity
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if a.catalog.closed || !a.Preferences().Recommendations {
		return unsetID, context.Canceled
	}
	if id, err := a.marketSource(ctx); err != nil || id != unsetID {
		return id, err
	}
	if err := a.Store.ReplaceCatalog(ctx, p.binding, p.items); err != nil {
		return unsetID, err
	}
	a.catalog.changes.Add(singleItem)
	return a.marketSource(ctx)
}

// MarketCached follows local catalog changes without rebinding or refreshing the catalog.
func (a *App) MarketView(ctx context.Context, mode MarketLoad) (CatalogView, error) {
	if !a.Preferences().Recommendations {
		return CatalogView{}, context.Canceled
	}
	id, err := a.marketSource(ctx)
	if err != nil {
		return CatalogView{}, err
	}
	var refreshErr error
	if id == unsetID {
		if mode == MarketCached {
			return CatalogView{}, nil
		}
		if mode == MarketStart {
			ctx = network.Background(ctx)
		}
		id, err = a.bindMarket(ctx)
		if err != nil {
			return CatalogView{}, err
		}
	} else if mode == MarketRefresh {
		refreshErr = a.RefreshCatalog(ctx, true, id)
	}
	view, err := a.CatalogView(ctx, id)
	if err != nil {
		return CatalogView{}, err
	}
	if !view.Binding.IsMarket() {
		return CatalogView{}, github.ErrCatalogIdentity
	}
	a.marketArtwork(ctx, &view, mode)
	ids := make([]int64, len(view.Items))
	for n, item := range view.Items {
		ids[n] = item.Package.Repository.NumericID()
	}
	view.Repositories, err = a.repositoryCache(ctx, ids)
	if err != nil {
		return view, err
	}
	return view, refreshErr
}
