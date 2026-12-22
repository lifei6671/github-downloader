package ui

import (
	"slices"
	"testing"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
)

const (
	marketEarlier = "2026-11-30T23:00:00Z"
	marketLater   = "2026-12-01T00:00:00Z"
)

func TestMarketOrder(t *testing.T) {
	_, v := shellWithTheme(t, false)
	d := v.market
	if d.order.Peek() != marketByListing {
		t.Fatal(d.order.Peek())
	}
	zero, stars := int64(emptyCount), int64(sampleID123)
	item := func(id string, count *int64, date string) *app.CatalogItem {
		i := &app.CatalogItem{Package: catalog.Package{ID: id, Name: id}, Market: catalog.MarketApp{Stars: count}}
		if date != emptyString {
			i.Display.Release = &catalog.Release{Published: date}
		}
		return i
	}
	a, b := item(testA, nil, marketEarlier), item(testB, &zero, marketLater)
	c, e := item(testC, &stars, emptyString), item(testD, &stars, emptyString)
	d.view.Set(&app.CatalogView{Listed: map[string]int32{testD: sampleID2, testB: sampleID1}})
	for _, tc := range []struct {
		order marketOrder
		want  []*app.CatalogItem
	}{
		{marketByStars, []*app.CatalogItem{c, e, b, a}},
		{marketByRelease, []*app.CatalogItem{b, a, c, e}},
		{marketByListing, []*app.CatalogItem{e, b, a, c}},
		{marketByName, []*app.CatalogItem{a, b, c, e}},
	} {
		items := []*app.CatalogItem{e, c, b, a}
		d.sortMarket(items, tc.order, nil)
		if !slices.Equal(items, tc.want) {
			t.Fatal(tc.order, items, tc.want)
		}
	}
}

func TestMarketSortAndRefreshKeepCells(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	d := v.market
	view := classPreview(t, false)
	view.Binding.ID = sampleID1
	view.Items = view.Items[:sampleID2]
	a, b := &view.Items[firstIndex], &view.Items[secondIndex]
	a.Package.Name, b.Package.Name = testA, testB
	a.Market.Stars, b.Market.Stars = new(int64(sampleID1)), new(int64(sampleID123))
	view.Listed = map[string]int32{a.Package.ID: sampleID2, b.Package.ID: sampleID1}
	d.update(view)
	v.page.Set(pageMarket)
	tt.Frame()
	checkFirst := func(name string) {
		t.Helper()
		left, ok := tt.Find(a.Package.Name)
		right, other := tt.Find(b.Package.Name)
		if !ok || !other || (left.Y < right.Y || left.Y == right.Y && left.X < right.X) != (name == testA) {
			t.Fatal(name, left, right, tt.Texts())
		}
	}
	checkFirst(testA)
	click(t, tt, v.tr(keySortOrder)())
	click(t, tt, v.tr(keyByStars)())
	checkFirst(testB)
	click(t, tt, v.tr(keySortOrder)())
	click(t, tt, v.tr(keyByName)())
	checkFirst(testA)
	d.query.Set(a.Package.Name)
	d.category.Set(a.Package.Category)
	tt.Frame()
	key := -a.Package.Repository.NumericID()
	before := d.anchors[key]
	if !before.Valid() {
		t.Fatal(a.Package.Name)
	}
	next := *view
	next.Items = slices.Clone(view.Items)
	next.Changes++
	next.Binding.Generation++
	if !sameMarketView(view, &next) {
		t.Fatal(keyMarketRefreshed)
	}
	next.Items[secondIndex].Market.Stars = new(int64(sampleID2))
	if sameMarketView(view, &next) {
		t.Fatal(keyByStars)
	}
	d.update(&next)
	tt.Frame()
	if d.anchors[key] != before || !before.Valid() || d.order.Peek() != marketByName || d.query.Peek() != a.Package.Name || d.category.Peek() != a.Package.Category {
		t.Fatal(tt.Texts())
	}
}
