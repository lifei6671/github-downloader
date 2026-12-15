package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	click(t, tt, v.tr(keyCategoryFilter)())
	trailingCheck(t, tt, ui.RoleListItem, v.tr(keyLibraryAll)())
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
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
		click(t, tt, v.tr(keySortOrder)())
		tt.MoveTo(categoryPoint(t, tt, v.tr(keyByStars)()))
		capture("sort")
		trailingCheck(t, tt, ui.RoleListItem, v.tr(keyByAdded)())
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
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
		tt.MoveTo(trailingCheck(t, tt, ui.RoleMenuItemRadio, list[0].Name))
		capture("submenu")
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		tt.KeyPress(0, ui.KeyEscape)
		tt.Frame()
		if dark {
			click(t, tt, v.tr(keyCategoryNav)())
			trailingCheck(t, tt, ui.RoleButton, v.tr(keyLibraryAll)())
			tt.MoveTo(categoryPoint(t, tt, list[0].Name))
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
		capture("validation")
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

func TestCategoryEditorActions(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	assertActions := func(key string) {
		t.Helper()
		tt.Frame()
		input, ok := tt.Find(v.tr(keyCategoryName)())
		save, found := tt.Find(v.tr(key)())
		cancel, exists := tt.Find(v.tr(keyCancel)())
		if !ok || !found || !exists || save.Y < input.Y+input.H || cancel.X < save.X+save.W || cancel.Y != save.Y {
			t.Fatal("expected save and cancel below the field", input, save, cancel)
		}
	}
	click(t, tt, v.tr(keyNewCategory)())
	assertActions(keyCreateCategory)
	tt.Type("Reading")
	tt.Key(ui.Cmd, ui.KeyEnter)
	run()
	if v.categories.active.Peek() != 3 || v.categories.edit.Peek() != nil {
		t.Fatal("shortcut did not create the category")
	}
	v.language.Set(languageEnglish)
	tt.Frame()
	click(t, tt, "Reading")
	tt.Key(0, ui.KeyF2)
	assertActions(keySaveCategory)
	tt.Type("Books")
	tt.Frame()
	menuPreview(t, tt, "category-rename-en")
	tt.Key(ui.Cmd, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) != 3 || list[2].Name != "Books" {
		t.Fatal("shortcut did not rename the category", list, err)
	}
}

func TestCategoryEditorInDetails(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := categoryFixture(t, lang == languageEnglish)
		v.language.Set(lang)
		tt.Resize(820, 600)
		tt.Frame()
		click(t, tt, testOwner0Motrix)
		box := func(key string) ui.Rect {
			t.Helper()
			r, ok := tt.Find(v.tr(key)())
			if !ok {
				t.Fatal(lang, key, tt.Texts())
			}
			return r
		}
		positions := func() [3]ui.Rect {
			return [3]ui.Rect{box(keyPinApp), box(keyStopTracking), box(keyRemoveApp)}
		}
		before := positions()
		checkStable := func() {
			t.Helper()
			if tt.HasExactText(v.tr(keyAppCategory)()) {
				t.Fatal("unexpected category label in app details", lang)
			}
			if got := positions(); got != before {
				t.Fatal("editing a category moved the footer", lang, before, got)
			}
		}
		checkStable()
		picker, ok := tt.Find("Dev")
		if !ok || picker.X < before[1].X+before[1].W || picker.X+picker.W > before[2].X || picker.Center().Y != before[2].Center().Y {
			t.Fatal("expected category picker before Remove", lang, before, picker)
		}
		menuPreview(t, tt, "details-before-"+lang)
		click(t, tt, "Dev")
		click(t, tt, v.tr(keyNewCategory)())
		checkStable()
		field, save, cancel, remove := box(keyCategoryName), box(keyCreateCategory), box(keyCancel), box(keyRemoveApp)
		if before[1].X+before[1].W > field.X || field.X+field.W > remove.X || field.Center().Y != remove.Center().Y ||
			save.Y+save.H > field.Y || cancel.Y+cancel.H > field.Y {
			t.Fatal("expected the category field before Remove, with actions above", lang, before, field, save, cancel)
		}
		click(t, tt, v.tr(keyCreateCategory)())
		checkStable()
		if !tt.HasText(v.tr(keyCategoryBlank)()) {
			t.Fatal("missing category validation")
		}
		tt.Type("Reading")
		tt.Frame()
		checkStable()
		menuPreview(t, tt, "details-edit-"+lang)
		click(t, tt, v.tr(keyCancel)())
		checkStable()
		if tt.HasText(v.tr(keyCategoryName)()) || tt.HasText(v.tr(keyCreateCategory)()) {
			t.Fatal("cancel should return to app details")
		}
	}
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
	click(t, tt, "Work")
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type("Reading")
	tt.Frame()
	menuPreview(t, tt, "details-edit-wide")
	click(t, tt, v.tr(keyCreateCategory)())
	run() // Create the category, then assign the app to it.
	run()
	entries, err = db.Library(t.Context())
	if err != nil || entries[0].CategoryID != 4 || !tt.HasExactText("Reading") || tt.HasText(v.tr(keyCreateCategory)()) {
		t.Fatal("new category was not applied in details", err, entries)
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
	if !tt.Focused(v.tr(keyCategoryName)()) {
		t.Fatal("duplicate name should return focus to the input")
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
		a.move(a.dragCards(v.cards.Peek()[0]).cards, 2, true)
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

func TestCardSpacingAfterThreeLines(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.Resize(1206, 840)
	tt.SetScale(1.5)
	cards := sampleCards(3)
	c := &cards[1]
	c.Pinned = false
	c.Repo = "cheng5/linker"
	c.Metadata.Description = "An agent-friendly proxy client for macOS and Windows, powered by sing-box and per-app routing, a JS scripting engine and more"
	c.Metadata.Stars = new(int64(139))
	c.CategoryID = 1
	c.Checked = time.Now()
	v.categories.list.Set([]store.Category{{ID: 1, Name: "效率工具"}})
	v.cards.Set(cards)
	tt.Frame()
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "card-spacing.png"), tt.Image())
	}
	desc, found := tt.Find(c.Metadata.Description)
	meta, ok := tt.Find("139")
	if !found || !ok || meta.Y-desc.Y-desc.H < 12 {
		t.Fatalf("three-line description %v, metadata %v", desc, meta)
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

func TestDragCardTransparentCorners(t *testing.T) {
	for _, dark := range []bool{false, true} {
		_, v := categoryFixture(t, dark)
		m := movingCard{card: v.cards.Peek()[0]}
		preview := ui.NewTester(func() { v.drawDragCard(m, true, 1) }, 340, 274)
		t.Cleanup(preview.Close)
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			preview.SetScale(scale)
			img := preview.Image()
			w, h := img.Bounds().Dx(), img.Bounds().Dy()
			inset := int(2 * scale)
			for _, x := range []int{inset, w - 1 - inset} {
				for _, y := range []int{inset, h - 1 - inset} {
					if c := img.RGBAAt(x, y); c.A != 0 {
						t.Errorf("dark=%t scale=%g: drag corner (%d,%d) has background %v", dark, scale, x, y, c)
					}
				}
			}
			if img.RGBAAt(w/2, int(8*scale)).A != 255 {
				t.Errorf("dark=%t scale=%g: missing drag card fill", dark, scale)
			}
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

func TestDragAppOrder(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	a := &v.categories
	point := func(id int64, right bool) ui.Point {
		t.Helper()
		r := a.cardAnchors[id].LayoutBounds()
		if r.Empty() {
			t.Fatalf("card %d not mounted", id)
		}
		x := r.X + 32
		if right {
			x = r.X + r.W - 32
		}
		return ui.Point{X: x, Y: r.Y + 94}
	}
	check := func(order string, want ...int64) {
		t.Helper()
		var got []int64
		for _, c := range a.filtered() {
			got = append(got, c.ID)
		}
		if !tt.HasExactText(v.tr(order)()) || !slices.Equal(got, want) {
			t.Fatalf("order %q %v, want %q %v", a.sortBy.Peek(), got, order, want)
		}
	}
	check(keyByAdded, 2, 1, 3, 4, 5, 6)
	tt.Drag(point(1, false), point(1, true))
	tt.Press(point(1, false), 0)
	tt.MoveTo(point(3, true))
	tt.KeyPress(0, ui.KeyEscape)
	tt.Release(point(3, true))
	tt.Frame()
	if a.busy.Peek() {
		t.Fatal("no-op or canceled drag requested a write")
	}
	check(keyByAdded, 2, 1, 3, 4, 5, 6)
	tt.Press(point(3, false), 0)
	to := point(2, false)
	tt.MoveTo(to)
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "card-insertion.png"), tt.Image())
	}
	tt.Release(to)
	tt.Frame()
	check(keyByAdded, 2, 1, 3, 4, 5, 6)
	run()
	check(keyByCustom, 3, 2, 1, 4, 5, 6)
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "card-order.png"), tt.Image())
	}
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testLocalSend))
	if !tt.HasExactText(v.tr(keyUnfavoriteApp)()) {
		t.Fatal("custom order menu should not promise pinning")
	}
	tt.KeyPress(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyByCustom)())
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	trailingCheck(t, tt, ui.RoleListItem, v.tr(keyByCustom)())
	click(t, tt, v.tr(keyByAdded)())
	check(keyByAdded, 2, 1, 3, 4, 5, 6)
	click(t, tt, v.tr(keyByAdded)())
	trailingCheck(t, tt, ui.RoleListItem, v.tr(keyByAdded)())
	click(t, tt, v.tr(keyByCustom)())
	check(keyByCustom, 3, 2, 1, 4, 5, 6)

	a.choose(1)
	tt.Resize(940, 890)
	tt.Frame()
	check(keyByCustom, 3, 1, 5)
	tt.Drag(point(3, false), point(5, true))
	run()
	check(keyByCustom, 1, 5, 3)
	a.choose(allCategories)
	tt.Frame()
	check(keyByCustom, 1, 2, 5, 4, 3, 6)
	ids, err := library.New(db, nil, nil).AppOrder(t.Context())
	if err != nil || !slices.Equal(ids, []int64{1, 2, 5, 4, 3, 6}) {
		t.Fatal(ids, err)
	}
	added := sampleCards(7)[6]
	added.AddedAt = v.cards.Peek()[0].AddedAt.Add(time.Minute)
	v.cards.Set(append(slices.Clone(v.cards.Peek()), added))
	tt.Frame()
	check(keyByCustom, 7, 1, 2, 5, 4, 3, 6)
}

