package ui

import (
	"fmt"
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	categoryRailWidth = 208
	categoryRailGap   = 14
	categoryMoreWidth = 30
)

func (a *categoryUI) narrow() bool { return a.v.layout.Get().width < 1000 }

func (a *categoryUI) compactNavigation() {
	trigger := ui.Button(emptyString).Label(a.v.tr(keyCategoryNav)).Style(controlStyle, s.Height(36), s.Width(180), s.Gap(8), s.Radius(10), s.Padding(0, 10)).Children(func() {
		ui.Icon(icons.Must(iconApps2)).Style(s.Width(16), s.Height(16), s.TextColor(accentText))
		ui.Text(func() string { return a.name(a.active.Get()) }).Style(flexible, s.SingleLine(true)).TooltipTruncated()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(15), s.Height(15))
	}).OnClick(func() { a.popup.Set(!a.popup.Peek()) })
	a.compactTrigger = trigger
	trigger.Style(a.arrivalStyle(allCategories))
	ui.Popover(trigger, a.popup, func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.Width(248), s.Height(func() float32 { return min(490, a.v.layout.Get().height-156) }))
		a.navigation()
	})
}

func (a *categoryUI) navigation() {
	v := a.v
	heading := func(key string, add bool) {
		ui.Row().Style(rowStyle, s.Height(30), s.Padding(0, 6, 0, 10), s.Shrink(0)).Children(func() {
			ui.Text(v.tr(key)).Style(captionStyle, s.FontWeight(s.Medium))
			if add {
				space()
				iconButton(iconAdd, v.tr(keyNewCategory), func() { a.startEdit(store.Category{}, a.choose) }).Style(s.Height(28), s.Width(28), s.Padding(5), s.TextColor(accentText)).Disabled(a.busy)
			}
		})
	}
	heading(keySmartViews, false)
	for _, c := range []store.Category{{ID: allCategories, Icon: iconApps2}, {ID: updatedApps, Icon: keyRefresh}, {ID: pinnedApps, Icon: iconStar}} {
		a.navItem(c)
	}
	ui.Box().Style(s.Height(float32(.5)), s.Width(s.Fill), s.Margin(9, 0, 6), s.Background(separatorColor), s.Shrink(0))
	heading(keyMyCategories, true)
	ui.Show(func() bool { e := a.edit.Get(); return e != nil && e.item.Peek().ID == 0 }, func() { a.editor(a.edit) })
	a.navItem(store.Category{Icon: iconBox3})
	// Keep each anchor mounted when an icon or color is saved.
	ids := func() []int64 {
		list := a.list.Get()
		result := make([]int64, len(list))
		for i, c := range list {
			result[i] = c.ID
		}
		return result
	}
	rows := ui.List(ids, func(id int64) int64 { return id }, func(id int64, row ui.ListRow) {
		ui.Show(func() bool { e := a.edit.Get(); return e != nil && e.item.Peek().ID == id }, func() { a.editor(a.edit) }, func() { a.navItem(store.Category{ID: id}) })
	}).EstimatedRowHeight(38).RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Reorder(func(rows []int, to int) {
		a.order(ui.MoveItems(a.list.Peek(), rows, to))
	}).Style(pageFill, s.Padding(0), s.Gap(0), s.Background(s.Transparent))
	if !a.narrow() {
		a.categoryRows = rows
		ui.OnCleanup(func() { a.categoryRows = nil })
	}
}

func (a *categoryUI) order(list []store.Category) {
	for i := range list {
		list[i].SortOrder = i
	}
	a.write(func() error { return a.v.app.Library.OrderCategories(a.v.ctx, list) }, func() { a.list.Set(list) }, nil)
}

func (a *categoryUI) categoryMenu(m *ui.MenuParts, c store.Category, showAppearance func()) {
	v := a.v
	list := a.list.Peek()
	i := slices.IndexFunc(list, func(item store.Category) bool { return item.ID == c.ID })
	if i < 0 {
		m.Close()
		return
	}
	rename := menuAction(m, v.tr(keyRenameCategory)(), iconEdit).OnClick(func() { a.startEdit(c, nil) })
	if runtime.GOOS != systemDarwin {
		rename.KeyShortcuts(0, ui.KeyF2).Children(func() {
			ui.Text(ui.ShortcutText(0, ui.KeyF2)).Style(captionStyle)
		})
	}
	menuAction(m, v.tr(keyCategoryAppearance)(), iconPalette).OnClick(showAppearance)
	menuDivider(m)
	step := func(key, icon string, to int) {
		menuAction(m, v.tr(key)(), icon).Disabled(to < 0 || to >= len(list)).OnClick(func() {
			next := slices.Clone(list)
			moveItem(next, i, to)
			a.order(next)
		})
	}
	step(keyCategoryUp, iconArrowUp, i-1)
	step(keyCategoryDown, iconArrowDown, i+1)
	menuDivider(m)
	menuDelete(m, v.tr(keyDeleteCategory)()).OnClick(func() {
		if a.count(c.ID) > 0 {
			a.removing.Set(c)
		} else {
			a.remove(c.ID, nil)
		}
	})
}

