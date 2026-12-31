package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func sampleCards(n int) []library.Card {
	cards := make([]library.Card, n)
	stars := int64(testDIP15920)
	for i := range cards {
		name := []string{testMotrix, testLocalSend, testNeovim, testRustDesk, testZed, testVeryLongApplicationNameForLayout}[i%testDIP6]
		cards[i] = library.Card{Entry: store.Entry{ID: int64(i + indexStep), Repo: fmt.Sprintf(testOwner, i, name), Tracking: true, Pinned: i == wantCount1,
			History: []store.History{{Path: testCDownloadsAppExe, Tag: testV120, Verified: true}}},
			Metadata: github.Repository{Description: fixtureSampleCards, Language: testGo, Stars: &stars},
			Latest:   github.Release{ID: sampleID12, Tag: testV200, PublishedAt: time.Date(timeField2026, timeField1, timeField2, timeField3, timeField4, timeField5, timeField0, time.UTC), Body: testFeaturesAndFixes},
			State:    keyUpdateAvailable}
		if i%sampleCount2 != wantCount0 {
			cards[i].State = keyDownloadedLatest
			cards[i].History[firstIndex].Tag = testV200
		}
		cards[i].History[firstIndex].CompletedAt = time.Date(timeField2026, timeField1, timeField1, timeField0, timeField0, timeField0, timeField0, time.UTC).Add(-time.Duration(i) * time.Hour)
		cards[i].AddedAt = cards[i].History[firstIndex].CompletedAt
	}
	return cards
}

func TestLibraryDetailDownloadUsesCurrentRelease(t *testing.T) {
	if runtime.GOOS != systemWindows || runtime.GOARCH != archAmd64 {
		t.Skip(testWinX64Zip)
	}
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.RepositoryID = sampleID42
	c.Latest.Owner, c.Latest.Repo, _ = strings.Cut(c.Repo, pathSlash)
	c.Latest.Assets = []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes1234}}
	var got downloader.Resource
	var file string
	v.download = func(resource downloader.Resource, name string) { got, file = resource, name }
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	v.inspecting.Set(appInspection{id: c.ID})
	tt.Frame()
	label := v.tr(keyMarketDownload)()
	if !tt.HasExactText(label) || !tt.HasExactText(c.Latest.Tag) {
		t.Fatal(tt.Texts())
	}
	next := *c
	next.Latest.Tag, next.Latest.ID = testV300, sampleID3
	asset := github.Asset{ID: sampleID2, Name: testWindowsX64Exe, Size: sampleBytes20}
	next.Latest.Assets = []github.Asset{asset}
	v.cards.Set([]library.Card{next})
	tt.Frame()
	if !tt.HasExactText(next.Latest.Tag) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, label)
	if got.RepositoryID != next.RepositoryID || got.ReleaseID != next.Latest.ID || got.Tag != next.Latest.Tag || got.AssetID != asset.ID || file != asset.Name {
		t.Fatal(got, file)
	}
	next.History = []store.History{{TaskID: testA, Tag: next.Latest.Tag, ReleaseID: next.Latest.ID, AssetID: asset.ID, Size: asset.Size, Path: testCDownloadsAppExe}}
	v.cards.Set([]library.Card{next})
	tt.Frame()
	if !tt.HasExactText(v.tr(keyDownloadAgain)()) || !tt.HasExactText(v.tr(keyOpenDownload)()) || tt.HasExactText(v.tr(keyOpenDir)()) || tt.HasExactText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, t.Name()+hyphen+keyDownloadAgain)
	v.language.Set(languageEnglish)
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	tt.Frame()
	open, foundOpen := tt.Find(v.tr(keyOpenDownload)())
	again, foundAgain := tt.Find(v.tr(keyDownloadAgain)())
	if !foundOpen || !foundAgain || open.X+open.W > again.X || again.X+again.W > testDIP820 {
		t.Fatal(open, again, tt.Texts())
	}
	menuPreview(t, tt, t.Name()+hyphen+languageEnglish)
	v.language.Set(languageChinese)
	tt.Resize(testDIP1440, testDIP900)
	tt.Frame()
	tt.Frame()
	var picks []downloader.Selection
	v.downloadBatch = func(items []downloader.Selection) { picks = items }
	click(t, tt, v.tr(keyDownloadAgain)())
	if len(picks) != singleItem || !picks[firstIndex].Redownload || picks[firstIndex].Resource != got || picks[firstIndex].Name != asset.Name {
		t.Fatal(picks)
	}
	task := downloader.Task{ID: testB, State: downloader.StateDownloading, Resource: got, Transferred: asset.Size / sampleCount2}
	v.tasks.Set([]downloader.Task{task})
	checkInline(t, tt, v, testDIP50, t.Name())
	sibling := task
	sibling.ID, sibling.Resource.ReleaseID, sibling.Resource.Tag = testC, sampleID1, testOlderRelease
	checkDetailCancel(t, tt, v, task, sibling, testDIP50, keyDownloadAgain)
	task.State = downloader.StatePaused
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	var resumed string
	v.resume = func(id string) { resumed = id }
	click(t, tt, v.tr(keyResume)())
	if resumed != task.ID {
		t.Fatal(resumed)
	}
	task.State = downloader.StateFailed
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	if !tt.HasExactText(v.tr(keyAssetRetry)()) || tt.HasExactText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseAssets)())
	if !tt.HasExactText(v.tr(keyOpenDownload)()) || !tt.HasExactText(v.tr(keyAssetDownloaded)()) || !tt.HasExactText(v.tr(keyAssetRetry)()) {
		t.Fatal(tt.Texts())
	}
}

func TestLibraryCheckFailureKeepsCardInformation(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.Resize(testDIP820, testDIP600)
	cards := sampleCards(cardCount2)
	cards[secondIndex].Checked = v.clock.Peek()
	v.cards.Set(cards)
	tt.Frame()
	tt.Frame()
	checked := v.tr(keyLastChecked)() + singleSpace + cards[secondIndex].Checked.Local().Format(clockLayout)
	published := v.tr(keyReleaseDate)() + singleSpace + cards[firstIndex].Latest.PublishedAt.Local().Format(dateLayout)
	for _, problem := range []string{emptyString, keyRefreshFailed, keyCheckLimited} {
		next := append([]library.Card(nil), cards...)
		for i := range next {
			next[i].Problem = problem
		}
		v.cards.Set(next)
		tt.Frame()
		tt.Frame()
		if !tt.HasText(checked) || !tt.HasText(published) || !tt.HasText(v.tr(keyDownloadedLatest)()) ||
			!tt.HasText(v.tr(keyUpdateAvailable)()) || tt.HasText(v.tr(keyLibraryPending)()) {
			t.Fatal(problem, tt.Texts())
		}
	}
}

