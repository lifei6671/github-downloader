package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	fixtureSourceID    = 1500376503
	fixtureOwnerID     = 3665700
	fixtureCatalogID   = "96893f84-8b64-4537-aec9-70cef06f4ec2"
	otherMarketRepo    = "123457"
	otherMarketPackage = "github:" + otherMarketRepo
	otherMarketAsset   = "345679"
)

const (
	fixtureRepo          = `{"id":123456,"private":false,"full_name":"example-owner/example-app"}`
	fixtureLivePublished = "2026-12-16T09:15:00Z"
	fixtureLiveRelease   = `{"id":234568,"tag_name":"v1.2.4","published_at":"` + fixtureLivePublished + `"}`
	fixtureLiveFiles     = `[{"id":345679,"name":"windows-x64.zip","size":1,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.4/windows-x64.zip"}]`
	fixtureBinary        = "windows-x64.zip"
	fixtureRoot          = "/repos/example-owner/example-app"
	fixtureHistory       = fixtureRoot + "/releases"
	fixtureLatest        = fixtureHistory + "/latest"
	fixtureLiveAssets    = fixtureHistory + "/234568/assets"
)

func TestMarketMissingReleaseGuidance(t *testing.T) {
	for _, language := range []string{languageChinese, languageEnglish} {
		t.Run(language, func(t *testing.T) {
			tt, v := projectDefaultFixture(t, language)
			tt.Resize(testDIP820, testDIP600)
			a := v.app
			a.Library.Icons = library.NewIcons(a.Store, &marketIconFixture{}, t.TempDir())
			raw, err := os.ReadFile(catalogSample)
			if err != nil {
				t.Fatal(err)
			}
			var source catalog.Catalog
			if err := json.Unmarshal(raw, &source); err != nil {
				t.Fatal(err)
			}
			source.Source.ID = fixtureCatalogID
			row := &source.Display[firstIndex]
			row.Status, row.Release, row.Profiles = catalog.NoRelease, nil, []catalog.Result{}
			saveMarketFixture(t, a, source)
			view, err := a.CatalogView(v.ctx)
			if err != nil {
				t.Fatal(err)
			}
			name := view.Items[firstIndex].Package.Name
			v.market.view.Set(&view)
			v.page.Set(pageMarket)
			tt.Frame()
			queries := emptyCount
			available := false
			api := releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case fixtureRoot:
					return projectResponse(http.StatusOK, fixtureRepo), nil
				case fixtureLatest:
					queries++
					if !available {
						return projectResponse(http.StatusNotFound, emptyString), nil
					}
					return projectResponse(http.StatusOK, fixtureLiveRelease), nil
				case fixtureLiveAssets:
					return projectResponse(http.StatusOK, fixtureLiveFiles), nil
				default:
					t.Fatal(req.URL.Path)
					return nil, github.ErrSubscriptionPage
				}
			})
			a.GitHub.HTTP = api
			missing := fmt.Sprintf(v.tr(keyMarketNoStable)(), name)
			var pending []func()
			v.background = func(f func()) { pending = append(pending, f) }
			click(t, tt, name)
			tt.Frame()
			if pending == nil || !v.market.busy.Peek() || tt.HasExactText(missing) || tt.HasExactText(v.tr(catNoFiles)()) {
				t.Fatal(tt.Texts())
			}
			v.background = v.post
			for _, job := range pending {
				job()
			}
			tt.Frame()
			if queries != singleItem || !tt.HasExactText(missing) || !tt.HasExactText(v.tr(catLive)()) {
				t.Fatal(queries, tt.Texts())
			}
			click(t, tt, v.tr(keyMarketBack)())
			tt.Frame()
			click(t, tt, v.tr(keyMarketDownload)())
			tt.Frame()
			if queries != singleItem || !tt.HasExactText(missing) || !tt.HasExactText(v.tr(keyAssetRetry)()) {
				t.Fatal(queries, tt.Texts())
			}
			for _, tc := range []struct {
				err error
				key string
			}{
				{network.ErrBudget, catLimited},
				{context.DeadlineExceeded, keyTimeout},
				{errors.Join(context.DeadlineExceeded, network.TLSTimeout), string(network.TLSTimeout)},
			} {
				a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
					return nil, tc.err
				})
				click(t, tt, v.tr(keyAssetRetry)())
				tt.Frame()
				if !tt.HasExactText(v.tr(tc.key)()) || tt.HasExactText(missing) {
					t.Fatal(tt.Texts())
				}
			}
			// After invalidation the quick dialog looks up files without a click on Retry.
			v.market.quick.Set(nil)
			tt.Frame()
			repo := view.Items[firstIndex].Package.Repository
			if err := a.GitHub.InvalidateReleasePreview(v.ctx, repo.Owner, repo.Name); err != nil {
				t.Fatal(err)
			}
			a.GitHub.HTTP, available = api, true
			click(t, tt, v.tr(keyMarketDownload)())
			tt.Frame()
			if queries != sampleCount2 || !tt.HasExactText(fixtureBinary) || tt.HasExactText(missing) {
				t.Fatal(queries, tt.Texts())
			}
			tt.Advance(testMilliseconds200 * time.Millisecond)
			menuPreview(t, tt, keyMarketDownload+language)
			v.market.quick.Set(nil)
			tt.Frame()
			click(t, tt, name)
			tt.Frame()
			click(t, tt, v.tr(keyReleaseAssets)())
			if queries != sampleCount2 || !tt.HasExactText(fixtureBinary) || tt.HasExactText(missing) || tt.HasExactText(v.tr(catDifference)()) {
				t.Fatal(queries, tt.Texts())
			}
		})
	}
}

func TestMarketReleasePolicyGuidance(t *testing.T) {
	var item app.CatalogItem
	for _, tc := range []struct {
		policy  catalog.Policy
		history int64
		want    string
	}{
		{catalog.Policy{Mode: catalog.Latest, Channel: catalog.Stable}, unsetID, keyMarketNoStable},
		{catalog.Policy{Mode: catalog.Latest, Channel: catalog.Mixed}, unsetID, keyMarketNoPublic},
		{catalog.Policy{Mode: catalog.Pinned}, unsetID, keyMarketNoPinned},
		{catalog.Policy{Mode: catalog.Latest, Channel: catalog.Stable}, sampleID1, keyMarketNoHistory},
	} {
		item.Package.Policy = tc.policy
		if got := missingVersionKey(&item, app.CatalogChoice{History: tc.history}); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}

func saveMarketFixture(t *testing.T, a *app.App, c catalog.Catalog) {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	b := store.CatalogSource{RepoID: fixtureSourceID, OwnerID: fixtureOwnerID, Name: github.ProjectCatalog, UUID: c.ID, Revision: c.Revision, Schema: c.Schema, Match: c.Match, Snapshot: raw, Hash: catalog.Digest(raw)}
	var rows []store.CatalogPackage
	for n, p := range c.Packages {
		r := c.Display[n]
		definition, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		display, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, store.CatalogPackage{ID: p.ID, Definition: definition, Display: display, Hash: p.Hash(), DisplayHash: r.Hash()})
	}
	if err = a.Store.ReplaceCatalog(t.Context(), b, rows); err != nil {
		t.Fatal(err)
	}
}

func TestMarketRepeatFlight(t *testing.T) {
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
	other, display := c.Packages[firstIndex], c.Display[firstIndex]
	other.ID, display.ID = otherMarketPackage, otherMarketPackage
	other.Repository.ID, other.Repository.Name, other.Name = otherMarketRepo, testNeovim, testNeovim
	c.Packages = append(c.Packages, other)
	c.Display = append(c.Display, display)
	saveMarketFixture(t, a, c)
	view, err := a.MarketView(ctx, app.MarketCached)
	if err != nil {
		t.Fatal(err)
	}
	tt, v := shellWithTheme(t, false)
	tt.Resize(testDIP1440, testDIP900)
	tt.SetReduceMotion(false)
	v.app, v.ctx = a, ctx
	v.background = func(f func()) { f() }
	v.post = v.background
	d := v.market
	d.view.Set(&view)
	v.page.Set(pageMarket)
	tt.Frame()
	reload := func() {
		t.Helper()
		cards, err := a.Library.Cards(ctx, v.prefs.Peek().Library)
		if err != nil {
			t.Fatal(err)
		}
		v.cards.Set(cards)
		tt.Frame()
	}
	save := func(item *app.CatalogItem) {
		t.Helper()
		p := item.Package
		key := -p.Repository.NumericID()
		panel := d.anchors[key]
		before := panel.Bounds()
		click(t, tt, v.tr(keyMarketSave)())
		reload()
		menuPreview(t, tt, keyMarketSave)
		if card := d.owned(item); card == nil || d.anchors[card.ID] != panel || d.anchors[key] != panel || panel.Bounds() != before {
			t.Fatal(p.Name, before, d.anchors[key].Bounds())
		}
		tt.Advance(testMilliseconds100 * time.Millisecond)
		menuPreview(t, tt, keyMarketSaved)
		if f := d.flight.Peek(); f == nil || f.card.RepositoryID != p.Repository.NumericID() || f.box.Empty() || f.box.H >= before.H || tt.HasExactText(v.tr(keyLibraryChecking)()) {
			t.Fatal(p.Name, tt.Texts(), f)
		}
		start, ok := tt.Find(marketRepo(p))
		tt.Advance(testMilliseconds100 * time.Millisecond)
		moving, visible := tt.Find(marketRepo(p))
		if !ok || !visible || moving.W >= start.W || moving.Center().Y >= start.Center().Y {
			t.Fatal(p.Name, start, moving)
		}
		if item == &view.Items[secondIndex] {
			prefs := v.prefs.Peek()
			prefs.CompactMarket = true
			v.prefs.Set(prefs)
			tt.Advance(testMilliseconds16 * time.Millisecond)
			if d.flight.Peek() != nil {
				t.Fatal(p.Name, moving)
			}
			prefs.CompactMarket = false
			v.prefs.Set(prefs)
			tt.Frame()
		}
		tt.Advance(flightDuration)
		if d.flight.Peek() != nil {
			t.Fatal(p.Name)
		}
	}
	first := &view.Items[firstIndex]
	save(first)
	save(&view.Items[secondIndex])
	entry := d.owned(first).ID
	click(t, tt, v.tr(keyMarketUnsave)())
	reload()
	if _, ok := d.anchors[entry]; ok {
		t.Fatal(entry)
	}
	save(first)

	// A late completion must not animate from the previous grid.
	click(t, tt, v.tr(keyMarketUnsave)())
	reload()
	var pending func()
	background := v.background
	v.background = func(fn func()) { pending = fn }
	d.addMarket(first)
	v.background = background
	prefs := v.prefs.Peek()
	prefs.CompactMarket = true
	v.prefs.Set(prefs)
	tt.Frame()
	if pending == nil {
		t.Fatal(first.Package.Name)
	}
	pending()
	tt.Frame()
	if d.flight.Peek() != nil {
		t.Fatal(d.flight.Peek())
	}
	reload()

	// The card, sidebar counts and category filter must agree after re-adding.
	list, err := a.Library.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v.categories.list.Set(list)
	v.page.Set(pageLibrary)
	tt.Frame()
	name := d.marketCategory(first.Package)
	index := slices.IndexFunc(list, func(c store.Category) bool { return c.Name == name })
	if index < firstIndex {
		t.Fatal(name)
	}
	category := list[index].ID
	if v.categories.count(category) != len(view.Items) || v.categories.count(uncategorizedID) != emptyCount {
		t.Fatal(name, v.categories.counts())
	}
	v.categories.active.Set(category)
	tt.Frame()
	if len(v.categories.filtered()) != len(view.Items) || !tt.HasExactText(marketRepo(first.Package)) {
		t.Fatal(name, tt.Texts())
	}
}

type marketIconFixture struct {
	paths []string
}

func (f *marketIconFixture) DoIcon(r *http.Request) (*http.Response, error) {
	f.paths = append(f.paths, r.URL.Path)
	return nil, github.ErrCatalog
}

