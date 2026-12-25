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

const fixtureSafeReasonRaw = "https://example.test/file?token=private"

func TestCancelPreservesProgress(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	calls := sampleCount0
	v.cancel = func(id string) { calls++ }
	v.tasks.Set([]downloader.Task{{ID: testA, Path: testDownloadsToolZip, State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes10000}, Committed: sampleBytes5000}})
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find(v.tr(keyCancel)())
	if !ok {
		t.Fatal(msgMissingCancel)
	}
	p := r.Center()
	tt.Press(p, primaryPointerButton)
	tt.Frame()
	if calls != wantCount0 {
		t.Fatal(msgCancelDispatchedOnPress)
	}
	tt.MoveTo(ui.Point{X: p.X - testDIP65, Y: p.Y})
	tt.Release(ui.Point{X: p.X - testDIP65, Y: p.Y})
	tt.Frame()
	if tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal(msgCancelFollowedPointerOutside)
	}
	tt.ClickAt(p)
	tt.Frame()
	if !tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal(msgNoConfirmation)
	}
	tt.ClickAt(p)
	tt.Frame()
	if calls != wantCount0 {
		t.Fatalf(msgCancelDispatchedDTimesBeforeConfirmation, calls)
	}
	click(t, tt, v.tr(keyCancel)())
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	if calls != wantCount0 || tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal(msgEscapeDidNotDismiss)
	}
	click(t, tt, v.tr(keyCancel)())
	updated := v.tasks.Peek()[firstIndex]
	updated.Generation++
	v.tasks.Set([]downloader.Task{updated})
	tt.Frame()
	if tt.HasText(v.tr(keyCancelTaskNow)()) {
		t.Fatal(msgStaleConfirmation)
	}
	click(t, tt, v.tr(keyCancel)())
	click(t, tt, v.tr(keyCancelTaskNow)())
	if calls != wantCount1 {
		t.Fatal(calls)
	}
}

const (
	notesParagraph    = "本次更新优化了截图、录屏、长截图、贴图与快捷键设置，支持自定义文字标注和多语言输入。"
	notesListItem     = "\n\n- **快捷键设置** 支持自定义文字标注，按 `Esc` 退出编辑。"
	notesLightPNG     = "app-notes-light.png"
	notesDarkPNG      = "app-notes-dark.png"
	assetScrollPNG    = "assets-scroll-%s-%d.png"
	historyScrollPNG  = "app-history-scroll.png"
	categoryScrollPNG = "app-category-scroll.png"
)

func TestInspectorAssetScrollbarClearance(t *testing.T) {
	for _, page := range []string{pageLibrary, pageRelease} {
		for _, count := range []int{sampleCount30, largeRelease + singleItem} {
			tt, v := shellWithTheme(t, count > largeRelease)
			tt.SetReduceMotion(true)
			if count > largeRelease {
				tt.Resize(testDIP820, testDIP600)
			}
			v.ctx = t.Context()
			v.background = func(f func()) { f() }
			v.post = v.background
			r := github.Release{Owner: testO, Repo: testR, Tag: testV1, ID: sampleID8, Body: testFixes2}
			for i := range count {
				r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: fmt.Sprintf(testAssetZip, i),
					URL: fmt.Sprintf(urlGithubComORReleasesDownloadV1AssetZip, i), Size: sampleBytes1234})
			}
			if page == pageLibrary {
				cards := sampleCards(cardCount6)
				cards[firstIndex].Latest = r
				v.cards.Set(cards)
				v.page.Set(page)
				tt.Frame()
				v.inspecting.Set(appInspection{id: sampleID1, tab: keyReleaseAssets})
			} else {
				v.showTestRelease(r)
			}
			tt.Frame()
			tt.Advance(time.Second)
			dialog, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
			label := fmt.Sprintf(v.tr(keyReleaseItems)(), count)
			before, found := tt.Find(label)
			if !ok || !found {
				t.Fatal(page, count, tt.Texts())
			}
			// The track belongs in the panel padding, outside the group count.
			right := float32(dialog.Bounds.X+dialog.Bounds.W) - dip20
			edge := ui.Point{X: right + scrollTrack*ratio0p5, Y: before.Center().Y}
			tt.MoveTo(edge)
			tt.Frame()
			barPreview(t, tt, fmt.Sprintf(assetScrollPNG, page, count))
			if hover, ok := tt.Find(label); !ok || hover != before || hover.X+hover.W > right {
				t.Error(page, count, before, hover, right)
			}
			tt.Press(edge, noModifiers)
			edge.Y += dip12
			tt.MoveTo(edge)
			tt.Release(edge)
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleDialog, emptyString); !ok {
				t.Fatal(page, count, tt.Texts())
			}
			if after, ok := tt.Find(label); ok && after.Y >= before.Y {
				t.Error(page, count, before, after)
			}
		}
	}
}

