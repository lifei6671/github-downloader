package ui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

var (
	foldTransition   = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 180 * time.Millisecond})
	foldMotion       = s.Of(s.Shrink(0), foldTransition, s.Enter(s.Collapse(true)), s.Exit(s.Collapse(true)))
	dialogEnter      = ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}
	dialogExit       = ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}
	dialogTransition = ui.Animate(&ui.Transition{Animation: dialogEnter, ExitDuration: dialogExit.Duration})
	detailMotion     = s.Of(dialogTransition,
		s.Enter(s.Opacity(0), s.Y(6), s.Scale(.985)), s.Exit(s.Opacity(0), s.Y(4), s.Scale(.99)))
	// Reveal from the confirm button without scaling text or reflowing the grid.
	addFormClip   = s.ClipInset(s.Inset{Left: 100, Percent: true})
	addFormMotion = s.Of(foldTransition,
		s.Enter(addFormClip, s.Opacity(0)), s.Exit(addFormClip, s.Opacity(0)))
	buttonTiming = ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}
	buttonMotion = s.Of(s.Pressed(s.Opacity(.94)), ui.Animate(&ui.Transition{
		Animation: buttonTiming, Opacity: true, Pose: true, Colors: true,
	}))
	// When text and fill swap light/dark roles, interpolating both makes
	// them indistinguishable midway. Keep the press feedback only.
	pressOnlyTransition = ui.Animate(&ui.Transition{Animation: buttonTiming, Opacity: true, Pose: true})
)

// The grid shares one frame clock. Watch disposes the loop on pause or unmount.
func (a *categoryUI) organizeMotion() func(int64, ui.ListRow) (frame, content s.Attr) {
	elapsed := ui.NewSignal(time.Duration(0))
	active := a.v.window.WindowActive()
	scale := a.v.window.Scale()
	ui.Watch(func() bool {
		return a.organizing.Get() && active.Get() && !a.v.window.Preferences().ReduceMotion &&
			!a.dragging.Get() && !a.busy.Get() && a.flight.Get() == nil && a.selected.Len() < len(a.filtered())
	}, func(run, _ bool) {
		elapsed.Set(0)
		if run {
			ui.OnFrame(func(f ui.Frame) bool {
				elapsed.Set(elapsed.Peek() + f.Delta)
				return true
			})
		}
	})
	return func(id int64, row ui.ListRow) (s.Attr, s.Attr) {
		wave := ui.NewMemo(func() float64 {
			if a.selected.Has(id) {
				return 0
			}
			t := elapsed.Get()
			if t == 0 {
				return 0
			}
			const period = 400 * time.Millisecond
			// Ease into a small tilt, with neighboring cards out of phase.
			amplitude := min(1, float64(t)/float64(120*time.Millisecond))
			phase := 2*math.Pi*float64(t%period)/float64(period) + 2.4*float64(row.Index())
			return amplitude * math.Sin(phase)
		})
		frame := ui.LivePose(func() s.Transform {
			return s.Transform{Rotate: .65 * float32(wave.Get())}
		})
		// Rotating glyphs resamples their masks. Keep the content upright
		// and shift it by at most one physical pixel, even at fractional DPI.
		content := ui.LivePose(func() s.Transform {
			pixelsPerDIP := scale.Get() * a.v.window.Zoom()
			return s.Transform{Y: float32(math.Round(wave.Get())) / pixelsPerDIP}
		})
		return frame, content
	}
}

// Collapse the natural layout, including its inner spacing. MyGo clips the
// content, releases focus on exit and honors the system motion preference.
func disclosure(open func() bool, style s.Attr, body func()) {
	ui.Show(open, func() { ui.Column().Style(foldMotion, s.Width(s.Fill), style).Children(body) })
}

// Interpolate the real tab widths as well as the left edge. A second click
// retargets the in-flight animation, including on unequal English labels.
func (v *desktopShell) slidingTabs() {
	v.tabStrip([]string{pageOverview, pageRelease, pageDownloads, pageLibrary, pageDiagnostics, pageSettings}, v.page, false)
}

func (v *desktopShell) updateBadgeWidth() float32 {
	if v.language.Get() == languageEnglish {
		return 38
	}
	return 24
}

