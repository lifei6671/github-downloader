package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	stars := int64(15920)
	for i := range cards {
		name := []string{testMotrix, testLocalSend, testNeovim, testRustDesk, testZed, testVeryLongApplicationNameForLayout}[i%6]
		cards[i] = library.Card{Entry: store.Entry{ID: int64(i + 1), Repo: fmt.Sprintf(testOwner, i, name), Tracking: true, Pinned: i == 1,
			History: []store.History{{Path: testCDownloadsAppExe, Tag: testV120, Verified: true}}},
			Metadata: github.Repository{Description: fixtureSampleCards, Language: testGo, Stars: &stars},
			Latest:   github.Release{ID: 12, Tag: testV200, PublishedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Body: testFeaturesAndFixes},
			State:    keyUpdateAvailable}
		if i%2 != 0 {
			cards[i].State = keyDownloadedLatest
			cards[i].History[0].Tag = testV200
		}
		cards[i].History[0].CompletedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Hour)
		cards[i].AddedAt = cards[i].History[0].CompletedAt
	}
	return cards
}

func TestLibrarySearchFocus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		v.cards.Set(sampleCards(3))
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		label := v.tr(keySearchApps)()
		click(t, tt, label)
		field, found := tt.Find(label)
		caret, active := tt.TextCaret()
		if !found || !active || !field.Contains(caret.Center()) {
			t.Fatalf("search field %v did not receive the caret %v", field, caret)
		}
		// Check the insertion point before the first placeholder glyph, then
		// the outer focus indicator even during the caret's off phase.
		assertTextContrast(t, tt, label, ui.Rect{X: caret.X - 2, Y: caret.Y, W: 5, H: caret.H})
		tt.Advance(550 * time.Millisecond)
		assertTextContrast(t, tt, label, ui.Rect{X: field.Center().X, Y: field.Y - 5, W: 12, H: 9})
		tt.Type(testMotrix)
		tt.Frame()
		if !tt.Focused(label) || !tt.HasExactText(testMotrix) || tt.HasExactText(testLocalSend) {
			t.Fatalf("search lost focus or did not filter cards: %v", tt.Texts())
		}
		tt.KeyPress(0, ui.KeyTab)
		if tt.Focused(label) {
			t.Fatal("Tab did not leave search")
		}
	}
}

func TestFavoriteStampOnlyInAllApps(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	cards := sampleCards(1)
	cards[0].Pinned = true
	v.cards.Set(cards)
	click(t, tt, wantMyApps)
	checkStamp := func(want bool) {
		t.Helper()
		if !tt.HasExactText(testMotrix) || tt.HasExactText(v.tr(keyFavoriteStamp)()) != want {
			t.Fatalf("want favorite stamp visible=%v on Motrix, got %v", want, tt.Texts())
		}
	}
	checkStamp(true)
	header, ok := tt.Find(testOwner0Motrix)
	if !ok {
		t.Fatal("missing pinned card header")
	}
	stamp, ok := tt.Find(v.tr(keyFavoriteStamp)())
	if !ok || stamp.Y+stamp.H <= header.Y+header.H {
		t.Fatalf("favorite stamp should extend behind the card body, got stamp %v and header %v", stamp, header)
	}
	tt.ClickAt(ui.Point{X: header.X + 20, Y: header.Y + 20})
	tt.Frame()
	if v.inspecting.Peek().id != cards[0].ID {
		t.Fatal("favorite stamp blocked the card icon")
	}
	click(t, tt, wantDismiss)
	for _, tab := range []string{wantAvailable, wantPinned} {
		click(t, tt, tab)
		checkStamp(false)
		click(t, tt, v.tr(keyLibraryAll)())
		checkStamp(true)
	}
	unpinned := sampleCards(1)
	v.cards.Set(unpinned)
	tt.Frame()
	checkStamp(false)
}

