package ui

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const removedAssetStatus = "附件状态未知"

func TestProjectFilterDenialSurvivesUnrelatedRefresh(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	ctx := t.Context()
	if err := v.app.GitHub.RecordEmptyReleases(ctx, testOrg, testTool, sampleID42, time.Now().Add(-github.ReleaseCacheTTL-time.Minute)); err != nil {
		t.Fatal(err)
	}
	denied := true
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectReleases:
			if denied {
				return projectResponse(http.StatusForbidden, emptyString), nil
			}
			return projectResponse(http.StatusOK, filterStableList), nil
		case filterSecondReleases:
			return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
		}
		return nil, github.ErrSearchResponse
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	check := func() {
		t.Helper()
		if !tt.HasText(fixtureProjectPath) || !v.projects.filter.unknown.Peek() || tt.HasText(removedAssetStatus) {
			t.Fatal(tt.Texts())
		}
	}
	check()
	if err := v.app.GitHub.RecordEmptyReleases(ctx, testOrg, testRepo, sampleID1, time.Now()); err != nil {
		t.Fatal(err)
	}
	v.clock.Set(v.clock.Peek().Add(time.Second))
	tt.Frame()
	check()
	denied = false
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if !tt.HasText(fixtureProjectPath) || tt.HasText(removedAssetStatus) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectFilterSyncDoesNotRenewExpiredPresence(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	ctx := t.Context()
	if err := v.app.GitHub.RecordEmptyReleases(ctx, testOrg, testTool, sampleID42, time.Now().Add(-github.ReleaseCacheTTL-time.Minute)); err != nil {
		t.Fatal(err)
	}
	var checks int
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectReleases:
			checks++
			return projectResponse(http.StatusOK, filterStableList), nil
		case filterSecondReleases:
			return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
		}
		return nil, github.ErrSearchResponse
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	if err := v.app.GitHub.RecordEmptyReleases(ctx, testOrg, testRepo, sampleID1, time.Now()); err != nil {
		t.Fatal(err)
	}
	v.clock.Set(v.clock.Peek().Add(time.Second))
	tt.Frame()
	click(t, tt, v.tr(keyFilterAssets)())
	tt.Frame()
	if checks != singleItem || !tt.HasText(fixtureProjectPath) || tt.HasText(removedAssetStatus) {
		t.Fatal(checks, tt.Texts())
	}
}

func TestProjectFilterFollowsSharedRefresh(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	ctx := t.Context()
	p := v.projects
	var searches, lists int
	versionList := fixtureProjectEmptyVersions
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == fixtureSearchEndpoint:
			searches++
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case strings.EqualFold(req.URL.Path, fixtureProjectParent):
			return projectResponse(http.StatusOK, fixtureProjectIdentity), nil
		case strings.EqualFold(req.URL.Path, fixtureProjectLatest):
			return projectResponse(http.StatusOK, fixtureProjectStable), nil
		case strings.EqualFold(req.URL.Path, fixtureProjectReleases), req.URL.Path == filterSecondReleases:
			lists++
			return projectResponse(http.StatusOK, versionList), nil
		}
		return nil, github.ErrSearchResponse
	})
	check := func(want github.ReleasePresence, count, pages int) {
		t.Helper()
		v.clock.Set(v.clock.Peek().Add(time.Second))
		tt.Frame()
		if got := p.filter.facts[sampleID42].presence; got != want || len(p.matches.Peek().Items) != count || searches != singleItem || lists != pages {
			t.Fatal(got, lists, searches, tt.Texts())
		}
	}
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	check(github.NoReleases, emptyCount, wantCount2)
	_, err := v.app.LookupRepositoryRelease(ctx, github.Query{Owner: testOrg, Repo: testTool}, sampleID42, true)
	if err != nil {
		t.Fatal(err)
	}
	check(github.ReleaseWithAssets, singleItem, wantCount2)
	versionList = fixtureProjectVersions
	if _, err := v.app.MenuReleases(ctx, testOrg, testTool, sampleID42, firstMenuPage, github.ReleasesPageSize); err != nil {
		t.Fatal(err)
	}
	check(github.ReleaseWithoutAssets, emptyCount, wantCount3)
	click(t, tt, v.tr(keyFilterReleases)())
	check(github.ReleaseWithoutAssets, singleItem, wantCount3)
	if err := v.app.GitHub.RecordEmptyReleases(ctx, testOrg, testTool, sampleID42, time.Now()); err != nil {
		t.Fatal(err)
	}
	check(github.NoReleases, emptyCount, wantCount3)
}

