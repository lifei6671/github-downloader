package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

func categoryFixture(t *testing.T, dark bool) (*ui.Tester, *desktopShell) {
	tt, v := shellWithTheme(t, dark)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	cards := sampleCards(6)
	cards[0].CategoryID = 1
	cards[1].CategoryID = 2
	cards[2].CategoryID = 1
	cards[4].CategoryID = 1
	v.categories.list.Set([]store.Category{{ID: 1, Name: "Dev"}, {ID: 2, Name: "Tools"}})
	v.cards.Set(cards)
	v.page.Set(pageLibrary)
	tt.Frame()
	tt.Frame()
	return tt, v
}

func pressCard(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatal(name, tt.Texts())
	}
	tt.ClickAt(r.Center())
	tt.Frame()
}

func TestCategoryFilterAndSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	click(t, tt, "Dev")
	if a.active.Peek() != 1 || tt.HasExactText(testLocalSend) || !tt.HasExactText(testNeovim) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	if !a.selected.PeekHas(1) || v.inspecting.Peek().id != 0 {
		t.Fatal("card press should toggle selection", a.selected.PeekKeys(), tt.Texts())
	}
	click(t, tt, v.tr(keySelectVisible)())
	if a.selected.PeekLen() != 3 {
		t.Fatal(a.selected.PeekKeys())
	}
	click(t, tt, v.tr(keySearchApps)())
	tt.Type(testMotrix)
	tt.Frame()
	if a.selected.PeekLen() != 1 || !a.selected.PeekHas(1) {
		t.Fatal("hidden selection", a.selected.PeekKeys())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	if a.organizing.Peek() || a.selected.PeekLen() != 0 {
		t.Fatal("organize mode did not exit")
	}
}

func TestOrganizeClearSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	click(t, tt, v.tr(keyOrganizeApps)())
	click(t, tt, v.tr(keySelectVisible)())
	click(t, tt, v.tr(keySearchApps)())
	tt.Type(testMotrix)
	tt.Frame()
	if a.selected.PeekLen() != 1 || len(a.parked) != 5 {
		t.Fatal("expected a filtered selection")
	}
	click(t, tt, v.tr(keyClearSelection)())
	a.search.Set("")
	tt.Frame()
	if !a.organizing.Peek() || a.selected.PeekLen() != 0 || len(a.parked) != 0 || a.pivot != 0 {
		t.Fatal("cancel should clear the batch without leaving organize mode")
	}
	pressCard(t, tt, testLocalSend)
	click(t, tt, v.tr(keyFinishOrganizing)())
	if a.organizing.Peek() || a.selected.PeekLen() != 0 || v.cards.Peek()[1].CategoryID != 2 {
		t.Fatal("finish changed a category or left a pending selection")
	}
}