type appDrag struct {
	sourceID int64
	cards    []library.Card
	visible  []library.Card
	rows     []int
	opacity  *ui.Signal[float32]
}

func (a *categoryUI) dragCards(c library.Card) appDrag {
	d := appDrag{sourceID: c.ID, visible: a.filtered()}
	group := a.selected.PeekHas(c.ID)
	for i, item := range d.visible {
		if item.ID == c.ID || group && a.selected.PeekHas(item.ID) {
			d.cards = append(d.cards, item)
			d.rows = append(d.rows, i)
		}
	}
	return d
}

// MyGo keeps the grab point under the pointer. Fade the preview over the
// rail without changing its position or the drop target.
func (a *categoryUI) fadeDrag(d appDrag, at ui.Point) {
	if a.narrow() {
		d.opacity.Set(1)
		return
	}
	edge := a.v.layout.Peek().margin + categoryRailWidth
	t := min(1, max(0, (edge+categoryRailGap-at.X)/48))
	d.opacity.Set(1 - .7*t)
}

func (a *categoryUI) bindCardDrag(cell, panel, frame ui.Element, c library.Card, press *mygo.Point) {
	dragging := ui.NewSignal(false)
	opacity := ui.NewSignal(float32(1))
	var native *ui.Signal[bool]
	if desktopCardDrag && a.v.win != nil {
		native = ui.NewSignal(false)
		ui.Watch(dragging.Get, func(active, _ bool) {
			if active && *a.v.win != nil {
				a.previewCardDrag(c, panel.LayoutBounds(), *press, opacity, native)
			}
		})
	}
	panel.DragFrom(func() any {
		if a.busy.Peek() || a.narrow() && len(a.filtered()) < 2 {
			return nil
		}
		opacity.Set(1)
		d := a.dragCards(c)
		if len(d.rows) == 0 {
			return nil
		}
		d.opacity = opacity
		source := c.CategoryID
		for _, card := range d.cards {
			if card.CategoryID != source {
				source = allCategories
				break
			}
		}
		a.dragSource.Set(source)
		return d
	}).OnDragging(func(active bool) { dragging.Set(active); a.dragging.Set(active) })
	ui.OnCleanup(func() {
		if dragging.Peek() {
			a.dragging.Set(false)
		}
	})

	// MyGo copies the panel without its parent. Hide only the original.
	cell.Style(s.Dynamic(func() s.Attr {
		if dragging.Get() {
			return s.Opacity(0)
		}
		return s.Of()
	}))
	panel.Style(s.Dynamic(func() s.Attr {
		if dragging.Get() {
			if native != nil && native.Get() {
				return s.Opacity(0)
			}
			return s.Opacity(opacity.Get())
		}
		return s.Of()
	}))
	frame.Style(s.When(dragging.Get, s.Background(navSelectionColor), s.BorderColor(accentText))).Draw(func(p *ui.Painter, r ui.Rect) {
		// Reinforce the native translucent preview so text beneath it stays faint.
		if dragging.Peek() {
			p.Fill(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, navSelectionColor, 19)
		}
	})
}

