package ui

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestCancelPreservesProgress(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	calls := 0
	v.cancel = func(id string) { calls++ }
	v.tasks.Set([]downloader.Task{{ID: testA, Path: testDownloadsToolZip, State: downloader.StateDownloading, Resource: downloader.Resource{Size: 10000}, Committed: 5000}})
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find(v.tr(keyCancel)())
	if !ok {
		t.Fatal("missing cancel")
	}
	p := r.Center()
	tt.Press(p, 0)
	tt.Frame()
	if calls != 0 {
		t.Fatal("cancel dispatched on press")
	}
	tt.MoveTo(ui.Point{X: p.X - 65, Y: p.Y})
	tt.Release(ui.Point{X: p.X - 65, Y: p.Y})
	tt.Frame()
	if tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal("cancel followed pointer outside")
	}
	tt.ClickAt(p)
	tt.Frame()
	if !tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal("no confirmation")
	}
	tt.ClickAt(p)
	tt.Frame()
	if calls != 0 {
		t.Fatalf("cancel dispatched %d times before confirmation", calls)
	}
	click(t, tt, v.tr(keyCancel)())
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if calls != 0 || tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal("escape did not dismiss")
	}
	click(t, tt, v.tr(keyCancel)())
	updated := v.tasks.Peek()[0]
	updated.Generation++
	v.tasks.Set([]downloader.Task{updated})
	tt.Frame()
	if tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal("stale confirmation")
	}
	click(t, tt, v.tr(keyCancel)())
	click(t, tt, v.tr(keyCancelTaskNow)())
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestNotesKeepPositionWhenChecked(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(6)
	var b strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, "## Heading%03d\n\nLine%03d\n\n", i, i)
	}
	cards[0].Latest.Body = b.String()
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: 1, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Scroll(ui.Point{X: 520, Y: 410}, 0, 920)
	tt.Advance(time.Second)
	// Platform font metrics change which heading is visible after scrolling.
	var anchor string
	var before ui.Rect
	for i := 10; i < 100; i++ {
		title := fmt.Sprintf("Heading%03d", i)
		if r, ok := tt.Find(title); ok && r.Y >= 220 && r.Y+r.H <= 640 {
			anchor, before = title, r
			break
		}
	}
	if anchor == "" {
		t.Fatal("notes did not scroll to a visible heading", anchor, before)
	}
	cards = append([]library.Card{}, cards...)
	cards[0].Checked = time.Now()
	v.cards.Set(cards)
	tt.Frame()
	tt.Advance(time.Second)
	if r, ok := tt.Find(anchor); !ok || r.Y != before.Y {
		t.Fatal("reading position lost", r)
	}
}
func TestAssetNameTogglesSelection(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: 8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: 1, Name: testWinX64Zip, Size: 20, URL: "https://github.com/o/r/releases/download/v2/windows.zip"}}})
	tt.Frame()
	click(t, tt, v.tr(keyMultiSelect)())
	name := fmt.Sprintf(v.tr(keySelectAsset)(), testWinX64Zip)
	tt.ClickAt(categoryPoint(t, tt, testWinX64Zip))
	tt.Frame()
	if !tt.Checked(name) {
		t.Fatal("filename did not select")
	}
	click(t, tt, name)
	if tt.Checked(name) {
		t.Fatal("box did not clear")
	}
}

func TestAppDraftAfterDismiss(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type("testrepo")
	tt.ClickAt(ui.Point{X: 10, Y: 410})
	tt.Advance(time.Second)
	if v.categories.adding.Peek() {
		t.Fatal("outside click did not dismiss the add form")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "testrepo" {
		t.Fatal("input lost")
	}
}

func TestAssetRefreshKeepsSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(6)
	cards[0].Latest = github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: 8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: 1, Name: testWinX64Zip, Size: 20, URL: "https://github.com/o/r/releases/download/v2/windows.zip"}}}
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: 1, tab: keyReleaseAssets})
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyMultiSelect)())
	name := fmt.Sprintf(v.tr(keySelectAsset)(), testWinX64Zip)
	click(t, tt, name)
	tt.Frame()
	if !tt.Checked(name) {
		t.Fatal("initial selection")
	}
	cards = append([]library.Card{}, cards...)
	cards[0].Checked = time.Now()
	v.cards.Set(cards)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.Checked(name) || !tt.HasText(v.tr(keyDownloadSelected)()) {
		t.Fatal("selection reset")
	}
}