func TestCategoryScreens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		lang := languageChinese
		if dark {
			lang = languageEnglish
			v.language.Set(lang)
			tt.Resize(820, 600)
		}
		list := app.DefaultCategories(lang)
		for i := range list {
			list[i].ID = int64(i + 1)
		}
		v.categories.list.Set(list)
		tt.Frame()
		capture := func(name string) {
			tt.Frame()
			if dir := os.Getenv(testStitchPreview); dir != "" {
				savePreview(t, filepath.Join(dir, "category-"+name+"-"+lang+".png"), tt.Image())
			}
		}
		capture("grid")
		r, ok := tt.Find(testMotrix)
		if !ok {
			t.Fatal(tt.Texts())
		}
		tt.RightClickAt(r.Center())
		tt.Frame()
		if !tt.HasText(v.tr(keyMoveToCategory)()) {
			t.Fatal("missing context menu", tt.Texts())
		}
		capture("context")
		tt.MoveTo(categoryPoint(t, tt, v.tr(keyMoveToCategory)()))
		tt.Advance(400 * time.Millisecond)
		if !tt.HasText(v.tr(keyNewCategory)()) {
			t.Fatal("missing category submenu")
		}
		capture("submenu")
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		if dark {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		capture("filter")
		r, ok = tt.Find(list[0].Name)
		if !ok {
			t.Fatal("category missing")
		}
		tt.RightClickAt(r.Center())
		tt.Frame()
		capture("menu")
		click(t, tt, v.tr(keyDeleteCategory)())
		if !tt.HasText(fmt.Sprintf(v.tr(keyDeleteCategoryHint)(), list[0].Name, 3)) {
			t.Fatal("missing confirmation")
		}
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		if dark && !v.categories.popup.Peek() {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		click(t, tt, v.tr(keyNewCategory)())
		capture("new")
		tt.KeyPress(0, ui.KeyEnter)
		tt.Frame()
		if !tt.HasText(v.tr(keyCategoryBlank)()) {
			t.Fatal("expected empty validation")
		}
		tt.Type(strings.Repeat("测", library.MaxCategoryNameLength+1))
		tt.KeyPress(0, ui.KeyEnter)
		tt.Frame()
		if !tt.HasText(v.tr(keyCategoryLong)()) {
			t.Fatal("expected length validation", lang)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type("Reading")
		capture("editor")
		if !tt.Focused(v.tr(keyCategoryName)()) || tt.HasText(v.tr(keyCategoryLong)()) {
			t.Fatal("editor lost focus or validation did not reset")
		}
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		if v.categories.edit.Peek() != nil {
			t.Fatal("escape did not cancel edit")
		}
		if v.categories.popup.Peek() {
			tt.KeyPress(0, ui.KeyEscape)
			tt.Frame()
		}
		click(t, tt, v.tr(keyOrganizeApps)())
		pressCard(t, tt, testMotrix)
		capture("select")
		click(t, tt, v.tr(keyFinishOrganizing)())
		click(t, tt, v.tr(keyAddApp)())
		capture("add")
		click(t, tt, v.tr(keyUncategorized)())
		click(t, tt, v.tr(keyNewCategory)())
		capture("picker")
		if !tt.HasText(v.tr(keyCategoryName)()) || !tt.HasText(v.tr(keyRepoInput)()) {
			t.Fatal("picker should edit inside the add form")
		}
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		if !tt.HasText(v.tr(keyRepoInput)()) {
			t.Fatal("closed the add form")
		}
	}
}

func categoryDBFixture(t *testing.T) (*ui.Tester, *desktopShell, *store.Store, func()) {
	tt, v := categoryFixture(t, false)
	db, err := store.Open(filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := t.Context()
	l := library.New(db, nil, nil)
	for _, c := range v.categories.list.Peek() {
		if _, err := l.SaveCategory(ctx, store.Category{Name: c.Name}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range v.cards.Peek() {
		if _, err := db.AddRepository(ctx, c.Repo, c.ID, c.CategoryID, c.Metadata); err != nil {
			t.Fatal(err)
		}
	}
	v.app = &app.App{Library: l}
	var job func()
	v.background = func(f func()) { job = f }
	v.post = func(f func()) { f() }
	run := func() {
		t.Helper()
		if job == nil {
			t.Fatal("missing write")
		}
		fn := job
		job = nil
		fn()
		tt.Frame()
		tt.Advance(time.Millisecond * 300)
	}
	return tt, v, db, run
}

func TestCategoryInlineCreation(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type("org/project")
	click(t, tt, v.tr(keyUncategorized)())
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("Work")
	click(t, tt, v.tr(keyCategoryAppearance)())
	click(t, tt, v.tr(keyCatTerminal)())
	click(t, tt, v.tr(keyCategoryTeal)())
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	tt.ClickAt(categoryPoint(t, tt, v.tr(keyAddRepo)()))
	tt.Frame()
	if !tt.HasText(v.tr(keyCreateCategory)()) {
		t.Fatal("submitted repository while category draft was open")
	}
	click(t, tt, v.tr(keyCreateCategory)())
	run()
	if c := v.categories.list.Peek()[2]; c.Icon != iconTerminal || c.Color != "teal" {
		t.Fatal(c)
	}
	click(t, tt, v.tr(keyRepoInput)())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if !tt.HasExactText("Work") || tt.Clipboard() != "org/project" {
		t.Fatal(tt.Clipboard(), tt.HasExactText("Work"))
	}
	click(t, tt, v.tr(keyCancel)())
	v.inspecting.Set(appInspection{id: 1})
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "category-details.png"), tt.Image())
	}
	click(t, tt, "Dev")
	click(t, tt, "Work")
	run()
	entries, err := db.Library(t.Context())
	if err != nil || entries[0].CategoryID != 3 {
		t.Fatal(err, entries)
	}
}

func TestCategoryManager(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	a := &v.categories

	grip := func(name string) ui.Point {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatal(name)
		}
		return r.Center()
	}
	menu := func(name string) { tt.RightClickAt(grip(name)); tt.Frame() }
	end := grip("Tools")
	end.Y += 12
	tt.Drag(grip("Dev"), end)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[0].Name != "Tools" {
		t.Fatal(list, err)
	}
	menu("Tools")
	click(t, tt, v.tr(keyRenameCategory)())
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "Tools" {
		t.Fatal("missing rename selection", tt.Clipboard())
	}
	tt.Type("Tools2")
	tt.KeyPress(0, ui.KeyEnter)
	run()
	if !tt.HasExactText("Tools2") {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("dev")
	click(t, tt, v.tr(keyCreateCategory)())
	run()
	if !tt.HasText(v.tr(keyCategoryExists)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyCategoryName)())
	tt.Type("s")
	tt.Frame()
	if tt.HasText(v.tr(keyCategoryExists)()) {
		t.Fatal("duplicate error remained after editing")
	}
	click(t, tt, v.tr(keyCancel)())
	menu("Tools2")
	click(t, tt, v.tr(keyDeleteCategory)())
	click(t, tt, v.tr(keyDeleteCategory)())
	run()
	entries, err := db.Library(t.Context())
	if err != nil || len(a.list.Peek()) != 1 || entries[1].CategoryID != 0 {
		t.Fatal(err, entries)
	}
	click(t, tt, v.tr(keyUndoMove)())
	run()
	entries, err = db.Library(t.Context())
	if err != nil || len(a.list.Peek()) != 2 || a.list.Peek()[0].Name != "Tools2" || entries[1].CategoryID != a.list.Peek()[0].ID || v.cards.Peek()[1].CategoryID != entries[1].CategoryID {
		t.Fatal(err, entries, a.list.Peek())
	}
}