func TestGridKeyboardCursorOutline(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		click(t, tt, v.tr(keyOrganizeApps)())
		tt.Advance(time.Second)
		first := v.categories.filtered()[0]
		cell, ok := tt.Find(first.Name())
		if !ok {
			t.Fatal("missing first cell")
		}
		edge := func() int {
			im := tt.Image()
			sum := 0
			for x := int(cell.X); x < int(cell.X)+12; x++ {
				sum += int(im.RGBAAt(x, int(cell.Center().Y)).R)
			}
			return sum
		}
		tt.Key(0, ui.KeyHome)
		tt.Frame()
		focused := edge()
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		if d := edge() - focused; d > -25 && d < 25 {
			t.Errorf("dark=%t: cursor outline did not follow keyboard navigation (%d)", dark, d)
		}
		if v.categories.selected.PeekLen() != 0 {
			t.Fatal("moving focus changed selection")
		}
	}
}

func TestCardSelectionKeepsVersionContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		v.cards.Set(sampleCards(1))
		tt.Advance(time.Second)
		cell, ok := tt.Find(testMotrix)
		if !ok {
			t.Fatal("missing card")
		}
		edge := func() int { return int(tt.Image().RGBAAt(int(cell.X+3), int(cell.Center().Y)).G) }
		idle := edge()
		check := func(state string) {
			t.Helper()
			tt.Advance(time.Second)
			if diff := edge() - idle; diff < -15 || diff > 15 {
				t.Errorf("%s dark=%v: grid painted the card gutter (delta %d)", state, dark, diff)
			}
			for _, label := range []string{testV120, testV200} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatal("missing version", label)
				}
				assertTextContrast(t, tt, label, r)
			}
		}
		// Closing details leaves the cursor on the card. Clicking its body
		// gives the grid focus without selecting anything for batch actions.
		click(t, tt, v.cards.Peek()[0].Repo)
		if v.inspecting.Peek().id != 1 {
			t.Fatal("details did not open")
		}
		tt.Key(0, ui.KeyEscape)
		check("after details")
		tt.ClickAt(cell.Center())
		check("grid focused")
		tt.ClickAt(ui.Point{X: cell.X + 3, Y: cell.Center().Y})
		check("card edge")
		if !v.categories.grid.Focused() || v.categories.selected.PeekLen() != 0 {
			t.Fatal("unexpected focus or batch selection")
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if v.inspecting.Peek().id != 1 {
			t.Fatal("keyboard activation lost")
		}
	}
}

func TestCardTitleHoverKeepsContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		v.cards.Set(sampleCards(1))
		v.page.Set(pageLibrary)
		tt.Frame()
		tt.Advance(time.Second)
		header, ok := tt.Find(testOwner0Motrix)
		if !ok {
			t.Fatal("missing card header")
		}
		// Sample the name line after the 40 DIP icon and 10 DIP gap.
		name := ui.Rect{X: header.X + 50, Y: header.Y, W: 60, H: header.H / 2}
		for _, px := range []float32{name.X + 10, header.X - 4} {
			tt.MoveTo(ui.Point{X: px, Y: header.Y + 10})
			for range 8 {
				assertTextContrast(t, tt, testMotrix, name)
				tt.Frame()
			}
		}
	}
}

func TestViewLatestOnLibraryPage(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(820, 600)
	cards := sampleCards(2)
	card := &cards[1]
	card.RepositoryID = 87
	card.Checked = v.clock.Peek()
	card.Latest.Owner, card.Latest.Repo, _ = strings.Cut(card.Repo, pathSlash)
	card.Latest.Provider = sourceOfficialAPI
	card.Latest.Assets = []github.Asset{{ID: 95, Name: testWinX64Zip, Size: 1234}}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	v.input.Set(testJqlangJq)
	v.release.Set(github.Release{Owner: testJqlang, Repo: testJq, Tag: testV181, ID: 123})
	v.query = func() { t.Fatal("unexpected navigation to query") }
	v.busy.Set(true)
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keySeeVersions)())
	tt.Advance(time.Second)
	if v.page.Peek() != pageLibrary || !tt.HasText(testFeaturesAndFixes) || !tt.HasText(v.tr(keyStableRelease)()+doubleSpace+testV200) || tt.HasText(wantHistory) {
		t.Fatal(tt.Texts())
	}
	var got downloader.Resource
	v.download = func(r downloader.Resource, _ string) { got = r }
	// Both panes stay mounted. Only the selected one may receive clicks.
	before, ok := tt.Find(v.tr(keyReleaseAssets)())
	if !ok || tt.Click(v.tr(keyDownload)()) == nil {
		t.Fatal("asset actions exposed while reading notes")
	}
	click(t, tt, v.tr(keyReleaseAssets)())
	tt.Advance(time.Second)
	if after, ok := tt.Find(v.tr(keyReleaseAssets)()); !ok || before != after || !tt.HasText(testWinX64Zip) {
		t.Fatal(tt.Texts())
	}
	refreshed := append([]library.Card(nil), cards...)
	refreshed[1].Checked = card.Checked.Add(time.Minute)
	v.cards.Set(refreshed)
	tt.Frame()
	click(t, tt, v.tr(keyDownload)())
	if got.Tag != testV200 || got.ReleaseID != 12 || got.RepositoryID != 87 || got.AssetID != 95 || got.DigestSource != sourceOfficialAPI {
		t.Fatal(got)
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !tt.Focused(v.tr(keySeeVersions)()) || v.page.Peek() != pageLibrary || v.input.Peek() != testJqlangJq || v.release.Peek().ID != 123 {
		t.Fatal("viewing a release disturbed the library or the independent query")
	}
}

