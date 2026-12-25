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
	allCategories   int64 = -1
	updatedApps     int64 = -2
	pinnedApps      int64 = -3
	subscribedApps  int64 = -4
	uncategorizedID int64 = 0
)

type categoryEdit struct {
	start, end    int
	hasSelection  bool
	item          *ui.Signal[store.Category]
	name, message *ui.Signal[string]
	choose        func(int64)
}

type categoryUI struct {
	openMoveFlyout                  moveFlyoutOpener
	submitting                      *ui.Signal[bool]
	customOrder                     *ui.Signal[[]int64]
	sortBy                          *ui.Signal[string]
	search                          *ui.Signal[string]
	system, arch                    *ui.Signal[string]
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
	if v.win != nil {
		a.openMoveFlyout = v.showMoveFlyout
	}
	a.submitting = ui.NewSignal(false)
	a.sortBy = ui.NewSignal(keyByAdded)
	a.customOrder = ui.NewSignalFunc([]int64(nil), nil)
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
	a.search = ui.NewSignal(emptyString)
	a.system = ui.NewSignal(keyReleasePlatform)
	a.arch = ui.NewSignal(keyReleaseArch)
	a.focusAfterRemove = ui.NewSignal(int64(uncategorizedID))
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
			if c.Subscribed {
				counts[subscribedApps]++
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
	case subscribedApps:
		return a.v.tr(subTab)()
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

func (a *categoryUI) cardCategory(c library.Card, compact func() bool) {
	category := ui.NewMemo(func() store.Category { return a.cardCategoryInfo(c.CategoryID) })
	ui.Row().Style(s.Align(s.Center), s.Gap(dip3), s.Margin(dip0, dip0, dip0, dip5), s.Shrink(dip0)).Children(func() {
		if i := a.v.market.published()[c.RepositoryID]; c.CategoryHint != emptyString && i != nil {
			mark := a.v.market.itemSymbol(i.Package.Category)
			ui.Icon(icons.Must(mark.icon)).Style(s.Width(dip14), s.Height(dip14), s.Shrink(dip0), s.TextColor(mark.ink))
			ui.Text(c.CategoryHint).Style(captionStyle, s.SingleLine(true), s.MaxWidth(dip88)).TooltipTruncated()
			return
		}
		ui.Icon(func() *ui.SVG { return icons.Must(categorySymbol(category.Get().Icon)) }).Style(
			s.Width(dip14), s.Height(dip14), s.Shrink(dip0), s.Dynamic(func() s.Attr { return a.iconInk(categoryInk(category.Get().Color)) }))
		ui.Text(func() string { return category.Get().Name }).Style(captionStyle, s.SingleLine(true), s.MaxWidth(dip88), s.When(compact, s.MaxWidth(dip52))).TooltipTruncated()
	})
}

func (a *categoryUI) count(id int64) int { return a.counts()[id] }

func (a *categoryUI) target() library.Target {
	return libraryTarget(a.system.Get(), a.arch.Get())
}

func libraryTarget(system, arch string) library.Target {
	var t library.Target
	if system != keyReleasePlatform {
		t.System = strings.TrimPrefix(system, prefixRelease)
	}
	if arch != keyReleaseArch {
		t.Arch = strings.TrimPrefix(arch, prefixRelease)
	}
	return t
}

func (a *categoryUI) clearSearch() {
	a.search.Set(emptyString)
	a.system.Set(keyReleasePlatform)
	a.arch.Set(keyReleaseArch)
}

func (a *categoryUI) choose(id int64) {
	a.edit.Set(nil)
	a.active.Set(id)
	a.status.Set(keyLibraryAll)
	a.popup.Set(false)
}

const categoryMenuExtras = 2 // Uncategorized and New Category.

func (a *categoryUI) menu(m *ui.MenuParts, current int64, choose func(int64), create func()) []categoryMenuEntry {
	entries := make([]categoryMenuEntry, emptyCount, len(a.list.Peek())+categoryMenuExtras)
	add := func(entry categoryMenuEntry) {
		entry.row = m.Item()
		entry.draw(entry.row).OnClick(entry.action)
		entries = append(entries, entry)
	}
	option := func(id int64, name, icon string, ink s.Color) {
		add(categoryMenuEntry{name: name, icon: icon, ink: ink, radio: current != allCategories,
			checked: current == id, action: func() { choose(id) }})
	}
	option(uncategorizedID, a.name(uncategorizedID), iconBox3, s.Palette.TextMuted)
	for _, c := range a.list.Peek() {
		option(c.ID, c.Name, categorySymbol(c.Icon), categoryGlyph(a.v.window.Theme(), categoryInk(c.Color)))
	}
	menuDivider(m)
	add(categoryMenuEntry{name: a.v.tr(keyNewCategory)(), icon: iconFolderAdd, ink: s.Palette.TextMuted, action: create})
	return entries
}

func (a *categoryUI) moveMenu(m *ui.MenuParts, current int64, cards []library.Card) []categoryMenuEntry {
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
	return a.menu(m, current, move, func() { a.startEdit(store.Category{}, move) })
}

// Editing in the picker keeps the repository field or app details mounted.
func (a *categoryUI) picker(current func() int64, choose func(int64), width float32, disabled func() bool, edit *ui.Signal[*categoryEdit]) {
	ui.Column().Style(s.Width(width), s.MinWidth(dip0), s.Shrink(flexUnit)).Children(func() {
		ui.Show(func() bool { return edit.Get() != nil }, func() { a.editor(edit) }, func() {
			a.menuButton(func() string { return a.name(current()) }, ui.NewSignal(false), func(m *ui.MenuParts) {
				a.menu(m, current(), choose, func() { edit.Set(newCategoryEdit(store.Category{}, choose)) })
			}).Style(s.Width(s.Fill)).Disabled(disabled)
		})
	})
}

func (a *categoryUI) menuButton(label func() string, open *ui.Signal[bool], menu func(*ui.MenuParts)) ui.Element {
	b := ui.Button(emptyString).Label(label).Style(controlStyle, hairline, s.Background(panelColor), s.Height(dip36), s.Radius(dip10), s.Padding(dip0, dip12), s.Gap(dip8), s.Shrink(dip0)).Children(func() {
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(fontSize12), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
		space()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(s.Palette.TextMuted), s.Shrink(dip0))
	})
	libraryMenu(b.MenuBase(open), menu, ui.Placement{Side: ui.SideBottom, Offset: dip5})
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
				v.window.CloseToast(keyCategoryFailed)
				done()
				return
			}
			if failure != nil {
				failure(err)
				return
			}
			v.toastError(keyCategoryFailed, v.tr(keyCategoryFailed)())
		})
	})
}