func TestCategoryMoveAndUndo(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	ctx := t.Context()
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	pressCard(t, tt, testLocalSend)
	click(t, tt, v.tr(keyMoveToCategory)())
	click(t, tt, v.tr(keyUncategorized)())
	run()
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "category-undo.png"), tt.Image())
	}
	entries, err := db.Library(ctx)
	if err != nil || entries[0].CategoryID != 0 || entries[1].CategoryID != 0 || !v.categories.organizing.Peek() || v.categories.flight.Peek() != nil {
		t.Fatal(err, entries)
	}
	click(t, tt, v.tr(keyUndoMove)())
	run()
	entries, err = db.Library(ctx)
	if err != nil || entries[0].CategoryID != 1 || entries[1].CategoryID != 2 {
		t.Fatal(err, entries)
	}
}

func TestCategoryFlightAfterCommit(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	a := &v.categories
	tt.SetReduceMotion(false)
	click(t, tt, "Dev")
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	pressCard(t, tt, testNeovim)
	first, _ := tt.Find(testMotrix)
	click(t, tt, v.tr(keyMoveToCategory)())
	click(t, tt, "Tools")
	if a.flight.Peek() != nil || a.selected.PeekLen() != 2 {
		t.Fatal("a pending write must leave the selection intact")
	}
	run()
	f := a.flight.Peek()
	if f == nil || len(f.cards) != 2 || f.to != 2 || f.cards[3].delay <= f.cards[1].delay {
		t.Fatal("missing staggered flight", f)
	}
	if !tt.HasText(fmt.Sprintf(v.tr(keyCategoryBatchMoved)(), 2, "Tools")) {
		t.Fatal("missing committed batch count")
	}
	if !a.categoryAnchors[2].Bounds().Contains(f.frame.Peek().target) || len(a.filtered()) != 1 {
		t.Fatal("wrong destination or stale source category")
	}
	// The source rows have left the grid. Only their non-interactive copies
	// can still render here, and they should be smaller and moving left.
	moving, ok := tt.Find(testMotrix)
	if !ok || moving.W >= first.W || moving.Center().X >= first.Center().X {
		t.Fatal("expected a shrinking, moving card", first, moving)
	}
	for _, n := range tt.Access().Nodes {
		if n.Label == testMotrix || n.Label == testOwner0Motrix {
			t.Fatal("animation exposed a duplicate interactive card")
		}
	}
	click(t, tt, v.tr(keyUndoMove)())
	run()
	entries, err := db.Library(t.Context())
	if err != nil || a.flight.Peek() != nil || len(a.filtered()) != 3 || entries[0].CategoryID != 1 || entries[2].CategoryID != 1 {
		t.Fatal("undo during flight", err, entries)
	}
}