func TestAppHistoryScrollbarClearance(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(cardCount1)
	for i := range sampleCount20 {
		cards[firstIndex].History = append(cards[firstIndex].History, store.History{Tag: testV1, Path: fmt.Sprintf(testAssetZip, i)})
	}
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: sampleID1, tab: keyAppDetails})
	tt.Frame()
	tt.Advance(time.Second)
	dialog, ok := tt.AccessByRole(ui.RoleDialog, emptyString)
	show, found := tt.AccessNamed(v.tr(keyShowFile)())
	if !ok || !found {
		t.Fatal(tt.Texts())
	}
	edge := ui.Point{X: float32(dialog.Bounds.X+dialog.Bounds.W) - dip20 + scrollTrack*ratio0p5, Y: float32(show.Bounds.Y) + dip4}
	tt.MoveTo(edge)
	tt.Frame()
	barPreview(t, tt, historyScrollPNG)
	tt.Press(edge, noModifiers)
	edge.Y += dip12
	tt.MoveTo(edge)
	tt.Release(edge)
	tt.Frame()
	if after, ok := tt.AccessNamed(v.tr(keyShowFile)()); !ok || after.Bounds.Y >= show.Bounds.Y {
		t.Fatal(show.Bounds, after.Bounds)
	}
}

func TestCategoryScrollbarClearance(t *testing.T) {
	tt, v := categoryFixture(t, false)
	list := app.DefaultCategories(languageChinese)
	for i := range list {
		list[i].ID = int64(i + indexStep)
	}
	v.categories.list.Set(list)
	tt.Resize(testDIP1180, testDIP600)
	tt.Frame()
	tt.Frame()
	first := list[firstIndex].Name
	tt.MoveTo(categoryPoint(t, tt, first))
	tt.Frame()
	barPreview(t, tt, categoryScrollPNG)
	more, ok := tt.AccessNamed(fmt.Sprintf(v.tr(keyCategoryMore)(), first))
	bounds := v.categories.categoryRows.Element.Bounds()
	if !ok || float32(more.Bounds.X+more.Bounds.W) > bounds.X+bounds.W-scrollTrack {
		t.Fatal(more.Bounds, bounds)
	}
}

func TestAppNotesScrollbarClearance(t *testing.T) {
	for _, tc := range []struct {
		dark    bool
		width   float32
		preview string
	}{
		{false, testDIP1180, notesLightPNG},
		{true, testDIP800, notesDarkPNG},
	} {
		tt, v := categoryFixture(t, tc.dark)
		tt.Resize(tc.width, testDIP840)
		cards := sampleCards(cardCount6)
		paragraph := strings.Repeat(notesParagraph, sampleCount4)
		cards[firstIndex].Latest.Body = paragraph + strings.Repeat(notesListItem+notesParagraph, sampleCount10)
		v.cards.Set(cards)
		v.inspecting.Set(appInspection{id: sampleID1, tab: keyReleaseNotes})
		tt.Frame()
		tt.Advance(time.Second)
		before, ok := tt.Find(paragraph)
		if !ok {
			t.Fatal(tt.Texts())
		}
		edge := ui.Point{X: before.X + before.W + scrollTrack*ratio0p5, Y: before.Y + dip8}
		tt.MoveTo(edge)
		tt.Frame()
		barPreview(t, tt, tc.preview)
		if hover, ok := tt.Find(paragraph); !ok || hover != before {
			t.Fatal(before, hover)
		}
		tt.Press(edge, noModifiers)
		edge.Y += dip12
		tt.MoveTo(edge)
		tt.Release(edge)
		tt.Frame()
		if after, ok := tt.Find(paragraph); !ok || after.Y >= before.Y || after.W != before.W {
			t.Fatal(before, after)
		}
	}
}

