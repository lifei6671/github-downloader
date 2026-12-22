package app

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"maps"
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

// Called under catalog.mu. New arrivals in the same sync share a rank.
// Keep the prior revision across upstream updates, including after restart.
func (a *App) marketListings(ctx context.Context, view *CatalogView) {
	var prior map[string]int32
	err := a.Store.Get(ctx, marketListingsKey, &prior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(marketListingsEvent, err)
		return
	}
	var baseline map[string]int32
	if prior == nil {
		if err := json.Unmarshal(listingHistory, &baseline); err != nil {
			a.RecordEvent(marketListingsEvent, err)
			return
		}
	}
	view.Listed = make(map[string]int32, len(view.Items))
	for i := range view.Items {
		id := view.Items[i].Package.ID
		revision, ok := prior[id]
		if !ok {
			revision, ok = baseline[id]
		}
		if !ok || revision > view.Binding.Revision {
			revision = view.Binding.Revision
		}
		view.Listed[id] = revision
	}
	if !maps.Equal(prior, view.Listed) {
		if err := a.Store.Put(ctx, marketListingsKey, view.Listed); err != nil {
			a.RecordEvent(marketListingsEvent, err)
		}
	}
}
