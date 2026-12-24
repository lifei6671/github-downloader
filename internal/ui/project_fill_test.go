package ui

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	fillPageParam     = "page"
	fillSearchFormat  = `{"total_count":%d,"incomplete_results":%t,"items":[%s]}`
	fillRowFormat     = `{"id":%[1]d,"name":"app%[1]d","owner":{"login":"Org"},"full_name":"Org/app%[1]d","private":false}`
	fillReleasePath   = "/repos/Org/app%d/releases"
	fillReleaseFormat = `[{"id":4,"tag_name":"v2","assets":[{"id":5,"name":"app.zip","size":2048,"browser_download_url":"https://github.com/Org/app%d/releases/download/v2/app.zip"}]}]`
	fillComma         = ","
	fillThirdMatches  = 17
	fillRepoFormat    = "app%d"
)

type fillFixture struct {
	counts                     []int
	searches, checks, failPage int
	partial                    bool
}

func (f *fillFixture) respond(r *http.Request) (*http.Response, error) {
	if r.URL.Path == fixtureSearchEndpoint {
		page, err := strconv.Atoi(r.URL.Query().Get(fillPageParam))
		f.searches++
		if err != nil || page < firstMenuPage || page > len(f.counts) {
			return nil, github.ErrSearchResponse
		}
		if page == f.failPage {
			return nil, network.ErrBudget
		}
		rows := make([]string, github.SearchPageSize)
		for i := range rows {
			rows[i] = fmt.Sprintf(fillRowFormat, (page-menuPageStep)*github.SearchPageSize+i+indexStep)
		}
		return projectResponse(http.StatusOK, fmt.Sprintf(fillSearchFormat, len(f.counts)*github.SearchPageSize, f.partial, strings.Join(rows, fillComma))), nil
	}
	var id int
	if _, err := fmt.Sscanf(r.URL.Path, fillReleasePath, &id); err != nil {
		return nil, err
	}
	f.checks++
	idx := id - indexStep
	if idx%github.SearchPageSize < f.counts[idx/github.SearchPageSize] {
		return projectResponse(http.StatusOK, fmt.Sprintf(fillReleaseFormat, id)), nil
	}
	return projectResponse(http.StatusOK, fixtureProjectVersions), nil
}

func TestProjectAssetFillBatches(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{sampleCount6, emptyCount, fillThirdMatches, github.SearchPageSize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	check := func(pages, count int, more bool) {
		t.Helper()
		rows := p.matches.Peek().Items
		if f.searches != pages || f.checks != pages*github.SearchPageSize || len(rows) != count || p.hasMoreProjects() != more || p.filter.busy.Peek() {
			t.Fatal(f, len(rows), p.hasMoreProjects(), tt.Texts())
		}
		var previous int64
		for _, item := range rows {
			if item.ID <= previous {
				t.Fatal(previous, item.ID)
			}
			previous = item.ID
		}
	}
	check(wantCount3, github.SearchPageSize, true)
	tt.Scroll(p.list.buttons[sampleID1].LayoutBounds().Center(), dip0, p.list.scroll.MaxY())
	tt.Advance(time.Second)
	tt.Frame()
	lastID := p.matches.Peek().Items[github.SearchPageSize-lastIndexOffset].ID
	before := p.list.buttons[lastID].LayoutBounds()
	var deliver func()
	v.post = func(fn func()) { deliver = fn }
	click(t, tt, v.tr(keyProjectMore)())
	tt.Advance(searchDelay)
	tt.Frame()
	if deliver == nil || !p.filter.appending() || p.showResultsMotion() || p.list.buttons[lastID].LayoutBounds() != before || !tt.HasText(v.tr(keyProjectLoading)()) {
		t.Fatal(before, p.list.buttons[lastID].LayoutBounds(), tt.Texts())
	}
	deliver()
	tt.Frame()
	if len(p.matches.Peek().Items) != github.SearchPageSize || !p.filter.busy.Peek() || !tt.HasText(v.tr(keyProjectLoading)()) {
		t.Fatal(tt.Texts())
	}
	deliver()
	tt.Frame()
	if p.list.buttons[lastID].LayoutBounds() != before {
		t.Fatal(before, p.list.buttons[lastID].LayoutBounds())
	}
	check(wantCount4, wantCount2*github.SearchPageSize, true)
	p.moreProjects()
	tt.Frame()
	check(wantCount4, sampleCount6+fillThirdMatches+github.SearchPageSize, false)
	click(t, tt, v.tr(keyLibraryAll)())
	if len(p.matches.Peek().Items) != wantCount4*github.SearchPageSize {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyFilterAssets)())
	check(wantCount4, github.SearchPageSize, true)
}