func TestCategoryFlightDestinations(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		tt, v, _, run := categoryDBFixture(t)
		a := &v.categories
		tt.SetReduceMotion(false)
		if narrow {
			tt.Resize(820, 640)
		} else {
			list := a.list.Peek()
			for i := range 36 {
				list = append([]store.Category{{ID: int64(i + 3), Name: fmt.Sprint(i)}}, list...)
			}
			a.list.Set(list)
		}
		tt.Frame()
		click(t, tt, v.tr(keyOrganizeApps)())
		pressCard(t, tt, testMotrix)
		pressCard(t, tt, testLocalSend)
		a.move(a.dragCards(v.cards.Peek()[0]), 2, true)
		run()
		f := a.flight.Peek()
		target := a.categoryAnchors[2]
		if narrow {
			target = a.compactTrigger
		}
		if f == nil || len(f.cards) != 1 || f.cards[1].card.ID != 1 || target.Shown().Empty() || !target.Bounds().Contains(f.frame.Peek().target) {
			t.Fatal("missing destination or animated an unchanged entry", narrow, target.Bounds(), f)
		}
		tt.Advance(time.Second)
		if a.flight.Peek() != nil || a.selected.PeekLen() != 0 || !tt.HasExactText(testMotrix) || !tt.HasText(v.tr(keyUndoMove)()) {
			t.Fatal("animation did not settle back into the smart view")
		}
	}
}

func TestFailedCategoryMoveKeepsSelection(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	tt.SetReduceMotion(false)
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	// Simulate an independently changed source. The store rejects the batch.
	if err := db.MoveApps(t.Context(), []store.CategoryMove{{EntryID: 1, From: 1, To: 0}}); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyMoveToCategory)())
	click(t, tt, "Tools")
	run()
	if v.categories.flight.Peek() != nil || !v.categories.selected.PeekHas(1) || !tt.HasText(v.tr(keyCategoryFailed)()) {
		t.Fatal("failed write should leave the card selected with an error")
	}
}