func TestNotesKeepPositionWhenChecked(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(cardCount6)
	var b strings.Builder
	for i := firstIndex; i < wantCount100; i++ {
		fmt.Fprintf(&b, formatHeading03DNNLine03, i, i)
	}
	cards[firstIndex].Latest.Body = b.String()
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: sampleID1, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Scroll(ui.Point{X: testDIP520, Y: testDIP410}, testDIP0, testDIP920)
	tt.Advance(time.Second)
	// Platform font metrics change which heading is visible after scrolling.
	var anchor string
	var before ui.Rect
	for i := sampleCount10; i < wantCount100; i++ {
		title := fmt.Sprintf(formatHeading03D, i)
		if r, ok := tt.Find(title); ok && r.Y >= testDIP220 && r.Y+r.H <= testDIP640 {
			anchor, before = title, r
			break
		}
	}
	if anchor == emptyString {
		t.Fatal(msgNotesDidNotScrollToAVisible, anchor, before)
	}
	cards = append([]library.Card{}, cards...)
	cards[firstIndex].Checked = time.Now()
	v.cards.Set(cards)
	tt.Frame()
	tt.Advance(time.Second)
	if r, ok := tt.Find(anchor); !ok || r.Y != before.Y {
		t.Fatal(msgReadingPositionLost, r)
	}
}
func TestAssetNameTogglesSelection(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes20, URL: urlGithubComORReleasesDownloadInteraction}, {ID: sampleID2, Name: testWindowsX64Exe, Size: sampleBytes20}}})
	tt.Frame()
	click(t, tt, v.tr(keyMultiSelect)())
	name := fmt.Sprintf(v.tr(keySelectAsset)(), testWinX64Zip)
	tt.ClickAt(categoryPoint(t, tt, testWinX64Zip))
	tt.Frame()
	if !tt.Checked(name) {
		t.Fatal(msgFilenameDidNotSelect)
	}
	click(t, tt, name)
	if tt.Checked(name) {
		t.Fatal(msgBoxDidNotClear)
	}
}

func TestAppDraftAfterDismiss(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type(sampleTestrepo)
	tt.ClickAt(ui.Point{X: testDIP10, Y: testDIP410})
	tt.Advance(time.Second)
	if v.categories.adding.Peek() {
		t.Fatal(msgOutsideClickDidNotDismissTheAdd)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyAddApp)())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != sampleTestrepo {
		t.Fatal(msgInputLost)
	}
}

func TestAssetRefreshKeepsSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(cardCount6)
	cards[firstIndex].Latest = github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes20, URL: urlGithubComORReleasesDownloadInteraction}, {ID: sampleID2, Name: testWindowsX64Exe, Size: sampleBytes20}}}
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: sampleID1, tab: keyReleaseAssets})
	tt.Frame()
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyMultiSelect)())
	name := fmt.Sprintf(v.tr(keySelectAsset)(), testWinX64Zip)
	click(t, tt, name)
	tt.Frame()
	if !tt.Checked(name) {
		t.Fatal(msgInitialSelection)
	}
	cards = append([]library.Card{}, cards...)
	cards[firstIndex].Checked = time.Now()
	v.cards.Set(cards)
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.Checked(name) || !tt.HasText(v.tr(keyDownloadSelected)()) {
		t.Fatal(msgSelectionReset)
	}
}

func TestRenameDraftKeepsLaterAppearance(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, sampleDev)
	tt.Key(noModifiers, ui.KeyF2)
	tt.Type(sampleCompiler)
	click(t, tt, sampleTools)
	c := v.categories.list.Peek()[firstIndex]
	c.Color = sample258Abc
	c.Icon = iconStar
	v.categories.save(c, func(store.Category) {}, nil)
	run()
	click(t, tt, sampleDev)
	tt.Key(noModifiers, ui.KeyF2)
	tt.Frame()
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	run()
	categories, err := db.Categories(t.Context())
	if err != nil || categories[firstIndex].Name != sampleCompiler || !strings.EqualFold(categories[firstIndex].Color, c.Color) || categories[firstIndex].Icon != iconStar {
		t.Fatal(err, categories)
	}
}

