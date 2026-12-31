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

const (
	fixtureCategorySubscriptionFilterFirstCard   = 0
	fixtureCategorySubscriptionFilterNoneActive  = 0
	fixtureCategorySubscriptionFilterOneActive   = 1
	fixtureCategorySubscriptionFilterPreviewFile = "auto-download-filter.png"
)

func categoryFixture(t testing.TB, dark bool) (*ui.Tester, *desktopShell) {
	tt, v := shellWithTheme(t, dark)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	cards := sampleCards(cardCount6)
	cards[firstIndex].CategoryID = sampleID1
	cards[secondIndex].CategoryID = sampleID2
	cards[thirdIndex].CategoryID = sampleID1
	cards[fifthIndex].CategoryID = sampleID1
	v.categories.list.Set([]store.Category{{ID: sampleID1, Name: sampleDev}, {ID: sampleID2, Name: sampleTools}})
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

func TestCategorySubscriptionFilter(t *testing.T) {
	tt, v := categoryFixture(t, false)
	cards := slices.Clone(v.cards.Peek())
	cards[fixtureCategorySubscriptionFilterFirstCard].Subscribed = true
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(subTab)())
	a := &v.categories
	if a.active.Peek() != subscribedApps || a.count(subscribedApps) != fixtureCategorySubscriptionFilterOneActive || len(a.filtered()) != fixtureCategorySubscriptionFilterOneActive || !a.filtered()[fixtureCategorySubscriptionFilterFirstCard].Subscribed {
		t.Fatal(a.active.Peek(), a.counts(), a.filtered())
	}
	if dir := os.Getenv(conditionPreviewEnv); dir != emptyString {
		savePreview(t, filepath.Join(dir, fixtureCategorySubscriptionFilterPreviewFile), tt.Image())
	}
	cards = slices.Clone(cards)
	cards[fixtureCategorySubscriptionFilterFirstCard].Subscribed = false
	v.cards.Set(cards)
	tt.Frame()
	if a.count(subscribedApps) != fixtureCategorySubscriptionFilterNoneActive || len(a.filtered()) != fixtureCategorySubscriptionFilterNoneActive {
		t.Fatal(a.counts(), a.filtered())
	}
	p := app.Defaults()
	p.RestoreWorkspace = true
	p.Workspace.Category = subscribedApps
	if w := restoreWorkspace(p, nil); w.Category != subscribedApps {
		t.Fatal(w)
	}
}

const legacyFavoritesID int64 = -3

func TestRemovedFavoritesView(t *testing.T) {
	p := app.Defaults()
	p.RestoreWorkspace = true
	p.Workspace = app.Workspace{Category: legacyFavoritesID, Order: keyByCustom, Page: pageLibrary}
	if w := restoreWorkspace(p, nil); w.Category != allCategories || w.Order != keyByCustom {
		t.Fatal(w)
	}
	tt, v := categoryFixture(t, false)
	if tt.HasExactText(wantPinned) || !v.categories.filtered()[firstIndex].Pinned {
		t.Fatal(tt.Texts())
	}
	click(t, tt, sampleDev)
	click(t, tt, v.tr(keyCategoryFilter)())
	if tt.HasExactText(wantPinned) || !tt.HasExactText(v.tr(keyAvailable)()) {
		t.Fatal(tt.Texts())
	}
}

func TestCategoryFilterAndSelection(t *testing.T) {
	tt, v := categoryFixture(t, false)
	a := &v.categories
	click(t, tt, sampleDev)
	if a.active.Peek() != wantCount1 || tt.HasExactText(testLocalSend) || !tt.HasExactText(testNeovim) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyCategoryFilter)())
	trailingCheck(t, tt, ui.RoleListItem, v.tr(keyLibraryAll)())
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	if !a.selected.PeekHas(sampleCount1) || v.inspecting.Peek().id != unsetID {
		t.Fatal(msgCardPressShouldToggleSelection, a.selected.PeekKeys(), tt.Texts())
	}
	click(t, tt, v.tr(keySelectVisible)())
	if a.selected.PeekLen() != wantCount3 {
		t.Fatal(a.selected.PeekKeys())
	}
	click(t, tt, v.tr(keySearchApps)())
	tt.Type(testMotrix)
	tt.Frame()
	if a.selected.PeekLen() != wantCount1 || !a.selected.PeekHas(sampleCount1) {
		t.Fatal(msgHiddenSelection, a.selected.PeekKeys())
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	if a.organizing.Peek() || a.selected.PeekLen() != wantCount0 {
		t.Fatal(msgOrganizeModeDidNotExit)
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
	if a.selected.PeekLen() != wantCount1 || len(a.parked) != wantCount5 {
		t.Fatal(msgExpectedAFilteredSelection)
	}
	click(t, tt, v.tr(keyClearSelection)())
	a.search.Set(emptyString)
	tt.Frame()
	if !a.organizing.Peek() || a.selected.PeekLen() != wantCount0 || len(a.parked) != emptyCount || a.pivot != wantCount0 {
		t.Fatal(msgCancelShouldClearTheBatchWithoutLeaving)
	}
	pressCard(t, tt, testLocalSend)
	click(t, tt, v.tr(keyFinishOrganizing)())
	if a.organizing.Peek() || a.selected.PeekLen() != wantCount0 || v.cards.Peek()[secondIndex].CategoryID != sampleID2 {
		t.Fatal(msgFinishChangedACategoryOrLeftA)
	}
}

func TestCategoryScreens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := categoryFixture(t, dark)
		lang := languageChinese
		if dark {
			lang = languageEnglish
			v.language.Set(lang)
			tt.Resize(testDIP820, testDIP600)
		}
		list := app.DefaultCategories(lang)
		for i := range list {
			list[i].ID = int64(i + indexStep)
		}
		v.categories.list.Set(list)
		tt.Frame()
		capture := func(name string) {
			tt.Frame()
			if dir := os.Getenv(testStitchPreview); dir != emptyString {
				savePreview(t, filepath.Join(dir, sampleCategory+name+hyphen+lang+extPng), tt.Image())
			}
		}
		capture(sampleGrid)
		click(t, tt, v.tr(keySortOrder)())
		tt.MoveTo(categoryPoint(t, tt, v.tr(keyByStars)()))
		capture(sampleSort)
		trailingCheck(t, tt, ui.RoleListItem, v.tr(keyByAdded)())
		tt.Key(noModifiers, ui.KeyEscape)
		tt.Frame()
		r, ok := tt.Find(testMotrix)
		if !ok {
			t.Fatal(tt.Texts())
		}
		tt.RightClickAt(r.Center())
		tt.Frame()
		if !tt.HasText(v.tr(keyMoveToCategory)()) {
			t.Fatal(msgMissingContextMenu, tt.Texts())
		}
		capture(sampleContext)
		tt.MoveTo(categoryPoint(t, tt, v.tr(keyMoveToCategory)()))
		tt.Advance(testMilliseconds400 * time.Millisecond)
		if !tt.HasText(v.tr(keyNewCategory)()) {
			t.Fatal(msgMissingCategorySubmenu)
		}
		tt.MoveTo(trailingCheck(t, tt, ui.RoleMenuItemRadio, list[firstIndex].Name))
		capture(sampleSubmenu)
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		if dark {
			click(t, tt, v.tr(keyCategoryNav)())
			trailingCheck(t, tt, ui.RoleButton, v.tr(keyLibraryAll)())
			tt.MoveTo(categoryPoint(t, tt, list[firstIndex].Name))
		}
		capture(filterElement)
		r, ok = tt.Find(list[firstIndex].Name)
		if !ok {
			t.Fatal(msgCategoryMissing)
		}
		tt.RightClickAt(r.Center())
		tt.Frame()
		capture(sampleMenu)
		click(t, tt, v.tr(keyDeleteCategory)())
		if !tt.HasText(fmt.Sprintf(v.tr(keyDeleteCategoryHint)(), list[firstIndex].Name, sampleCount3)) {
			t.Fatal(msgMissingConfirmation)
		}
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		if dark && !v.categories.popup.Peek() {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		click(t, tt, v.tr(keyNewCategory)())
		capture(sampleNew)
		tt.KeyPress(sampleCount0, ui.KeyEnter)
		tt.Frame()
		if !tt.HasText(v.tr(keyCategoryBlank)()) {
			t.Fatal(msgExpectedEmptyValidation)
		}
		tt.Type(strings.Repeat(text测, library.MaxCategoryNameLength+unitStep))
		tt.KeyPress(sampleCount0, ui.KeyEnter)
		tt.Frame()
		if !tt.HasText(v.tr(keyCategoryLong)()) {
			t.Fatal(msgExpectedLengthValidation, lang)
		}
		capture(sampleValidation)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(sampleReading)
		capture(sampleEditor)
		if !tt.Focused(v.tr(keyCategoryName)()) || tt.HasText(v.tr(keyCategoryLong)()) {
			t.Fatal(msgEditorLostFocusOrValidationDidNot)
		}
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		if v.categories.edit.Peek() != nil {
			t.Fatal(msgEscapeDidNotCancelEdit)
		}
		if v.categories.popup.Peek() {
			tt.KeyPress(sampleCount0, ui.KeyEscape)
			tt.Frame()
		}
		click(t, tt, v.tr(keyOrganizeApps)())
		pressCard(t, tt, testMotrix)
		capture(sampleSelect)
		click(t, tt, v.tr(keyFinishOrganizing)())
		click(t, tt, v.tr(keyAddApp)())
		capture(iconAdd)
		click(t, tt, v.tr(keyUncategorized)())
		tt.Scroll(categoryPoint(t, tt, list[firstIndex].Name), testDIP0, testDIP1080)
		tt.Advance(testMilliseconds400 * time.Millisecond)
		click(t, tt, v.tr(keyNewCategory)())
		capture(samplePicker)
		if !tt.HasText(v.tr(keyCategoryName)()) || !tt.HasText(v.tr(keyRepoInput)()) {
			t.Fatal(msgPickerShouldEditInsideTheAddForm)
		}
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		if !tt.HasText(v.tr(keyRepoInput)()) {
			t.Fatal(msgClosedTheAddForm)
		}
	}
}