func TestCategoryFlightInterruption(t *testing.T) {
	for _, action := range []string{"resize", "page", "reduce motion", "finish"} {
		t.Run(action, func(t *testing.T) {
			tt, v, db, run := categoryDBFixture(t)
			tt.SetReduceMotion(false)
			click(t, tt, v.tr(keyOrganizeApps)())
			pressCard(t, tt, testMotrix)
			click(t, tt, v.tr(keyMoveToCategory)())
			click(t, tt, "Tools")
			run()
			if v.categories.flight.Peek() == nil {
				t.Fatal("no flight to interrupt")
			}
			switch action {
			case "resize":
				tt.Resize(820, 640)
			case "page":
				v.page.Set(pageSettings)
			case "reduce motion":
				tt.SetReduceMotion(true)
			case "finish":
				click(t, tt, v.tr(keyFinishOrganizing)())
			}
			tt.Frame()
			entries, err := db.Library(t.Context())
			if err != nil || v.categories.flight.Peek() != nil || entries[0].CategoryID != 2 {
				t.Fatal("interruption should stop only the animation", err, entries)
			}
		})
	}
}

func categoryPoint(t *testing.T, tt *ui.Tester, name string) ui.Point {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatal(name, tt.Texts())
	}
	return r.Center()
}

func TestCardCategoryInCompactGrid(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.Resize(940, 890)
	tt.Frame()
	a := &v.categories
	// With the rail collapsed these labels must come from the cards.
	if !a.narrow() || !tt.HasExactText("Dev") || !tt.HasExactText(v.tr(keyUncategorized)()) {
		t.Fatal(tt.Texts())
	}
	long := "开发工具与实用程序测试分类"
	a.list.Set([]store.Category{{ID: 1, Name: long, Icon: iconCodeSSlash, Color: "blue"}, {ID: 2, Name: "Tools"}})
	tt.Frame()
	label, ok := tt.Find(long)
	if !ok || label.W == 0 || label.W > 88 || tt.HasExactText("Dev") {
		t.Fatal(label, tt.Texts())
	}
	a.choose(1)
	tt.Frame()
	if strings.Count(strings.Join(tt.Texts(), "\n"), long) < 2 {
		t.Fatal("category missing from its own cards", tt.Texts())
	}
}

func TestCardCategorySharesMetadataRow(t *testing.T) {
	tt, v := categoryFixture(t, false)
	card := v.cards.Peek()[0]
	card.Metadata.Language = "Rust"
	v.cards.Set([]library.Card{card})
	for _, width := range []int{940, 860} {
		tt.Resize(float32(width), 850)
		tt.Frame()
		tt.Frame()
		category, ok := tt.Find("Dev")
		lang, found := tt.Find("Rust")
		if !ok || !found || category.X < lang.X+lang.W || category.Center().Y < lang.Y || category.Center().Y > lang.Y+lang.H {
			t.Fatalf("width %d: category %v should follow language %v", width, category, lang)
		}
	}
}

func TestCardDragBoundsAcrossWindow(t *testing.T) {
	client := mygo.Rectangle{X: -1400, Y: 83, Width: 1180, Height: 800}
	panel := ui.Rect{X: 240, Y: 200, W: 300, H: 274}
	press := mygo.Point{X: -1023, Y: 351}
	for _, pt := range []mygo.Point{{X: -1430, Y: 452}, {X: 125, Y: 57}, press} {
		box := cardDragBounds(client, panel, 1.25, press, pt)
		if box.X+77 != pt.X || box.Y+18 != pt.Y || box.Width != 375 || box.Height != 343 {
			t.Fatalf("lost grab at %v: %v", pt, box)
		}
	}
}

func TestCardDragOutsideAndBack(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	from, to := categoryPoint(t, tt, testMotrix), categoryPoint(t, tt, "Tools")
	outside := ui.Point{X: -40, Y: to.Y}
	for _, back := range []bool{false, true} {
		tt.Press(from, 0)
		tt.MoveTo(to)
		tt.MoveTo(outside)
		if !v.categories.dragging.Peek() {
			t.Fatal("drag stopped at window edge")
		}
		if !back {
			tt.Release(outside)
			if v.categories.dragging.Peek() || v.categories.busy.Peek() || v.categories.count(2) != 1 {
				t.Fatal("release outside should cancel the drag")
			}
			continue
		}
		tt.MoveTo(to)
		tt.Release(to)
		run()
		if v.categories.dragging.Peek() || v.categories.count(2) != 2 {
			t.Fatal("drop after re-entry failed")
		}
	}
}