// Share the badge's width across the inner gutters, keeping the full
// navigation centered and the outer right inset unchanged.
func (v *desktopShell) navPadding(key string, count int) (left, right float32) {
	pad := float32(16)
	if v.layout.Get().width < 1024 {
		pad = 8
	}
	if !v.updates.available() {
		return pad, pad
	}
	extra := v.updateBadgeWidth() + 5
	inner := pad - extra/float32(2*count-1)
	if key == pageSettings {
		return inner, pad + extra
	}
	return inner, inner
}

func (v *desktopShell) updateBadge(position s.Attr) {
	ui.Show(v.updates.available, func() {
		ui.Text(v.tr(keyUpdateBadge)).HitTest(func(_, _ float32, _ ui.Rect) bool { return false }).Style(
			badgeStyle(white, accentFill), s.Padding(2, 0), s.TextAlign(s.Center), s.Width(v.updateBadgeWidth), position)
	})
}

// Keep the base text and the inverse copy on the same optical baseline.
func tabLabelLift(keys []string) float32 {
	if keys[0] == keyReleasePlatform || keys[0] == keyReleaseArch {
		return 1
	}
	return 0
}

func (v *desktopShell) tabStrip(keys []string, selected *ui.Signal[string], compact bool) {
	gap, h, pt, radius := float32(4), float32(36), float32(14), float32(18)
	if compact {
		gap, h, pt, radius = 2, 24, 12, 7
	}
	widths := make([]ui.Reader[ui.Size], len(keys))
	font := s.Of(s.FontSize(pt), s.FontWeight(s.Medium))
	lift := tabLabelLift(keys)
	for i, key := range keys {
		tab := ui.Button(v.tr(key)).Role(ui.RoleTab).Checked(func() bool { return selected.Get() == key }).Style(downloadTabStyle, s.Height(h), s.Radius(radius), font, s.Dynamic(func() s.Attr {
			left, right := float32(8), float32(8)
			if selected == v.page {
				left, right = v.navPadding(key, len(keys))
			}
			return s.Of(s.Padding(0, right, 2*lift, left), s.Hover(s.Background(s.Hex(hex80808013))))
		})).OnClick(func() { selected.Set(key) })
		widths[i] = tab.Size()
	}
	v.movingPill(keys, selected, widths, gap, h, font, nil)
	if selected == v.page {
		v.updateBadge(s.Of(s.Position(s.Absolute), s.Top(12), s.Dynamic(func() s.Attr {
			if v.layout.Get().width < 1024 {
				return s.Right(gap + 8)
			}
			return s.Right(gap + 16)
		})))
	}
}

// Counts are shared by the stationary label and its clipped copy. Never
// rescan the task history or the app library from a paint callback.
func tabCounts(keys []string, count func(string) string) func(string) string {
	cache := make(map[string]*ui.Memo[string], len(keys))
	for _, key := range keys {
		cache[key] = ui.NewMemo(func() string { return count(key) })
	}
	return func(key string) string { return cache[key].Get() }
}