func TestLibraryPlatformFilters(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	cards := sampleCards(sampleCount4)
	cards[firstIndex].Latest.Assets = []github.Asset{{Name: conditionWinX64}, {Name: conditionMacArm}}
	cards[secondIndex].Latest.Assets = []github.Asset{{Name: conditionWinArm}}
	cards[thirdIndex].Latest.Assets = []github.Asset{{Name: conditionLinuxArm}}
	cards[firstIndex].CategoryID = sampleID1
	cards[thirdIndex].CategoryID = sampleID1
	library.IndexTargets(cards, nil, v.language.Peek())
	v.cards.Set(cards)
	tt.Frame()
	hit := func(key string) { t.Helper(); click(t, tt, v.tr(key)()) }
	check := func(names ...string) {
		t.Helper()
		rows := a.filtered()
		if len(rows) != len(names) {
			t.Fatal(names, tt.Texts())
		}
		for i, name := range names {
			if rows[i].Name() != name {
				t.Fatal(i, name, rows[i].Name())
			}
		}
	}
	check(testLocalSend, testMotrix, testNeovim, testRustDesk)
	hit(keyReleaseWindows)
	check(testLocalSend, testMotrix)
	hit(keyReleaseArm64)
	check(testLocalSend)
	click(t, tt, sampleDev)
	check()
	hit(keyReleaseDarwin)
	check(testMotrix)
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	tt.Frame()
	check(testMotrix)
	hit(keyReleasePlatform)
	check(testMotrix, testNeovim)
	hit(keySearchApps)
	tt.Type(testNeovim)
	tt.Frame()
	check(testNeovim)
	hit(keyReleaseAmd64)
	check()
	hit(keyResetSearch)
	check(testLocalSend, testMotrix, testNeovim, testRustDesk)
	if a.target() != (library.Target{}) || a.search.Peek() != emptyString || a.active.Peek() != allCategories {
		t.Fatal(a.target(), a.search.Peek(), a.active.Peek())
	}
}

func TestLibraryFilterMotion(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.Resize(testDIP1440, testDIP900)
	tt.Frame()
	tt.Frame()
	tt.SetReduceMotion(false)
	tab, ok := tt.Find(v.tr(keyReleasePlatform)())
	if !ok {
		t.Fatal(keyReleasePlatform)
	}
	start := tab.Center()
	end := categoryPoint(t, tt, v.tr(keyReleaseAndroid)())
	// Sample the solid band above the labels, independent of glyph rendering.
	y := int(start.Y - testDIP10)
	fill := tt.Image().RGBAAt(int(start.X), y)
	left := func() int {
		t.Helper()
		img := tt.Image()
		for x := int(tab.X); x < int(end.X); x++ {
			if img.RGBAAt(x, y) == fill {
				return x
			}
		}
		t.Fatal(msgMissingSelectionProgress)
		return firstIndex
	}
	from := left()
	if err := tt.Click(v.tr(keyReleaseAndroid)()); err != nil {
		t.Fatal(err)
	}
	first := left()
	tt.Frame()
	second := left()
	// Initial layout measurements must not impart velocity to the width.
	if first <= from || second-first <= first-from || tt.Image().RGBAAt(second+int(tab.W), y) == fill {
		t.Fatal(from, first, second)
	}
	// Retarget while moving, then verify reduced motion settles in one frame.
	click(t, tt, v.tr(keyReleasePlatform)())
	if left() <= from {
		t.Fatal(from, left())
	}
	tt.Advance(time.Second)
	if left() != from {
		t.Fatal(from, left())
	}
	tt.SetReduceMotion(true)
	click(t, tt, v.tr(keyReleaseAndroid)())
	if left() <= second || tt.Image().RGBAAt(int(end.X), y) != fill {
		t.Fatal(from, second, left())
	}
}

func TestLibrarySearchFocus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		v.cards.Set(sampleCards(cardCount3))
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		label := v.tr(keySearchApps)()
		click(t, tt, label)
		field, found := tt.Find(label)
		caret, active := tt.TextCaret()
		if !found || !active || !field.Contains(caret.Center()) {
			t.Fatalf(msgSearchFieldVDidNotReceiveThe, field, caret)
		}
		// Check the insertion point before the first placeholder glyph, then
		// the outer focus indicator even during the caret's off phase.
		assertTextContrast(t, tt, label, ui.Rect{X: caret.X - testDIP2, Y: caret.Y, W: testDIP5, H: caret.H})
		tt.Advance(testMilliseconds550 * time.Millisecond)
		assertTextContrast(t, tt, label, ui.Rect{X: field.Center().X, Y: field.Y - testDIP5, W: testDIP12, H: testDIP9})
		tt.Type(testMotrix)
		tt.Frame()
		if !tt.Focused(label) || !tt.HasExactText(testMotrix) || tt.HasExactText(testLocalSend) {
			t.Fatalf(msgSearchLostFocusOrDidNotFilter, tt.Texts())
		}
		tt.KeyPress(sampleCount0, ui.KeyTab)
		if tt.Focused(label) {
			t.Fatal(msgTabDidNotLeaveSearch)
		}
	}
}

func TestCustomOrderHidesPinInDetails(t *testing.T) {
	tt, v := categoryFixture(t, false)
	v.categories.sortBy.Set(keyByCustom)
	tt.Frame()
	click(t, tt, testOwner1LocalSend)
	if tt.HasExactText(v.tr(keyUnpinApp)()) || tt.HasExactText(v.tr(keyPinApp)()) || !tt.HasExactText(v.tr(keyStopTracking)()) {
		t.Fatal(tt.Texts())
	}
}