func categoryDBFixture(t *testing.T) (*ui.Tester, *desktopShell, *store.Store, func()) {
	tt, v := categoryFixture(t, false)
	db, err := store.Open(filepath.Join(t.TempDir(), sampleLibraryDb))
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
			t.Fatal(msgMissingWrite)
		}
		fn := job
		job = nil
		fn()
		tt.Frame()
		tt.Advance(time.Millisecond * testMilliseconds300)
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
			t.Fatal(msgExpectedSaveAndCancelBelowTheField, input, save, cancel)
		}
	}
	click(t, tt, v.tr(keyNewCategory)())
	assertActions(keyCreateCategory)
	tt.Type(sampleReading)
	tt.Key(ui.Cmd, ui.KeyEnter)
	run()
	if v.categories.active.Peek() != wantCount3 || v.categories.edit.Peek() != nil {
		t.Fatal(msgShortcutDidNotCreateTheCategory)
	}
	v.language.Set(languageEnglish)
	tt.Frame()
	click(t, tt, sampleReading)
	tt.Key(noModifiers, ui.KeyF2)
	assertActions(keySaveCategory)
	tt.Type(sampleBooks)
	tt.Frame()
	menuPreview(t, tt, sampleCategoryRenameEn)
	tt.Key(ui.Cmd, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) != wantCount3 || list[thirdIndex].Name != sampleBooks {
		t.Fatal(msgShortcutDidNotRenameTheCategory, list, err)
	}
}

func TestCategoryEditorInDetails(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := categoryFixture(t, lang == languageEnglish)
		v.language.Set(lang)
		tt.Resize(testDIP820, testDIP600)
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
		positions := func() [categoryActionCount]ui.Rect {
			return [categoryActionCount]ui.Rect{box(keyPinApp), box(keyStopTracking), box(keyRemoveApp)}
		}
		before := positions()
		checkStable := func() {
			t.Helper()
			if tt.HasExactText(v.tr(keyAppCategory)()) {
				t.Fatal(msgUnexpectedCategoryLabelInAppDetails, lang)
			}
			if got := positions(); got != before {
				t.Fatal(msgEditingACategoryMovedTheFooter, lang, before, got)
			}
		}
		checkStable()
		picker, ok := tt.Find(sampleDev)
		if !ok || picker.X < before[secondIndex].X+before[secondIndex].W || picker.X+picker.W > before[thirdIndex].X || picker.Center().Y != before[thirdIndex].Center().Y {
			t.Fatal(msgExpectedCategoryPickerBeforeRemove, lang, before, picker)
		}
		menuPreview(t, tt, sampleDetailsBefore+lang)
		click(t, tt, sampleDev)
		click(t, tt, v.tr(keyNewCategory)())
		checkStable()
		field, save, cancel, remove := box(keyCategoryName), box(keyCreateCategory), box(keyCancel), box(keyRemoveApp)
		if before[secondIndex].X+before[secondIndex].W > field.X || field.X+field.W > remove.X || field.Center().Y != remove.Center().Y ||
			save.Y+save.H > field.Y || cancel.Y+cancel.H > field.Y {
			t.Fatal(msgExpectedTheCategoryFieldBeforeRemoveWith, lang, before, field, save, cancel)
		}
		click(t, tt, v.tr(keyCreateCategory)())
		checkStable()
		if !tt.HasText(v.tr(keyCategoryBlank)()) {
			t.Fatal(msgMissingCategoryValidation)
		}
		tt.Type(sampleReading)
		tt.Frame()
		checkStable()
		menuPreview(t, tt, sampleDetailsEdit+lang)
		click(t, tt, v.tr(keyCancel)())
		checkStable()
		if tt.HasText(v.tr(keyCategoryName)()) || tt.HasText(v.tr(keyCreateCategory)()) {
			t.Fatal(msgCancelShouldReturnToAppDetails)
		}
	}
}

func TestCategoryInlineCreation(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, v.tr(keyAddApp)())
	tt.Type(sampleOrgProject)
	click(t, tt, v.tr(keyUncategorized)())
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(sampleWork)
	click(t, tt, v.tr(keyCategoryAppearance)())
	click(t, tt, v.tr(keyCatTerminal)())
	click(t, tt, v.tr(keyCategoryTeal)())
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	tt.ClickAt(categoryPoint(t, tt, v.tr(keyAddRepo)()))
	tt.Frame()
	if !tt.HasText(v.tr(keyCreateCategory)()) {
		t.Fatal(msgSubmittedRepositoryWhileCategoryDraftWasOpen)
	}
	click(t, tt, v.tr(keyCreateCategory)())
	run()
	if c := v.categories.list.Peek()[thirdIndex]; c.Icon != iconTerminal || c.Color != colorTeal {
		t.Fatal(c)
	}
	click(t, tt, v.tr(keyRepoInput)())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if !tt.HasExactText(sampleWork) || tt.Clipboard() != sampleOrgProject {
		t.Fatal(tt.Clipboard(), tt.HasExactText(sampleWork))
	}
	click(t, tt, v.tr(keyCancel)())
	v.inspecting.Set(appInspection{id: sampleID1})
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCategoryDetailsPng), tt.Image())
	}
	click(t, tt, sampleDev)
	click(t, tt, sampleWork)
	run()
	entries, err := db.Library(t.Context())
	if err != nil || entries[firstIndex].CategoryID != sampleID3 {
		t.Fatal(err, entries)
	}
	click(t, tt, sampleWork)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(sampleReading)
	tt.Frame()
	menuPreview(t, tt, sampleDetailsEditWide)
	click(t, tt, v.tr(keyCreateCategory)())
	run() // Create the category, then assign the app to it.
	run()
	entries, err = db.Library(t.Context())
	if err != nil || entries[firstIndex].CategoryID != sampleID4 || !tt.HasExactText(sampleReading) || tt.HasText(v.tr(keyCreateCategory)()) {
		t.Fatal(msgNewCategoryWasNotAppliedInDetails, err, entries)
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
	end := grip(sampleTools)
	end.Y += testDIP12
	tt.Drag(grip(sampleDev), end)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[firstIndex].Name != sampleTools {
		t.Fatal(list, err)
	}
	menu(sampleTools)
	click(t, tt, v.tr(keyRenameCategory)())
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != sampleTools {
		t.Fatal(msgMissingRenameSelection, tt.Clipboard())
	}
	tt.Type(sampleTools2)
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	run()
	if !tt.HasExactText(sampleTools2) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(sampleDevCategories)
	click(t, tt, v.tr(keyCreateCategory)())
	run()
	shortcut := strings.Replace(ui.ShortcutText(ui.Cmd, ui.KeyEnter), addSymbol+ui.ShortcutText(noModifiers, ui.KeyEnter), enterSymbol, primaryAction)
	if !tt.HasText(v.tr(keyCategoryExists)()) || !tt.HasText(fmt.Sprintf(v.tr(keyCategoryEditKeys)(), shortcut)) {
		t.Fatal(tt.Texts())
	}
	if !tt.Focused(v.tr(keyCategoryName)()) {
		t.Fatal(msgDuplicateNameShouldReturnFocusToThe)
	}
	click(t, tt, v.tr(keyCategoryName)())
	tt.Type(sampleS)
	tt.Frame()
	if tt.HasText(v.tr(keyCategoryExists)()) {
		t.Fatal(msgDuplicateErrorRemainedAfterEditing)
	}
	click(t, tt, v.tr(keyCancel)())
	menu(sampleTools2)
	click(t, tt, v.tr(keyDeleteCategory)())
	click(t, tt, v.tr(keyDeleteCategory)())
	run()
	entries, err := db.Library(t.Context())
	if err != nil || len(a.list.Peek()) != singleItem || entries[secondIndex].CategoryID != unsetID {
		t.Fatal(err, entries)
	}
	click(t, tt, v.tr(keyUndoMove)())
	run()
	entries, err = db.Library(t.Context())
	if err != nil || len(a.list.Peek()) != wantCount2 || a.list.Peek()[firstIndex].Name != sampleTools2 || entries[secondIndex].CategoryID != a.list.Peek()[firstIndex].ID || v.cards.Peek()[secondIndex].CategoryID != entries[secondIndex].CategoryID {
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
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCategoryUndoPng), tt.Image())
	}
	entries, err := db.Library(ctx)
	if err != nil || entries[firstIndex].CategoryID != unsetID || entries[secondIndex].CategoryID != unsetID || !v.categories.organizing.Peek() || v.categories.flight.Peek() != nil {
		t.Fatal(err, entries)
	}
	click(t, tt, v.tr(keyUndoMove)())
	run()
	entries, err = db.Library(ctx)
	if err != nil || entries[firstIndex].CategoryID != sampleID1 || entries[secondIndex].CategoryID != sampleID2 {
		t.Fatal(err, entries)
	}
}