func (v *desktopShell) movingPill(keys []string, selected *ui.Signal[string], widths []ui.Reader[ui.Size], gap, h float32, font s.Attr, count func(string) string) {
	lift := tabLabelLift(keys)
	// Animate in DIPs. Intermediate tabs are not waypoints, and their
	// lengths must not change the speed or width of the selection.
	type target struct {
		key      string
		x, width float32
	}
	measure := func() target {
		t := target{key: selected.Get()}
		for i, key := range keys {
			w := widths[i].Get().Width
			if key == t.key {
				t.width = w
				break
			}
			t.x += w + gap
		}
		return t
	}
	slide := ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseOut}
	leftEdge, span := ui.NewAnimated(0, slide), ui.NewAnimated(0, slide)
	ui.Watch(measure, func(next, prev target) {
		if prev.width == 0 || next.width == 0 || next.key == prev.key && leftEdge.Settled() && span.Settled() {
			leftEdge.Jump(next.x)
			span.Jump(next.width)
			return
		}
		a := slide
		if !leftEdge.Settled() || !span.Settled() {
			// Carry velocity through a second click instead of restarting
			// the fast part of the easing curve.
			a = ui.Animation{Spring: ui.SpringOptions{Duration: 180 * time.Millisecond, Precision: .1}}
		}
		leftEdge.Animate(next.x, a)
		span.Animate(next.width, a)
	})
	// The moving mask paints just the text it covers in the inverse color.
	// Keep the actual buttons stationary for focus, accessibility and clicks.
	pill := ui.Box().HitTest(func(_, _ float32, _ ui.Rect) bool { return false })
	pill.Style(s.Position(s.Absolute), s.Top(gap), s.Left(gap), s.Height(h), s.Dynamic(func() s.Attr {
		w := gap * float32(len(keys)-1)
		for _, size := range widths {
			w += size.Get().Width
		}
		return s.Width(w)
	})).Draw(func(p *ui.Painter, r ui.Rect) {
		x := leftEdge.Peek()
		r.X += x
		r.W = span.Peek()
		if r.W <= 0 {
			return
		}
		radius := h / 2
		if selected != v.page {
			radius = h/2 - 5
			p.Shadow(r, radius, 0, 1, 2, 0, s.Hex(hex00000026))
		}
		p.Fill(r, p.Theme().Resolve(inverse), radius)
		p.Clip(r, radius, func() {
			left := r.X - x
			for i, key := range keys {
				w := widths[i].Get().Width
				if left < r.X+r.W && left+w > r.X {
					l := p.ShapeText(v.tr(key)(), font, 0)
					start := left + (w-l.Width)/2
					if key == pageSettings {
						before, after := v.navPadding(key, len(keys))
						start += (before - after) / 2
					}
					if count != nil {
						n := p.ShapeText(count(key), font, 0)
						start -= (n.Width + 4) / 2
						p.Text(n, start+l.Width+4, r.Y+(r.H-n.Height)/2, p.Theme().Resolve(onInverse))
					}
					p.Text(l, start, r.Y+(r.H-l.Height)/2-lift, p.Theme().Resolve(onInverse))
				}
				left += w + gap
			}
		})
	})
	if count != nil {
		for _, key := range keys {
			ui.Watch(func() string { return count(key) }, func(_, _ string) { pill.Repaint() })
		}
	}
	repaint := func(_, _ float32) { pill.Repaint() }
	ui.Watch(leftEdge.Get, repaint)
	ui.Watch(span.Get, repaint)
	ui.Watch(v.language.Get, func(_, _ string) { pill.Repaint() })
}

// Animate the existing panel. Rebuilding it on navigation loses input, focus
// and scroll state. MyGo settles immediately when reduced motion is enabled.
func pageArrival(selected *ui.Signal[string]) s.Attr {
	progress := ui.NewAnimated(1, ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut})
	ui.Watch(selected.Get, func(next, prev string) {
		if prev != emptyString && next != prev {
			progress.Jump(.78)
			progress.Set(1)
		}
	})
	return ui.LiveOpacity(progress)
}

// The UI thread associates jobs dispatched synchronously by one click with
// that button. A worker only posts completion, including errors and cancel.
// Operations launched by a shortcut or timer have no initiating button.
func (v *desktopShell) work(fn func()) {
	pending := v.actionPending
	if pending == nil {
		v.background(fn)
		return
	}
	pending.Set(pending.Peek() + 1)
	v.background(func() {
		defer v.post(func() { pending.Set(pending.Peek() - 1) })
		fn()
	})
}

func (v *desktopShell) ioButton(label func() string, run func()) ui.Element {
	return v.ioAction(emptyString, label, run)
}
func (v *desktopShell) ioAction(icon string, label func() string, run func()) ui.Element {
	return v.actionButton(icon, label, run, nil)
}

// The completion belongs to this button, never to a global "last click".
// Async actions call done on the UI thread after the operation succeeds.
func (v *desktopShell) feedbackButton(label func() string, run func(done func(string))) ui.Element {
	result, done := v.buttonResult()
	return v.actionButton(emptyString, label, func() {
		done(emptyString)
		run(done)
	}, result)
}

const resultDuration = 1600 * time.Millisecond

func (v *desktopShell) buttonResult() (*ui.Signal[string], func(string)) {
	key := ui.NewSignal(emptyString)
	var cancel func()
	disposed := false
	ui.OnCleanup(func() {
		disposed = true
		if cancel != nil {
			cancel()
		}
	})
	return key, func(next string) {
		if disposed {
			return
		}
		if cancel != nil {
			cancel()
			cancel = nil
		}
		key.Set(next)
		if next != emptyString {
			v.window.Announce(v.tr(next)())
			cancel = v.window.After(resultDuration, func() { key.Set(emptyString); cancel = nil })
		}
	}
}

