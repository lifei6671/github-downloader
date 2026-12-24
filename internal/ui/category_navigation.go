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
	categoryRailWidth  = 208
	categoryRailGap    = 14
	categoryMoreWidth  = 30
	categoryItemHeight = 36
	compactSmartHeight = 28
	compactSmartMargin = 0
)

func (a *categoryUI) narrow() bool { return a.v.layout.Get().width < dip1000 }

func (a *categoryUI) compactNavigation() {
	trigger := ui.Button(emptyString).Label(a.v.tr(keyCategoryNav)).Style(controlStyle, s.Height(dip36), s.Width(dip180), s.Gap(dip8), s.Radius(dip10), s.Padding(dip0, dip10)).Children(func() {
		ui.Icon(icons.Must(iconApps2)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(accentText))
		ui.Text(func() string { return a.name(a.active.Get()) }).Style(flexible, s.SingleLine(true)).TooltipTruncated()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip15), s.Height(dip15))
	}).OnClick(func() { a.popup.Set(!a.popup.Peek()) })
	a.compactTrigger = trigger
	trigger.Style(a.arrivalStyle(allCategories))
	ui.Popover(trigger, a.popup, func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.PaddingRight(scrollTrack), s.Width(dip248), s.Height(func() float32 { return min(dip490, a.v.layout.Get().height-dip156) }))
		a.navigation()
	})
}

