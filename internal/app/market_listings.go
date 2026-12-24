package app

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"sync"
)

const (
	marketListingsKey   = "market/listings"
	marketListingsEvent = "market_listings"
)

// First published revision per package, from the official catalog.json
// history through e389be6. The v1 feed has no per-package listing date.
//
//go:embed market_listings.json
var listingHistory []byte

var marketListingBaseline = sync.OnceValues(func() (map[string]int32, error) {
	var baseline map[string]int32
	err := json.Unmarshal(listingHistory, &baseline)
	return baseline, err
})

// Called under catalog.mu. New arrivals in the same sync share a rank.
// Keep the prior revision across upstream updates, including after restart.
func (a *App) marketListings(ctx context.Context, view *CatalogView) {
	var prior map[string]int32
	err := a.Store.Get(ctx, marketListingsKey, &prior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(marketListingsEvent, err)
		return
	}
	baseline, err := marketListingBaseline()
	if err != nil {
		a.RecordEvent(marketListingsEvent, err)
		return
	}
	if prior == nil {
		prior = make(map[string]int32, len(view.Items))
	}
	// Keep delisted packages in history, but expose only the current catalog.
	changed := false
	view.Listed = make(map[string]int32, len(view.Items))
	for i := range view.Items {
		id := view.Items[i].Package.ID
		revision := view.Binding.Revision
		if first, ok := baseline[id]; ok {
			revision = min(revision, first)
		}
		if saved, ok := prior[id]; ok && saved <= revision {
			revision = saved
		} else {
			prior[id] = revision
			changed = true
		}
		view.Listed[id] = revision
	}
	if changed {
		if err := a.Store.Put(ctx, marketListingsKey, prior); err != nil {
			a.RecordEvent(marketListingsEvent, err)
		}
	}
}