func (a *categoryUI) dialog(panel ui.Element, title string) {
	panel.Style(s.Width(dip456), s.Padding(dip22), s.Gap(dip14), hairline, s.Background(s.Palette.Surface), s.Radius(dip20))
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
		if i := slices.IndexFunc(list, func(other store.Category) bool { return c.ID == other.ID }); i >= firstIndex {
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
	invalid := func(key string) {
		e.message.Set(key)
		v.toastError(keyCategoryFailed, v.tr(key)())
	}
	ui.Watch(e.name.Get, func(now, _ string) {
		if now != lastName {
			e.message.Set(emptyString)
			v.window.CloseToast(keyCategoryFailed)
			lastName = now
		}
	})
	cancel := func() {
		v.window.CloseToast(keyCategoryFailed)
		if state == a.edit {
			delete(a.drafts, e.item.Peek().ID)
		}
		state.Set(nil)
	}
	submit := func() {
		c := e.item.Peek()
		c.Name = strings.TrimSpace(e.name.Peek())
		if c.Name == emptyString {
			invalid(keyCategoryBlank)
			return
		}
		if library.CategoryNameTooLong(c.Name) {
			invalid(keyCategoryLong)
			return
		}
		for _, lang := range []string{languageChinese, languageEnglish} {
			for _, key := range []string{keyLibraryAll, keyAvailable, keyPinned, keyUncategorized} {
				if strings.EqualFold(c.Name, locales.T(lang, key)) {
					invalid(keyCategoryExists)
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
				invalid(keyCategoryNameError)
			case errors.Is(err, library.ErrCategoryExists):
				invalid(keyCategoryExists)
			default:
				v.toastError(keyCategoryFailed, v.tr(keyCategoryFailed)())
			}
		})
	}
	editor := ui.Column().Style(s.Width(s.Fill), s.Gap(dip5), s.Padding(dip1), s.Shrink(dip0))
	editor.Children(func() {
		field := ui.Row().Style(rowStyle, searchStyle, s.Height(dip34), s.Padding(dip0, dip3), s.Gap(dip0),
			s.Background(s.Palette.Surface), s.Dynamic(func() s.Attr {
				if e.message.Get() != emptyString {
					return s.BorderColor(s.Palette.Danger)
				}
				return s.FocusWithin(s.BorderColor(inverse), s.Shadow(s.BoxShadow{Spread: dip2, Color: menuEdge}))
			}))
		field.Children(func() {
			open := ui.NewSignal(false)
			a.appearanceButton(open, e.item.Get, e.item)
			keys := formKeys(submit, cancel)
			input := ui.TextInput(e.name).Placeholder(v.tr(keyCategoryName)).OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == ui.Cmd {
					submit()
					return true
				}
				return keys(k)
			})
			ui.OnCleanup(func() { e.start, e.end = input.TextSelection(); e.hasSelection = true })
			if e.hasSelection {
				input.SetTextSelection(e.start, e.end)
			} else if e.item.Peek().ID != unsetID {
				input.SetTextSelection(firstIndex, utf8.RuneCountInString(e.name.Peek()))
			}
			input.Label(v.tr(keyCategoryName)).Style(flexible, bodyStyle, s.Height(dip30), s.MinWidth(dip0), s.Padding(dip0, dip3), s.Background(s.Transparent), s.BorderWidth(float32(dip0)), s.Radius(dip0)).Disabled(a.busy).AutoFocus()
			ui.Watch(open.Get, func(now, was bool) {
				if was && !now {
					input.Focus()
				}
			})
			ui.Watch(e.message.Get, func(message, _ string) {
				if message != emptyString {
					input.Focus()
				}
			})
		})
		if state == a.edit {
			a.editActions(ui.Row().Style(s.AlignSelf(s.End), s.MaxWidth(s.Fill)), e, submit, cancel)
			return
		}
		// Both pickers stay on one line. Open inward from the dialog footer.
		side := ui.SideBottom
		if v.inspecting.Peek().id != unsetID {
			side = ui.SideTop
		}
		ui.AttachTo(field, ui.Placement{Side: side, Align: s.End, Offset: dip5}, func(panel ui.Element) {
			a.editActions(panel, e, submit, cancel)
		})
	})
	if e.item.Peek().ID != unsetID {
		editor.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	}
}