func (v *desktopShell) actionButton(icon string, label func() string, run func(), result *ui.Signal[string]) ui.Element {
	pending := ui.NewSignal(0)
	waiting := func() bool { return pending.Get() > 0 }
	return v.progressButton(icon, label, waiting, result).OnClick(func() {
		if pending.Peek() > 0 {
			return
		}
		previous := v.actionPending
		v.actionPending = pending
		defer func() { v.actionPending = previous }()
		run()
	})
}

// Dialogs can start work after the trigger's click handler has returned.
func (v *desktopShell) progressButton(icon string, label func() string, waiting func() bool, result *ui.Signal[string]) ui.Element {
	return v.renderProgress(icon, label, waiting, result, 120*time.Millisecond)
}
func (v *desktopShell) renderProgress(icon string, label func() string, waiting func() bool, result *ui.Signal[string], delay time.Duration) ui.Element {
	return ui.Button(emptyString).Label(label).Busy(waiting).Children(func() {
		// Busy and the accessibility label change immediately. Delay only
		// the visual substitution, with the timer owned by this waiting scope.
		slow := ui.NewSignal(false)
		content := s.Dynamic(func() s.Attr {
			if slow.Get() || delay == 0 && waiting() || result != nil && result.Get() != emptyString {
				return s.Opacity(0)
			}
			return s.Opacity(1)
		})
		if icon != emptyString {
			ui.Icon(icons.Must(icon)).Style(content, s.Width(16), s.Height(16))
		}
		original := ui.Text(label).Style(s.SingleLine(true), content)
		if result != nil {
			// Keep the original as the sizing element even when a shorter
			// translation replaces it. The result cannot move adjacent actions.
			fade := ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}})
			original.Style(fade)
			ui.Show(func() bool { return !waiting() && result.Get() != emptyString }, func() {
				ui.Text(v.tr(result.Peek())).Style(s.Attach(s.AnchorCenter, s.AnchorCenter), s.SingleLine(true), s.FontWeight(s.Medium), fade, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
			})
		}
		ui.Show(waiting, func() {
			if delay > 0 {
				cancel := v.window.After(delay, func() { slow.Set(true) })
				ui.OnCleanup(func() { cancel(); slow.Set(false) })
			}
			visible := s.Dynamic(func() s.Attr {
				if delay == 0 || slow.Get() {
					return s.Opacity(1)
				}
				return s.Opacity(0)
			})
			ui.Box().Style(visible, s.Attach(s.AnchorCenter, s.AnchorCenter), s.Width(22), s.Height(22), s.Radius(11), s.Background(insetColor), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(accentText)).Label(v.tr(keyWaitingIo))
			})
		})
	})
}

func pillSwitch(value *ui.Signal[bool], track, off, thumb s.Color) ui.Element {
	toggle := ui.SwitchBase(value)
	drawSwitch(toggle, value, track, off, thumb)
	return toggle
}

func drawSwitch(toggle ui.Element, value *ui.Signal[bool], track, off, thumb s.Color) {
	position := func(on bool) float32 {
		if on {
			return 16
		}
		return 0
	}
	knob := ui.NewAnimated(position(value.Peek()), ui.Animation{Spring: ui.SpringOptions{Duration: 145 * time.Millisecond, Precision: .05}})
	tint := ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 130 * time.Millisecond, Ease: ui.EaseOut}})
	ui.Watch(value.Get, func(on, _ bool) { knob.Set(position(on)) })
	toggle.Style(s.Width(36), s.Height(20), s.Radius(10), s.Padding(2), s.Shadow(s.BoxShadow{Inset: true, Y: 1, Blur: 2, Color: s.Hex(hex00000026)}), tint, s.Dynamic(func() s.Attr {
		if value.Get() {
			return s.Background(track)
		}
		return s.Background(off)
	})).Children(func() {
		ui.Box().Style(s.Width(16), s.Height(16), s.Radius(8), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.Hex(hex00000040)}), tint, ui.LivePose(ui.AnimatedPose{X: knob}), s.Dynamic(func() s.Attr {
			if value.Get() {
				return s.Background(thumb)
			}
			return s.Background(white)
		}))
	})
}

func preferenceSwitch(value *ui.Signal[bool]) ui.Element {
	return pillSwitch(value, pair(hex0E7951, hex18835E), pair(hexDFE2EC, hex51596E), white)
}