func TestPinMarkerFollowsSortOrder(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	cards := sampleCards(cardCount1)
	cards[firstIndex].Pinned = true
	v.cards.Set(cards)
	click(t, tt, wantMyApps)
	check := func(want bool) {
		t.Helper()
		tt.Frame()
		if !tt.HasExactText(testMotrix) || tt.HasExactText(v.tr(keyPinnedApp)()) != want || tt.HasExactText(v.tr(keyAppPinned)()) {
			t.Fatal(want, tt.Texts())
		}
	}
	check(true)
	header, ok := tt.Find(testOwner0Motrix)
	if !ok {
		t.Fatal(msgMissingPinnedCardHeader)
	}
	tt.ClickAt(ui.Point{X: header.X + testDIP20, Y: header.Y + testDIP20})
	tt.Frame()
	if v.inspecting.Peek().id != cards[firstIndex].ID || !tt.HasExactText(v.tr(keyUnpinApp)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantDismiss)
	click(t, tt, wantAvailable)
	check(true)
	v.categories.sortBy.Set(keyByCustom)
	check(false)
	v.categories.sortBy.Set(keyByAdded)
	check(true)
	v.cards.Set(sampleCards(cardCount1))
	check(false)
}

func TestPinnedCardLongName(t *testing.T) {
	tt, v, _, _ := categoryDBFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	cards := sampleCards(cardCount1)
	c := &cards[firstIndex]
	c.Repo = fmt.Sprintf(testOwner, firstIndex, testVeryLongApplicationNameForLayout)
	c.Pinned = true
	c.State = keyNotDownloaded
	c.History = nil
	v.cards.Set(cards)
	tt.Frame()
	for _, lang := range []string{languageChinese, languageEnglish} {
		v.language.Set(lang)
		if lang == languageEnglish {
			v.artUsers[c.ID].image.Set(brandBitmap)
			v.window.SetTheme(v.dark)
		}
		tt.Frame()
		tt.Advance(time.Second)
		marker, shown := tt.Find(v.tr(keyPinnedApp)())
		more, found := tt.Find(fmt.Sprintf(v.tr(keyCategoryMore)(), c.Name()))
		if !shown || !found || marker.W <= dip0 || marker.X+marker.W > more.X || more.X-marker.X > dip40 || marker.Center().Y < more.Y || marker.Center().Y > more.Y+more.H || tt.HasExactText(v.tr(keyAppPinned)()) || tt.HasExactText(v.tr(keyNotDownloaded)()) {
			t.Fatal(lang, more, marker, tt.Texts())
		}
		menuPreview(t, tt, keyPinnedApp+hyphen+lang)
	}
}

func TestLibraryDownloadStatusHints(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellFixture(t)
		tt.SetReduceMotion(true)
		v.language.Set(lang)
		v.page.Set(pageLibrary)
		for _, test := range []struct{ state, hint string }{
			{keyNotDownloaded, keyNotDownloadedHint},
			{keyDownloadedLatest, keyDownloadedLatestHint},
			{keyUpdateAvailable, keyUpdateAvailableHint},
		} {
			cards := sampleCards(cardCount1)
			cards[firstIndex].State = test.state
			if test.state == keyNotDownloaded {
				cards[firstIndex].History = nil
			} else if test.state == keyDownloadedLatest {
				cards[firstIndex].History[firstIndex].Tag = testV200
			}
			tt.MoveTo(ui.Point{})
			v.cards.Set(cards)
			tt.Frame()
			tt.Frame()
			header, ok := tt.Find(testOwner0Motrix)
			target := v.tr(test.state)()
			if test.state == keyNotDownloaded {
				if tt.HasExactText(target) {
					t.Fatal(target, tt.Texts())
				}
				target = emDash
			}
			marker, found := tt.Find(target)
			if test.state == keyUpdateAvailable {
				// The smart view and the version dot have the same accessible name.
				found = false
				for _, node := range tt.AccessAll() {
					if node.Name != target || node.Bounds.X < header.X {
						continue
					}
					if header.Contains(node.Bounds.Center()) {
						t.Fatal(test.state, header, node.Bounds)
					}
					if node.Bounds.W > dip0 && node.Bounds.W <= dip8 {
						marker, found = node.Bounds, true
					}
				}
			}
			if !ok || !found || marker.Y < header.Y+header.H {
				t.Fatal(test.state, header, marker)
			}
			tt.MoveTo(marker.Center())
			tt.Advance(time.Second)
			tt.Frame()
			if !tt.HasExactText(v.tr(test.hint)()) {
				t.Fatal(lang, test.hint, header, marker, tt.Texts())
			}
			menuPreview(t, tt, test.hint+hyphen+lang)
			v.progress.Set(library.Progress{Current: cards[firstIndex].ID})
			tt.Advance(time.Second)
			tt.Frame()
			if !tt.HasExactText(v.tr(keyLibraryChecking)()) || tt.HasExactText(v.tr(test.hint)()) {
				t.Fatal(lang, test.hint, tt.Texts())
			}
			v.progress.Set(library.Progress{})
		}
	}
}

func TestLibraryVersionMarkers(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1440, testDIP900)
	tt.SetReduceMotion(true)
	v.page.Set(pageLibrary)
	cards := sampleCards(cardCount3)
	cards[firstIndex].Pinned = true
	cards[secondIndex].Pinned = false
	cards[thirdIndex].State = keyNotDownloaded
	cards[thirdIndex].History = nil
	for i := range cards {
		cards[i].Checked = v.clock.Peek()
	}
	v.cards.Set(cards)
	for _, dark := range []bool{false, true} {
		mode := keyLibraryDownloaded
		if dark {
			v.window.SetTheme(v.dark)
			mode = keyDownloadedLatest
		}
		tt.Frame()
		tt.Advance(time.Second)
		menuPreview(t, tt, mode)
		mark, shown := tt.Find(v.tr(keyDownloadedLatest)())
		latest, ok := tt.Find(testV200)
		if !shown || !ok || mark.W <= dip0 || mark.W > dip18 || mark.Y < latest.Y-dip4 || mark.Y > latest.Y+latest.H || tt.HasExactText(v.tr(keyLibrarySame)()) {
			t.Fatal(mark, latest)
		}
		dot := false
		for _, node := range tt.AccessAll() {
			if node.Name == v.tr(keyUpdateAvailable)() && node.Bounds.W <= dip8 && node.Bounds.W > dip0 && node.Bounds.X >= latest.X+latest.W && node.Bounds.Center().Y >= latest.Y && node.Bounds.Center().Y <= latest.Y+latest.H {
				dot = true
			}
		}
		if !dot {
			t.Fatal(latest, tt.Texts())
		}
	}
}

