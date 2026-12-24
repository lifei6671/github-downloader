package ui

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	fixtureSearchEndpoint       = "/search/repositories"
	fixtureProjectParent        = "/repos/Org/tool"
	fixtureProjectReleases      = fixtureProjectParent + "/releases"
	fixtureProjectLatest        = fixtureProjectReleases + "/latest"
	fixtureProjectTag           = fixtureProjectReleases + "/tags/v1"
	fixtureProjectPath          = "Org/tool"
	fixtureLocalProjectPath     = "Org/tool-%02d"
	fixtureProjectResults       = `{"total_count":2,"incomplete_results":false,"items":[{"id":42,"owner":{"login":"Org"},"name":"tool","full_name":"Org/tool","description":"A desktop tool for organizing local applications","language":"Go","private":false,"stargazers_count":3420,"pushed_at":"2026-12-20T00:00:00Z"},{"id":43,"owner":{"login":"AnotherOwner"},"name":"tool","full_name":"AnotherOwner/tool","description":"Command line tools","private":false,"archived":true}]}`
	fixtureProjectIdentity      = `{"id":42,"full_name":"Org/tool","private":false}`
	fixtureProjectPreview       = `{"id":3,"tag_name":"v1","published_at":"2026-12-14T11:00:00Z","body":"v1","prerelease":true,"assets":[]}`
	fixtureProjectVersions      = "[" + fixtureProjectPreview + "]"
	fixtureProjectEmptyVersions = "[]"
	fixtureNoReleaseImage       = "query-no-release"
	fixtureProjectStable        = `{"id":4,"tag_name":"v2","published_at":"2026-12-21T11:00:00Z","body":"Release v2","assets":[{"id":5,"name":"tool-windows-x64.zip","size":2048,"browser_download_url":"https://github.com/Org/tool/releases/download/v2/tool-windows-x64.zip"}]}`
	fixtureStableImage          = "project-stable"
	fixtureFooterImage          = "project-footer-"
	fixtureFooterHover          = "project-footer-hover-"
	fixtureLoadingImage         = "project-wave-"
	fixtureSearchingImage       = "project-searching"
	fixtureLocalBusyImage       = "project-local-searching"
	fixtureProjectFile          = "tool-windows-x64.zip"
	fixtureProjectImage         = "project-query-"
	fixturePickerImage          = "project-versions-"
	fixtureDetailImage          = "project-detail-"
	fixturePageOne              = "page=1"
	fixturePageTwo              = "page=2"
	fixtureLiteralTerm          = "test-tool"
	fixtureSearchParam          = "q"
	fixtureNextLink             = "Link"
	fixtureNextRelation         = `>; rel="next"`
	fixtureLinkStart            = "<"
	fixtureLastResults          = `{"total_count":3,"incomplete_results":false,"items":[{"id":44,"owner":{"login":"Third"},"name":"tool","full_name":"Third/tool","private":false}]}`
)

const exactResultPreview = "project-exact-"

func TestExactProjectResult(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := shellWithTheme(t, lang == languageEnglish)
			tt.SetReduceMotion(true)
			v.language.Set(lang)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
			}
			q, err := github.Parse(projectExamplePowerToys)
			if err != nil {
				t.Fatal(err)
			}
			r := github.Release{Owner: q.Owner, Repo: q.Repo, Tag: testV2, PublishedAt: time.Now(), Provider: sourceOfficialAPI, Body: testFixes2,
				Assets: []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes100}}}
			var queries int
			v.query = func(input string) {
				queries++
				v.acceptQuery(v.input.Peek(), input, r)
			}
			v.queryRelease(projectExamplePowerToys)
			tt.Frame()
			tt.Frame()
			if !tt.HasExactText(v.tr(keyProjectHeading)()) || !tt.HasExactText(v.tr(keyProjectSingle)()) ||
				!tt.HasExactText(v.tr(keyProjectView)()) || tt.HasText(testWinX64Zip) || tt.HasText(v.tr(keyReleaseVersions)()) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, exactResultPreview+lang)
			var opened string
			v.openPolicy = func(url string) { opened = url }
			click(t, tt, projectExamplePowerToys)
			if opened != githubBaseURL+projectExamplePowerToys || v.projects.exactOpen.Peek() {
				t.Fatal(opened, tt.Texts())
			}
			click(t, tt, v.tr(keyProjectView)())
			if queries != singleItem || !tt.HasExactText(testWinX64Zip) || !tt.HasExactText(v.tr(keyReleaseNotes)()) || v.page.Peek() != pageRelease {
				t.Fatal(queries, tt.Texts())
			}
			menuPreview(t, tt, exactResultPreview+keyReleaseAssets+hyphen+lang)
			r.Tag = testOlderRelease
			r.Assets = []github.Asset{{ID: sampleID2, Name: testLinuxX64Zip, Size: sampleBytes100}}
			tagURL := releaseURL(r)
			v.acceptQuery(v.input.Peek(), tagURL, r)
			tt.Frame()
			if !v.projects.exactOpen.Peek() || v.input.Peek() != tagURL || !tt.HasExactText(testLinuxX64Zip) || tt.HasExactText(testWinX64Zip) {
				t.Fatal(v.input.Peek(), tt.Texts())
			}
			tt.KeyPress(noModifiers, ui.KeyEscape)
			tt.Frame()
			if v.projects.exactOpen.Peek() || !tt.HasExactText(v.tr(keyProjectView)()) || !tt.HasText(testOlderRelease) || tt.HasText(testLinuxX64Zip) {
				t.Fatal(tt.Texts())
			}
			v.input.Set(projectExamplePowerToys)
			tt.Frame()
			if tt.HasExactText(v.tr(keyProjectView)()) {
				t.Fatal(tt.Texts())
			}
			v.input.Set(tagURL)
			tt.Frame()
			click(t, tt, v.tr(keyProjectView)())
			if queries != singleItem || !tt.HasExactText(testLinuxX64Zip) {
				t.Fatal(queries, tt.Texts())
			}
		})
	}
}

