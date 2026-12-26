package ui

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	fillPageParam     = "page"
	fillSizeParam     = "per_page"
	fillMaxPages      = network.SearchFetchSize / app.SearchDisplaySize
	fillOwner         = "Org"
	fillSearchFormat  = `{"total_count":%d,"incomplete_results":%t,"items":[%s]}`
	fillRowFormat     = `{"id":%[1]d,"name":"app%[1]d","owner":{"login":"Org"},"full_name":"Org/app%[1]d","private":false}`
	fillReleasePath   = "/repos/Org/app%d/releases"
	fillReleaseFormat = `[{"id":4,"tag_name":"v2","assets":[{"id":5,"name":"app.zip","size":2048,"browser_download_url":"https://github.com/Org/app%d/releases/download/v2/app.zip"}]}]`
	fillComma         = ","
	fillThirdMatches  = 17
	fillCachedID      = app.SearchDisplaySize + wantCount2
	fillRepoFormat    = "app%d"
	fillProgressImage = "project-asset-progress-"
)

type fillFixture struct {
	counts           []int
	searches, checks int
	partial          bool
}

func (f *fillFixture) respond(r *http.Request) (*http.Response, error) {
	if r.URL.Path == fixtureSearchEndpoint {
		f.searches++
		query := r.URL.Query()
		if query.Get(fillPageParam) != strconv.Itoa(firstMenuPage) || query.Get(fillSizeParam) != strconv.Itoa(network.SearchFetchSize) {
			return nil, github.ErrSearchResponse
		}
		total := len(f.counts) * app.SearchDisplaySize
		rows := make([]string, min(total, network.SearchFetchSize))
		for i := range rows {
			rows[i] = fmt.Sprintf(fillRowFormat, i+indexStep)
		}
		return projectResponse(http.StatusOK, fmt.Sprintf(fillSearchFormat, total, f.partial, strings.Join(rows, fillComma))), nil
	}
	var id int
	if _, err := fmt.Sscanf(r.URL.Path, fillReleasePath, &id); err != nil {
		return nil, err
	}
	f.checks++
	idx := id - indexStep
	if idx%app.SearchDisplaySize < f.counts[idx/app.SearchDisplaySize] {
		return projectResponse(http.StatusOK, fmt.Sprintf(fillReleaseFormat, id)), nil
	}
	return projectResponse(http.StatusOK, fixtureProjectVersions), nil
}

func TestProjectAssetFillProgress(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectDefaultFixture(t, lang)
			p := v.projects
			f := fillFixture{counts: []int{sampleCount3, sampleCount4}}
			v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
			var queue []func()
			v.post = func(fn func()) { queue = append(queue, fn) }
			step := func() {
				t.Helper()
				if len(queue) == emptyCount {
					t.Fatal(f, tt.Texts())
				}
				next := queue[firstIndex]
				queue = queue[indexStep:]
				next()
				tt.Frame()
			}
			v.queryRelease(testTool)
			tt.Frame()
			for !p.filter.busy.Peek() {
				step()
			}
			if len(p.displayedItems()) != emptyCount {
				t.Fatal(p.displayedItems())
			}
			tt.Advance(searchDelay)
			tt.Frame()
			if !p.showResultsMotion() {
				t.Fatal(tt.Texts())
			}
			for !p.filter.appending() {
				step()
			}
			tt.Advance(searchDelay)
			tt.Frame()
			if p.showResultsMotion() || len(p.matches.Peek().Items) != singleItem || p.matches.Peek().Items[firstIndex].ID != sampleID1 || f.searches != singleItem {
				t.Fatal(f, tt.Texts())
			}
			for len(p.matches.Peek().Items) < sampleCount3 {
				step()
			}
			before, found := tt.AccessByRole(ui.RoleList, emptyString)
			if !found {
				t.Fatal(tt.Texts())
			}
			tt.Advance(searchSlowAfter)
			tt.Frame()
			if len(p.matches.Peek().Items) != sampleCount3 || !p.filter.appending() || !tt.HasText(v.tr(keyFilterCancel)()) {
				t.Fatal(f, tt.Texts())
			}
			menuPreview(t, tt, fillProgressImage+lang)
			list, found := tt.AccessByRole(ui.RoleList, emptyString)
			button, visible := tt.Find(v.tr(keyFilterCancel)())
			// The strip is centered on the cancel button. Compare its edges
			// with the list and the panel bottom before the strip appeared.
			top := button.Center().Y - dip50/centerDivisor
			if !found || !visible || top-(list.Bounds.Y+list.Bounds.H) < dip8 ||
				before.Bounds.Y+before.Bounds.H-(top+dip50) < dip16 {
				t.Fatal(before.Bounds, list.Bounds, button)
			}
			v.background = func(func()) {}
			tt.ClickAt(p.list.buttons[sampleID1].LayoutBounds().Center())
			tt.Frame()
			if p.choosing.Peek() != sampleID1 {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyLibraryAll)())
			for len(queue) > emptyCount {
				step()
			}
			if p.filter.busy.Peek() || len(p.matches.Peek().Items) != app.SearchDisplaySize || len(p.pages) != singleItem {
				t.Fatal(f, tt.Texts())
			}
		})
	}
}