func (a *categoryUI) editActions(bar ui.Element, e *categoryEdit, submit, cancel func()) {
	v := a.v
	action := keyCreateCategory
	if e.item.Peek().ID != unsetID {
		action = keySaveCategory
	}
	shortcut := strings.Replace(ui.ShortcutText(ui.Cmd, ui.KeyEnter), addSymbol+ui.ShortcutText(noModifiers, ui.KeyEnter), enterSymbol, primaryAction)
	bar.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(dip36), s.Shrink(dip0), s.Padding(dip3, dip3, dip3, dip6), s.Gap(dip3),
		hairline, s.BorderColor(menuEdge), s.Radius(dip10),
		s.Shadow(s.BoxShadow{Y: dip3, Blur: dip10, Spread: -dip2, Color: pair(hex0B173118, hex00000050)})).
		Material(menuGlass{}).Children(func() {
		ui.Text(func() string { return fmt.Sprintf(v.tr(keyCategoryEditKeys)(), shortcut) }).
			Style(captionStyle, s.Shrink(flexUnit), s.MinWidth(dip0), s.MaxLines(dip2), s.LineHeight(dip1p15)).TooltipTruncated()
		button := s.Of(s.Width(dip28), s.Height(dip28), s.Shrink(dip0), s.Padding(dip5), s.Radius(dip7))
		iconButton(iconCheck, v.tr(action), submit).Style(button, s.Background(inverse), s.TextColor(onInverse),
			s.Hover(s.Background(pair(hex424655, hexC3C6D7))), s.Pressed(s.Background(pair(hex191B23, hexCBDCFF)))).
			KeyShortcuts(ui.Cmd, ui.KeyEnter).Disabled(a.busy)
		iconButton(iconClose, v.tr(keyCancel), cancel).Style(button, s.Background(insetColor), hairline, s.BorderColor(menuEdge)).
			KeyShortcuts(noModifiers, ui.KeyEscape).Disabled(a.busy)
	})
}