func TestMarketVisibleArt(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	f := &marketIconFixture{}
	v.app.Library.Icons = library.NewIcons(db, f, t.TempDir())
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var source catalog.Catalog
	if err = json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	p := source.Packages[firstIndex]
	thumb, err := library.Thumbnail(brandPNG)
	if err != nil {
		t.Fatal(err)
	}
	art := catalog.ProjectIcon{Repository: p.Repository, Data: base64.StdEncoding.EncodeToString(thumb)}
	v.market.view.Set(&app.CatalogView{Source: source.Source, Icons: map[int64]catalog.ProjectIcon{p.Repository.NumericID(): art}, Items: []app.CatalogItem{{Package: p, Display: source.Display[firstIndex]}}})
	tt.Frame()
	key := -p.Repository.NumericID()
	if v.artUsers[key] != nil {
		t.Fatal(pageLibrary)
	}
	v.page.Set(pageMarket)
	tt.Frame()
	run()
	if len(f.paths) != emptyCount {
		t.Fatal(f.paths)
	}
	if lease := v.artUsers[key]; lease == nil || lease.image.Peek() == nil {
		t.Fatal(p.Name)
	}
	before := v.artUsers[key].image.Peek()
	// A directory refresh may change the binding without changing this icon.
	d := v.market
	panel := d.anchors[key]
	d.busy.Set(true)
	tt.Frame()
	next := *d.view.Peek()
	next.Binding.Commit = testB
	next.Items = slices.Clone(next.Items)
	d.busy.Set(false)
	d.update(&next)
	tt.Frame()
	if d.anchors[key] != panel || !panel.Valid() || v.artUsers[key] == nil || v.artUsers[key].image.Peek() != before {
		t.Fatal(p.Name, keyMarketRefreshed)
	}
	cards := sampleCards(singleItem)
	card := &cards[firstIndex]
	card.RepositoryID, card.Repo = p.Repository.NumericID(), marketRepo(p)
	v.cards.Set(cards)
	tt.Frame()
	// The local icon lookup has not run yet. Keep the visible thumbnail.
	if lease := v.artUsers[card.ID]; lease == nil || lease.image.Peek() != before {
		t.Fatal(p.Name, keyMarketSave)
	}
	run()
	v.cards.Set(nil)
	tt.Frame()
	run()
	click(t, tt, p.Name)
	if v.market.item.Peek() == nil || v.artUsers[key] == nil || len(f.paths) != emptyCount {
		t.Fatal(p.Name)
	}
	v.page.Set(pageSettings)
	tt.Frame()
	if v.artUsers[key] != nil {
		t.Fatal(pageSettings)
	}
}

func TestMarketSharedRepository(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	f := &marketIconFixture{}
	v.app.Library.Icons = library.NewIcons(db, f, t.TempDir())
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var source catalog.Catalog
	if err = json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	p := source.Packages[firstIndex]
	id := p.Repository.NumericID()
	card := library.Card{Entry: store.Entry{ID: sampleID1, RepositoryID: id, Repo: marketRepo(p)}}
	stars := int64(sampleID123)
	item := app.CatalogItem{Package: p, Display: source.Display[firstIndex], Market: catalog.MarketApp{Stars: &stars, Language: testGo}}
	thumb, err := library.Thumbnail(brandPNG)
	if err != nil {
		t.Fatal(err)
	}
	icon := catalog.ProjectIcon{Repository: p.Repository, Data: base64.StdEncoding.EncodeToString(thumb)}
	v.cards.Set([]library.Card{card})
	v.market.view.Set(&app.CatalogView{Source: source.Source, Items: []app.CatalogItem{item}, Icons: map[int64]catalog.ProjectIcon{id: icon}})
	tt.Frame()
	run()
	if lease := v.artUsers[card.ID]; lease == nil || lease.image.Peek() == nil || !tt.HasExactText(testGo) || !tt.HasExactText(starCount(&stars)) {
		t.Fatal(tt.Texts())
	}
	if _, err = v.app.Library.Icons.SetLocal(t.Context(), card.ID, card.Repo, brandPNG); err != nil {
		t.Fatal(err)
	}
	card.Metadata = github.Repository{ID: id, Language: testGo, Stars: &stars}
	v.cards.Set([]library.Card{card})
	// An older source has neither an icon pack nor repository statistics.
	item.Market = catalog.MarketApp{}
	v.market.view.Set(&app.CatalogView{Source: source.Source, Items: []app.CatalogItem{item}})
	v.page.Set(pageMarket)
	tt.Frame()
	run()
	v.cards.Set(nil)
	tt.Frame()
	run()
	if lease := v.artUsers[-id]; lease == nil || lease.image.Peek() == nil || !tt.HasExactText(testGo) || !tt.HasExactText(starCount(&stars)) || !tt.HasExactText(v.tr(keyMarketSave)()) || len(f.paths) != emptyCount {
		t.Fatal(tt.Texts(), f.paths)
	}
}

const (
	catalogSample     = "../catalog/testdata/catalog.json"
	catalogCopies     = 300
	catalogRow        = "%s-%d"
	catalogRevision   = 1
	catalogSmall      = "catalog-small"
	catalogFull       = "catalog-full"
	catalogDetail     = "catalog-detail"
	catalogChoice     = "catalog-choice"
	removedMatchesZh  = "已识别附件 ("
	removedAllFilesZh = "全部附件 ("
	removedMatchesEn  = "Matched ("
	removedAllFilesEn = "All files ("
	removedRulesZh    = "规则匹配与诊断信息"
	removedRulesEn    = "Matching rules and diagnostics"
)

func TestMarketNavigationAndSettings(t *testing.T) {
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	click(t, tt, v.tr(pageMarket)())
	if v.page.Peek() != pageMarket {
		t.Fatal(v.page.Peek())
	}
	click(t, tt, v.tr(pageSettings)())
	if tt.HasExactText(v.tr(keyRecommendations)()) {
		t.Fatal(keyAppearance)
	}
	click(t, tt, v.tr(keyDownloadPrefs)())
	if !tt.HasExactText(v.tr(keyRecommendationsHint)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, keyDownloadPrefs)
	click(t, tt, v.tr(keyRecommendations)())
	if v.prefs.Peek().Recommendations || tt.HasExactText(v.tr(pageMarket)()) {
		t.Fatal(tt.Texts())
	}
	if err := tt.Focus(v.tr(pageLibrary)()); err != nil {
		t.Fatal(err)
	}
	tt.Key(noModifiers, ui.KeyRight)
	if !tt.Focused(v.tr(pageRelease)()) {
		t.Fatal(msgArrowShouldMoveFocusWithoutCommitting)
	}
	p := v.prefs.Peek()
	p.RestoreWorkspace = true
	p.Workspace.Page = pageMarket
	if restoreWorkspace(p, nil).Page != pageLibrary {
		t.Fatal(p.Workspace)
	}
	click(t, tt, v.tr(keyAppearance)())
	if tt.HasExactText(v.tr(catTitle)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyDownloadPrefs)())
	click(t, tt, v.tr(keyRecommendations)())
	if !v.prefs.Peek().Recommendations || !tt.HasExactText(v.tr(pageMarket)()) {
		t.Fatal(tt.Texts())
	}
	p.Recommendations = true
	if restoreWorkspace(p, nil).Page != pageMarket {
		t.Fatal(p.Workspace)
	}
}

func TestMarketMetadata(t *testing.T) {
	var zero int64
	for _, meta := range []github.Repository{
		{}, {Language: testGo}, {Stars: &zero}, {Stars: &zero, Language: testGo},
	} {
		v := &desktopShell{language: ui.NewSignal(languageChinese)}
		tt := ui.NewTester(func() {
			v.newCatalogUI().marketMetadata(&app.CatalogItem{}, library.Card{Metadata: meta})
		}, testDIP300, testDIP48)
		tt.Frame()
		if !tt.HasExactText(v.tr(keyUncategorized)()) || tt.HasExactText(emDash) ||
			tt.HasExactText(starCount(&zero)) != (meta.Stars != nil) ||
			tt.HasExactText(testGo) != (meta.Language != emptyString) {
			t.Error(tt.Texts())
		}
		tt.Close()
	}
}

func TestMarketCards(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
			tt.SetScale(testRatio1p5)
		}
		d := v.market
		p := c.Packages[firstIndex]
		d.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{{Package: p, Display: c.Display[firstIndex]}}})
		v.page.Set(pageMarket)
		tt.Frame()
		if !tt.HasExactText(v.tr(keyMarketSave)()) || !tt.HasText(p.Name) || len(v.cards.Peek()) != emptyCount {
			t.Fatal(tt.Texts())
		}
		if tt.HasExactText(v.tr(keyMarketBatch)()) || !tt.HasExactText(v.tr(keyReleaseArch)()) || !tt.HasExactText(v.tr(keyReleasePlatform)()) {
			t.Fatal(tt.Texts())
		}
		checkMarketActions(t, tt, v, &d.view.Peek().Items[firstIndex])
		checkMarketCardClicks(t, tt, v, p)
		click(t, tt, v.tr(keyReleaseWindows)())
		click(t, tt, v.tr(keyReleaseArm64)())
		if !tt.HasText(v.tr(catNone)()) || tt.HasText(p.Name) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyReleaseAmd64)())
		if !tt.HasText(p.Name) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, p.Name)
		if d.item.Peek() == nil || !tt.HasText(v.tr(keyMarketSnapshot)()) || !tt.HasExactText(v.tr(keyDetailVersion)()) || tt.HasExactText(v.tr(subTab)()) {
			t.Fatal(tt.Texts())
		}
		if len(c.Display[firstIndex].Profiles) > emptyCount {
			file := c.Display[firstIndex].Profiles[firstIndex].Assets[firstIndex]
			if !dark {
				// The sample has only a Windows x64 build. Other devices
				// can browse it without receiving an installer recommendation.
				native := runtime.GOOS == systemWindows && runtime.GOARCH == archAmd64
				if tt.HasExactText(file.Name) != native || tt.HasExactText(fmt.Sprintf(v.tr(keyMarketBulk)(), singleItem)) {
					t.Fatal(tt.Texts())
				}
				click(t, tt, fmt.Sprintf(v.tr(keyDetailFiles)(), singleItem))
				if !tt.HasExactText(file.Name) {
					t.Fatal(tt.Texts())
				}
			}
		}
		click(t, tt, v.tr(keyMarketBack)())
		if d.item.Peek() != nil || !tt.HasExactText(v.tr(keyMarketDownload)()) || tt.HasExactText(v.tr(keySeeVersions)()) {
			t.Fatal(tt.Texts())
		}
		addBounds, foundAdd := tt.Find(v.tr(keyMarketSave)())
		cards := sampleCards(singleItem)
		cards[firstIndex].RepositoryID = p.Repository.NumericID()
		v.cards.Set(cards)
		tt.Frame()
		if !tt.HasExactText(v.tr(keyMarketUnsave)()) || tt.HasExactText(v.tr(keyMarketSave)()) {
			t.Fatal(tt.Texts())
		}
		if savedBounds, ok := tt.Find(v.tr(keyMarketUnsave)()); !foundAdd || !ok || savedBounds != addBounds {
			t.Fatal(addBounds, savedBounds)
		}
		menuPreview(t, tt, keyMarketSaved+hyphen+v.language.Peek())
		title, ok := tt.Find(p.Name)
		if !ok {
			t.Fatal(p.Name)
		}
		tt.RightClickAt(title.Center())
		tt.Frame()
		if !tt.HasText(v.tr(keyPinApp)()) || !tt.HasText(v.tr(keyMoveToCategory)()) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyCopyName)())
		if tt.Clipboard() != p.Name {
			t.Fatal(tt.Clipboard(), p.Name)
		}
		tt.Frame()

		// A later poll must not change the displayed publication time.
		published, err := time.Parse(time.RFC3339, c.Display[firstIndex].Release.Published)
		if err != nil {
			t.Fatal(err)
		}
		item := d.view.Peek().Items[firstIndex]
		item.Market.Checked = c.Updated
		release := *item.Display.Release
		if dark {
			item.Package.Policy = catalog.Policy{Mode: catalog.Latest, Channel: catalog.Mixed}
			release.Prerelease = true
		} else {
			item.Package.Policy = catalog.Policy{Mode: catalog.Pinned, ID: release.ID, Tag: release.Tag}
		}
		item.Display.Release = &release
		d.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
		tt.Frame()
		if !tt.HasExactText(release.Tag) || !tt.HasExactText(v.tr(keyMarketPublishedTime)()) || !tt.HasExactText(published.Local().Format(monthTimeLayout)) {
			t.Fatal(tt.Texts())
		}
		item.Display.Release = nil
		d.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
		tt.Frame()
		if tt.HasExactText(v.tr(keyMarketPublishedTime)()) || tt.HasExactText(published.Local().Format(monthTimeLayout)) {
			t.Fatal(tt.Texts())
		}
	}
}