func TestProjectAssetProgressKeepsDisplacedChoice(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	// The cached second hit in batch two fills the last slot before the
	// earlier, uncached hit displaces it from the visible prefix.
	f := fillFixture{counts: []int{app.SearchDisplaySize - singleItem, wantCount2}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	cached := github.SearchResult{ID: fillCachedID, Owner: fillOwner, Repo: fmt.Sprintf(fillRepoFormat, fillCachedID)}
	if _, err := v.app.ProjectReleases(t.Context(), v.app.Account.Snapshot(), []github.SearchResult{cached}, true); err != nil {
		t.Fatal(err)
	}
	var queue []func()
	v.post = func(fn func()) { queue = append(queue, fn) }
	step := func() {
		t.Helper()
		if len(queue) == emptyCount {
			t.Fatal(f, tt.Texts())
		}
		next := queue[firstIndex]
		queue = queue[indexStep:]
		next()
		tt.Frame()
	}
	v.queryRelease(testTool)
	tt.Frame()
	for len(p.matches.Peek().Items) < app.SearchDisplaySize {
		step()
	}
	last := app.SearchDisplaySize - singleItem
	if p.matches.Peek().Items[last].ID != fillCachedID {
		t.Fatal(p.matches.Peek().Items)
	}
	tt.Scroll(p.list.buttons[sampleID1].LayoutBounds().Center(), dip0, p.list.scroll.MaxY())
	tt.Advance(time.Second)
	tt.Frame()
	v.background = func(func()) {}
	tt.ClickAt(p.list.buttons[fillCachedID].LayoutBounds().Center())
	tt.Frame()
	if p.choosing.Peek() != fillCachedID {
		t.Fatal(tt.Texts())
	}
	for len(queue) != emptyCount {
		step()
	}
	rows := p.matches.Peek().Items
	if len(rows) != app.SearchDisplaySize || rows[last].ID != fillCachedID-singleItem || !p.hasMoreProjects() || p.choosing.Peek() != fillCachedID {
		t.Fatal(p.choosing.Peek(), tt.Texts())
	}
	// A real exclusion must still cancel the lookup.
	fact := p.filter.facts[fillCachedID]
	fact.presence = github.NoReleases
	p.filter.facts[fillCachedID] = fact
	p.updateMatches()
	if p.choosing.Peek() != unsetID {
		t.Fatal(p.choosing.Peek())
	}
}

func TestProjectAssetFillCacheBeforeFirstMiss(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{wantCount2}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	cached := github.SearchResult{ID: sampleID2, Owner: fillOwner, Repo: fmt.Sprintf(fillRepoFormat, sampleID2)}
	if _, err := v.app.ProjectReleases(t.Context(), v.app.Account.Snapshot(), []github.SearchResult{cached}, true); err != nil {
		t.Fatal(err)
	}
	checked := false
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != fixtureSearchEndpoint && !checked {
			checked = true
			items := p.matches.Peek().Items
			if !p.filter.appending() || len(items) != singleItem || items[firstIndex].ID != cached.ID {
				t.Fatal(items)
			}
		}
		return f.respond(r)
	})
	v.queryRelease(testTool)
	tt.Frame()
	rows := p.matches.Peek().Items
	if !checked || f.checks != app.SearchDisplaySize || len(rows) != wantCount2 || rows[firstIndex].ID != sampleID1 || rows[indexStep].ID != cached.ID {
		t.Fatal(f, rows)
	}
}