func TestProjectAssetFillSkipsUnidentifiedHistory(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, github.SearchPageSize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.cards.Set([]library.Card{{ID: sampleID1, Repo: fixtureProjectPath}})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	p := v.projects
	if f.searches != wantCount2 || len(p.matches.Peek().Items) != github.SearchPageSize || !p.hasMoreProjects() || p.filter.unknown.Peek() {
		t.Fatal(f, len(p.matches.Peek().Items), tt.Texts())
	}
	click(t, tt, v.tr(keyLibraryAll)())
	if !tt.HasText(fixtureProjectPath) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectAssetFillStopsOnBudgetWithStaleCache(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, github.SearchPageSize}}
	at := time.Now().Add(-github.ReleaseCacheTTL - time.Minute)
	for i := range github.SearchPageSize {
		id := i + indexStep
		if err := v.app.GitHub.RecordEmptyReleases(t.Context(), testOrg, fmt.Sprintf(fillRepoFormat, id), int64(id), at); err != nil {
			t.Fatal(err)
		}
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fixtureSearchEndpoint {
			return f.respond(req)
		}
		return nil, network.ErrBudget
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	p := v.projects
	if f.searches != singleItem || len(p.matches.Peek().Items) != emptyCount || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.page.Set(pageDownloads)
	tt.Frame()
	v.page.Set(pageRelease)
	tt.Frame()
	if f.searches != singleItem || f.checks != emptyCount || !tt.HasText(v.tr(keyAssetRetry)()) || !tt.HasText(v.tr(keyQuotaExhausted)()) {
		t.Fatal(f, tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if f.searches != wantCount2 || f.checks != wantCount2*github.SearchPageSize || len(p.matches.Peek().Items) != github.SearchPageSize || p.filter.unknown.Peek() {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillRetriesAnonymousFailureWithStaleCache(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, github.SearchPageSize}}
	at := time.Now().Add(-github.ReleaseCacheTTL - time.Minute)
	if err := v.app.GitHub.RecordEmptyReleases(t.Context(), testOrg, fmt.Sprintf(fillRepoFormat, sampleID1), sampleID1, at); err != nil {
		t.Fatal(err)
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fmt.Sprintf(fillReleasePath, sampleID1) {
			return projectResponse(http.StatusServiceUnavailable, emptyString), nil
		}
		return f.respond(req)
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	p := v.projects
	if f.searches != singleItem || f.checks != github.SearchPageSize-singleItem || len(p.matches.Peek().Items) != wantCount2 ||
		p.filter.unknown.Peek() || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	rows := p.matches.Peek().Items
	if f.searches != wantCount2 || f.checks != wantCount2*github.SearchPageSize || len(rows) != github.SearchPageSize ||
		rows[firstIndex].ID != sampleID1 || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillReusesPresenceAcrossSearches(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, github.SearchPageSize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	search := func(term string, checks int) {
		t.Helper()
		v.queryRelease(term)
		tt.Advance(time.Second)
		tt.Frame()
		if f.checks != checks || len(v.projects.matches.Peek().Items) != github.SearchPageSize || v.projects.filter.busy.Peek() {
			t.Fatal(f, tt.Texts())
		}
	}
	total := len(f.counts) * github.SearchPageSize
	search(testTool, total)
	search(testRepo, total)
	row := v.projects.matches.Peek().Items[firstIndex]
	if err := v.app.GitHub.InvalidateReleasePreview(t.Context(), row.Owner, row.Repo); err != nil {
		t.Fatal(err)
	}
	search(testTool, total+singleItem)
}

func TestProjectAssetFillRetryAndStop(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{sampleCount3, sampleCount4}, failPage: wantCount2}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	if f.searches != wantCount2 || p.retry.Peek() != wantCount2 || len(p.matches.Peek().Items) != sampleCount3 || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
	f.failPage = emptyCount
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if f.searches != wantCount3 || f.checks != wantCount2*github.SearchPageSize || len(p.matches.Peek().Items) != sampleCount7 || p.hasMoreProjects() {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillSwitch(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{emptyCount, sampleCount3, sampleCount4}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	click(t, tt, v.tr(keyFilterReleases)())
	if f.searches != singleItem || f.checks != github.SearchPageSize {
		t.Fatal(f)
	}
	var deliver func()
	v.post = func(fn func()) { deliver = fn }
	click(t, tt, v.tr(keyFilterAssets)())
	if f.searches != wantCount2 || deliver == nil || !p.filter.busy.Peek() || p.hasMoreProjects() {
		t.Fatal(f, tt.Texts())
	}
	click(t, tt, v.tr(keyLibraryAll)())
	deliver()
	tt.Frame()
	if len(p.pages) != singleItem || len(p.matches.Peek().Items) != github.SearchPageSize || p.filter.busy.Peek() || f.checks != github.SearchPageSize {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillWaitsForRetryAfterNavigation(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{sampleCount3, sampleCount4}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	click(t, tt, v.tr(keyFilterReleases)())
	post := v.post
	var deliver func()
	v.post = func(fn func()) { deliver = fn }
	click(t, tt, v.tr(keyFilterAssets)())
	if f.searches != wantCount2 || deliver == nil || !p.filter.busy.Peek() {
		t.Fatal(f, tt.Texts())
	}
	v.post = post
	v.page.Set(pageDownloads)
	tt.Frame()
	v.page.Set(pageRelease)
	tt.Frame()
	deliver()
	tt.Advance(time.Second)
	tt.Frame()
	if len(p.pages) != singleItem || f.checks != github.SearchPageSize || p.filter.busy.Peek() ||
		len(p.matches.Peek().Items) != sampleCount3 || !tt.HasText(v.tr(keyAssetRetry)()) || !tt.HasText(v.tr(keyFilterIncomplete)()) {
		t.Fatal(f, len(p.pages), tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if len(p.pages) != wantCount2 || f.checks != wantCount2*github.SearchPageSize ||
		len(p.matches.Peek().Items) != sampleCount7 || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillBoundaries(t *testing.T) {
	for _, partial := range []bool{true, false} {
		tt, v := projectDefaultFixture(t, languageChinese)
		f := fillFixture{counts: make([]int, github.SearchMaxPage+menuPageStep), partial: partial}
		v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
		v.queryRelease(testTool)
		tt.Advance(time.Second)
		tt.Frame()
		expected, notice := github.SearchMaxPage, keyProjectLimit
		if partial {
			expected, notice = firstMenuPage, keyProjectPartial
		}
		if f.searches != expected || f.checks != expected*github.SearchPageSize || !tt.HasText(v.tr(notice)()) || tt.HasText(v.tr(keyProjectMore)()) || v.projects.filter.busy.Peek() {
			t.Fatal(f, tt.Texts())
		}
	}
}