func TestCategoryDragPreview(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		name := testMotrix
		if dark {
			name = testNeovim // rightmost column
		}
		card, ok := tt.Find(name)
		if !ok {
			t.Fatal(tt.Texts())
		}
		from := card.Center()
		if dark {
			from.X += card.W / 4
		}
		to := categoryPoint(t, tt, "Tools")
		tt.MoveTo(from)
		tt.Press(from, 0)
		tt.MoveTo(ui.Point{X: from.X - 20, Y: from.Y})
		tt.Frame()
		assertTextContrast(t, tt, name, card)
		// The preview should stay tinted over other cards in the grid.
		gridPoint := ui.Point{X: from.X - card.W + 20, Y: to.Y}
		checkGridPreview := func() {
			tt.MoveTo(gridPoint)
			tt.Frame()
			img := tt.Image()
			theme := v.light
			if dark {
				theme = v.dark
			}
			fill := theme.Resolve(navSelectionColor)
			absDiff := func(a, b uint8) uint8 { return max(a, b) - min(a, b) }
			matches, samples := 0, 0
			left := gridPoint.X - (from.X - card.X)
			for y := int(to.Y - card.H/3); y < int(to.Y-card.H/12); y++ {
				for x := int(left + card.W/4); x < int(left+card.W*2/3); x++ {
					c := img.RGBAAt(x, y)
					if absDiff(c.R, fill.R) < 16 && absDiff(c.G, fill.G) < 16 && absDiff(c.B, fill.B) < 16 {
						matches++
					}
					samples++
				}
			}
			if matches*2 <= samples {
				t.Errorf("dark=%t: drag background visible in %d/%d samples", dark, matches, samples)
			}
		}
		checkGridPreview()
		// Move horizontally within one target. Its highlight doesn't change,
		// so the moving pixels below the list must belong to the preview.
		tt.MoveTo(ui.Point{X: to.X + 60, Y: to.Y})
		tt.Frame()
		before := tt.Image()
		tt.MoveTo(to)
		tt.Frame()
		after := tt.Image()
		if dir := os.Getenv(testStitchPreview); dir != "" {
			savePreview(t, filepath.Join(dir, fmt.Sprintf("drag-dark-%t.png", dark)), after)
		}
		moved := 0
		for y := int(to.Y + 32); y < int(to.Y+card.H/2); y++ {
			for x := int(to.X) - 80; x < int(to.X)+80; x++ {
				if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
					moved++
				}
			}
		}
		if moved < 300 {
			t.Errorf("dark=%t: preview stopped at the sidebar (%d changed pixels)", dark, moved)
		}
		checkGridPreview()
		tt.MoveTo(to)
		tt.KeyPress(0, ui.KeyEscape)
		tt.Release(to)
		tt.Frame()
		assertTextContrast(t, tt, name, card)
	}
}

func TestCategoryDragApp(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	to := categoryPoint(t, tt, "Tools")
	tt.Press(categoryPoint(t, tt, testMotrix), 0)
	tt.MoveTo(to)
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "category-drag.png"), tt.Image())
	}
	tt.Release(to)
	tt.Frame()
	run()
	check := func(id int64, count int) {
		t.Helper()
		entries, err := db.Library(t.Context())
		if err != nil || entries[0].CategoryID != id || v.cards.Peek()[0].CategoryID != id || v.categories.count(2) != count {
			t.Fatal(err, entries[0].CategoryID, v.cards.Peek()[0].CategoryID, v.categories.count(2))
		}
	}
	check(2, 2)
	click(t, tt, v.tr(keyUndoMove)())
	run()
	check(1, 1)
	tt.Drag(categoryPoint(t, tt, testMotrix), categoryPoint(t, tt, v.tr(keyUncategorized)()))
	run()
	check(0, 1)
}