func (a *categoryUI) confirmDelete(c store.Category, panel ui.Element) {
	v := a.v
	a.dialog(panel, keyDeleteCategory)
	ui.Text(func() string { return fmt.Sprintf(v.tr(keyDeleteCategoryHint)(), c.Name, a.count(c.ID)) }).Style(bodyStyle, s.LineHeight(dip1p5))
	line(func() {
		space()
		dialogActions(func() {
			ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { a.removing.Set(store.Category{}) }).Disabled(a.busy).AutoFocus()
		}, func() {
			ui.Button(v.tr(keyDeleteCategory)).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(a.busy).OnClick(func() { a.remove(c.ID) })
		})
	})
}

// Publish committed category changes immediately without waiting for the
// throttled metadata observer. Keep concurrent version and history updates.
func (a *categoryUI) publish(moves []store.CategoryMove, removed int64) {
	a.flight.Set(nil)
	a.revision.Add(revisionStep)
	byID := make(map[int64]int64, len(moves))
	for _, m := range moves {
		byID[m.EntryID] = m.To
	}
	cards := slices.Clone(a.v.cards.Peek())
	for i, c := range cards {
		if id, ok := byID[c.ID]; ok {
			cards[i].CategoryID = id
		} else if removed != unsetID && c.CategoryID == removed {
			cards[i].CategoryID = unsetID
		}
	}
	a.v.cards.Set(cards)
}

func (a *categoryUI) remove(id int64) {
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
		if index >= firstIndex {
			list = slices.Delete(list, index, index+indexStep)
		}
		a.list.Set(list)
		a.removing.Set(store.Category{})
		if v.page.Peek() == pageLibrary && (!a.narrow() || a.popup.Peek()) {
			target := allCategories
			if index >= firstIndex && len(list) > emptyCount {
				target = list[min(index, len(list)-lastIndexOffset)].ID
			}
			a.focusAfterRemove.Set(target)
		}
		a.offerRestore(deleted)
	}, nil)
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
			v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: fieldError, Title: title, Action: v.tr(keyAssetRetry)(), OnAction: undo, Timeout: categoriesSeconds8 * time.Second})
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
			if i < firstIndex {
				i = len(list)
			}
			a.list.Set(slices.Insert(list, i, c))
			a.publish(moves, unsetID)
		}, retry)
	}
	v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: statusSuccess, Title: fmt.Sprintf(v.tr(keyCategoryDeleted)(), c.Name), Action: v.tr(keyUndoMove)(), OnAction: undo, Timeout: categoriesSeconds8 * time.Second})
}

