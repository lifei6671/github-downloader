package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

// Positive keys belong to SQLite. Zero is the NULL category of an entry.
const (
	allCategories int64 = -1
	updatedApps   int64 = -2
	pinnedApps    int64 = -3
)

type categoryEdit struct {
	start, end    int
	hasSelection  bool
	item          *ui.Signal[store.Category]
	name, message *ui.Signal[string]
	choose        func(int64)
}

type categoryUI struct {
	search                          *ui.Signal[string]
	parked                          map[int64]bool
	dragSource                      *ui.Signal[int64]
	focusAfterRemove                *ui.Signal[int64]
	dragging                        *ui.Signal[bool]
	revision                        atomic.Uint64
	v                               *desktopShell
	list                            *ui.Signal[[]store.Category]
	active                          *ui.Signal[int64]
	status                          *ui.Signal[string]
	popup, organizing, busy, adding *ui.Signal[bool]
	edit                            *ui.Signal[*categoryEdit]
	removing                        *ui.Signal[store.Category]
	selected                        *ui.Set[int64]
	drafts                          map[int64]*categoryEdit
	filtered                        func() []library.Card
	pivot                           int64
	grid                            ui.Element
	cardAnchors, categoryAnchors    map[int64]ui.Element
	categoryRows                    *ui.ListElement[int64, int64]
	compactTrigger                  ui.Element
	flight                          *ui.Signal[*categoryFlight]
	counts                          func() map[int64]int
}

func (v *desktopShell) initCategories() {
	v.categories = categoryUI{v: v, list: ui.NewSignalFunc([]store.Category{}, nil), active: ui.NewSignal(allCategories), status: ui.NewSignal(keyLibraryAll),
		popup: ui.NewSignal(false), organizing: ui.NewSignal(false), busy: ui.NewSignal(false), adding: ui.NewSignal(false),
		edit: ui.NewSignal[*categoryEdit](nil), removing: ui.NewSignal(store.Category{}), selected: ui.NewSet[int64]()}
	a := &v.categories
	a.cardAnchors = make(map[int64]ui.Element)
	a.categoryAnchors = make(map[int64]ui.Element)
	a.flight = ui.NewSignal[*categoryFlight](nil)
	ui.Watch(a.flight.Get, func(f, _ *categoryFlight) {
		if f != nil {
			a.playFlight(f)
		}
	})
	a.dragging = ui.NewSignal(false)
	a.parked = make(map[int64]bool)
	a.dragSource = ui.NewSignal(allCategories)
	a.search = ui.NewSignal("")
	a.focusAfterRemove = ui.NewSignal(int64(0))
	a.drafts = make(map[int64]*categoryEdit)
	a.counts = ui.NewMemoFunc(func() map[int64]int {
		counts := map[int64]int{}
		cards := v.cards.Get()
		counts[allCategories] = len(cards)
		for _, c := range cards {
			counts[c.CategoryID]++
			if c.Pinned {
				counts[pinnedApps]++
			}
			if c.State == keyUpdateAvailable {
				counts[updatedApps]++
			}
		}
		return counts
	}, nil).Get
	resumeSelection := false
	ui.Watch(v.page.Get, func(page, prev string) {
		if page != pageLibrary {
			if prev == pageLibrary {
				a.flight.Set(nil)
				resumeSelection = a.organizing.Peek()
				a.organizing.Set(false)
			}
			a.popup.Set(false)
			a.edit.Set(nil)
		} else if resumeSelection {
			a.organizing.Set(true)
			resumeSelection = false
		}
	})
	ui.Watch(a.popup.Get, func(open, _ bool) {
		if !open && a.narrow() {
			a.edit.Set(nil)
		}
	})
	ui.Watch(a.narrow, func(narrow, _ bool) { a.popup.Set(narrow && a.edit.Peek() != nil) })
	ui.DialogFor(a.removing, a.confirmDelete)
}