func TestGridKeyboardCursorOutline(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		click(t, tt, v.tr(keyOrganizeApps)())
		tt.Advance(time.Second)
		first := v.categories.filtered()[firstIndex]
		cell, ok := tt.Find(first.Name())
		if !ok {
			t.Fatal(msgMissingFirstCell)
		}
		edge := func() int {
			im := tt.Image()
			sum := sampleCount0
			for x := int(cell.X); x < int(cell.X)+testDIP12; x++ {
				sum += int(im.RGBAAt(x, int(cell.Center().Y)).R)
			}
			return sum
		}
		tt.Key(noModifiers, ui.KeyHome)
		tt.Frame()
		focused := edge()
		tt.Key(noModifiers, ui.KeyRight)
		tt.Frame()
		if d := edge() - focused; d > -sampleCount25 && d < wantCount25 {
			t.Errorf(msgDarkTCursorOutlineDidNotFollow, dark, d)
		}
		if v.categories.selected.PeekLen() != wantCount0 {
			t.Fatal(msgMovingFocusChangedSelection)
		}
	}
}

func TestCardSelectionKeepsVersionContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		v.cards.Set(sampleCards(cardCount1))
		tt.Advance(time.Second)
		cell, ok := tt.Find(testMotrix)
		if !ok {
			t.Fatal(msgMissingCard)
		}
		edge := func() int { return int(tt.Image().RGBAAt(int(cell.X+testDIP3), int(cell.Center().Y)).G) }
		idle := edge()
		check := func(state string) {
			t.Helper()
			tt.Advance(time.Second)
			if diff := edge() - idle; diff < -sampleCount15 || diff > wantCount15 {
				t.Errorf(msgSDarkVGridPaintedTheCard, state, dark, diff)
			}
			for _, label := range []string{testV120, testV200} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatal(msgMissingVersion, label)
				}
				assertTextContrast(t, tt, label, r)
			}
		}
		// Closing details leaves the cursor on the card. Clicking its body
		// gives the grid focus without selecting anything for batch actions.
		click(t, tt, v.cards.Peek()[firstIndex].Repo)
		if v.inspecting.Peek().id != sampleID1 {
			t.Fatal(msgDetailsDidNotOpen)
		}
		tt.Key(noModifiers, ui.KeyEscape)
		check(sampleAfterDetails)
		tt.ClickAt(cell.Center())
		check(sampleGridFocused)
		tt.ClickAt(ui.Point{X: cell.X + testDIP3, Y: cell.Center().Y})
		check(sampleCardEdge)
		if !v.categories.grid.Focused() || v.categories.selected.PeekLen() != wantCount0 {
			t.Fatal(msgUnexpectedFocusOrBatchSelection)
		}
		tt.Key(noModifiers, ui.KeyEnter)
		tt.Frame()
		if v.inspecting.Peek().id != sampleID1 {
			t.Fatal(msgKeyboardActivationLost)
		}
	}
}

func TestCardTitleHoverKeepsContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		v.cards.Set(sampleCards(cardCount1))
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		header, ok := tt.Find(testOwner0Motrix)
		if !ok {
			t.Fatal(msgMissingCardHeader)
		}
		// Sample the name line after the 40 DIP icon and 10 DIP gap.
		name := ui.Rect{X: header.X + testDIP50, Y: header.Y, W: testDIP60, H: header.H / testDIP2}
		for _, px := range []float32{name.X + testDIP10, header.X - testDIP4} {
			tt.MoveTo(ui.Point{X: px, Y: header.Y + testDIP10})
			for range sampleCount8 {
				assertTextContrast(t, tt, testMotrix, name)
				tt.Frame()
			}
		}
	}
}

const (
	testBackdropX      = 5
	testBackdropY      = 280
	testBackdropClicks = 2
)

func TestCardMenuAndDetailBackdrop(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.RightClickAt(categoryPoint(t, tt, testMotrix))
	click(t, tt, v.tr(keySeeVersions)())
	view := v.inspecting.Peek()
	if view.tab != keyReleaseAssets || tt.HasText(v.tr(keyMultiSelect)()) || !tt.HasText(v.tr(keyReleaseAssets)()) {
		t.Fatal(view, tt.Texts())
	}
	backdrop := ui.Point{X: testBackdropX, Y: testBackdropY}
	tt.ClickCount(backdrop, testBackdropClicks)
	tt.ClickAt(backdrop)
	if v.inspecting.Peek() != view {
		t.Fatal(v.inspecting.Peek(), tt.Texts())
	}
	tt.ClickCount(backdrop, testBackdropClicks)
	if v.inspecting.Peek() != (appInspection{}) || v.page.Peek() != pageLibrary {
		t.Fatal(v.inspecting.Peek(), tt.Texts())
	}
}

const (
	downVidRepo     = "Downvid/downvid"
	downVidTag      = "v1.15.0"
	downVidLinux    = "DownVid-Wails-linux-x64-1.15.0.deb"
	downVidLinuxTar = "DownVid-Wails-linux-x64-1.15.0.tar.gz"
	downVidMac      = "DownVid-Wails-mac-universal-1.15.0.dmg"
	downVidMacZip   = "DownVid-Wails-mac-universal-1.15.0.zip"
	downVidWin      = "DownVid-Wails-windows-x64-1.15.0-installer.exe"
	downVidWinZip   = "DownVid-Wails-windows-x64-1.15.0.zip"
	downVidPreview  = "downvid-assets"
)