func TestCardOrderMotion(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	tt.SetReduceMotion(false)
	tt.Frame()
	capture := func(name string) {
		if dir := os.Getenv(testStitchPreview); dir != "" {
			savePreview(t, filepath.Join(dir, "motion-"+name+".png"), tt.Image())
		}
	}
	first := a.cardAnchors[2].LayoutBounds()
	second := a.cardAnchors[1].LayoutBounds()
	third := a.cardAnchors[3].LayoutBounds()
	fourth := a.cardAnchors[4].LayoutBounds()
	start := ui.Point{X: third.X + 34, Y: third.Y + 84}
	to := ui.Point{X: first.X + 34, Y: first.Y + 84}
	tt.Press(start, 0)
	tt.MoveTo(to)
	tt.Frame()
	tt.Advance(48 * time.Millisecond)
	mid := a.cardAnchors[2].Bounds()
	if mid.X <= first.X || mid.X >= second.X || a.busy.Peek() || a.sortBy.Peek() != keyByAdded {
		t.Fatal("expected neighboring card to be moving before drop", first, mid, second)
	}
	capture("slide")
	tt.MoveTo(start)
	tt.Frame()
	reverse := a.cardAnchors[2].Bounds()
	if reverse.X <= first.X || reverse.X > mid.X+1 {
		t.Fatal("interrupted move jumped", mid, reverse)
	}
	tt.Advance(240 * time.Millisecond)
	if r := a.cardAnchors[2].Bounds(); r != first {
		t.Fatal("neighbor failed to return", r)
	}
	across := ui.Point{X: fourth.X + fourth.W - 24, Y: fourth.Y + 96}
	tt.MoveTo(across)
	tt.Frame()
	tt.Advance(42 * time.Millisecond)
	mid = a.cardAnchors[4].Bounds()
	if mid.Y >= fourth.Y || mid.Y <= third.Y || mid.X <= fourth.X || mid.X >= third.X {
		t.Fatal("missing cross-row movement", mid)
	}
	capture("cross")
	tt.KeyPress(0, ui.KeyEscape)
	tt.Release(across)
	tt.Advance(240 * time.Millisecond)
	if r := a.cardAnchors[4].Bounds(); r != fourth || a.busy.Peek() {
		t.Fatal("cancel did not restore the previous row", r)
	}
	tt.SetReduceMotion(true)
	tt.Press(start, 0)
	tt.MoveTo(to)
	tt.Frame()
	if r := a.cardAnchors[2].Bounds(); r != second {
		t.Fatal("reduced motion did not shift immediately", r)
	}
	tt.Release(to)
	tt.Frame()
	if r := a.cardAnchors[2].Bounds(); r != second || !a.busy.Peek() {
		t.Fatal("preview reset while saving", r)
	}
	run()
	if r := a.cardAnchors[2].Bounds(); r != second || a.filtered()[0].ID != 3 {
		t.Fatal("drop did not match the preview", r)
	}
}