func TestCategoryAppearanceAndOrder(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	menu := func() {
		tt.MoveTo(categoryPoint(t, tt, "Dev"))
		tt.Frame()
		click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), "Dev"))
	}
	menu()
	before, ok := tt.Find(v.tr(keyCategoryAppearance)())
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(before.Center())
	tt.Frame()
	if after, _ := tt.Find(v.tr(keyCategoryAppearance)()); after != before {
		t.Fatal("menu shifted", before, after)
	}
	click(t, tt, v.tr(keyCategoryAppearance)())
	click(t, tt, v.tr(keyCatTerminal)())
	run()
	click(t, tt, v.tr(keyCategoryTeal)())
	run()
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "category-appearance.png"), tt.Image())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	menu()
	click(t, tt, v.tr(keyCategoryDown)())
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[1].Icon != iconTerminal || list[1].Color != "teal" || list[1].Name != "Dev" || list[1] != v.categories.list.Peek()[1] {
		t.Fatal(list, err)
	}
	menu()
	click(t, tt, v.tr(keyCategoryUp)())
	run()
	if v.categories.list.Peek()[0].ID != 1 {
		t.Fatal("order not restored")
	}
}

func TestCategoryLongNameAndResize(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	name := strings.Repeat("测", library.MaxCategoryNameLength)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(name)
	tt.KeyPress(0, ui.KeyEnter)
	run()
	if v.categories.active.Peek() != 3 || !tt.HasText(v.tr(keyCategoryEmpty)()) {
		t.Fatal(tt.Texts())
	}
	tt.Resize(820, 600)
	tt.Frame()
	click(t, tt, v.tr(keyAddApp)())
	if !tt.HasExactText(name) {
		t.Fatal("should default to active category", tt.Texts())
	}
	click(t, tt, name)
	if !tt.HasText(v.tr(keyNewCategory)()) {
		t.Fatal("expected add picker", tt.Texts())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyCancel)())
	click(t, tt, v.tr(keyCategoryNav)())
	click(t, tt, "Tools")
	tt.Resize(1400, 850)
	tt.Frame()
	if v.categories.active.Peek() != 2 || v.categories.popup.Peek() || !tt.HasExactText(testLocalSend) || tt.HasExactText(testMotrix) {
		t.Fatal(tt.Texts())
	}
	v.categories.status.Set(keyAvailable)
	tt.Frame()
	if v.categories.count(1) != 3 || v.categories.count(2) != 1 || v.categories.count(allCategories) != 6 {
		t.Fatal(v.categories.counts())
	}
}

func TestCategoryWriteFailure(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("Broken")
	tt.KeyPress(0, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) != 2 || len(v.categories.list.Peek()) != 2 || !tt.HasText(v.tr(keyCategoryFailed)()) || v.categories.edit.Peek().name.Peek() != "Broken" {
		t.Fatal(err, list, tt.Texts())
	}
	click(t, tt, v.tr(keyCancel)())
	tt.Drag(categoryPoint(t, tt, testMotrix), categoryPoint(t, tt, "Tools"))
	run()
	if v.cards.Peek()[0].CategoryID != 1 || !tt.HasText(v.tr(keyCategoryFailed)()) {
		t.Fatal(tt.Texts())
	}
}

func TestCategoryAppearanceWriteFailure(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryEditIcon)(), "Tools"))
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	click(t, tt, v.tr(keyCategoryPurple)())
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[1].Color != "" || v.categories.list.Peek()[1].Color != "" || !tt.HasText(v.tr(keyCategoryFailed)()) || !tt.HasText(v.tr(keyCategoryColor)()) {
		t.Fatal(err, list, tt.Texts())
	}
}

func TestCategoryDeleteFailure(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	tt.RightClickAt(categoryPoint(t, tt, "Dev"))
	tt.Frame()
	click(t, tt, v.tr(keyDeleteCategory)())
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	click(t, tt, v.tr(keyDeleteCategory)())
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) != 2 || v.categories.removing.Peek().ID != 1 || !tt.HasText(v.tr(keyCategoryFailed)()) || v.categories.count(1) != 3 {
		t.Fatal(err, list, tt.Texts())
	}
}