func TestCategoryFlightAfterCommit(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	a := &v.categories
	tt.SetReduceMotion(false)
	click(t, tt, sampleDev)
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	pressCard(t, tt, testNeovim)
	first, _ := tt.Find(testMotrix)
	click(t, tt, v.tr(keyMoveToCategory)())
	click(t, tt, sampleTools)
	if a.flight.Peek() != nil || a.selected.PeekLen() != wantCount2 {
		t.Fatal(msgAPendingWriteMustLeaveTheSelection)
	}
	run()
	f := a.flight.Peek()
	if f == nil || len(f.cards) != wantCount2 || f.to != wantCount2 || f.cards[fourthIndex].delay <= f.cards[secondIndex].delay {
		t.Fatal(msgMissingStaggeredFlight, f)
	}
	if !tt.HasText(fmt.Sprintf(v.tr(keyCategoryBatchMoved)(), sampleCount2, sampleTools)) {
		t.Fatal(msgMissingCommittedBatchCount)
	}
	if !a.categoryAnchors[thirdIndex].Bounds().Contains(f.frame.Peek().target) || len(a.filtered()) != singleItem {
		t.Fatal(msgWrongDestinationOrStaleSourceCategory)
	}
	// The source rows have left the grid. Only their non-interactive copies
	// can still render here, and they should be smaller and moving left.
	moving, ok := tt.Find(testMotrix)
	if !ok || moving.W >= first.W || moving.Center().X >= first.Center().X {
		t.Fatal(msgExpectedAShrinkingMovingCard, first, moving)
	}
	for _, n := range tt.AccessAll() {
		if n.Name == testMotrix || n.Name == testOwner0Motrix {
			t.Fatal(msgAnimationExposedADuplicateInteractiveCard)
		}
	}
	click(t, tt, v.tr(keyUndoMove)())
	run()
	entries, err := db.Library(t.Context())
	if err != nil || a.flight.Peek() != nil || len(a.filtered()) != wantCount3 || entries[firstIndex].CategoryID != sampleID1 || entries[thirdIndex].CategoryID != sampleID1 {
		t.Fatal(msgUndoDuringFlight, err, entries)
	}
}

func TestCategoryFlightDestinations(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		tt, v, _, run := categoryDBFixture(t)
		a := &v.categories
		tt.SetReduceMotion(false)
		if narrow {
			tt.Resize(testDIP820, testDIP640)
		} else {
			list := a.list.Peek()
			for i := range testDIP36 {
				list = append([]store.Category{{ID: int64(i + sampleCount3), Name: fmt.Sprint(i)}}, list...)
			}
			a.list.Set(list)
		}
		tt.Frame()
		click(t, tt, v.tr(keyOrganizeApps)())
		pressCard(t, tt, testMotrix)
		pressCard(t, tt, testLocalSend)
		a.move(a.dragCards(v.cards.Peek()[firstIndex]).cards, sampleCount2, true)
		run()
		f := a.flight.Peek()
		target := a.categoryAnchors[thirdIndex]
		if narrow {
			target = a.compactTrigger
		}
		if f == nil || len(f.cards) != singleItem || f.cards[secondIndex].card.ID != sampleID1 || target.Shown().Empty() || !target.Bounds().Contains(f.frame.Peek().target) {
			t.Fatal(msgMissingDestinationOrAnimatedAnUnchangedEntry, narrow, target.Bounds(), f)
		}
		tt.Advance(time.Second)
		if a.flight.Peek() != nil || a.selected.PeekLen() != wantCount0 || !tt.HasExactText(testMotrix) || !tt.HasText(v.tr(keyUndoMove)()) {
			t.Fatal(msgAnimationDidNotSettleBackIntoThe)
		}
	}
}

func TestFailedCategoryMoveKeepsSelection(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	tt.SetReduceMotion(false)
	click(t, tt, v.tr(keyOrganizeApps)())
	pressCard(t, tt, testMotrix)
	// Simulate an independently changed source. The store rejects the batch.
	if err := db.MoveApps(t.Context(), []store.CategoryMove{{EntryID: sampleID1, From: sampleCount1, To: sampleCount0}}); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyMoveToCategory)())
	click(t, tt, sampleTools)
	run()
	if v.categories.flight.Peek() != nil || !v.categories.selected.PeekHas(sampleCount1) || !tt.HasText(v.tr(keyCategoryFailed)()) {
		t.Fatal(msgFailedWriteShouldLeaveTheCardSelected)
	}
}

func TestCategoryFlightInterruption(t *testing.T) {
	for _, action := range []string{sampleResize, testPage, sampleReduceMotion, sampleFinish} {
		t.Run(action, func(t *testing.T) {
			tt, v, db, run := categoryDBFixture(t)
			tt.SetReduceMotion(false)
			click(t, tt, v.tr(keyOrganizeApps)())
			pressCard(t, tt, testMotrix)
			click(t, tt, v.tr(keyMoveToCategory)())
			click(t, tt, sampleTools)
			run()
			if v.categories.flight.Peek() == nil {
				t.Fatal(msgNoFlightToInterrupt)
			}
			switch action {
			case sampleResize:
				tt.Resize(testDIP820, testDIP640)
			case testPage:
				v.page.Set(pageSettings)
			case sampleReduceMotion:
				tt.SetReduceMotion(true)
			case sampleFinish:
				click(t, tt, v.tr(keyFinishOrganizing)())
			}
			tt.Frame()
			entries, err := db.Library(t.Context())
			if err != nil || v.categories.flight.Peek() != nil || entries[firstIndex].CategoryID != sampleID2 {
				t.Fatal(msgInterruptionShouldStopOnlyTheAnimation, err, entries)
			}
		})
	}
}

func categoryPoint(t testing.TB, tt *ui.Tester, name string) ui.Point {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatal(name, tt.Texts())
	}
	return r.Center()
}

func TestCardCategoryInCompactGrid(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.Resize(testDIP940, testDIP890)
	tt.Frame()
	a := &v.categories
	// With the rail collapsed these labels must come from the cards.
	if !a.narrow() || !tt.HasExactText(sampleDev) || !tt.HasExactText(v.tr(keyUncategorized)()) {
		t.Fatal(tt.Texts())
	}
	long := text开发工具与实用程序测试分类
	a.list.Set([]store.Category{{ID: sampleID1, Name: long, Icon: iconCodeSSlash, Color: colorBlue}, {ID: sampleID2, Name: sampleTools}})
	tt.Frame()
	label, ok := tt.Find(long)
	if !ok || label.W == testDIP0 || label.W > testDIP88 || tt.HasExactText(sampleDev) {
		t.Fatal(label, tt.Texts())
	}
	a.choose(sampleCount1)
	tt.Frame()
	if strings.Count(strings.Join(tt.Texts(), lineBreak), long) < wantCount2 {
		t.Fatal(msgCategoryMissingFromItsOwnCards, tt.Texts())
	}
}

func TestCardSpacingAfterThreeLines(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.Resize(testDIP1206, testDIP840)
	tt.SetScale(testRatio1p5)
	cards := sampleCards(cardCount3)
	c := &cards[secondIndex]
	c.Pinned = false
	c.Repo = sampleCheng5Linker
	c.Metadata.Description = sampleCardSpacingAfterThreeLinesAnAgentFriendly
	c.Metadata.Stars = new(int64(testDIP139))
	c.CategoryID = sampleID1
	c.Checked = time.Now()
	v.categories.list.Set([]store.Category{{ID: sampleID1, Name: text效率工具}})
	v.cards.Set(cards)
	tt.Frame()
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCardSpacingPng), tt.Image())
	}
	desc, found := tt.Find(c.Metadata.Description)
	meta, ok := tt.Find(text139)
	if !found || !ok || meta.Y-desc.Y-desc.H < testDIP12 {
		t.Fatalf(msgThreeLineDescriptionVMetadataV, desc, meta)
	}
}

const screenshotCategory = "截图与录屏"

func TestCardCategoryUsesRemainingWidth(t *testing.T) {
	tt, v := categoryFixture(t, false)
	card := v.cards.Peek()[firstIndex]
	card.Metadata.Language = sampleTypeScript
	card.Checked = time.Time{}
	card.Candidate = emptyString
	card.Latest.PublishedAt = time.Time{}
	v.categories.list.Set([]store.Category{{ID: card.CategoryID, Name: screenshotCategory}})
	v.cards.Set([]library.Card{card})
	tt.Resize(testDIP940, testDIP850)
	tt.Frame()
	tt.Frame()
	menuPreview(t, tt, t.Name())
	label, ok := tt.Find(screenshotCategory)
	lang, found := tt.Find(sampleTypeScript)
	// A full five-character label can be a fraction of a DIP narrower on macOS.
	if !ok || !found || label.W+testDIP0p5 < testDIP60 || label.X < lang.X+lang.W {
		t.Fatal(label, lang)
	}
	before := strings.Count(strings.Join(tt.Texts(), lineBreak), screenshotCategory)
	tt.MoveTo(label.Center())
	tt.Advance(time.Second)
	if after := strings.Count(strings.Join(tt.Texts(), lineBreak), screenshotCategory); after > before {
		t.Fatal(screenshotCategory, label)
	}
}

