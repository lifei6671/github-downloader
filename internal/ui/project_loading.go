package ui

import (
	"context"
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

type searchPhase uint8

const (
	searchQuiet searchPhase = iota
	searchVisible
	searchSlow
)

const (
	searchDelay        = motionMillis200 * time.Millisecond
	searchFade         = motionMillis180 * time.Millisecond
	searchSlowAfter    = 5 * time.Second
	searchOuterPeriod  = 3600 * time.Millisecond
	searchInnerPeriod  = 2400 * time.Millisecond
	searchOuterRadius  = 53
	searchInnerRadius  = 37
	searchHaloScale    = 3
	keyProjectMatching = "project_matching"
	keyProjectWaiting  = "project_waiting"
	keyProjectCancel   = "project_cancel"
)

// The request owns both timers, including when Escape or a new input cancels it.
func (p *projectSearch) startWait(centered bool, phase *ui.Signal[searchPhase], cancel context.CancelFunc) context.CancelFunc {
	var reveal func()
	var focused int64
	if centered {
		reveal = p.v.window.After(searchDelay, func() {
			// Hiding the list for the loading panel releases keyboard focus.
			focused = p.list.focused
			phase.Set(searchVisible)
		})
	}
	slow := p.v.window.After(searchSlowAfter, func() {
		phase.Set(searchSlow)
		p.v.window.Announce(p.v.tr(keyProjectWaiting)())
	})
	return func() {
		cancel()
		if reveal != nil {
			reveal()
		}
		if focused != unsetID && p.v.page.Peek() == pageRelease && !p.field.Focused() {
			p.list.restore(focused)
		}
		slow()
	}
}

func (p *projectSearch) waitingLong() bool { return p.phase.Get() == searchSlow }

func (p *projectSearch) showSearchMotion() bool {
	return p.loading.Get() == firstMenuPage && p.phase.Get() != searchQuiet
}

func (p *projectSearch) showResultsMotion() bool {
	if p.loading.Get() != emptyCount {
		return p.showSearchMotion()
	}
	return !p.filter.appending() && p.filter.phase.Get() != searchQuiet
}

// Keep the orbit mounted when the first search page needs a second
// request for release information. Only fade in the final result set.
func (p *projectSearch) revealResults() {
	if p.filter.busy.Peek() {
		if p.filter.phase.Peek() == searchQuiet {
			p.filter.phase.Set(searchVisible)
		}
	} else if !p.v.window.Preferences().ReduceMotion {
		p.arrival.Jump(dip0)
		p.arrival.Set(fullProgress)
	}
}

func (p *projectSearch) cancelWait() {
	if p.loading.Peek() != emptyCount {
		p.cancelPage()
		return
	}
	if p.filter.busy.Peek() {
		p.filter.tab.Set(keyLibraryAll)
	}
}

// Old rows remain a visual fallback only. They never enter the new query's
// matching, pagination or history.
func (p *projectSearch) displayedItems() []app.Project {
	items := p.matches.Get().Items
	if p.loading.Get() == firstMenuPage && len(items) == emptyCount {
		return p.previous
	}
	return items
}

func (p *projectSearch) searchOrbit() {
	v := p.v
	ui.Column().Style(pageFill, s.Justify(s.Center), s.Align(s.Center), s.Padding(dip0, dip16)).Children(func() {
		orbit := ui.Box().AccessHidden(true).Style(s.Width(dip130), s.Height(dip130), s.Align(s.Center), s.Justify(s.Center))
		orbit.Children(func() {
			ui.Box().Style(s.Width(dip46), s.Height(dip46), s.Radius(dip12), s.Background(projectBadgeFill),
				hairline, s.BorderColor(accentText.Alpha(ratio0p32)), s.Align(s.Center), s.Justify(s.Center),
				s.Shadow(s.BoxShadow{Y: dip2, Blur: dip4, Color: accentText.Alpha(ratio0p08)})).Children(func() {
				ui.Icon(icons.Must(iconSearch)).Style(s.Width(dip20), s.Height(dip20), s.TextColor(accentText))
			})
		})
		// Only the orbit repaints. Watch disposes the frame callback when the
		// preference changes or the query leaves the loading state.
		var elapsed time.Duration
		orbit.Draw(func(canvas *ui.Painter, bounds ui.Rect) {
			ink := canvas.Theme().Resolve(accentText)
			center := bounds.Center()
			drawSearchOrbit(canvas, center, searchOuterRadius, dip6, orbitAngle(elapsed, searchOuterPeriod), ink, ratio0p25)
			drawSearchOrbit(canvas, center, searchInnerRadius, dip4, math.Pi-orbitAngle(elapsed, searchInnerPeriod), ink.Mix(white, ratio0p25), ratio0p46)
		})
		ui.Watch(func() bool { return v.window.Preferences().ReduceMotion }, func(reduce, _ bool) {
			if !reduce {
				ui.OnFrame(func(frame ui.Frame) bool {
					elapsed += frame.Delta
					orbit.Repaint()
					return true
				})
			}
		})
		ui.Text(func() string {
			if p.loading.Get() == emptyCount {
				return p.filterLabel()
			}
			return v.tr(keyProjectWorking)()
		}).Style(s.FontSize(fontSize16Project), s.Margin(dip10, dip0, dip6))
		ui.Text(func() string {
			if p.loading.Get() == emptyCount {
				if p.filter.scope() == scopeAssets {
					return v.tr(keyFilterAssetHint)()
				}
				return v.tr(keyFilterReleaseHint)()
			}
			return fmt.Sprintf(v.tr(keyProjectMatching)(), p.input.Term)
		}).
			Style(captionStyle, s.Width(s.Fill), s.TextAlign(s.Center), s.SingleLine(true)).TooltipTruncated()
		// Reserve the slow response row so the orbit does not move at five seconds.
		ui.Column().Style(s.Height(dip50), s.Margin(dip22, dip0, dip0)).Children(func() {
			ui.Show(func() bool {
				if p.loading.Get() == emptyCount {
					return p.filter.phase.Get() == searchSlow
				}
				return p.waitingLong()
			}, p.slowSearchStrip)
		})
	})
}

func orbitAngle(elapsed, period time.Duration) float64 {
	return fullCircleFactor * math.Pi * float64(elapsed%period) / float64(period)
}

func drawSearchOrbit(canvas *ui.Painter, center ui.Point, radius, dot float32, angle float64, ink s.Color, opacity float32) {
	circle := func(at ui.Point, r float32) ui.Rect {
		return ui.Rect{X: at.X - r, Y: at.Y - r, W: r * centerDivisor, H: r * centerDivisor}
	}
	canvas.Border(circle(center, radius), ink.Alpha(opacity), hairlineWidth, radius)
	position := ui.Point{X: center.X + radius*float32(math.Sin(angle)), Y: center.Y - radius*float32(math.Cos(angle))}
	halo := dot * searchHaloScale
	canvas.FillRadialGradient(circle(position, halo), ui.RadialGradient{
		Center: ui.Point{X: ratio0p5, Y: ratio0p5}, Radius: halo,
		Stops: []ui.GradientStop{{Color: ink.Alpha(ratio0p32)}, {At: gradientEnd, Color: ink.Alpha(dip0)}},
	}, dip0)
	canvas.Fill(circle(position, dot), ink, dot)
}

func (p *projectSearch) slowSearchStrip() {
	v := p.v
	ui.Row().Style(s.AlignSelf(s.Center), s.Align(s.Center), s.Gap(dip12), s.Padding(dip0, dip16), s.Height(dip50),
		s.Shrink(dip0), s.Background(insetColor), hairline, s.Radius(dip12)).Children(func() {
		ui.Box().Style(s.Width(dip8), s.Height(dip8), s.Radius(dip4), s.Background(accentText))
		ui.Text(v.tr(keyProjectWaiting)).Style(captionStyle)
		ui.Button(func() string {
			if p.loading.Get() == emptyCount {
				return v.tr(keyFilterCancel)()
			}
			return v.tr(keyProjectCancel)()
		}).Style(quietButtonStyle, hairline, s.Background(s.Palette.Surface),
			s.Radius(dip6), s.Height(dip30), s.Padding(dip0, dip12), s.FontSize(fontSize12)).OnClick(p.cancelWait)
	})
}