func TestProjectSearchResultHeader(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			tt.Resize(testDIP820, testDIP600)
			v.input.Set(testTool)
			tt.Advance(time.Second)
			p := v.projects
			p.pages = []github.SearchPage{{Total: sampleID123, Items: []github.SearchResult{{ID: sampleID42, Owner: testProjectOwner, Repo: testTool, Language: projectLanguageRust, Description: testProjectDesc}}}}
			p.merge()
			tt.Frame()
			tt.Frame()
			count := fmt.Sprintf(v.tr(keyProjectOnline)(), sampleID123)
			if !tt.HasText(count) || !tt.HasText(v.tr(keyProjectHeading)()) || tt.HasText(v.tr(keyRefreshPage)()) || !tt.HasText(ui.ShortcutText(ui.Cmd, ui.KeyK)) {
				t.Fatal(tt.Texts())
			}
			p.list.buttons[sampleID42].Focus()
			tt.Frame()
			tt.KeyPress(ui.Cmd, ui.KeyK)
			tt.Frame()
			if !p.field.Focused() || v.input.Peek() != testTool || p.loading.Peek() != emptyCount {
				t.Fatal(tt.Texts(), p.field.Focused())
			}
			tt.Type(projectNoHitsKeyword)
			tt.Frame()
			if v.input.Peek() != projectNoHitsKeyword {
				t.Fatal(v.input.Peek())
			}
			tt.KeyPress(ui.Cmd, ui.KeyK)
			tt.Type(testTool)
			tt.Frame()
			if v.input.Peek() != testTool || p.loading.Peek() != emptyCount {
				t.Fatal(v.input.Peek(), p.loading.Peek())
			}
		})
	}
}

func TestProjectSearchScrollToLoadMore(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) { checkProjectFooter(t, lang) })
	}
}

func checkProjectFooter(t *testing.T, lang string) {
	t.Helper()
	tt, v := projectFixture(t, lang)
	tt.Resize(testDIP820, testDIP600)
	v.input.Set(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	p := v.projects
	rows := make([]github.SearchResult, github.SearchPageSize)
	for i := range rows {
		rows[i] = github.SearchResult{ID: int64(i + indexStep), Owner: testProjectOwner, Repo: fmt.Sprintf(testProjectName, i), Description: testProjectDesc}
	}
	p.pages = []github.SearchPage{{Items: rows, More: true}}
	p.merge()
	tt.Frame()
	tt.Frame()
	more := v.tr(keyProjectMore)()
	scroll := p.list.scroll
	if tt.HasText(more) || scroll.MaxY() <= dip0 {
		t.Fatal(scroll.MaxY(), tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.RawQuery, fixturePageTwo) {
			t.Fatal(r.URL)
		}
		return projectResponse(http.StatusOK, fixtureLastResults), nil
	})
	var jobs []func()
	v.background = func(fn func()) { jobs = append(jobs, fn) }
	tt.Scroll(p.list.buttons[sampleID1].LayoutBounds().Center(), dip0, scroll.MaxY())
	tt.Advance(time.Second)
	tt.Frame()
	button, ok := tt.Find(more)
	last := p.list.buttons[github.SearchPageSize].LayoutBounds()
	distance := button.Center().Y - last.Center().Y - projectRowHeight/centerDivisor
	if !ok || len(jobs) != emptyCount || button.Y <= last.Y+last.H || distance > dip32 {
		t.Fatal(button, scroll.Y(), scroll.MaxY(), len(jobs), tt.Texts())
	}
	menuPreview(t, tt, fixtureFooterImage+lang)
	before := scroll.Y()
	tt.SetReduceMotion(false)
	if err := tt.Hover(more); err != nil {
		t.Fatal(err)
	}
	tt.Advance(buttonTiming.Duration)
	tt.Frame()
	if hovered, found := tt.Find(more); !found || hovered != button || scroll.Y() != before {
		t.Fatal(button, hovered, scroll.Y(), before)
	}
	menuPreview(t, tt, fixtureFooterHover+lang)
	click(t, tt, more)
	tt.Advance(projectWaveLag)
	tt.Frame()
	menuPreview(t, tt, fixtureLoadingImage+lang)
	if during := p.list.buttons[github.SearchPageSize].LayoutBounds(); during.Y != last.Y || tt.HasText(v.tr(keyProjectCancel)()) {
		t.Fatal(last, during, tt.Texts())
	}
	tt.ClickAt(button.Center())
	tt.Frame()
	if len(jobs) != singleItem || p.loading.Peek() != wantCount2 {
		t.Fatal(len(jobs), tt.Texts())
	}
	tt.SetReduceMotion(true)
	tt.Frame()
	if !tt.HasText(v.tr(keyProjectLoading)()) {
		t.Fatal(tt.Texts())
	}
	tt.Advance(searchSlowAfter)
	tt.Frame()
	if !tt.HasText(v.tr(keyProjectCancel)()) || !tt.HasText(v.tr(keyProjectHeading)()) || tt.HasText(v.tr(keyProjectWorking)()) {
		t.Fatal(tt.Texts())
	}
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	jobs[firstIndex]()
	tt.Frame()
	if p.loading.Peek() != emptyCount || !tt.HasText(more) || len(p.matches.Peek().Items) != len(rows) || scroll.Y() != before {
		t.Fatal(before, scroll.Y(), tt.Texts())
	}
	click(t, tt, more)
	if len(jobs) != wantCount2 {
		t.Fatal(len(jobs))
	}
	jobs[indexStep]()
	tt.Advance(time.Second)
	tt.Frame()
	// Replacing the compact footer changes MyGo's height estimate for
	// unmeasured rows. The last visible card must stay at the same position.
	after := p.list.buttons[github.SearchPageSize].LayoutBounds()
	if after != last || tt.HasText(more) || len(p.matches.Peek().Items) != len(rows)+singleItem || p.loading.Peek() != emptyCount {
		t.Fatal(last, after, tt.Texts())
	}
}