func TestLibraryVersionFollowsConfirmedSnapshot(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	cards := sampleCards(2)
	cards[1].Latest = github.Release{}
	cards[1].State = keyUnknownVersion
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keySeeVersions)())
	if !tt.HasText(v.tr(keyRecheck)()) || !tt.HasText(v.tr(keyUnknownVersion)()) {
		t.Fatal(tt.Texts())
	}
	cards = sampleCards(2)
	cards[1].Problem = keyRefreshFailed
	cards[1].Candidate = testV300
	v.cards.Set(cards)
	tt.Frame()
	if !tt.HasText(v.tr(keyLastKnown)()+doubleSpace+testV200) || tt.HasText(testV300) {
		t.Fatal(tt.Texts())
	}
	cards = sampleCards(2)
	cards[1].Latest.Tag = testV300
	cards[1].Checked = v.clock.Peek()
	cards[1].Latest.Body = emptyString
	cards[1].Latest.Assets = []github.Asset{{Name: testWinX64Zip}}
	v.cards.Set(cards)
	tt.Frame()
	if !tt.HasText(v.tr(keyStableRelease)()+doubleSpace+testV300) || !tt.HasText(testWinX64Zip) || v.page.Peek() != pageLibrary {
		t.Fatal(tt.Texts())
	}
	cards = sampleCards(2)
	cards[1].Latest = github.Release{Tag: "v4.0.0-rc.1", Prerelease: true, Body: "Preview notes"}
	cards[1].Checked = v.clock.Peek()
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseNotes)())
	if !tt.HasText(v.tr(keyReleasePreview)()+doubleSpace+cards[1].Latest.Tag) || !tt.HasText("Preview notes") {
		t.Fatal("expected the confirmed preview in the open dialog", tt.Texts())
	}
}

func TestAppHeaderActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(820, 600)
	cards := sampleCards(1)
	cards[0].Repo = "owner/" + strings.Repeat("long-name-", 9)
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, wantAppDetails)
	var opened string
	v.openPolicy = func(url string) { opened = url }
	link, ok := tt.Find(v.tr(keyOpenRepo)())
	closeButton, closeOK := tt.Find(wantDismiss)
	picker, pickerOK := tt.Find(v.tr(keyReleaseVersions)())
	if !ok || !closeOK || !pickerOK || link.X+link.W > picker.X || picker.X+picker.W > closeButton.X ||
		link.Center().Y != closeButton.Center().Y || picker.Center().Y != closeButton.Center().Y {
		t.Fatal("header actions overlap or are misaligned", link, picker, closeButton)
	}
	click(t, tt, v.tr(keyOpenRepo)())
	if opened != githubBaseURL+cards[0].Repo || tt.HasText(v.tr(keyChangeIcon)()) || tt.HasText(v.tr(keyAutoIcon)()) {
		t.Fatal(opened, tt.Texts())
	}
	icon, ok := tt.Find(v.tr(keyManageIcon)())
	if !ok {
		t.Fatal("missing app icon button")
	}
	tt.ClickAt(ui.Point{X: icon.X + icon.W - 8, Y: icon.Y + icon.H - 8})
	tt.Frame()
	choose, ok := tt.Find(v.tr(keyChangeIcon)())
	if !ok || !tt.HasText(v.tr(keyAutoIcon)()) || choose.Y < icon.Y+icon.H {
		t.Fatal("icon menu should open below the app icon", choose, icon, tt.Texts())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !tt.HasText(wantHistory) || tt.HasText(v.tr(keyAutoIcon)()) {
		t.Fatal("Escape should only dismiss the icon menu")
	}
	click(t, tt, v.tr(keyManageIcon)())
	if !tt.HasText(v.tr(keyChangeIcon)()) || !tt.HasText(v.tr(keyAutoIcon)()) {
		t.Fatal("missing icon menu actions", tt.Texts())
	}
}