func TestProjectAssetFillStopsAtDisplayLimit(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: make([]int, fillMaxPages)}
	for i := range f.counts {
		f.counts[i] = app.SearchDisplaySize
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	v.app.ClearProjectSearch()
	for i := range fillMaxPages {
		want := (i + indexStep) * app.SearchDisplaySize
		if f.searches != singleItem || f.checks != want || len(p.matches.Peek().Items) != want || len(p.remaining) != network.SearchFetchSize-want || p.hasMoreProjects() != (want < network.SearchFetchSize) {
			t.Fatal(i, f, len(p.remaining), tt.Texts())
		}
		if p.hasMoreProjects() {
			p.moreProjects()
			tt.Frame()
		}
	}
}

func TestProjectFailedRepeatKeepsLocalPagination(t *testing.T) {
	for _, partial := range []bool{false, true} {
		tt, v := projectFixture(t, languageChinese)
		p := v.projects
		f := fillFixture{counts: make([]int, fillMaxPages), partial: partial}
		v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
		v.queryRelease(testTool)
		tt.Frame()
		v.app.ClearProjectSearch()
		attempts := emptyCount
		v.app.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
			attempts++
			return nil, network.ErrBudget
		})
		v.queryRelease(testTool)
		tt.Frame()
		if !p.retry.Peek() || p.hasMoreProjects() != !partial || len(p.matches.Peek().Items) != app.SearchDisplaySize {
			t.Fatal(partial, p.retry.Peek(), p.hasMoreProjects(), tt.Texts())
		}
		tt.Scroll(p.list.buttons[sampleID1].LayoutBounds().Center(), dip0, p.list.scroll.MaxY())
		tt.Advance(time.Second)
		tt.Frame()
		want := app.SearchDisplaySize
		if partial {
			if tt.HasText(v.tr(keyProjectMore)()) {
				t.Fatal(tt.Texts())
			}
		} else {
			click(t, tt, v.tr(keyProjectMore)())
			want += app.SearchDisplaySize
		}
		if attempts != singleItem || len(p.matches.Peek().Items) != want || !p.retry.Peek() {
			t.Fatal(partial, attempts, tt.Texts())
		}
	}
}