func TestLibraryDetailsNativeAttachmentFilters(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.Repo = downVidRepo
	c.Latest.Owner, c.Latest.Repo, _ = strings.Cut(c.Repo, pathSlash)
	c.Latest.Tag, c.Latest.Body = downVidTag, emptyString
	c.Latest.Assets = []github.Asset{
		{ID: sampleID1, Name: downVidLinux}, {ID: sampleID2, Name: downVidLinuxTar},
		{ID: sampleID3, Name: downVidMac}, {ID: sampleID4, Name: downVidMacZip},
		{ID: sampleID5, Name: downVidWin}, {ID: sampleID6, Name: downVidWinZip},
	}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, c.Repo)
	click(t, tt, v.tr(keyReleaseAssets)())
	menuPreview(t, tt, keyReleaseAssets+hyphen+pageLibrary)
	if runtime.GOOS == systemDarwin {
		if !detailFilterIs(tt, v, keyRuleOS, keyReleaseDarwin) || !detailFilterIs(tt, v, keyRuleArch, prefixRelease+runtime.GOARCH) ||
			!tt.HasText(downVidMac) || !tt.HasText(downVidMacZip) || tt.HasText(downVidWin) || tt.HasText(downVidLinux) ||
			!tt.HasExactText(v.tr(keyReleaseSuggested)()) {
			t.Fatal(tt.Texts())
		}
		menuPreview(t, tt, downVidPreview)
	}
	pickDetailFilter(t, tt, v, keyRuleOS, keyReleaseWindows)
	click(t, tt, v.tr(keyAppDetails)())
	click(t, tt, v.tr(keyReleaseAssets)())
	if !detailFilterIs(tt, v, keyRuleOS, keyReleaseWindows) || !tt.HasText(downVidWin) || tt.HasText(downVidMac) {
		t.Fatal(tt.Texts())
	}
}

func TestViewLatestOnLibraryPage(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP820, testDIP600)
	cards := sampleCards(cardCount2)
	card := &cards[secondIndex]
	card.RepositoryID = sampleID87
	card.Checked = v.clock.Peek()
	card.Latest.Owner, card.Latest.Repo, _ = strings.Cut(card.Repo, pathSlash)
	card.Latest.Provider = sourceOfficialAPI
	card.Latest.Assets = []github.Asset{{ID: sampleID95, Name: testWinX64Zip, Size: sampleBytes1234}}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	v.input.Set(testJqlangJq)
	v.release.Set(github.Release{Owner: testJqlang, Repo: testJq, Tag: testV181, ID: sampleID123})
	v.query = func(string) { t.Fatal(msgUnexpectedNavigationToQuery) }
	v.busy.Set(true)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keySeeVersions)())
	tt.Advance(time.Second)
	if v.page.Peek() != pageLibrary || !tt.HasText(testWinX64Zip) || tt.HasText(testFeaturesAndFixes) || !tt.HasText(fmt.Sprintf(appLatestTagFormat, testV200, v.tr(keyLatestTag)())) || tt.HasText(wantHistory) {
		t.Fatal(tt.Texts())
	}
	var got downloader.Resource
	v.download = func(r downloader.Resource, _ string) { got = r }
	// Both panes stay mounted. Only the selected one may receive clicks.
	before, ok := tt.Find(v.tr(keyReleaseAssets)())
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Advance(time.Second)
	if !ok || !tt.HasText(testFeaturesAndFixes) || tt.Click(v.tr(keyDownload)()) == nil {
		t.Fatal(msgAssetActionsExposedWhileReadingNotes)
	}
	click(t, tt, v.tr(keyReleaseAssets)())
	tt.Advance(time.Second)
	if after, ok := tt.Find(v.tr(keyReleaseAssets)()); !ok || before != after || !tt.HasText(testWinX64Zip) {
		t.Fatal(tt.Texts())
	}
	refreshed := append([]library.Card(nil), cards...)
	refreshed[secondIndex].Checked = card.Checked.Add(time.Minute)
	v.cards.Set(refreshed)
	tt.Frame()
	click(t, tt, v.tr(keyDownload)())
	if got.Tag != testV200 || got.ReleaseID != sampleID12 || got.RepositoryID != sampleID87 || got.AssetID != sampleID95 || got.DigestSource != sourceOfficialAPI {
		t.Fatal(got)
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !tt.Focused(v.tr(keySeeVersions)()) || v.page.Peek() != pageLibrary || v.input.Peek() != testJqlangJq || v.release.Peek().ID != sampleID123 {
		t.Fatal(msgViewingAReleaseDisturbedTheLibraryOr)
	}
}

func TestLibraryVersionFollowsConfirmedSnapshot(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	cards := sampleCards(cardCount2)
	cards[secondIndex].Latest = github.Release{}
	cards[secondIndex].State = keyUnknownVersion
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keySeeVersions)())
	if !tt.HasText(v.tr(keyRecheck)()) || !tt.HasText(v.tr(keyUnknownVersion)()) {
		t.Fatal(tt.Texts())
	}
	cards = sampleCards(cardCount2)
	cards[secondIndex].Problem = keyRefreshFailed
	cards[secondIndex].Candidate = testV300
	cards[secondIndex].Latest.Cached = true
	cards[secondIndex].Latest.Provider = sourceOfficialAPI
	cards[secondIndex].Latest.FetchedAt = v.clock.Peek().Add(-github.ReleaseCacheTTL)
	v.cards.Set(cards)
	tt.Frame()
	if !tt.HasText(testV200) || tt.HasText(v.tr(keyTaskVersion)()+doubleSpace+testV200) || tt.HasText(testV300) ||
		!tt.HasText(v.releaseSource(cards[secondIndex].Latest)) {
		t.Fatal(tt.Texts())
	}
	cards = sampleCards(cardCount2)
	cards[secondIndex].Latest.Tag = testV300
	cards[secondIndex].Checked = v.clock.Peek()
	cards[secondIndex].Latest.Body = emptyString
	installer := testMotrix2 + runtime.GOOS + hyphen + runtime.GOARCH + extZip
	cards[secondIndex].Latest.Assets = []github.Asset{{Name: installer}}
	v.cards.Set(cards)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf(appLatestTagFormat, testV300, v.tr(keyLatestTag)())) || !tt.HasText(installer) || v.page.Peek() != pageLibrary {
		t.Fatal(tt.Texts())
	}
	cards = sampleCards(cardCount2)
	cards[secondIndex].Latest = github.Release{Tag: sampleV400Rc1, Prerelease: true, Body: samplePreviewNotes}
	cards[secondIndex].Checked = v.clock.Peek()
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseNotes)())
	if !tt.HasText(v.tr(keyReleasePreview)()+doubleSpace+cards[secondIndex].Latest.Tag) || !tt.HasText(samplePreviewNotes) {
		t.Fatal(msgExpectedTheConfirmedPreviewInTheOpen, tt.Texts())
	}
}

func TestAppHeaderActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP820, testDIP600)
	cards := sampleCards(cardCount1)
	cards[firstIndex].Repo = sampleOwnerPrefix + strings.Repeat(sampleLongName, sampleCount9)
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, wantAppDetails)
	var opened string
	v.openPolicy = func(url string) { opened = url }
	link, ok := tt.Find(v.tr(keyOpenRepo)())
	closeButton, closeOK := tt.Find(wantDismiss)
	picker, pickerOK := tt.Find(v.tr(keyReleaseVersions)())
	if !ok || !closeOK || !pickerOK || link.Y+link.H > picker.Y || picker.X+picker.W > closeButton.X || picker.Center().Y != closeButton.Center().Y {
		t.Fatal(msgHeaderActionsOverlapOrAreMisaligned, link, picker, closeButton)
	}
	click(t, tt, v.tr(keyOpenRepo)())
	if opened != githubBaseURL+cards[firstIndex].Repo || tt.HasText(v.tr(keyChangeIcon)()) || tt.HasText(v.tr(keyAutoIcon)()) {
		t.Fatal(opened, tt.Texts())
	}
	icon, ok := tt.Find(v.tr(keyManageIcon)())
	if !ok {
		t.Fatal(msgMissingAppIconButton)
	}
	tt.ClickAt(ui.Point{X: icon.X + icon.W - testDIP8, Y: icon.Y + icon.H - testDIP8})
	tt.Frame()
	choose, ok := tt.Find(v.tr(keyChangeIcon)())
	if !ok || !tt.HasText(v.tr(keyAutoIcon)()) || choose.Y < icon.Y+icon.H {
		t.Fatal(msgIconMenuShouldOpenBelowTheApp, choose, icon, tt.Texts())
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !tt.HasText(wantHistory) || tt.HasText(v.tr(keyAutoIcon)()) {
		t.Fatal(msgEscapeShouldOnlyDismissTheIconMenu)
	}
	click(t, tt, v.tr(keyManageIcon)())
	if !tt.HasText(v.tr(keyChangeIcon)()) || !tt.HasText(v.tr(keyAutoIcon)()) {
		t.Fatal(msgMissingIconMenuActions, tt.Texts())
	}
}

func TestAppDetailToggleFeedback(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP820, testDIP600)
	db, err := store.Open(filepath.Join(t.TempDir(), sampleLibraryDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v.ctx = t.Context()
	id, err := db.AddRepository(v.ctx, testOwner0Motrix, sampleCount1, sampleCount0, github.Repository{})
	if err != nil {
		t.Fatal(err)
	}
	var job func()
	var reported error
	v.app = &app.App{Library: library.New(db, nil, nil)}
	v.background = func(fn func()) { job = fn }
	v.post = func(fn func()) { fn() }
	v.report = func(err error) { reported = err }
	refresh := func() {
		t.Helper()
		entries, err := db.Library(v.ctx)
		if err != nil || len(entries) != singleItem {
			t.Fatal(entries, err)
		}
		cards := sampleCards(cardCount1)
		cards[firstIndex].Entry = entries[firstIndex]
		if !entries[firstIndex].Tracking {
			cards[firstIndex].Problem = keyTrackingPaused
		}
		v.cards.Set(cards)
		tt.Frame()
	}
	refresh()
	v.page.Set(pageLibrary)
	tt.Frame()
	v.inspecting.Set(appInspection{id: id})
	tt.Frame()
	tt.Advance(time.Second)
	for _, step := range []struct{ action, result, next string }{
		{keyPinApp, keyAppPinned, keyUnpinApp},
		{keyStopTracking, keyChecksPaused, keyResumeTracking},
		{keyUnpinApp, keyAppUnpinned, keyPinApp},
		{keyResumeTracking, keyChecksResumed, keyStopTracking},
	} {
		label, result := v.tr(step.action)(), v.tr(step.result)()
		before, ok := tt.Find(label)
		if !ok {
			t.Fatal(label, tt.Texts())
		}
		click(t, tt, label)
		tt.Advance(testMilliseconds100 * time.Millisecond)
		if job == nil || tt.HasExactText(result) || tt.HasExactText(v.tr(keyWaitingIo)()) {
			t.Fatal(label, tt.Texts())
		}
		job()
		job = nil
		refresh()
		tt.Advance(testMilliseconds250 * time.Millisecond)
		r, shown := tt.Find(result)
		if reported != nil || !shown || !before.Contains(r.Center()) || r.X < before.X || r.X+r.W > before.X+before.W {
			t.Fatal(reported, before, r, tt.Texts())
		}
		tt.Advance(resultDuration)
		tt.Advance(testMilliseconds200 * time.Millisecond)
		if next, ok := tt.Find(v.tr(step.next)()); !ok || next != before || tt.HasExactText(result) {
			t.Fatal(before, next, tt.Texts())
		}
	}
	click(t, tt, v.tr(keyStopTracking)())
	click(t, tt, v.tr(keyDismiss)())
	tt.Advance(time.Second)
	job()
	refresh()
	v.inspecting.Set(appInspection{id: id})
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasExactText(v.tr(keyChecksPaused)()) || !tt.HasExactText(v.tr(keyResumeTracking)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyPinApp)())
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if !tt.HasExactText(v.tr(keyWaitingIo)()) {
		t.Fatal(tt.Texts())
	}
	ctx, cancel := context.WithCancel(v.ctx)
	cancel()
	v.ctx = ctx
	job()
	tt.Frame()
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if !errors.Is(reported, context.Canceled) || tt.HasExactText(v.tr(keyAppPinned)()) || tt.HasExactText(v.tr(keyWaitingIo)()) {
		t.Fatal(reported, tt.Texts())
	}
}

func TestLibraryCardExit(t *testing.T) {
	for _, compact := range []bool{false, true} {
		tt, v := categoryFixture(t, false)
		cards := sampleCards(cardCount1)
		v.cards.Set(cards)
		tt.Frame()
		if compact {
			click(t, tt, v.tr(keyGridShowCompact)())
		}
		tt.Advance(time.Second)
		tt.SetReduceMotion(false)
		id := cards[firstIndex].ID
		box := v.categories.cardAnchors[id].Bounds()
		if box.Empty() {
			t.Fatal(box)
		}
		v.cards.Set(nil)
		tt.Frame()
		tt.Advance(cardExitDuration / centerDivisor)
		tt.Frame()
		mid := v.categories.cardAnchors[id].Bounds()
		if mid.Empty() || mid.W >= box.W || tt.HasExactText(v.tr(keyEmptyLibrary)()) {
			t.Error(box, mid, tt.Texts())
		}
		menuPreview(t, tt, fmt.Sprintf(cardExitPreview, compact))
		tt.Advance(cardExitDuration)
		tt.Frame()
		if v.categories.cardAnchors[id].Valid() || !tt.HasExactText(v.tr(keyEmptyLibrary)()) {
			t.Fatal(tt.Texts())
		}
	}
}