func TestCardCategorySharesMetadataRow(t *testing.T) {
	tt, v := categoryFixture(t, false)
	card := v.cards.Peek()[firstIndex]
	card.Metadata.Language = sampleRust
	v.cards.Set([]library.Card{card})
	for _, width := range []int{testDIP940, testDIP860} {
		tt.Resize(float32(width), testDIP850)
		tt.Frame()
		tt.Frame()
		category, ok := tt.Find(sampleDev)
		lang, found := tt.Find(sampleRust)
		if !ok || !found || category.X < lang.X+lang.W || category.Center().Y < lang.Y || category.Center().Y > lang.Y+lang.H {
			t.Fatalf(msgWidthDCategoryVShouldFollowLanguage, width, category, lang)
		}
	}
}

func TestCardDragBoundsAcrossWindow(t *testing.T) {
	client := mygo.Rectangle{X: -testDIP1400, Y: testDIP83, Width: testDIP1180, Height: testDIP800}
	panel := ui.Rect{X: testDIP240, Y: testDIP200, W: testDIP300, H: testDIP274}
	press := mygo.Point{X: -testDIP1023, Y: testDIP351}
	for _, pt := range []mygo.Point{{X: -testDIP1430, Y: testDIP452}, {X: testDIP125, Y: testDIP57}, press} {
		box := cardDragBounds(client, panel, testDIP1p25, press, pt)
		if box.X+testDIP77 != pt.X || box.Y+testDIP18 != pt.Y || box.Width != testDIP375 || box.Height != testDIP343 {
			t.Fatalf(msgLostGrabAtVV, pt, box)
		}
	}
}

func TestCardDragOutsideAndBack(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	from, to := categoryPoint(t, tt, testMotrix), categoryPoint(t, tt, sampleTools)
	outside := ui.Point{X: -testDIP40, Y: to.Y}
	for _, back := range []bool{false, true} {
		tt.Press(from, primaryPointerButton)
		tt.MoveTo(to)
		tt.MoveTo(outside)
		if !v.categories.dragging.Peek() {
			t.Fatal(msgDragStoppedAtWindowEdge)
		}
		if !back {
			tt.Release(outside)
			if v.categories.dragging.Peek() || v.categories.busy.Peek() || v.categories.count(sampleCount2) != wantCount1 {
				t.Fatal(msgReleaseOutsideShouldCancelTheDrag)
			}
			continue
		}
		tt.MoveTo(to)
		tt.Release(to)
		run()
		if v.categories.dragging.Peek() || v.categories.count(sampleCount2) != wantCount2 {
			t.Fatal(msgDropAfterReEntryFailed)
		}
	}
}

func TestDragCardTransparentCorners(t *testing.T) {
	for _, dark := range []bool{false, true} {
		_, v := categoryFixture(t, dark)
		m := movingCard{card: v.cards.Peek()[firstIndex]}
		preview := ui.NewTester(func() { v.drawDragCard(m, true, sampleCount1) }, testDIP340, testDIP274)
		t.Cleanup(preview.Close)
		for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, sampleCount2} {
			preview.SetScale(scale)
			img := preview.Image()
			w, h := img.Bounds().Dx(), img.Bounds().Dy()
			inset := int(sampleCount2 * scale)
			for _, x := range []int{inset, w - unitStep - inset} {
				for _, y := range []int{inset, h - unitStep - inset} {
					if c := img.RGBAAt(x, y); c.A != wantCount0 {
						t.Errorf(msgDarkTScaleGDragCornerD, dark, scale, x, y, c)
					}
				}
			}
			if img.RGBAAt(w/sampleCount2, int(sampleCount8*scale)).A != wantCount255 {
				t.Errorf(msgDarkTScaleGMissingDragCard, dark, scale)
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
			from.X += card.W / testDIP4
		}
		to := categoryPoint(t, tt, sampleTools)
		tt.MoveTo(from)
		tt.Press(from, primaryPointerButton)
		tt.MoveTo(ui.Point{X: from.X - testDIP20, Y: from.Y})
		tt.Frame()
		assertTextContrast(t, tt, name, card)
		// The preview should stay tinted over other cards in the grid.
		gridPoint := ui.Point{X: from.X - card.W + testDIP20, Y: to.Y}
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
			matches, samples := sampleCount0, sampleCount0
			left := gridPoint.X - (from.X - card.X)
			for y := int(to.Y - card.H/testDIP3); y < int(to.Y-card.H/testDIP12); y++ {
				for x := int(left + card.W/sampleCount4); x < int(left+card.W*sampleCount2/sampleCount3); x++ {
					c := img.RGBAAt(x, y)
					if absDiff(c.R, fill.R) < wantCount16 && absDiff(c.G, fill.G) < wantCount16 && absDiff(c.B, fill.B) < wantCount16 {
						matches++
					}
					samples++
				}
			}
			if matches*sampleCount2 <= samples {
				t.Errorf(msgDarkTDragBackgroundVisibleInD, dark, matches, samples)
			}
		}
		checkGridPreview()
		// Move horizontally within one target. Its highlight doesn't change,
		// so the moving pixels below the list must belong to the preview.
		tt.MoveTo(ui.Point{X: to.X + testDIP60, Y: to.Y})
		tt.Frame()
		before := tt.Image()
		tt.MoveTo(to)
		tt.Frame()
		after := tt.Image()
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			savePreview(t, filepath.Join(dir, fmt.Sprintf(fileDragDarkTPng, dark)), after)
		}
		moved := sampleCount0
		for y := int(to.Y + testDIP32); y < int(to.Y+card.H/testDIP2); y++ {
			for x := int(to.X) - testDIP80; x < int(to.X)+testDIP80; x++ {
				if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
					moved++
				}
			}
		}
		if moved < wantCount300 {
			t.Errorf(msgDarkTPreviewStoppedAtTheSidebar, dark, moved)
		}
		checkGridPreview()
		tt.MoveTo(to)
		tt.KeyPress(sampleCount0, ui.KeyEscape)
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
			t.Fatalf(msgCardDNotMounted, id)
		}
		x := r.X + testDIP32
		if right {
			x = r.X + r.W - testDIP32
		}
		return ui.Point{X: x, Y: r.Y + testDIP94}
	}
	check := func(order string, want ...int64) {
		t.Helper()
		var got []int64
		for _, c := range a.filtered() {
			got = append(got, c.ID)
		}
		if !tt.HasExactText(v.tr(order)()) || !slices.Equal(got, want) {
			t.Fatalf(msgOrderQVWantQV, a.sortBy.Peek(), got, order, want)
		}
	}
	check(keyByAdded, sampleCount2, sampleCount1, sampleCount3, sampleCount4, sampleCount5, sampleCount6)
	tt.Drag(point(sampleCount1, false), point(sampleCount1, true))
	tt.Press(point(sampleCount1, false), primaryPointerButton)
	tt.MoveTo(point(testDIP3, true))
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Release(point(testDIP3, true))
	tt.Frame()
	if a.busy.Peek() {
		t.Fatal(msgNoOpOrCanceledDragRequestedA)
	}
	check(keyByAdded, sampleCount2, sampleCount1, sampleCount3, sampleCount4, sampleCount5, sampleCount6)
	tt.Press(point(testDIP3, false), primaryPointerButton)
	to := point(testDIP2, false)
	tt.MoveTo(to)
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCardInsertionPng), tt.Image())
	}
	tt.Release(to)
	tt.Frame()
	check(keyByAdded, sampleCount2, sampleCount1, sampleCount3, sampleCount4, sampleCount5, sampleCount6)
	run()
	check(keyByCustom, sampleCount3, sampleCount2, sampleCount1, sampleCount4, sampleCount5, sampleCount6)
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCardOrderPng), tt.Image())
	}
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testLocalSend))
	if tt.HasExactText(v.tr(keyUnpinApp)()) || tt.HasExactText(v.tr(keyPinApp)()) || !tt.HasExactText(v.tr(keyStopTracking)()) {
		t.Fatal(msgCustomOrderMenuShouldNotPromisePinning)
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyByCustom)())
	tt.Key(noModifiers, ui.KeyHome)
	tt.Frame()
	trailingCheck(t, tt, ui.RoleListItem, v.tr(keyByCustom)())
	click(t, tt, v.tr(keyByAdded)())
	check(keyByAdded, sampleCount2, sampleCount1, sampleCount3, sampleCount4, sampleCount5, sampleCount6)
	click(t, tt, v.tr(keyByAdded)())
	trailingCheck(t, tt, ui.RoleListItem, v.tr(keyByAdded)())
	click(t, tt, v.tr(keyByCustom)())
	check(keyByCustom, sampleCount3, sampleCount2, sampleCount1, sampleCount4, sampleCount5, sampleCount6)

	a.choose(sampleCount1)
	tt.Resize(testDIP940, testDIP890)
	tt.Frame()
	check(keyByCustom, sampleCount3, sampleCount1, sampleCount5)
	tt.Drag(point(testDIP3, false), point(testDIP5, true))
	run()
	check(keyByCustom, sampleCount1, sampleCount5, sampleCount3)
	a.choose(allCategories)
	tt.Frame()
	check(keyByCustom, sampleCount1, sampleCount2, sampleCount5, sampleCount4, sampleCount3, sampleCount6)
	ids, err := library.New(db, nil, nil).AppOrder(t.Context())
	if err != nil || !slices.Equal(ids, []int64{sampleCount1, sampleCount2, sampleCount5, sampleCount4, sampleCount3, sampleCount6}) {
		t.Fatal(ids, err)
	}
	added := sampleCards(cardCount7)[seventhIndex]
	added.AddedAt = v.cards.Peek()[firstIndex].AddedAt.Add(time.Minute)
	v.cards.Set(append(slices.Clone(v.cards.Peek()), added))
	tt.Frame()
	check(keyByCustom, sampleCount7, sampleCount1, sampleCount2, sampleCount5, sampleCount4, sampleCount3, sampleCount6)
}

