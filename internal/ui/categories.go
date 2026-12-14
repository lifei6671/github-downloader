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
	item          *ui.Signal[store.Category]
	name, message *ui.Signal[string]
	choose        func(int64)
}

type categoryUI struct {
	revision                        atomic.Uint64
	v                               *desktopShell
	list                            *ui.Signal[[]store.Category]
	active                          *ui.Signal[int64]
	status                          *ui.Signal[string]
	popup, organizing, busy, adding *ui.Signal[bool]
	edit                            *ui.Signal[*categoryEdit]
	removing                        *ui.Signal[store.Category]
	selected                        *ui.Set[int64]
	counts                          func() map[int64]int
}

func (v *desktopShell) initCategories() {
	v.categories = categoryUI{v: v, list: ui.NewSignalFunc([]store.Category{}, nil), active: ui.NewSignal(allCategories), status: ui.NewSignal(keyLibraryAll),
		popup: ui.NewSignal(false), organizing: ui.NewSignal(false), busy: ui.NewSignal(false), adding: ui.NewSignal(false),
		edit: ui.NewSignal[*categoryEdit](nil), removing: ui.NewSignal(store.Category{}), selected: ui.NewSet[int64]()}
	a := &v.categories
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
	ui.Watch(v.page.Get, func(page, _ string) {
		if page != pageLibrary {
			a.finish()
			a.popup.Set(false)
			a.edit.Set(nil)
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
	for _, c := range a.list.Get() {
		if c.ID == id {
			return c.Name
		}
	}
	return a.v.tr(keyUncategorized)()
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
		m.Item(c.Name).Icon(a.v.menuIcon(categorySymbol(c.Icon))).IconColor(categoryInk(c.Color)).Checked(current == c.ID).OnClick(func() { choose(c.ID) })
	}
	m.Separator()
	m.Item(a.v.tr(keyNewCategory)()).Icon(a.v.menuIcon(iconFolderAdd)).OnClick(create)
}

func (a *categoryUI) moveMenu(m *ui.Menu, current int64, cards []library.Card) {
	move := func(id int64) { a.move(cards, id) }
	a.menu(m, current, move, func() { a.startEdit(store.Category{}, move) })
}

// Inside a dialog, create a category in the picker itself, keeping the
// repository input and the selected application mounted.
func (a *categoryUI) picker(current func() int64, choose func(int64), width float32, disabled func() bool, edit *ui.Signal[*categoryEdit]) {
	ui.Column().Style(s.Width(width)).Children(func() {
		ui.Show(func() bool { return edit.Get() != nil }, func() { a.editor(edit) }, func() {
			a.menuButton(func() string { return a.name(current()) }, func(m *ui.Menu) {
				a.menu(m, current(), choose, func() { edit.Set(newCategoryEdit(store.Category{}, choose)) })
			}).Style(s.Width(s.Fill)).Disabled(disabled)
		})
	})
}

func (a *categoryUI) menuButton(label func() string, menu func(*ui.Menu)) ui.Element {
	b := ui.Button(emptyString).Label(label).Style(controlStyle, hairline, s.Background(panelColor), s.Height(36), s.Radius(10), s.Padding(0, 12), s.Gap(8), s.Shrink(0)).Children(func() {
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(12), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
		space()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted), s.Shrink(0))
	})
	b.PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{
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
		return
	}
	a.edit.Set(newCategoryEdit(c, choose))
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
		done(c)
	}, failure)
}

func (a *categoryUI) editor(state *ui.Signal[*categoryEdit]) {
	v := a.v
	e := state.Peek()
	ui.Watch(e.name.Get, func(_, _ string) { e.message.Set(emptyString) })
	cancel := func() { state.Set(nil) }
	submit := func() {
		c := e.item.Peek()
		c.Name = strings.TrimSpace(e.name.Peek())
		if c.Name == emptyString {
			e.message.Set(keyCategoryBlank)
			return
		}
		if utf8.RuneCountInString(c.Name) > library.MaxCategoryNameLength {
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
			input := ui.TextInput(e.name).Placeholder(v.tr(keyCategoryName)).OnSubmit(submit).OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					cancel()
					return true
				}
				return false
			})
			if e.item.Peek().ID != 0 {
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
		ui.Show(func() bool { return e.message.Get() != emptyString }, func() {
			ui.Text(func() string { return v.tr(e.message.Get())() }).Style(captionStyle, s.TextColor(s.Palette.Danger), s.Width(s.Fill))
		})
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
		ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { a.removing.Set(store.Category{}) }).AutoFocus()
		ui.Button(v.tr(keyDeleteCategory)).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(a.busy).OnClick(func() { a.remove(c.ID, func(error) { failed.Set(true) }) })
	})
}

