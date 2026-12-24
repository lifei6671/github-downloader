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
)

const (
	marketIconCacheKey = "market/icons"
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
	return catalog.JoinIconParts(index, id, snapshot, cached, func(n int) ([]byte, error) {
		return reader.MarketIconPart(ctx, commit, n)
	})
}

type marketRecord struct {
	info          catalog.MarketApp
	assetConflict bool
}

// An absent file is also cached by immutable commit. Optional art is separate
// from the attachment checks used by snapshot downloads.
func (a *App) marketArtwork(ctx context.Context, v *CatalogView, mode MarketLoad) {
	s := v.Binding
	if s.Name != github.ProjectCatalog || !github.ValidCommit(s.Commit) {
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
		cache.Commit = s.Commit
		cache.Data, err = readMarketArtwork(ctx, a.catalogReader(), s.Commit, s.UUID, s.Hash, cache.Data)
		if err != nil {
			if ctx.Err() == nil {
				a.RecordEvent(marketIconEvent, err)
			}
			return
		}
	}
	if len(cache.Data) > emptyCount {
		pack, err := catalog.ReadIcons(bytes.NewReader(cache.Data))
		if err != nil || pack.ID != s.UUID || pack.Snapshot != s.Hash {
			a.RecordEvent(marketIconEvent, errors.Join(ErrCatalogRevision, err))
			return
		}
		incoming := make(map[string]catalog.MarketApp, len(pack.Apps))
		for _, info := range pack.Apps {
			incoming[info.ID] = info
		}
		apps := make(map[string]marketRecord, len(incoming))
		for j := range v.Items {
			item := &v.Items[j]
			id := item.Package.ID
			info, ok := incoming[id]
			if !ok {
				continue
			}
			switch info.Validate(item.Package, item.Display) {
			case nil:
				apps[id] = marketRecord{info: info}
				item.Market = info
				item.Market.Assets = slices.Clone(info.Assets)
			case catalog.ErrChanged:
				// Preserve the conflict without exposing the rejected list.
				item.assetConflict = true
				apps[id] = marketRecord{assetConflict: true}
			}
		}
		a.catalog.mu.Lock()
		a.catalog.marketCommit = s.Commit
		a.catalog.market = apps
		a.catalog.mu.Unlock()
		byRepo := make(map[catalog.Repository]catalog.ProjectIcon, len(pack.Icons))
		for _, i := range pack.Icons {
			byRepo[i.Repository] = i
		}
		v.Icons = make(map[int64]catalog.ProjectIcon, len(pack.Icons))
		for _, item := range v.Items {
			r := item.Package.Repository
			if i, ok := byRepo[r]; ok {
				v.Icons[r.NumericID()] = i
			}
		}
	}
	if fresh && ctx.Err() == nil {
		if err = a.Store.Put(ctx, marketIconCacheKey, cache); err != nil {
			a.RecordEvent(marketIconEvent, err)
		}
	}
}