func TestRenameDraftKeepsLaterAppearance(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, "Dev")
	tt.Key(0, ui.KeyF2)
	tt.Type("Compiler")
	click(t, tt, "Tools")
	c := v.categories.list.Peek()[0]
	c.Color = "#258abc"
	c.Icon = iconStar
	v.categories.save(c, func(store.Category) {}, nil)
	run()
	click(t, tt, "Dev")
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	tt.KeyPress(0, ui.KeyEnter)
	run()
	categories, err := db.Categories(t.Context())
	if err != nil || categories[0].Name != "Compiler" || !strings.EqualFold(categories[0].Color, c.Color) || categories[0].Icon != iconStar {
		t.Fatal(err, categories)
	}
}

func TestCategoryDeletionFocus(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	tt.RightClickAt(categoryPoint(t, tt, "Dev"))
	tt.Frame()
	click(t, tt, v.tr(keyDeleteCategory)())
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyDeleteCategory)())
	run()
	if !tt.Focused("Tools") {
		t.Fatal("focus not restored")
	}
}

func TestSettingsLabelTogglesOnce(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(1180, 840)
	v.openSettings(keyAppearance)
	tt.Frame()
	tt.Advance(time.Second)
	tt.ClickAt(categoryPoint(t, tt, v.tr(keyWorkspaceHint)()))
	tt.Frame()
	if !v.prefs.Peek().RestoreWorkspace {
		t.Fatal("switch label inactive")
	}
	v.openSettings(keyNetwork)
	tt.Frame()
	v.busy.Set(true)
	calls := 0
	v.setFallback = func(bool) { calls++ }
	tt.Frame()
	click(t, tt, v.tr(keyFallbackToggle)())
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestNewCategoryUsesLatestTarget(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	target := 0
	a.startEdit(store.Category{}, func(int64) { target = 1 })
	tt.Frame()
	tt.Type("Resources")
	a.startEdit(store.Category{}, func(int64) { target = 2 })
	tt.KeyPress(0, ui.KeyEnter)
	run()
	if target != 2 {
		t.Fatal(target)
	}
}

func TestCategoryReopenDraft(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("待保存")
	click(t, tt, "Dev")
	click(t, tt, v.tr(keyNewCategory)())
	if e := v.categories.edit.Peek(); e == nil || e.name.Peek() != "待保存" {
		t.Fatal("category draft lost")
	}
}
func TestResultInputMismatch(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.input.Set("different/thing")
	v.publishRelease("jqlang/jq", github.Release{Owner: "jqlang", Repo: "jq", Tag: testV2, ID: 8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: 1, Name: testWinX64Zip, Size: 20, URL: "https://github.com/jqlang/jq/releases/download/v2/windows.zip"}}})
	tt.Frame()
	if tt.HasText(testWinX64Zip) {
		t.Fatal("old assets still active")
	}
	v.input.Set("https://github.com/jqlang/jq/issues")
	tt.Frame()
	if !tt.HasText(testWinX64Zip) {
		t.Fatal("equivalent repository not restored")
	}
}

func TestFailedActionsFollowReason(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: 8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: 2, Name: testWinX64Zip, Size: 2}}})
	task := downloader.Task{ID: testB, State: downloader.StateFailed, Path: testWinX64Zip, Resource: downloader.Resource{AssetID: 2, ReleaseID: 8, Size: 2}}
	for _, page := range []string{pageRelease, pageDownloads} {
		v.page.Set(page)
		for _, cause := range []string{network.ErrNoRange.Error(), "other", network.ErrNoRange.Error()} {
			task.Error = cause
			v.tasks.Set([]downloader.Task{task})
			tt.Frame()
			tt.Frame()
			_, restart := tt.Find(v.tr(keyRestartDownload)())
			_, retry := tt.Find(v.tr(keyAssetRetry)())
			if restart == retry || restart != (cause == network.ErrNoRange.Error()) {
				t.Fatal(page, cause, restart, retry)
			}
		}
	}
}

func TestCardDiscreteSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	for _, name := range []string{testMotrix, testZed} {
		p := categoryPoint(t, tt, name)
		tt.Press(p, ui.Cmd)
		tt.Release(p)
		tt.Frame()
	}
	if v.inspecting.Peek().id != 0 || !v.categories.selected.PeekHas(1) || !v.categories.selected.PeekHas(5) || v.categories.selected.PeekLen() != 2 {
		t.Fatal(v.categories.selected.PeekKeys())
	}
}