func TestCardOrderMotionEdgeScroll(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	v.cards.Set(sampleCards(120))
	tt.Frame()
	tt.SetReduceMotion(false)
	box := a.grid.LayoutBounds()
	start := a.cardAnchors[1].LayoutBounds().Center()
	first := a.cardAnchors[2].LayoutBounds()
	edge := ui.Point{X: first.X + first.W*.8, Y: box.Y + box.H - 4}
	tt.Press(start, 0)
	tt.MoveTo(edge)
	tt.Advance(950 * time.Millisecond)
	if !a.dragging.Peek() || !a.cardAnchors[2].Shown().Empty() {
		t.Fatal("edge scroll should move past the original row without ending the drag")
	}
	landing := a.cardAnchors[1].LayoutBounds()
	if landing.Empty() || !landing.Contains(ui.Point{X: edge.X, Y: edge.Y - 8}) {
		t.Fatal("preview did not follow the pointer while scrolling", edge, landing)
	}
	tt.Release(edge)
	run()
	if after := a.cardAnchors[1].LayoutBounds(); after != landing {
		t.Fatal("saved slot differs from the preview", landing, after)
	}
}

func TestDragSelectedAppsAfterScroll(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	v.window.SetTheme(v.dark)
	v.language.Set(languageEnglish)
	v.cards.Set(sampleCards(24))
	tt.SetScale(1.25)
	tt.Frame()
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Scroll(a.grid.LayoutBounds().Center(), 0, 2*(appCellHeight+appCellGap))
	tt.Frame()
	a.selected.Add(7)
	a.selected.Add(9)
	tt.Frame()
	from := a.cardAnchors[7].LayoutBounds()
	target := a.cardAnchors[11].LayoutBounds()
	if from.Empty() || target.Empty() || !a.grid.LayoutBounds().Contains(from.Center()) {
		t.Fatal("missing scrolled cells", from, target)
	}
	to := ui.Point{X: target.X + target.W - 20, Y: target.Center().Y}
	tt.Drag(from.Center(), ui.Point{X: from.X + 20, Y: from.Center().Y})
	if a.busy.Peek() {
		t.Fatal("dropping the selection back on its source must not regroup it")
	}
	tt.Press(from.Center(), 0)
	tt.MoveTo(to)
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "card-insertion-dark.png"), tt.Image())
	}
	tt.Release(to)
	run()
	cards := a.filtered()
	if cards[8].ID != 11 || cards[9].ID != 7 || cards[10].ID != 9 || !tt.HasExactText("Custom") {
		t.Fatal(cards[8].ID, cards[9].ID, cards[10].ID, a.sortBy.Peek())
	}
	if moved := a.cardAnchors[7].LayoutBounds(); moved.Empty() || moved.Y != target.Y {
		t.Fatal("grid jumped after reorder", moved, target)
	}
	if dir := os.Getenv(testStitchPreview); dir != "" {
		savePreview(t, filepath.Join(dir, "card-order-dark.png"), tt.Image())
	}
}

func TestDragAppOrderSaveFailure(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	r := a.cardAnchors[2].LayoutBounds()
	tt.Drag(a.cardAnchors[3].LayoutBounds().Center(), ui.Point{X: r.X + 20, Y: r.Center().Y})
	run()
	if a.sortBy.Peek() != keyByAdded || len(a.customOrder.Peek()) != 0 || !tt.HasText(v.tr(keyAppOrderFailed)()) {
		t.Fatal("failed save must keep the prior order and report the error", tt.Texts())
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
	if v.categories.sortBy.Peek() != keyByAdded {
		t.Fatal("moving to a category changed the sort")
	}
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

func TestCategoryMenuKeyboard(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true, ReduceMotion: true})
	tt.RightClickAt(categoryPoint(t, tt, testMotrix))
	for range 4 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if !tt.Focused(v.categories.name(0)) || !tt.HasExactText("✓") {
		t.Fatal("right arrow should open the categories on the first option")
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	if !tt.Focused(v.tr(keyMoveToCategory)()) || tt.HasExactText("✓") {
		t.Fatal("left arrow should return to the parent menu")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText(v.tr(keyMoveToCategory)()) {
		t.Fatal("escape should close the parent menu")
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
