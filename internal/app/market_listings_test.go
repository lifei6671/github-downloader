package app

import (
	"testing"

	"github.com/lifei6671/github-downloader/internal/catalog"
)

const (
	firstMarketPackage       = "github:111583593"
	laterMarketPackage       = "github:1087925615"
	newMarketPackage         = "github:9999999999"
	historyRevision    int32 = 14
)

func TestMarketListingHistory(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	sync := func(revision int32, ids ...string) map[string]int32 {
		t.Helper()
		a, err := Open(ctx, dir, true)
		mustCatalog(t, err)
		var view CatalogView
		view.Binding.Revision = revision
		for _, id := range ids {
			view.Items = append(view.Items, CatalogItem{Package: catalog.Package{ID: id}})
		}
		a.marketListings(ctx, &view)
		mustCatalog(t, a.Close())
		return view.Listed
	}
	prior := sync(historyRevision, firstMarketPackage, laterMarketPackage)
	if prior[firstMarketPackage] != singleItem || prior[laterMarketPackage] <= prior[firstMarketPackage] {
		t.Fatal(prior)
	}
	next := historyRevision + singleItem
	sync(next, laterMarketPackage, newMarketPackage)
	after := sync(next+singleItem, newMarketPackage, laterMarketPackage)
	if after[newMarketPackage] != next || after[laterMarketPackage] != prior[laterMarketPackage] {
		t.Fatal(after)
	}
}