func TestCardOrderMotion(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	tt.SetReduceMotion(false)
	tt.Frame()
	capture := func(name string) {
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			savePreview(t, filepath.Join(dir, sampleMotion+name+extPng), tt.Image())
		}
	}
	first := a.cardAnchors[thirdIndex].LayoutBounds()
	second := a.cardAnchors[secondIndex].LayoutBounds()
	third := a.cardAnchors[fourthIndex].LayoutBounds()
	fourth := a.cardAnchors[fifthIndex].LayoutBounds()
	start := ui.Point{X: third.X + testDIP34, Y: third.Y + testDIP84}
	to := ui.Point{X: first.X + testDIP34, Y: first.Y + testDIP84}
	tt.Press(start, primaryPointerButton)
	tt.MoveTo(to)
	tt.Frame()
	tt.Advance(testMilliseconds48 * time.Millisecond)
	mid := a.cardAnchors[thirdIndex].Bounds()
	if mid.X <= first.X || mid.X >= second.X || a.busy.Peek() || a.sortBy.Peek() != keyByAdded {
		t.Fatal(msgExpectedNeighboringCardToBeMovingBefore, first, mid, second)
	}
	capture(sampleSlide)
	tt.MoveTo(start)
	tt.Frame()
	reverse := a.cardAnchors[thirdIndex].Bounds()
	if reverse.X <= first.X || reverse.X > mid.X+unitStep {
		t.Fatal(msgInterruptedMoveJumped, mid, reverse)
	}
	tt.Advance(testMilliseconds240 * time.Millisecond)
	if r := a.cardAnchors[thirdIndex].Bounds(); r != first {
		t.Fatal(msgNeighborFailedToReturn, r)
	}
	across := ui.Point{X: fourth.X + fourth.W - testDIP24, Y: fourth.Y + testDIP96}
	tt.MoveTo(across)
	tt.Frame()
	tt.Advance(testMilliseconds42 * time.Millisecond)
	mid = a.cardAnchors[fifthIndex].Bounds()
	if mid.Y >= fourth.Y || mid.Y <= third.Y || mid.X <= fourth.X || mid.X >= third.X {
		t.Fatal(msgMissingCrossRowMovement, mid)
	}
	capture(sampleCross)
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Release(across)
	tt.Advance(testMilliseconds240 * time.Millisecond)
	if r := a.cardAnchors[fifthIndex].Bounds(); r != fourth || a.busy.Peek() {
		t.Fatal(msgCancelDidNotRestoreThePreviousRow, r)
	}
	tt.SetReduceMotion(true)
	tt.Press(start, primaryPointerButton)
	tt.MoveTo(to)
	tt.Frame()
	if r := a.cardAnchors[thirdIndex].Bounds(); r != second {
		t.Fatal(msgReducedMotionDidNotShiftImmediately, r)
	}
	tt.Release(to)
	tt.Frame()
	if r := a.cardAnchors[thirdIndex].Bounds(); r != second || !a.busy.Peek() {
		t.Fatal(msgPreviewResetWhileSaving, r)
	}
	run()
	if r := a.cardAnchors[thirdIndex].Bounds(); r != second || a.filtered()[firstIndex].ID != sampleID3 {
		t.Fatal(msgDropDidNotMatchThePreview, r)
	}
}

func TestCardOrderMotionEdgeScroll(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	v.cards.Set(sampleCards(cardCount120))
	tt.Frame()
	tt.SetReduceMotion(false)
	box := a.grid.LayoutBounds()
	start := a.cardAnchors[secondIndex].LayoutBounds().Center()
	first := a.cardAnchors[thirdIndex].LayoutBounds()
	edge := ui.Point{X: first.X + first.W*testDIPp8, Y: box.Y + box.H - testDIP4}
	tt.Press(start, primaryPointerButton)
	tt.MoveTo(edge)
	tt.Advance(testMilliseconds950 * time.Millisecond)
	if !a.dragging.Peek() || !a.cardAnchors[thirdIndex].Shown().Empty() {
		t.Fatal(msgEdgeScrollShouldMovePastTheOriginal)
	}
	landing := a.cardAnchors[secondIndex].LayoutBounds()
	if landing.Empty() || !landing.Contains(ui.Point{X: edge.X, Y: edge.Y - testDIP8}) {
		t.Fatal(msgPreviewDidNotFollowThePointerWhile, edge, landing)
	}
	tt.Release(edge)
	run()
	if after := a.cardAnchors[secondIndex].LayoutBounds(); after != landing {
		t.Fatal(msgSavedSlotDiffersFromThePreview, landing, after)
	}
}

func TestDragSelectedAppsAfterScroll(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	v.window.SetTheme(v.dark)
	v.language.Set(languageEnglish)
	v.cards.Set(sampleCards(cardCount24))
	tt.SetScale(testRatio1p25)
	tt.Frame()
	click(t, tt, v.tr(keyOrganizeApps)())
	tt.Scroll(a.grid.LayoutBounds().Center(), testDIP0, testDIP2*(appCellHeight+appCellGap))
	tt.Frame()
	a.selected.Add(sampleCount7)
	a.selected.Add(sampleCount9)
	tt.Frame()
	from := a.cardAnchors[eighthIndex].LayoutBounds()
	target := a.cardAnchors[testDIP11].LayoutBounds()
	if from.Empty() || target.Empty() || !a.grid.LayoutBounds().Contains(from.Center()) {
		t.Fatal(msgMissingScrolledCells, from, target)
	}
	to := ui.Point{X: target.X + target.W - testDIP20, Y: target.Center().Y}
	tt.Drag(from.Center(), ui.Point{X: from.X + testDIP20, Y: from.Center().Y})
	if a.busy.Peek() {
		t.Fatal(msgDroppingTheSelectionBackOnItsSource)
	}
	tt.Press(from.Center(), primaryPointerButton)
	tt.MoveTo(to)
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCardInsertionDarkPng), tt.Image())
	}
	tt.Release(to)
	run()
	cards := a.filtered()
	if cards[ninthIndex].ID != sampleID11 || cards[tenthIndex].ID != sampleID7 || cards[sampleCount10].ID != sampleID9 || !tt.HasExactText(sampleCustom) {
		t.Fatal(cards[ninthIndex].ID, cards[tenthIndex].ID, cards[sampleCount10].ID, a.sortBy.Peek())
	}
	if moved := a.cardAnchors[eighthIndex].LayoutBounds(); moved.Empty() || moved.Y != target.Y {
		t.Fatal(msgGridJumpedAfterReorder, moved, target)
	}
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCardOrderDarkPng), tt.Image())
	}
}

func TestDragAppOrderSaveFailure(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	r := a.cardAnchors[thirdIndex].LayoutBounds()
	tt.Drag(a.cardAnchors[fourthIndex].LayoutBounds().Center(), ui.Point{X: r.X + testDIP20, Y: r.Center().Y})
	run()
	if a.sortBy.Peek() != keyByAdded || len(a.customOrder.Peek()) != emptyCount || !tt.HasText(v.tr(keyAppOrderFailed)()) {
		t.Fatal(msgFailedSaveMustKeepThePriorOrder, tt.Texts())
	}
}

func TestCategoryDragApp(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	to := categoryPoint(t, tt, sampleTools)
	tt.Press(categoryPoint(t, tt, testMotrix), primaryPointerButton)
	tt.MoveTo(to)
	tt.Frame()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCategoryDragPng), tt.Image())
	}
	tt.Release(to)
	tt.Frame()
	run()
	check := func(id int64, count int) {
		t.Helper()
		entries, err := db.Library(t.Context())
		if err != nil || entries[firstIndex].CategoryID != id || v.cards.Peek()[firstIndex].CategoryID != id || v.categories.count(sampleCount2) != count {
			t.Fatal(err, entries[firstIndex].CategoryID, v.cards.Peek()[firstIndex].CategoryID, v.categories.count(sampleCount2))
		}
	}
	check(sampleCount2, sampleCount2)
	if v.categories.sortBy.Peek() != keyByAdded {
		t.Fatal(msgMovingToACategoryChangedTheSort)
	}
	click(t, tt, v.tr(keyUndoMove)())
	run()
	check(sampleCount1, sampleCount1)
	tt.Drag(categoryPoint(t, tt, testMotrix), categoryPoint(t, tt, v.tr(keyUncategorized)()))
	run()
	check(sampleCount0, sampleCount1)
}