const (
	testGenericTarget   = "all-platforms"
	testYQMacX64        = "yq_darwin_amd64.tar.gz"
	testYQMacARM        = "yq_darwin_arm64.tar.gz"
	testYQFreeBSD       = "yq_freebsd_386.tar.gz"
	testYQNetBSD        = "yq_netbsd_arm"
	testYQOpenBSD       = "yq_openbsd_amd64"
	testYQLoong         = "yq_linux_loong64.tar.gz"
	testTargetSignature = "app-android-arm64.apk.sig"
	testTargetChecksum  = "app-ios-arm64.ipa.sha256"
	testTargetPortable  = "ShareX-portable-x64.zip"
	testTargetARM64     = "ARM64"
	marketX64           = "x64"
	marketX86           = "x86"
	testTargetLoong     = "loong64"
	testRustDeskDeb     = "rustdesk-1.5.5-aarch64.deb"
	testRustDeskRPM     = "rustdesk-1.5.5-0.x86_64-suse.rpm"
	testRustDeskPacman  = "rustdesk-1.5.5-0-x86_64.pkg.tar.zst"
	testRustDeskImage   = "rustdesk-1.5.5-aarch64.AppImage"
	testRustDeskFlatpak = "rustdesk-1.5.5-x86_64.flatpak"
	testRustDeskApk     = "rustdesk-1.5.5-aarch64-signed.apk"
	testRustDeskUpdate  = "rustdesk-update.json"
	testAppImageSync    = "nvim-linux-x86_64.appimage.zsync"
	testMacDebug        = "OBS-Studio-33.0.3-macOS-Apple-dSYMs.tar.xz"
	testDeltaRepo       = "delta"
	testDeltaBuild      = "delta-0.25.0-x86_64-unknown-linux-gnu.tar.gz"
	testDeltaPatch      = "delta-update-delta-linux-amd64.zip"
	testTermuxDebug     = "termux-app_v0.119.0-beta.3+apt-android-7-github-debug_arm64-v8a.apk"
	testAndroidEABI     = "zoxide-0.11.0-armv7-linux-androideabi.tar.gz"
	testIllumos         = "syncthing-illumos-amd64-v2.2.1-rc.1.tar.gz"
	testWasm            = "nvim-wasm-emscripten.zip"
	testWasmArch        = "wasm"
	testARMv7Arch       = "armv7"
	testRiscvGC         = "starship-riscv64gc-unknown-linux-musl.tar.gz"
	testWindowsPDBs     = "OBS-Studio-33.0.3-Windows-arm64-PDBs.zip"
	testLinuxDigest     = "KeePassXC-2.8.0-1-x86_64.AppImage.DIGEST"
	testLinuxSymbols    = "OBS-Studio-33.0.3-Ubuntu-26.04-x86_64-dbsym.ddeb"
)

func TestMarketSnapshotMatchesBeyondSamples(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	profile := &item.Package.Profiles[firstIndex]
	profile.Rules[firstIndex].Include = nil
	item.Market.Release = item.Display.Release
	result := &item.Display.Profiles[firstIndex]
	result.Count, result.Assets = sampleCount4, nil
	for n := range result.Count {
		a := catalog.Asset{ID: fmt.Sprint(n + singleItem), Name: fmt.Sprintf(testArchiveZip, n)}
		item.Market.Assets = append(item.Market.Assets, a)
		if n < sampleCount3 {
			result.Assets = append(result.Assets, catalog.Sample{ID: a.ID, Name: a.Name})
		}
	}
	item.Market.Assets = append(item.Market.Assets, catalog.Asset{ID: fmt.Sprint(sampleID5), Name: testSampleWinX64DebugZip})
	view := &app.CatalogView{Items: []app.CatalogItem{item}}
	d := catalogUI{snapshots: prepareMarketSnapshots(t.Context(), view)}
	current := &view.Items[firstIndex]
	r := d.snapshots[current]
	if r == nil || d.releaseFor(current) != r {
		t.Fatal(d.snapshots)
	}
	if len(r.files) != len(item.Market.Assets) {
		t.Fatal(r.files)
	}
	for _, f := range r.files {
		if f.Name == testSampleWinX64DebugZip {
			if f.matched || f.recognized() {
				t.Fatal(f)
			}
			continue
		}
		if !f.recognized() || !f.matched || f.recommended || f.platform != profile.OS || f.arch != profile.Arch {
			t.Fatal(f)
		}
	}
	locked := item.Market.Assets[:result.Count]
	item.Market.Assets = nil
	older := &app.CatalogView{Items: []app.CatalogItem{item}}
	d.snapshots = prepareMarketSnapshots(t.Context(), older)
	if files := d.releaseFor(&older.Items[firstIndex]).files; len(files) != len(result.Assets) || !files[firstIndex].matched {
		t.Fatal(files)
	}
	item.Package.Policy = catalog.Policy{Mode: catalog.Pinned, ID: item.Display.Release.ID, Tag: item.Display.Release.Tag, Locked: locked}
	pinned := &app.CatalogView{Items: []app.CatalogItem{item}}
	d.snapshots = prepareMarketSnapshots(t.Context(), pinned)
	r = d.snapshots[&pinned.Items[firstIndex]]
	if r == nil || len(r.files) != len(locked) || !r.files[len(result.Assets)].matched {
		t.Fatal(r)
	}
	item.Display.Release = nil
	item.Display.Profiles = nil
	if files := snapshotRelease(&item).files; len(files) != emptyCount {
		t.Fatal(files)
	}
}

func TestMarketAttachmentTargets(t *testing.T) {
	var item app.CatalogItem
	profile := catalog.Profile{ID: testGenericTarget, OS: catalog.AnyOS, Arch: catalog.AnyArch}
	item.Package.Profiles = []catalog.Profile{profile}
	samples := []catalog.Sample{
		{ID: fmt.Sprint(sampleID1), Name: testYQMacX64},
		{ID: fmt.Sprint(sampleID2), Name: testYQMacARM},
		{ID: fmt.Sprint(sampleID3), Name: testYQFreeBSD},
	}
	item.Display.Profiles = []catalog.Result{{ID: profile.ID, Status: catalog.Matched, Count: len(samples), Assets: samples}}
	item.Market.Assets = []catalog.Asset{
		{ID: samples[firstIndex].ID, Name: testYQMacX64},
		{ID: fmt.Sprint(sampleID4), Name: testWinX64Zip},
		{ID: fmt.Sprint(sampleID5), Name: testYQNetBSD},
		{ID: fmt.Sprint(sampleID6), Name: testYQOpenBSD},
		{ID: fmt.Sprint(sampleID7), Name: testYQLoong},
		{ID: fmt.Sprint(sampleID8), Name: testTargetChecksum},
		{ID: fmt.Sprint(sampleID9), Name: testTargetSignature},
	}
	r := snapshotRelease(&item)
	want := []string{catalogWindows, catalogMac, catalogLinux, catalogFreeBSD, catalogNetBSD, catalogOpenBSD}
	if got := marketPlatforms(r.files); !slices.Equal(got, want) || len(r.files) != len(samples)+len(item.Market.Assets)-singleItem {
		t.Fatal(got, r.files)
	}
	titles := []string{catalogMac + singleSpace + marketX64, catalogMac + singleSpace + testTargetARM64, catalogFreeBSD + singleSpace + marketX86}
	for n, title := range titles {
		if !r.files[n].matched || r.files[n].label(languageEnglish) != title {
			t.Fatal(r.files[n], title)
		}
	}
	for _, f := range r.files {
		if marketTabMatch(f.platform, f.arch, keyReleaseDarwin, keyReleaseArm64) != (f.Name == testYQMacARM) {
			t.Fatal(f)
		}
		if f.Name == testYQLoong && f.label(languageEnglish) != catalogLinux+singleSpace+testTargetLoong {
			t.Fatal(f.label(languageEnglish))
		}
	}
}

func TestMarketTargetProfileFallback(t *testing.T) {
	var item app.CatalogItem
	profile := catalog.Profile{ID: testGenericTarget, OS: catalog.Windows, Arch: catalog.ARM64}
	item.Package.Profiles = []catalog.Profile{profile}
	for name, title := range map[string]string{
		testTargetPortable:  catalogWindows + singleSpace + marketX64,
		testYQMacX64:        catalogMac + singleSpace + marketX64,
		testTargetSignature: emptyString,
		testTargetChecksum:  emptyString,
	} {
		item.Display.Profiles = []catalog.Result{{ID: profile.ID, Status: catalog.Matched, Count: singleItem, Assets: []catalog.Sample{{ID: fmt.Sprint(sampleID1), Name: name}}}}
		r := snapshotRelease(&item)
		if got := r.files[firstIndex].label(languageEnglish); got != title {
			t.Fatal(name, got, title)
		}
		if title == emptyString && !slices.Equal(marketPlatforms(r.files), []string{emDash}) {
			t.Fatal(name, marketPlatforms(r.files))
		}
	}
}

func TestMarketRecognizedTargets(t *testing.T) {
	for _, tc := range []struct {
		name string
		os   catalog.Platform
		arch catalog.Architecture
	}{
		{testRustDeskDeb, catalog.Linux, catalog.ARM64},
		{testRustDeskRPM, catalog.Linux, catalog.X64},
		{testRustDeskPacman, catalog.Linux, catalog.X64},
		{testRustDeskImage, catalog.Linux, catalog.ARM64},
		{testRustDeskFlatpak, catalog.Linux, catalog.X64},
		{testRustDeskApk, catalog.Android, catalog.ARM64},
		{testTermuxDebug, catalog.Android, catalog.ARM64},
		{testAndroidEABI, catalog.Android, testARMv7Arch},
		{testIllumos, marketIllumos, catalog.X64},
		{testWasm, marketEmscripten, testWasmArch},
		{testRiscvGC, catalog.Linux, catalog.RISCV},
	} {
		f := newMarketFile(github.Asset{Name: tc.name}, emptyString, emptyString)
		if !f.recognized() || f.platform != tc.os || f.arch != tc.arch || f.matched || f.recommended {
			t.Error(f)
		}
	}
	for _, name := range []string{testRustDeskUpdate, testTargetSignature, testTargetChecksum, testAppZip, testAppImageSync, testMacDebug, testSampleWinX64DebugZip, testWindowsPDBs, testLinuxDigest, testLinuxSymbols} {
		if f := newMarketFile(github.Asset{Name: name}, emptyString, emptyString); f.recognized() {
			t.Error(f)
		}
	}
	build := newMarketFile(github.Asset{Name: testDeltaBuild}, emptyString, testDeltaRepo)
	patch := newMarketFile(github.Asset{Name: testDeltaPatch}, emptyString, testDeltaRepo)
	if !build.recognized() || build.platform != catalog.Linux || build.arch != catalog.X64 || patch.recognized() {
		t.Fatal(build, patch)
	}
}

func TestMarketDetailScrollOverFiles(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	r := &marketRelease{tag: testV1, plan: &app.CatalogPlan{Tag: testV1}}
	for n := range sampleCount20 {
		r.files = append(r.files, marketFile{Asset: github.Asset{ID: int64(n + singleItem), Name: fmt.Sprintf(testAssetZip, n)}, platform: catalog.Windows, arch: catalog.X64})
	}
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1180, testDIP900)
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
	v.market.rememberRelease(&item, r)
	tt.Frame()
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	first, found := tt.Find(r.files[firstIndex].Name)
	title := v.tr(keyReleaseAssets)()
	before, ok := tt.Find(title)
	if !found || !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(first.Center())
	tt.Scroll(first.Center(), dip0, dip60)
	tt.Frame()
	if after, ok := tt.Find(title); !ok || after.Y != before.Y {
		t.Fatal(title, before, after)
	}
	if moved, visible := tt.Find(r.files[firstIndex].Name); visible && moved.Y >= first.Y {
		t.Fatal(first, moved)
	}
	tt.Scroll(first.Center(), dip0, testDIP1920)
	tt.Frame()
	last, found := tt.Find(r.files[len(r.files)-lastIndexOffset].Name)
	info, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
	if !found || !ok || last.Y <= before.Y || last.Y+last.H > info.Bounds.Y+info.Bounds.H {
		t.Fatal(last, info)
	}
	menuPreview(t, tt, catalogDetail+hyphen+keyReleaseAssets)
}

func detailFilterTab(tt *ui.Tester, v *desktopShell, field, option string) (ui.AccessInfo, bool) {
	group, ok := tt.AccessByRole(ui.RoleTabList, v.tr(field)())
	if ok {
		for _, tab := range tt.AccessAll() {
			if tab.ParentID == group.ID && tab.Role == ui.RoleTab && tab.Name == v.tr(option)() {
				return tab, true
			}
		}
	}
	return ui.AccessInfo{}, false
}

func detailFilterIs(tt *ui.Tester, v *desktopShell, field, option string) bool {
	tab, ok := detailFilterTab(tt, v, field, option)
	return ok && tab.Selected
}

func pickDetailFilter(t *testing.T, tt *ui.Tester, v *desktopShell, field, option string) {
	t.Helper()
	tab, ok := detailFilterTab(tt, v, field, option)
	if !ok || tab.Disabled || tab.Offscreen {
		t.Fatal(field, option, tab)
	}
	tt.ClickAt(tab.Bounds.Center())
	tt.Frame()
	if !detailFilterIs(tt, v, field, option) {
		t.Fatal(field, option, tt.Texts())
	}
}