func (a *categoryUI) move(cards []library.Card, to int64, fromToolbar bool) {
	var moves []store.CategoryMove
	for _, c := range cards {
		if c.CategoryID != to {
			moves = append(moves, store.CategoryMove{EntryID: c.ID, From: c.CategoryID, To: to})
		}
	}
	if len(moves) == emptyCount {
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
		a.publish(moves, unsetID)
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
				v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: fieldError, Title: v.tr(keyCategoryFailed)(), Action: v.tr(keyAssetRetry)(), OnAction: undo, Timeout: categoriesSeconds8 * time.Second})
			}
			if a.busy.Peek() {
				retry(nil)
				return
			}
			a.write(func() error { return v.app.Library.MoveApps(v.ctx, reverse) }, func() { a.publish(reverse, unsetID) }, retry)
		}
		title := fmt.Sprintf(v.tr(keyCategoryMoved)(), a.name(to))
		if len(moves) > singleItem {
			title = fmt.Sprintf(v.tr(keyCategoryBatchMoved)(), len(moves), a.name(to))
		}
		v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: statusSuccess, Title: title, Timeout: categoriesSeconds5 * time.Second, Action: v.tr(keyUndoMove)(), OnAction: undo})
	}, nil)
}

func (a *categoryUI) finish() {
	a.flight.Set(nil)
	a.organizing.Set(false)
	a.clearSelection()
}

func (a *categoryUI) clearSelection() {
	a.pivot = unsetID
	clear(a.parked)
	a.selected.Clear()
}