func (a *categoryUI) name(id int64) string {
	switch id {
	case allCategories:
		return a.v.tr(keyLibraryAll)()
	case updatedApps:
		return a.v.tr(keyAvailable)()
	case pinnedApps:
		return a.v.tr(keyPinned)()
	}
	return a.cardCategoryInfo(id).Name
}

func (a *categoryUI) cardCategoryInfo(id int64) store.Category {
	for _, c := range a.list.Get() {
		if c.ID == id {
			return c
		}
	}
	return store.Category{Name: a.v.tr(keyUncategorized)(), Icon: iconBox3}
}

func (a *categoryUI) cardCategory(id int64, compact func() bool) {
	category := ui.NewMemo(func() store.Category { return a.cardCategoryInfo(id) })
	ui.Row().Style(s.Align(s.Center), s.Gap(3), s.Margin(0, 0, 0, 5), s.Shrink(0)).Children(func() {
		ui.Icon(func() *ui.SVG { return icons.Must(categorySymbol(category.Get().Icon)) }).Style(
			s.Width(14), s.Height(14), s.Shrink(0), s.Dynamic(func() s.Attr { return a.iconInk(categoryInk(category.Get().Color)) }))
		ui.Text(func() string { return category.Get().Name }).Style(captionStyle, s.SingleLine(true), s.MaxWidth(88), s.When(compact, s.MaxWidth(52))).TooltipTruncated()
	})
}

func (a *categoryUI) count(id int64) int { return a.counts()[id] }

func (a *categoryUI) choose(id int64) {
	a.edit.Set(nil)
	a.active.Set(id)
	a.status.Set(keyLibraryAll)
	a.popup.Set(false)
}

func (a *categoryUI) menu(m *ui.Menu, current int64, choose func(int64), create func()) {
	m.Item(a.name(0)).Icon(a.v.menuIcon(iconBox3)).Checked(current == 0).OnClick(func() { choose(0) })
	for _, c := range a.list.Peek() {
		m.Item(c.Name).Icon(a.v.menuIcon(categorySymbol(c.Icon))).IconColor(categoryGlyph(a.v.window.Theme(), categoryInk(c.Color))).Checked(current == c.ID).OnClick(func() { choose(c.ID) })
	}
	m.Separator()
	m.Item(a.v.tr(keyNewCategory)()).Icon(a.v.menuIcon(iconFolderAdd)).OnClick(create)
}

func (a *categoryUI) moveMenu(m *ui.Menu, current int64, cards []library.Card) {
	move := func(id int64) {
		if current != allCategories {
			a.move(cards, id, false)
			return
		}
		// Creating a destination can outlive the menu. Do not move hidden,
		// deselected, newly selected or independently reassigned entries.
		if !a.organizing.Peek() {
			return
		}
		original := make(map[int64]int64, len(cards))
		for _, c := range cards {
			original[c.ID] = c.CategoryID
		}
		var batch []library.Card
		for _, c := range a.filtered() {
			if from, ok := original[c.ID]; ok && from == c.CategoryID && a.selected.PeekHas(c.ID) {
				batch = append(batch, c)
			}
		}
		a.move(batch, id, true)
	}
	a.menu(m, current, move, func() { a.startEdit(store.Category{}, move) })
}

// Editing in the picker keeps the repository field or app details mounted.
func (a *categoryUI) picker(current func() int64, choose func(int64), width float32, disabled func() bool, edit *ui.Signal[*categoryEdit]) {
	ui.Column().Style(s.Width(width)).Children(func() {
		ui.Show(func() bool { return edit.Get() != nil }, func() { a.editor(edit) }, func() {
			a.menuButton(func() string { return a.name(current()) }, nil, func(m *ui.Menu) {
				a.menu(m, current(), choose, func() { edit.Set(newCategoryEdit(store.Category{}, choose)) })
			}).Style(s.Width(s.Fill)).Disabled(disabled)
		})
	})
}