const (
	filterWaitingImage      = "filter-waiting-"
	filterCheckingImage     = "filter-checking-"
	projectFilterImage      = "project-filter-"
	projectFilterEmptyImage = "project-filter-empty-"
	filterSecondReleases    = "/repos/AnotherOwner/tool/releases"
	filterStableList        = "[" + fixtureProjectStable + "]"
)

func TestProjectReleaseFilters(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectDefaultFixture(t, lang)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
			}
			p := v.projects
			var calls int
			v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				switch req.URL.Path {
				case fixtureSearchEndpoint:
					return projectResponse(http.StatusOK, fixtureProjectResults), nil
				case fixtureProjectReleases:
					return projectResponse(http.StatusOK, fixtureProjectVersions), nil
				case filterSecondReleases:
					return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
				}
				return nil, github.ErrSearchResponse
			})
			v.input.Set(testTool)
			tt.Advance(time.Second)
			tt.Frame()
			selectScope := func(key string) { t.Helper(); click(t, tt, v.tr(key)()); tt.Frame() }
			if p.filter.scope() != scopeAssets || !tt.HasText(v.tr(keyLibraryAll)()) {
				t.Fatal(tt.Texts())
			}
			if calls != emptyCount {
				t.Fatal(calls)
			}
			v.queryRelease(testTool)
			tt.Frame()
			tt.Frame()
			if calls != singleItem+wantCount2 || !p.filter.empty.Peek() || len(p.matches.Peek().Items) != emptyCount {
				t.Fatal(calls, tt.Texts())
			}
			selectScope(keyFilterReleases)
			if calls != singleItem+wantCount2 || len(p.matches.Peek().Items) != singleItem || p.resultCount() != v.tr(keyProjectSingle)() || !tt.HasText(fixtureProjectPath) {
				t.Fatal(calls, tt.Texts())
			}
			menuPreview(t, tt, projectFilterImage+lang)
			selectScope(keyFilterAssets)
			if !tt.HasText(v.tr(keyFilterEmpty)()) || tt.HasText(v.tr(keyProjectMore)()) || len(p.matches.Peek().Items) != emptyCount {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, projectFilterEmptyImage+lang)
			selectScope(keyFilterAssets)
			if !p.filter.empty.Peek() || p.filter.scope() != scopeAssets {
				t.Fatal(tt.Texts())
			}
			selectScope(keyLibraryAll)
			if p.filter.scope() != scopeAll || calls != singleItem+wantCount2 || len(p.matches.Peek().Items) != wantCount2 {
				t.Fatal(calls, tt.Texts())
			}
			v.input.Set(fixtureProjectPath)
			tt.Frame()
			if tt.HasText(v.tr(keyLibraryAll)()) || tt.HasText(v.tr(keyFilterAssets)()) || tt.HasText(v.tr(keyFilterReleases)()) {
				t.Fatal(tt.Texts())
			}
		})
	}
}

