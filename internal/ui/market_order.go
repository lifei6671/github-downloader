package ui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/library"
)

type marketOrder string

const (
	marketByStars      marketOrder = keyByStars
	marketByRelease    marketOrder = keyByRelease
	marketByListing    marketOrder = "market_by_listing"
	marketByName       marketOrder = keyByName
	marketUnknownStars int64       = -1
)

type marketRank struct {
	name      string
	stars     int64
	published time.Time
	listed    int32
}

// Compute once per result using the same metadata precedence as the cards.
// Only the filtered pointer slice is reordered, never the source snapshot.
func (d *catalogUI) sortMarket(items []*app.CatalogItem, order marketOrder, owned map[int64]*library.Card) {
	if order == marketByStars || order == marketByRelease {
		d.refreshed.Get()
	}
	view := d.view.Get()
	ranks := make(map[*app.CatalogItem]marketRank, len(items))
	for _, item := range items {
		rank := marketRank{name: strings.ToLower(item.Package.Name)}
		switch order {
		case marketByStars:
			card := d.currentCard(item, d.marketCardData(item, owned[item.Package.Repository.NumericID()]))
			rank.stars = marketUnknownStars
			if card.Metadata.Stars != nil {
				rank.stars = *card.Metadata.Stars
			}
		case marketByRelease:
			rank.published = d.marketPublished(item)
		case marketByListing:
			rank.listed = view.Listed[item.Package.ID]
		}
		ranks[item] = rank
	}
	slices.SortFunc(items, func(a, b *app.CatalogItem) int {
		x, y := ranks[a], ranks[b]
		return cmp.Or(cmp.Compare(y.stars, x.stars), y.published.Compare(x.published),
			cmp.Compare(y.listed, x.listed), strings.Compare(x.name, y.name), strings.Compare(a.Package.ID, b.Package.ID))
	})
}