func TestCategoryDeletionFocus(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	tt.RightClickAt(categoryPoint(t, tt, sampleDev))
	tt.Frame()
	click(t, tt, v.tr(keyDeleteCategory)())
	tt.Advance(time.Second)
	click(t, tt, v.tr(keyDeleteCategory)())
	run()
	if !tt.Focused(sampleTools) {
		t.Fatal(sampleFocusNotRestored)
	}
}

func TestSettingsLabelTogglesOnce(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1180, testDIP840)
	v.openSettings(keyAppearance)
	tt.Frame()
	tt.Advance(time.Second)
	tt.ClickAt(categoryPoint(t, tt, v.tr(keyWorkspaceHint)()))
	tt.Frame()
	if !v.prefs.Peek().RestoreWorkspace {
		t.Fatal(msgSwitchLabelInactive)
	}
	v.openSettings(keyNetwork)
	tt.Frame()
	v.busy.Set(true)
	calls := sampleCount0
	v.setFallback = func(bool) { calls++ }
	tt.Frame()
	click(t, tt, v.tr(keyFallbackToggle)())
	if calls != wantCount1 {
		t.Fatal(calls)
	}
}

func TestNewCategoryUsesLatestTarget(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	target := sampleCount0
	a.startEdit(store.Category{}, func(int64) { target = sampleCount1 })
	tt.Frame()
	tt.Type(sampleResourcesTitle)
	a.startEdit(store.Category{}, func(int64) { target = sampleCount2 })
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	run()
	if target != wantCount2 {
		t.Fatal(target)
	}
}

func TestCategoryReopenDraft(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(text待保存)
	click(t, tt, sampleDev)
	click(t, tt, v.tr(keyNewCategory)())
	if e := v.categories.edit.Peek(); e == nil || e.name.Peek() != text待保存 {
		t.Fatal(msgCategoryDraftLost)
	}
}
func TestResultInputMismatch(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.input.Set(sampleDifferentThing)
	v.publishRelease(testJqlangJq, github.Release{Owner: testJqlang, Repo: testJq, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes20, URL: urlGithubComJqlangJqReleasesDownload}}})
	tt.Frame()
	if tt.HasText(testWinX64Zip) {
		t.Fatal(msgOldAssetsStillActive)
	}
	v.input.Set(urlGithubComJqlangJqIssues)
	tt.Frame()
	click(t, tt, v.tr(keyProjectView)())
	if !tt.HasText(testWinX64Zip) {
		t.Fatal(msgEquivalentRepositoryNotRestored)
	}
}

