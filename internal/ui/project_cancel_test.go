package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

const interruptedFilterPreview = "project-filter-interrupted-"

func TestProjectFocusedEscapeDuringSearchAndFilter(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{sampleCount3, emptyCount}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.input.Set(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	tt.KeyPress(ui.Cmd, ui.KeyK)
	tt.Frame()
	background := v.background
	var pending func()
	v.background = func(fn func()) { pending = fn }
	submit := func() {
		t.Helper()
		pending = nil
		tt.KeyPress(noModifiers, ui.KeyEnter)
		tt.Frame()
		if !p.field.Focused() || !p.loading.Peek() || pending == nil {
			t.Fatal(tt.Texts())
		}
	}
	submit()
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	pending()
	tt.Frame()
	if p.loading.Peek() || f.searches != emptyCount || p.filter.scope() != scopeAssets {
		t.Fatal(f, tt.Texts())
	}
	submit()
	search := pending
	pending = nil
	search()
	tt.Advance(searchSlowAfter)
	tt.Frame()
	if !p.field.Focused() || !p.filter.busy.Peek() || pending == nil || !tt.HasText(v.tr(keyFilterCancel)()) {
		t.Fatal(tt.Texts())
	}
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	v.background = background
	pending()
	tt.Frame()
	if p.filter.scope() != scopeAll || p.filter.busy.Peek() || f.searches != singleItem || f.checks != emptyCount ||
		len(p.matches.Peek().Items) != app.SearchDisplaySize || !p.hasMoreProjects() ||
		tt.HasText(v.tr(keyFilterEmpty)()) || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectFocusedEscapeRestoresLoadedRows(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{emptyCount, sampleCount3}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	p.moreProjects()
	tt.Frame()
	background := v.background
	var pending func()
	v.background = func(fn func()) { pending = fn }
	click(t, tt, v.tr(keyFilterAssets)())
	tt.KeyPress(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !p.field.Focused() || pending == nil || !p.filter.busy.Peek() {
		t.Fatal(tt.Texts())
	}
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	v.background = background
	pending()
	tt.Frame()
	if p.filter.scope() != scopeAll || p.filter.busy.Peek() || f.checks != emptyCount ||
		len(p.matches.Peek().Items) != wantCount2*app.SearchDisplaySize ||
		tt.HasText(v.tr(keyAssetStatusUnknown)()) || tt.HasText(v.tr(keyAssetRetry)()) {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectRetryAppendAfterNavigation(t *testing.T) {
	for _, appended := range []bool{false, true} {
		tt, v := projectDefaultFixture(t, languageChinese)
		p := v.projects
		f := fillFixture{counts: []int{app.SearchDisplaySize, app.SearchDisplaySize, app.SearchDisplaySize}}
		v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
		v.queryRelease(testTool)
		tt.Frame()
		tt.Scroll(p.list.buttons[sampleID1].LayoutBounds().Center(), dip0, p.list.scroll.MaxY())
		tt.Advance(time.Second)
		tt.Frame()
		// Interrupt either the queued local append or the subsequent check.
		post, background := v.post, v.background
		var late func()
		if appended {
			v.background = func(fn func()) { late = fn }
		} else {
			v.post = func(fn func()) { late = fn }
		}
		click(t, tt, v.tr(keyProjectMore)())
		if late == nil || !p.filter.busy.Peek() {
			t.Fatal(appended, tt.Texts())
		}
		v.post, v.background = post, background
		v.page.Set(pageDownloads)
		tt.Frame()
		v.page.Set(pageRelease)
		tt.Advance(time.Second)
		tt.Frame()
		if f.checks != app.SearchDisplaySize || len(p.matches.Peek().Items) != app.SearchDisplaySize ||
			!tt.HasText(v.tr(keyFilterIncomplete)()) || p.filter.busy.Peek() || p.hasMoreProjects() {
			t.Fatal(appended, f, tt.Texts())
		}
		click(t, tt, v.tr(keyAssetRetry)())
		late()
		tt.Frame()
		rows := p.matches.Peek().Items
		if len(rows) != wantCount2*app.SearchDisplaySize || f.checks != len(rows) || f.searches != singleItem ||
			len(p.remaining) != app.SearchDisplaySize || !p.hasMoreProjects() || tt.HasText(v.tr(keyAssetRetry)()) {
			t.Fatal(appended, f, len(rows), tt.Texts())
		}
		for i, row := range rows {
			if row.ID != int64(i+indexStep) {
				t.Fatal(appended, i, row.ID)
			}
		}
	}
}

func TestProjectCancelledRepeatAfterFilterChange(t *testing.T) {
	for _, scope := range []projectScope{scopeAssets, scopeReleases} {
		t.Run(string(scope), func(t *testing.T) { checkCancelledFilterChange(t, scope) })
	}
}

func checkCancelledFilterChange(t *testing.T, scope projectScope) {
	tt, v := projectFixture(t, languageChinese)
	p := v.projects
	f := fillFixture{counts: []int{emptyCount, sampleCount3, emptyCount}}
	v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
	v.queryRelease(testTool)
	tt.Frame()
	p.moreProjects()
	tt.Frame()
	v.app.ClearProjectSearch()

	var pending func()
	background := v.background
	v.background = func(fn func()) { pending = fn }
	v.queryRelease(testTool)
	tt.Frame()
	click(t, tt, v.tr(string(scope))())
	tt.Advance(searchSlowAfter)
	tt.Frame()
	if pending == nil || !p.loading.Peek() || p.filter.busy.Peek() {
		t.Fatal(tt.Texts())
	}
	v.background = background
	click(t, tt, v.tr(keyProjectCancel)())
	pending()
	tt.Advance(time.Second)
	tt.Frame()
	if p.filter.scope() != scope || p.loading.Peek() || p.filter.busy.Peek() ||
		f.searches != singleItem || f.checks != emptyCount || len(p.matches.Peek().Items) != emptyCount ||
		!tt.HasText(v.tr(keyFilterIncomplete)()) || tt.HasText(v.tr(keyFilterEmpty)()) || p.hasMoreProjects() {
		t.Fatal(f, len(p.matches.Peek().Items), tt.Texts())
	}
	click(t, tt, v.tr(keyAssetRetry)())
	rows := p.matches.Peek().Items
	if f.searches != singleItem || p.filter.busy.Peek() || tt.HasText(v.tr(keyFilterIncomplete)()) {
		t.Fatal(f, tt.Texts())
	}
	if scope == scopeReleases {
		if f.checks != wantCount2*app.SearchDisplaySize || len(rows) != f.checks || !p.hasMoreProjects() {
			t.Fatal(f, tt.Texts())
		}
	} else if f.checks != wantCount3*app.SearchDisplaySize || len(rows) != sampleCount3 || rows[firstIndex].ID != app.SearchDisplaySize+indexStep {
		t.Fatal(f, tt.Texts())
	}
}

func TestProjectInterruptedBeforeFirstCheck(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			tt, v := projectFixture(t, lang)
			p := v.projects
			f := fillFixture{counts: []int{sampleCount3}}
			v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
			v.queryRelease(testTool)
			tt.Frame()
			var pending func()
			background := v.background
			v.background = func(fn func()) { pending = fn }
			click(t, tt, v.tr(keyFilterAssets)())
			tt.Advance(searchDelay)
			tt.Frame()
			if pending == nil || !p.filter.busy.Peek() {
				t.Fatal(tt.Texts())
			}
			v.background = background
			v.page.Set(pageDownloads)
			tt.Frame()
			pending()
			tt.Frame()
			v.page.Set(pageRelease)
			tt.Advance(time.Second)
			tt.Frame()
			if f.checks != emptyCount || len(p.matches.Peek().Items) != emptyCount || p.resultCount() != emptyString ||
				!tt.HasText(v.tr(keyFilterIncomplete)()) || tt.HasText(v.tr(keyFilterEmpty)()) || tt.HasText(v.tr(keyProjectMore)()) {
				t.Fatal(f, tt.Texts())
			}
			menuPreview(t, tt, interruptedFilterPreview+lang)
			click(t, tt, v.tr(keyAssetRetry)())
			if f.searches != singleItem || f.checks != app.SearchDisplaySize ||
				len(p.matches.Peek().Items) != sampleCount3 || tt.HasText(v.tr(keyFilterIncomplete)()) {
				t.Fatal(f, tt.Texts())
			}
		})
	}
}

func TestProjectCancelledRepeatRestoresMore(t *testing.T) {
	// Cancel before the local append, and after it while its checks are pending.
	for _, appendFirst := range []bool{false, true} {
		tt, v := projectDefaultFixture(t, languageChinese)
		p := v.projects
		f := fillFixture{counts: []int{app.SearchDisplaySize, app.SearchDisplaySize, app.SearchDisplaySize}}
		v.app.GitHub.HTTP = releaseHTTPFunc(f.respond)
		v.queryRelease(testTool)
		tt.Frame()
		v.app.ClearProjectSearch()
		tt.Scroll(p.list.buttons[sampleID1].LayoutBounds().Center(), dip0, p.list.scroll.MaxY())
		tt.Advance(time.Second)
		tt.Frame()
		var queue []func()
		post := v.post
		v.post = func(fn func()) { queue = append(queue, fn) }
		click(t, tt, v.tr(keyProjectMore)())
		if !p.filter.busy.Peek() || len(queue) != singleItem {
			t.Fatal(appendFirst, tt.Texts())
		}
		if appendFirst {
			next := queue[firstIndex]
			queue = queue[indexStep:]
			next()
			tt.Frame()
		}
		click(t, tt, v.tr(keyCatSearch)())
		if !p.loading.Peek() {
			t.Fatal(appendFirst, tt.Texts())
		}
		tt.KeyPress(noModifiers, ui.KeyEscape)
		tt.Frame()
		v.post = post
		for _, late := range queue {
			late()
		}
		tt.Advance(time.Second)
		tt.Frame()
		if len(p.matches.Peek().Items) != app.SearchDisplaySize || !p.hasMoreProjects() ||
			p.filter.busy.Peek() || tt.HasText(v.tr(keyAssetRetry)()) {
			t.Fatal(appendFirst, len(p.remaining), p.filter.limit, tt.Texts())
		}
		tt.Scroll(p.list.buttons[app.SearchDisplaySize].LayoutBounds().Center(), dip0, p.list.scroll.MaxY())
		tt.Advance(time.Second)
		tt.Frame()
		click(t, tt, v.tr(keyProjectMore)())
		rows := p.matches.Peek().Items
		if len(rows) != wantCount2*app.SearchDisplaySize || rows[app.SearchDisplaySize].ID != app.SearchDisplaySize+indexStep ||
			!p.hasMoreProjects() || f.searches != wantCount2 || f.checks != wantCount2*app.SearchDisplaySize {
			t.Fatal(appendFirst, f, tt.Texts())
		}
	}
}
