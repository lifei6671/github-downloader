package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	scrollTrack      = dip12
	scrollTrackAlpha = .04
	menuThumbLimit   = ratio0p75
	// Radix Slate 12, light and dark.
	scrollInkLight = "#1C2024"
	scrollInkDark  = "#EDEEF0"
)

var scrollInk = pair(scrollInkLight, scrollInkDark)

// Move the overlay track into the parent's right padding. Reserve the entire
// hit area even in narrow panels and keep it stable when the thumb hides.
var insetScrollStyle = s.Of(s.AlignSelf(s.Stretch), s.MarginRight(-scrollTrack), s.PaddingRight(scrollTrack))

func scrollbarStyle(t *ui.Theme, expanded bool) ui.ScrollbarStyle {
	ink := t.Resolve(scrollInk)
	st := ui.ScrollbarStyle{TrackWidth: scrollTrack, ThumbWidth: dip3, MinLength: dip24,
		Thumb: ink.Alpha(ratio0p25), Active: ink.Alpha(ratio0p46)}
	if expanded {
		// MyGo adds another 2 DIP while dragging.
		st.ThumbWidth = dip4
		st.Thumb = ink.Alpha(ratio0p32)
		st.Track = ink.Alpha(scrollTrackAlpha)
	}
	return st
}

func scrollView() ui.Element {
	return verticalScroll(ui.ScrollView())
}

// MyGo shows the bar over the viewport and throughout a captured drag.
// Pointer moves pause during native dragging. Keep the last width even if
// hover is lost during layout, and update it on release inside the view.
func verticalScroll(el ui.Element) ui.Element {
	c := ui.Current()
	edge := ui.NewSignal(false)
	update := func(x, _ float32) {
		edge.Set(x >= el.LayoutBounds().W-scrollTrack)
	}
	el.OnPointerMove(update).ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp {
			update(ev.X, ev.Y)
		}
	})
	ui.Effect(func() {
		el.ScrollbarStyle(scrollbarStyle(c.Theme(), edge.Get()))
	})
	return el
}

func menuScroll(el ui.Element) ui.Element {
	return overlayScroll(el, ui.Vertical)
}

func horizontalScroll(el ui.Element) ui.Element {
	return overlayScroll(el.Style(s.Overflow(s.ScrollX)), ui.Horizontal)
}

// A menu needs a shorter thumb than the default when only a row or two
// overflow. Keep the real scroll range, scaling the two lengths together
// so MyGo's Thumb, OffsetAt and Painter all use the same geometry.
func overlayBar(box ui.Rect, axis ui.Orientation, offset, reach float32, st ui.ScrollbarStyle) ui.Scrollbar {
	view := box.W
	if axis == ui.Vertical {
		view = min(box.H, reach*menuThumbLimit/(flexUnit-menuThumbLimit))
	}
	return ui.Scrollbar{Box: box, Horizontal: axis == ui.Horizontal, View: view, Content: view + reach, Offset: offset, Style: st}
}

// A parent can scroll without changing the horizontal offset. Reading
// Shown from Place lets MyGo invalidate the cached drawing on clip changes.
type bottomBar struct{ layer ui.Element }

func (b bottomBar) ContentSize() (float32, float32) { return dip0, dip0 }
func (b bottomBar) Place(_, _ float32) {
	b.layer.Shown()
	b.layer.Repaint()
}

func overlayScroll(el ui.Element, axis ui.Orientation) ui.Element {
	return trackOverlayScroll(el, axis, ui.NewScrollState())
}

func trackOverlayScroll(el ui.Element, axis ui.Orientation, state *ui.ScrollState) ui.Element {
	c := ui.Current()
	inside := ui.NewSignal(false)
	el.TrackScroll(state).Scrollbars(false).OnHover(inside.Set)
	offset, reach := state.Y, state.MaxY
	if axis == ui.Horizontal {
		offset, reach = state.X, state.MaxX
	}
	el.Children(func() {
		// The absolute hit surface moves back by the content offset. It
		// takes no layout space and passes all other hits through to rows.
		layer := ui.Box().AccessHidden(true).Style(s.Position(s.Absolute), s.ZIndex(dip1),
			s.Left(dip0), s.Right(dip0), s.Top(dip0), s.Bottom(dip0),
			s.Dynamic(func() s.Attr { return s.Translate(state.X(), state.Y()) }))
		if axis == ui.Horizontal {
			layer.Placer(bottomBar{layer})
		}
		hover, drag := ui.NewSignal(false), ui.NewSignal(false)
		bar := func(r ui.Rect) ui.Scrollbar {
			if axis == ui.Horizontal {
				shown := el.Shown()
				r.H = shown.Y + shown.H
			}
			return overlayBar(r, axis, offset(), reach(), scrollbarStyle(c.Theme(), hover.Get() || drag.Get()))
		}
		ui.Effect(func() {
			inside.Get()
			hover.Get()
			drag.Get()
			reach()
			layer.Repaint()
		})
		layer.HitTest(func(x, y float32, r ui.Rect) bool {
			b := bar(r)
			if !b.Scrolls() {
				return false
			}
			if b.Horizontal {
				return y >= r.Y+b.Box.H-scrollTrack
			}
			return x >= r.X+r.W-scrollTrack
		}).OnHover(hover.Set).Draw(func(p *ui.Painter, r ui.Rect) {
			if inside.Peek() || drag.Peek() {
				p.Scrollbar(bar(r), ui.ScrollbarState{Hovered: hover.Peek(), Dragging: drag.Peek()})
			}
		})
		var grab float32
		layer.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerRelease || ev.Kind == ui.PointerCancel {
				drag.Set(false)
				return
			}
			if ev.Button != primaryPointerButton {
				return
			}
			b := bar(layer.Bounds())
			at, page := ev.Window.Y, b.Box.H
			if b.Horizontal {
				at, page = ev.Window.X, b.Box.W
			}
			to := func(value float32) {
				if b.Horizontal {
					state.ScrollTo(value, dip0)
				} else {
					state.ScrollTo(dip0, value)
				}
			}
			if ev.Kind == ui.PointerPress {
				start, length := b.Thumb()
				switch {
				case at < start:
					to(b.Offset - page)
				case at > start+length:
					to(b.Offset + page)
				default:
					grab = at - start
					drag.Set(true)
				}
			} else if drag.Peek() {
				to(b.OffsetAt(at - grab))
			}
		})
	})
	return el
}