func TestGridKeyboardRange(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	for _, step := range []struct {
		key  ui.Key
		want int
	}{{ui.KeyRight, 2}, {ui.KeyRight, 3}, {ui.KeyLeft, 2}} {
		tt.Key(ui.Shift, step.key)
		tt.Frame()
		if n := v.categories.selected.PeekLen(); n != step.want {
			t.Fatal(n, step.want, v.categories.pivot)
		}
	}
}

func TestLibraryCommands(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.Key(ui.Cmd, ui.KeyF)
	if !tt.Focused(v.tr(keySearchApps)()) {
		t.Error("find command")
	}
	click(t, tt, "Dev")
	tt.Key(0, ui.KeyF2)
	if v.categories.edit.Peek() == nil {
		t.Error("rename command")
	}
	tt.Key(0, ui.KeyEscape)
	click(t, tt, v.tr(keyLibraryAll)())
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	p := categoryPoint(t, tt, testZed)
	tt.Press(p, ui.Shift)
	tt.Release(p)
	tt.Frame()
	if v.categories.selected.PeekLen() < 3 {
		t.Error("no range", v.categories.selected.PeekKeys())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	if v.categories.selected.PeekLen() != 6 {
		t.Error("not all selected", v.categories.selected.PeekKeys())
	}
	click(t, tt, v.tr(keySearchApps)())
	tt.Type("Motrix")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "Motrix" || v.categories.selected.PeekLen() != 1 {
		t.Fatal("text selection stolen")
	}
}
func TestStableCategoryGeometry(t *testing.T) {
	tt, v := categoryFixture(t, false)
	r, _ := tt.Find("Dev")
	tt.MoveTo(r.Center())
	tt.Frame()
	r2, _ := tt.Find("Dev")
	b, _ := tt.Find(fmt.Sprintf(v.tr(keyCategoryMore)(), "Dev"))
	if r != r2 || b.W < 28 || b.H < 28 {
		t.Fatal(r, r2, b)
	}
}

func TestCategoryCountAlignment(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(14)
	for i := range 10 {
		cards[i].CategoryID = 1
	}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyUncategorized)())
	right := func(count string) float32 {
		t.Helper()
		r, ok := tt.Find(count)
		if !ok {
			t.Fatal("missing count", count)
		}
		return r.X + r.W
	}
	for _, width := range []float32{1180, 820} {
		tt.Resize(width, 840)
		if v.categories.narrow() {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		end := right("10")
		for _, label := range []string{v.tr(keyUncategorized)(), "Dev"} {
			tt.MoveTo(categoryPoint(t, tt, label))
			tt.Frame()
			for _, count := range []string{"4", "10", "14"} {
				if x := right(count); x < end-.5 || x > end+.5 {
					t.Fatal("misaligned counts", width, label, count, x, end)
				}
			}
		}
		menuPreview(t, tt, fmt.Sprintf("category-counts-%.0f", width))
	}
}

func TestLibraryViewOffset(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(150)
	for i := range cards {
		cards[i].CategoryID = int64(1 + i%2)
	}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, "Dev")
	tt.Scroll(ui.Point{X: 700, Y: 440}, 0, 1420)
	tt.Advance(time.Second)
	prev, ok := tt.Find(cards[30].Repo)
	if !ok {
		t.Fatal("anchor missing")
	}
	click(t, tt, "Tools")
	tt.Scroll(ui.Point{X: 700, Y: 440}, 0, 590)
	tt.Advance(time.Second)
	click(t, tt, "Dev")
	tt.Advance(time.Second)
	if after, ok := tt.Find(cards[30].Repo); !ok || after.Y != prev.Y {
		t.Fatal(prev, after)
	}
	changed := append([]library.Card(nil), cards...)
	for i := 90; i < 110; i++ {
		changed[i].Pinned = true
	}
	v.cards.Set(changed)
	tt.Frame()
	tt.Advance(time.Second)
	if after, ok := tt.Find(cards[30].Repo); !ok || after.Y != prev.Y {
		t.Fatal("moved during refresh", prev, after)
	}
}
func TestSearchCategory(t *testing.T) {
	tt, v := categoryFixture(t, false)
	v.categories.list.Set([]store.Category{{ID: 1, Name: "开发工具"}, {ID: 2, Name: "Tools"}})
	click(t, tt, v.tr(keySearchApps)())
	tt.Type("开发")
	if !tt.HasExactText(testMotrix) || tt.HasExactText(testLocalSend) {
		t.Fatal("category search")
	}
	for _, term := range []string{" KFGJ ", "kaifagongju"} {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(term)
		tt.Frame()
		if !tt.HasExactText(testMotrix) || tt.HasExactText(testLocalSend) {
			t.Fatal(term)
		}
	}
}