func TestCategoryCardSubmenu(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix))
	tt.MoveTo(categoryPoint(t, tt, v.tr(keyMoveToCategory)()))
	tt.Advance(400 * time.Millisecond)
	if !tt.HasText(v.tr(keyNewCategory)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Tools")
	run()
	if v.cards.Peek()[0].CategoryID != 2 {
		t.Fatal("submenu move failed")
	}
}

func TestCategoryIconDraft(t *testing.T) {
	for _, w := range []float32{1180, 820} {
		tt, v, db, run := categoryDBFixture(t)
		tt.Resize(w, 650)
		tt.Frame()
		if w == 820 {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		click(t, tt, v.tr(keyNewCategory)())
		tt.Type("Design")
		click(t, tt, v.tr(keyCategoryAppearance)())
		click(t, tt, v.tr(keyCatFocus)())
		click(t, tt, v.tr(keyCategoryPink)())
		if dir := os.Getenv(testStitchPreview); dir != "" {
			savePreview(t, filepath.Join(dir, fmt.Sprintf("category-draft-%.0f.png", w)), tt.Image())
		}
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		if !tt.Focused(v.tr(keyCategoryName)()) {
			t.Fatal(w, "focus not restored", tt.Texts())
		}
		tt.KeyPress(0, ui.KeyEnter)
		run()
		list, err := db.Categories(t.Context())
		if err != nil || len(list) != 3 || list[2].Name != "Design" || list[2].Icon != iconFocus3 || list[2].Color != "pink" {
			t.Fatal(w, list, err)
		}
		if w == 820 {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		click(t, tt, fmt.Sprintf(v.tr(keyCategoryEditIcon)(), "Design"))
		click(t, tt, v.tr(keyCategoryPurple)())
		run()
		if v.categories.list.Peek()[2].Color != "purple" || !tt.HasText(v.tr(keyCategoryIcon)()) {
			t.Fatal(w, tt.Texts())
		}
	}
}

func TestCategoryCustomColor(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	tt.SetLocale(languageEnglish)
	t.Cleanup(func() { tt.SetLocale(emptyString) })
	edit := func(value string) {
		t.Helper()
		click(t, tt, v.tr(keyCategoryCustomColor)())
		click(t, tt, "Hex")
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		tt.Frame()
	}
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("Studio")
	click(t, tt, v.tr(keyCategoryAppearance)())
	click(t, tt, v.tr(keyCatMusic)())
	edit("#4b72c8d9")
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "category-custom-color.png"), tt.Image())
	}
	click(t, tt, v.tr(keyCategoryApplyColor)())
	if v.categories.edit.Peek().item.Peek().Color != "#4B72C8D9" || v.categories.busy.Peek() {
		t.Fatal("draft not updated", v.categories.edit.Peek().item.Peek())
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	tt.KeyPress(0, ui.KeyEnter)
	run()
	check := func(want string) {
		t.Helper()
		list, err := db.Categories(t.Context())
		if err != nil || len(list) != 3 || list[2].Name != "Studio" || list[2].Icon != "music-2" || list[2].Color != want || list[2] != v.categories.list.Peek()[2] {
			t.Fatal(err, list)
		}
	}
	check("#4B72C8D9")
	tt.Resize(820, 600)
	tt.Frame()
	click(t, tt, v.tr(keyCategoryNav)())
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryEditIcon)(), "Studio"))
	edit("#ee7711")
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "category-custom-narrow.png"), tt.Image())
	}
	if v.categories.busy.Peek() {
		t.Fatal("preview triggered a write")
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	check("#4B72C8D9")
	edit("#ee7711")
	click(t, tt, v.tr(keyCategoryApplyColor)())
	run()
	check("#EE7711")
	click(t, tt, v.tr(keyCategoryTeal)())
	run()
	check("teal")
}
