package ui

import (
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	flightDuration  = 390 * time.Millisecond
	landingDuration = 200 * time.Millisecond
)

type movingCard struct {
	card  library.Card
	icon  *ui.Bitmap
	box   ui.Rect
	scale float32
	delay time.Duration
}

type flightFrame struct {
	elapsed time.Duration
	target  ui.Point
}

type categoryFlight struct {
	to, from       int64
	search, status string
	target         library.Target
	size           ui.Size
	cards          map[int64]movingCard
	lastArrival    time.Duration
	frame          *ui.Signal[flightFrame]
}

func (f *categoryFlight) matches(a *categoryUI) bool {
	return a.active.Peek() == f.from && a.v.viewport.Get() == f.size &&
		a.search.Peek() == f.search && a.status.Peek() == f.status && a.target() == f.target
}

func (a *categoryUI) canFly() bool {
	return a.organizing.Peek() && a.v.page.Peek() == pageLibrary &&
		a.v.window.WindowActive().Get() && !a.v.window.Preferences().ReduceMotion
}

// Take geometry and already-loaded art before the grid applies the committed
// move. Neither the overlay nor the frame clock owns a database operation.
func (a *categoryUI) captureFlight(cards []library.Card, to int64) *categoryFlight {
	if !a.canFly() {
		return nil
	}
	f := &categoryFlight{to: to, from: a.active.Peek(), size: a.v.viewport.Get(),
		search: a.search.Peek(), status: a.status.Peek(), target: a.target(),
		cards: make(map[int64]movingCard), frame: ui.NewSignal(flightFrame{})}
	for _, c := range cards {
		el := a.cardAnchors[c.ID]
		if c.CategoryID == to || !el.Valid() {
			continue
		}
		box, visible := el.Bounds(), el.Shown()
		if box.Empty() || visible.Empty() {
			continue
		}
		// Start a partly clipped card inside the grid, not over the toolbar.
		scale := min(fullProgress, visible.H/box.H, visible.W/box.W)
		box.X += visible.Center().X - box.W/centerDivisor
		box.Y += visible.Center().Y - box.H/centerDivisor
		delay := min(time.Duration(len(f.cards))*delayMillis44*time.Millisecond, delayMillis160*time.Millisecond)
		m := movingCard{card: c, box: box, scale: scale, delay: delay}
		if lease := a.v.artUsers[c.ID]; lease != nil {
			m.icon = lease.image.Peek()
		}
		f.cards[c.ID] = m
		f.lastArrival = delay + flightDuration
	}
	if len(f.cards) == emptyCount {
		return nil
	}
	return f
}

// The watch owning this overlay also disposes its one frame loop on undo,
// replacement by another move, or completion.
func (a *categoryUI) playFlight(f *categoryFlight) {
	if a.narrow() {
		a.popup.Set(false)
	} else if f.to > firstIndex && a.categoryRows != nil && a.categoryAnchors[f.to].Shown().H < dip36 {
		if i := slices.IndexFunc(a.list.Peek(), func(c store.Category) bool { return c.ID == f.to }); i >= firstIndex {
			a.categoryRows.ScrollTo(i, dip0)
		}
	}
	all := f.from == allCategories && f.status == keyLibraryAll
	ui.Overlay(func() {
		for _, m := range f.cards {
			progress := func() float32 { return m.progress(f.frame.Get().elapsed) }
			ui.Box().IgnoreInput(true).AccessHidden(true).Style(
				s.Position(s.Absolute), s.Left(m.box.X), s.Top(m.box.Y), s.Width(m.box.W), s.Height(m.box.H),
				surfaceStyle, s.BorderColor(accentText), s.ZIndex(int(m.delay/time.Millisecond)),
				ui.LivePose(func() s.Transform { return m.pose(progress(), f.frame.Get().target) }),
				ui.LiveOpacity(func() float32 { return min(fullProgress, (fullProgress-progress())*fadeOutRate) }),
			).Children(func() {
				a.v.cardContent(m.card, func() bool { return all }, s.Of(), &m)
			})
		}
		// A short pulse on the destination icon leaves the row text stationary.
		landing := func() float32 {
			return max(noProgress, float32(f.frame.Get().elapsed-f.lastArrival)/float32(landingDuration))
		}
		ui.Box().IgnoreInput(true).AccessHidden(true).Style(
			s.Position(s.Absolute), s.Left(-dip18), s.Top(-dip18), s.Width(dip36), s.Height(dip36), s.Radius(dip18), s.Background(accentText),
			ui.LivePose(func() s.Transform {
				p := f.frame.Get().target
				return s.Transform{X: p.X, Y: p.Y, Scale: ratio0p32 + ratio0p68*ui.EaseOut(landing())}
			}),
			ui.LiveOpacity(func() float32 { return ratio0p32 * float32(math.Sin(math.Pi*float64(landing()))) }),
		)
	})
	var elapsed time.Duration
	ui.OnFrame(func(frame ui.Frame) bool {
		elapsed += frame.Delta
		if !a.canFly() || !f.matches(a) || elapsed >= f.lastArrival+landingDuration {
			a.flight.Set(nil)
			return false
		}
		dest := a.categoryAnchors[f.to]
		if a.narrow() {
			dest = a.compactTrigger
		}
		if dest.Shown().Empty() {
			// A virtualized row may need a layout pass after ScrollTo.
			if elapsed < delayMillis80*time.Millisecond {
				return true
			}
			a.flight.Set(nil)
			return false
		}
		r := dest.Bounds()
		f.frame.Set(flightFrame{elapsed, ui.Point{X: r.X + dip18, Y: r.Center().Y}})
		return true
	})
}

func (m movingCard) progress(elapsed time.Duration) float32 {
	return min(fullProgress, max(noProgress, float32(elapsed-m.delay)/float32(flightDuration)))
}

func (m movingCard) pose(t float32, target ui.Point) s.Transform {
	from := m.box.Center()
	// Lift slightly, then accelerate into the folder. Compress the short
	// axis first and straighten the card as it reaches the icon.
	arc := float32(math.Sin(math.Pi * float64(t)))
	travel := t * t * (dip2p6 - dip1p6*t)
	scale := m.scale*(fullProgress-t) + ratio0p06*t
	return s.Transform{
		X: (target.X - from.X) * travel, Y: (target.Y-from.Y)*travel - dip52*arc,
		ScaleX: scale, ScaleY: scale * (fullProgress - ratio0p32*arc), Rotate: -dip7 * arc,
	}
}

// A smart view may still contain the moved apps. Fade their original cells
// back in as the flying copies leave, without affecting layout or hit testing.
func (a *categoryUI) sourceOpacity(id int64) s.Attr {
	return ui.LiveOpacity(func() float32 {
		if f := a.flight.Get(); f != nil {
			if m, ok := f.cards[id]; ok {
				return min(fullProgress, ratio0p16+m.progress(f.frame.Get().elapsed)*fadeInRate)
			}
		}
		return fullProgress
	})
}

func (a *categoryUI) arrivalStyle(id int64) s.Attr {
	return s.When(func() bool {
		f := a.flight.Get()
		return f != nil && (id == allCategories || f.to == id)
	}, s.Background(navSelectionColor), hairline, s.BorderColor(accentText))
}

const (
	fadeInRate  = 1.3
	fadeOutRate = 10
)