func TestProjectReleaseFilterPartialAndCancel(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	var calls int
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.Path {
		case fixtureSearchEndpoint:
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		case fixtureProjectReleases:
			return projectResponse(http.StatusOK, filterStableList), nil
		}
		return nil, network.ErrBudget
	})
	v.queryRelease(testTool)
	tt.Frame()
	if calls != singleItem {
		t.Fatal(calls)
	}
	click(t, tt, v.tr(keyFilterAssets)())
	tt.Frame()
	if tt.HasText(removedAssetStatus) || !tt.HasText(v.tr(keyAssetCheckFailed)()) || len(p.matches.Peek().Items) != wantCount2 || p.filter.facts[sampleID42].presence != github.ReleaseWithAssets {
		t.Fatal(tt.Texts())
	}
	beforeHover := calls
	checkProjectHover(t, tt, p)
	if calls != beforeHover {
		t.Fatal(beforeHover, calls)
	}
	menuPreview(t, tt, keyAssetCheckFailed)
	var delayed func()
	v.background = func(fn func()) { delayed = fn }
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if delayed == nil || !p.filter.busy.Peek() {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyLibraryAll)())
	delayed()
	tt.Frame()
	if p.filter.busy.Peek() || p.filter.unknown.Peek() || calls != singleItem+wantCount2 {
		t.Fatal(tt.Texts(), calls)
	}
	click(t, tt, v.tr(keyFilterReleases)())
	delayed()
	tt.Frame()
	if !tt.HasText(v.tr(keyFilterUnverified)()) || !tt.HasText(v.tr(keyFilterUnknown)()) ||
		tt.HasText(removedAssetStatus) || tt.HasText(v.tr(keyAssetCheckFailed)()) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectReleaseFilterMotion(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			tt.SetReduceMotion(false)
			if lang == languageEnglish {
				tt.Resize(testDIP820, testDIP600)
			}
			p := v.projects
			var searches int
			v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case fixtureSearchEndpoint:
					searches++
					return projectResponse(http.StatusOK, fixtureProjectResults), nil
				case fixtureProjectReleases:
					return projectResponse(http.StatusOK, filterStableList), nil
				case filterSecondReleases:
					return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
				}
				return nil, github.ErrSearchResponse
			})
			v.queryRelease(testTool)
			tt.Advance(time.Second)
			tt.Frame()
			var deliver func()
			v.post = func(fn func()) { deliver = fn }
			start := func() {
				t.Helper()
				deliver = nil
				click(t, tt, v.tr(keyFilterAssets)())
				if deliver == nil || !p.filter.busy.Peek() || p.showResultsMotion() || !tt.HasText(fixtureProjectPath) || !tt.HasText(v.tr(keyFilterAssetBusy)()) {
					t.Fatal(tt.Texts())
				}
				tt.Advance(searchDelay)
				tt.Frame()
				if !p.showResultsMotion() || tt.HasText(fixtureProjectPath) || !tt.HasText(v.tr(keyFilterAssetHint)()) || !tt.HasText(v.tr(keyFilterAssetBusy)()) || tt.HasText(v.tr(keyProjectWorking)()) {
					t.Fatal(tt.Texts())
				}
			}
			start()
			menuPreview(t, tt, filterCheckingImage+lang)
			tt.Advance(searchSlowAfter)
			tt.Frame()
			if !tt.HasText(v.tr(keyFilterCancel)()) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, filterWaitingImage+lang)
			click(t, tt, v.tr(keyFilterCancel)())
			deliver()
			tt.Frame()
			if p.filter.scope() != scopeAll || p.showResultsMotion() || len(p.matches.Peek().Items) != wantCount2 {
				t.Fatal(tt.Texts())
			}
			start()
			tt.KeyPress(noModifiers, ui.KeyEscape)
			tt.Frame()
			deliver()
			if p.filter.busy.Peek() || !tt.HasText(fixtureProjectPath) {
				t.Fatal(tt.Texts())
			}
			start()
			oldAssets := deliver
			click(t, tt, v.tr(keyFilterReleases)())
			if p.filter.scope() != scopeReleases || !p.filter.busy.Peek() {
				t.Fatal(tt.Texts())
			}
			oldAssets()
			tt.Frame()
			if !p.filter.busy.Peek() || len(p.filter.facts) != emptyCount {
				t.Fatal(tt.Texts())
			}
			oldReleases := deliver
			click(t, tt, v.tr(keyLibraryAll)())
			oldReleases()
			tt.Frame()
			if p.filter.busy.Peek() || len(p.filter.facts) != emptyCount || len(p.matches.Peek().Items) != wantCount2 {
				t.Fatal(tt.Texts())
			}
			start()
			click(t, tt, v.tr(keyFilterAssets)())
			deliver()
			tt.Frame()
			tt.Frame()
			if p.showResultsMotion() || !tt.HasText(fixtureProjectPath) || len(p.matches.Peek().Items) != singleItem || p.arrival.Peek() >= fullProgress || searches != singleItem {
				t.Fatal(searches, p.arrival.Peek(), tt.Texts())
			}
			tt.Advance(searchFade)
			click(t, tt, v.tr(keyFilterReleases)())
			if p.filter.scope() != scopeReleases || len(p.matches.Peek().Items) != singleItem || p.filter.busy.Peek() {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyLibraryAll)())
			if len(p.matches.Peek().Items) != wantCount2 || p.showResultsMotion() || p.filter.busy.Peek() {
				t.Fatal(tt.Texts())
			}
		})
	}
}

func TestProjectFilterContinuesSearchWait(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fixtureSearchEndpoint {
			return projectResponse(http.StatusOK, fixtureProjectResults), nil
		}
		return projectResponse(http.StatusOK, fixtureProjectVersions), nil
	})
	v.input.Set(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	click(t, tt, v.tr(keyFilterReleases)())
	var deliver func()
	v.post = func(fn func()) { deliver = fn }
	click(t, tt, v.tr(keyCatSearch)())
	tt.Advance(searchDelay)
	tt.Frame()
	if deliver == nil || !tt.HasText(v.tr(keyProjectWorking)()) {
		t.Fatal(tt.Texts())
	}
	deliver()
	tt.Frame()
	if !p.filter.busy.Peek() || !tt.HasText(v.tr(keyFilterBusy)()) || !tt.HasText(v.tr(keyFilterReleaseHint)()) || tt.HasText(fixtureProjectPath) {
		t.Fatal(tt.Texts())
	}
	deliver()
	tt.Frame()
	if p.showResultsMotion() || p.arrival.Peek() != fullProgress || !tt.HasText(fixtureProjectPath) {
		t.Fatal(p.arrival.Peek(), tt.Texts())
	}
}
