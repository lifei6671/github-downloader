package ui

import (
	"encoding/base64"
	"fmt"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

const (
	testProjectOwner   = "example-org"
	testProjectTitle   = "Example App"
	testProjectName    = "example-app-%d"
	testProjectDesc    = "An example desktop application for capturing and sharing screenshots."
	testProjectLang    = "Go"
	testProjectPreview = "project-list-"
	testProjectIcons   = "project-result-icons"
)

func TestProjectResultCachedIcons(t *testing.T) {
	tt, v := projectFixture(t, languageChinese)
	v.input.Set(testTool)
	tt.Advance(time.Second)
	tt.Frame()
	transport := &marketIconFixture{}
	v.app.Library.Icons = library.NewIcons(v.app.Store, transport, t.TempDir())
	local := app.Project{SearchResult: github.SearchResult{ID: sampleID42, Owner: testProjectOwner, Repo: testTool, Description: testProjectDesc}, EntryID: sampleID1, Owned: true}
	market := app.Project{SearchResult: github.SearchResult{ID: sampleID2, Owner: testProjectOwner, Repo: testProjectLang, Description: testProjectDesc}, Market: true}
	online := app.Project{SearchResult: github.SearchResult{ID: sampleID3, Owner: testProjectOwner, Repo: testTool, Description: testProjectDesc}, Online: true}
	if _, err := v.app.Library.Icons.SetLocal(t.Context(), local.EntryID, local.Owner+pathSlash+local.Repo, brandPNG); err != nil {
		t.Fatal(err)
	}
	v.market.view.Set(&app.CatalogView{Icons: map[int64]catalog.ProjectIcon{
		local.ID:  {Data: testProjectTitle}, // an unusable market icon must not mask a personal one
		market.ID: {Data: base64.StdEncoding.EncodeToString([]byte(fixtureStaticProjectSVG)), SVG: true},
	}})
	var jobs []func()
	v.background = func(fn func()) { jobs = append(jobs, fn) }
	render := func(rows ...app.Project) {
		v.projects.matches.Set(app.SearchMatches{Items: rows})
		tt.Frame()
		tt.Frame()
	}
	render(local, market, online)
	if len(jobs) != wantCount2 || v.artUsers[-online.ID] != nil {
		t.Fatal(len(jobs), v.artUsers)
	}
	for _, job := range jobs {
		job()
	}
	tt.Frame()
	tt.Frame()
	for _, key := range []int64{local.EntryID, -market.ID} {
		if lease := v.artUsers[key]; lease == nil || lease.image.Peek() == nil {
			t.Fatal(key, tt.Texts())
		}
	}
	menuPreview(t, tt, testProjectIcons)
	bitmap := v.artUsers[local.EntryID].image.Peek()
	local.Online = true
	local.Description = testProjectTitle
	render(local, online)
	if v.artUsers[local.EntryID].image.Peek() != bitmap || len(jobs) != wantCount2 || v.artUsers[-market.ID] != nil {
		t.Fatal(v.artUsers, len(jobs))
	}
	render()
	if v.artUsers[local.EntryID] != nil || len(transport.paths) != emptyCount {
		t.Fatal(v.artUsers, transport.paths)
	}
}

func TestProjectListMergeAndReturn(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		t.Run(lang, func(t *testing.T) {
			var list *projectList
			var rows *ui.Signal[[]app.Project]
			var hidden *ui.Signal[bool]
			var busy *ui.Signal[int64]
			var selected int64
			initial := make([]app.Project, wantCount30)
			for i := range initial {
				initial[i] = app.Project{SearchResult: github.SearchResult{ID: int64(i + indexStep), Owner: testProjectOwner, Repo: fmt.Sprintf(testProjectName, i), Stars: sampleCount20, Description: testProjectDesc, Language: testProjectLang, PushedAt: time.Now()}}
			}
			initial[firstIndex].Name = testProjectTitle
			initial[firstIndex].Market = true
			initial[firstIndex].Owned = true
			initial[firstIndex].Platforms = []catalog.Platform{catalog.Windows, catalog.Mac}
			initial[indexStep].Archived = true
			initial[indexStep].Fork = true
			tt := ui.NewTester(func() {
				light, dark := themes()
				c := ui.Current()
				if lang == languageEnglish {
					c.SetTheme(dark)
				} else {
					c.SetTheme(light)
				}
				v := desktopShell{window: c, language: ui.NewSignal(lang), layout: ui.NewMemo(func() pageLayout { return layoutFor(c.Size().Get(), dip0) })}
				rows = ui.NewSignalFunc(initial, nil)
				hidden = ui.NewSignal(false)
				busy = ui.NewSignal(int64(unsetID))
				ui.Column().Style(pageFill, s.Background(canvasColor), s.Padding(dip12)).Children(func() {
					ui.Column().Style(panelStyle, pageFill, s.Padding(dip12)).Hidden(hidden).Children(func() {
						list = v.projectList(rows.Get, busy.Get, func(item app.Project) { selected = projectKey(item) })
					})
				})
			}, testDIP820, testDIP600)
			defer tt.Close()
			tt.SetReduceMotion(true)
			frame := func() { tt.Frame(); tt.Frame() }
			frame()
			if list.scroll.MaxY() <= dip0 || len(list.buttons) >= len(initial) || !tt.HasText(testProjectTitle) {
				t.Fatal(list.scroll.MaxY(), len(list.buttons), tt.Texts())
			}
			menuPreview(t, tt, testProjectPreview+lang)
			at := list.buttons[sampleID2].LayoutBounds().Center()
			tt.Press(at, primaryPointerButton)
			next := slices.Clone(initial)
			next[firstIndex].ID = cardCount100
			next = append(next[:singleItem:singleItem], initial...)
			rows.Set(next)
			frame()
			tt.Release(at)
			frame()
			if selected != sampleID2 {
				t.Fatal(selected, list.scroll.Y(), at)
			}
			list.scroll.ScrollTo(dip0, projectRowHeight*sampleCount10+dip12)
			frame()
			before := list.scroll.Y()
			id := next[sampleCount10+indexStep].ID
			hidden.Set(true)
			frame()
			hidden.Set(false)
			list.restore(id)
			frame()
			if !list.buttons[id].Focused() || list.scroll.Y() != before {
				t.Fatal(id, list.focused, list.scroll.Y(), before)
			}
			tt.Key(noModifiers, ui.KeyEnter)
			frame()
			if selected != id {
				t.Fatal(selected, id)
			}
			busy.Set(id)
			tt.Advance(time.Second)
			frame()
			list.reset()
			rows.Set(initial)
			frame()
			if list.scroll.Y() != dip0 {
				t.Fatal(list.scroll.Y())
			}
		})
	}
}
