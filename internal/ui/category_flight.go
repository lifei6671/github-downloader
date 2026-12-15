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
	size           ui.Size
	cards          map[int64]movingCard
	lastArrival    time.Duration
	frame          *ui.Signal[flightFrame]
}

func (f *categoryFlight) matches(a *categoryUI) bool {
	return a.active.Peek() == f.from && a.v.viewport.Get() == f.size &&
		a.search.Peek() == f.search && a.status.Peek() == f.status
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
		search: a.search.Peek(), status: a.status.Peek(),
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
		scale := min(1, visible.H/box.H, visible.W/box.W)
		box.X += visible.Center().X - box.W/2
		box.Y += visible.Center().Y - box.H/2
		delay := min(time.Duration(len(f.cards))*44*time.Millisecond, 160*time.Millisecond)
		m := movingCard{card: c, box: box, scale: scale, delay: delay}
		if lease := a.v.artUsers[c.ID]; lease != nil {
			m.icon = lease.image.Peek()
		}
		f.cards[c.ID] = m
		f.lastArrival = delay + flightDuration
	}
	if len(f.cards) == 0 {
		return nil
	}
	return f
}

// The watch owning this overlay also disposes its one frame loop on undo,
// replacement by another move, or completion.
func (a *categoryUI) playFlight(f *categoryFlight) {
	if a.narrow() {
		a.popup.Set(false)
	} else if f.to > 0 && a.categoryRows != nil && a.categoryAnchors[f.to].Shown().H < 36 {
		if i := slices.IndexFunc(a.list.Peek(), func(c store.Category) bool { return c.ID == f.to }); i >= 0 {
			a.categoryRows.ScrollTo(i, 0)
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
				ui.LiveOpacity(func() float32 { return min(1, (1-progress())*10) }),
			).Children(func() {
				a.v.cardContent(m.card, func() bool { return all }, s.Of(), &m)
			})
		}
		// A short pulse on the destination icon leaves the row text stationary.
		landing := func() float32 {
			return max(0, float32(f.frame.Get().elapsed-f.lastArrival)/float32(landingDuration))
		}
		ui.Box().IgnoreInput(true).AccessHidden(true).Style(
			s.Position(s.Absolute), s.Left(-18), s.Top(-18), s.Width(36), s.Height(36), s.Radius(18), s.Background(accentText),
			ui.LivePose(func() s.Transform {
				p := f.frame.Get().target
				return s.Transform{X: p.X, Y: p.Y, Scale: .32 + .68*ui.EaseOut(landing())}
			}),
			ui.LiveOpacity(func() float32 { return .32 * float32(math.Sin(math.Pi*float64(landing()))) }),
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
			if elapsed < 80*time.Millisecond {
				return true
			}
			a.flight.Set(nil)
			return false
		}
		r := dest.Bounds()
		f.frame.Set(flightFrame{elapsed, ui.Point{X: r.X + 18, Y: r.Center().Y}})
		return true
	})
}

func (m movingCard) progress(elapsed time.Duration) float32 {
	return min(1, max(0, float32(elapsed-m.delay)/float32(flightDuration)))
}

func (m movingCard) pose(t float32, target ui.Point) s.Transform {
	from := m.box.Center()
	// Lift slightly, then accelerate into the folder. Compress the short
	// axis first and straighten the card as it reaches the icon.
	arc := float32(math.Sin(math.Pi * float64(t)))
	travel := t * t * (2.6 - 1.6*t)
	scale := m.scale*(1-t) + .06*t
	return s.Transform{
		X: (target.X - from.X) * travel, Y: (target.Y-from.Y)*travel - 52*arc,
		ScaleX: scale, ScaleY: scale * (1 - .32*arc), Rotate: -7 * arc,
	}
}

// A smart view may still contain the moved apps. Fade their original cells
// back in as the flying copies leave, without affecting layout or hit testing.
func (a *categoryUI) sourceOpacity(id int64) s.Attr {
	return ui.LiveOpacity(func() float32 {
		if f := a.flight.Get(); f != nil {
			if m, ok := f.cards[id]; ok {
				return min(1, .16+m.progress(f.frame.Get().elapsed)*1.3)
			}
		}
		return 1
	})
}

func (a *categoryUI) arrivalStyle(id int64) s.Attr {
	return s.When(func() bool {
		f := a.flight.Get()
		return f != nil && (id == allCategories || f.to == id)
	}, s.Background(navSelectionColor), hairline, s.BorderColor(accentText))
}