const expectedNotesWidth = 764

func TestMarketDetailTabs(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	win := item.Display.Profiles[firstIndex].Assets[firstIndex].Name
	// Filenames still identify device targets without recommendation profiles.
	item.Package.Profiles = nil
	item.Market.Assets = []catalog.Asset{
		{ID: otherMarketAsset, Name: testLinuxArm64, Size: singleItem},
		{ID: fmt.Sprint(sampleID3), Name: testRustDeskUpdate, Size: singleItem},
	}
	v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
	v.page.Set(pageMarket)
	initial := snapshotRelease(&item)
	initial.body = notesTestBody
	initial.plan = &app.CatalogPlan{Tag: initial.tag, Provider: sourceOfficialAPI}
	v.market.rememberRelease(&item, initial)
	tt.Frame()
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseNotes)())
	if tt.HasExactText(v.tr(subTab)()) || !tt.HasText(introSampleEnglish) || !tt.HasExactText(v.tr(keyNotesLink)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, keyReleaseNotes+hyphen+pageMarket)
	original := v.viewport.Peek()
	for _, size := range []ui.Size{
		{Width: testDIP1440, Height: testDIP1080},
		{Width: detailRestoredWidth, Height: detailRestoredHeight},
		{Width: testDIP2560, Height: detailMaximizedHeight},
		{Width: detailRestoredWidth, Height: detailRestoredHeight},
	} {
		tt.Resize(size.Width, size.Height)
		tt.Frame()
		dialog, found := tt.AccessByRole(ui.RoleDialog, emptyString)
		row, visible := tt.Find(introSampleEnglish)
		wantWidth := min(size.Width*ratio0p74, introExpectedDialogMax)
		if !found || !visible || math.Abs(float64(dialog.Bounds.W-wantWidth)) > testDIP0p5 ||
			math.Abs(float64(dialog.Bounds.H-size.Height*ratio0p8)) > testDIP0p5 ||
			math.Abs(float64(row.W-expectedNotesWidth)) > dip2 {
			t.Fatal(size, dialog.Bounds, row)
		}
		menuPreview(t, tt, keyReleaseNotes+hyphen+pageMarket+hyphen+fmt.Sprintf(detailShot, size.Width))
	}
	tt.Resize(original.Width, original.Height)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseAssets)())
	showAll := func() {
		t.Helper()
		if !detailFilterIs(tt, v, keyRuleOS, keyReleasePlatform) {
			pickDetailFilter(t, tt, v, keyRuleOS, keyReleasePlatform)
		}
		if !detailFilterIs(tt, v, keyRuleArch, keyReleaseArch) {
			pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseArch)
		}
	}
	os, arch := catalog.Platform(runtime.GOOS), catalog.Architecture(runtime.GOARCH)
	if (os == catalog.Windows && arch == catalog.X64) || (os == catalog.Linux && arch == catalog.ARM64) {
		if !detailFilterIs(tt, v, keyRuleOS, marketSystemKey(os)) || !detailFilterIs(tt, v, keyRuleArch, marketArchKey(arch)) {
			t.Fatal(tt.Texts())
		}
	} else if !detailFilterIs(tt, v, keyRuleOS, keyReleasePlatform) || !detailFilterIs(tt, v, keyRuleArch, keyReleaseArch) {
		t.Fatal(tt.Texts())
	}
	showAll()
	if !detailFilterIs(tt, v, keyRuleOS, keyReleasePlatform) || !tt.HasExactText(win) || !tt.HasExactText(testLinuxArm64) || !tt.HasExactText(testRustDeskUpdate) {
		t.Fatal(tt.Texts())
	}
	if tt.HasText(removedMatchesZh) || tt.HasText(removedAllFilesZh) {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if _, found := tt.AccessNamed(v.tr(keyFindAsset)()); found || !tt.HasExactText(testLinuxArm64) || !tt.HasExactText(win) {
		t.Fatal(tt.Texts())
	}
	pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseAmd64)
	pickDetailFilter(t, tt, v, keyRuleOS, keyReleaseLinux)
	if x64, ok := detailFilterTab(tt, v, keyRuleArch, keyReleaseAmd64); !ok || !x64.Disabled || !detailFilterIs(tt, v, keyRuleArch, keyReleaseArch) {
		t.Fatal(x64, tt.Texts())
	}
	if !tt.HasExactText(testLinuxArm64) || tt.HasExactText(win) || !tt.HasExactText(catalogLinux+singleSpace+testTargetARM64) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMultiSelect)())
	click(t, tt, testLinuxArm64)
	if !tt.HasExactText(fmt.Sprintf(v.tr(keyMarketBulk)(), singleItem)) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(catPickNone)())
	menuPreview(t, tt, catalogDetail+hyphen+testLinuxArm64)
	if !tt.HasExactText(testLinuxArm64) || tt.HasExactText(testRustDeskUpdate) {
		t.Fatal(tt.Texts())
	}
	pickDetailFilter(t, tt, v, keyRuleOS, keyReleasePlatform)
	pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseArm64)
	if tt.HasExactText(win) || !tt.HasExactText(testLinuxArm64) {
		t.Fatal(tt.Texts())
	}
	pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseArch)
	if !tt.HasExactText(win) || !tt.HasExactText(testLinuxArm64) || !tt.HasExactText(testRustDeskUpdate) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())
	if v.market.platform.Peek() != keyReleasePlatform || v.market.arch.Peek() != keyReleaseArch {
		t.Fatal(v.market.platform.Peek(), v.market.arch.Peek())
	}
	click(t, tt, v.tr(keyReleaseLinux)())
	click(t, tt, v.tr(keyReleaseArm64)())
	if !tt.HasExactText(item.Package.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseAmd64)())
	if tt.HasExactText(item.Package.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleasePlatform)())
	click(t, tt, v.tr(keyReleaseArch)())

	// Keep the last architecture reachable when resizing a long release list.
	release := snapshotRelease(&item)
	release.plan = &app.CatalogPlan{Tag: release.tag}
	file := release.files[firstIndex]
	release.files = make([]marketFile, catalogCopies)
	for n := range release.files {
		file.ID = int64(n + singleItem)
		release.files[n] = file
	}
	for n, target := range []marketFile{
		{platform: catalog.Windows, arch: catalog.X64}, {platform: catalog.Mac, arch: catalog.ARM64},
		{platform: catalog.Linux, arch: catalog.X86}, {platform: catalog.Android, arch: testARMv7Arch},
		{platform: catalog.IOS, arch: catalog.ARM64}, {platform: catalog.OtherOS, arch: catalog.OtherArch},
	} {
		release.files[n].platform, release.files[n].arch = target.platform, target.arch
		if target.arch == catalog.OtherArch {
			release.files[n].Name = testWasm
		}
	}
	release.files[len(release.files)-lastIndexOffset] = newMarketFile(github.Asset{ID: int64(catalogCopies), Name: testRustDeskUpdate}, release.tag, testR)
	v.market.rememberRelease(&item, release)
	v.language.Set(languageEnglish)
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	showAll()
	menuPreview(t, tt, catalogDetail+hyphen+catalogSmall)
	pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseOther)
	tt.Resize(testDIP1500, testDIP900)
	tt.Frame()
	if !tt.HasExactText(testWasm) || tt.HasExactText(win) {
		t.Fatal(tt.Texts())
	}
	pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseAmd64)
	if !tt.HasExactText(win) {
		t.Fatal(tt.Texts())
	}
}

const (
	boltNativeARM = "bolttorrent-macos-arm64.dmg"
	boltNativeX64 = "bolttorrent-macos-x86_64.dmg"
	boltUniversal = "bolttorrent-macos-universal.dmg"
	boltTag       = "v2.8.1"
)

func TestMarketMacInstallers(t *testing.T) {
	for _, names := range [][]string{{boltUniversal, boltNativeARM, boltNativeX64}, {boltNativeX64, boltNativeARM, boltUniversal}, {boltUniversal}} {
		item := app.CatalogItem{Display: catalog.Display{Release: &catalog.Release{Tag: boltTag}}}
		for n, name := range names {
			file := newMarketFile(github.Asset{Name: name}, boltTag, emptyString)
			item.Package.Profiles = append(item.Package.Profiles, catalog.Profile{ID: name, OS: file.platform, Arch: file.arch})
			sample := catalog.Sample{ID: fmt.Sprint(n + singleItem), Name: name, Size: sampleBytes100}
			item.Display.Profiles = append(item.Display.Profiles, catalog.Result{ID: name, Status: catalog.Matched, Count: singleItem, Assets: []catalog.Sample{sample}})
		}
		r := snapshotRelease(&item)
		if runtime.GOOS != systemDarwin {
			if r.files[firstIndex].recommended {
				t.Fatal(r.files)
			}
			continue
		}
		want := boltUniversal
		if len(names) > singleItem {
			want = boltNativeARM
			if runtime.GOARCH == archAmd64 {
				want = boltNativeX64
			}
		}
		os, arch := r.defaultTarget()
		if r.files[firstIndex].Name != want || os != catalog.Mac || arch != catalog.Architecture(runtime.GOARCH) {
			t.Fatal(want, os, arch, r.files)
		}
	}
}

func TestMarketRecommendationChecksActualTarget(t *testing.T) {
	localOS, localArch := catalog.Platform(runtime.GOOS), catalog.Architecture(runtime.GOARCH)
	otherOS, otherArch := catalog.Linux, catalog.ARM64
	if otherOS == localOS {
		otherOS = catalog.Windows
	}
	if otherArch == localArch {
		otherArch = catalog.X64
	}
	mixed := marketRelease{files: []marketFile{
		{platform: localOS, arch: otherArch},
		{platform: otherOS, arch: localArch},
		{platform: localOS, arch: localArch, auxiliary: true},
	}}
	if os, arch := mixed.defaultTarget(); os != catalog.AnyOS || arch != catalog.AnyArch {
		t.Fatal(os, arch)
	}
	profile := catalog.Profile{ID: testGenericTarget, OS: catalog.AnyOS, Arch: catalog.AnyArch}
	item := &app.CatalogItem{Package: catalog.Package{Profiles: []catalog.Profile{profile}}}
	result := catalog.Result{ID: profile.ID, Status: catalog.Matched, Count: singleItem}
	for _, tc := range []struct {
		os   catalog.Platform
		arch catalog.Architecture
		want bool
	}{
		{localOS, localArch, true},
		{localOS, catalog.Universal, true},
		{otherOS, localArch, false},
		{localOS, otherArch, false},
	} {
		r := &marketRelease{files: []marketFile{{Asset: github.Asset{ID: sampleID1}, platform: tc.os, arch: tc.arch}}}
		r.identify(profile, result, deviceProfile(item), []int64{sampleID1}, map[int64]int{sampleID1: firstIndex})
		q := marketDownload{selected: ui.NewSet[int64](), filter: newMarketFilters()}
		q.prepare(r, false)
		if !r.files[firstIndex].matched || r.files[firstIndex].recommended != tc.want || q.selected.Len() != emptyCount {
			t.Fatal(tc, r.files, q.selected.Keys())
		}
	}
}

func TestMarketQuickRefreshSelection(t *testing.T) {
	a := github.Asset{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes2}
	b := github.Asset{ID: sampleID2, Name: testAppZip, Size: sampleBytes3}
	c := github.Asset{ID: sampleID3, Name: testDarwinArm64Zip, Size: sampleBytes17}
	old := app.CatalogPlan{ReleaseID: sampleID4, Tag: testV1, Files: []app.CatalogFile{{Asset: a}, {Asset: b}, {Asset: c}}}
	requested := []marketFile{{Asset: a}, {Asset: b}}
	next := old
	next.Files = []app.CatalogFile{{Asset: c}, {Asset: a}, {Asset: b}}
	r := &marketRelease{plan: &next, files: []marketFile{{Asset: a, recommended: true}, {Asset: b}, {Asset: c}}}
	q := marketDownload{previous: &old, requested: requested, selected: ui.NewSet(a.ID, c.ID)}
	q.prepare(r, true)
	if q.changed || q.selected.Len() != sampleCount2 || !q.selected.Has(a.ID) || !q.selected.Has(c.ID) {
		t.Fatal(q.selected.Keys())
	}
	// Keep the unchanged pick and require confirmation for the replacement.
	next.Files[firstIndex].Asset.ID = sampleID5
	q.previous = &old
	q.prepare(r, true)
	if !q.changed || q.selected.Len() != singleItem || !q.selected.Has(a.ID) {
		t.Fatal(q.selected.Keys())
	}
	next.Tag = testV2
	q.previous = &old
	q.prepare(r, true)
	if !q.changed || q.selected.Len() != emptyCount {
		t.Fatal(q.selected.Keys())
	}
	// An empty choice must not implicitly select the recommended file.
	q = marketDownload{previous: &old, selected: ui.NewSet[int64]()}
	r.plan = &old
	q.prepare(r, true)
	if q.changed || q.selected.Len() != emptyCount {
		t.Fatal(q.selected.Keys())
	}
	q.previous = &old
	q.selected.Set(b.ID, true)
	q.prepare(r, true)
	if q.changed || q.selected.Len() != singleItem || !q.selected.Has(b.ID) {
		t.Fatal(q.selected.Keys())
	}
}