func (a *categoryUI) navigation() {
	v := a.v
	heading := func(key string, add bool) {
		ui.Row().Style(rowStyle, s.Height(dip30), s.Padding(dip0, dip6, dip0, dip10), s.Shrink(dip0)).Children(func() {
			ui.Text(v.tr(key)).Style(captionStyle, s.FontWeight(s.Medium))
			if add {
				space()
				iconButton(iconAdd, v.tr(keyNewCategory), func() { a.startEdit(store.Category{}, a.choose) }).Style(s.Height(dip28), s.Width(dip28), s.Padding(dip5), s.TextColor(accentText)).Disabled(a.busy)
			}
		})
	}
	heading(keySmartViews, false)
	for _, c := range []store.Category{{ID: allCategories, Icon: iconApps2}, {ID: updatedApps, Icon: keyRefresh}, {ID: pinnedApps, Icon: iconStar}, {ID: subscribedApps, Icon: keyDownload}} {
		a.navItem(c)
	}
	ui.Box().Style(s.Height(float32(ratio0p5)), s.Width(s.Fill), s.Margin(dip9, dip0, dip6), s.Background(separatorColor), s.Shrink(dip0))
	heading(keyMyCategories, true)
	ui.Show(func() bool { e := a.edit.Get(); return e != nil && e.item.Peek().ID == unsetID }, func() { a.editor(a.edit) })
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
	}).EstimatedRowHeight(dip38).RowStyle(s.Of(s.Padding(dip0), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Reorder(func(rows []int, to int) {
		a.order(ui.MoveItems(a.list.Peek(), rows, to))
	}).Style(flexible, s.Padding(dip0), insetScrollStyle, s.Gap(dip0), s.Background(s.Transparent))
	verticalScroll(rows.Element)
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
	if i < firstIndex {
		m.Close()
		return
	}
	rename := menuAction(m, v.tr(keyRenameCategory)(), iconEdit).OnClick(func() { a.startEdit(c, nil) })
	if runtime.GOOS != systemDarwin {
		rename.KeyShortcuts(noModifiers, ui.KeyF2).Children(func() {
			ui.Text(ui.ShortcutText(noModifiers, ui.KeyF2)).Style(captionStyle)
		})
	}
	menuAction(m, v.tr(keyCategoryAppearance)(), iconPalette).OnClick(showAppearance)
	menuDivider(m)
	step := func(key, icon string, to int) {
		menuAction(m, v.tr(key)(), icon).Disabled(to < firstIndex || to >= len(list)).OnClick(func() {
			next := slices.Clone(list)
			moveItem(next, i, to)
			a.order(next)
		})
	}
	step(keyCategoryUp, iconArrowUp, i-indexStep)
	step(keyCategoryDown, iconArrowDown, i+indexStep)
	menuDivider(m)
	menuDelete(m, v.tr(keyDeleteCategory)()).OnClick(func() {
		if a.count(c.ID) > emptyCount {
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
		d.opacity.Set(fullOpacity)
		return
	}
	edge := a.v.layout.Peek().margin + categoryRailWidth
	t := min(fullProgress, max(noProgress, (edge+categoryRailGap-at.X)/dip48))
	d.opacity.Set(fullOpacity - ratio0p7*t)
}

func (a *categoryUI) bindCardDrag(cell, panel, frame ui.Element, c library.Card, press *mygo.Point) {
	dragging := ui.NewSignal(false)
	opacity := ui.NewSignal(float32(fullOpacity))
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
		if a.busy.Peek() || a.narrow() && len(a.filtered()) < bindCardDragCount2 {
			return nil
		}
		opacity.Set(fullOpacity)
		d := a.dragCards(c)
		if len(d.rows) == emptyCount {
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
			return s.Opacity(dip0)
		}
		return s.Of()
	}))
	panel.Style(s.Dynamic(func() s.Attr {
		if dragging.Get() {
			if native != nil && native.Get() {
				return s.Opacity(dip0)
			}
			return s.Opacity(opacity.Get())
		}
		return s.Of()
	}))
	frame.Style(s.When(dragging.Get, s.Background(navSelectionColor), s.BorderColor(accentText))).Draw(func(p *ui.Painter, r ui.Rect) {
		// Reinforce the native translucent preview so text beneath it stays faint.
		if dragging.Peek() {
			p.Fill(ui.Rect{X: r.X + dip1, Y: r.Y + dip1, W: r.W - dip2, H: r.H - dip2}, navSelectionColor, dip19)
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
		if c.ID > unsetID {
			for _, item := range a.list.Get() {
				if item.ID == c.ID {
					return item
				}
			}
		}
		return c
	})
	label := func() string {
		if c.ID > unsetID {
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
	height := float32(categoryItemHeight)
	if compact && c.ID < uncategorizedID {
		height = compactSmartHeight
	}
	item := ui.Row().OnHover(hovered.Set).Style(rowStyle, s.Height(height), s.Shrink(dip0), s.Margin(dip1, dip0), s.Gap(dip0), s.Radius(dip10), s.Dynamic(func() s.Attr {
		switch {
		case a.dragging.Get() && (c.ID < unsetID || c.ID == a.dragSource.Get() || a.busy.Get()):
			return s.Opacity(ratio0p55)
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
	if compact && c.ID < uncategorizedID {
		item.Style(s.Margin(compactSmartMargin))
	}
	menu := func(m *ui.MenuParts) { a.categoryMenu(m, current.Peek(), func() { appearanceOpen.Set(true) }) }
	if c.ID > unsetID {
		libraryMenu(ui.ContextMenuBase(item, ui.NewSignal(false)), menu)
	}
	if c.ID >= unsetID {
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
		left, right := float32(dip10), float32(dip8)
		if c.ID > unsetID {
			ui.Box().Style(s.Width(dip32), s.Padding(dip0, dip0, dip0, dip4), s.Shrink(dip0)).Children(func() { a.appearanceButton(appearanceOpen, current.Get, nil) })
			left = dip4
		} else if !compact {
			// Match the menu slot without taking space out of the click target.
			right += categoryMoreWidth
		}
		button := ui.Button(emptyString).Label(label).AccessSelected(selected).Style(titleButtonStyle, flexible, s.Height(height), s.Padding(dip0, right, dip0, left), s.Gap(dip9), s.Radius(dip10), ink)
		if c.ID != unsetID {
			ui.Watch(a.focusAfterRemove.Get, func(id, _ int64) {
				if id == c.ID && a.v.page.Peek() == pageLibrary {
					a.focusAfterRemove.Set(uncategorizedID)
					button.Focus(ui.FocusOptions{PreventScroll: true})
				}
			})
		}
		if c.ID > unsetID {
			if runtime.GOOS != systemDarwin {
				button.KeyShortcuts(noModifiers, ui.KeyF2)
			}
			button.OnKey(func(k ui.KeyEvent) bool {
				if k.Mods == noModifiers && (k.Key == ui.KeyF2 || (runtime.GOOS == systemDarwin && k.Key == ui.KeyEnter && selected())) {
					a.startEdit(current.Peek(), nil)
					return true
				}
				return false
			})
		}
		button.OnClick(func() { button.Focus(ui.FocusOptions{PreventScroll: true}); a.choose(c.ID) }).Children(func() {
			if c.ID <= unsetID {
				ui.Icon(icons.Must(c.Icon)).Style(s.Width(dip17), s.Height(dip17), s.Shrink(dip0), s.Dynamic(func() s.Attr {
					if selected() || drop.Get() {
						return s.TextColor(accentText)
					}
					return s.TextColor(s.Palette.TextMuted)
				}))
			}
			ui.Text(label).Style(flexible, labelStyle, s.SingleLine(true), ink).TooltipTruncated()
			ui.Text(func() string { return fmt.Sprint(a.count(c.ID)) }).Style(captionStyle, s.Font(monospaceFont), s.Shrink(dip0), s.Dynamic(func() s.Attr {
				if selected() || drop.Get() {
					return s.TextColor(accentText)
				}
				return s.Of()
			}))
			if compact {
				// Keep counts and checks aligned while the more button appears between them.
				ui.Box().Style(s.Width(categoryMoreWidth+dip14), s.Shrink(dip0), s.Align(s.End)).Children(func() { ui.Show(selected, menuCheck) })
			}
		})
		if c.ID > unsetID {
			slot := ui.Box().Style(s.Width(categoryMoreWidth), s.Height(dip28), s.Shrink(dip0))
			if compact {
				slot.Style(s.Position(s.Absolute), s.Right(dip25), s.Top(dip4))
			}
			slot.Children(func() {
				more := iconButton(iconMore, func() string { return fmt.Sprintf(a.v.tr(keyCategoryMore)(), current.Get().Name) }, nil).OnFocus(focused.Set).Style(
					s.Width(dip28), s.Height(dip28), s.Padding(dip6), s.Dynamic(func() s.Attr {
						if !showMore() {
							return s.Opacity(dip0)
						}
						return s.Of()
					}),
				).Disabled(a.busy)
				libraryMenu(more.MenuBase(menuOpen), menu, ui.Placement{Side: ui.SideBottom, Offset: dip4})
			})
		}
	})
}

const (
	bindCardDragCount2 = 2
)
