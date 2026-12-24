package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestMarketRefreshIconMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		loading := ui.NewSignal(false)
		tt := ui.NewTester(func() {
			v := desktopShell{window: ui.Current()}
			ui.DynamicOn(loading.Get, v.marketRefreshIcon)
		}, testDIP32, testDIP32)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(reduced)
		tt.Frame()
		idle := tt.Image()
		loading.Set(true)
		tt.Frame()
		first := tt.Image()
		before := tt.Stats()
		tt.Advance(testMilliseconds100 * time.Millisecond)
		tt.Frame()
		after := tt.Stats()
		if bytes.Equal(first.Pix, tt.Image().Pix) != reduced || before.Arranged != after.Arranged {
			t.Fatal(reduced, before, after)
		}
		loading.Set(false)
		tt.Frame()
		tt.Advance(testMilliseconds200 * time.Millisecond)
		tt.Frame()
		if !bytes.Equal(idle.Pix, tt.Image().Pix) {
			t.Fatal(reduced, tt.Stats())
		}
	}
}

func TestMarketSharedReleaseDialogs(t *testing.T) {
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
	var source catalog.Catalog
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	source.Source.ID = fixtureCatalogID
	saveMarketFixture(t, a, source)
	a.Library.Icons = library.NewIcons(a.Store, &marketIconFixture{}, t.TempDir())
	view, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	item := &view.Items[firstIndex]
	p := item.Package
	repo := p.Repository
	checked := time.Now().Add(-time.Minute)
	asset := github.Asset{ID: sampleID2, Name: testWinX64Zip, State: sampleUploaded, Size: sampleBytes20,
		URL: githubBaseURL + marketRepo(p) + pathReleasesDownload + testV2 + pathSlash + testWinX64Zip}
	linux := github.Asset{ID: sampleID3, Name: testSampleLinuxAarch64TarGz, State: sampleUploaded, Size: sampleBytes20,
		URL: githubBaseURL + marketRepo(p) + pathReleasesDownload + testV2 + pathSlash + testSampleLinuxAarch64TarGz}
	r := github.Release{Owner: repo.Owner, Repo: repo.Name, ID: sampleID1, Tag: testV2, Provider: sourceOfficialAPI,
		PublishedAt: checked.Add(-time.Hour), FetchedAt: checked, Assets: []github.Asset{asset, linux}}
	if err := a.GitHub.SaveRepositoryRelease(ctx, repo.NumericID(), r, emptyString, false); err != nil {
		t.Fatal(err)
	}
	requests := emptyCount
	a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, network.ErrBudget
	})
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	v.app, v.ctx = a, ctx
	v.background = func(f func()) { f() }
	v.post = v.background
	d := v.market
	d.view.Set(&view)
	v.page.Set(pageMarket)
	tt.Frame()
	click(t, tt, p.Name)
	tt.Frame()
	hit := d.live[p.ID]
	if requests != emptyCount || hit == nil || hit.tag != r.Tag || !tt.HasExactText(v.tr(keyCached)()) ||
		!tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	click(t, tt, v.tr(catLive)())
	tt.Frame()
	if requests != singleItem || !tt.HasExactText(v.tr(catLimited)()) || !tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())
	tt.Frame()
	if err := a.GitHub.InvalidateReleasePreview(ctx, r.Owner, r.Repo); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyMarketDownload)())
	tt.Frame()
	q := d.quick.Peek()
	if requests != sampleCount2 || q == nil || q.release.Peek() == nil || !q.release.Peek().plan.Cached ||
		!tt.HasExactText(v.tr(catLimited)()) || !tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	// Hold the refresh until the UI has rendered the pending state.
	q.filter.os.Set(catalog.Windows)
	q.filter.arch.Set(catalog.X64)
	tt.Frame()
	before := q.release.Peek()
	label := v.tr(catLive)()
	button, ok := tt.Find(label)
	if !ok || !tt.HasExactText(v.tr(keyReleaseUnverified)()) {
		t.Fatal(tt.Texts())
	}
	var refresh func()
	v.background = func(f func()) { refresh = f }
	tt.SetReduceMotion(false)
	click(t, tt, label)
	tt.Advance(testMilliseconds100 * time.Millisecond)
	tt.Frame()
	busy, ok := tt.AccessNamed(label)
	if !ok || !busy.Busy || !busy.Disabled || refresh == nil || q.release.Peek() != before ||
		!tt.HasExactText(asset.Name) || !tt.HasExactText(r.Tag) {
		t.Fatal(busy, tt.Texts())
	}
	if _, duplicate := tt.AccessNamed(v.tr(catLoading)()); duplicate {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, keyMarketRefreshing)
	tt.Advance(testMilliseconds200 * time.Millisecond)
	tt.Frame()
	if current, found := tt.Find(label); !found || current != button {
		t.Fatal(current, button)
	}
	v.background = v.post
	refresh()
	tt.Frame()
	if idle, found := tt.AccessNamed(label); !found || idle.Busy || idle.Disabled || !tt.HasExactText(asset.Name) {
		t.Fatal(idle, tt.Texts())
	}
	if q.filter.os.Peek() != catalog.Windows || q.filter.arch.Peek() != catalog.X64 || tt.HasExactText(linux.Name) {
		t.Fatal(q.filter.os.Peek(), q.filter.arch.Peek(), tt.Texts())
	}
	tt.SetReduceMotion(true)
	// A permanent move while refreshing the quick dialog also invalidates
	// the detail behind it. Neither may restore the catalog's older files.
	d.quick.Set(nil)
	tt.Frame()
	click(t, tt, p.Name)
	tt.Frame()
	click(t, tt, v.tr(keyMarketDownload)())
	tt.Frame()
	a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return projectResponse(http.StatusMovedPermanently, emptyString), nil
	})
	click(t, tt, v.tr(catLive)())
	tt.Frame()
	if d.live[p.ID] != nil || d.quick.Peek() == nil || d.quick.Peek().release.Peek() != nil {
		t.Fatal(tt.Texts())
	}
	d.quick.Set(nil)
	tt.Frame()
	if !tt.HasText(v.tr(keyMarketBack)()) || tt.HasExactText(asset.Name) || tt.HasExactText(v.tr(keyMarketSnapshot)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())
	click(t, tt, p.Name)
	tt.Frame()
	if !tt.HasText(v.tr(catRepo)()) || tt.HasExactText(v.tr(keyMarketSnapshot)()) || tt.HasExactText(asset.Name) {
		t.Fatal(tt.Texts())
	}
}