func TestProjectRetryNavigationKeepsConfirmedRows(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{app.SearchDisplaySize, app.SearchDisplaySize, app.SearchDisplaySize}}
	const failedID = app.SearchDisplaySize + indexStep
	const total = wantCount2 * app.SearchDisplaySize
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == fmt.Sprintf(fillReleasePath, failedID) {
			return projectResponse(http.StatusServiceUnavailable, emptyString), nil
		}
		return f.respond(req)
	})
	v.queryRelease(testTool)
	tt.Frame()
	p.moreProjects()
	tt.Advance(time.Second)
	tt.Frame()
	if len(p.matches.Peek().Items) != total || f.checks != total-singleItem || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
	background := v.background
	var pending func()
	v.background = func(fn func()) { pending = fn }
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	v.background = background
	if pending == nil || !p.filter.busy.Peek() {
		t.Fatal(tt.Texts())
	}
	v.page.Set(pageDownloads)
	tt.Frame()
	pending()
	v.page.Set(pageRelease)
	tt.Advance(time.Second)
	tt.Frame()
	rows := p.matches.Peek().Items
	if len(rows) != total-singleItem || rows[firstIndex].ID != sampleID1 || rows[app.SearchDisplaySize].ID != failedID+indexStep ||
		f.checks != len(rows) || p.hasMoreProjects() || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, len(rows), tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if len(p.matches.Peek().Items) != total || f.checks != total || f.searches != singleItem || !p.hasMoreProjects() {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetRetryBeyondDisplayLimit(t *testing.T) {
	const secondBatchEnd = wantCount2 * app.SearchDisplaySize
	for _, failedID := range []int{app.SearchDisplaySize + indexStep, fillCachedID, secondBatchEnd} {
		t.Run(strconv.Itoa(failedID), func(t *testing.T) {
			tt, v := projectDefaultFixture(t, languageChinese)
			p := v.projects
			f := fillFixture{counts: []int{app.SearchDisplaySize - singleItem, app.SearchDisplaySize, app.SearchDisplaySize}}
			attempts := emptyCount
			v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == fmt.Sprintf(fillReleasePath, failedID) {
					attempts++
					if attempts <= wantCount2 {
						return projectResponse(http.StatusServiceUnavailable, emptyString), nil
					}
				}
				return f.respond(req)
			})
			v.queryRelease(testTool)
			tt.Advance(time.Second)
			tt.Frame()
			for attempt := singleItem; attempt <= wantCount2; attempt++ {
				if attempts != attempt || f.checks != secondBatchEnd-singleItem || len(p.matches.Peek().Items) != app.SearchDisplaySize ||
					!tt.HasText(v.tr(keyAssetRetry)()) || p.hasMoreProjects() {
					t.Fatal(attempts, f, p.hasMoreProjects(), tt.Texts())
				}
				click(t, tt, v.tr(keyAssetRetry)())
				tt.Frame()
			}
			if attempts != wantCount3 || f.checks != secondBatchEnd || f.searches != singleItem ||
				len(p.matches.Peek().Items) != app.SearchDisplaySize || !p.hasMoreProjects() || tt.HasText(v.tr(keyAssetRetry)()) {
				t.Fatal(attempts, f, tt.Texts())
			}
		})
	}
}