func TestCategoryAppearanceAndOrder(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	menu := func() {
		tt.MoveTo(categoryPoint(t, tt, sampleDev))
		tt.Frame()
		click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), sampleDev))
	}
	menu()
	before, ok := tt.Find(v.tr(keyCategoryAppearance)())
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(before.Center())
	tt.Frame()
	if after, _ := tt.Find(v.tr(keyCategoryAppearance)()); after != before {
		t.Fatal(msgMenuShifted, before, after)
	}
	click(t, tt, v.tr(keyCategoryAppearance)())
	click(t, tt, v.tr(keyCatTerminal)())
	run()
	click(t, tt, v.tr(keyCategoryTeal)())
	run()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCategoryAppearancePng), tt.Image())
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	menu()
	click(t, tt, v.tr(keyCategoryDown)())
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[secondIndex].Icon != iconTerminal || list[secondIndex].Color != colorTeal || list[secondIndex].Name != sampleDev || list[secondIndex] != v.categories.list.Peek()[secondIndex] {
		t.Fatal(list, err)
	}
	menu()
	click(t, tt, v.tr(keyCategoryUp)())
	run()
	if v.categories.list.Peek()[firstIndex].ID != sampleID1 {
		t.Fatal(msgOrderNotRestored)
	}
}

func TestCategoryRailLabels(t *testing.T) {
	const (
		transfer = "文件传输与同步"
		extended = "跨平台文件管理器"
	)
	tt, v := categoryFixture(t, false)
	tt.SetScale(testRatio1p5)
	tt.Resize(testDIP1000+dip32, testDIP840)
	v.categories.list.Set([]store.Category{{ID: sampleID1, Name: transfer}, {ID: sampleID2, Name: extended}})
	v.market.update(classPreview(t, true))
	for _, page := range []string{pageLibrary, pageMarket} {
		v.page.Set(page)
		tt.Frame()
		tt.Frame()
		names := []string{transfer}
		if page == pageLibrary {
			names = append(names, extended)
		}
		for _, name := range names {
			// TooltipTruncated adds a second copy of the label only when it is clipped.
			before := strings.Count(strings.Join(tt.Texts(), lineBreak), name)
			tt.MoveTo(categoryPoint(t, tt, name))
			tt.Advance(time.Second)
			if after := strings.Count(strings.Join(tt.Texts(), lineBreak), name); after > before {
				t.Error(page, name, before, after)
			}
		}
		menuPreview(t, tt, t.Name()+hyphen+page)
	}
}

func TestCategoryLongNameAndResize(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	name := strings.Repeat(text测, library.MaxCategoryNameLength)
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(name)
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	run()
	if v.categories.active.Peek() != wantCount3 || !tt.HasText(v.tr(keyCategoryEmpty)()) {
		t.Fatal(tt.Texts())
	}
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	click(t, tt, v.tr(keyAddApp)())
	if !tt.HasExactText(name) {
		t.Fatal(msgShouldDefaultToActiveCategory, tt.Texts())
	}
	click(t, tt, name)
	if !tt.HasText(v.tr(keyNewCategory)()) {
		t.Fatal(msgExpectedAddPicker, tt.Texts())
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, v.tr(keyCancel)())
	click(t, tt, v.tr(keyCategoryNav)())
	click(t, tt, sampleTools)
	tt.Resize(testDIP1400, testDIP850)
	tt.Frame()
	if v.categories.active.Peek() != wantCount2 || v.categories.popup.Peek() || !tt.HasExactText(testLocalSend) || tt.HasExactText(testMotrix) {
		t.Fatal(tt.Texts())
	}
	v.categories.status.Set(keyAvailable)
	tt.Frame()
	if v.categories.count(sampleCount1) != wantCount3 || v.categories.count(sampleCount2) != wantCount1 || v.categories.count(allCategories) != wantCount6 {
		t.Fatal(v.categories.counts())
	}
}

func TestCategoryWriteFailure(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(sampleBroken)
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) != wantCount2 || len(v.categories.list.Peek()) != wantCount2 || !tt.HasText(v.tr(keyCategoryFailed)()) || v.categories.edit.Peek().name.Peek() != sampleBroken {
		t.Fatal(err, list, tt.Texts())
	}
	click(t, tt, v.tr(keyCancel)())
	tt.Drag(categoryPoint(t, tt, testMotrix), categoryPoint(t, tt, sampleTools))
	run()
	if v.cards.Peek()[firstIndex].CategoryID != sampleID1 || !tt.HasText(v.tr(keyCategoryFailed)()) {
		t.Fatal(tt.Texts())
	}
}

func TestCategoryAppearanceWriteFailure(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryEditIcon)(), sampleTools))
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	click(t, tt, v.tr(keyCategoryPurple)())
	run()
	list, err := db.Categories(t.Context())
	if err != nil || list[secondIndex].Color != emptyString || v.categories.list.Peek()[secondIndex].Color != emptyString || !tt.HasText(v.tr(keyCategoryFailed)()) || !tt.HasText(v.tr(keyCategoryColor)()) {
		t.Fatal(err, list, tt.Texts())
	}
}

func TestCategoryDeleteFailure(t *testing.T) {
	tt, v, db, run := categoryDBFixture(t)
	tt.RightClickAt(categoryPoint(t, tt, sampleDev))
	tt.Frame()
	click(t, tt, v.tr(keyDeleteCategory)())
	ctx, cancel := context.WithCancel(t.Context())
	v.ctx = ctx
	cancel()
	click(t, tt, v.tr(keyDeleteCategory)())
	run()
	list, err := db.Categories(t.Context())
	if err != nil || len(list) != wantCount2 || v.categories.removing.Peek().ID != sampleID1 || !tt.HasText(v.tr(keyCategoryFailed)()) || v.categories.count(sampleCount1) != wantCount3 {
		t.Fatal(err, list, tt.Texts())
	}
}

func TestCategoryCardSubmenu(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix))
	tt.MoveTo(categoryPoint(t, tt, v.tr(keyMoveToCategory)()))
	tt.Advance(testMilliseconds400 * time.Millisecond)
	if !tt.HasText(v.tr(keyNewCategory)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, sampleTools)
	run()
	if v.cards.Peek()[firstIndex].CategoryID != sampleID2 {
		t.Fatal(msgSubmenuMoveFailed)
	}
}

const (
	msgMoveFlyoutSize  = "expected one full-height category flyout anchored to the move item"
	msgMoveFlyoutClose = "category flyout outlived its submenu"
	msgMoveFlyoutFits  = "a fitting category submenu must stay in the parent"
)

func TestCategoryMoveFlyout(t *testing.T) {
	tt, v, _, run := categoryDBFixture(t)
	a := &v.categories
	tt.SetScale(testRatio1p5)
	list := app.DefaultCategories(languageChinese)
	for i := range list {
		list[i].ID = int64(i + singleItem)
	}
	a.list.Set(list)
	var draw func()
	var anchor ui.Rect
	var size ui.Size
	opened, closed := emptyCount, emptyCount
	a.openMoveFlyout = func(at ui.Rect, full ui.Size, _ mygo.Placement, content func()) func() {
		opened++
		anchor, size, draw = at, full, content
		return func() { closed++ }
	}
	move := v.tr(keyMoveToCategory)()
	open := func(h float32) ui.Point {
		tt.Resize(testDIP1180, h)
		tt.Frame()
		tt.RightClickAt(categoryPoint(t, tt, testMotrix))
		pt := categoryPoint(t, tt, move)
		tt.MoveTo(pt)
		tt.Advance(testMilliseconds400 * time.Millisecond)
		tt.Frame()
		return pt
	}
	open(testDIP1000)
	if opened != emptyCount || !tt.HasText(v.tr(keyNewCategory)()) {
		t.Fatal(msgMoveFlyoutFits)
	}
	tt.Key(noModifiers, ui.KeyLeft)
	tt.Key(noModifiers, ui.KeyEscape)
	pt := open(testDIP600)
	if opened != singleItem || size.Height <= testDIP600 || size.Width < dip172 || anchor.Center() != pt {
		t.Fatal(msgMoveFlyoutSize, opened, size, anchor, pt)
	}
	tt.Key(noModifiers, ui.KeyRight)
	tt.Key(noModifiers, ui.KeyLeft)
	if closed != singleItem || !tt.Focused(move) {
		t.Fatal(msgMoveFlyoutClose, closed)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	open(testDIP600)
	if opened != sampleCount2 {
		t.Fatal(msgMoveFlyoutSize, opened)
	}
	child := ui.NewTester(draw, size.Width, size.Height)
	defer child.Close()
	child.Frame()
	if !child.HasExactText(checkMark) || !child.HasText(v.tr(keyNewCategory)()) {
		t.Fatal(child.Texts())
	}
	// A display work area can be shorter than the measured menu too.
	child.Resize(size.Width, testDIP600)
	child.Frame()
	tt.Key(noModifiers, ui.KeyRight)
	tt.Key(noModifiers, ui.KeyEnd)
	child.Frame()
	last, ok := child.Find(v.tr(keyNewCategory)())
	if !ok || last.Y < dip0 || last.Y+last.H > testDIP600 {
		t.Fatal(msgMoveFlyoutSize, last)
	}
	tt.Key(noModifiers, ui.KeyHome)
	child.Frame()
	click(t, child, list[secondIndex].Name)
	tt.Frame()
	run()
	if closed != opened || tt.HasText(move) || v.cards.Peek()[firstIndex].CategoryID != sampleID2 {
		t.Fatal(msgSubmenuMoveFailed, opened, closed)
	}
}

func TestMoveFlyoutDismissal(t *testing.T) {
	tt, v := categoryFixture(t, true)
	a := &v.categories
	list := app.DefaultCategories(languageEnglish)
	for i := range list {
		list[i].ID = int64(i + singleItem)
	}
	a.list.Set(list)
	tt.Resize(testDIP1180, testDIP600)
	tt.Frame()
	visible := false
	a.openMoveFlyout = func(_ ui.Rect, _ ui.Size, _ mygo.Placement, _ func()) func() {
		visible = true
		return func() { visible = false }
	}
	move := v.tr(keyMoveToCategory)()
	for _, dismiss := range []func(){
		func() { tt.SetWindowActive(false) },
		func() { tt.Resize(testDIP1180, testDIP1000) },
	} {
		tt.SetWindowActive(true)
		click(t, tt, fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix))
		tt.MoveTo(categoryPoint(t, tt, move))
		tt.Advance(testMilliseconds400 * time.Millisecond)
		if !visible {
			t.Fatal(msgMoveFlyoutSize)
		}
		dismiss()
		tt.Frame()
		if visible || tt.HasText(move) {
			t.Fatal(msgMoveFlyoutClose)
		}
	}
}