func TestMarketQuickRefreshFileIdentity(t *testing.T) {
	f := app.CatalogFile{Asset: github.Asset{ID: sampleID1, Name: testAppZip, Size: sampleBytes2, UpdatedAt: testV1, Digest: fixtureWebAssetsWithUnknownIDsStaySeparate}}
	snapshot := app.CatalogFile{Asset: github.Asset{ID: f.Asset.ID, Name: f.Asset.Name, Size: f.Asset.Size}, Expected: f.Asset.SHA256()}
	if !sameMarketFile(snapshot, f) {
		t.Fatal(f)
	}
	replaced := f
	replaced.Asset.Digest = sampleSha256 + catalog.Digest(nil)
	if sameMarketFile(snapshot, replaced) || sameMarketFile(f, replaced) {
		t.Fatal(replaced)
	}
	replaced = f
	replaced.Asset.UpdatedAt = testV2
	if sameMarketFile(f, replaced) {
		t.Fatal(replaced)
	}
}

func showQuickFixture(q *marketDownload, r *marketRelease) {
	r.plan = &app.CatalogPlan{Tag: r.tag, RepoID: q.item.Package.Repository.NumericID(), Owner: q.item.Package.Repository.Owner, Repo: q.item.Package.Repository.Name}
	for _, f := range r.files {
		r.plan.Files = append(r.plan.Files, app.CatalogFile{Asset: f.Asset})
	}
	q.prepare(r, false)
	q.assets, q.matches = r.quickAssets()
	q.release.Set(r)
}

func TestMarketNativeAttachmentFilters(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	os, arch := catalog.Platform(runtime.GOOS), catalog.Architecture(runtime.GOARCH)
	local := marketFile{Asset: github.Asset{ID: sampleID1, Name: downVidMac}, platform: os, arch: arch, recommended: true}
	other := marketFile{Asset: github.Asset{ID: sampleID2, Name: downVidWin}, platform: catalog.Windows, arch: catalog.X64}
	if os == catalog.Windows {
		other.platform = catalog.Linux
	}
	alternate := marketFile{Asset: github.Asset{ID: sampleID3, Name: downVidMacZip}, platform: os, arch: catalog.ARM64}
	if arch == catalog.ARM64 {
		alternate.arch = catalog.X64
	}
	if os == catalog.Mac {
		local.arch, alternate.arch = catalog.Universal, catalog.Universal
	}
	apkARM := marketFile{Asset: github.Asset{ID: sampleID5, Name: androidV8File}, platform: catalog.Android, arch: catalog.ARM64}
	apkX64 := marketFile{Asset: github.Asset{ID: sampleID6, Name: androidX64File}, platform: catalog.Android, arch: catalog.X64}
	r := &marketRelease{tag: downVidTag, plan: &app.CatalogPlan{Tag: downVidTag}, files: []marketFile{local, alternate, other, apkARM, apkX64}}
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
	v.market.rememberRelease(&item, r)
	tt.Frame()
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	if !detailFilterIs(tt, v, keyRuleOS, marketSystemKey(os)) || !detailFilterIs(tt, v, keyRuleArch, marketArchKey(arch)) ||
		!tt.HasExactText(local.Name) || tt.HasExactText(other.Name) || tt.HasExactText(alternate.Name) != (os == catalog.Mac) {
		t.Error(tt.Texts())
	}
	pickDetailFilter(t, tt, v, keyRuleOS, keyReleaseAndroid)
	if !detailFilterIs(tt, v, keyRuleArch, keyReleaseArch) || !tt.HasExactText(apkARM.Name) || !tt.HasExactText(apkX64.Name) {
		t.Fatal(tt.Texts())
	}
	pickDetailFilter(t, tt, v, keyRuleArch, keyAndroidX64)
	if tt.HasExactText(apkARM.Name) || !tt.HasExactText(apkX64.Name) {
		t.Fatal(tt.Texts())
	}
	// Switching releases in one dialog shares the current OS and CPU choice.
	older := *r
	older.tag = testOlderRelease
	older.plan = &app.CatalogPlan{Tag: older.tag}
	v.market.rememberRelease(&item, &older)
	tt.Frame()
	if !tt.HasExactText(older.tag) || !detailFilterIs(tt, v, keyRuleOS, keyReleaseAndroid) || !detailFilterIs(tt, v, keyRuleArch, keyAndroidX64) {
		t.Fatal(tt.Texts())
	}
	pickDetailFilter(t, tt, v, keyRuleArch, keyReleaseArch)
	v.market.rememberRelease(&item, r)
	tt.Frame()
	if !tt.HasExactText(r.tag) || !tt.HasExactText(apkARM.Name) || !tt.HasExactText(apkX64.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())

	// Several local packages can match even when none is recommended.
	native := local
	native.arch, native.recommended = arch, false
	archive := native
	archive.ID, archive.Name = sampleID3, testAppZip
	multiple := &marketRelease{tag: r.tag, plan: r.plan, files: []marketFile{other, native, archive, apkARM, apkX64}}
	v.market.rememberRelease(&item, multiple)
	tt.Frame()
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	checkLocalFiles := func() {
		t.Helper()
		if !tt.HasExactText(native.Name) || !tt.HasExactText(archive.Name) || tt.HasExactText(other.Name) ||
			tt.HasExactText(apkARM.Name) || tt.HasExactText(apkX64.Name) || tt.HasExactText(v.tr(keyReleaseRecommended)()) {
			t.Fatal(tt.Texts())
		}
	}
	checkLocalFiles()
	if !detailFilterIs(tt, v, keyRuleOS, marketSystemKey(os)) || !detailFilterIs(tt, v, keyRuleArch, marketArchKey(arch)) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())
	quick := v.market.startQuick(&item, multiple, nil)
	showQuickFixture(quick, multiple)
	tt.Frame()
	checkLocalFiles()
	if quick.filter.os.Peek() != os || quick.filter.arch.Peek() != arch || quick.selected.Len() != emptyCount {
		t.Fatal(quick.filter.os.Peek(), quick.filter.arch.Peek(), quick.selected.Keys())
	}
	v.market.quick.Set(nil)
	tt.Frame()

	// With both filters hidden, a recommendation must not hide companion files.
	native.recommended = true
	checks := marketFile{Asset: github.Asset{ID: sampleID4, Name: testSha256SumsTxt}, auxiliary: true}
	only := &marketRelease{tag: r.tag, plan: r.plan, files: []marketFile{native, checks}}
	v.market.rememberRelease(&item, only)
	tt.Frame()
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	if !tt.HasExactText(native.Name) || !tt.HasExactText(checks.Name) || tt.HasText(removedMatchesZh) || tt.HasText(removedAllFilesZh) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())

	q := v.market.startQuick(&item, r, nil)
	showQuickFixture(q, r)
	tt.Frame()
	if q.filter.os.Peek() != os || q.filter.arch.Peek() != arch || !tt.HasExactText(local.Name) ||
		tt.HasExactText(other.Name) || tt.HasExactText(alternate.Name) != (os == catalog.Mac) || q.selected.Len() != emptyCount {
		t.Fatal(q.filter.os.Peek(), q.filter.arch.Peek(), tt.Texts())
	}
	click(t, tt, platformLabel(other.platform))
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	if !tt.HasExactText(other.Name) || tt.HasExactText(local.Name) {
		t.Fatal(tt.Texts())
	}
	v.market.quick.Set(nil)
	tt.Frame()
	q = v.market.startQuick(&item, r, []marketFile{other})
	showQuickFixture(q, r)
	tt.Frame()
	if !q.selected.Has(other.ID) || !tt.HasExactText(other.Name) {
		t.Fatal(q.selected.Keys(), tt.Texts())
	}
}

func TestMarketQuickTabs(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	local := marketFile{Asset: github.Asset{ID: sampleID1, Name: testWinX64Zip}, platform: catalog.Platform(runtime.GOOS), arch: catalog.Architecture(runtime.GOARCH), recommended: true, matched: true}
	other := marketFile{Asset: github.Asset{ID: sampleID2, Name: testSampleLinuxAarch64TarGz}, platform: catalog.Linux, arch: catalog.ARM64}
	if local.platform == other.platform {
		other.platform = catalog.Windows
	}
	if local.arch == other.arch {
		other.arch = catalog.X64
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		r := &marketRelease{tag: item.Display.Release.Tag, files: []marketFile{local, other}}
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
			tt.SetScale(testRatio1p5)
			r.files = append(r.files,
				marketFile{Asset: github.Asset{ID: sampleID3, Name: testDarwinArm64Zip}, platform: catalog.Mac, arch: catalog.Universal},
				newMarketFile(github.Asset{ID: sampleID4, Name: androidX86File}, r.tag, testR),
				marketFile{Asset: github.Asset{ID: sampleID5, Name: mobileNetIPA}, platform: catalog.IOS},
				newMarketFile(github.Asset{ID: sampleID6, Name: androidV7File}, r.tag, testR),
				newMarketFile(github.Asset{ID: sampleID7, Name: androidX64File}, r.tag, testR),
				newMarketFile(github.Asset{ID: sampleID8, Name: androidV8File}, r.tag, testR))
		}
		v.page.Set(pageMarket)
		v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
		tt.Frame()
		v.market.startQuick(&item, r, nil)
		q := v.market.quick.Peek()
		q.dir.Set(testCDownloads)
		showQuickFixture(q, r)
		tt.Frame()
		tt.Frame()
		device := func(s string) string { return fmt.Sprintf(v.tr(keyMarketDevice)(), s) }
		system, arch := device(platformLabel(local.platform)), device(marketArch(v.language.Peek(), local.platform, local.arch))
		if dark && !tt.HasExactText(marketUniversal) {
			t.Fatal(tt.Texts())
		}
		if !tt.Checked(system) || !tt.Checked(arch) || q.filter.arch.Peek() != local.arch || q.selected.Len() != emptyCount || !tt.HasExactText(v.tr(keyReleaseRecommended)()) {
			t.Fatal(q.filter.arch.Peek(), tt.Texts())
		}
		otherArch := marketArch(v.language.Peek(), other.platform, other.arch)
		tab, ok := tt.AccessNamed(otherArch)
		// The expanded fixture includes a Universal build for both Mac CPUs.
		universal := dark && local.platform == catalog.Mac
		if !ok || tab.Disabled == universal {
			t.Fatal(tab, tt.Texts())
		}
		tt.ClickAt(tab.Bounds.Center())
		tt.Frame()
		if universal {
			if !tt.Checked(otherArch) || !tt.HasExactText(testDarwinArm64Zip) || tt.HasExactText(local.Name) || tt.HasExactText(other.Name) {
				t.Fatal(tt.Texts())
			}
			click(t, tt, arch)
		}
		if !tt.Checked(arch) || !tt.HasExactText(local.Name) || tt.HasExactText(other.Name) {
			t.Fatal(tt.Texts())
		}
		menuPreview(t, tt, keyMarketDownload+hyphen+v.language.Peek())
		click(t, tt, platformLabel(other.platform))
		if active, found := tt.AccessNamed(otherArch); !found || active.Disabled || !tt.Checked(v.tr(keyReleaseArch)()) {
			t.Fatal(active, tt.Texts())
		}
		if q.selected.Len() != emptyCount || tt.HasExactText(v.tr(keyReleaseRecommended)()) || !tt.HasExactText(other.Name) || q.filter.arch.Peek() != catalog.AnyArch {
			t.Fatal(q.selected.Keys(), tt.Texts())
		}
		click(t, tt, v.tr(keyMultiSelect)())
		click(t, tt, other.Name)
		click(t, tt, v.tr(keyReleasePlatform)())
		click(t, tt, marketArch(v.language.Peek(), other.platform, other.arch))
		click(t, tt, v.tr(keyReleaseArch)())
		if !q.selected.Has(other.ID) || !tt.HasExactText(fmt.Sprintf(v.tr(keyMarketAvailable)(), len(r.files))) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, system)
		if q.selected.Len() != emptyCount || !tt.HasExactText(v.tr(keyReleaseRecommended)()) {
			t.Fatal(tt.Texts())
		}
		if dark {
			click(t, tt, catalogAndroid)
			if !tt.Checked(v.tr(keyReleaseArch)()) || !tt.HasExactText(androidX86File) || tt.HasExactText(mobileNetIPA) {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyAndroidArmv7)())
			if !tt.HasExactText(androidV7File) || tt.HasExactText(androidX86File) || tt.HasExactText(androidV8File) {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyReleaseArch)())
			click(t, tt, catalogIOS)
			if !tt.HasExactText(mobileNetIPA) || tt.HasExactText(androidX86File) {
				t.Fatal(tt.Texts())
			}
		}
		// A new version with only one target must clear both hidden filters.
		// A signature for a different target must not keep either group visible.
		q.filter.os.Set(other.platform)
		q.filter.arch.Set(other.arch)
		tt.Frame()
		signature := other
		signature.auxiliary = true
		next := &marketRelease{tag: r.tag, files: []marketFile{local, signature}}
		next.files[firstIndex].recommended = false
		showQuickFixture(q, next)
		tt.Frame()
		if q.filter.os.Peek() != catalog.AnyOS || q.filter.arch.Peek() != catalog.AnyArch ||
			tt.HasExactText(system) || tt.HasExactText(arch) || !tt.HasExactText(local.Name) {
			t.Fatal(q.filter.os.Peek(), q.filter.arch.Peek(), tt.Texts())
		}
	}
}

