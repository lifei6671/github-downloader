package main

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	searchTestURL        = "https://github.com/owner/project/releases/tag/v1.0"
	searchTestPath       = "owner/project"
	searchTestRepeat     = "AI"
	searchTestInvalid    = "invalid/path/here"
	searchTestRecentFail = "unexpected recent searches %q"
)

func TestRecentSearchesOnlyKeepSubmittedNames(t *testing.T) {
	terms := []string{searchTestTerm, searchTestNextTerm}
	for _, raw := range []string{searchTestURL, searchTestRepeat, searchTestInvalid, emptyString} {
		terms = recentSearches(terms, app.ClassifySearch(raw))
	}
	if !slices.Equal(terms, []string{searchTestRepeat, searchTestPath, searchTestNextTerm}) {
		t.Fatalf(searchTestRecentFail, terms)
	}
}

const (
	searchTestAttempts = 2
	searchWheelStep    = 48
	searchTestWidth    = 360
	searchTestHeight   = 640
	searchTestContent  = 1050
	searchTestX        = 120
	searchTestStart    = 570
	searchTestMiddle   = 430
	searchTestBottom   = 180
	searchTestEnd      = 60
	searchTestFrame    = 30 * time.Millisecond
	searchTestSettle   = time.Second
	searchTestTerm     = "ai"
	searchTestNextTerm = "app"
	searchTestRow      = 30
)

func TestLocalSearchPagesAndResets(t *testing.T) {
	query := ui.NewSignal(searchTestTerm)
	total := ui.NewSignal(marketPage + marketPage + one)
	var visible func() int
	view := ui.NewTester(func() {
		scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
		scroll.Children(func() {
			list := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true))
			visible = localSearchLimit(scroll, list, query, total.Get)
			list.Style(s.Height(func() float32 { return float32(visible() * searchTestRow) }))
			list.Children(func() { ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)) })
		})
	}, searchTestWidth, searchTestHeight)
	defer view.Close()
	check := func(want int) {
		t.Helper()
		view.Frame()
		if got := visible(); got != want {
			t.Fatal(got, want)
		}
	}
	check(marketPage)
	page := func() {
		view.SendScroll(ui.Point{X: searchTestX, Y: searchTestMiddle}, ui.ScrollEvent{DY: marketPage * searchTestRow})
		view.Advance(searchTestSettle)
	}
	page()
	check(marketPage + marketPage)
	page()
	check(total.Get())
	query.Set(searchTestNextTerm)
	check(marketPage)
	total.Set(one)
	check(one)
	query.Set(emptyString)
	total.Set(first)
	check(first)
}

func TestSearchPagingSwipeAndRetry(t *testing.T) {
	calls := first
	view := ui.NewTester(func() {
		scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
		scroll.Children(func() {
			list := ui.Column().Style(s.Width(s.Fill), s.Height(searchTestContent), s.NoShrink(true))
			watchPageEnd(scroll, list, func() { calls++ })
			list.Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).OnClick(func() {})
			})
		})
	}, searchTestWidth, searchTestHeight)
	defer view.Close()
	point := func(y float32) ui.Point { return ui.Point{X: searchTestX, Y: y} }
	move := func(y float32) { view.Advance(searchTestFrame); view.FingerMove(point(y)) }
	view.FingerDown(point(searchTestStart))
	move(searchTestMiddle)
	if calls != first {
		t.Fatal(calls)
	}
	move(searchTestBottom)
	move(searchTestEnd)
	view.FingerUp(point(searchTestEnd))
	view.Advance(searchTestSettle)
	if calls != one {
		t.Fatal(calls)
	}
	// The page failed. Retrying at the same offset requires another swipe.
	view.FingerDown(point(searchTestStart))
	move(searchTestMiddle)
	move(searchTestBottom)
	view.FingerUp(point(searchTestBottom))
	view.Advance(searchTestSettle)
	if calls != searchTestAttempts {
		t.Fatal(calls)
	}
	// Android sends wheel steps without a preceding finger press.
	view.SendScroll(point(searchTestMiddle), ui.ScrollEvent{DY: searchWheelStep})
	if calls != searchTestAttempts+one {
		t.Fatal(calls)
	}
	view.FingerDown(point(searchTestBottom))
	move(searchTestMiddle)
	view.FingerUp(point(searchTestMiddle))
	view.Advance(searchTestSettle)
	if calls != searchTestAttempts+one {
		t.Fatal(calls)
	}
}

