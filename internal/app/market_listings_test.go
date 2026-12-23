package app

import (
	"testing"

	"github.com/lifei6671/github-downloader/internal/catalog"
)

const (
	firstMarketPackage               = "github:111583593"
	laterMarketPackage               = "github:1087925615"
	newMarketPackage                 = "github:9999999999"
	intermediateMarketPackage        = "github:76838017"
	oldMarketRevision          int32 = 9
	intermediateMarketRevision int32 = 13
	historyRevision            int32 = 14
)

func TestMarketListingHistory(t *testing.T) {
	checkMarketListingHistory(t, historyRevision)
	checkMarketListingHistory(t, oldMarketRevision)
}

func checkMarketListingHistory(t *testing.T, start int32) {
	t.Helper()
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
	prior := sync(start, firstMarketPackage, laterMarketPackage)
	if prior[firstMarketPackage] != singleItem || prior[laterMarketPackage] <= prior[firstMarketPackage] {
		t.Fatal(prior)
	}
	next := historyRevision + singleItem
	upgraded := sync(next, laterMarketPackage, intermediateMarketPackage, newMarketPackage)
	if upgraded[intermediateMarketPackage] != intermediateMarketRevision || upgraded[newMarketPackage] != next {
		t.Error(upgraded)
	}
	after := sync(next+singleItem, newMarketPackage, laterMarketPackage)
	if after[newMarketPackage] != next || after[laterMarketPackage] != prior[laterMarketPackage] {
		t.Fatal(after)
	}
	removed := sync(next+wantCount2, laterMarketPackage)
	if _, ok := removed[newMarketPackage]; ok {
		t.Fatal(removed)
	}
	restored := sync(next+wantCount3, newMarketPackage, firstMarketPackage)
	if restored[newMarketPackage] != next || restored[firstMarketPackage] != prior[firstMarketPackage] {
		t.Fatal(restored)
	}
}