func TestProjectSearchPageRetryAndStaleSelection(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	attempts := emptyCount
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureSearchEndpoint:
			if strings.Contains(r.URL.RawQuery, fixturePageOne) {
				res := projectResponse(http.StatusOK, fixtureProjectResults)
				next := strings.ReplaceAll(r.URL.String(), fixturePageOne, fixturePageTwo)
				res.Header.Set(fixtureNextLink, fixtureLinkStart+next+fixtureNextRelation)
				return res, nil
			}
			attempts++
			if attempts == singleItem {
				return nil, network.ErrBudget
			}
			return projectResponse(http.StatusOK, fixtureLastResults), nil
		case fixtureProjectParent:
			return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
		case fixtureProjectLatest:
			return projectResponse(http.StatusOK, fixtureProjectPreview), nil
		}
		return nil, github.ErrSearchResponse
	})
	v.input.Set(testTool)
	tt.Frame()
	click(t, tt, v.tr(keyCatSearch)())
	click(t, tt, v.tr(keyProjectMore)())
	p := v.projects
	if p.retry.Peek() != wantCount2 || len(p.matches.Peek().Items) != wantCount2 {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	if attempts != wantCount2 || len(p.pages) != wantCount2 || len(p.matches.Peek().Items) != wantCount3 {
		t.Fatal(attempts, tt.Texts())
	}
	var pending []func()
	v.post = func(fn func()) { pending = append(pending, fn) }
	tt.ClickAt(p.list.buttons[sampleID42].LayoutBounds().Center())
	tt.Frame()
	if len(pending) != singleItem || p.choosing.Peek() != sampleID42 || tt.HasText(v.tr(keyCancel)()) {
		t.Fatal(len(pending), p.choosing.Peek(), tt.Texts())
	}
	v.input.Set(testJqlangJq)
	tt.Frame()
	v.input.Set(testTool)
	tt.Frame()
	pending[firstIndex]()
	tt.Frame()
	history, err := v.app.Recent(t.Context())
	if err != nil || len(history) != emptyCount || p.detail.Peek() != nil || v.input.Peek() != testTool {
		t.Fatal(history, err, tt.Texts())
	}
}

// Search-only fixtures isolate repository queries from the additional
// release checks enabled by default. Filter tests cover the normal startup.
func projectFixture(t *testing.T, lang string) (*ui.Tester, *desktopShell) {
	t.Helper()
	tt, v := projectDefaultFixture(t, lang)
	v.projects.filter.tab.Set(keyLibraryAll)
	tt.Frame()
	return tt, v
}

func projectDefaultFixture(t *testing.T, lang string) (*ui.Tester, *desktopShell) {
	t.Helper()
	tt, v := shellWithTheme(t, lang == languageEnglish)
	v.language.Set(lang)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	a, err := app.Open(v.ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	v.app = a
	v.post = func(fn func()) { fn() }
	v.background = v.post
	v.report = func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	return tt, v
}

func projectResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestProjectSearchFlow(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
			}
			calls := emptyCount
			v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				switch r.URL.Path {
				case fixtureSearchEndpoint:
					return projectResponse(http.StatusOK, fixtureProjectResults), nil
				case fixtureProjectParent:
					return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
				case fixtureProjectLatest:
					return projectResponse(http.StatusNotFound, emptyString), nil
				case fixtureProjectReleases:
					return projectResponse(http.StatusOK, fixtureProjectVersions), nil
				case fixtureProjectTag:
					return projectResponse(http.StatusOK, fixtureProjectPreview), nil
				}
				return nil, github.ErrSearchResponse
			})
			v.cards.Set([]library.Card{{ID: sampleID1, RepositoryID: sampleID42, Repo: fixtureProjectPath}})
			v.input.Set(testTool)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			if calls != emptyCount || len(v.projects.matches.Peek().Items) != singleItem {
				t.Fatal(calls, tt.Texts())
			}
			click(t, tt, v.tr(keyCatSearch)())
			tt.Frame()
			if calls != singleItem || len(v.projects.matches.Peek().Items) != wantCount2 {
				t.Fatal(calls, tt.Texts())
			}
			menuPreview(t, tt, fixtureProjectImage+lang)
			pick := func() {
				t.Helper()
				tt.ClickAt(v.projects.list.buttons[sampleID42].LayoutBounds().Center())
				tt.Frame()
				tt.Frame()
			}
			pick()
			tt.Advance(time.Second)
			if !tt.HasText(v.tr(keyProjectChoosePreview)()) {
				t.Fatal(calls, tt.Texts())
			}
			menuPreview(t, tt, fixturePickerImage+lang)
			tt.KeyPress(noModifiers, ui.KeyEscape)
			tt.Advance(time.Second)
			if h, err := v.app.Recent(t.Context()); err != nil || len(h) != emptyCount {
				t.Fatal(h, err)
			}
			pick()
			click(t, tt, testV1)
			tt.Advance(time.Second)
			if v.projects.detail.Peek() == nil || v.release.Peek().Tag != emptyString || v.input.Peek() != testTool ||
				!tt.HasText(v.tr(keyReleaseAssets)()) || tt.HasText(v.tr(subTab)()) || tt.HasText(v.tr(keyRemoveApp)()) {
				t.Fatal(tt.Texts())
			}
			if r := v.projects.release.Peek(); r.RepositoryID != sampleID42 || r.Tag != testV1 || v.releaseResource(r, github.Asset{}).RepositoryID != sampleID42 {
				t.Fatal(r, tt.Texts())
			}
			if h, err := v.app.Recent(t.Context()); err != nil || len(h) != singleItem || h[firstIndex] != fixtureProjectPath {
				t.Fatal(h, err)
			}
			menuPreview(t, tt, fixtureDetailImage+lang)
			before := calls
			click(t, tt, v.tr(keyReleaseNotes)())
			tt.Frame()
			click(t, tt, v.tr(keyReleaseAssets)())
			tt.KeyPress(noModifiers, ui.KeyEscape)
			tt.Advance(time.Second)
			tt.Frame()
			if v.projects.detail.Peek() != nil || v.input.Peek() != testTool || calls != before || len(v.projects.matches.Peek().Items) != wantCount2 || v.release.Peek().Tag != emptyString || !v.projects.list.buttons[sampleID42].Focused() {
				t.Fatal(calls, before, tt.Texts())
			}
		})
	}
}