// Local batches change layout synchronously. The newly extended list must not
// start another batch under the same finger or on a layout change alone.
func TestPageEndLocalBatches(t *testing.T) {
	const (
		rowHeight  = 40
		batchRows  = 18
		maxBatches = 3
	)
	batches := ui.NewSignal(one)
	view := ui.NewTester(func() {
		scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill))
		scroll.Children(func() {
			list := ui.Column().Style(s.Width(s.Fill), s.Height(func() float32 { return float32(rowHeight * batchRows * batches.Get()) }), s.NoShrink(true))
			watchPageEnd(scroll, list, func() { batches.Set(batches.Get() + one) })
			list.Children(func() { ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)) })
		})
	}, searchTestWidth, searchTestHeight)
	defer view.Close()
	point := func(y float32) ui.Point { return ui.Point{X: searchTestX, Y: y} }
	view.Frame()
	if batches.Get() != one {
		t.Fatal(batches.Get())
	}
	for want := one + one; want <= maxBatches; want++ {
		view.FingerDown(point(searchTestStart))
		for _, y := range []float32{searchTestMiddle, searchTestBottom, searchTestEnd} {
			view.Advance(searchTestFrame)
			view.FingerMove(point(y))
		}
		view.FingerUp(point(searchTestEnd))
		view.Advance(searchTestSettle)
		if batches.Get() != want {
			t.Fatal(want, batches.Get())
		}
	}
}

func TestMarketDiscoveryRepairKeepsSnapshot(t *testing.T) {
	var view app.CatalogView
	view.Binding.ID, view.Binding.Commit, view.Binding.Hash = one, searchTestTerm, searchTestNextTerm
	current := app.CatalogChoice{SourceID: view.Binding.ID, Commit: view.Binding.Commit, Snapshot: view.Binding.Hash}
	if !canApplyCachedMarket(nil, &view, app.ErrCatalogWait) ||
		!canApplyCachedMarket(&current, &view, github.ErrMarketDiscovery) ||
		canApplyCachedMarket(&current, &view, app.ErrCatalogWait) {
		t.Fatal(current)
	}
	for _, changed := range []app.CatalogChoice{
		{SourceID: current.SourceID + one, Commit: current.Commit, Snapshot: current.Snapshot},
		{SourceID: current.SourceID, Commit: searchTestInvalid, Snapshot: current.Snapshot},
		{SourceID: current.SourceID, Commit: current.Commit, Snapshot: searchTestInvalid},
	} {
		if canApplyCachedMarket(&changed, &view, github.ErrMarketDiscovery) {
			t.Fatal(changed)
		}
	}
}

func TestMarketAppliesCommittedRefreshWithRelayError(t *testing.T) {
	var view app.CatalogView
	view.Binding.ID, view.Binding.Commit, view.Binding.Hash = one, searchTestTerm, searchTestNextTerm
	current := app.CatalogChoice{SourceID: view.Binding.ID, Commit: searchTestInvalid, Snapshot: searchTestInvalid}
	if canApplyCachedMarket(&current, &view, app.ErrCatalogWait) {
		t.Fatal(current)
	}
	view.MarketUpdated = true
	if !canApplyCachedMarket(&current, &view, app.ErrCatalogWait) {
		t.Fatal(view.Binding.Commit)
	}
	current.SourceID++
	if canApplyCachedMarket(&current, &view, app.ErrCatalogWait) {
		t.Fatal(current.SourceID)
	}
}

func TestMarketSignalsRemoveRevokedArtwork(t *testing.T) {
	now := time.Now()
	old := app.MarketStats{ID: one, FullName: searchTestPath, Stars: new(int64(one)), StarsAt: now, Language: searchTestTerm, LanguageAt: now}
	icon, placeholder := new(ui.Bitmap), new(ui.Bitmap)
	detail := marketSignals{stats: ui.NewSignalFunc(old, nil), art: ui.NewSignal[ui.ImageSource](icon)}
	card := detail
	next := app.MarketStats{ID: one, FullName: searchTestPath, Language: searchTestNextTerm, LanguageAt: now.Add(-time.Hour)}
	if !card.refresh(next, false, placeholder) || detail.art.Peek() != icon || detail.stats.Peek().Stars == nil {
		t.Fatal(detail.stats.Peek())
	}
	if !card.refresh(next, true, placeholder) || detail.art.Peek() != placeholder || detail.stats.Peek().Stars != nil ||
		detail.stats.Peek().Language != next.Language {
		t.Fatal(detail.stats.Peek())
	}
}

func TestMarketSignalsKeepOpenDetailCurrent(t *testing.T) {
	now := time.Now()
	old := app.MarketStats{ID: one, FullName: searchTestPath, Stars: new(int64(one)), StarsAt: now, Topics: []string{searchTestTerm}, TopicsAt: now}
	detail := marketSignals{stats: ui.NewSignalFunc(old, nil)}
	next := old
	next.Stars, next.StarsAt = new(int64), now.Add(time.Minute)
	next.Topics, next.TopicsAt = []string{}, next.StarsAt
	if !detail.accept(next) || !detail.accept(old) {
		t.Fatal(detail.stats.Peek())
	}
	other := next
	other.FullName = searchTestInvalid
	if detail.accept(other) {
		t.Fatal(other)
	}
	got := detail.stats.Peek()
	if got.Stars == nil || *got.Stars != first || got.Topics == nil || len(got.Topics) != first {
		t.Fatal(got)
	}
}
