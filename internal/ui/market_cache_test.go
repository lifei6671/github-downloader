package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"runtime"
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

func TestMarketInstallerUsesSelectedRelease(t *testing.T) {
	_, v := projectDefaultFixture(t, languageChinese)
	a, ctx := v.app, v.ctx
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	c.Source.ID = fixtureCatalogID
	p := &c.Packages[firstIndex]
	universal, native := &p.Profiles[firstIndex], &p.Profiles[secondIndex]
	universal.OS, universal.Arch = catalog.Mac, catalog.Universal
	universal.Rules[firstIndex].Extension = sampleDmg
	universal.Rules[firstIndex].Include = []string{string(catalog.Universal)}
	name := boltNativeARM
	if runtime.GOARCH == archAmd64 {
		name, native.Arch = boltNativeX64, catalog.X64
	}
	native.Rules[firstIndex].Include = []string{name}
	sample := &c.Display[firstIndex].Profiles[firstIndex].Assets[firstIndex]
	sample.Name, sample.Format = boltUniversal, sampleDmg
	saveMarketFixture(t, a, c)
	view, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v.market.view.Set(&view)
	item := &view.Items[firstIndex]
	// The catalog only saw Universal. The current release has both installers,
	// and the historical one only has the native installer.
	for _, history := range []bool{false, true} {
		choice := v.market.choice(item)
		r := github.Release{Owner: p.Repository.Owner, Repo: p.Repository.Name, ID: sampleID1, Tag: testV2,
			Provider: sourceOfficialAPI, PublishedAt: time.Now().Add(-time.Hour), FetchedAt: time.Now(),
			Assets: []github.Asset{{ID: sampleID2, Name: boltUniversal}, {ID: sampleID3, Name: name}}}
		if history {
			r.ID, r.Tag, r.Assets = sampleID4, testV1, r.Assets[singleItem:]
			choice.History, choice.HistoryTag = r.ID, r.Tag
		}
		for n := range r.Assets {
			f := &r.Assets[n]
			f.Size, f.State = sampleBytes100, sampleUploaded
			f.URL = githubBaseURL + marketRepo(*p) + pathReleasesDownload + r.Tag + pathSlash + f.Name
		}
		if err := a.GitHub.SaveRepositoryRelease(ctx, p.Repository.NumericID(), r, choice.HistoryTag, false); err != nil {
			t.Fatal(err)
		}
		got, err := v.market.marketRelease(ctx, item, choice, false)
		if err != nil {
			t.Fatal(err)
		}
		first := got.files[firstIndex]
		if runtime.GOOS != systemDarwin {
			if first.recommended {
				t.Fatal(first)
			}
			continue
		}
		if !first.recommended || first.Name != name || len(got.files) != len(r.Assets) ||
			got.plan.Choice.Profile != native.ID || got.plan.Origin.Profile != native.ID || got.plan.Result.ID != native.ID {
			t.Error(r.Tag, got.files, got.plan.Choice.Profile)
			continue
		}
		result, err := a.EnqueueCatalog(ctx, *got.plan, []int64{first.ID}, t.TempDir())
		if err != nil || len(result.Added) != singleItem {
			t.Fatal(result, err)
		}
		var origin app.CatalogOrigin
		if err := json.Unmarshal([]byte(result.Added[firstIndex].CatalogOrigin), &origin); err != nil ||
			origin.Profile != native.ID || origin.Manual || len(origin.Rules) != singleItem || origin.Rules[firstIndex] != native.Rules[firstIndex].ID {
			t.Fatal(origin, err)
		}
	}
}

func TestMarketTrackedReleaseUsesProfileTargets(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	a, ctx := v.app, v.ctx
	a.Library.Icons = library.NewIcons(a.Store, &marketIconFixture{}, t.TempDir())
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	p := c.Packages[firstIndex]
	rule := &p.Profiles[firstIndex].Rules[firstIndex]
	rule.Extension, rule.Include = sampleExe, nil
	display := c.Display[firstIndex]
	display.Profiles[firstIndex].Assets[firstIndex].Name = testArke0123SetupExe
	view := &app.CatalogView{Source: c.Source, Items: []app.CatalogItem{{Package: p, Display: display}}}
	v.market.view.Set(view)
	v.page.Set(pageMarket)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseWindows)())
	click(t, tt, v.tr(keyReleaseAmd64)())
	if !tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}

	repo := p.Repository
	id := repo.NumericID()
	if _, err := a.Store.AddRepository(ctx, marketRepo(p), id, uncategorizedID, github.Repository{ID: id, FullName: marketRepo(p)}); err != nil {
		t.Fatal(err)
	}
	r := github.Release{Owner: repo.Owner, Repo: repo.Name, ID: sampleID1, Tag: testV2, Provider: sourceOfficialAPI,
		PublishedAt: time.Now().Add(-time.Hour), FetchedAt: time.Now(), Assets: []github.Asset{
			{ID: sampleID2, Name: testArke0123SetupExe}, {ID: sampleID3, Name: testLinuxArm64},
		}}
	for n := range r.Assets {
		r.Assets[n].URL = githubBaseURL + marketRepo(p) + pathReleasesDownload + r.Tag + pathSlash + r.Assets[n].Name
	}
	publish := func(release github.Release) {
		t.Helper()
		if err := a.GitHub.SaveRepositoryRelease(ctx, id, release, emptyString, false); err != nil {
			t.Fatal(err)
		}
		// Stop the observer once it publishes the cached official release.
		run, cancel := context.WithTimeout(ctx, testSeconds5*time.Second)
		defer cancel()
		v.ctx = run
		v.post = func(fn func()) {
			fn()
			if cards := v.cards.Peek(); len(cards) != emptyCount && cards[firstIndex].Latest.Tag == release.Tag {
				cancel()
			}
		}
		a.Library.Notify()
		v.observeLibrary()
		v.ctx, v.post = ctx, v.background
		tt.Frame()
		if !tt.HasExactText(p.Name) || !tt.HasExactText(release.Tag) {
			t.Fatal(tt.Texts())
		}
	}
	withoutFiles := r
	withoutFiles.ID, withoutFiles.Tag, withoutFiles.Assets = sampleID4, testV1, nil
	withoutFiles.FetchedAt = r.FetchedAt.Add(-time.Minute)
	publish(withoutFiles)
	click(t, tt, v.tr(keyReleaseArm64)())
	if tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseAmd64)())
	publish(r)
	click(t, tt, v.tr(keyReleaseArm64)())
	if tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseLinux)())
	if !tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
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
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if requests == emptyCount && req.URL.Path != fixtureRoot {
			t.Error(req.URL.Path)
		}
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
	click(t, tt, v.tr(keyReleaseAssets)())
	hit := d.live[p.ID]
	// The README checks its parent. The cached release must not trigger a second request.
	if requests != singleItem || hit == nil || hit.tag != r.Tag || !tt.HasExactText(v.tr(keyCached)()) ||
		!tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	click(t, tt, v.tr(catLive)())
	tt.Frame()
	if requests != sampleCount2 || !tt.HasExactText(v.tr(catLimited)()) || !tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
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
	if requests != sampleCount3 || q == nil || q.release.Peek() == nil || !q.release.Peek().plan.Cached ||
		!tt.HasExactText(v.tr(catLimited)()) || !tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	q.filter.os.Set(catalog.Android)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMarketNoFilter)()) || tt.HasExactText(v.tr(keyMarketNoFiles)()) {
		t.Fatal(tt.Texts())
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
