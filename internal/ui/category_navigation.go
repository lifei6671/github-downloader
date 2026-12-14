package ui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	categoryRailWidth = 208
	categoryRailGap   = 14
)

func (a *categoryUI) narrow() bool { return a.v.layout.Get().width < 1000 }

func (a *categoryUI) compactNavigation() {
	trigger := ui.Button(emptyString).Label(a.v.tr(keyCategoryNav)).Style(controlStyle, s.Height(36), s.Width(180), s.Gap(8), s.Radius(10), s.Padding(0, 10)).Children(func() {
		ui.Icon(icons.Must(iconApps2)).Style(s.Width(16), s.Height(16), s.TextColor(accentText))
		ui.Text(func() string { return a.name(a.active.Get()) }).Style(flexible, s.SingleLine(true)).TooltipTruncated()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(15), s.Height(15))
	}).OnClick(func() { a.popup.Set(!a.popup.Peek()) })
	ui.Popover(trigger, a.popup, func(panel ui.Element) {
		panel.Style(s.Width(248), s.Height(func() float32 { return min(490, a.v.layout.Get().height-156) }), hairline, s.Padding(10), s.Gap(0), s.Background(s.Palette.Surface), s.Radius(16))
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
				iconButton(iconAdd, v.tr(keyNewCategory), func() { a.startEdit(store.Category{}, a.choose) }).Style(s.Height(26), s.Width(26), s.Padding(5), s.TextColor(accentText)).Disabled(a.busy)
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
	ui.List(ids, func(id int64) int64 { return id }, func(id int64, row ui.ListRow) {
		ui.Show(func() bool { e := a.edit.Get(); return e != nil && e.item.Peek().ID == id }, func() { a.editor(a.edit) }, func() { a.navItem(store.Category{ID: id}) })
	}).EstimatedRowHeight(38).RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Reorder(func(rows []int, to int) {
		a.order(ui.MoveItems(a.list.Peek(), rows, to))
	}).Style(pageFill, s.Padding(0), s.Gap(0), s.Background(s.Transparent))
}

func (a *categoryUI) order(list []store.Category) {
	for i := range list {
		list[i].SortOrder = i
	}
	a.write(func() error { return a.v.app.Library.OrderCategories(a.v.ctx, list) }, func() { a.list.Set(list) }, nil)
}

func (a *categoryUI) categoryMenu(m *ui.Menu, c store.Category, showAppearance func()) {
	v := a.v
	list := a.list.Peek()
	i := slices.IndexFunc(list, func(item store.Category) bool { return item.ID == c.ID })
	if i < 0 {
		return
	}
	m.Item(v.tr(keyRenameCategory)()).Icon(v.menuIcon(iconEdit)).OnClick(func() { a.startEdit(c, nil) })
	m.Item(v.tr(keyCategoryAppearance)()).Icon(v.menuIcon(iconPalette)).OnClick(showAppearance)
	m.Separator()
	step := func(key, icon string, to int) {
		m.Item(v.tr(key)()).Icon(v.menuIcon(icon)).Disabled(to < 0 || to >= len(list)).OnClick(func() {
			next := slices.Clone(list)
			moveItem(next, i, to)
			a.order(next)
		})
	}
	step(keyCategoryUp, iconArrowUp, i-1)
	step(keyCategoryDown, iconArrowDown, i+1)
	m.Separator()
	m.Item(v.tr(keyDeleteCategory)()).Icon(v.menuIcon(iconDeleteBin)).IconColor(s.Palette.Danger).OnClick(func() {
		if a.count(c.ID) > 0 {
			a.removing.Set(c)
		} else {
			a.remove(c.ID, nil)
		}
	})
}

type appDrag struct {
	cards []library.Card
	grabX float32
	shift *ui.Signal[float32]
}

func (a *categoryUI) dragCards(c library.Card) []library.Card {
	if !a.selected.PeekHas(c.ID) {
		return []library.Card{c}
	}
	var cards []library.Card
	for _, item := range a.v.cards.Peek() {
		if a.selected.PeekHas(item.ID) {
			cards = append(cards, item)
		}
	}
	return cards
}

// Follow the grab point across the grid, then keep the preview beside
// the rail so it never covers the category under the pointer.
func (a *categoryUI) positionDrag(d appDrag, at ui.Point) {
	left := a.v.layout.Peek().margin + categoryRailWidth + categoryRailGap
	d.shift.Set(float32(max(0, int(left+d.grabX-at.X+0.5))))
}

func (a *categoryUI) bindCardDrag(cell, panel ui.Element, c library.Card) {
	dragging := ui.NewSignal(false)
	shift := ui.NewSignal(float32(0))
	grabX := float32(-1)
	panel.OnPointerMove(func(x, _ float32) { grabX = x })
	panel.DragFrom(func() any {
		if a.narrow() || a.busy.Peek() {
			return nil
		}
		x := grabX
		if x < 0 {
			x = panel.Bounds().W / 2
		}
		shift.Set(0)
		return appDrag{cards: a.dragCards(c), grabX: x, shift: shift}
	}).OnDragging(dragging.Set)

	// MyGo copies the panel without its parent. Hide only the original.
	cell.Style(s.Dynamic(func() s.Attr {
		if dragging.Get() {
			return s.Opacity(0)
		}
		return s.Of()
	}))
	panel.Style(s.Dynamic(func() s.Attr {
		if dragging.Get() {
			return s.Of(s.X(shift.Get()), s.Background(navSelectionColor), s.BorderColor(accentText))
		}
		return s.Of()
	})).Draw(func(p *ui.Painter, r ui.Rect) {
		// Reinforce the native translucent preview so text beneath it stays faint.
		if dragging.Peek() {
			p.Fill(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, navSelectionColor, 19)
		}
	})
}

func (a *categoryUI) navItem(c store.Category) {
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
		case drop.Get():
			return s.Of(s.Background(navSelectionColor), hairline, s.BorderColor(accentText))
		case selected():
			return s.Background(navSelectionColor)
		case hovered.Get():
			return s.Background(s.Palette.SurfaceHover)
		}
		return s.Of()
	}))
	menu := func(m *ui.Menu) { a.categoryMenu(m, current.Peek(), func() { appearanceOpen.Set(true) }) }
	if c.ID > 0 {
		item.PopoverMenu(menu)
	}
	if c.ID >= 0 {
		item.OnDragMove(a.positionDrag).OnDragOver(func(d appDrag, over bool) {
			drop.Set(over && !a.busy.Peek() && slices.ContainsFunc(d.cards, func(card library.Card) bool { return card.CategoryID != c.ID }))
		}).OnDrop(func(d appDrag, _ ui.Point) { a.move(d.cards, c.ID) })
	}
	item.Children(func() {
		left := float32(10)
		if c.ID > 0 {
			ui.Box().Style(s.Width(32), s.Padding(0, 0, 0, 4), s.Shrink(0)).Children(func() { a.appearanceButton(appearanceOpen, current.Get, nil) })
			left = 4
		}
		ui.Button(emptyString).Label(label).Style(titleButtonStyle, flexible, s.Height(36), s.Padding(0, 8, 0, left), s.Gap(9), s.Radius(10), ink).OnClick(func() { a.choose(c.ID) }).Children(func() {
			if c.ID <= 0 {
				ui.Icon(icons.Must(c.Icon)).Style(s.Width(17), s.Height(17), s.Shrink(0), s.Dynamic(func() s.Attr {
					if selected() || drop.Get() {
						return s.TextColor(accentText)
					}
					return s.TextColor(s.Palette.TextMuted)
				}))
			}
			ui.Text(label).Style(flexible, labelStyle, s.SingleLine(true), ink).TooltipTruncated()
			ui.Text(func() string { return fmt.Sprint(a.count(c.ID)) }).Style(captionStyle, s.Shrink(0), s.Dynamic(func() s.Attr {
				if selected() || drop.Get() {
					return s.TextColor(accentText)
				}
				return s.Of()
			}))
		})
		if c.ID > 0 {
			iconButton(iconMore, func() string { return fmt.Sprintf(a.v.tr(keyCategoryMore)(), current.Get().Name) }, nil).OnFocus(focused.Set).Style(
				s.Dynamic(func() s.Attr {
					if showMore() {
						return s.Of(s.Width(25), s.Height(26), s.Padding(4), s.Margin(0, 4, 0, 0))
					}
					return s.Of(s.Width(0), s.Height(0), s.Padding(0), s.Opacity(0))
				}),
			).Disabled(a.busy).PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{Open: menuOpen, Placement: ui.Placement{Side: ui.SideBottom, Offset: 4}})
		}
	})
}
