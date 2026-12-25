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
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	fixtureRepo          = `{"id":123456,"private":false,"full_name":"example-owner/example-app"}`
	fixtureTag           = `{"id":234567,"tag_name":"v1.2.3","published_at":"2026-12-14T10:00:00Z"}`
	fixtureTagName       = "v1.2.3"
	fixtureLivePublished = "2026-12-16T09:15:00Z"
	fixtureLiveRelease   = `{"id":234568,"tag_name":"v1.2.4","published_at":"` + fixtureLivePublished + `"}`
	fixtureLiveFiles     = `[{"id":345679,"name":"windows-x64.zip","size":1,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.4/windows-x64.zip"}]`
	fixtureReleases      = "[" + fixtureTag + "]"
	fixtureBinary        = "windows-x64.zip"
	fixtureFiles         = `[{"id":345678,"name":"windows-x64.zip","size":1,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.3/windows-x64.zip"}]`
	fixtureBytes         = "x"
	fixtureRoot          = "/repos/example-owner/example-app"
	fixtureHistory       = fixtureRoot + "/releases"
	fixtureLatest        = fixtureHistory + "/latest"
	fixtureSingle        = fixtureHistory + "/234567"
	fixtureAssets        = fixtureSingle + "/assets"
	fixtureLiveAssets    = fixtureHistory + "/234568/assets"
)

func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) }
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
			body = fixtureLiveFiles
		case fixtureSingle:
			body = fixtureTag
		case fixtureHistory:
			body = fixtureReleases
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
	hit := func(key string) { click(t, tt, v.tr(key)()); tt.Frame() }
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
	hit(keyMarketSave)
	if v.market.item.Peek() != nil || v.market.flight.Peek() != nil {
		t.Fatal(keyMarketSave)
	}
	cards, err = a.Library.Cards(ctx, v.prefs.Peek().Library)
	if err != nil || len(cards) != singleItem {
		t.Fatal(cards, err)
	}
	if saved := cards[firstIndex]; saved.ID != card.ID || saved.Metadata.Language != testGo || saved.Metadata.Stars == nil || *saved.Metadata.Stars != stars {
		t.Fatal(saved)
	}
	v.cards.Set(cards)
	tt.Frame()
	hit(keyMarketDownload)
	if q := v.market.quick.Peek(); q == nil || q.release.Peek() == nil || queries != emptyCount {
		t.Fatal(tt.Texts(), queries)
	}
	target := t.TempDir()
	apptest.AnswerOpen([]string{target})
	hit(keyTaskChangeDir)
	hit(keyDownload)
	tasks := a.Downloads.Tasks()
	if v.page.Peek() != pageMarket || v.market.quick.Peek() == nil || len(v.tasks.Peek()) != singleItem {
		t.Fatal(v.page.Peek(), v.tasks.Peek())
	}
	if queries != emptyCount || len(tasks) != singleItem || tasks[firstIndex].State != downloader.StateCompleted || tasks[firstIndex].Path != filepath.Join(target, fixtureBinary) {
		t.Fatal(queries, tasks)
	}
	v.refreshTasks(false)
	tt.Frame()
	if !tt.HasText(v.tr(keyOpenDir)()) || !tt.HasText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	hit(keyDismiss)
	if err = a.Downloads.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	v.refreshTasks(false)
	tt.Frame()
	click(t, tt, p.Name)
	published := func(at time.Time) string { return fmt.Sprintf(v.tr(keyMarketPublished)(), date(at)) }
	original, err := time.Parse(time.RFC3339, c.Display[firstIndex].Release.Published)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := time.Parse(time.RFC3339, fixtureLivePublished)
	if err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText(v.tr(keyMarketSnapshot)()) || !tt.HasExactText(published(original)) {
		t.Fatal(tt.Texts())
	}
	hit(keyMarketDownload)
	hit(catLive)
	if q := v.market.quick.Peek(); q == nil || !q.changed || q.selected.Len() != emptyCount || !q.release.Peek().publishedAt.Equal(latest) {
		t.Fatal(tt.Texts())
	}
	hit(keyDismiss)
	if !tt.HasExactText(v.tr(keyMarketLive)()) || !tt.HasExactText(published(latest)) {
		t.Fatal(tt.Texts())
	}
	hit(keyMarketDownload)
	if q := v.market.quick.Peek(); q == nil || !q.release.Peek().publishedAt.Equal(latest) {
		t.Fatal(tt.Texts())
	}
	hit(keyDismiss)
	hit(keyMarketQuery)
	if !tt.HasExactText(v.tr(keyMarketLive)()) || !tt.HasExactText(fixtureBinary) || !tt.HasExactText(published(latest)) {
		t.Fatal(tt.Texts())
	}
	hit(catHistory)
	hit(keyMarketHistory)
	click(t, tt, fixtureTagName)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMarketLatest)()) || !tt.HasExactText(published(original)) {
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
	if !tt.HasExactText(published(original)) {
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
	hit(keyMarketDownload)
	if !tt.HasExactText(v.tr(keyDownload)()) || tt.HasText(v.tr(catInvalid)()) {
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