func (a *categoryUI) navItem(c store.Category) {
	compact := a.narrow()
	selected := func() bool { return a.active.Get() == c.ID }
	hovered, focused, drop := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	menuOpen, appearanceOpen := ui.NewSignal(false), ui.NewSignal(false)
	showMore := func() bool { return menuOpen.Get() || hovered.Get() || focused.Get() }
	current := ui.NewMemo(func() store.Category {
		if c.ID > 0 {
			for _, item := range a.list.Get() {
				if item.ID == c.ID {
					return item
				}
			}
		}
		return c
	})
	label := func() string {
		if c.ID > 0 {
			return current.Get().Name
		}
		return a.name(c.ID)
	}
	ink := s.Dynamic(func() s.Attr {
		if selected() || drop.Get() {
			return s.TextColor(accentText)
		}
		return s.TextColor(s.Palette.Text)
	})
	item := ui.Row().OnHover(hovered.Set).Style(rowStyle, s.Height(36), s.Shrink(0), s.Margin(1, 0), s.Gap(0), s.Radius(10), s.Dynamic(func() s.Attr {
		switch {
		case a.dragging.Get() && (c.ID < 0 || c.ID == a.dragSource.Get() || a.busy.Get()):
			return s.Opacity(.55)
		case drop.Get():
			return s.Of(s.Background(navSelectionColor), hairline, s.BorderColor(accentText))
		case compact && hovered.Get():
			return menuHighlight
		case compact:
			return s.Of()
		case selected():
			return s.Background(navSelectionColor)
		case hovered.Get():
			return s.Background(s.Palette.SurfaceHover)
		}
		return s.Of()
	}))
	menu := func(m *ui.MenuParts) { a.categoryMenu(m, current.Peek(), func() { appearanceOpen.Set(true) }) }
	if c.ID > 0 {
		libraryMenu(ui.ContextMenuBase(item, ui.NewSignal(false)), menu)
	}
	if c.ID >= 0 {
		a.categoryAnchors[c.ID] = item
		ui.OnCleanup(func() {
			if a.categoryAnchors[c.ID] == item {
				delete(a.categoryAnchors, c.ID)
			}
		})
		item.Style(a.arrivalStyle(c.ID))
		item.OnDragMove(a.fadeDrag).OnDragOver(func(d appDrag, over bool) {
			drop.Set(over && !a.busy.Peek() && c.ID != a.dragSource.Peek())
		}).OnDrop(func(d appDrag, _ ui.Point) { a.move(d.cards, c.ID, false) })
	}
	item.Children(func() {
		left, right := float32(10), float32(8)
		if c.ID > 0 {
			ui.Box().Style(s.Width(32), s.Padding(0, 0, 0, 4), s.Shrink(0)).Children(func() { a.appearanceButton(appearanceOpen, current.Get, nil) })
			left = 4
		} else if !compact {
			// Match the menu slot without taking space out of the click target.
			right += categoryMoreWidth
		}
		button := ui.Button(emptyString).Label(label).AccessSelected(selected).Style(titleButtonStyle, flexible, s.Height(36), s.Padding(0, right, 0, left), s.Gap(9), s.Radius(10), ink)
		if c.ID != 0 {
			ui.Watch(a.focusAfterRemove.Get, func(id, _ int64) {
				if id == c.ID && a.v.page.Peek() == pageLibrary {
					a.focusAfterRemove.Set(0)
					button.Focus(ui.FocusOptions{PreventScroll: true})
				}
			})
		}
		if c.ID > 0 {
			if runtime.GOOS != systemDarwin {
				button.KeyShortcuts(0, ui.KeyF2)
			}
			button.OnKey(func(k ui.KeyEvent) bool {
				if k.Mods == 0 && (k.Key == ui.KeyF2 || (runtime.GOOS == systemDarwin && k.Key == ui.KeyEnter && selected())) {
					a.startEdit(current.Peek(), nil)
					return true
				}
				return false
			})
		}
		button.OnClick(func() { button.Focus(ui.FocusOptions{PreventScroll: true}); a.choose(c.ID) }).Children(func() {
			if c.ID <= 0 {
				ui.Icon(icons.Must(c.Icon)).Style(s.Width(17), s.Height(17), s.Shrink(0), s.Dynamic(func() s.Attr {
					if selected() || drop.Get() {
						return s.TextColor(accentText)
					}
					return s.TextColor(s.Palette.TextMuted)
				}))
			}
			ui.Text(label).Style(flexible, labelStyle, s.SingleLine(true), ink).TooltipTruncated()
			ui.Text(func() string { return fmt.Sprint(a.count(c.ID)) }).Style(captionStyle, s.Font(monospaceFont), s.Shrink(0), s.Dynamic(func() s.Attr {
				if selected() || drop.Get() {
					return s.TextColor(accentText)
				}
				return s.Of()
			}))
			if compact {
				// Keep counts and checks aligned while the more button appears between them.
				ui.Box().Style(s.Width(categoryMoreWidth+14), s.Shrink(0), s.Align(s.End)).Children(func() { ui.Show(selected, menuCheck) })
			}
		})
		if c.ID > 0 {
			slot := ui.Box().Style(s.Width(categoryMoreWidth), s.Height(28), s.Shrink(0))
			if compact {
				slot.Style(s.Position(s.Absolute), s.Right(25), s.Top(4))
			}
			slot.Children(func() {
				more := iconButton(iconMore, func() string { return fmt.Sprintf(a.v.tr(keyCategoryMore)(), current.Get().Name) }, nil).OnFocus(focused.Set).Style(
					s.Width(28), s.Height(28), s.Padding(6), s.Dynamic(func() s.Attr {
						if !showMore() {
							return s.Opacity(0)
						}
						return s.Of()
					}),
				).Disabled(a.busy)
				libraryMenu(more.MenuBase(menuOpen), menu, ui.Placement{Side: ui.SideBottom, Offset: 4})
			})
		}
	})
}