func TestAppDetailToggleFeedback(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(820, 600)
	db, err := store.Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v.ctx = t.Context()
	id, err := db.AddRepository(v.ctx, testOwner0Motrix, 1, 0, github.Repository{})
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
		if err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
		cards := sampleCards(1)
		cards[0].Entry = entries[0]
		if !entries[0].Tracking {
			cards[0].Problem = keyTrackingPaused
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
		tt.Advance(100 * time.Millisecond)
		if job == nil || tt.HasExactText(result) || tt.HasExactText(v.tr(keyWaitingIo)()) {
			t.Fatal(label, tt.Texts())
		}
		job()
		job = nil
		refresh()
		tt.Advance(250 * time.Millisecond)
		r, shown := tt.Find(result)
		if reported != nil || !shown || r.X < before.X || r.X+r.W > before.X+before.W {
			t.Fatal(reported, before, r, tt.Texts())
		}
		tt.Advance(resultDuration)
		tt.Advance(200 * time.Millisecond)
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
	tt.Advance(300 * time.Millisecond)
	if !tt.HasExactText(v.tr(keyWaitingIo)()) {
		t.Fatal(tt.Texts())
	}
	ctx, cancel := context.WithCancel(v.ctx)
	cancel()
	v.ctx = ctx
	job()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	if !errors.Is(reported, context.Canceled) || tt.HasExactText(v.tr(keyAppPinned)()) || tt.HasExactText(v.tr(keyWaitingIo)()) {
		t.Fatal(reported, tt.Texts())
	}
}

func TestLibraryOrderAndRemovalPrompt(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(820, 600)
	cards := sampleCards(3)
	cards[1].Pinned = false
	cards[1].AddedAt = cards[0].AddedAt.Add(time.Hour)
	cards[1].History = nil
	cards[1].State = keyNotDownloaded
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
	click(t, tt, wantRemoveApp)
	if !tt.HasText(v.tr(keyRemoveAppHint)()) || !tt.HasText(v.tr(keyConfirmRemove)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyCancel)())
	if !tt.HasText(wantRemoveApp) || tt.HasText(v.tr(keyConfirmRemove)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantRemoveApp)
	click(t, tt, v.tr(keyReleaseNotes)())
	click(t, tt, v.tr(keyAppDetails)())
	if !tt.HasText(wantRemoveApp) || tt.HasText(v.tr(keyConfirmRemove)()) {
		t.Fatal("removal still armed after switching tabs")
	}
	paused := append([]library.Card(nil), cards...)
	paused[1].Tracking = false
	paused[1].Problem = keyTrackingPaused
	v.cards.Set(paused)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyResumeTracking)()) || tt.HasExactText(v.tr(keyStopTracking)()) || !tt.HasExactText(v.tr(keyTrackingPaused)()) {
		t.Fatal(tt.Texts())
	}
}

func TestLibraryGridAndDialog(t *testing.T) {
	tt, v := shellFixture(t)
	v.cards.Set(sampleCards(300))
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
	click(t, tt, wantPinned)
	if tt.HasText(testMotrix) || !tt.HasText(testOwner1LocalSend) {
		t.Fatal(msgFilterDidNotNarrowResults)
	}
	click(t, tt, wantDownloads)
	click(t, tt, wantMyApps)
	if tt.HasText(testMotrix) {
		t.Fatal(msgFilterLost)
	}
	click(t, tt, wantAvailable)
	v.query = func() { t.Fatal("library download opened a separate release query") }
	click(t, tt, wantDownloadUpdate)
	if v.inspecting.Peek() != (appInspection{id: 1, tab: keyReleaseAssets}) || v.page.Peek() != pageLibrary || tt.HasText(wantHistory) {
		t.Fatal(v.inspecting.Peek())
	}
	click(t, tt, wantDismiss)
	tt.Resize(820, 600)
	v.language.Set(languageEnglish)
	v.page.Set(pageLibrary)
	tt.Frame()
	if r, ok := tt.Find(wantCheckUpdates); !ok || r.X+r.W > 820 {
		t.Fatal(r)
	}
}