// Publish committed category changes immediately without waiting for the
// throttled metadata observer. Keep concurrent version and history updates.
func (a *categoryUI) publish(moves []store.CategoryMove, removed int64) {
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
	a.write(func() error { return v.app.Library.DeleteCategory(v.ctx, id) }, func() {
		a.publish(nil, id)
		if a.active.Peek() == id {
			a.choose(allCategories)
		}
		a.list.Set(slices.DeleteFunc(slices.Clone(a.list.Peek()), func(c store.Category) bool { return c.ID == id }))
		a.removing.Set(store.Category{})
		v.window.CloseToast(keyCategoryMoved)
	}, failure)
}

func (a *categoryUI) move(cards []library.Card, to int64) {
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
	a.write(func() error { return v.app.Library.MoveApps(v.ctx, moves) }, func() {
		a.publish(moves, 0)
		a.selected.Clear()
		v.window.AddToast(ui.Toast{ID: keyCategoryMoved, Type: statusSuccess, Title: fmt.Sprintf(v.tr(keyCategoryMoved)(), a.name(to)), Timeout: 5 * time.Second,
			Action: v.tr(keyUndoMove)(), OnAction: func() {
				for i, m := range moves {
					moves[i].From, moves[i].To = m.To, m.From
				}
				a.write(func() error { return v.app.Library.MoveApps(v.ctx, moves) }, func() { a.publish(moves, 0) }, nil)
			}})
	}, nil)
}

func (a *categoryUI) finish() {
	a.organizing.Set(false)
	a.selected.Clear()
}

func (a *categoryUI) toolbar(filtered func() []library.Card) {
	v := a.v
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.edit.Peek() != nil {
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
	ui.Row().Style(surfaceStyle, s.Background(s.Palette.Surface), s.Attach(s.AnchorBottom, s.AnchorBottom), s.Bottom(10), s.Padding(8, 12), s.Align(s.Center), s.Gap(14), s.Radius(18), s.ZIndex(3), s.Shadow(s.BoxShadow{Y: 5, Blur: 20, Color: pair(hex15203B24, hex00000050)})).Children(func() {
		all := func() bool { return len(filtered()) > 0 && len(filtered()) == a.selected.Len() }
		ui.Button(func() string {
			if all() {
				return v.tr(keyClearVisible)()
			}
			return v.tr(keySelectVisible)()
		}).Style(quietButtonStyle, labelStyle, s.Height(32), s.TextColor(accentText)).Disabled(func() bool { return len(filtered()) == 0 }).OnClick(func() {
			if all() {
				a.selected.Clear()
				return
			}
			for _, c := range filtered() {
				a.selected.Add(c.ID)
			}
		})
		ui.Text(func() string { return fmt.Sprintf(v.tr(keySelectedApps)(), a.selected.Len()) }).Style(labelStyle)
		a.menuButton(v.tr(keyMoveToCategory), func(m *ui.Menu) {
			cards := selected()
			a.moveMenu(m, allCategories, cards)
		}).Style(s.MinWidth(146), s.Height(32)).Disabled(func() bool { return a.busy.Get() || a.selected.Len() == 0 })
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
			v.work(func() {
				if err := v.app.Library.Change(v.ctx, c.ID, action); err != nil {
					v.report(err)
				} else if action == keyResumeTracking {
					v.app.Wake()
				}
			})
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

func (a *categoryUI) cardSelection(c library.Card) {
	chosen := func() bool { return a.selected.Has(c.ID) }
	checked := ui.NewSignal(chosen())
	ui.Watch(chosen, func(now, _ bool) { checked.Set(now) })
	label := func() string { return fmt.Sprintf(a.v.tr(keySelectApp)(), c.Name()) }
	ui.Row().IgnoreInput(true).Style(rowStyle, s.Height(36), s.Justify(s.Center), s.Background(insetColor), s.Radius(10)).Children(func() {
		ui.Checkbox(checked, emptyString)
		ui.Text(label).Style(labelStyle, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	})
	ui.Button(emptyString).Label(label).Style(titleButtonStyle, s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Radius(20), s.Dynamic(func() s.Attr {
		if chosen() {
			return s.Of(hairline, s.BorderColor(accentText))
		}
		return s.Of()
	})).OnClick(func() { a.selected.Toggle(c.ID) })
}