func TestFailedActionsFollowReason(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2}}})
	task := downloader.Task{ID: testB, State: downloader.StateFailed, Path: testWinX64Zip, Resource: downloader.Resource{AssetID: sampleID2, ReleaseID: sampleID8, Size: sampleBytes2}}
	for _, page := range []string{pageRelease, pageDownloads} {
		v.page.Set(page)
		for _, cause := range []string{network.ErrNoRange.Error(), systemOther, network.ErrNoRange.Error()} {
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
	if v.inspecting.Peek().id != unsetID || !v.categories.selected.PeekHas(sampleCount1) || !v.categories.selected.PeekHas(sampleCount5) || v.categories.selected.PeekLen() != wantCount2 {
		t.Fatal(v.categories.selected.PeekKeys())
	}
}

func TestGridKeyboardRange(t *testing.T) {
	tt, v := categoryFixture(t, false)
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Key(noModifiers, ui.KeyRight)
	tt.Frame()
	for _, step := range []struct {
		key  ui.Key
		want int
	}{{ui.KeyRight, sampleCount2}, {ui.KeyRight, sampleCount3}, {ui.KeyLeft, sampleCount2}} {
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
		t.Error(msgFindCommand)
	}
	click(t, tt, sampleDev)
	tt.Key(noModifiers, ui.KeyF2)
	if v.categories.edit.Peek() == nil {
		t.Error(msgRenameCommand)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	click(t, tt, v.tr(keyLibraryAll)())
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	p := categoryPoint(t, tt, testZed)
	tt.Press(p, ui.Shift)
	tt.Release(p)
	tt.Frame()
	if v.categories.selected.PeekLen() < wantCount3 {
		t.Error(msgNoRange, v.categories.selected.PeekKeys())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	if v.categories.selected.PeekLen() != wantCount6 {
		t.Error(msgNotAllSelected, v.categories.selected.PeekKeys())
	}
	click(t, tt, v.tr(keySearchApps)())
	tt.Type(testMotrix)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != testMotrix || v.categories.selected.PeekLen() != wantCount1 {
		t.Fatal(msgTextSelectionStolen)
	}
}
func TestStableCategoryGeometry(t *testing.T) {
	tt, v := categoryFixture(t, false)
	r, _ := tt.Find(sampleDev)
	tt.MoveTo(r.Center())
	tt.Frame()
	r2, _ := tt.Find(sampleDev)
	b, _ := tt.Find(fmt.Sprintf(v.tr(keyCategoryMore)(), sampleDev))
	if r != r2 || b.W < testDIP28 || b.H < testDIP28 {
		t.Fatal(r, r2, b)
	}
}

func TestCategoryCountAlignment(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(cardCount14)
	for i := range sampleCount10 {
		cards[i].CategoryID = sampleID1
	}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyUncategorized)())
	right := func(count string) float32 {
		t.Helper()
		r, ok := tt.Find(count)
		if !ok {
			t.Fatal(msgMissingCount, count)
		}
		return r.X + r.W
	}
	for _, width := range []float32{testDIP1180, testDIP820} {
		tt.Resize(width, testDIP840)
		if v.categories.narrow() {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		end := right(text10)
		for _, label := range []string{v.tr(keyUncategorized)(), sampleDev} {
			tt.MoveTo(categoryPoint(t, tt, label))
			tt.Frame()
			for _, count := range []string{test4, text10, text14} {
				if x := right(count); x < end-testRatiop5 || x > end+testRatiop5 {
					t.Fatal(msgMisalignedCounts, width, label, count, x, end)
				}
			}
		}
		menuPreview(t, tt, fmt.Sprintf(formatCategoryCounts0F, width))
	}
}

func TestLibraryViewOffset(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := sampleCards(cardCount150)
	for i := range cards {
		cards[i].CategoryID = int64(sampleCount1 + i%sampleCount2)
	}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, sampleDev)
	tt.Scroll(ui.Point{X: testDIP700, Y: testDIP440}, testDIP0, testDIP1420)
	tt.Advance(time.Second)
	prev, ok := tt.Find(cards[sampleCount30].Repo)
	if !ok {
		t.Fatal(msgAnchorMissing)
	}
	click(t, tt, sampleTools)
	tt.Scroll(ui.Point{X: testDIP700, Y: testDIP440}, testDIP0, testDIP590)
	tt.Advance(time.Second)
	click(t, tt, sampleDev)
	tt.Advance(time.Second)
	if after, ok := tt.Find(cards[testDIP30].Repo); !ok || after.Y != prev.Y {
		t.Fatal(prev, after)
	}
	changed := append([]library.Card(nil), cards...)
	for i := testDIP90; i < wantCount110; i++ {
		changed[i].Pinned = true
	}
	v.cards.Set(changed)
	tt.Frame()
	tt.Advance(time.Second)
	if after, ok := tt.Find(cards[testDIP30].Repo); !ok || after.Y != prev.Y {
		t.Fatal(msgMovedDuringRefresh, prev, after)
	}
}
func TestSearchCategory(t *testing.T) {
	tt, v := categoryFixture(t, false)
	v.categories.list.Set([]store.Category{{ID: sampleID1, Name: text开发工具}, {ID: sampleID2, Name: sampleTools}})
	click(t, tt, v.tr(keySearchApps)())
	tt.Type(text开发)
	if !tt.HasExactText(testMotrix) || tt.HasExactText(testLocalSend) {
		t.Fatal(msgCategorySearch)
	}
	for _, term := range []string{sampleKFGJ, sampleKaifagongju} {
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
	cards := sampleCards(cardCount1)
	cards[firstIndex].Latest = github.Release{Owner: testO, Repo: testR, Tag: testV2, Body: sampleTestNotes, Assets: []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes20}, {ID: sampleID2, Name: testWindowsX64Exe, Size: sampleBytes20}}}
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: sampleID1, tab: keyReleaseNotes})
	tt.Frame()
	tt.Advance(time.Second)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseAssets)())
	if tt.HasText(v.tr(keyCloseSearch)()) {
		t.Fatal(msgHiddenSearchActivated)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused(v.tr(keyFindAsset)()) {
		t.Fatal(msgNoAttachmentSearch)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	if v.inspecting.Peek().id == unsetID {
		t.Fatal(msgClosedInspectorWhileSearching)
	}
}

func TestAssetFindAndEscape(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{{ID: sampleID1, Name: testWinX64Zip, Size: sampleBytes20}, {ID: sampleID2, Name: testWindowsX64Exe, Size: sampleBytes20}}})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused(v.tr(keyFindAsset)()) {
		t.Fatal(msgSearchDidNotTakeFocus)
	}
	tt.Type(sampleNothingHere)
	tt.Frame()
	if !tt.HasText(v.tr(keyReleaseNoMatches)()) || tt.HasExactText(testWinX64Zip) {
		t.Fatal(msgIncorrectResults)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText(testWinX64Zip) || tt.HasText(v.tr(keyCloseSearch)()) {
		t.Fatal(msgEscapeDidNotRestoreAssets)
	}
}