const (
	quickFixtureArch5     = "armv5"
	quickFixtureArch6     = "armv6"
	quickFixturePPC       = "ppc64le"
	quickFixtureS390      = "s390x"
	quickFixtureMips      = "mips64le"
	quickFixtureFilenames = "fzf-%s_%s.zip"
	quickPreviewName      = "quick-%s-%.0f"
)

func TestMarketQuickResponsiveDialog(t *testing.T) {
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	item := app.CatalogItem{Package: c.Packages[firstIndex], Display: c.Display[firstIndex]}
	r := &marketRelease{tag: item.Display.Release.Tag}
	systems := []catalog.Platform{catalog.Platform(runtime.GOOS), catalog.Android, catalog.Mac, marketFreeBSD, catalog.Linux, marketOpenBSD}
	arches := []catalog.Architecture{catalog.Architecture(runtime.GOARCH), catalog.ARM64, quickFixtureArch5, quickFixtureArch6, testARMv7Arch,
		testTargetLoong, quickFixturePPC, catalog.RISCV, quickFixtureS390, catalog.X86, catalog.Universal, quickFixtureMips}
	for i, arch := range arches {
		system := systems[i%len(systems)]
		r.files = append(r.files, marketFile{
			Asset:    github.Asset{ID: int64(i + singleItem), Name: fmt.Sprintf(quickFixtureFilenames, system, arch), Size: int64(i+singleItem) * sampleBytes4096},
			platform: system, arch: arch, recommended: i == firstIndex,
		})
	}
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{Source: c.Source, Items: []app.CatalogItem{item}})
	tt.Frame()
	q := v.market.startQuick(&item, r, nil)
	q.dir.Set(testCDownloads)
	showQuickFixture(q, r)
	tt.Frame()
	click(t, tt, v.tr(keyReleasePlatform)())
	click(t, tt, v.tr(keyReleaseArch)())
	for _, window := range []ui.Size{
		{Width: testDIP1180, Height: testDIP840},
		{Width: testDIP820, Height: testDIP600},
		{Width: testDIP1920, Height: testDIP1080},
	} {
		tt.Resize(window.Width, window.Height)
		tt.Frame()
		tt.Advance(testMilliseconds250 * time.Millisecond)
		menuPreview(t, tt, fmt.Sprintf(quickPreviewName, v.language.Peek(), window.Width))
		dialog, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
		want := quickDialogSize(window)
		if want.Width < quickMinWidth || want.Height < quickMinHeight ||
			want.Width > window.Width-dip48 || want.Height > window.Height-dip48 ||
			window.Width == testDIP1180 && (want.Width <= quickMinWidth || want.Height <= quickMinHeight) ||
			window.Width == testDIP1920 && (want.Width != quickMaxWidth || want.Height != quickMaxHeight) {
			t.Fatal(window, want)
		}
		if !ok || float32(dialog.Bounds.W) < want.Width-dip1 || float32(dialog.Bounds.W) > want.Width+dip1 ||
			float32(dialog.Bounds.H) < want.Height-dip1 || float32(dialog.Bounds.H) > want.Height+dip1 {
			t.Fatal(window, dialog.Bounds, want)
		}
		last, ok := tt.Find(quickFixtureMips)
		first, found := tt.Find(v.tr(keyReleaseArch)())
		if !ok || !found || last.X+last.W > float32(dialog.Bounds.X+dialog.Bounds.W)-dip16 ||
			window.Width == testDIP820 && last.Y <= first.Y || window.Width == testDIP1920 && last.Y != first.Y {
			t.Fatal(window, first, last, dialog.Bounds)
		}
		if q.selected.Len() != emptyCount || !tt.HasExactText(v.tr(keyDownload)()) {
			t.Fatal(q.selected.Keys())
		}
	}
	click(t, tt, v.tr(keyReleasePlatform)())
	click(t, tt, v.tr(keyReleaseArch)())
	tt.Advance(testMilliseconds250 * time.Millisecond)
	other := r.files[secondIndex]
	row, ok := tt.Find(other.Name)
	if !ok {
		t.Fatal(tt.Texts())
	}
	dialog, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
	if !ok {
		t.Fatal(tt.Texts())
	}
	right := dialog.Bounds.X + dialog.Bounds.W - dip20
	tt.MoveTo(ui.Point{X: right - dip2, Y: row.Center().Y})
	tt.Advance(testMilliseconds250 * time.Millisecond)
	seen, actions := emptyCount, emptyCount
	for _, item := range tt.AccessAll() {
		if item.Name == r.files[firstIndex].Name {
			seen++
		}
		if item.Role == ui.RoleButton && item.Name == v.tr(keyDownload)() {
			actions++
			if item.Bounds.X+item.Bounds.W > right-scrollTrack-dip8 {
				t.Fatal(item.Bounds, right)
			}
		}
	}
	if seen != singleItem || actions < sampleCount2 {
		t.Fatal(seen, actions, tt.Texts())
	}
	menuPreview(t, tt, keyMarketDownload+hyphen+keyMarketAvailable)
	click(t, tt, v.tr(keyMultiSelect)())
	click(t, tt, other.Name)
	if !tt.Checked(fmt.Sprintf(v.tr(keySelectAsset)(), other.Name)) || q.selected.Len() != singleItem || !q.selected.Has(other.ID) {
		t.Fatal(q.selected.Keys())
	}
	click(t, tt, r.files[firstIndex].Name)
	if q.selected.Len() != sampleCount2 {
		t.Fatal(q.selected.Keys())
	}
	v.language.Set(languageEnglish)
	tt.Resize(testDIP820, testDIP600)
	tt.SetScale(testRatio1p5)
	tt.Frame()
	tt.Frame()
	// Follow the highlight above the glyphs across rows and back to one row.
	sample := func(label string) ui.Point {
		t.Helper()
		tab, ok := tt.Find(label)
		if !ok {
			t.Fatal(label)
		}
		return ui.Point{X: tab.Center().X * testRatio1p5, Y: (tab.Y + testDIP5) * testRatio1p5}
	}
	all := v.tr(keyReleaseArch)()
	start := sample(all)
	fill := tt.Image().RGBAAt(int(start.X), int(start.Y))
	highlighted := func(label string) bool {
		point := sample(label)
		return tt.Image().RGBAAt(int(point.X), int(point.Y)) == fill
	}
	tt.SetReduceMotion(false)
	if err := tt.Click(quickFixtureMips); err != nil {
		t.Fatal(err)
	}
	if !highlighted(all) || highlighted(quickFixtureMips) {
		t.Fatal(start, sample(quickFixtureMips))
	}
	tt.Advance(testMilliseconds250 * time.Millisecond)
	menuPreview(t, tt, fmt.Sprintf(quickPreviewName, v.language.Peek(), float32(testDIP820)))
	if !tt.Checked(quickFixtureMips) || q.filter.arch.Peek() != quickFixtureMips || highlighted(all) || !highlighted(quickFixtureMips) {
		t.Fatal(q.filter.arch.Peek())
	}
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	tt.Frame()
	tt.Advance(testMilliseconds250 * time.Millisecond)
	if !tt.Checked(quickFixtureMips) || !tt.HasExactText(r.files[len(r.files)-lastIndexOffset].Name) || !highlighted(quickFixtureMips) {
		t.Fatal(tt.Texts())
	}
}

func TestMarketQuickMultipleSelection(t *testing.T) {
	tt, v := shellWithTheme(t, true)
	tt.SetReduceMotion(true)
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{})
	tt.Frame()
	item := &app.CatalogItem{}
	item.Package.Name = testNeovim
	r := &marketRelease{files: []marketFile{
		{Asset: github.Asset{ID: sampleID1, Name: testWinX64Zip}},
		{Asset: github.Asset{ID: sampleID2, Name: testDarwinArm64Zip}},
	}}
	q := v.market.startQuick(item, r, r.files)
	q.dir.Set(testCDownloads)
	showQuickFixture(q, r)
	tt.Frame()
	tt.Frame()
	click(t, tt, testWinX64Zip)
	tt.Advance(testMilliseconds250 * time.Millisecond)
	check := func(name string) string { return fmt.Sprintf(v.tr(keySelectAsset)(), name) }
	first, found := tt.AccessByRole(ui.RoleCheckBox, check(testWinX64Zip))
	if !found || first.Checked || !tt.Checked(check(testDarwinArm64Zip)) || q.selected.Len() != singleItem {
		t.Fatal(first, q.selected.Keys())
	}
	menuPreview(t, tt, keyMarketDownload+hyphen+keyMarketSelected)
	click(t, tt, testWinX64Zip)
	if !tt.Checked(check(testWinX64Zip)) || !tt.Checked(check(testDarwinArm64Zip)) || q.selected.Len() != sampleCount2 {
		t.Fatal(q.selected.Keys())
	}
	v.admitting.Add(sampleID1)
	tt.Frame()
	if tt.HasExactText(check(testWinX64Zip)) || !tt.HasExactText(v.tr(keyWaitingIo)()) || q.selected.Has(sampleID1) || !q.selected.Has(sampleID2) {
		t.Fatal(q.selected.Keys(), tt.Texts())
	}
	v.admitting.Delete(sampleID1)
	tt.Frame()
	if row, ok := tt.AccessByRole(ui.RoleCheckBox, check(testWinX64Zip)); !ok || row.Checked || !q.selected.Has(sampleID2) {
		t.Fatal(row, q.selected.Keys())
	}
}

func TestMarketTabMatch(t *testing.T) {
	for _, tc := range []struct {
		platform    catalog.Platform
		arch        catalog.Architecture
		system, cpu string
		want        bool
	}{
		{catalog.Android, catalog.ARM, keyReleaseAndroid, keyReleaseOther, true},
		{catalog.Android, testARMv7Arch, keyReleaseAndroid, keyReleaseArmv7, true},
		{catalog.Android, testARMv7Arch, keyReleaseAndroid, keyReleaseOther, false},
		{catalog.Android, catalog.X86, keyReleaseAndroid, keyReleaseX86, true},
		{catalog.Android, catalog.X64, keyReleaseAndroid, keyReleaseX86, false},
		{catalog.Android, catalog.ARM, keyReleaseOther, keyReleaseOther, false},
		{catalog.IOS, catalog.ARM64, keyReleaseIOS, keyReleaseArm64, true},
		{catalog.IOS, catalog.ARM64, keyReleaseOther, keyReleaseArm64, false},
		{catalog.OtherOS, catalog.ARM, keyReleaseOther, keyReleaseOther, true},
		{catalog.Android, catalog.ARM, keyReleaseLinux, keyReleaseOther, false},
		{catalog.Android, catalog.ARM, keyReleaseOther, keyReleaseArm64, false},
		{catalog.Mac, catalog.Universal, keyReleaseDarwin, keyReleaseAmd64, true},
		{catalog.AnyOS, catalog.AnyArch, keyReleaseWindows, keyReleaseArm64, true},
	} {
		if marketTabMatch(tc.platform, tc.arch, tc.system, tc.cpu) != tc.want {
			t.Error(tc)
		}
	}
}