const cardExitPreview = "card-exit-%t"

func TestLibraryDirectRemoval(t *testing.T) {
	for _, fromMenu := range []bool{true, false} {
		tt, v, db, run := categoryDBFixture(t)
		card := v.categories.filtered()[firstIndex]
		if fromMenu {
			click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), card.Name()))
		} else {
			v.inspecting.Set(appInspection{id: card.ID})
			tt.Frame()
		}
		click(t, tt, v.tr(keyRemoveApp)())
		if fromMenu && v.inspecting.Peek().id != unsetID {
			t.Fatal(v.inspecting.Peek())
		}
		run()
		entries, err := db.Library(t.Context())
		if err != nil || len(entries) != len(v.cards.Peek())-singleItem || v.inspecting.Peek().id != unsetID {
			t.Fatal(err, entries, v.inspecting.Peek())
		}
		for _, entry := range entries {
			if entry.ID == card.ID {
				t.Fatal(entry)
			}
		}
	}
}

func TestLibraryOrderAndTracking(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP820, testDIP600)
	cards := sampleCards(cardCount3)
	cards[secondIndex].Pinned = false
	cards[secondIndex].AddedAt = cards[firstIndex].AddedAt.Add(time.Hour)
	cards[secondIndex].History = nil
	cards[secondIndex].State = keyNotDownloaded
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	first, ok := tt.Find(testOwner1LocalSend)
	second, found := tt.Find(testOwner0Motrix)
	if !ok || !found || first.X >= second.X || !tt.HasText(v.tr(keyByAdded)()) {
		t.Fatal(first, second, tt.Texts())
	}
	click(t, tt, testOwner1LocalSend)
	if !tt.HasExactText(v.tr(keyStopTracking)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseNotes)())
	click(t, tt, v.tr(keyAppDetails)())
	if !tt.HasExactText(wantRemoveApp) {
		t.Fatal(tt.Texts())
	}
	paused := append([]library.Card(nil), cards...)
	paused[secondIndex].Tracking = false
	paused[secondIndex].Problem = keyTrackingPaused
	v.cards.Set(paused)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyResumeTracking)()) || tt.HasExactText(v.tr(keyStopTracking)()) || !tt.HasExactText(v.tr(keyTrackingPaused)()) {
		t.Fatal(tt.Texts())
	}
}

func TestLibraryGridAndDialog(t *testing.T) {
	tt, v := shellFixture(t)
	v.cards.Set(sampleCards(cardCount300))
	click(t, tt, wantMyApps)
	if !tt.HasText(testMotrix) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, testOwner0Motrix)
	if !tt.HasText(wantHistory) || tt.HasText(testFeaturesAndFixes) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseNotes)())
	if !tt.HasText(testFeaturesAndFixes) || tt.HasText(wantHistory) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyAppDetails)())
	if !tt.HasText(wantHistory) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantDismiss)
	click(t, tt, wantAvailable)
	if !tt.HasText(testMotrix) || tt.HasText(testOwner1LocalSend) {
		t.Fatal(msgFilterDidNotNarrowResults)
	}
	click(t, tt, wantDownloads)
	click(t, tt, wantMyApps)
	if !tt.HasText(testMotrix) || tt.HasText(testOwner1LocalSend) {
		t.Fatal(msgFilterLost)
	}
	v.query = func(string) { t.Fatal(msgLibraryDownloadOpenedASeparateReleaseQuery) }
	click(t, tt, wantDownloadUpdate)
	if v.inspecting.Peek() != (appInspection{id: sampleID1, tab: keyReleaseAssets}) || v.page.Peek() != pageLibrary || tt.HasText(wantHistory) {
		t.Fatal(v.inspecting.Peek())
	}
	click(t, tt, wantDismiss)
	tt.Resize(testDIP820, testDIP600)
	v.language.Set(languageEnglish)
	v.page.Set(pageLibrary)
	tt.Frame()
	if r, ok := tt.Find(wantCheckUpdates); !ok || r.X+r.W > testDIP820 {
		t.Fatal(r)
	}
}

func TestLibraryPreferences(t *testing.T) {
	tt, v := shellFixture(t)
	click(t, tt, wantSettings)
	click(t, tt, wantDownloadPrefs)
	click(t, tt, test3)
	click(t, tt, test2LibraryPreferences)
	tt.Scroll(ui.Point{X: testDIP520, Y: testDIP410}, testDIP0, testDIP200)
	tt.Frame()
	click(t, tt, test7)
	click(t, tt, test14)
	if p := v.prefs.Peek(); p.MaxActive != wantCount2 || p.Library.MetadataDays != wantCount14 {
		t.Fatal(p)
	}
	click(t, tt, test12LibraryPreferences)
	click(t, tt, test6)
	if v.prefs.Peek().Library.CheckHours != wantCount6 {
		t.Fatal(msgPeriod)
	}
	click(t, tt, wantAutoCheck)
	if v.prefs.Peek().Library.Auto || tt.HasText(test6) {
		t.Fatal(msgAuto)
	}
	click(t, tt, wantNetwork)
	click(t, tt, test30)
	click(t, tt, wantManualOnly)
	if v.prefs.Peek().RefreshMinutes != wantCount0 {
		t.Fatal(msgManual)
	}
}

