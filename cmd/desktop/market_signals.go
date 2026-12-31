package main

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
)

// On Android an open detail can outlive the catalog list it came from.
// Keep its signals when a new snapshot still names the same repository.
type marketSignals struct {
	art   *ui.Signal[ui.ImageSource]
	stats *ui.Signal[app.MarketStats]
}

func canApplyCachedMarket(current *app.CatalogChoice, view *app.CatalogView, err error) bool {
	// A committed refresh may carry an independent relay or metadata error.
	// Without that evidence, discovery repair only applies to the same snapshot.
	b := view.Binding
	if current == nil {
		return true
	}
	if current.SourceID != b.ID {
		return false
	}
	return view.MarketUpdated || errors.Is(err, github.ErrMarketDiscovery) &&
		current.Commit == b.Commit && current.Snapshot == b.Hash
}

func (m marketSignals) accept(next app.MarketStats) bool {
	return m.refresh(next, false, nil)
}

// Keep the same signals for open details. A rejection invalidates even
// newer timestamps from the old pack, so replace them with the trusted view.
func (m marketSignals) refresh(next app.MarketStats, revoked bool, placeholder ui.ImageSource) bool {
	if m.stats == nil {
		return false
	}
	current := m.stats.Peek()
	if current.ID != next.ID || !strings.EqualFold(current.FullName, next.FullName) {
		return false
	}
	if revoked {
		m.art.Set(placeholder)
		m.stats.Set(next)
	} else {
		m.stats.Set(current.Merge(next))
	}
	return true
}