func checkMarketCardClicks(t *testing.T, tt *ui.Tester, v *desktopShell, p catalog.Package) {
	t.Helper()
	panel := v.market.anchors[-p.Repository.NumericID()].Bounds()
	name := categoryPoint(t, tt, p.Name)
	icon := ui.Point{X: panel.X + testDIP36, Y: panel.Y + testDIP36}
	repository, found := tt.AccessByRole(ui.RoleText, marketRepo(p))
	if !found {
		t.Fatal(marketRepo(p))
	}
	repo := repository.Bounds.Center()
	bookmark, ok := tt.Find(v.tr(keyMarketSave)())
	if !ok {
		t.Fatal(keyMarketSave)
	}
	blank := ui.Point{X: bookmark.X - testDIP10, Y: name.Y}
	for _, pt := range []ui.Point{panel.Center(), repo, blank, categoryPoint(t, tt, p.Description), categoryPoint(t, tt, v.tr(keyMarketPublishedTime)())} {
		tt.MoveTo(pt)
		tt.Frame()
		want := s.CursorDefault
		if pt == repo {
			want = s.CursorText
		}
		if tt.Cursor() != want {
			t.Fatal(msgUnexpectedButtonCursor, pt, tt.Cursor())
		}
		for _, count := range []int{singleItem, sampleCount2} {
			tt.ClickCount(pt, count)
			tt.Frame()
			if v.market.item.Peek() != nil {
				t.Fatal(p.Name, pt, count)
			}
		}
	}
	for _, pt := range []ui.Point{name, icon, categoryPoint(t, tt, v.tr(keyAppDetails)())} {
		tt.MoveTo(pt)
		tt.Frame()
		want := s.CursorDefault
		if pt == name {
			want = s.CursorPointer
		}
		if tt.Cursor() != want {
			t.Fatal(msgUnexpectedButtonCursor, pt, tt.Cursor())
		}
		tt.ClickAt(pt)
		tt.Frame()
		if v.market.item.Peek() == nil {
			t.Fatal(p.Name, pt)
		}
		click(t, tt, v.tr(keyMarketBack)())
	}
	if err := tt.Focus(p.Name); err != nil {
		t.Fatal(err)
	}
	tt.Key(noModifiers, ui.KeyEnter)
	tt.Frame()
	if v.market.item.Peek() == nil {
		t.Fatal(msgKeyboardActivationLost)
	}
	click(t, tt, v.tr(keyMarketBack)())
}

func checkMarketActions(t *testing.T, tt *ui.Tester, v *desktopShell, item *app.CatalogItem) {
	t.Helper()
	download := v.tr(keyMarketDownload)()
	btn, ok := tt.Find(download)
	info, hasInfo := tt.Find(v.tr(keyAppDetails)())
	published, err := time.Parse(time.RFC3339, item.Display.Release.Published)
	if err != nil {
		t.Fatal(err)
	}
	title, hasTitle := tt.Find(v.tr(keyMarketPublishedTime)())
	stamp, hasTime := tt.Find(published.Local().Format(monthTimeLayout))
	if !ok || !hasInfo || !hasTitle || !hasTime || btn.H != info.H || btn.X+btn.W > info.X ||
		max(title.X+title.W, stamp.X+stamp.W) >= btn.X || title.Center().Y < btn.Y ||
		title.Center().Y >= stamp.Center().Y || stamp.Center().Y > btn.Y+btn.H {
		t.Fatal(btn, info, title, stamp)
	}
	// Compare the overall tint, independent of font smoothing or exact RGB.
	blue := func() int {
		tt.Frame()
		tt.Advance(time.Second)
		img := tt.Image()
		scale := float32(img.Bounds().Dx()) / v.viewport.Peek().Width
		var sum, count int
		for y := int(btn.Y * scale); y < int((btn.Y+btn.H)*scale); y++ {
			for x := int(btn.X * scale); x < int((btn.X+btn.W)*scale); x++ {
				c := img.RGBAAt(x, y)
				sum += int(c.B) - int(c.R)
				count++
			}
		}
		return sum / count
	}
	idle := blue()
	if err := tt.Hover(item.Package.Name); err != nil {
		t.Fatal(err)
	}
	hover := blue()
	tt.MoveTo(ui.Point{})
	rest := blue()
	if err := tt.Focus(download); err != nil {
		t.Fatal(err)
	}
	focus := blue()
	if hover <= idle || focus <= rest || rest != idle {
		t.Fatal(idle, hover, rest, focus)
	}
}

func TestCatalogViews(t *testing.T) {
	raw, e := os.ReadFile(catalogSample)
	if e != nil {
		t.Fatal(e)
	}
	var c catalog.Catalog
	if e = json.Unmarshal(raw, &c); e != nil {
		t.Fatal(e)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		if dark {
			v.language.Set(languageEnglish)
			tt.Resize(testDIP820, testDIP600)
			tt.SetScale(testRatio1p5)
		}
		v.page.Set(pageMarket)
		d := v.market
		capture := func(name string) {
			tt.Frame()
			tt.Frame()
			if root := os.Getenv(testStitchPreview); root != emptyString {
				savePreview(t, filepath.Join(root, name+hyphen+v.language.Peek()+extPng), tt.Image())
			}
		}
		capture(catalogSmall)
		view := &app.CatalogView{Source: c.Source, Binding: store.CatalogSource{ID: singleItem, Enabled: true, Revision: catalogRevision, Name: github.ProjectCatalog}}
		d.view.Set(view)
		tt.Frame()
		if !tt.HasText(v.tr(catEmpty)()) {
			t.Fatal(catEmpty)
		}
		next := *view
		for n := range catalogCopies {
			p := c.Packages[firstIndex]
			p.ID = fmt.Sprintf(catalogRow, p.ID, n)
			p.Name = fmt.Sprintf(catalogRow, p.Name, n)
			next.Items = append(next.Items, app.CatalogItem{Package: p, Display: c.Display[firstIndex]})
		}
		stars := int64(sampleID123)
		next.Items[secondIndex].Market.Language = testGo
		next.Items[thirdIndex].Market.Stars = &stars
		next.Items[fourthIndex].Market = catalog.MarketApp{Stars: &stars, Language: testGo}
		d.view.Set(&next)
		capture(catalogFull)
		first := next.Items[firstIndex]
		start, ok := tt.Find(first.Package.Name)
		if !ok {
			t.Fatal(first.Package.Name)
		}
		tt.Scroll(ui.Point{X: testDIP520, Y: testDIP410}, testDIP0, testDIP920)
		tt.Frame()
		tt.Frame()
		if r, ok := tt.Find(first.Package.Name); ok && r.Y >= start.Y {
			t.Fatal(first.Package.Name, start, r)
		}
		var visible string
		var before ui.Rect
		for _, row := range next.Items {
			if r, ok := tt.Find(row.Package.Name); ok && r.Y > testDIP220 && r.Y < testDIP520 {
				visible, before = row.Package.Name, r
				break
			}
		}
		if visible == emptyString || visible == first.Package.Name {
			t.Fatal(visible)
		}
		click(t, tt, visible)
		if d.item.Peek() == nil || d.item.Peek().Package.Name != visible {
			t.Fatal(visible)
		}
		click(t, tt, v.tr(keyMarketBack)())
		if after, ok := tt.Find(visible); !ok || after.Y != before.Y {
			t.Fatal(visible, before, after)
		}
		click(t, tt, v.tr(keyMarketSearch)())
		tt.Type(first.Package.Name)
		tt.Frame()
		click(t, tt, first.Package.Name)
		capture(catalogDetail)
		if tt.HasText(removedRulesZh) || tt.HasText(removedRulesEn) {
			t.Fatal(tt.Texts())
		}
		if tt.HasText(removedMatchesZh) || tt.HasText(removedAllFilesZh) || tt.HasText(removedMatchesEn) || tt.HasText(removedAllFilesEn) {
			t.Fatal(tt.Texts())
		}
		if !tt.HasText(v.tr(catLive)()) {
			t.Fatal(catLive)
		}
		click(t, tt, v.tr(keyMarketBack)())
		if d.query.Peek() != first.Package.Name || d.item.Peek() != nil {
			t.Fatal(keyMarketSearch)
		}
		d.item.Set(&first)
		d.update(&next)
		if d.item.Peek() != &first {
			t.Fatal(catStale)
		}
		modified := first
		modified.Package.Name = catalogChoice
		fresh := *view
		fresh.Items = []app.CatalogItem{modified}
		d.update(&fresh)
		tt.Frame()
		if d.item.Peek().Package.Name != catalogChoice {
			t.Fatal(catalogChoice)
		}
		d.category.Set(catalogSmall)
		d.update(view)
		tt.Frame()
		if d.item.Peek() != nil || d.category.Peek() != emptyString || !tt.HasText(v.tr(catStale)()) {
			t.Fatal(catStale)
		}
		d.update(&next)
		d.query.Set(catalogSmall)
		tt.Frame()
		if !tt.HasText(v.tr(catNone)()) {
			t.Fatal(catNone)
		}
		d.view.Set(nil)
		tt.Frame()
		if !tt.HasText(v.tr(catEmpty)()) {
			t.Fatal(catEmpty)
		}
	}
}

const (
	sharedCardPreview   = "shared-library-card"
	sharedDetailPreview = "shared-library-detail"
	sharedMarketPreview = "shared-market-card"
)

func TestLibraryBatchRetryKeepsDisplayedRevision(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	a, ctx := v.app, v.ctx
	prefs := a.Preferences()
	prefs.Directory = t.TempDir()
	if err := a.Save(ctx, prefs); err != nil {
		t.Fatal(err)
	}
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
	view, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := view.Items[firstIndex].Package
	cards := []library.Card{{Entry: store.Entry{RepositoryID: p.Repository.NumericID(), Repo: marketRepo(p)}}}
	if err := a.ShareMarketSnapshots(ctx, &view, cards, false); err != nil {
		t.Fatal(err)
	}
	r := cards[firstIndex].DisplayRelease()
	asset := r.Assets[firstIndex]
	archive := sourceArchives(r)[firstIndex].Asset
	picks := []downloader.Selection{
		{Resource: v.releaseResource(r, asset), Name: asset.Name},
		{Resource: v.releaseResource(r, archive), Name: archive.Name},
	}
	// The displayed commit went stale before the library got its next update.
	stale := view
	stale.Binding.Commit = testA
	v.cardView = &stale
	v.resume = func(id string) { t.Error(id) }
	v.downloadBatch = func(items []downloader.Selection) { v.enqueueDownloads(items, v.navigation, v.cardView) }
	v.downloadBatch(picks)
	tt.Frame()
	v.cardView = &view
	click(t, tt, v.tr(keyRetryFailedItems)())
	if tasks := a.Downloads.Tasks(); len(tasks) != emptyCount || !tt.HasText(v.tr(catStale)()) {
		t.Fatal(tasks, tt.Texts())
	}
}

func libraryMarketFixture(t *testing.T) (*app.App, *app.CatalogView) {
	t.Helper()
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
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
	view, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return a, &view
}

func TestLibraryBookmarkDisplaysMarketVersionWithPreviewsEnabled(t *testing.T) {
	ctx := t.Context()
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	prefs := v.prefs.Peek()
	prefs.Library.IncludePrereleases = true
	v.prefs.Set(prefs)
	v.market.view.Set(view)
	if err := a.AddMarketApp(ctx, v.market.choice(item)); err != nil {
		t.Fatal(err)
	}
	cards, err := a.Library.Cards(ctx, prefs.Library)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ShareMarketSnapshots(ctx, view, cards, prefs.Library.IncludePrereleases); err != nil {
		t.Fatal(err)
	}
	v.cardView = view
	library.IndexTargets(cards, nil, v.language.Peek())
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	if !tt.HasExactText(item.Display.Release.Tag) || !tt.HasExactText(v.tr(keyTaskVersion)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keySeeVersions)())
	if !slices.ContainsFunc(cards[firstIndex].DisplayRelease().Assets, func(file github.Asset) bool {
		return tt.HasText(file.Name)
	}) {
		t.Fatal(tt.Texts())
	}
}