func TestBatchOnlyAffectsMatchingStates(t *testing.T) {
	tt, v := shellFixture(t)
	var paused, resumed string
	v.pause = func(id string) { paused += id }
	v.resume = func(id string) { resumed += id }
	v.tasks.Set([]downloader.Task{{ID: testA, State: downloader.StateDownloading}, {ID: testB, State: downloader.StatePaused}, {ID: testC, State: downloader.StateFailed}, {ID: testD, State: downloader.StateQueued}, {ID: testE, State: downloader.StateCompleted}})
	click(t, tt, wantDownloads)
	click(t, tt, wantPauseAll)
	click(t, tt, wantResumeAll)
	click(t, tt, wantRetryAll)
	if paused != testAd || resumed != testBc {
		t.Fatal(paused, resumed)
	}
	task := downloader.Task{State: downloader.StateDownloading, Transferred: testDIP1024, BytesPerSecond: testDIP1024, Resource: downloader.Resource{Size: sampleBytes3072}}
	if text := transferText(languageEnglish, task); !strings.Contains(text, test2sLeft) || !strings.Contains(text, test10KiBS) {
		t.Fatal(text)
	}
}

func TestReadingDialogsResizeInPlace(t *testing.T) {
	for _, details := range []bool{true, false} {
		tt, v := shellFixture(t)
		tt.Resize(testDIP820, testDIP600)
		body := strings.Repeat(testNotesLongContent, testDIP55)
		closeLabel := wantDismiss
		if details {
			cards := sampleCards(cardCount1)
			cards[firstIndex].Latest.Body = body
			v.cards.Set(cards)
			v.page.Set(pageLibrary)
			tt.Frame()
			click(t, tt, wantAppDetails)
		} else {
			v.showTestRelease(github.Release{Owner: testCli, Repo: testCli, Tag: testV1, Body: body, Provider: sourceOfficialAPI})
			tt.Frame()
			click(t, tt, wantReleaseNotes)
		}
		tt.Advance(time.Second)
		tt.Frame()
		small, ok := tt.Find(closeLabel)
		if !ok || small.X+small.W > testDIP820 || small.Y < testDIP0 {
			t.Fatal(closeLabel, small)
		}
		tt.Resize(testDIP1920, testDIP1080)
		tt.Frame()
		tt.Frame()
		large, ok := tt.Find(closeLabel)
		if !ok || large.X < testDIP1400 || large.Y < testDIP0 || large.Y > testDIP200 {
			t.Fatal(closeLabel, large)
		}
		if details {
			if footer, ok := tt.Find(wantRemoveApp); !ok || footer.Y < testDIP850 || footer.Y+footer.H > testDIP1080 {
				t.Fatal(footer)
			}
		}
		tt.Resize(testDIP820, testDIP600)
		tt.Frame()
		click(t, tt, closeLabel)
	}
}

func TestLibraryCheckFeedback(t *testing.T) {
	tt, v := shellFixture(t)
	v.cards.Set(sampleCards(cardCount1))
	v.page.Set(pageLibrary)
	v.running.Set(true)
	stopped := false
	v.stopBatch = func() { stopped = true }
	tt.Frame()
	button, ok := tt.Find(wantStopCheck)
	spinner, visible := tt.Find(v.tr(keyWaitingIo)())
	if !ok || !visible || spinner.X < button.X || spinner.X+spinner.W > button.X+button.W {
		t.Fatal(button, spinner)
	}
	click(t, tt, wantStopCheck)
	if !stopped {
		t.Fatal(msgSpinnerDisabledStopAction)
	}
	p := library.Progress{Failed: sampleCount2, Issue: &library.CheckIssue{Kind: testTag, Reason: keyRefreshFailed, Repo: testOR, Cause: context.DeadlineExceeded, RetryAt: time.Now().Add(time.Minute)}}
	for _, test := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, testLibraryCheckFeedback}, {&network.StatusError{Status: http.StatusForbidden}, testHTTP403}, {nil, testLibraryCheckFeedback2}, {errors.New(testSensitiveRawError), testLibraryCheckFeedback3},
	} {
		p.Issue.Cause = test.err
		msg := checkMessage(languageChinese, p)
		if !strings.Contains(msg, test.want) || !strings.Contains(msg, test2LibraryCheckFeedback) || !strings.Contains(msg, testOR) || strings.Contains(msg, testSensitive) {
			t.Fatal(msg)
		}
	}
}

const (
	cardCount2                                    = 2
	cardCount300                                  = 300
	msgAssetActionsExposedWhileReadingNotes       = "asset actions exposed while reading notes"
	msgDarkTCursorOutlineDidNotFollow             = "dark=%t: cursor outline did not follow keyboard navigation (%d)"
	msgDetailsDidNotOpen                          = "details did not open"
	msgEscapeShouldOnlyDismissTheIconMenu         = "Escape should only dismiss the icon menu"
	msgExpectedTheConfirmedPreviewInTheOpen       = "expected the confirmed preview in the open dialog"
	msgHeaderActionsOverlapOrAreMisaligned        = "header actions overlap or are misaligned"
	msgIconMenuShouldOpenBelowTheApp              = "icon menu should open below the app icon"
	msgKeyboardActivationLost                     = "keyboard activation lost"
	msgLibraryDownloadOpenedASeparateReleaseQuery = "library download opened a separate release query"
	msgMissingAppIconButton                       = "missing app icon button"
	msgMissingCard                                = "missing card"
	msgMissingCardHeader                          = "missing card header"
	msgMissingFirstCell                           = "missing first cell"
	msgMissingIconMenuActions                     = "missing icon menu actions"
	msgMissingPinnedCardHeader                    = "missing pinned card header"
	msgMissingVersion                             = "missing version"
	msgMovingFocusChangedSelection                = "moving focus changed selection"
	msgSDarkVGridPaintedTheCard                   = "%s dark=%v: grid painted the card gutter (delta %d)"
	msgSearchFieldVDidNotReceiveThe               = "search field %v did not receive the caret %v"
	msgSearchLostFocusOrDidNotFilter              = "search lost focus or did not filter cards: %v"
	msgTabDidNotLeaveSearch                       = "Tab did not leave search"
	msgUnexpectedFocusOrBatchSelection            = "unexpected focus or batch selection"
	msgUnexpectedNavigationToQuery                = "unexpected navigation to query"
	msgViewingAReleaseDisturbedTheLibraryOr       = "viewing a release disturbed the library or the independent query"
	sampleAfterDetails                            = "after details"
	sampleCardEdge                                = "card edge"
	sampleGridFocused                             = "grid focused"
	sampleLongName                                = "long-name-"
	samplePreviewNotes                            = "Preview notes"
	sampleV400Rc1                                 = "v4.0.0-rc.1"
	timeField3                                    = 3
	timeField4                                    = 4
	timeField5                                    = 5
)