func TestProjectReleaseInterruptedSkipsUncheckedBatches(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: make([]int, fillMaxPages)}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	for range fillMaxPages - singleItem {
		p.moreProjects()
		tt.Frame()
	}
	limited := true
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if limited && req.URL.Path == fmt.Sprintf(fillReleasePath, app.SearchDisplaySize) {
			return nil, network.ErrBudget
		}
		f.checks++
		if req.URL.Path == fmt.Sprintf(fillReleasePath, app.SearchDisplaySize+indexStep) {
			return projectResponse(http.StatusOK, fixtureProjectVersions), nil
		}
		return projectResponse(http.StatusOK, fixtureProjectEmptyVersions), nil
	})
	click(t, tt, v.tr(keyFilterReleases)())
	tt.Frame()
	rows := p.matches.Peek().Items
	if len(rows) != singleItem || rows[firstIndex].ID != app.SearchDisplaySize || f.checks != app.SearchDisplaySize-singleItem ||
		!tt.HasText(v.tr(keyFilterUnverified)()) || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, len(rows), tt.Texts())
	}
	limited = false
	background := v.background
	var pending func()
	v.background = func(fn func()) { pending = fn }
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	checkSnapshot := func() {
		t.Helper()
		rows := p.matches.Peek().Items
		if pending == nil || !p.filter.busy.Peek() || len(rows) != singleItem || rows[firstIndex].ID != app.SearchDisplaySize ||
			p.resultCount() != v.tr(keyProjectSingle)() || !tt.HasText(v.tr(keyProjectSingle)()) {
			t.Fatal(len(rows), p.resultCount(), tt.Texts())
		}
	}
	checkSnapshot()
	// Rebuilding local matches must not publish the in-flight retry.
	p.merge()
	tt.Frame()
	checkSnapshot()
	// The retry resolves the unverified row before the second batch arrives.
	retry := pending
	pending = nil
	retry()
	tt.Frame()
	checkSnapshot()
	v.background = background
	pending()
	tt.Frame()
	rows = p.matches.Peek().Items
	if len(rows) != singleItem || rows[firstIndex].ID != app.SearchDisplaySize+indexStep || f.checks != network.SearchFetchSize ||
		f.searches != singleItem || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetInterruptedSkipsUncheckedBatches(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: make([]int, fillMaxPages)}
	f.counts[firstIndex] = singleItem
	f.counts[indexStep] = app.SearchDisplaySize
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	for range fillMaxPages - singleItem {
		p.moreProjects()
		tt.Frame()
	}
	if len(p.matches.Peek().Items) != network.SearchFetchSize {
		t.Fatal(tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == fmt.Sprintf(fillReleasePath, sampleID2) {
			return nil, network.ErrBudget
		}
		return f.respond(r)
	})
	click(t, tt, v.tr(keyFilterAssets)())
	if f.checks != singleItem || len(p.matches.Peek().Items) != app.SearchDisplaySize ||
		p.hasMoreProjects() || !tt.HasText(v.tr(keyAssetStatusUnknown)()) || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, p.hasMoreProjects(), tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	click(t, tt, v.tr(keyAssetRetry)())
	rows := p.matches.Peek().Items
	if f.searches != singleItem || f.checks != wantCount2*app.SearchDisplaySize || len(rows) != app.SearchDisplaySize ||
		rows[firstIndex].ID != sampleID1 || rows[indexStep].ID != app.SearchDisplaySize+indexStep ||
		!p.hasMoreProjects() || tt.HasText(v.tr(keyAssetStatusUnknown)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectFailedRepeatAppliesChangedFilter(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{emptyCount, sampleCount3}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	p.moreProjects()
	tt.Frame()
	v.app.ClearProjectSearch()
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == fixtureSearchEndpoint {
			return nil, network.ErrBudget
		}
		return f.respond(r)
	})
	var pending func()
	background := v.background
	v.background = func(fn func()) { pending = fn }
	v.queryRelease(testTool)
	tt.Frame()
	click(t, tt, v.tr(keyFilterAssets)())
	if pending == nil || !p.loading.Peek() || p.filter.busy.Peek() {
		t.Fatal(tt.Texts())
	}
	v.background = background
	pending()
	tt.Frame()
	rows := p.matches.Peek().Items
	if !p.retry.Peek() || !tt.HasText(v.tr(keyAssetRetry)()) || p.filter.unknown.Peek() ||
		f.checks != wantCount2*app.SearchDisplaySize || len(rows) != sampleCount3 || rows[firstIndex].ID != app.SearchDisplaySize+indexStep {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectCancelledRepeatKeepsPartialRetry(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{emptyCount, emptyCount}, partial: true}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetRetry)()) || p.hasMoreProjects() {
		t.Fatal(tt.Texts())
	}
	var late func()
	post := v.post
	v.post = func(fn func()) { late = fn }
	f.partial = false
	v.queryRelease(testTool)
	tt.Frame()
	if late == nil || !p.loading.Peek() || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(tt.Texts())
	}
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	v.post = post
	late()
	tt.Frame()
	if p.loading.Peek() || p.hasMoreProjects() || !tt.HasText(v.tr(keyProjectPartial)()) || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	if !p.hasMoreProjects() || tt.HasText(v.tr(keyAssetRetry)()) || tt.HasText(v.tr(keyProjectPartial)()) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectAssetFillAfterBrowsingAll(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{app.SearchDisplaySize, app.SearchDisplaySize, app.SearchDisplaySize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	for range wantCount2 {
		p.moreProjects()
	}
	tt.Frame()
	if len(p.remaining) != emptyCount || f.searches != singleItem || f.checks != emptyCount || len(p.matches.Peek().Items) != wantCount3*app.SearchDisplaySize {
		t.Fatal(f, tt.Texts())
	}
	click(t, tt, v.tr(keyFilterAssets)())
	for i := range wantCount3 {
		want := (i + indexStep) * app.SearchDisplaySize
		if f.searches != singleItem || f.checks != want || len(p.matches.Peek().Items) != want || p.filter.unknown.Peek() || p.hasMoreProjects() != (i < wantCount2) {
			t.Fatal(i, f, tt.Texts())
		}
		if p.hasMoreProjects() {
			p.moreProjects()
			tt.Frame()
		}
	}
}

func TestProjectAssetFillBatches(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{sampleCount6, emptyCount, fillThirdMatches, app.SearchDisplaySize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	check := func(pages, count int, more bool) {
		t.Helper()
		rows := p.matches.Peek().Items
		if f.searches != singleItem || len(p.pages) != pages || f.checks != pages*app.SearchDisplaySize || len(rows) != count || p.hasMoreProjects() != more || p.filter.busy.Peek() {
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
	check(wantCount3, app.SearchDisplaySize, true)
	tt.Scroll(p.list.buttons[sampleID1].LayoutBounds().Center(), dip0, p.list.scroll.MaxY())
	tt.Advance(time.Second)
	tt.Frame()
	lastID := p.matches.Peek().Items[app.SearchDisplaySize-lastIndexOffset].ID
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
	if len(p.matches.Peek().Items) != app.SearchDisplaySize || !p.filter.busy.Peek() || !tt.HasText(v.tr(keyProjectLoading)()) {
		t.Fatal(tt.Texts())
	}
	deliver()
	tt.Frame()
	if p.list.buttons[lastID].LayoutBounds() != before {
		t.Fatal(before, p.list.buttons[lastID].LayoutBounds())
	}
	check(wantCount4, wantCount2*app.SearchDisplaySize, true)
	p.moreProjects()
	tt.Frame()
	check(wantCount4, sampleCount6+fillThirdMatches+app.SearchDisplaySize, false)
	click(t, tt, v.tr(keyLibraryAll)())
	if len(p.matches.Peek().Items) != wantCount4*app.SearchDisplaySize {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyFilterAssets)())
	check(wantCount4, app.SearchDisplaySize, true)
}

func TestProjectAssetFillSkipsUnidentifiedHistory(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, app.SearchDisplaySize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.cards.Set([]library.Card{{ID: sampleID1, Repo: fixtureProjectPath}})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	p := v.projects
	if f.searches != singleItem || len(p.matches.Peek().Items) != app.SearchDisplaySize || !p.hasMoreProjects() || p.filter.unknown.Peek() {
		t.Fatal(f, len(p.matches.Peek().Items), tt.Texts())
	}
	click(t, tt, v.tr(keyLibraryAll)())
	if !tt.HasText(fixtureProjectPath) {
		t.Fatal(tt.Texts())
	}
}

func TestProjectAssetFillStopsOnBudgetWithStaleCache(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, app.SearchDisplaySize}}
	at := time.Now().Add(-github.ReleaseCacheTTL - time.Minute)
	for i := range app.SearchDisplaySize {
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
	if f.searches != singleItem || f.checks != wantCount2*app.SearchDisplaySize || len(p.matches.Peek().Items) != app.SearchDisplaySize || p.filter.unknown.Peek() {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillRetriesAnonymousFailureWithStaleCache(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, app.SearchDisplaySize}}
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
	if f.searches != singleItem || f.checks != app.SearchDisplaySize-singleItem || len(p.matches.Peek().Items) != wantCount2 ||
		p.filter.unknown.Peek() || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	rows := p.matches.Peek().Items
	if f.searches != singleItem || f.checks != wantCount2*app.SearchDisplaySize || len(rows) != app.SearchDisplaySize ||
		rows[firstIndex].ID != sampleID1 || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillReusesPresenceAcrossSearches(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	f := fillFixture{counts: []int{sampleCount3, app.SearchDisplaySize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	search := func(term string, checks int) {
		t.Helper()
		v.queryRelease(term)
		tt.Advance(time.Second)
		tt.Frame()
		if f.checks != checks || len(v.projects.matches.Peek().Items) != app.SearchDisplaySize || v.projects.filter.busy.Peek() {
			t.Fatal(f, tt.Texts())
		}
	}
	total := len(f.counts) * app.SearchDisplaySize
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
	f := fillFixture{counts: []int{sampleCount3, sampleCount4, app.SearchDisplaySize}}
	v.app.GitHub.HTTP = releaseHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == fmt.Sprintf(fillReleasePath, app.SearchDisplaySize+indexStep) {
			return nil, network.ErrBudget
		}
		return f.respond(r)
	})
	v.queryRelease(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	if f.searches != singleItem || !p.filter.unknown.Peek() || f.checks != app.SearchDisplaySize || len(p.pages) != wantCount2 || !tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
	v.app.ClearProjectSearch()
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if f.searches != singleItem || f.checks != wantCount3*app.SearchDisplaySize || len(p.matches.Peek().Items) != app.SearchDisplaySize || !p.hasMoreProjects() {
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
	if f.searches != singleItem || f.checks != app.SearchDisplaySize {
		t.Fatal(f)
	}
	var deliver func()
	v.post = func(fn func()) { deliver = fn }
	click(t, tt, v.tr(keyFilterAssets)())
	if f.searches != singleItem || deliver == nil || !p.filter.busy.Peek() || p.hasMoreProjects() {
		t.Fatal(f, tt.Texts())
	}
	click(t, tt, v.tr(keyLibraryAll)())
	deliver()
	tt.Frame()
	if len(p.pages) != singleItem || len(p.matches.Peek().Items) != app.SearchDisplaySize || p.filter.busy.Peek() || f.checks != app.SearchDisplaySize {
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
	if f.searches != singleItem || deliver == nil || !p.filter.busy.Peek() {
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
	if len(p.pages) != singleItem || f.checks != app.SearchDisplaySize || p.filter.busy.Peek() ||
		len(p.matches.Peek().Items) != sampleCount3 || !tt.HasText(v.tr(keyAssetRetry)()) || !tt.HasText(v.tr(keyFilterIncomplete)()) {
		t.Fatal(f, len(p.pages), tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	tt.Frame()
	if len(p.pages) != wantCount2 || f.checks != wantCount2*app.SearchDisplaySize ||
		len(p.matches.Peek().Items) != sampleCount7 || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectAssetFillBoundaries(t *testing.T) {
	for _, partial := range []bool{true, false} {
		tt, v := projectDefaultFixture(t, languageChinese)
		f := fillFixture{counts: make([]int, fillMaxPages+menuPageStep), partial: partial}
		v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
		v.queryRelease(testTool)
		tt.Advance(time.Second)
		tt.Frame()
		expected, notice := fillMaxPages, keyProjectLimit
		if partial {
			expected, notice = firstMenuPage, keyProjectPartial
		}
		if f.searches != singleItem || len(v.projects.pages) != expected || f.checks != expected*app.SearchDisplaySize || !tt.HasText(v.tr(notice)()) || tt.HasText(v.tr(keyProjectMore)()) || v.projects.filter.busy.Peek() {
			t.Fatal(f, tt.Texts())
		}
	}
}