func (a *categoryUI) menuButton(label func() string, open *ui.Signal[bool], menu func(*ui.Menu)) ui.Element {
	b := ui.Button(emptyString).Label(label).Style(controlStyle, hairline, s.Background(panelColor), s.Height(36), s.Radius(10), s.Padding(0, 12), s.Gap(8), s.Shrink(0)).Children(func() {
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(12), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
		space()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.Shrink(0))
	})
	b.PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{Open: open,
		Placement: ui.Placement{Side: ui.SideBottom, Offset: 5},
		Panel:     s.Of(hairline, s.Background(pair(whiteHex, hex212733)), s.Radius(11), s.Padding(4), s.MinWidth(178)),
		Item:      s.Of(s.Height(30), s.Radius(7), s.Padding(0, 9), s.FontSize(13)),
	})
	return b
}

// All writes are serialized on the UI side. Only publish committed changes.
func (a *categoryUI) write(save func() error, done func(), failure func(error)) {
	v := a.v
	if v.app == nil || a.busy.Peek() {
		return
	}
	a.busy.Set(true)
	v.work(func() {
		err := save()
		v.post(func() {
			a.busy.Set(false)
			if err == nil {
				done()
				return
			}
			if failure != nil {
				failure(err)
				return
			}
			v.alert(v.tr(keyCategoryFailed)())
		})
	})
}

func (a *categoryUI) dialog(panel ui.Element, title string) {
	panel.Style(s.Width(456), s.Padding(22), s.Gap(14), hairline, s.Background(s.Palette.Surface), s.Radius(20))
	if !a.v.window.Preferences().ReduceMotion {
		panel.Style(detailMotion)
	}
	ui.Text(a.v.tr(title)).Style(dialogTitleStyle)
}

func newCategoryEdit(c store.Category, choose func(int64)) *categoryEdit {
	return &categoryEdit{item: ui.NewSignal(c), name: ui.NewSignal(c.Name), message: ui.NewSignal(emptyString), choose: choose}
}

func (a *categoryUI) startEdit(c store.Category, choose func(int64)) {
	if a.busy.Peek() {
		return
	}
	if current := a.edit.Peek(); current != nil && current.item.Peek().ID == c.ID {
		current.choose = choose
		return
	}
	e := a.drafts[c.ID]
	if e == nil {
		e = newCategoryEdit(c, choose)
		a.drafts[c.ID] = e
	}
	e.choose = choose
	a.edit.Set(e)
	if a.narrow() {
		a.popup.Set(true)
	}
}

func (a *categoryUI) save(c store.Category, done func(store.Category), failure func(error)) {
	v := a.v
	a.write(func() error {
		var err error
		c, err = v.app.Library.SaveCategory(v.ctx, c)
		return err
	}, func() {
		list := slices.Clone(a.list.Peek())
		if i := slices.IndexFunc(list, func(other store.Category) bool { return c.ID == other.ID }); i >= 0 {
			list[i] = c
		} else {
			list = append(list, c)
		}
		a.list.Set(list)
		if draft := a.drafts[c.ID]; draft != nil {
			draft.item.Set(c)
		}
		done(c)
	}, failure)
}

