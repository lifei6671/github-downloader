//go:build catalogdialog && !catalogwindow

package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	fixtureOlderTag   = `,{"id":%d,"tag_name":"v0.0.%d","published_at":"2026-12-13T10:00:00Z"}`
	fixtureMacName    = "example-macos-arm64.dmg"
	fixtureMacAsset   = `,{"id":345680,"name":"` + fixtureMacName + `","size":99,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.4/` + fixtureMacName + `"}]`
	fixtureMenuNarrow = "market-versions-narrow"
	fixtureUnowned    = "market-removed-download"
	fixtureRestored   = "market-restored-download"
	fixtureFilter     = "market-restored-filter"
	fixtureBytes      = "x"
	fixtureCopy       = "windows-x64 (1).zip"
)

func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) }
func TestAssetRevealStopsAtNewestCopy(t *testing.T) {
	_, v := shellWithTheme(t, false)
	v.ctx = t.Context()
	v.background = func(job func()) { job() }
	v.post = v.background
	dir := t.TempDir()
	old := assetStatus{id: testA, state: downloader.StateCompleted, path: filepath.Join(dir, fixtureBinary), bytes: sampleBytes2}
	newer := assetStatus{id: testB, state: downloader.StateCompleted, path: filepath.Join(dir, fixtureCopy), bytes: sampleBytes2, completedAt: time.Now()}
	if err := os.WriteFile(newer.path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	files := assetMatches{old, newer}
	before := len(apptest.Revealed())
	v.inspectAssetFiles(files, true)
	got := apptest.Revealed()
	if len(got) != before+singleItem || got[before] != newer.path || files[firstIndex] != old || v.assetFiles.missing.PeekHas(old.id) {
		t.Fatal(got, files)
	}
}

func TestLibraryDetailReveal(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	v.ctx = t.Context()
	v.background = func(job func()) { job() }
	v.post = v.background
	path := filepath.Join(t.TempDir(), fixtureCopy)
	if err := os.WriteFile(path, []byte(fixtureBytes), privateFileMode); err != nil {
		t.Fatal(err)
	}
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.RepositoryID = sampleID42
	c.Latest.Owner, c.Latest.Repo, _ = strings.Cut(c.Repo, pathSlash)
	file := github.Asset{ID: sampleID1, Name: fixtureBinary, Size: int64(len(fixtureBytes))}
	c.Latest.Assets = []github.Asset{file}
	c.History = []store.History{{TaskID: testA, Tag: c.Latest.Tag, ReleaseID: c.Latest.ID, AssetID: file.ID, Size: file.Size, Path: path}}
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	tt.Advance(time.Second)
	before := len(apptest.Revealed())
	click(t, tt, v.tr(keyLibraryDownloaded)())
	if got := apptest.Revealed(); len(got) != before+singleItem || got[before] != path || v.inspecting.Peek().id != unsetID {
		t.Fatal(got, path, v.inspecting.Peek())
	}
	v.inspecting.Set(appInspection{id: c.ID})
	tt.Frame()
	tt.Advance(time.Second)
	menuPreview(t, tt, pageLibrary+hyphen+keyShowFile)
	for _, key := range []string{keyLibraryDownloaded, keyAssetDownloaded} {
		if key == keyAssetDownloaded {
			click(t, tt, v.tr(keyReleaseAssets)())
		}
		before := len(apptest.Revealed())
		click(t, tt, v.tr(key)())
		if got := apptest.Revealed(); len(got) != before+singleItem || got[before] != path {
			t.Fatal(key, got, path)
		}
	}
}

func TestCatalogConfirmDialog(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	c.Source.ID = fixtureCatalogID
	sample := &c.Display[firstIndex].Profiles[firstIndex].Assets[firstIndex]
	sample.Name = fixtureBinary
	sample.Size = int64(len(fixtureBytes))
	p := c.Packages[firstIndex]
	saveMarketFixture(t, a, c)
	queries := emptyCount
	history := fixtureReleases
	for n := visibleReleaseRows; n > emptyCount; n-- {
		history += fmt.Sprintf(fixtureOlderTag, n, n)
	}
	history += fixtureListEnd
	transport := releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, fixtureBinary) {
			queries++
		}
		body := emptyString
		switch req.URL.Path {
		case fixtureRoot:
			body = fixtureRepo
		case fixtureLatest:
			body = fixtureLiveRelease
		case fixtureLiveAssets:
			body = strings.TrimSuffix(fixtureLiveFiles, fixtureListEnd) + fixtureMacAsset
		case fixtureSingle:
			body = fixtureTag
		case fixtureHistory:
			body = history
		case fixtureAssets:
			body = fixtureFiles
		default:
			if !strings.HasSuffix(req.URL.Path, fixtureBinary) {
				return nil, github.ErrSubscriptionPage
			}
			body = fixtureBytes
		}
		return &http.Response{Request: req, Header: make(http.Header), StatusCode: http.StatusOK, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	a.GitHub.HTTP = transport
	a.Downloads.Shutdown()
	a.Downloads, err = downloader.New(ctx, a.Store, transport)
	if err != nil {
		t.Fatal(err)
	}
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	v.page.Set(pageSettings)
	tt.Frame()
	target := t.TempDir()
	prefs := v.prefs.Peek()
	prefs.Directory = target
	v.prefs.Set(prefs)
	v.app = a
	v.ctx = ctx
	v.win = new(*mygo.Window)
	v.background = func(f func()) { f() }
	v.post = v.background
	v.showDownloads = func() { t.Fatal(pageDownloads) }
	v.resume = func(id string) {
		if e := a.Downloads.RunQueued(ctx, id, nil); e != nil {
			t.Fatal(e)
		}
		if e := a.FinishDownload(ctx, id); e != nil {
			t.Fatal(e)
		}
	}
	hit := func(key string) { t.Helper(); click(t, tt, v.tr(key)()); tt.Frame() }
	view, err := a.MarketView(ctx, app.MarketCached)
	if err != nil {
		t.Fatal(err)
	}
	art := &marketIconFixture{}
	a.Library.Icons = library.NewIcons(a.Store, art, t.TempDir())
	v.market.view.Set(&view)
	v.page.Set(pageMarket)
	tt.Frame()
	tt.SetReduceMotion(false)
	hit(keyMarketSave)
	if v.market.flight.Peek() == nil || v.libraryTab.Shown().Empty() || v.market.busy.Peek() {
		t.Fatal(keyMarketSave)
	}
	tt.Advance(flightDuration)
	tt.Frame()
	if v.market.flight.Peek() != nil {
		t.Fatal(pageLibrary)
	}
	tt.SetReduceMotion(true)
	cards, err := a.Library.Cards(ctx, v.prefs.Peek().Library)
	if err != nil || len(cards) != singleItem {
		t.Fatal(cards, err)
	}
	card := &cards[firstIndex]
	stars := int64(sampleID123)
	card.Metadata.Stars, card.Metadata.Language = &stars, testGo
	if err = a.Store.Put(ctx, store.RepositoryMetadataKey(card.ID), card.Metadata); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Library.Icons.SetLocal(ctx, card.ID, card.Repo, brandPNG); err != nil {
		t.Fatal(err)
	}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, p.Name)
	// Opening details verifies the README parent even with a complete release snapshot.
	if queries != singleItem || !tt.HasExactText(v.tr(keyIntroError)()) {
		t.Fatal(queries, tt.Texts())
	}
	queries = emptyCount
	if v.market.item.Peek() == nil || !tt.HasExactText(v.tr(keyMarketRepo)()) {
		t.Fatal(tt.Texts())
	}
	hit(keyMarketUnsave)
	cards, err = a.Library.Cards(ctx, v.prefs.Peek().Library)
	if err != nil || len(cards) != emptyCount {
		t.Fatal(cards, err)
	}
	v.cards.Set(cards)
	tt.Frame()
	if v.market.item.Peek() == nil || !tt.HasExactText(v.tr(keyMarketSave)()) {
		t.Fatal(tt.Texts())
	}
	lease := v.artUsers[-p.Repository.NumericID()]
	if lease == nil || lease.image.Peek() == nil || !tt.HasExactText(testGo) || !tt.HasExactText(starCount(&stars)) || len(art.paths) != emptyCount {
		t.Fatal(tt.Texts(), art.paths)
	}
	detail := v.market.item.Peek()
	hit(keyReleaseAssets)
	tt.SetReduceMotion(false)
	hit(keyMarketSave)
	if v.market.item.Peek() != detail || v.market.flight.Peek() != nil {
		t.Fatal(keyMarketSave, v.market.item.Peek() == detail)
	}
	tt.SetReduceMotion(true)
	cards, err = a.Library.Cards(ctx, v.prefs.Peek().Library)
	if err != nil || len(cards) != singleItem {
		t.Fatal(cards, err)
	}
	if saved := cards[firstIndex]; saved.ID != card.ID || saved.Metadata.Language != testGo || saved.Metadata.Stars == nil || *saved.Metadata.Stars != stars {
		t.Fatal(saved)
	}
	v.cards.Set(cards)
	tt.Frame()
	if v.market.item.Peek() != detail || !tt.HasExactText(v.tr(keyMarketUnsave)()) || !tt.HasExactText(fixtureBinary) {
		t.Fatal(tt.Texts())
	}
	hit(keyMarketBack)
	direct := marketDeviceTarget(catalog.Windows, catalog.X64)
	hit(keyMarketDownload)
	if !direct {
		if q := v.market.quick.Peek(); q == nil || q.release.Peek() == nil || queries != emptyCount {
			t.Fatal(tt.Texts(), queries)
		}
		hit(keyDownload)
	}
	tasks := a.Downloads.Tasks()
	if v.page.Peek() != pageMarket || (v.market.quick.Peek() == nil) != direct || len(v.tasks.Peek()) != singleItem {
		t.Fatal(v.page.Peek(), v.tasks.Peek())
	}
	if queries != emptyCount || len(tasks) != singleItem || tasks[firstIndex].State != downloader.StateCompleted || tasks[firstIndex].Path != filepath.Join(target, fixtureBinary) {
		t.Fatal(queries, tasks)
	}
	v.refreshTasks(false)
	tt.Frame()
	if direct {
		if !tt.HasExactText(v.tr(keyDownloadAgain)()) {
			t.Fatal(tt.Texts())
		}
		menuPreview(t, tt, pageMarket+hyphen+keyDownloadAgain)
		// Restore the file while the window stays active. Admission is the
		// first observer to see the valid copy again.
		path := tasks[firstIndex].Path
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		tt.SetWindowActive(false)
		tt.Frame()
		tt.SetWindowActive(true)
		tt.Frame()
		if !tt.HasExactText(v.tr(keyMarketDownload)()) {
			t.Fatal(tt.Texts())
		}
		if err := os.WriteFile(path, []byte(fixtureBytes), privateFileMode); err != nil {
			t.Fatal(err)
		}
		hit(keyMarketDownload)
		if len(a.Downloads.Tasks()) != singleItem || !tt.HasExactText(v.tr(keyDownloadAgain)()) {
			t.Fatal(tt.Texts())
		}
		v.window.CloseToast(keyAlreadyQueued)
		tt.Frame()
		hit(keyDownloadAgain)
		v.refreshTasks(false)
		tt.Frame()
		if len(a.Downloads.Tasks()) != sampleCount2 || v.market.quick.Peek() != nil || !tt.HasExactText(v.tr(keyDownloadAgain)()) {
			t.Fatal(a.Downloads.Tasks(), tt.Texts())
		}
		for _, name := range []string{fixtureBinary, fixtureCopy} {
			if data, err := os.ReadFile(filepath.Join(target, name)); err != nil || string(data) != fixtureBytes {
				t.Fatal(name, err)
			}
		}
	} else {
		if !tt.HasText(v.tr(keyAssetDownloaded)()) || !tt.HasText(v.tr(keyOpenDir)()) {
			t.Fatal(tt.Texts())
		}
		hit(keyDismiss)
	}
	if err = a.Downloads.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	v.refreshTasks(false)
	syncCards := func(want int) {
		t.Helper()
		cards, err := a.Library.Cards(ctx, v.prefs.Peek().Library)
		if err != nil || len(cards) != want {
			t.Fatal(err, cards)
		}
		removed, err := a.RemovedMarketDownloads(ctx, &view)
		if err != nil {
			t.Fatal(err)
		}
		v.market.removedDownloads.Set(removed)
		v.cards.Set(cards)
		tt.Frame()
	}
	syncCards(singleItem)
	expectedFile := fixtureBinary
	if direct {
		expectedFile = fixtureCopy
	}
	checkReveal := func(key string) {
		t.Helper()
		before := len(apptest.Revealed())
		hit(key)
		got := apptest.Revealed()
		want := filepath.Join(target, expectedFile)
		if len(got) != before+singleItem || got[before] != want {
			t.Fatal(key, got, want)
		}
	}
	checkReveal(keyLibraryDownloaded)
	if direct {
		// A different file now occupies the newest path. All three
		// entry points must choose the same remaining copy.
		newest := filepath.Join(target, fixtureCopy)
		if err := os.WriteFile(newest, []byte(testB), privateFileMode); err != nil {
			t.Fatal(err)
		}
		after := v.cards.Peek()[firstIndex].Last().CompletedAt.Add(-time.Hour)
		if err := os.Chtimes(newest, after, after); err != nil {
			t.Fatal(err)
		}
		expectedFile = fixtureBinary
		tt.SetWindowActive(false)
		tt.SetWindowActive(true)
		checkReveal(keyLibraryDownloaded)
		click(t, tt, p.Name)
		checkReveal(keyLibraryDownloaded)
		hit(keyReleaseAssets)
		checkReveal(keyAssetDownloaded)
		hit(keyMarketBack)
		if err := os.WriteFile(newest, []byte(fixtureBytes), privateFileMode); err != nil {
			t.Fatal(err)
		}
		expectedFile = fixtureCopy
		tt.SetWindowActive(false)
		tt.SetWindowActive(true)
		compact := v.prefs.Peek()
		compact.CompactMarket = true
		v.prefs.Set(compact)
		tt.Frame()
		tag, hasTag := tt.Find(fixtureTagName)
		language, hasLanguage := tt.Find(testGo)
		if !hasTag || !hasLanguage || tag.Y+tag.H > language.Y || tt.HasExactText(v.tr(keyDownloadAgain)()) {
			t.Fatal(keyGridShowCompact, tt.Texts())
		}
		menuPreview(t, tt, keyGridShowCompact+hyphen+keyDownloadAgain)
		click(t, tt, fixtureTagName)
		if v.market.item.Peek() == nil || v.market.quick.Peek() != nil || !tt.Checked(v.tr(keyReleaseAssets)()) || len(a.Downloads.Tasks()) != emptyCount {
			t.Fatal(a.Downloads.Tasks(), tt.Texts())
		}
		hit(keyAppDetails)
		if !tt.HasExactText(v.tr(keyDownloadAgain)()) || len(a.Downloads.Tasks()) != emptyCount {
			t.Fatal(a.Downloads.Tasks(), tt.Texts())
		}
		hit(keyMarketBack)
		compact.CompactMarket = false
		v.prefs.Set(compact)
		tt.Frame()
	}
	menuPreview(t, tt, pageMarket+hyphen+keyShowFile)
	click(t, tt, p.Name)
	checkReveal(keyLibraryDownloaded)
	menuPreview(t, tt, keyAppDetails+hyphen+keyShowFile)
	hit(keyReleaseAssets)
	checkDownloaded := func() {
		t.Helper()
		if !tt.HasExactText(v.tr(keyAssetDownloaded)()) || !tt.HasExactText(v.tr(keyOpenDir)()) || tt.HasExactText(v.tr(keyDownload)()) {
			t.Fatal(tt.Texts())
		}
	}
	checkDownloaded()
	checkReveal(keyAssetDownloaded)
	if direct {
		// Clearing the task list left two history records. A third attempt
		// must keep the newest usable copy accessible alongside retry.
		failed := tasks[firstIndex]
		failed.ID, failed.State, failed.Path = testC, downloader.StateFailed, filepath.Join(target, testNewZip)
		v.tasks.Set([]downloader.Task{failed})
		tt.Frame()
		if !tt.HasExactText(v.tr(keyAssetDownloaded)()) || !tt.HasExactText(v.tr(keyAssetRetry)()) || !tt.HasExactText(v.tr(downloader.StateFailed)()) {
			t.Error(keyAssetRetry, tt.Texts())
		} else {
			checkReveal(keyAssetDownloaded)
		}
		menuPreview(t, tt, keyAssetDownloaded+hyphen+keyAssetRetry)
		v.tasks.Set(nil)
		tt.Frame()
	}
	hit(keyMarketUnsave)
	syncCards(emptyCount)
	checkDownloaded()
	checkReveal(keyAssetDownloaded)
	menuPreview(t, tt, fixtureUnowned)
	if !tt.HasExactText(v.tr(keyMarketSave)()) || v.market.marketCardData(v.market.item.Peek(), nil).Last().Tag != fixtureTagName {
		t.Fatal(tt.Texts())
	}
	hit(keyAppDetails)
	if tt.HasExactText(v.tr(keyNotDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	if direct && !tt.HasExactText(v.tr(keyDownloadAgain)()) {
		t.Fatal(tt.Texts())
	}
	hit(keyMarketBack)
	if direct && !tt.HasExactText(v.tr(keyDownloadAgain)()) {
		t.Fatal(tt.Texts())
	}
	openPicker := func() {
		v.market.startQuick(&view.Items[firstIndex], nil, nil)
		tt.Frame()
	}
	openPicker()
	checkDownloaded()
	hit(keyDismiss)
	click(t, tt, p.Name)
	hit(keyMarketSave)
	syncCards(singleItem)
	hit(keyReleaseAssets)
	checkDownloaded()
	menuPreview(t, tt, fixtureRestored)
	if len(v.market.removedDownloads.Peek()) != emptyCount || v.cards.Peek()[firstIndex].Last().Tag != fixtureTagName {
		t.Fatal(v.cards.Peek())
	}
	// Move both copies so no history entry points at an existing file.
	if direct {
		if err := os.Rename(filepath.Join(target, fixtureCopy), filepath.Join(t.TempDir(), fixtureCopy)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(filepath.Join(target, fixtureBinary), filepath.Join(t.TempDir(), fixtureBinary)); err != nil {
		t.Fatal(err)
	}
	hit(keyMarketBack)
	click(t, tt, p.Name)
	hit(keyReleaseAssets)
	if !tt.HasExactText(v.tr(keyAssetMissing)()) || !tt.HasExactText(v.tr(keyDownload)()) {
		t.Fatal(tt.Texts())
	}
	hit(keyAppDetails)
	if direct {
		hit(keyMarketBack)
		if !tt.HasExactText(v.tr(keyMarketDownload)()) || tt.HasExactText(v.tr(keyDownloadAgain)()) {
			t.Error(keyAssetMissing, tt.Texts())
		}
		menuPreview(t, tt, pageMarket+hyphen+keyAssetMissing)
		before := len(apptest.Revealed())
		hit(keyLibraryDownloaded)
		if len(apptest.Revealed()) != before || !tt.HasText(v.tr(keyAssetMissing)()) {
			t.Fatal(apptest.Revealed(), tt.Texts())
		}
		v.window.CloseToast(keyAssetMissing)
		tt.Frame()
		click(t, tt, p.Name)
	}
	published := func(at time.Time) string { return fmt.Sprintf(v.tr(keyMarketPublished)(), date(at)) }
	original, err := time.Parse(time.RFC3339, c.Display[firstIndex].Release.Published)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := time.Parse(time.RFC3339, fixtureLivePublished)
	if err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText(v.tr(keyMarketSnapshot)()) || !tt.HasText(published(original)) {
		t.Fatal(tt.Texts())
	}
	if direct {
		// A directory below an existing file must fail admission in place.
		prefs := v.prefs.Peek()
		prefs.Directory = filepath.Join(t.TempDir(), fixtureBinary)
		if err := os.WriteFile(prefs.Directory, []byte(fixtureBytes), privateFileMode); err != nil {
			t.Fatal(err)
		}
		v.prefs.Set(prefs)
		hit(keyMarketDownload)
		if v.market.quick.Peek() != nil || !tt.HasExactText(v.tr(keyFileFailed)()) || len(a.Downloads.Tasks()) != emptyCount {
			t.Fatal(tt.Texts())
		}
		menuPreview(t, tt, keyFileFailed)
		prefs.Directory = target
		v.prefs.Set(prefs)
		var jobs []func()
		v.background = func(job func()) { jobs = append(jobs, job) }
		hit(keyMarketDownload)
		hit(keyMarketDownload)
		tt.Advance(time.Second)
		pending, ok := tt.AccessByRole(ui.RoleButton, v.tr(keyMarketDownload)())
		if !ok || !pending.Busy || len(jobs) != singleItem || v.market.quick.Peek() != nil {
			t.Fatal(pending, len(jobs), tt.Texts())
		}
		hit(keyReleaseAssets)
		if row, found := tt.AccessByRole(ui.RoleButton, v.tr(keyDownload)()); found && !row.Disabled || !tt.HasExactText(v.tr(keyWaitingIo)()) {
			t.Error(keyWaitingIo, tt.Texts())
		}
		menuPreview(t, tt, keyReleaseAssets+hyphen+keyWaitingIo)
		hit(keyAppDetails)
		v.background = v.post
		jobs[firstIndex]()
		v.refreshTasks(false)
		tt.Frame()
		tasks = v.tasks.Peek()
		if v.market.quick.Peek() != nil || v.market.item.Peek() == nil || len(tasks) != singleItem ||
			tasks[firstIndex].Path != filepath.Join(target, fixtureBinary) || tasks[firstIndex].State != downloader.StateCompleted ||
			!tt.HasExactText(v.tr(keyDownloadAgain)()) {
			t.Fatal(tt.Texts(), tasks)
		}
		menuPreview(t, tt, keyDownloadAgain)
		if err := os.Rename(tasks[firstIndex].Path, filepath.Join(t.TempDir(), fixtureBinary)); err != nil {
			t.Fatal(err)
		}
		if err = a.Downloads.ClearCompleted(ctx); err != nil {
			t.Fatal(err)
		}
		v.refreshTasks(false)
		tt.Frame()
	}
	hit(keyReleaseAssets)
	hit(keyDownload)
	hit(catLive)
	if q := v.market.quick.Peek(); q == nil || !q.changed || q.selected.Len() != emptyCount || !q.release.Peek().publishedAt.Equal(latest) {
		t.Fatal(tt.Texts())
	}
	hit(keyDismiss)
	if v.market.quick.Peek() != nil || !tt.HasExactText(v.tr(keyMarketLive)()) || !tt.HasText(published(latest)) {
		t.Fatal(tt.Texts())
	}
	hit(keyDownload)
	if q := v.market.quick.Peek(); q == nil || !q.release.Peek().publishedAt.Equal(latest) {
		t.Fatal(tt.Texts())
	}
	hit(keyDismiss)
	hit(keyMarketQuery)
	// Only the Windows x64 asset exists in both releases. Select it
	// explicitly so the round trip tests the same filters on every host.
	pickDetailFilter(t, tt, v, keyRuleOS, keyReleaseWindows)
	pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseAmd64)
	if !tt.HasExactText(v.tr(keyMarketLive)()) || !tt.HasExactText(fixtureBinary) || !tt.HasText(published(latest)) {
		t.Fatal(tt.Texts())
	}
	beforeMenu, found := tt.Find(fixtureBinary)
	hit(keyReleaseVersions)
	afterMenu, visible := tt.Find(fixtureBinary)
	if !found || !visible || beforeMenu != afterMenu || !tt.HasExactText(fixtureTagName) ||
		tt.HasExactText(v.tr(keyReleasePrevious)()) || tt.HasExactText(v.tr(keyReleaseNext)()) {
		t.Fatal(beforeMenu, afterMenu, tt.Texts())
	}
	trailingCheck(t, tt, ui.RoleButton, fixtureCurrentTag)
	menuPreview(t, tt, keyMarketPast)
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	hit(keyReleaseVersions)
	trigger, found := tt.AccessByRole(ui.RoleButton, v.tr(keyReleaseVersions)())
	option, visible := tt.AccessByRole(ui.RoleButton, fixtureTagName)
	if !found || !visible || option.Bounds.X < trigger.Bounds.X || option.Bounds.X > trigger.Bounds.X+testDIP16 {
		t.Fatal(trigger.Bounds, option.Bounds)
	}
	menuPreview(t, tt, fixtureMenuNarrow)
	click(t, tt, fixtureTagName)
	tt.Frame()
	if !tt.Checked(v.tr(keyReleaseAssets)()) {
		t.Fatal(tt.Texts())
	}
	tt.Resize(testDIP1440, testDIP900)
	tt.Frame()
	hit(keyReleaseVersions)
	click(t, tt, fixtureCurrentTag)
	tt.Frame()
	if !detailFilterIs(tt, v, keyRuleOS, keyReleaseWindows) || !detailFilterIs(tt, v, keyRuleArch, keyReleaseAmd64) {
		t.Fatal(tt.Texts())
	}
	if !tt.HasExactText(v.tr(keyMarketLive)()) || tt.HasExactText(v.tr(keyMarketLatest)()) || tt.HasExactText(fixtureMacName) || !tt.HasExactText(fixtureBinary) || tt.HasExactText(v.tr(keyAssetMissing)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, fixtureFilter)
	hit(keyReleaseVersions)
	click(t, tt, fixtureTagName)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMarketLatest)()) || !tt.HasText(published(original)) {
		t.Fatal(tt.Texts())
	}
	hit(keyDownload)
	tt.Frame()
	if q := v.market.quick.Peek(); q == nil || q.selected.Len() != singleItem || q.release.Peek().plan.Choice.History == unsetID {
		t.Fatal(tt.Texts())
	}
	a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return nil, network.ErrBudget
	})
	hit(catLive)
	if q := v.market.quick.Peek(); q == nil || q.selected.Len() != singleItem || q.release.Peek() == nil ||
		q.release.Peek().tag != fixtureTagName || !tt.HasText(v.tr(catLimited)()) {
		t.Fatal(tt.Texts())
	}
	a.GitHub.HTTP = transport
	hit(catLive)
	if q := v.market.quick.Peek(); q == nil || q.selected.Len() != singleItem || !q.release.Peek().publishedAt.Equal(original) || tt.HasText(v.tr(catLimited)()) {
		t.Fatal(tt.Texts())
	}
	apptest.AnswerOpen([]string{t.TempDir()})
	hit(keyTaskChangeDir)
	hit(keyDownload)
	if v.page.Peek() != pageMarket || v.market.item.Peek() == nil || v.market.quick.Peek() == nil || v.market.quick.Peek().release.Peek().tag != fixtureTagName {
		t.Fatal(tt.Texts())
	}
	if tasks = a.Downloads.Tasks(); len(tasks) != singleItem || tasks[firstIndex].Resource.Tag != fixtureTagName || tasks[firstIndex].State != downloader.StateCompleted {
		t.Fatal(tasks)
	}
	if err = a.Downloads.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	v.refreshTasks(false)
	hit(keyDismiss)
	if !tt.HasText(published(original)) {
		t.Fatal(tt.Texts())
	}
	if queries == emptyCount {
		t.Fatal(catLive)
	}
	before := queries
	hit(keyMarketBack)
	if !tt.HasExactText(v.tr(keyMarketPublishedTime)()) || !tt.HasExactText(latest.Local().Format(monthTimeLayout)) {
		t.Fatal(tt.Texts())
	}
	if direct {
		// Simulate a newly mounted card with an older catalog snapshot
		// than the official release already present in the local cache.
		v.market.rememberRelease(&view.Items[firstIndex], nil)
		tt.Frame()
		if !tt.HasExactText(fixtureTagName) {
			t.Fatal(tt.Texts())
		}
		hit(keyMarketDownload)
		if !tt.HasExactText(fixtureCurrentTag) || !tt.HasText(v.tr(keyMarketChanged)()) || len(a.Downloads.Tasks()) != emptyCount || v.market.quick.Peek() != nil {
			t.Fatal(fixtureCurrentTag, tt.Texts())
		}
		menuPreview(t, tt, keyMarketChanged+hyphen+pageMarket)
		hit(keyMarketDownload)
		tasks = a.Downloads.Tasks()
		if len(tasks) != singleItem || tasks[firstIndex].Resource.Tag != fixtureCurrentTag || tasks[firstIndex].State != downloader.StateCompleted {
			t.Fatal(tasks, tt.Texts())
		}
		if err := os.Remove(tasks[firstIndex].Path); err != nil {
			t.Fatal(err)
		}
		if err := a.Downloads.ClearCompleted(ctx); err != nil {
			t.Fatal(err)
		}
		v.refreshTasks(false)
		tt.Frame()
	}
	openPicker()
	if tab, ok := detailFilterTab(tt, v, keyMarketOS, keyReleaseWindows); ok && !tab.Selected {
		pickDetailFilter(t, tt, v, keyMarketOS, keyReleaseWindows)
	}
	if !tt.HasExactText(fixtureBinary) || tt.HasExactText(fixtureMacName) || !tt.HasExactText(v.tr(keyDownload)()) || tt.HasText(v.tr(catInvalid)()) {
		t.Fatal(tt.Texts())
	}
	if q := v.market.quick.Peek(); q == nil || q.release.Peek() == nil || v.market.item.Peek() != nil {
		t.Fatal(tt.Texts())
	}
	apptest.AnswerOpen(nil)
	hit(keyTaskChangeDir)
	if len(a.Downloads.Tasks()) != emptyCount || len(art.paths) != emptyCount {
		t.Fatal(a.Downloads.Tasks(), art.paths)
	}
	target = t.TempDir()
	apptest.AnswerOpen([]string{target})
	hit(keyTaskChangeDir)
	hit(keyDownload)
	if v.page.Peek() != pageMarket {
		t.Fatal(v.page.Peek())
	}
	tasks = a.Downloads.Tasks()
	if before != queries {
		t.Fatal(queries, before)
	}
	if len(tasks) != singleItem || tasks[firstIndex].Path != filepath.Join(target, fixtureBinary) || tasks[firstIndex].State != downloader.StateCompleted || v.market.item.Peek() != nil || v.market.quick.Peek() == nil {
		t.Fatal(tasks)
	}
}
