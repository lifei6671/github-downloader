package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

type marketFlight struct {
	movingCard
	name string
}

func (d *catalogUI) addMarket(i *app.CatalogItem) {
	v, id := d.v, i.Package.Repository.NumericID()
	if v.app == nil || d.pending.Has(id) {
		return
	}
	choice := d.choice(i)
	d.pending.Set(id, true)
	v.window.CloseToast(keyMarketRefreshFailed)
	// Capture before a successful write removes the row from "not collected".
	var m marketFlight
	if el := d.anchors[-id]; el.Valid() && !el.Shown().Empty() && !v.window.Preferences().ReduceMotion {
		// Only lift the title strip. The original buttons and versions stay visible.
		m.name = i.Package.Name
		m.card, m.scale = d.marketCardData(i, nil), fullProgress
		m.box = el.Bounds()
		m.box.H = dip40 + dip15p5*dip2
		m.box.W -= dip32 + dip8
		if lease := v.artUsers[-id]; lease != nil {
			m.icon = lease.image.Peek()
		}
	}
	v.background(func() {
		err := v.app.AddMarketApp(v.ctx, choice)
		v.post(func() {
			d.pending.Set(id, false)
			if err != nil {
				key := catalogProblem(err)
				if key == catInvalid {
					key = keyMarketSaveFailed
				}
				d.feedback(key)
				return
			}
			if v.page.Peek() != pageMarket {
				return
			}
			if d.item.Peek() == i {
				d.item.Set(nil)
			}
			if !v.window.Preferences().ReduceMotion && !m.box.Empty() {
				d.flight.Set(&m)
			}
		})
	})
}

func (d *catalogUI) playFlight(m marketFlight) {
	v := d.v
	frame := ui.NewSignal(flightFrame{})
	progress := func() float32 { return m.progress(frame.Get().elapsed) }
	ui.Overlay(func() {
		ui.Row().IgnoreInput(true).AccessHidden(true).Style(
			s.Position(s.Absolute), s.Left(m.box.X), s.Top(m.box.Y), s.Width(m.box.W), s.Height(m.box.H),
			surfaceStyle, s.Radius(dip16), s.Padding(dip15, dip16), s.Gap(dip7), s.Align(s.Center), s.BorderColor(marketActionInk),
			ui.LivePose(func() s.Transform { return m.pose(progress(), frame.Get().target) }),
			ui.LiveOpacity(func() float32 { return min(fullProgress, (fullProgress-progress())*fadeOutRate) })).Children(func() {
			applicationIcon(m.name, dip40, func() *ui.Bitmap { return m.icon })
			d.marketTitle(m.name, m.card.Repo, nil)
		})
	})
	var elapsed time.Duration
	ui.OnFrame(func(f ui.Frame) bool {
		elapsed += f.Delta
		if elapsed >= flightDuration || v.page.Peek() != pageMarket || v.window.Preferences().ReduceMotion || !v.libraryTab.Valid() || v.libraryTab.Shown().Empty() {
			d.flight.Set(nil)
			return false
		}
		frame.Set(flightFrame{elapsed, v.libraryTab.Bounds().Center()})
		return true
	})
}