func TestCategoryMenuKeyboard(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.SetPreferences(ui.Preferences{ReduceTransparency: true, ReduceMotion: true})
	tt.RightClickAt(categoryPoint(t, tt, testMotrix))
	for _, key := range []string{keyAppDetails, keySeeVersions, keyCopyName, keyCopyRepository, keyPinApp, keyMoveToCategory} {
		tt.Key(noModifiers, ui.KeyDown)
		tt.Frame()
		if !tt.Focused(v.tr(key)()) {
			t.Fatal(key, tt.Texts())
		}
	}
	tt.Key(noModifiers, ui.KeyRight)
	tt.Frame()
	if !tt.Focused(v.categories.name(sampleCount0)) || !tt.HasExactText(checkMark) {
		t.Fatal(msgRightArrowShouldOpenTheCategoriesOn)
	}
	tt.Key(noModifiers, ui.KeyLeft)
	tt.Frame()
	if !tt.Focused(v.tr(keyMoveToCategory)()) || tt.HasExactText(checkMark) {
		t.Fatal(msgLeftArrowShouldReturnToTheParent)
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	if tt.HasText(v.tr(keyMoveToCategory)()) {
		t.Fatal(msgEscapeShouldCloseTheParentMenu)
	}
}

func TestCategoryIconDraft(t *testing.T) {
	for _, w := range []float32{testDIP1180, testDIP820} {
		tt, v, db, run := categoryDBFixture(t)
		tt.Resize(w, testDIP650)
		tt.Frame()
		if w == testDIP820 {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		click(t, tt, v.tr(keyNewCategory)())
		tt.Type(sampleDesign)
		click(t, tt, v.tr(keyCategoryAppearance)())
		click(t, tt, v.tr(keyCatFocus)())
		click(t, tt, v.tr(keyCategoryPink)())
		if dir := os.Getenv(testStitchPreview); dir != emptyString {
			savePreview(t, filepath.Join(dir, fmt.Sprintf(fileCategoryDraft0FPng, w)), tt.Image())
		}
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Frame()
		if !tt.Focused(v.tr(keyCategoryName)()) {
			t.Fatal(w, sampleFocusNotRestored, tt.Texts())
		}
		tt.KeyPress(sampleCount0, ui.KeyEnter)
		run()
		list, err := db.Categories(t.Context())
		if err != nil || len(list) != wantCount3 || list[thirdIndex].Name != sampleDesign || list[thirdIndex].Icon != iconFocus3 || list[thirdIndex].Color != colorPink {
			t.Fatal(w, list, err)
		}
		if w == testDIP820 {
			click(t, tt, v.tr(keyCategoryNav)())
		}
		click(t, tt, fmt.Sprintf(v.tr(keyCategoryEditIcon)(), sampleDesign))
		click(t, tt, v.tr(keyCategoryPurple)())
		run()
		if v.categories.list.Peek()[thirdIndex].Color != colorPurple || !tt.HasText(v.tr(keyCategoryIcon)()) {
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
		click(t, tt, sampleHex)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(value)
		tt.Frame()
	}
	click(t, tt, v.tr(keyNewCategory)())
	tt.Type(sampleStudio)
	click(t, tt, v.tr(keyCategoryAppearance)())
	click(t, tt, v.tr(keyCatMusic)())
	edit(sample4B72C8D9)
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCategoryCustomColorPng), tt.Image())
	}
	click(t, tt, v.tr(keyCategoryApplyColor)())
	if v.categories.edit.Peek().item.Peek().Color != sample4B72C8D9Upper || v.categories.busy.Peek() {
		t.Fatal(msgDraftNotUpdated, v.categories.edit.Peek().item.Peek())
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	run()
	check := func(want string) {
		t.Helper()
		list, err := db.Categories(t.Context())
		if err != nil || len(list) != wantCount3 || list[thirdIndex].Name != sampleStudio || list[thirdIndex].Icon != iconMusic2 || list[thirdIndex].Color != want || list[thirdIndex] != v.categories.list.Peek()[thirdIndex] {
			t.Fatal(err, list)
		}
	}
	check(sample4B72C8D9Upper)
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	click(t, tt, v.tr(keyCategoryNav)())
	tt.Scroll(categoryPoint(t, tt, sampleDev), testDIP0, testDIP1080)
	tt.Advance(testMilliseconds400 * time.Millisecond)
	click(t, tt, fmt.Sprintf(v.tr(keyCategoryEditIcon)(), sampleStudio))
	edit(sampleEe7711)
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, fileCategoryCustomNarrowPng), tt.Image())
	}
	if v.categories.busy.Peek() {
		t.Fatal(msgPreviewTriggeredAWrite)
	}
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	check(sample4B72C8D9Upper)
	edit(sampleEe7711)
	click(t, tt, v.tr(keyCategoryApplyColor)())
	run()
	check(sampleEE7711)
	click(t, tt, v.tr(keyCategoryTeal)())
	run()
	check(colorTeal)
}