func TestProjectInspectorSave(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
			}
			var parentCalls int
			v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case fixtureSearchEndpoint:
					return projectResponse(http.StatusOK, fixtureProjectResults), nil
				case fixtureProjectParent:
					parentCalls++
					return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
				case fixtureProjectLatest:
					return projectResponse(http.StatusOK, fixtureProjectStable), nil
				default:
					t.Fatal(req.URL)
					return nil, github.ErrSearchResponse
				}
			})
			v.queryRelease(testTool)
			tt.Advance(time.Second)
			tt.Frame()
			tt.ClickAt(v.projects.list.buttons[sampleID42].LayoutBounds().Center())
			tt.Advance(time.Second)
			tt.Frame()
			link, linked := tt.Find(v.tr(keyReleaseGithub)())
			save, ok := tt.Find(v.tr(keyMarketSave)())
			initial, accessible := tt.AccessNamed(v.tr(keyMarketSave)())
			refresh, found := tt.Find(v.tr(keyRefreshPage)())
			if !linked || !ok || !accessible || initial.Disabled || !found || link.X+link.W > save.X || save.X+save.W > refresh.X ||
				link.Y != save.Y || save.Y != refresh.Y || link.H != save.H || refresh.H != save.H || save.W <= refresh.W {
				t.Fatal(link, save, refresh, tt.Texts())
			}
			before := parentCalls
			menuPreview(t, tt, keyMarketSave+hyphen+lang)
			click(t, tt, v.tr(keyMarketSave)())
			tt.Frame()
			rows, err := v.app.Store.Library(t.Context())
			if err != nil || len(rows) != singleItem || rows[firstIndex].RepositoryID != sampleID42 || rows[firstIndex].Repo != fixtureProjectPath ||
				len(rows[firstIndex].History) != emptyCount || len(v.tasks.Peek()) != emptyCount || parentCalls != before+singleItem {
				t.Fatal(err, rows, parentCalls, tt.Texts())
			}
			saved, ok := tt.AccessNamed(v.tr(keyStarsExisting)())
			if !ok || !saved.Disabled || saved.Bounds != initial.Bounds || saved.UnclippedBounds != initial.UnclippedBounds ||
				v.projects.detail.Peek() == nil || !tt.HasExactText(fixtureProjectFile) || v.input.Peek() != testTool {
				t.Fatal(saved, save, tt.Texts())
			}
			tt.ClickAt(save.Center())
			tt.Frame()
			if parentCalls != before+singleItem {
				t.Fatal(parentCalls)
			}
			menuPreview(t, tt, keyStarsExisting+hyphen+lang)
		})
	}
}

func TestExactInspectorSaveVerifiesProvisionalHistory(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	ctx := t.Context()
	history := store.History{TaskID: testA, CompletedAt: time.Now(), Path: fixtureProjectFile, Tag: testV2}
	if err := v.app.Store.RecordDownload(ctx, fixtureProjectPath, unsetID, history); err != nil {
		t.Fatal(err)
	}
	cards, err := v.app.Library.Cards(ctx, v.app.Preferences().Library)
	if err != nil {
		t.Fatal(err)
	}
	v.cards.Set(cards)
	v.showTestRelease(github.Release{Owner: testOrg, Repo: testTool, Tag: testV2})
	tt.Frame()
	var parents int
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.EqualFold(req.URL.Path, fixtureProjectParent):
			parents++
			return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
		case strings.EqualFold(req.URL.Path, fixtureProjectLatest):
			return projectResponse(http.StatusOK, fixtureProjectStable), nil
		}
		return nil, github.ErrSearchResponse
	})
	click(t, tt, v.tr(keyMarketSave)())
	tt.Advance(time.Second)
	tt.Frame()
	rows, err := v.app.Store.Library(ctx)
	if err != nil || parents != singleItem || len(rows) != wantCount2 || !tt.HasExactText(v.tr(keyStarsExisting)()) {
		t.Fatal(err, parents, rows, tt.Texts())
	}
	if rows[firstIndex].RepositoryID != unsetID || len(rows[firstIndex].History) != singleItem ||
		rows[secondIndex].RepositoryID != sampleID42 || len(rows[secondIndex].History) != emptyCount {
		t.Fatal(rows)
	}
}

func TestExactInspectorSaveChecksIdentity(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV2, RepositoryID: sampleID42})
	tt.Frame()
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != pathReposOR {
			t.Fatal(req.URL)
		}
		return projectResponse(http.StatusOK, jsonAddAppAndReadReleaseAfterRestartId101Full), nil
	})
	click(t, tt, v.tr(keyMarketSave)())
	tt.Advance(time.Second)
	rows, err := v.app.Store.Library(t.Context())
	if err != nil || len(rows) != emptyCount || !tt.HasText(v.tr(keyProjectChanged)()) || !v.projects.exactOpen.Peek() {
		t.Fatal(err, rows, tt.Texts())
	}
	v.cards.Set([]library.Card{{ID: sampleID1, Repo: testOR, RepositoryID: sampleID42}})
	tt.Frame()
	if tt.HasExactText(v.tr(keyMarketSave)()) || !tt.HasExactText(v.tr(keyStarsExisting)()) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectSearchInspectorReleaseActions(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	searchCalls := emptyCount
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureSearchEndpoint:
			searchCalls++
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectParent:
			return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
		case fixtureProjectLatest:
			return projectResponse(http.StatusOK, fixtureProjectStable), nil
		case fixtureProjectReleases:
			return projectResponse(http.StatusOK, fixtureProjectVersions), nil
		case fixtureProjectTag:
			return projectResponse(http.StatusOK, fixtureProjectPreview), nil
		}
		return nil, github.ErrSearchResponse
	})
	var downloaded downloader.Resource
	v.download = func(resource downloader.Resource, _ string) { downloaded = resource }
	v.queryRelease(testTool)
	tt.Frame()
	tt.Advance(time.Second)
	tt.ClickAt(p.list.buttons[sampleID42].LayoutBounds().Center())
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(fixtureProjectFile) || tt.HasText(v.tr(keyManageIcon)()) || p.detail.Peek() == nil {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, fixtureStableImage)
	click(t, tt, wantDownload)
	if downloaded.RepositoryID != sampleID42 {
		t.Fatal(downloaded)
	}
	click(t, tt, v.tr(keyReleaseVersions)())
	tt.Frame()
	click(t, tt, testV1)
	tt.Advance(time.Second)
	if p.release.Peek().Tag != testV1 || tt.HasText(fixtureProjectFile) || searchCalls != singleItem {
		t.Fatal(tt.Texts(), searchCalls)
	}
	var pending []func()
	v.post = func(fn func()) { pending = append(pending, fn) }
	p.lookup(p.detail.Peek(), app.Project{}, p.tag, true)
	click(t, tt, v.tr(keyDismiss)())
	tt.Advance(time.Second)
	if len(pending) != singleItem {
		t.Fatal(len(pending))
	}
	pending[firstIndex]()
	tt.Frame()
	if p.detail.Peek() != nil || p.choosing.Peek() != unsetID || v.input.Peek() != testTool || searchCalls != singleItem {
		t.Fatal(tt.Texts(), searchCalls)
	}
}

