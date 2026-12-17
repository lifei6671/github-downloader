package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/library"
)

// In custom order a favorite keeps its place instead of jumping to the top.
func (a *categoryUI) actionLabel(key string) string {
	if a.sortBy.Get() == keyByCustom {
		switch key {
		case keyPinApp:
			return keyFavoriteApp
		case keyUnpinApp:
			return keyUnfavoriteApp
		case keyAppPinned:
			return keyAppFavorited
		case keyAppUnpinned:
			return keyAppUnfavorited
		}
	}
	return key
}

// GridView.Reorder uses its own drag type. Keep appDrag so a card can
// cross the window edge and return to either the grid or a category.
type cardOrderPreview struct {
	items   *ui.Signal[[]library.Card]
	offsets map[int64]ui.AnimatedPose
}

func newCardOrderPreview() *cardOrderPreview {
	return &cardOrderPreview{items: ui.NewSignalFunc([]library.Card(nil), nil), offsets: make(map[int64]ui.AnimatedPose)}
}

func (p *cardOrderPreview) motion(id int64) s.Attr {
	anim := ui.Animation{Duration: motionMillis180 * time.Millisecond, Ease: ui.EaseOut}
	offset := ui.AnimatedPose{X: ui.NewAnimated(dip0, anim), Y: ui.NewAnimated(dip0, anim)}
	p.offsets[id] = offset
	ui.OnCleanup(func() {
		if p.offsets[id] == offset {
			delete(p.offsets, id)
		}
	})
	return ui.LivePose(offset)
}

// Rebase each mounted card onto its new slot, including any unfinished
// motion. The grid handles virtualization and the pointer owns the copy.
func (p *cardOrderPreview) show(d appDrag, next []library.Card, cols int, step float32) {
	before := p.items.Peek()
	if before == nil && next == nil {
		return
	}
	if before == nil {
		before = d.visible
	}
	after := next
	if after == nil {
		after = d.visible
	}
	from := make(map[int64]int, len(p.offsets))
	for i := range before {
		id := before[i].ID
		if _, mounted := p.offsets[id]; mounted {
			from[id] = i
		}
	}
	for j := range after {
		id := after[j].ID
		i, ok := from[id]
		if !ok || i == j || id == d.sourceID {
			continue
		}
		o := p.offsets[id]
		o.X.Jump(o.X.Peek() + float32(i%cols-j%cols)*step)
		o.Y.Jump(o.Y.Peek() + float32(i/cols-j/cols)*(appCellHeight+appCellGap))
		o.X.Set(dip0)
		o.Y.Set(dip0)
	}
	p.items.Set(next)
}

// Hit-test the original slots, never the moving cards. An item crossing
// the pointer must not send the preview back the other way.
func (d appDrag) insertion(at ui.Point, cols int, step float32) int {
	row := max(firstIndex, int((at.Y+appCellGap/centerDivisor)/appCellPitch))
	col := max(firstIndex, min(cols-lastIndexOffset, int((at.X+appCellGap/centerDivisor)/step)))
	cell := row*cols + col
	to := min(cell, len(d.visible))
	if cell < len(d.visible) {
		if d.visible[cell].ID == d.sourceID {
			return missingIndex
		}
		after := at.X >= float32(col)*step+(step-appCellGap)/centerDivisor
		if cols == singleColumn {
			after = at.Y >= float32(row*appCellPitch)+appCellHeight/centerDivisor
		}
		if after {
			to++
		}
	}
	// Dropping anywhere inside a contiguous selection keeps its order.
	first, end := d.rows[firstIndex], d.rows[len(d.rows)-lastIndexOffset]+indexStep
	if end-first == len(d.rows) && first <= to && to <= end {
		return missingIndex
	}
	return to
}

func (a *categoryUI) bindCardOrder(p *cardOrderPreview, scroll *ui.ScrollState, columns func() int, saved func([]int64)) {
	grid := a.grid
	var drag appDrag
	var pointer ui.Point
	last := missingIndex
	update := func(d appDrag, at ui.Point, over bool) {
		box := grid.LayoutBounds()
		cols := columns()
		step := (box.W - a.v.layout.Peek().margin + appCellGap) / float32(cols)
		to := missingIndex
		if over {
			to = d.insertion(ui.Point{X: at.X - box.X, Y: at.Y - box.Y + scroll.Y()}, cols, step)
		}
		if last == to {
			return
		}
		last = to
		var next []library.Card
		if to >= firstIndex {
			next = ui.MoveItems(d.visible, d.rows, to)
		}
		p.show(d, next, cols, step)
	}
	ui.Watch(scroll.Y, func(_, _ float32) {
		if drag.sourceID != unsetID {
			update(drag, pointer, true)
		}
	})
	grid.OnDragOver(func(d appDrag, over bool) {
		if !over {
			drag = appDrag{}
			update(d, pointer, false)
		}
	}).OnDragMove(func(d appDrag, at ui.Point) {
		d.opacity.Set(fullOpacity)
		drag, pointer = d, at
		update(d, at, true)
	}).OnDrop(func(d appDrag, at ui.Point) {
		// MyGo sends the leave before Drop. Keep the projected order until
		// the write completes so the cards never flash back to their origin.
		update(d, at, true)
		next := p.items.Peek()
		if next == nil {
			last = missingIndex
			return
		}
		ids := a.reorderedApps(next)
		v, order := a.v, a.sortBy.Peek()
		if len(ids) == emptyCount || v.app == nil || a.busy.Peek() {
			update(d, at, false)
			return
		}
		a.write(func() error { return v.app.Library.SaveAppOrder(v.ctx, ids) },
			func() {
				if a.sortBy.Peek() == order {
					saved(ids)
				} else {
					a.customOrder.Set(ids)
				}
				last = missingIndex
				p.items.Set(nil)
			}, func(error) {
				update(d, at, false)
				v.alert(v.tr(keyAppOrderFailed)())
			})
	})
}

func (a *categoryUI) reorderedApps(next []library.Card) []int64 {
	shown := make(map[int64]bool, len(next))
	for _, c := range next {
		shown[c.ID] = true
	}
	// Only replace slots in the current view. Keep hidden apps in their
	// previous custom positions, or in the starting sort on the first drag.
	order := library.Filter{Order: a.sortBy.Peek(), CustomOrder: a.customOrder.Peek()}
	if len(order.CustomOrder) != emptyCount {
		order.Order = keyByCustom
	}
	all := order.Apply(a.v.cards.Peek())
	ids := make([]int64, len(all))
	for i, c := range all {
		ids[i] = c.ID
		if shown[c.ID] {
			ids[i], next = next[firstIndex].ID, next[secondIndex:]
		}
	}
	if len(next) != emptyCount {
		return nil // an app was removed during the drag
	}
	return ids
}

const (
	singleColumn = 1
)