func (a *categoryUI) editor(state *ui.Signal[*categoryEdit]) {
	v := a.v
	e := state.Peek()
	lastName := e.name.Peek()
	ui.Watch(e.name.Get, func(now, _ string) {
		if now != lastName {
			e.message.Set(emptyString)
			lastName = now
		}
	})
	cancel := func() {
		if state == a.edit {
			delete(a.drafts, e.item.Peek().ID)
		}
		state.Set(nil)
	}
	submit := func() {
		c := e.item.Peek()
		c.Name = strings.TrimSpace(e.name.Peek())
		if c.Name == emptyString {
			e.message.Set(keyCategoryBlank)
			return
		}
		if library.CategoryNameTooLong(c.Name) {
			e.message.Set(keyCategoryLong)
			return
		}
		for _, lang := range []string{languageChinese, languageEnglish} {
			for _, key := range []string{keyLibraryAll, keyAvailable, keyPinned, keyUncategorized} {
				if strings.EqualFold(c.Name, locales.T(lang, key)) {
					e.message.Set(keyCategoryExists)
					return
				}
			}
		}
		a.save(c, func(saved store.Category) {
			if state == a.edit && a.drafts[c.ID] == e {
				delete(a.drafts, c.ID)
			}
			if state.Peek() == e {
				cancel()
				if e.choose != nil {
					e.choose(saved.ID)
				}
			}
		}, func(err error) {
			switch {
			case errors.Is(err, library.ErrCategoryName):
				e.message.Set(keyCategoryNameError)
			case errors.Is(err, library.ErrCategoryExists):
				e.message.Set(keyCategoryExists)
			default:
				e.message.Set(keyCategoryFailed)
			}
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(2, 1), s.Shrink(0)).Children(func() {
		ui.Row().Style(rowStyle, searchStyle, s.Height(34), s.Padding(0, 3), s.Gap(0), s.Dynamic(func() s.Attr {
			if e.message.Get() != emptyString {
				return s.BorderColor(s.Palette.Danger)
			}
			return s.FocusWithin(s.BorderColor(s.Palette.Focus))
		})).Children(func() {
			open := ui.NewSignal(false)
			a.appearanceButton(open, e.item.Get, e.item)
			input := ui.TextInput(e.name).Placeholder(v.tr(keyCategoryName)).OnTextKey(formKeys(submit, cancel))
			ui.OnCleanup(func() { e.start, e.end = input.TextSelection(); e.hasSelection = true })
			if e.hasSelection {
				input.SetTextSelection(e.start, e.end)
			} else if e.item.Peek().ID != 0 {
				input.SetTextSelection(0, utf8.RuneCountInString(e.name.Peek()))
			}
			input.Label(v.tr(keyCategoryName)).Style(flexible, bodyStyle, s.Height(30), s.MinWidth(0), s.Padding(0, 3), s.Background(s.Transparent), s.BorderWidth(float32(0)), s.Radius(0)).Disabled(a.busy).AutoFocus()
			ui.Watch(open.Get, func(now, was bool) {
				if was && !now {
					input.Focus()
				}
			})
			action := keyCreateCategory
			if e.item.Peek().ID != 0 {
				action = keySaveCategory
			}
			iconButton(iconCheckboxCircle, v.tr(action), submit).Style(s.Width(28), s.Height(28), s.Padding(6), s.TextColor(accentText)).Disabled(a.busy)
			iconButton(iconClose, v.tr(keyCancel), cancel).Style(s.Width(28), s.Height(28), s.Padding(6), s.TextColor(s.Palette.TextMuted)).Disabled(a.busy)
		})
		ui.Text(func() string {
			if k := e.message.Get(); k != "" {
				return v.tr(k)()
			}
			return ""
		}).Style(captionStyle, s.Height(18), s.SingleLine(true), s.TextColor(s.Palette.Danger), s.Width(s.Fill)).TooltipTruncated()
	})
}

func (a *categoryUI) confirmDelete(c store.Category, panel ui.Element) {
	v := a.v
	a.dialog(panel, keyDeleteCategory)
	failed := ui.NewSignal(false)
	ui.Text(func() string { return fmt.Sprintf(v.tr(keyDeleteCategoryHint)(), c.Name, a.count(c.ID)) }).Style(bodyStyle, s.LineHeight(1.5))
	ui.Show(failed.Get, func() { ui.Text(v.tr(keyCategoryFailed)).Style(captionStyle, s.TextColor(s.Palette.Danger)) })
	line(func() {
		space()
		dialogActions(func() {
			ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { a.removing.Set(store.Category{}) }).Disabled(a.busy).AutoFocus()
		}, func() {
			ui.Button(v.tr(keyDeleteCategory)).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(a.busy).OnClick(func() { a.remove(c.ID, func(error) { failed.Set(true) }) })
		})
	})
}

// Publish committed category changes immediately without waiting for the
// throttled metadata observer. Keep concurrent version and history updates.
func (a *categoryUI) publish(moves []store.CategoryMove, removed int64) {
	a.flight.Set(nil)
	a.revision.Add(1)
	byID := make(map[int64]int64, len(moves))
	for _, m := range moves {
		byID[m.EntryID] = m.To
	}
	cards := slices.Clone(a.v.cards.Peek())
	for i, c := range cards {
		if id, ok := byID[c.ID]; ok {
			cards[i].CategoryID = id
		} else if removed != 0 && c.CategoryID == removed {
			cards[i].CategoryID = 0
		}
	}
	a.v.cards.Set(cards)
}

func (a *categoryUI) remove(id int64, failure func(error)) {
	v := a.v
	var deleted store.CategoryDeletion
	a.write(func() error { var err error; deleted, err = v.app.Library.DeleteCategory(v.ctx, id); return err }, func() {
		delete(a.drafts, id)
		a.publish(nil, id)
		if a.active.Peek() == id {
			a.choose(allCategories)
		}
		list := slices.Clone(a.list.Peek())
		index := slices.IndexFunc(list, func(c store.Category) bool { return c.ID == id })
		if index >= 0 {
			list = slices.Delete(list, index, index+1)
		}
		a.list.Set(list)
		a.removing.Set(store.Category{})
		if v.page.Peek() == pageLibrary && (!a.narrow() || a.popup.Peek()) {
			target := allCategories
			if index >= 0 && len(list) > 0 {
				target = list[min(index, len(list)-1)].ID
			}
			a.focusAfterRemove.Set(target)
		}
		a.offerRestore(deleted)
	}, failure)
}

// Share a single undo slot with moves so a later move supersedes this undo.
func (a *categoryUI) offerRestore(deleted store.CategoryDeletion) {
	v := a.v
	c := deleted.Category
	var undo func()
	undo = func() {
		retry := func(err error) {
			title := v.tr(keyCategoryFailed)()
			if errors.Is(err, library.ErrCategoryExists) {
				title = v.tr(keyCategoryExists)()
			}
			v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: fieldError, Title: title, Action: v.tr(keyAssetRetry)(), OnAction: undo, Timeout: 8 * time.Second})
		}
		if a.busy.Peek() {
			retry(nil)
			return
		}
		var moves []store.CategoryMove
		a.write(func() error {
			var err error
			moves, err = v.app.Library.RestoreCategory(v.ctx, deleted)
			return err
		}, func() {
			list := slices.Clone(a.list.Peek())
			i := slices.IndexFunc(list, func(other store.Category) bool {
				return other.SortOrder > c.SortOrder || other.SortOrder == c.SortOrder && other.ID > c.ID
			})
			if i < 0 {
				i = len(list)
			}
			a.list.Set(slices.Insert(list, i, c))
			a.publish(moves, 0)
		}, retry)
	}
	v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: statusSuccess, Title: fmt.Sprintf(v.tr(keyCategoryDeleted)(), c.Name), Action: v.tr(keyUndoMove)(), OnAction: undo, Timeout: 8 * time.Second})
}