func TestProjectMenuClosesWithdrawnRelease(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectParent:
			return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
		case fixtureProjectLatest:
			return projectResponse(http.StatusOK, fixtureProjectStable), nil
		case fixtureProjectReleases:
			return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
		default:
			t.Fatal(r.URL)
			return nil, github.ErrSearchResponse
		}
	})
	v.queryRelease(testTool)
	tt.Frame()
	tt.Advance(time.Second)
	tt.ClickAt(p.list.buttons[sampleID42].LayoutBounds().Center())
	tt.Advance(time.Second)
	tt.Frame()
	if p.detail.Peek() == nil || !tt.HasText(fixtureProjectFile) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseVersions)())
	tt.Advance(time.Second)
	tt.Frame()
	if p.detail.Peek() != nil || tt.HasText(fixtureProjectFile) || !tt.HasText(v.tr(keyProjectNoRelease)()) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectSearchTitleOpensRepository(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	var opened []string
	v.openPolicy = func(url string) { opened = append(opened, url) }
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != fixtureSearchEndpoint {
			t.Fatal(r.URL)
		}
		return projectResponse(http.StatusOK, fixtureProjectResults), nil
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	title, ok := tt.Find(fixtureProjectPath)
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(title.Center())
	tt.Frame()
	if len(opened) != singleItem || opened[firstIndex] != githubBaseURL+fixtureProjectPath || v.projects.choosing.Peek() != unsetID {
		t.Fatal(opened, title, tt.Texts())
	}
	tt.KeyPress(noModifiers, ui.KeyEnter)
	tt.Frame()
	if len(opened) != wantCount2 || opened[indexStep] != opened[firstIndex] || v.input.Peek() != testTool {
		t.Fatal(opened, tt.Texts())
	}
}

func TestProjectSearchEmptyReleaseToast(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	status := http.StatusOK
	calls := emptyCount
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectParent:
			return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
		case fixtureProjectLatest:
			return projectResponse(http.StatusNotFound, emptyString), nil
		case fixtureProjectReleases:
			return projectResponse(status, fixtureProjectEmptyVersions), nil
		default:
			t.Fatal(r.URL)
			return nil, github.ErrSearchResponse
		}
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	row := p.list.buttons[sampleID42].LayoutBounds()
	open := func() {
		t.Helper()
		tt.ClickAt(row.Center())
		tt.Advance(time.Second)
		tt.Frame()
		history, err := v.app.Recent(t.Context())
		if err != nil || len(history) != emptyCount || p.detail.Peek() != nil || p.picker.Peek() != nil ||
			p.notice.Peek().message != emptyString || p.list.buttons[sampleID42].LayoutBounds() != row || !tt.HasText(v.tr(keyProjectOpenHint)()) {
			t.Fatal(err, history, tt.Texts())
		}
	}
	open()
	notice := v.tr(keyProjectNoRelease)()
	if !tt.HasText(notice) || !tt.HasText(v.tr(keyDismiss)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, fixtureNoReleaseImage)
	tt.Advance(toastSeconds6 * time.Second)
	tt.Frame()
	if tt.HasText(notice) {
		t.Fatal(tt.Texts())
	}
	before := calls
	open()
	if calls != before || !tt.HasText(notice) {
		t.Fatal(before, calls, tt.Texts())
	}
	tt.Advance(toastSeconds6 * time.Second)
	tt.Frame()
	if err := v.app.GitHub.InvalidateReleasePreview(t.Context(), p.matches.Peek().Items[firstIndex].Owner, testTool); err != nil {
		t.Fatal(err)
	}
	status = http.StatusServiceUnavailable
	open()
	if tt.HasText(notice) || !tt.HasText(errorText(languageChinese, &network.StatusError{Status: status}, false)) {
		t.Fatal(tt.Texts())
	}
	before = calls
	status = http.StatusOK
	open()
	if calls == before || !tt.HasText(notice) {
		t.Fatal(before, calls, tt.Texts())
	}
}

func TestProjectSearchReopenAndRefresh(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	calls := emptyCount
	status := http.StatusOK
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectParent:
			return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
		case fixtureProjectLatest:
			return projectResponse(status, fixtureProjectStable), nil
		default:
			t.Fatal(r.URL)
			return nil, github.ErrSearchResponse
		}
	})
	v.queryRelease(testTool)
	tt.Frame()
	tt.Advance(time.Second)
	open := func(action bool) {
		t.Helper()
		bounds := p.list.buttons[sampleID42].LayoutBounds()
		point := bounds.Center()
		if action {
			point.X = bounds.X + bounds.W - projectInset - projectActionWidth(languageChinese)/centerDivisor
		} else {
			point.X = bounds.X + projectInset + projectIconSide/centerDivisor
			point.Y = bounds.Y + dip14 + projectIconSide/centerDivisor
		}
		tt.ClickAt(point)
		tt.Advance(time.Second)
		tt.Frame()
		if p.detail.Peek() == nil || !tt.HasText(fixtureProjectFile) {
			t.Fatal(tt.Texts())
		}
	}
	open(false)
	before := calls
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Advance(time.Second)
	tt.Frame()
	open(true)
	if !p.release.Peek().Cached || calls != before {
		t.Fatal(p.release.Peek(), calls, before)
	}
	status = http.StatusServiceUnavailable
	click(t, tt, v.tr(keyRefreshPage)())
	tt.Advance(time.Second)
	tt.Frame()
	message := errorText(languageChinese, &network.StatusError{Status: status}, false)
	if calls != before+wantCount2 || !tt.HasText(message) || !tt.HasText(fixtureProjectFile) || p.detail.Peek() == nil {
		t.Fatal(calls, before, tt.Texts())
	}
	status = http.StatusNotFound
	click(t, tt, v.tr(keyRefreshPage)())
	tt.Advance(time.Second)
	tt.Frame()
	if p.detail.Peek() != nil || tt.HasText(fixtureProjectFile) || len(p.pages) != singleItem {
		t.Fatal(p.detail.Peek(), tt.Texts())
	}
}