func TestLibraryPreferences(t *testing.T) {
	tt, v := shellFixture(t)
	click(t, tt, wantSettings)
	click(t, tt, wantDownloadPrefs)
	click(t, tt, test3)
	click(t, tt, test2LibraryPreferences)
	click(t, tt, test7)
	click(t, tt, test14)
	if p := v.prefs.Peek(); p.MaxActive != 2 || p.Library.MetadataDays != 14 {
		t.Fatal(p)
	}
	click(t, tt, test12LibraryPreferences)
	click(t, tt, test6)
	if v.prefs.Peek().Library.CheckHours != 6 {
		t.Fatal(msgPeriod)
	}
	click(t, tt, wantAutoCheck)
	if v.prefs.Peek().Library.Auto || tt.HasText(test6) {
		t.Fatal(msgAuto)
	}
	click(t, tt, wantNetwork)
	click(t, tt, test30)
	click(t, tt, wantManualOnly)
	if v.prefs.Peek().RefreshMinutes != 0 {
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
	task := downloader.Task{State: downloader.StateDownloading, Transferred: 1024, BytesPerSecond: 1024, Resource: downloader.Resource{Size: 3072}}
	if text := transferText(languageEnglish, task); !strings.Contains(text, test2sLeft) || !strings.Contains(text, test10KiBS) {
		t.Fatal(text)
	}
}

func TestReadingDialogsResizeInPlace(t *testing.T) {
	for _, details := range []bool{true, false} {
		tt, v := shellFixture(t)
		tt.Resize(820, 600)
		body := strings.Repeat(testNotesLongContent, 55)
		closeLabel := wantReleaseClose
		if details {
			closeLabel = wantDismiss
			cards := sampleCards(1)
			cards[0].Latest.Body = body
			v.cards.Set(cards)
			v.page.Set(pageLibrary)
			tt.Frame()
			click(t, tt, wantAppDetails)
		} else {
			v.release.Set(github.Release{Owner: testCli, Repo: testCli, Tag: testV1, Body: body, Provider: sourceOfficialAPI})
			tt.Frame()
			click(t, tt, wantReleaseNotes)
		}
		tt.Advance(time.Second)
		tt.Frame()
		small, ok := tt.Find(closeLabel)
		if !ok || small.X+small.W > 820 || small.Y < 0 {
			t.Fatal(closeLabel, small)
		}
		tt.Resize(1920, 1080)
		tt.Frame()
		tt.Frame()
		large, ok := tt.Find(closeLabel)
		if !ok || large.X < 1400 || large.Y < 0 || large.Y > 200 {
			t.Fatal(closeLabel, large)
		}
		if details {
			if footer, ok := tt.Find(wantRemoveApp); !ok || footer.Y < 850 || footer.Y+footer.H > 1080 {
				t.Fatal(footer)
			}
		}
		tt.Resize(820, 600)
		tt.Frame()
		click(t, tt, closeLabel)
	}
}

func TestLibraryCheckFeedback(t *testing.T) {
	tt, v := shellFixture(t)
	v.cards.Set(sampleCards(1))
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
	p := library.Progress{Failed: 2, Issue: &library.CheckIssue{Kind: testTag, Reason: keyRefreshFailed, Repo: testOR, Cause: context.DeadlineExceeded, RetryAt: time.Now().Add(time.Minute)}}
	for _, test := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, testLibraryCheckFeedback}, {&network.StatusError{Status: 403}, testHTTP403}, {nil, testLibraryCheckFeedback2}, {errors.New(testSensitiveRawError), testLibraryCheckFeedback3},
	} {
		p.Issue.Cause = test.err
		msg := checkMessage(languageChinese, p)
		if !strings.Contains(msg, test.want) || !strings.Contains(msg, test2LibraryCheckFeedback) || !strings.Contains(msg, testOR) || strings.Contains(msg, testSensitive) {
			t.Fatal(msg)
		}
	}
}