func (a *categoryUI) move(cards []library.Card, to int64, fromToolbar bool) {
	var moves []store.CategoryMove
	for _, c := range cards {
		if c.CategoryID != to {
			moves = append(moves, store.CategoryMove{EntryID: c.ID, From: c.CategoryID, To: to})
		}
	}
	if len(moves) == 0 {
		return
	}
	v := a.v
	// The library observer can refresh a filtered grid before our completion
	// callback. Capture the selected cells now, but only play on success.
	var flight *categoryFlight
	if fromToolbar {
		flight = a.captureFlight(cards, to)
	}
	a.write(func() error { return v.app.Library.MoveApps(v.ctx, moves) }, func() {
		a.publish(moves, 0)
		a.clearSelection()
		if flight != nil && a.canFly() && flight.matches(a) {
			a.flight.Set(flight)
		}
		reverse := slices.Clone(moves)
		for i, m := range moves {
			reverse[i].From, reverse[i].To = m.To, m.From
		}
		revision := a.revision.Load()
		var undo func()
		undo = func() {
			if a.revision.Load() != revision {
				return
			}
			retry := func(error) {
				v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: fieldError, Title: v.tr(keyCategoryFailed)(), Action: v.tr(keyAssetRetry)(), OnAction: undo, Timeout: 8 * time.Second})
			}
			if a.busy.Peek() {
				retry(nil)
				return
			}
			a.write(func() error { return v.app.Library.MoveApps(v.ctx, reverse) }, func() { a.publish(reverse, 0) }, retry)
		}
		title := fmt.Sprintf(v.tr(keyCategoryMoved)(), a.name(to))
		if len(moves) > 1 {
			title = fmt.Sprintf(v.tr(keyCategoryBatchMoved)(), len(moves), a.name(to))
		}
		v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: statusSuccess, Title: title, Timeout: 5 * time.Second, Action: v.tr(keyUndoMove)(), OnAction: undo})
	}, nil)
}