const (
	fixtureOrbit        = "query-orbit-"
	fixtureSearchReady  = "query-button-ready-"
	fixtureSearchQuiet  = "query-button-quiet-"
	fixtureRowWaiting   = "query-row-waiting-"
	fixtureExactReady   = "query-exact-ready-"
	fixtureExactWaiting = "query-exact-waiting-"
	fixtureRotated      = "query-rotated-"
	fixtureWaiting      = "query-waiting-"
	fixtureFading       = "query-fading-"
	fixtureProgress     = "query-progress-"
	fixtureComplete     = "query-complete-"
)

func TestProjectSearchLoadingTransition(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			tt.SetReduceMotion(false)
			v.input.Set(testTool)
			tt.Advance(time.Second)
			tt.Frame()
			p := v.projects
			v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
				return projectResponse(http.StatusOK, fixtureProjectResults), nil
			})
			var deliver func()
			v.post = func(fn func()) { deliver = fn }
			search := v.tr(keyCatSearch)()
			ready, found := tt.Find(search)
			menuPreview(t, tt, fixtureSearchReady+lang)
			click(t, tt, search)
			if !found || deliver == nil || p.showSearchMotion() || tt.HasText(v.tr(keyWaitingIo)()) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, fixtureSearchQuiet+lang)
			tt.Advance(searchDelay)
			tt.Frame()
			title, ok := tt.Find(v.tr(keyProjectWorking)())
			spinner, visible := tt.Find(v.tr(keyWaitingIo)())
			active, present := tt.Find(search)
			if !present || active != ready || !visible || !ready.Contains(spinner.Center()) {
				t.Fatal(ready, active, spinner, tt.Texts())
			}
			if !ok || !p.showSearchMotion() || tt.HasText(v.tr(keyProjectHeading)()) ||
				!tt.HasText(fmt.Sprintf(v.tr(keyProjectMatching)(), testTool)) || tt.HasText(v.tr(keyProjectCancel)()) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, fixtureOrbit+lang)
			tt.Advance(projectWavePeriod)
			menuPreview(t, tt, fixtureRotated+lang)
			tt.Advance(searchSlowAfter - projectWavePeriod - time.Second)
			if p.waitingLong() || tt.HasText(v.tr(keyProjectWaiting)()) || tt.HasText(v.tr(keyProjectCancel)()) {
				t.Fatal(tt.Texts())
			}
			tt.Advance(time.Second)
			tt.Frame()
			if after, visible := tt.Find(v.tr(keyProjectWorking)()); !visible || after != title || !p.waitingLong() || !tt.HasText(v.tr(keyProjectWaiting)()) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, fixtureWaiting+lang)
			click(t, tt, v.tr(keyProjectCancel)())
			deliver()
			tt.Frame()
			if p.loading.Peek() != emptyCount || p.phase.Peek() != searchQuiet || len(p.displayedItems()) != emptyCount || tt.HasText(v.tr(keyProjectCancel)()) || tt.HasText(v.tr(keyWaitingIo)()) {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyCatSearch)())
			tt.Advance(searchDelay)
			deliver()
			tt.Frame()
			tt.Frame()
			if !tt.HasText(fixtureProjectPath) || p.arrival.Peek() <= dip0 || p.arrival.Peek() >= fullProgress {
				t.Fatal(p.arrival.Peek(), tt.Texts())
			}
			menuPreview(t, tt, fixtureFading+lang)
			tt.Advance(searchFade)
			menuPreview(t, tt, fixtureComplete+lang)
			before := p.list.buttons[sampleID42].LayoutBounds()
			click(t, tt, v.tr(keyCatSearch)())
			tt.Advance(searchDelay + projectWaveLag)
			tt.Frame()
			if !p.showSearchMotion() || !tt.HasText(v.tr(keyProjectWorking)()) || tt.HasText(fixtureProjectPath) {
				t.Fatal(before, tt.Texts())
			}
			menuPreview(t, tt, fixtureProgress+lang)
			tt.SetReduceMotion(true)
			deliver()
			tt.Frame()
			if p.arrival.Peek() != fullProgress || p.showSearchMotion() || p.list.buttons[sampleID42].LayoutBounds() != before {
				t.Fatal(p.arrival.Peek(), tt.Texts())
			}
			tt.SetReduceMotion(false)
			click(t, tt, v.tr(keyCatSearch)())
			deliver()
			tt.Frame()
			if p.arrival.Peek() != fullProgress || p.showSearchMotion() {
				t.Fatal(p.arrival.Peek(), tt.Texts())
			}
			tt.Advance(searchSlowAfter)
			if p.phase.Peek() != searchQuiet || tt.HasText(v.tr(keyProjectCancel)()) {
				t.Fatal(tt.Texts())
			}
		})
	}
}