func TestLibraryUsesMarketSnapshot(t *testing.T) {
	ctx := t.Context()
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	p, h := item.Package, item.Display.Release
	repo := marketRepo(p)
	// Successful download without an earlier repository or release lookup.
	card := library.Card{Entry: store.Entry{ID: sampleID1, RepositoryID: p.Repository.NumericID(), Repo: repo,
		Tracking: true, History: []store.History{{Tag: h.Tag}}}, State: keyUnknownVersion}
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.page.Set(pageLibrary)
	v.market.view.Set(view)
	cards := []library.Card{card}
	if err := a.ShareMarketSnapshots(ctx, view, cards, false); err != nil {
		t.Fatal(err)
	}
	v.cardView = view
	library.IndexTargets(cards, nil, v.language.Peek())
	v.cards.Set(cards)
	tt.Frame()
	menuPreview(t, tt, sharedCardPreview)
	if !tt.HasExactText(p.Name) || !tt.HasExactText(p.Description) || !tt.HasExactText(v.market.marketCategory(p)) ||
		!tt.HasExactText(v.tr(keyDownloadedLatest)()) || tt.HasExactText(v.tr(keyLibrarySame)()) ||
		tt.HasExactText(v.tr(keyMarketPublishedTime)()) || tt.HasExactText(v.tr(keyMarketSnapshot)()) {
		t.Fatal(tt.Texts())
	}
	v.market.view.Set(nil)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyUnknownVersion)()) || tt.HasExactText(v.tr(keyDownloadedLatest)()) {
		t.Fatal(tt.Texts())
	}
	v.market.view.Set(view)
	tt.Frame()
	click(t, tt, v.tr(keySeeVersions)())
	if !tt.HasText(item.Display.Profiles[firstIndex].Assets[firstIndex].Name) || tt.HasText(v.tr(keyMarketSnapshot)()) ||
		tt.HasText(removedRulesZh) || !tt.HasExactText(v.tr(keyReleaseSources)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, sharedDetailPreview)
	prefs := a.Preferences()
	prefs.Directory = t.TempDir()
	if err := a.Save(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	a.Library.Icons = library.NewIcons(a.Store, &marketIconFixture{}, t.TempDir())
	v.app, v.ctx = a, ctx
	v.background = func(f func()) { f() }
	v.post = v.background
	v.report = func(err error) { t.Fatal(err) }
	var launched string
	v.resume = func(id string) { launched = id }
	v.download = func(resource downloader.Resource, name string) {
		v.enqueueDownloads([]downloader.Selection{{Resource: resource, Name: name}}, v.navigation, v.cardView)
	}
	click(t, tt, v.tr(keyDownload)())
	tasks := a.Downloads.Tasks()
	if v.market.quick.Peek() != nil || v.page.Peek() != pageLibrary || len(tasks) != singleItem ||
		tasks[firstIndex].ID != launched || tasks[firstIndex].CatalogOrigin == emptyString ||
		tasks[firstIndex].Resource.Tag != h.Tag || filepath.Dir(tasks[firstIndex].Path) != prefs.Directory {
		t.Fatal(tt.Texts(), tasks)
	}
	// Reopening the queue restores the unstarted task as paused.
	a.Downloads.Shutdown()
	var err error
	a.Downloads, err = downloader.New(ctx, a.Store, a.Network)
	if err != nil {
		t.Fatal(err)
	}
	v.tasks.Set(a.Downloads.Tasks())
	tt.Frame()
	launched = emptyString
	click(t, tt, v.tr(keyResume)())
	if launched != tasks[firstIndex].ID {
		t.Fatal(launched)
	}
	// A withdrawal can arrive while this inspector still displays the snapshot.
	r := cards[firstIndex].DisplayRelease()
	if err := a.GitHub.WithdrawRelease(ctx, r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
		t.Fatal(err)
	}
	launched = emptyString
	var reported error
	report := v.report
	v.report = func(err error) { reported = err }
	click(t, tt, v.tr(keyResume)())
	if launched != emptyString || !errors.Is(reported, github.ErrReleaseWithdrawn) {
		t.Fatal(launched, reported)
	}
	tasks[firstIndex].State = downloader.StateFailed
	v.tasks.Set(tasks)
	tt.Frame()
	reported = nil
	click(t, tt, v.tr(keyAssetRetry)())
	if launched != emptyString || !errors.Is(reported, github.ErrReleaseWithdrawn) {
		t.Fatal(launched, reported)
	}
	v.report = report
	click(t, tt, v.tr(keyDismiss)())
	click(t, tt, v.tr(keyReleaseWindows)())
	if len(v.categories.filtered()) != singleItem {
		t.Fatal(tt.Texts())
	}
	v.categories.list.Set([]store.Category{{ID: sampleID1, Name: sampleDev}})
	card.CategoryID = sampleID1
	card.Latest = github.Release{RepositoryID: card.RepositoryID, ID: sampleID2, Tag: testV2, PublishedAt: time.Now(),
		Assets: []github.Asset{{Name: conditionMacArm}}}
	card.Checked = card.Latest.PublishedAt
	v.cards.Set([]library.Card{card})
	v.categories.clearSearch()
	tt.Frame()
	if tt.HasExactText(v.market.marketCategory(p)) || !tt.HasExactText(testV2) || tt.HasExactText(v.tr(keyMarketSnapshot)()) {
		t.Fatal(tt.Texts())
	}
	v.page.Set(pageMarket)
	tt.Frame()
	menuPreview(t, tt, sharedMarketPreview)
	if !tt.HasExactText(testV2) || !tt.HasExactText(card.Latest.PublishedAt.Local().Format(monthTimeLayout)) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseWindows)())
	if tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseDarwin)())
	if !tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}
	v.page.Set(pageLibrary)
	v.market.view.Set(nil)
	tt.Frame()
	if tt.HasExactText(p.Description) || !tt.HasExactText(testV2) {
		t.Fatal(tt.Texts())
	}
}

func TestCompactMarketFollowsChannel(t *testing.T) {
	_, view := libraryMarketFixture(t)
	i := &view.Items[firstIndex]
	i.Display.Release.Tag = testV200
	r, err := i.SnapshotComparison()
	if err != nil {
		t.Fatal(err)
	}
	c := library.Card{Entry: store.Entry{RepositoryID: i.Package.Repository.NumericID(), Repo: marketRepo(i.Package), History: []store.History{
		{Tag: testV300, Prerelease: true, ReleaseID: r.ID + sampleID1}, {Tag: testV1, ReleaseID: r.ID + sampleID2},
	}}, Latest: github.Release{Tag: r.Tag}}
	d := &catalogUI{}
	for _, live := range []bool{false, true} {
		if live {
			c.Latest.ID = r.ID
			d.live = map[string]*marketRelease{i.Package.ID: {plan: &app.CatalogPlan{ReleaseID: r.ID, CheckedAt: time.Now()}}}
		}
		i.Package.Policy.Channel = catalog.Stable
		if got := d.marketReleaseState(i, c); got != keyUpdateAvailable {
			t.Error(live, got)
		}
		i.Package.Policy.Channel = catalog.Mixed
		if got := d.marketReleaseState(i, c); got != keyDifferentVersion {
			t.Error(live, got)
		}
	}
}

func TestCompactMarketReleaseIdentity(t *testing.T) {
	_, view := libraryMarketFixture(t)
	i := &view.Items[firstIndex]
	d := &catalogUI{}
	r, err := i.SnapshotComparison()
	if err != nil || r.ID == unsetID || r.Assets != nil {
		t.Fatal(err, r)
	}
	h := store.History{ReleaseID: r.ID + indexStep, Tag: r.Tag, AssetID: sampleID1}
	card := library.Card{Entry: store.Entry{Repo: marketRepo(i.Package), RepositoryID: i.Package.Repository.NumericID(), History: []store.History{h}}, Latest: github.Release{Tag: r.Tag}}
	if got := d.marketReleaseState(i, card); got != keyDifferentVersion {
		t.Fatal(got)
	}
	card.History[firstIndex].ReleaseID = r.ID
	if got := d.marketReleaseState(i, card); got != keyDownloadedLatest {
		t.Fatal(got)
	}
	sample := i.Display.Profiles[firstIndex].Assets[firstIndex]
	i.Market.Assets = []catalog.Asset{{ID: sample.ID, Name: sample.Name, Size: sample.Size}}
	r, err = i.SnapshotComparison()
	if err != nil || len(r.Assets) != singleItem {
		t.Fatal(err, r)
	}
	card.History[firstIndex].AssetID = r.Assets[firstIndex].ID + indexStep
	if got := d.marketReleaseState(i, card); got != keyCardAssetChanged {
		t.Fatal(got)
	}
	card.History[firstIndex].AssetID = r.Assets[firstIndex].ID
	if got := d.marketReleaseState(i, card); got != keyDownloadedLatest {
		t.Fatal(got)
	}
	i.Display.Release = nil
	if got := d.marketReleaseState(i, card); got != keyUnknownVersion {
		t.Fatal(got)
	}
	card.Latest.ID = r.ID
	plan := &app.CatalogPlan{ReleaseID: r.ID, CheckedAt: time.Now()}
	d.live = map[string]*marketRelease{i.Package.ID: {plan: plan}}
	if got := d.marketReleaseState(i, card); got != keyCardAssetChanged {
		t.Fatal(got)
	}
	plan.Files = []app.CatalogFile{{Asset: r.Assets[firstIndex]}}
	if got := d.marketReleaseState(i, card); got != keyDownloadedLatest {
		t.Fatal(got)
	}
}

func TestCompactMarketLockedSubset(t *testing.T) {
	_, view := libraryMarketFixture(t)
	i := &view.Items[firstIndex]
	sample := i.Display.Profiles[firstIndex].Assets[firstIndex]
	head := i.Display.Release
	lock := catalog.Asset{ID: sample.ID, Name: sample.Name, Size: sample.Size}
	i.Package.Policy = catalog.Policy{Mode: catalog.Pinned, ID: head.ID, Tag: head.Tag, Locked: []catalog.Asset{lock}}
	r, err := i.SnapshotComparison()
	if err != nil {
		t.Fatal(err)
	}
	d := &catalogUI{}
	h := store.History{ReleaseID: r.ID, Tag: r.Tag, AssetID: sampleID1}
	card := library.Card{Entry: store.Entry{Repo: marketRepo(i.Package), RepositoryID: i.Package.Repository.NumericID(), History: []store.History{h}}, Latest: github.Release{Tag: r.Tag}}
	if got := d.marketReleaseState(i, card); got != keyDownloadedLatest {
		t.Error(got)
	}
	i.Market.Assets = []catalog.Asset{lock, {ID: fmt.Sprint(sampleID1), Name: testLinuxX64Zip, Size: sampleBytes100}}
	if got := d.marketReleaseState(i, card); got != keyDownloadedLatest {
		t.Error(got)
	}
	card.Latest.ID = r.ID
	plan := &app.CatalogPlan{ReleaseID: r.ID, CheckedAt: time.Now(), Files: []app.CatalogFile{{Asset: github.Asset{ID: sampleID2, Name: sample.Name}}}}
	d.live = map[string]*marketRelease{i.Package.ID: {plan: plan}}
	if got := d.marketReleaseState(i, card); got != keyDownloadedLatest {
		t.Error(got)
	}

	// A missing, unlisted file tells us nothing, but a matching file
	// still has authoritative update metadata.
	plan.Files[firstIndex].Asset.UpdatedAt = testV2
	card.History = append(card.History, store.History{ReleaseID: r.ID, Tag: r.Tag, AssetID: sampleID2, UpdatedAt: testV1})
	if got := d.marketReleaseState(i, card); got != keyCardAssetChanged {
		t.Error(got)
	}
}

func TestCompactMarketUsesProfileSize(t *testing.T) {
	profile := catalog.Profile{ID: testGenericTarget, OS: catalog.Platform(runtime.GOOS), Arch: catalog.Architecture(runtime.GOARCH), Rules: []assetmatch.Rule{{ID: testGenericTarget, Enabled: true, Policy: assetmatch.All, Extension: zipFormat}}}
	i := &app.CatalogItem{Package: catalog.Package{Profiles: []catalog.Profile{profile}}}
	r := github.Release{ID: sampleID1, RepositoryID: sampleID42, Tag: testV1, Assets: []github.Asset{{ID: sampleID1, Name: testWindowsX64Exe, Size: sampleBytes2}, {ID: sampleID2, Name: testAppZip, Size: sampleBytes100}}}
	tracked := &trackedMarketRelease{release: r}
	if err := tracked.matched.matchFiles(t.Context(), i.Package, r); err != nil {
		t.Fatal(err)
	}
	d := catalogUI{tracked: map[*app.CatalogItem]*trackedMarketRelease{i: tracked}, published: func() map[int64]*app.CatalogItem { return map[int64]*app.CatalogItem{r.RepositoryID: i} }}
	if got := d.cardRelease(i, r).installer().Size; got != sampleBytes100 {
		t.Fatal(got, tracked.matched.files)
	}
	r.ID++
	if got := d.cardRelease(i, r).installer().Size; got != emptyCount {
		t.Fatal(got)
	}
}

func TestMarketCardStateAcrossDensities(t *testing.T) {
	_, view := libraryMarketFixture(t)
	_, v := shellWithTheme(t, false)
	i := &view.Items[firstIndex]
	i.Package.Policy.Channel = catalog.Stable
	r, err := i.SnapshotComparison()
	if err != nil {
		t.Fatal(err)
	}
	c := library.Card{Entry: store.Entry{RepositoryID: i.Package.Repository.NumericID(), Repo: marketRepo(i.Package), History: []store.History{{ReleaseID: r.ID, Tag: r.Tag}}}, State: keyCardAssetChanged}
	for _, compact := range []bool{false, true} {
		p := v.prefs.Peek()
		p.CompactMarket = compact
		p.Library.IncludePrereleases = true
		v.prefs.Set(p)
		data := v.market.marketCardData(i, &c)
		if data.State != keyDownloadedLatest || gridCardProblem(data) != emptyString {
			t.Error(compact, data.State, gridCardProblem(data))
		}
	}
}