func (a *categoryUI) toolbar(filtered func() []library.Card) {
	v := a.v
	ui.Shortcut(noModifiers, ui.KeyEscape, func() {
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
	ui.Row().Style(panelStyle, s.Background(navSelectionColor), s.Padding(dip5, dip12), s.Align(s.Center), s.Gap(dip12), s.Shrink(dip0)).Children(func() {
		ui.Icon(icons.Must(iconCheckboxCircle)).Style(s.Width(dip18), s.Height(dip18), s.TextColor(accentText))
		ui.Text(func() string { return fmt.Sprintf(v.tr(keySelectedApps)(), a.selected.Len()) }).Style(labelStyle, s.TextColor(accentText))
		space()
		ui.Button(v.tr(keySelectVisible)).Style(quietButtonStyle, labelStyle, s.Height(dip32), s.TextColor(accentText)).Disabled(func() bool {
			return a.busy.Get() || len(filtered()) == a.selected.Len()
		}).OnClick(func() {
			for _, c := range filtered() {
				a.selected.Add(c.ID)
			}
		})
		ui.Button(v.tr(keyClearSelection)).Style(quietButtonStyle, labelStyle, s.Height(dip32)).Disabled(func() bool {
			return a.busy.Get() || a.selected.Len() == emptyCount
		}).OnClick(a.clearSelection)
		open := ui.NewSignal(false)
		move := a.menuButton(v.tr(keyMoveToCategory), open, func(m *ui.MenuParts) {
			cards := selected()
			a.moveMenu(m, allCategories, cards)
		}).Style(s.MinWidth(dip168), s.Height(dip32), s.TextColor(accentText), s.BorderColor(accentText)).Disabled(func() bool { return a.busy.Get() || a.selected.Len() == emptyCount })
		mods := ui.Cmd | ui.Shift
		move.KeyShortcuts(mods, ui.KeyM).Tooltip(func() string { return v.tr(keyMoveToCategory)() + tripleSpace + ui.ShortcutText(mods, ui.KeyM) })
		ui.Shortcut(mods, ui.KeyM, func() {
			if v.page.Peek() == pageLibrary && !v.window.FocusTakesText() && a.selected.PeekLen() > emptyCount && !a.busy.Peek() {
				move.Focus()
				open.Set(true)
			}
		})
	})
}

func (a *categoryUI) cardMenu(m *ui.MenuParts, c library.Card) {
	v := a.v
	if a.organizing.Peek() {
		m.Close()
		return
	}
	menuAction(m, v.tr(keyAppDetails)(), iconInformation).OnClick(func() { v.inspecting.Set(appInspection{id: c.ID}) })
	menuAction(m, v.tr(keySeeVersions)(), iconHistory).Disabled(c.Problem == keyIdentityChanged).OnClick(func() { v.inspecting.Set(appInspection{id: c.ID, tab: keyReleaseAssets}) })
	toggle := func(action, icon string) {
		menuAction(m, v.tr(a.actionLabel(action))(), icon).OnClick(func() {
			v.changeApp(c.ID, action, nil)
		})
	}
	if c.Pinned {
		toggle(keyUnpinApp, iconStar)
	} else {
		toggle(keyPinApp, iconStar)
	}
	menuDivider(m)
	sub := m.Submenu()
	expanded := ui.NewSignal(false)
	menuRow(sub.Trigger, v.tr(keyMoveToCategory)(), iconFolderTransfer, s.Palette.TextMuted).Style(s.When(expanded, menuHighlight)).Children(func() {
		ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(s.Palette.TextMuted), s.Shrink(dip0))
	})
	sub.Popup(func(panel ui.Element) {
		expanded.Set(true)
		ui.OnCleanup(func() { expanded.Set(false) })
		scroll := ui.NewScrollState()
		trackOverlayScroll(glassMenuPanel(panel), ui.Vertical, scroll).Style(s.Overflow(s.Scroll))
		entries := a.moveMenu(sub, c.CategoryID, []library.Card{c})
		if a.openMoveFlyout != nil {
			a.moveFlyout(m, sub.Trigger, panel, scroll, entries)
		}
	}, ui.Placement{Side: ui.SideRight, Offset: moveMenuGap})
	if c.Tracking {
		toggle(keyStopTracking, keyPause)
	} else {
		toggle(keyResumeTracking, iconPlay)
	}
	ui.Show(func() bool { return v.showMarketSubmission(c.RepositoryID) }, func() {
		menuAction(m, v.tr(keyMarketSubmit)(), iconExternalLink).
			Disabled(func() bool { return a.submitting.Get() || c.Problem == keyIdentityChanged }).
			OnClick(func() { a.submitToMarket(c) })
	})
	menuDivider(m)
	menuDelete(m, v.tr(keyRemoveApp)()).OnClick(func() { v.inspecting.Set(appInspection{id: c.ID, remove: true}) })
}

func (a *categoryUI) selectCard(id int64, mods ui.Modifiers) {
	if a.adding.Peek() {
		return
	}
	a.organizing.Set(true)
	if mods&ui.Shift != noModifiers && a.pivot != unsetID {
		cards := a.filtered()
		from := slices.IndexFunc(cards, func(c library.Card) bool { return c.ID == a.pivot })
		to := slices.IndexFunc(cards, func(c library.Card) bool { return c.ID == id })
		if from >= firstIndex && to >= firstIndex {
			if mods&ui.Cmd == noModifiers {
				a.selected.Clear()
			}
			for _, c := range cards[min(from, to) : max(from, to)+indexStep] {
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
	ui.Row().IgnoreInput(true).AccessHidden(true).Style(rowStyle, s.Height(dip36), s.Justify(s.Center), s.Background(insetColor), s.Radius(dip10)).Children(func() {
		ui.Checkbox(checked, emptyString)
		ui.Text(label).Style(labelStyle, s.SingleLine(true), s.Shrink(flexUnit), s.MinWidth(dip0))
	})
}

// Keep the hit area and keyboard focus ring stationary during the wobble.
func (a *categoryUI) cardSelectionTarget(c library.Card) {
	chosen := func() bool { return a.selected.Has(c.ID) }
	label := func() string { return fmt.Sprintf(a.v.tr(keySelectApp)(), c.Name()) }
	ui.Button(emptyString).Label(label).Style(titleButtonStyle, s.Position(s.Absolute), s.Left(dip0), s.Top(dip0), s.Width(s.Fill), s.Height(s.Fill), s.Radius(dip20), s.Dynamic(func() s.Attr {
		if chosen() {
			return s.Of(hairline, s.BorderColor(accentText))
		}
		return s.Of()
	}), s.FocusVisible(hairline, s.BorderColor(s.Palette.Focus)), s.Pressed(s.Background(accentText.Alpha(ratio0p12))), s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(ratio0p15)))).AccessSelected(chosen).OnClick(func() { a.selectCard(c.ID, a.v.window.Modifiers()) })
}

const (
	addSymbol          = "+"
	categoriesSeconds5 = 5
	categoriesSeconds8 = 8
	enterSymbol        = "↵"

	primaryAction = 1
	revisionStep  = 1
)