func TestProjectVersionButtonProgress(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			tt.Resize(testDIP820, testDIP600)
			tt.SetReduceMotion(false)
			v.input.Set(testTool)
			tt.Advance(time.Second)
			tt.Frame()
			p := v.projects
			p.matches.Set(app.SearchMatches{Items: []app.Project{{SearchResult: github.SearchResult{ID: sampleID42, Owner: testProjectOwner, Repo: testTool}}}})
			tt.Frame()
			tt.Frame()
			ready, ok := tt.Find(v.tr(keyCatSearch)())
			row := p.list.buttons[sampleID42].LayoutBounds()
			var job func()
			v.background = func(fn func()) { job = fn }
			tt.ClickAt(row.Center())
			tt.Frame()
			tt.Advance(buttonProgressDelay)
			tt.Frame()
			spinner, found := tt.Find(v.tr(keyWaitingIo)())
			center := row.X + row.W - projectInset - projectActionWidth(lang)/centerDivisor
			if !ok || !found || job == nil || !row.Contains(spinner.Center()) || spinner.Center().X < center-dip1 || spinner.Center().X > center+dip1 {
				t.Fatal(row, spinner, center, tt.Texts())
			}
			menuPreview(t, tt, fixtureRowWaiting+lang)
			v.input.Set(fixtureProjectPath)
			tt.Frame()
			job()
			tt.Advance(time.Second)
			query := v.tr(keyQuery)()
			exact, found := tt.Find(query)
			if !found || exact != ready || tt.HasText(v.tr(keyWaitingIo)()) {
				t.Fatal(ready, exact, tt.Texts())
			}
			menuPreview(t, tt, fixtureExactReady+lang)
			v.query = func(string) {
				if !v.beginQuery() {
					t.Fatal(msgQueryUnexpectedlyBlocked)
				}
				v.work(func() { v.querying.Set(false) })
			}
			click(t, tt, query)
			tt.Advance(searchDelay)
			tt.Frame()
			spinner, found = tt.Find(v.tr(keyWaitingIo)())
			if !found || !exact.Contains(spinner.Center()) {
				t.Fatal(exact, spinner, tt.Texts())
			}
			menuPreview(t, tt, fixtureExactWaiting+lang)
			job()
			tt.Frame()
			if after, exists := tt.Find(query); !exists || after != ready || tt.HasText(v.tr(keyWaitingIo)()) {
				t.Fatal(ready, after, tt.Texts())
			}
		})
	}
}

func TestProjectLiteralFailureDropsSplitPagination(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	var attempts int
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if strings.HasPrefix(req.URL.Query().Get(fixtureSearchParam), fixtureLiteralTerm+singleSpace) {
			attempts++
			if attempts == singleItem {
				return nil, network.ErrBudget
			}
			return projectResponse(http.StatusOK, fixtureLastResults), nil
		}
		res := projectResponse(http.StatusOK, fixtureProjectResults)
		next := strings.ReplaceAll(req.URL.String(), fixturePageOne, fixturePageTwo)
		res.Header.Set(fixtureNextLink, fixtureLinkStart+next+fixtureNextRelation)
		return res, nil
	})
	v.input.Set(fixtureLiteralTerm)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyCatSearch)())
	p := v.projects
	if !tt.HasText(v.tr(keyProjectMore)()) || !tt.HasText(fixtureProjectPath) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyProjectLiteral)())
	if attempts != singleItem || p.nextPage() != emptyCount || tt.HasText(v.tr(keyProjectMore)()) || tt.HasText(fixtureProjectPath) {
		t.Fatal(attempts, p.nextPage(), tt.Texts())
	}
	click(t, tt, v.tr(keyProjectSearchRetry)())
	if attempts != wantCount2 || len(p.pages) != singleItem || len(p.matches.Peek().Items) != singleItem || tt.HasText(fixtureProjectPath) {
		t.Fatal(attempts, p.pages, tt.Texts())
	}
}

func TestProjectSearchRetainsPriorRowsOnlyDuringQuery(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return projectResponse(http.StatusOK, fixtureProjectResults), nil
	})
	v.input.Set(testTool)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyCatSearch)())
	tt.Frame()
	if !tt.HasText(fixtureProjectPath) {
		t.Fatal(tt.Texts())
	}
	v.input.Set(testProjectOwner)
	tt.Advance(time.Second)
	tt.Frame()
	var deliver func()
	v.post = func(fn func()) { deliver = fn }
	click(t, tt, v.tr(keyCatSearch)())
	p := v.projects
	var opened string
	v.openPolicy = func(url string) { opened = url }
	title, ok := tt.Find(fixtureProjectPath)
	if !ok || len(p.matches.Peek().Items) != emptyCount {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(title.Center())
	tt.ClickAt(p.list.buttons[sampleID42].LayoutBounds().Center())
	tt.Frame()
	if opened != emptyString || p.loading.Peek() != firstMenuPage || p.choosing.Peek() != unsetID {
		t.Fatal(opened, p.loading.Peek(), p.choosing.Peek())
	}
	tt.Advance(searchDelay)
	tt.Frame()
	if deliver == nil || !tt.HasText(v.tr(keyProjectWorking)()) || len(p.displayedItems()) == emptyCount || len(p.matches.Peek().Items) != emptyCount || len(p.pages) != emptyCount {
		t.Fatal(tt.Texts())
	}
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	deliver()
	tt.Frame()
	if tt.HasText(fixtureProjectPath) || len(p.displayedItems()) != emptyCount || p.loading.Peek() != emptyCount {
		t.Fatal(tt.Texts())
	}
}

func TestProjectFirstPageKeepsLocalPosition(t *testing.T) {
	for _, wait := range []time.Duration{noDelay, searchDelay} {
		t.Run(wait.String(), func(t *testing.T) { checkProjectFirstPagePosition(t, wait) })
	}
}

func checkProjectFirstPagePosition(t *testing.T, wait time.Duration) {
	tt, v := projectFixture(t, languageEnglish)
	tt.Resize(testDIP820, testDIP600)
	cards := make([]library.Card, wantCount30)
	for i := range cards {
		id := int64(i + indexStep)
		cards[i] = library.Card{ID: id, RepositoryID: id, Repo: fmt.Sprintf(fixtureLocalProjectPath, i)}
	}
	v.cards.Set(cards)
	v.input.Set(testTool)
	tt.Frame()
	tt.Advance(time.Second)
	p := v.projects
	p.expanded = true
	p.merge()
	frame := func() { tt.Frame(); tt.Frame() }
	frame()
	if len(p.matches.Peek().Items) != len(cards) {
		t.Fatal(p.matches.Peek())
	}
	list := p.list
	list.scroll.ScrollTo(dip0, projectRowHeight*sampleCount10+dip12)
	frame()
	id := p.matches.Peek().Items[sampleCount10+indexStep].ID
	list.buttons[id].Focus()
	frame()
	before := list.scroll.Y()
	v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return projectResponse(http.StatusOK, fixtureProjectResults), nil
	})
	var deliver func()
	v.post = func(fn func()) { deliver = fn }
	p.submit(false)
	frame()
	if deliver == nil || before <= dip0 || !list.buttons[id].Focused() {
		t.Fatal(before, list.focused)
	}
	tt.Advance(wait)
	frame()
	deliver()
	frame()
	rows := p.matches.Peek().Items
	if len(rows) != len(cards)+wantCount2 || !rows[firstIndex].Online ||
		list.scroll.Y() != before+wantCount2*projectRowHeight || !list.buttons[id].Focused() {
		t.Fatal(len(rows), before, list.scroll.Y(), list.focused, id)
	}
	if wait == searchDelay {
		deliver = nil
		p.fetch(firstMenuPage)
		tt.Advance(wait)
		frame()
		tt.KeyPress(ui.Cmd, ui.KeyK)
		frame()
		if deliver == nil || !p.field.Focused() {
			t.Fatal(tt.Texts())
		}
		deliver()
		frame()
		if !p.field.Focused() {
			t.Fatal(list.focused)
		}
	}
	v.input.Set(projectNoHitsKeyword)
	frame()
	if list.scroll.Y() != dip0 || p.expanded {
		t.Fatal(list.scroll.Y(), p.expanded)
	}
}