func TestWorkspaceRestoration(t *testing.T) {
	p := app.Defaults()
	p.Workspace = app.Workspace{Page: pageDownloads, Order: keyByName, Category: sampleCount18}
	if w := restoreWorkspace(p, nil); w.Page != pageLibrary || w.Category != allCategories || w.Order != keyByAdded {
		t.Fatal(w)
	}
	p.RestoreWorkspace = true
	for _, order := range []string{keyByName, keyByCustom} {
		p.Workspace.Order = order
		if w := restoreWorkspace(p, []store.Category{{ID: sampleID18}}); w != p.Workspace {
			t.Fatal(w)
		}
	}
	p.Workspace.Page = pageOverview
	if w := restoreWorkspace(p, []store.Category{{ID: sampleID18}}); w.Page != pageLibrary || w.Order != keyByCustom || w.Category != sampleID18 {
		t.Fatal(w)
	}
	p.Workspace.Page = pageIPs
	p.Workspace.Order = sampleObsolete
	if w := restoreWorkspace(p, nil); w.Page != pageLibrary || w.Category != allCategories || w.Order != keyByAdded {
		t.Fatal(w)
	}
}

func TestDownloadFindAndWindowedRows(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	tasks := make([]downloader.Task, testDIP1000)
	for i := range tasks {
		tasks[i] = downloader.Task{ID: fmt.Sprint(i), Path: fmt.Sprintf(fileFile04DZip, i), State: downloader.StateCompleted}
	}
	v.tasks.Set(tasks)
	tt.Frame()
	tt.Frame()
	if !tt.HasText(fileFile0000Zip) || tt.HasText(fileFile0999Zip) {
		t.Fatal(msgExpectedOnlyMountedRows)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type(text0999)
	tt.Frame()
	if !tt.Focused(v.tr(keySearchTasks)()) || !tt.HasText(fileFile0999Zip) || tt.HasText(fileFile0000Zip) {
		t.Fatal(msgFindDidNotIsolateLastRow)
	}
}

func TestSafeReason(t *testing.T) {
	_, v := shellFixture(t)
	for _, msg := range []string{v.taskError(fixtureSafeReasonRaw), errorText(languageChinese, errors.New(fixtureSafeReasonRaw), false)} {
		if msg == emptyString || strings.Contains(msg, samplePrivate) {
			t.Fatal(msg)
		}
	}
}

func TestPinUndo(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	v.changeApp(sampleCount1, keyPinApp, nil)
	run()
	entries, err := db.Library(t.Context())
	if err != nil || !entries[firstIndex].Pinned {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyUndoPin)())
	run()
	entries, err = db.Library(t.Context())
	if err != nil || entries[firstIndex].Pinned {
		t.Fatal(err)
	}
}

func TestArtLeaseCleanup(t *testing.T) {
	tt, v, _, _ := categoryDBFixture(t)
	v.cards.Set(sampleCards(cardCount150))
	tt.Frame()
	if len(v.artUsers) == emptyCount || len(v.artUsers) >= wantCount150 {
		t.Fatal(len(v.artUsers))
	}
	var leases []*artLease
	for _, l := range v.artUsers {
		l.image.Set(ui.NewBitmap(image.NewRGBA(image.Rect(sampleCount0, sampleCount0, testDIP3, testDIP3))))
		leases = append(leases, l)
	}
	tt.Frame()
	v.page.Set(pageDownloads)
	tt.Frame()
	for _, l := range leases {
		if l.users != wantCount0 || l.image.Peek() != nil {
			t.Fatal(msgLeaseRetainedAfterLeavingLibrary)
		}
	}
	if len(v.artUsers) != emptyCount {
		t.Fatal(msgBitmapRetainedAfterLeavingLibrary)
	}
}