func (a *categoryUI) finish() {
	a.flight.Set(nil)
	a.organizing.Set(false)
	a.clearSelection()
}

func (a *categoryUI) clearSelection() {
	a.pivot = 0
	clear(a.parked)
	a.selected.Clear()
}

func (a *categoryUI) toolbar(filtered func() []library.Card) {
	v := a.v
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.edit.Peek() != nil {
			delete(a.drafts, a.edit.Peek().item.Peek().ID)
			a.edit.Set(nil)
		} else {
			a.finish()
		}
	})
	selected := func() []library.Card {
		var cards []library.Card
		for _, c := range filtered() {
			if a.selected.Has(c.ID) {
				cards = append(cards, c)
			}
		}
		return cards
	}
	ui.Row().Style(panelStyle, s.Background(navSelectionColor), s.Padding(5, 12), s.Align(s.Center), s.Gap(12), s.Shrink(0)).Children(func() {
		ui.Icon(icons.Must(iconCheckboxCircle)).Style(s.Width(18), s.Height(18), s.TextColor(accentText))
		ui.Text(func() string { return fmt.Sprintf(v.tr(keySelectedApps)(), a.selected.Len()) }).Style(labelStyle, s.TextColor(accentText))
		space()
		ui.Button(v.tr(keySelectVisible)).Style(quietButtonStyle, labelStyle, s.Height(32), s.TextColor(accentText)).Disabled(func() bool {
			return a.busy.Get() || len(filtered()) == a.selected.Len()
		}).OnClick(func() {
			for _, c := range filtered() {
				a.selected.Add(c.ID)
			}
		})
		ui.Button(v.tr(keyClearSelection)).Style(quietButtonStyle, labelStyle, s.Height(32)).Disabled(func() bool {
			return a.busy.Get() || a.selected.Len() == 0
		}).OnClick(a.clearSelection)
		open := ui.NewSignal(false)
		move := a.menuButton(v.tr(keyMoveToCategory), open, func(m *ui.Menu) {
			cards := selected()
			a.moveMenu(m, allCategories, cards)
		}).Style(s.MinWidth(168), s.Height(32), s.TextColor(accentText), s.BorderColor(accentText)).Disabled(func() bool { return a.busy.Get() || a.selected.Len() == 0 })
		mods := ui.Cmd | ui.Shift
		move.KeyShortcuts(mods, ui.KeyM).Tooltip(func() string { return v.tr(keyMoveToCategory)() + "   " + ui.ShortcutText(mods, ui.KeyM) })
		ui.Shortcut(mods, ui.KeyM, func() {
			if v.page.Peek() == pageLibrary && !v.window.FocusTakesText() && a.selected.PeekLen() > 0 && !a.busy.Peek() {
				move.Focus()
				open.Set(true)
			}
		})
	})
}