func TestFindOnlyVisibleAssets(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(1)
	cards[0].Latest = github.Release{Owner: testO, Repo: testR, Tag: testV2, Body: "Test notes", Assets: []github.Asset{{ID: 1, Name: testWinX64Zip, Size: 20}}}
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: 1, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseAssets)())
	if tt.HasText(v.tr(keyCloseSearch)()) {
		t.Fatal("hidden search activated")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused(v.tr(keyFindAsset)()) {
		t.Fatal("no attachment search")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if v.inspecting.Peek().id == 0 {
		t.Fatal("closed inspector while searching")
	}
}

func TestAssetFindAndEscape(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{{ID: 1, Name: testWinX64Zip, Size: 20}}})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused(v.tr(keyFindAsset)()) {
		t.Fatal("search did not take focus")
	}
	tt.Type("nothing-here")
	tt.Frame()
	if !tt.HasText(v.tr(keyReleaseNoMatches)()) || tt.HasExactText(testWinX64Zip) {
		t.Fatal("incorrect results")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText(testWinX64Zip) || tt.HasText(v.tr(keyCloseSearch)()) {
		t.Fatal("escape did not restore assets")
	}
}

func TestWorkspaceRestoration(t *testing.T) {
	p := app.Defaults()
	p.Workspace = app.Workspace{Page: pageLibrary, Order: keyByName, Category: 18}
	if w := restoreWorkspace(p, nil); w.Page != pageOverview || w.Category != allCategories || w.Order != keyByAdded {
		t.Fatal(w)
	}
	p.RestoreWorkspace = true
	for _, order := range []string{keyByName, keyByCustom} {
		p.Workspace.Order = order
		if w := restoreWorkspace(p, []store.Category{{ID: 18}}); w != p.Workspace {
			t.Fatal(w)
		}
	}
	p.Workspace.Page = pageIPs
	p.Workspace.Order = "obsolete"
	if w := restoreWorkspace(p, nil); w.Page != pageOverview || w.Category != allCategories || w.Order != keyByAdded {
		t.Fatal(w)
	}
}

func TestDownloadFindAndWindowedRows(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	tasks := make([]downloader.Task, 1000)
	for i := range tasks {
		tasks[i] = downloader.Task{ID: fmt.Sprint(i), Path: fmt.Sprintf("file-%04d.zip", i), State: downloader.StateCompleted}
	}
	v.tasks.Set(tasks)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("file-0000.zip") || tt.HasText("file-0999.zip") {
		t.Fatal("expected only mounted rows")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("0999")
	tt.Frame()
	if !tt.Focused(v.tr(keySearchTasks)()) || !tt.HasText("file-0999.zip") || tt.HasText("file-0000.zip") {
		t.Fatal("find did not isolate last row")
	}
}

func TestSafeReason(t *testing.T) {
	_, v := shellFixture(t)
	const raw = "https://example.test/file?token=private"
	for _, msg := range []string{v.taskError(raw), errorText(languageChinese, errors.New(raw), false)} {
		if msg == "" || strings.Contains(msg, "private") {
			t.Fatal(msg)
		}
	}
}

func TestPinUndo(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	v.changeApp(1, keyPinApp, nil)
	run()
	entries, err := db.Library(t.Context())
	if err != nil || !entries[0].Pinned {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyUndoPin)())
	run()
	entries, err = db.Library(t.Context())
	if err != nil || entries[0].Pinned {
		t.Fatal(err)
	}
}

func TestArtLeaseCleanup(t *testing.T) {
	tt, v, _, _ := categoryDBFixture(t)
	v.cards.Set(sampleCards(150))
	tt.Frame()
	if len(v.artUsers) == 0 || len(v.artUsers) >= 150 {
		t.Fatal(len(v.artUsers))
	}
	var leases []*artLease
	for _, l := range v.artUsers {
		l.image.Set(ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 3, 3))))
		leases = append(leases, l)
	}
	tt.Frame()
	v.page.Set(pageDownloads)
	tt.Frame()
	for _, l := range leases {
		if l.users != 0 || l.image.Peek() != nil {
			t.Fatal("lease retained after leaving library")
		}
	}
	if len(v.artUsers) != 0 {
		t.Fatal("bitmap retained after leaving library")
	}
}