func TestProjectSearchProgressWithLocalResults(t *testing.T) {
	tt, v := projectFixture(t, languageEnglish)
	tt.Resize(testDIP820, testDIP600)
	v.cards.Set([]library.Card{{ID: sampleID1, RepositoryID: sampleID42, Repo: fixtureProjectPath}})
	v.input.Set(testTool)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	var job func()
	v.background = func(fn func()) { job = fn }
	click(t, tt, v.tr(keyCatSearch)())
	tt.Frame()
	row := v.projects.list.buttons[sampleID42].LayoutBounds()
	if job == nil || tt.HasText(v.tr(keyProjectCancel)()) || tt.HasText(v.tr(keyProjectWorking)()) || row.H <= dip0 || v.projects.showSearchMotion() {
		t.Fatal(row, tt.Texts())
	}
	tt.Advance(searchDelay)
	tt.Frame()
	if !v.projects.showSearchMotion() || !tt.HasText(v.tr(keyProjectWorking)()) || tt.HasText(fixtureProjectPath) {
		t.Fatal(row, tt.Texts())
	}
	menuPreview(t, tt, fixtureLocalBusyImage)
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	job()
	tt.Frame()
	if tt.HasText(v.tr(keyProjectWorking)()) || !tt.HasText(fixtureProjectPath) || v.projects.loading.Peek() != emptyCount || row != v.projects.list.buttons[sampleID42].LayoutBounds() {
		t.Fatal(tt.Texts())
	}
}

func TestProjectSearchReauthNotice(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			p := v.projects
			v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
				return projectResponse(http.StatusOK, fixtureProjectResults), nil
			})
			v.input.Set(testTool)
			tt.Frame()
			tt.Advance(time.Second)
			active := auth.Snapshot{ID: sampleID1, Generation: sampleID1, Active: true, Status: auth.Connected}
			v.account.state.Set(active)
			tt.Frame()
			click(t, tt, v.tr(keyCatSearch)())
			if len(p.pages) != singleItem || len(p.matches.Peek().Items) != wantCount2 {
				t.Fatal(tt.Texts())
			}
			// A result posted before the account transition must not replace
			// either the notice or the cleared online results.
			var late func()
			post := v.post
			v.post = func(fn func()) { late = fn }
			p.submit(false)
			v.post = post
			if late == nil {
				t.Fatal(tt.Texts())
			}
			v.account.state.Set(auth.Snapshot{ID: active.ID, Generation: sampleID2, Status: auth.ReauthRequired})
			tt.Frame()
			late()
			tt.Frame()
			hint := v.tr(keyAccountPrefix + string(auth.ReauthRequired))()
			if !tt.HasText(hint) || len(p.pages) != emptyCount || len(p.matches.Peek().Items) != emptyCount || p.loading.Peek() != emptyCount {
				t.Fatal(tt.Texts())
			}
			v.cards.Set([]library.Card{{ID: sampleID1, RepositoryID: sampleID42, Repo: fixtureProjectPath}})
			tt.Frame()
			if !tt.HasText(hint) || !tt.HasText(fixtureProjectPath) {
				t.Fatal(tt.Texts())
			}
			for _, state := range []auth.Snapshot{
				{ID: active.ID, Generation: sampleID3, Active: true, Status: auth.Connected},
				{ID: sampleID2, Generation: sampleID4, Active: true, Status: auth.Connected},
				{Generation: sampleID5, Status: auth.Disconnected},
			} {
				v.account.state.Set(state)
				tt.Frame()
				if tt.HasText(hint) || p.notice.Peek().message != emptyString {
					t.Fatal(state, tt.Texts())
				}
			}
		})
	}
}

func TestProjectSearchLimitAndCancellation(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) { return nil, network.ErrBudget })
	v.input.Set(testTool)
	tt.Frame()
	click(t, tt, v.tr(keyCatSearch)())
	if !tt.HasText(v.tr(keySearchQuotaExhausted)()) || !tt.HasText(v.tr(keyProjectSearchRetry)()) || tt.HasText(v.tr(keyProjectUnreachable)()) {
		t.Fatal(tt.Texts())
	}
	var late func()
	v.post = func(f func()) { late = f }
	tt.SetReduceMotion(false)
	click(t, tt, v.tr(keyProjectSearchRetry)())
	tt.Advance(projectWaveLag)
	tt.Frame()
	if v.projects.showSearchMotion() || tt.HasText(v.tr(keyProjectWorking)()) || tt.HasText(v.tr(keyProjectCancel)()) {
		t.Fatal(tt.Texts())
	}
	tt.Advance(searchDelay)
	tt.Frame()
	if !v.projects.showSearchMotion() || !tt.HasText(v.tr(keyProjectWorking)()) || tt.HasText(v.tr(keyProjectCancel)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, fixtureSearchingImage)
	tt.Advance(searchSlowAfter)
	tt.Frame()
	progress, ok := tt.Find(v.tr(keyProjectWorking)())
	if !ok || !tt.HasText(v.tr(keyProjectCancel)()) || !v.projects.waitingLong() {
		t.Fatal(progress, tt.Texts())
	}
	v.input.Set(testJqlangJq)
	tt.Frame()
	late()
	tt.Frame()
	if tt.HasText(v.tr(keyProjectWorking)()) || tt.HasText(v.tr(keySearchQuotaExhausted)()) || v.projects.loading.Peek() != emptyCount {
		t.Fatal(tt.Texts())
	}
}
