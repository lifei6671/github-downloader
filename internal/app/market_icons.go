package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketIconCacheKey = store.MarketArtworkKey
	marketIconEvent    = "market_icons"
	marketIconTimeout  = 90 * time.Second
)

type marketIconCache struct {
	Commit string
	Data   []byte
}

func readMarketArtwork(ctx context.Context, reader github.CatalogReader, commit, id, snapshot string, cached []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, marketIconTimeout)
	defer cancel()
	index, err := reader.MarketIconIndex(ctx, commit)
	if err != nil {
		return nil, err
	}
	if index == nil {
		return reader.MarketIcons(ctx, commit)
	}
	return catalog.JoinIconParts(index, id, snapshot, cached, func(n int, digest string) ([]byte, error) {
		return reader.MarketIconPart(ctx, commit, n, digest)
	})
}

type marketRecord struct {
	info          catalog.MarketApp
	assetConflict bool
}

// Keep decoded artwork only for the matching on-disk cache generation.
type artworkSnapshot struct {
	commit, hash, uuid string
	revision           uint64
	icons              map[catalog.Repository]catalog.ProjectIcon
	apps               map[string]catalog.MarketApp
}

// An absent file is also cached by immutable commit. Optional art is separate
// from the attachment checks used by snapshot downloads.
func (a *App) marketArtwork(ctx context.Context, v *CatalogView, mode MarketLoad) {
	s := v.Binding
	if ctx.Err() != nil || s.Name != github.ProjectCatalog || !github.ValidCommit(s.Commit) {
		return
	}
	revision := a.Store.ArtworkRevision()
	a.catalog.mu.Lock()
	previous := a.catalog.artwork
	a.catalog.mu.Unlock()
	if previous != nil && previous.revision == revision && previous.commit == s.Commit && previous.hash == s.Hash && previous.uuid == s.UUID {
		if mode == MarketRefresh {
			network.RouteResult(ctx, network.MarketIconCache, nil)
		}
		a.applyArtwork(v, previous)
		return
	}
	var cache marketIconCache
	err := a.Store.Get(ctx, marketIconCacheKey, &cache)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(marketIconEvent, err)
	}
	fresh := err != nil || cache.Commit != s.Commit
	if fresh {
		if !s.Enabled || s.Reason != emptyString || !a.Preferences().Recommendations {
			return
		}
		if mode != MarketRefresh {
			ctx = network.Background(ctx)
		}
		ctx = network.WithRouteLog(ctx, emptyString, a.recordRoute)
		cache.Commit = s.Commit
		cache.Data, err = readMarketArtwork(ctx, a.marketReader(), s.Commit, s.UUID, s.Hash, cache.Data)
		network.RouteResult(ctx, network.MarketIconsDone, err)
		if err != nil {
			if ctx.Err() == nil {
				a.RecordEvent(marketIconEvent, err)
			}
			return
		}
	}
	var saved *artworkSnapshot
	if len(cache.Data) > emptyCount {
		pack, err := catalog.ReadIcons(bytes.NewReader(cache.Data))
		if err != nil || pack.ID != s.UUID || pack.Snapshot != s.Hash {
			a.RecordEvent(marketIconEvent, errors.Join(ErrCatalogRevision, err))
			return
		}
		saved = indexArtwork(s, pack, revision)
		if fresh {
			saved.revision += singleItem
		}
		a.applyArtwork(v, saved)
	}
	if !fresh && mode == MarketRefresh {
		network.RouteResult(ctx, network.MarketIconCache, nil)
	}
	if fresh && ctx.Err() == nil {
		if err = a.Store.Put(ctx, marketIconCacheKey, cache); err != nil {
			a.RecordEvent(marketIconEvent, err)
			return
		}
	}
	if saved != nil && saved.revision == a.Store.ArtworkRevision() {
		a.catalog.mu.Lock()
		a.catalog.artwork = saved
		a.catalog.mu.Unlock()
	}
}

func indexArtwork(s store.CatalogSource, pack catalog.IconPack, revision uint64) *artworkSnapshot {
	saved := &artworkSnapshot{commit: s.Commit, hash: s.Hash, uuid: s.UUID, revision: revision,
		icons: make(map[catalog.Repository]catalog.ProjectIcon, len(pack.Icons)), apps: make(map[string]catalog.MarketApp, len(pack.Apps))}
	for _, i := range pack.Icons {
		saved.icons[i.Repository] = i
	}
	for _, info := range pack.Apps {
		saved.apps[info.ID] = info
	}
	return saved
}

// Recheck the package/display pairs and return independently mutable views.
func (a *App) applyArtwork(v *CatalogView, saved *artworkSnapshot) {
	apps := make(map[string]marketRecord, len(saved.apps))
	v.Icons = make(map[int64]catalog.ProjectIcon, len(saved.icons))
	for j := range v.Items {
		item := &v.Items[j]
		id := item.Package.ID
		repo := item.Package.Repository
		if icon, ok := saved.icons[repo]; ok {
			v.Icons[repo.NumericID()] = icon
		}
		info, ok := saved.apps[id]
		if !ok {
			continue
		}
		switch info.Validate(item.Package, item.Display) {
		case nil:
			apps[id] = marketRecord{info: info}
			item.Market = info
			item.Market.Assets = slices.Clone(info.Assets)
			if info.Release != nil {
				release := *info.Release
				item.Market.Release = &release
			}
			if info.Stars != nil {
				stars := *info.Stars
				item.Market.Stars = &stars
			}
		case catalog.ErrChanged:
			// Preserve the conflict without exposing the rejected list.
			item.assetConflict = true
			apps[id] = marketRecord{assetConflict: true}
		}
	}
	a.catalog.mu.Lock()
	a.catalog.marketCommit = v.Binding.Commit
	a.catalog.market = apps
	a.catalog.mu.Unlock()
}
