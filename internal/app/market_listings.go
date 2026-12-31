package app

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketListingDatesKey     = "market/listed_at"
	marketListingsEvent       = "market_listings"
	listingBaselineRevision   = 101
	listingBaselineUpdated    = "2026-12-29T00:34:25Z"
	listingBaselineHash       = "58e144a233a0651c90453e32d08faf4eeccc17c8db76b2400f8e7eb1458c11d7"
	marketMetadataTimeout     = 12 * time.Second
	marketMetadataSaveReserve = 2 * time.Second
)

// Replayed from the official catalog branch through b08b672. This also
// corrects existing installations before the first online refresh.
//
//go:embed market_listings.json
var listingHistory []byte

var marketListingBaseline = sync.OnceValues(func() (map[string]int64, error) {
	return catalog.ReadListings(listingHistory, listingBaselineHash, catalog.Catalog{
		Source: catalog.Source{ID: store.MarketCatalog}, Revision: listingBaselineRevision, Updated: listingBaselineUpdated,
	})
})

// Never interpret the legacy market/listings revision numbers as dates.
func (a *App) listingDates(ctx context.Context, updated string) map[string]int64 {
	baseline, err := marketListingBaseline()
	if err != nil {
		a.RecordEvent(marketListingsEvent, err)
	}
	var saved map[string]int64
	if err := a.Store.Get(ctx, marketListingDatesKey, &saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(marketListingsEvent, err)
		return baseline
	}
	if len(saved) == emptyCount {
		return baseline
	}
	// Older builds could persist dates later than the manifest. Treat those
	// entries as missing both when rendering and when deciding to retry.
	limit, err := time.Parse(time.RFC3339, updated)
	if err != nil {
		return baseline
	}
	maps.DeleteFunc(saved, func(_ string, stamp int64) bool {
		return stamp <= emptyCount || stamp > limit.Unix()
	})
	maps.Copy(saved, baseline)
	return saved
}

func (a *App) marketListings(ctx context.Context, view *CatalogView, updated string) {
	known := a.listingDates(ctx, updated)
	view.Listed = make(map[string]int64, len(view.Items))
	for i := range view.Items {
		id := view.Items[i].Package.ID
		if stamp, ok := known[id]; ok {
			view.Listed[id] = stamp
		}
	}
}

// Only newly encountered IDs need the sidecar. Retry missing dates even
// when the next refresh reuses the same catalog commit.
func (a *App) fetchMarketListings(ctx context.Context, reader github.CatalogReader, s store.CatalogSource, c catalog.Catalog) map[string]int64 {
	if s.Revision <= listingBaselineRevision {
		return nil
	}
	known := a.listingDates(ctx, c.Updated)
	if !slices.ContainsFunc(c.Packages, func(pkg catalog.Package) bool { return known[pkg.ID] == emptyCount }) {
		return nil
	}
	dates, _ := a.readMarketListings(ctx, reader, s, c)
	return dates
}

func (a *App) readMarketListings(ctx context.Context, reader github.CatalogReader, s store.CatalogSource, c catalog.Catalog) (map[string]int64, error) {
	ctx, cancel := marketMetadataContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	raw, err := reader.MarketListings(ctx, s.Commit)
	if err == nil && raw != nil {
		var dates map[string]int64
		dates, err = catalog.ReadListings(raw, s.Hash, c)
		if err == nil {
			return dates, nil
		}
	}
	if err != nil {
		a.RecordEvent(marketListingsEvent, err)
	}
	return nil, err
}

// Reserve time to commit the verified catalog even if optional Raw metadata stalls.
func marketMetadataContext(ctx context.Context) (context.Context, context.CancelFunc) {
	budget := marketMetadataTimeout
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)-marketMetadataSaveReserve)
	}
	return context.WithTimeout(ctx, budget)
}

// Called under catalog.mu only after the corresponding catalog write succeeds.
func (a *App) saveMarketListings(ctx context.Context, p CatalogPreview) error {
	if p.listings != nil {
		if err := a.Store.Put(ctx, marketListingDatesKey, p.listings); err != nil {
			a.RecordEvent(marketListingsEvent, err)
			return err
		}
	}
	return nil
}