func (a *categoryUI) cardMenu(m *ui.Menu, c library.Card) {
	v := a.v
	if a.organizing.Peek() {
		return
	}
	m.Item(v.tr(keyAppDetails)()).Icon(v.menuIcon(iconInformation)).OnClick(func() { v.inspecting.Set(appInspection{id: c.ID}) })
	m.Item(v.tr(keySeeVersions)()).Icon(v.menuIcon(iconHistory)).Disabled(c.Problem == keyIdentityChanged).OnClick(func() { v.inspecting.Set(appInspection{id: c.ID, tab: keyReleaseNotes}) })
	toggle := func(action, icon string) {
		m.Item(v.tr(action)()).Icon(v.menuIcon(icon)).OnClick(func() {
			v.changeApp(c.ID, action, nil)
		})
	}
	if c.Pinned {
		toggle(keyUnpinApp, iconStar)
	} else {
		toggle(keyPinApp, iconStar)
	}
	m.Separator()
	m.Submenu(v.tr(keyMoveToCategory)(), func(sub *ui.Menu) {
		a.moveMenu(sub, c.CategoryID, []library.Card{c})
	}).Icon(v.menuIcon(iconFolderTransfer))
	if c.Tracking {
		toggle(keyStopTracking, keyPause)
	} else {
		toggle(keyResumeTracking, iconPlay)
	}
	m.Separator()
	m.Item(v.tr(keyRemoveApp)()).Icon(v.menuIcon(iconDeleteBin)).IconColor(s.Palette.Danger).OnClick(func() { v.inspecting.Set(appInspection{id: c.ID, remove: true}) })
}

func (a *categoryUI) selectCard(id int64, mods ui.Modifiers) {
	if a.adding.Peek() {
		return
	}
	a.organizing.Set(true)
	if mods&ui.Shift != 0 && a.pivot != 0 {
		cards := a.filtered()
		from := slices.IndexFunc(cards, func(c library.Card) bool { return c.ID == a.pivot })
		to := slices.IndexFunc(cards, func(c library.Card) bool { return c.ID == id })
		if from >= 0 && to >= 0 {
			if mods&ui.Cmd == 0 {
				a.selected.Clear()
			}
			for _, c := range cards[min(from, to) : max(from, to)+1] {
				a.selected.Add(c.ID)
			}
			return
		}
	}
	a.pivot = id
	a.selected.Toggle(id)
}

func (a *categoryUI) cardSelection(c library.Card, preview bool) {
	chosen := func() bool { return preview || a.selected.Has(c.ID) }
	checked := ui.NewSignal(chosen())
	ui.Watch(chosen, func(now, _ bool) { checked.Set(now) })
	label := func() string { return fmt.Sprintf(a.v.tr(keySelectApp)(), c.Name()) }
	ui.Row().IgnoreInput(true).AccessHidden(true).Style(rowStyle, s.Height(36), s.Justify(s.Center), s.Background(insetColor), s.Radius(10)).Children(func() {
		ui.Checkbox(checked, emptyString)
		ui.Text(label).Style(labelStyle, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	})
}

// Keep the hit area and keyboard focus ring stationary during the wobble.
func (a *categoryUI) cardSelectionTarget(c library.Card) {
	chosen := func() bool { return a.selected.Has(c.ID) }
	label := func() string { return fmt.Sprintf(a.v.tr(keySelectApp)(), c.Name()) }
	ui.Button(emptyString).Label(label).Style(titleButtonStyle, s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Radius(20), s.Dynamic(func() s.Attr {
		if chosen() {
			return s.Of(hairline, s.BorderColor(accentText))
		}
		return s.Of()
	}), s.FocusVisible(hairline, s.BorderColor(s.Palette.Focus)), s.Pressed(s.Background(accentText.Alpha(.12))), s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(.15)))).AccessSelected(chosen).OnClick(func() { a.selectCard(c.ID, a.v.window.Modifiers()) })
}