const (
	cardCount3                                      = 3
	cardCount6                                      = 6
	cardCount7                                      = 7
	cardCount24                                     = 24
	cardCount120                                    = 120
	fileCardInsertionDarkPng                        = "card-insertion-dark.png"
	fileCardInsertionPng                            = "card-insertion.png"
	fileCardOrderDarkPng                            = "card-order-dark.png"
	fileCardOrderPng                                = "card-order.png"
	fileCardSpacingPng                              = "card-spacing.png"
	fileCategoryAppearancePng                       = "category-appearance.png"
	fileCategoryCustomColorPng                      = "category-custom-color.png"
	fileCategoryCustomNarrowPng                     = "category-custom-narrow.png"
	fileCategoryDetailsPng                          = "category-details.png"
	fileCategoryDraft0FPng                          = "category-draft-%.0f.png"
	fileCategoryDragPng                             = "category-drag.png"
	fileCategoryUndoPng                             = "category-undo.png"
	fileDragDarkTPng                                = "drag-dark-%t.png"
	msgAPendingWriteMustLeaveTheSelection           = "a pending write must leave the selection intact"
	msgAnimationDidNotSettleBackIntoThe             = "animation did not settle back into the smart view"
	msgAnimationExposedADuplicateInteractiveCard    = "animation exposed a duplicate interactive card"
	msgCancelDidNotRestoreThePreviousRow            = "cancel did not restore the previous row"
	msgCancelShouldClearTheBatchWithoutLeaving      = "cancel should clear the batch without leaving organize mode"
	msgCancelShouldReturnToAppDetails               = "cancel should return to app details"
	msgCardDNotMounted                              = "card %d not mounted"
	msgCardPressShouldToggleSelection               = "card press should toggle selection"
	msgCategoryMissing                              = "category missing"
	msgCategoryMissingFromItsOwnCards               = "category missing from its own cards"
	msgClosedTheAddForm                             = "closed the add form"
	msgCustomOrderMenuShouldNotPromisePinning       = "custom order menu should not promise pinning"
	msgDarkTDragBackgroundVisibleInD                = "dark=%t: drag background visible in %d/%d samples"
	msgDarkTPreviewStoppedAtTheSidebar              = "dark=%t: preview stopped at the sidebar (%d changed pixels)"
	msgDarkTScaleGDragCornerD                       = "dark=%t scale=%g: drag corner (%d,%d) has background %v"
	msgDarkTScaleGMissingDragCard                   = "dark=%t scale=%g: missing drag card fill"
	msgDraftNotUpdated                              = "draft not updated"
	msgDragStoppedAtWindowEdge                      = "drag stopped at window edge"
	msgDropAfterReEntryFailed                       = "drop after re-entry failed"
	msgDropDidNotMatchThePreview                    = "drop did not match the preview"
	msgDroppingTheSelectionBackOnItsSource          = "dropping the selection back on its source must not regroup it"
	msgDuplicateErrorRemainedAfterEditing           = "duplicate error remained after editing"
	msgDuplicateNameShouldReturnFocusToThe          = "duplicate name should return focus to the input"
	msgEdgeScrollShouldMovePastTheOriginal          = "edge scroll should move past the original row without ending the drag"
	msgEditingACategoryMovedTheFooter               = "editing a category moved the footer"
	msgEditorLostFocusOrValidationDidNot            = "editor lost focus or validation did not reset"
	msgEscapeDidNotCancelEdit                       = "escape did not cancel edit"
	msgEscapeShouldCloseTheParentMenu               = "escape should close the parent menu"
	msgExpectedAFilteredSelection                   = "expected a filtered selection"
	msgExpectedAShrinkingMovingCard                 = "expected a shrinking, moving card"
	msgExpectedAddPicker                            = "expected add picker"
	msgExpectedCategoryPickerBeforeRemove           = "expected category picker before Remove"
	msgExpectedEmptyValidation                      = "expected empty validation"
	msgExpectedLengthValidation                     = "expected length validation"
	msgExpectedNeighboringCardToBeMovingBefore      = "expected neighboring card to be moving before drop"
	msgExpectedSaveAndCancelBelowTheField           = "expected save and cancel below the field"
	msgExpectedTheCategoryFieldBeforeRemoveWith     = "expected the category field before Remove, with actions above"
	msgFailedSaveMustKeepThePriorOrder              = "failed save must keep the prior order and report the error"
	msgFailedWriteShouldLeaveTheCardSelected        = "failed write should leave the card selected with an error"
	msgFinishChangedACategoryOrLeftA                = "finish changed a category or left a pending selection"
	msgGridJumpedAfterReorder                       = "grid jumped after reorder"
	msgHiddenSelection                              = "hidden selection"
	msgInterruptedMoveJumped                        = "interrupted move jumped"
	msgInterruptionShouldStopOnlyTheAnimation       = "interruption should stop only the animation"
	msgLeftArrowShouldReturnToTheParent             = "left arrow should return to the parent menu"
	msgLostGrabAtVV                                 = "lost grab at %v: %v"
	msgMissingCategorySubmenu                       = "missing category submenu"
	msgMissingCategoryValidation                    = "missing category validation"
	msgMissingCommittedBatchCount                   = "missing committed batch count"
	msgMissingConfirmation                          = "missing confirmation"
	msgMissingContextMenu                           = "missing context menu"
	msgMissingCrossRowMovement                      = "missing cross-row movement"
	msgMissingDestinationOrAnimatedAnUnchangedEntry = "missing destination or animated an unchanged entry"
	msgMissingRenameSelection                       = "missing rename selection"
	msgMissingScrolledCells                         = "missing scrolled cells"
	msgMissingStaggeredFlight                       = "missing staggered flight"
	msgMissingWrite                                 = "missing write"
	msgMovingToACategoryChangedTheSort              = "moving to a category changed the sort"
	msgNeighborFailedToReturn                       = "neighbor failed to return"
	msgNewCategoryWasNotAppliedInDetails            = "new category was not applied in details"
	msgNoFlightToInterrupt                          = "no flight to interrupt"
	msgNoOpOrCanceledDragRequestedA                 = "no-op or canceled drag requested a write"
	msgOrderNotRestored                             = "order not restored"
	msgOrderQVWantQV                                = "order %q %v, want %q %v"
	msgOrganizeModeDidNotExit                       = "organize mode did not exit"
	msgPickerShouldEditInsideTheAddForm             = "picker should edit inside the add form"
	msgPreviewDidNotFollowThePointerWhile           = "preview did not follow the pointer while scrolling"
	msgPreviewResetWhileSaving                      = "preview reset while saving"
	msgPreviewTriggeredAWrite                       = "preview triggered a write"
	msgReducedMotionDidNotShiftImmediately          = "reduced motion did not shift immediately"
	msgReleaseOutsideShouldCancelTheDrag            = "release outside should cancel the drag"
	msgRightArrowShouldOpenTheCategoriesOn          = "right arrow should open the categories on the first option"
	msgSavedSlotDiffersFromThePreview               = "saved slot differs from the preview"
	msgShortcutDidNotCreateTheCategory              = "shortcut did not create the category"
	msgShortcutDidNotRenameTheCategory              = "shortcut did not rename the category"
	msgShouldDefaultToActiveCategory                = "should default to active category"
	msgSubmenuMoveFailed                            = "submenu move failed"
	msgSubmittedRepositoryWhileCategoryDraftWasOpen = "submitted repository while category draft was open"
	msgThreeLineDescriptionVMetadataV               = "three-line description %v, metadata %v"
	msgUndoDuringFlight                             = "undo during flight"
	msgUnexpectedCategoryLabelInAppDetails          = "unexpected category label in app details"
	msgWidthDCategoryVShouldFollowLanguage          = "width %d: category %v should follow language %v"
	msgWrongDestinationOrStaleSourceCategory        = "wrong destination or stale source category"
	sample4B72C8D9                                  = "#4b72c8d9"
	sample4B72C8D9Upper                             = "#4B72C8D9"
	sampleBooks                                     = "Books"
	sampleBroken                                    = "Broken"
	sampleCardSpacingAfterThreeLinesAnAgentFriendly = "An agent-friendly proxy client for macOS and Windows, powered by sing-box and per-app routing, a JS scripting engine and more"
	sampleCategory                                  = "category-"
	sampleCategoryRenameEn                          = "category-rename-en"
	sampleCheng5Linker                              = "cheng5/linker"
	sampleContext                                   = "context"
	sampleCross                                     = "cross"
	sampleCustom                                    = "Custom"
	sampleDesign                                    = "Design"
	sampleDetailsBefore                             = "details-before-"
	sampleDetailsEdit                               = "details-edit-"
	sampleDetailsEditWide                           = "details-edit-wide"
	sampleDevCategories                             = "dev"
	sampleEE7711                                    = "#EE7711"
	sampleEditor                                    = "editor"
	sampleEe7711                                    = "#ee7711"
	sampleFinish                                    = "finish"
	sampleGrid                                      = "grid"
	sampleHex                                       = "Hex"
	sampleMenu                                      = "menu"
	sampleMotion                                    = "motion-"
	sampleNew                                       = "new"
	sampleOrgProject                                = "org/project"
	samplePicker                                    = "picker"
	sampleReading                                   = "Reading"
	sampleReduceMotion                              = "reduce motion"
	sampleResize                                    = "resize"
	sampleS                                         = "s"
	sampleSelect                                    = "select"
	sampleSlide                                     = "slide"
	sampleSort                                      = "sort"
	sampleStudio                                    = "Studio"
	sampleSubmenu                                   = "submenu"
	sampleTools2                                    = "Tools2"
	sampleValidation                                = "validation"
	sampleWork                                      = "Work"
	text139                                         = "139"
	text开发工具与实用程序测试分类                               = "开发工具与实用程序测试分类"
	text效率工具                                        = "效率工具"
	text测                                           = "测"
)

func moveAimFixture(t testing.TB, width float32) func() {
	t.Helper()
	tt, v := categoryFixture(t, false)
	list := app.DefaultCategories(languageChinese)
	for i := range list {
		list[i].ID = int64(i + singleItem)
	}
	v.categories.list.Set(list)
	var side mygo.Placement
	visible := false
	v.categories.openMoveFlyout = func(_ ui.Rect, _ ui.Size, placement mygo.Placement, _ func()) func() {
		side, visible = placement, true
		return func() { visible = false }
	}
	tt.Resize(width, testDIP600)
	tt.Frame()
	tt.Frame()
	more, move := fmt.Sprintf(v.tr(keyCategoryMore)(), testMotrix), v.tr(keyMoveToCategory)()
	return func() {
		click(t, tt, more)
		start := categoryPoint(t, tt, move)
		tt.MoveTo(start)
		tt.Advance(testMilliseconds400 * time.Millisecond)
		dx := float32(dip8)
		if side == mygo.PlacementLeftStart {
			dx = -dx
		}
		for step := range sampleCount10 {
			n := float32(step + singleItem)
			tt.MoveTo(ui.Point{X: start.X + n*dx, Y: start.Y - n*dip6})
			tt.Advance(testMilliseconds12 * time.Millisecond)
			if !visible {
				t.Fatal(msgMoveFlyoutClose, width, side, step)
			}
		}
		tt.Key(noModifiers, ui.KeyEscape)
		if tt.HasText(move) {
			tt.Key(noModifiers, ui.KeyEscape)
		}
		tt.Frame()
	}
}

func TestMoveFlyoutDiagonal(t *testing.T) {
	for _, width := range []float32{testDIP820, testDIP1180} {
		moveAimFixture(t, width)()
	}
}

func BenchmarkMoveFlyoutDiagonal(b *testing.B) {
	aim := moveAimFixture(b, testDIP820)
	b.ReportAllocs()
	for b.Loop() {
		aim()
	}
}