const (
	cardCount14                                 = 14
	cardCount150                                = 150
	fileFile0000Zip                             = "file-0000.zip"
	fileFile04DZip                              = "file-%04d.zip"
	fileFile0999Zip                             = "file-0999.zip"
	formatCategoryCounts0F                      = "category-counts-%.0f"
	formatHeading03D                            = "Heading%03d"
	formatHeading03DNNLine03                    = "## Heading%03d\n\nLine%03d\n\n"
	msgAnchorMissing                            = "anchor missing"
	msgBitmapRetainedAfterLeavingLibrary        = "bitmap retained after leaving library"
	msgBoxDidNotClear                           = "box did not clear"
	msgCancelDispatchedDTimesBeforeConfirmation = "cancel dispatched %d times before confirmation"
	msgCancelDispatchedOnPress                  = "cancel dispatched on press"
	msgCancelFollowedPointerOutside             = "cancel followed pointer outside"
	msgCategoryDraftLost                        = "category draft lost"
	msgCategorySearch                           = "category search"
	msgClosedInspectorWhileSearching            = "closed inspector while searching"
	msgEquivalentRepositoryNotRestored          = "equivalent repository not restored"
	msgEscapeDidNotDismiss                      = "escape did not dismiss"
	msgEscapeDidNotRestoreAssets                = "escape did not restore assets"
	msgExpectedOnlyMountedRows                  = "expected only mounted rows"
	msgFilenameDidNotSelect                     = "filename did not select"
	msgFindCommand                              = "find command"
	msgFindDidNotIsolateLastRow                 = "find did not isolate last row"
	msgHiddenSearchActivated                    = "hidden search activated"
	msgIncorrectResults                         = "incorrect results"
	msgInitialSelection                         = "initial selection"
	msgInputLost                                = "input lost"
	msgLeaseRetainedAfterLeavingLibrary         = "lease retained after leaving library"
	msgMisalignedCounts                         = "misaligned counts"
	msgMissingCancel                            = "missing cancel"
	msgMissingCount                             = "missing count"
	msgMovedDuringRefresh                       = "moved during refresh"
	msgNoAttachmentSearch                       = "no attachment search"
	msgNoConfirmation                           = "no confirmation"
	msgNoRange                                  = "no range"
	msgNotAllSelected                           = "not all selected"
	msgNotesDidNotScrollToAVisible              = "notes did not scroll to a visible heading"
	msgOldAssetsStillActive                     = "old assets still active"
	msgOutsideClickDidNotDismissTheAdd          = "outside click did not dismiss the add form"
	msgReadingPositionLost                      = "reading position lost"
	msgRenameCommand                            = "rename command"
	msgSearchDidNotTakeFocus                    = "search did not take focus"
	msgSelectionReset                           = "selection reset"
	msgStaleConfirmation                        = "stale confirmation"
	msgSwitchLabelInactive                      = "switch label inactive"
	msgTextSelectionStolen                      = "text selection stolen"
	sample258Abc                                = "#258abc"
	sampleCompiler                              = "Compiler"
	sampleDifferentThing                        = "different/thing"
	sampleKFGJ                                  = " KFGJ "
	sampleKaifagongju                           = "kaifagongju"
	sampleNothingHere                           = "nothing-here"
	sampleObsolete                              = "obsolete"
	sampleResourcesTitle                        = "Resources"
	sampleTestNotes                             = "Test notes"
	sampleTestrepo                              = "testrepo"
	text10                                      = "10"
	text14                                      = "14"
	text0999                                    = "0999"
	text开发                                      = "开发"
	text开发工具                                    = "开发工具"
	text待保存                                     = "待保存"
	urlGithubComJqlangJqIssues                  = "https://github.com/jqlang/jq/issues"
	urlGithubComJqlangJqReleasesDownload        = "https://github.com/jqlang/jq/releases/download/v2/windows.zip"
	urlGithubComORReleasesDownloadInteraction   = "https://github.com/o/r/releases/download/v2/windows.zip"
)
