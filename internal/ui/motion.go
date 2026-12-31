package ui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const pulsePeriod = 400 * time.Millisecond

var (
	foldTransition   = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMillis220 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: motionMillis180 * time.Millisecond})
	foldMotion       = s.Of(s.Shrink(dip0), foldTransition, s.Enter(s.Collapse(true)), s.Exit(s.Collapse(true)))
	dialogEnter      = ui.Animation{Duration: motionMillis180 * time.Millisecond, Ease: ui.EaseOut}
	dialogExit       = ui.Animation{Duration: motionMillis140 * time.Millisecond, Ease: ui.EaseOut}
	dialogTransition = ui.Animate(&ui.Transition{Animation: dialogEnter, ExitDuration: dialogExit.Duration})
	detailMotion     = s.Of(dialogTransition,
		s.Enter(s.Opacity(dip0), s.Y(dip6), s.Scale(ratio0p985)), s.Exit(s.Opacity(dip0), s.Y(dip4), s.Scale(ratio0p99)))
	// Reveal from the confirm button without scaling text or reflowing the grid.
	addFormClip   = s.ClipInset(s.Inset{Left: percentScale, Percent: true})
	addFormMotion = s.Of(foldTransition,
		s.Enter(addFormClip, s.Opacity(dip0)), s.Exit(addFormClip, s.Opacity(dip0)))
	buttonTiming = ui.Animation{Duration: motionMillis110 * time.Millisecond, Ease: ui.EaseOut}
	buttonMotion = s.Of(s.Pressed(s.Opacity(ratio0p94)), ui.Animate(&ui.Transition{
		Animation: buttonTiming, Opacity: true, Pose: true, Colors: true,
	}))
	// When text and fill swap light/dark roles, interpolating both makes
	// them indistinguishable midway. Keep the press feedback only.
	pressOnlyTransition = ui.Animate(&ui.Transition{Animation: buttonTiming, Opacity: true, Pose: true})
)

// The grid shares one frame clock. Watch disposes the loop on pause or unmount.
func (a *categoryUI) organizeMotion() func(int64, ui.ListRow) (frame, content s.Attr) {
	elapsed := ui.NewSignal(time.Duration(noDelay))
	active := a.v.window.WindowActive()
	scale := a.v.window.Scale()
	ui.Watch(func() bool {
		return a.organizing.Get() && active.Get() && !a.v.window.Preferences().ReduceMotion &&
			!a.dragging.Get() && !a.busy.Get() && a.flight.Get() == nil && a.selected.Len() < len(a.filtered())
	}, func(run, _ bool) {
		elapsed.Set(noDelay)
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
				return dip0
			}
			t := elapsed.Get()
			if t == noDelay {
				return dip0
			}
			// Ease into a small tilt, with neighboring cards out of phase.
			amplitude := min(fullProgress, float64(t)/float64(motionMillis120*time.Millisecond))
			phase := fullCircleFactor*math.Pi*float64(t%pulsePeriod)/float64(pulsePeriod) + phaseOffset*float64(row.Index())
			return amplitude * math.Sin(phase)
		})
		frame := ui.LivePose(func() s.Transform {
			return s.Transform{Rotate: ratio0p65 * float32(wave.Get())}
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

type tabMetrics struct {
	height, radius, gap, fontSize float32
	softSelection                 bool
	inset                         func() float32
	count                         func(string) string
	label                         func(string) string
	tooltip                       func(string) string
	disabled                      func(string) bool
	choose                        func(string)
	rows                          *tabRows
}

// Quick download can wrap within one group. Use the actual layout so the
// selection follows the buttons when localized labels move between rows.
type tabRows struct {
	size    ui.Reader[ui.Size]
	buttons []ui.Element
}

func (rows *tabRows) offset(i int) ui.Point {
	first, tab := rows.buttons[firstIndex].LayoutBounds(), rows.buttons[i].LayoutBounds()
	return ui.Point{X: tab.X - first.X, Y: tab.Y - first.Y}
}

var (
	navigationTabs = tabMetrics{height: dip36, radius: dip18, gap: dip4, fontSize: dip14}
	compactTabs    = tabMetrics{height: dip24, radius: dip7, gap: dip2, fontSize: dip12}
	toolbarTabs    = tabMetrics{height: dip32, radius: dip8, gap: dip2, fontSize: dip12}
)

// Interpolate the real tab widths as well as the left edge. A second click
// retargets the in-flight animation, including on unequal English labels.
func (v *desktopShell) slidingTabs() {
	type navigation struct{ show, compact bool }
	ui.DynamicOn(func() navigation {
		return navigation{v.prefs.Get().Recommendations, v.compactNavigation()}
	}, func(nav navigation) {
		size := navigationTabs
		if nav.compact {
			size.fontSize = dip12
		}
		keys := []string{pageLibrary}
		if nav.show {
			keys = append(keys, pageMarket)
		}
		v.tabStrip(append(keys, pageRelease, pageDownloads, pageDiagnostics, pageSettings), v.page, size)
	})
}

func (v *desktopShell) compactNavigation() bool {
	return v.prefs.Get().Recommendations && v.viewport.Get().Width < dip920
}

func (v *desktopShell) updateBadgeWidth() float32 {
	if v.language.Get() == languageEnglish {
		return dip38
	}
	return dip24
}

// Share the badge's width across the inner gutters, keeping the full
// navigation centered and the outer right inset unchanged.
func (v *desktopShell) navInset() float32 {
	if v.compactNavigation() {
		return dip6
	}
	if v.layout.Get().width < dip1024 {
		return dip8
	}
	return dip16
}

func (v *desktopShell) navPadding(key string, count int) (left, right float32) {
	pad := v.navInset()
	if !v.updates.available() {
		return pad, pad
	}
	extra := v.updateBadgeWidth() + dip5
	inner := pad - extra/float32(dip2*count-lastIndexOffset)
	if key == pageSettings {
		return inner, pad + extra
	}
	return inner, inner
}

func (v *desktopShell) updateBadge(position s.Attr) {
	ui.Show(v.updates.available, func() {
		ui.Text(v.tr(keyUpdateBadge)).HitTest(func(_, _ float32, _ ui.Rect) bool { return false }).Style(
			badgeStyle(white, accentFill), s.Padding(dip2, dip0), s.TextAlign(s.Center), s.Width(v.updateBadgeWidth), position)
	})
}

// Keep the base text and the inverse copy on the same optical baseline.
func tabLabelLift(keys []string) float32 {
	if keys[firstIndex] == keyReleasePlatform || keys[firstIndex] == keyReleaseArch {
		return fullProgress
	}
	return noProgress
}

func (v *desktopShell) tabLabel(key string, size tabMetrics) string {
	if size.label != nil {
		return size.label(key)
	}
	return v.tr(key)()
}

func (v *desktopShell) tabStrip(keys []string, selected *ui.Signal[string], size tabMetrics) {
	widths := make([]ui.Reader[ui.Size], len(keys))
	font := s.Of(s.FontSize(size.fontSize), s.FontWeight(s.Medium))
	lift := tabLabelLift(keys)
	hover := s.Hover(s.Background(s.Hex(hex80808013)))
	if size.softSelection {
		hover = s.Of(s.Hover(s.Background(s.Transparent), s.TextColor(accentText)),
			s.Pressed(s.Background(s.Transparent), s.TextColor(accentText)))
	}
	for i, key := range keys {
		label := func() string { return v.tabLabel(key, size) }
		var tab ui.Element
		if size.count == nil {
			tab = ui.Button(label)
		} else {
			tab = ui.Button(emptyString).Label(label).Children(func() {
				ui.Row().Style(s.Gap(dip4), s.Align(s.Center)).Children(func() {
					ui.Text(label).Style(font, s.SingleLine(true))
					ui.Text(func() string { return size.count(key) }).Style(font, s.FontFeatures(tabularFigures))
				})
			})
		}
		tab.Role(ui.RoleTab).Checked(func() bool { return selected.Get() == key }).Style(downloadTabStyle, s.Height(size.height), s.Radius(size.radius), font, s.Dynamic(func() s.Attr {
			left, right := float32(dip8), float32(dip8)
			if selected == v.page {
				left, right = v.navPadding(key, len(keys))
			} else if size.inset != nil {
				left = size.inset()
				right = left
			}
			return s.Of(s.Padding(dip0, right, dip2*lift, left), hover)
		})).OnClick(func() {
			if size.choose != nil {
				size.choose(key)
			} else {
				selected.Set(key)
			}
		})
		if size.disabled != nil {
			tab.Disabled(func() bool { return size.disabled(key) }).Style(s.Disabled(s.Opacity(ratio0p5)))
		}
		if size.tooltip != nil {
			tab.Tooltip(func() string { return size.tooltip(key) })
		}
		if size.rows != nil {
			size.rows.buttons[i] = tab
		}
		if selected == v.page && key == pageLibrary {
			v.libraryTab = tab
		}
		widths[i] = tab.Size()
	}
	v.movingPill(keys, selected, widths, size, font, size.count)
	if selected == v.page {
		v.updateBadge(s.Of(s.Position(s.Absolute), s.Top(dip12), s.Dynamic(func() s.Attr {
			return s.Right(size.gap + v.navInset())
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

func (v *desktopShell) movingPill(keys []string, selected *ui.Signal[string], widths []ui.Reader[ui.Size], size tabMetrics, font s.Attr, count func(string) string) {
	gap, h, radius := size.gap, size.height, size.radius
	lift := tabLabelLift(keys)
	// Animate in DIPs. Intermediate tabs are not waypoints, and their
	// lengths must not change the speed or width of the selection.
	type target struct {
		key         string
		x, y, width float32
	}
	measure := func() target {
		t := target{key: selected.Get()}
		for i, key := range keys {
			w := widths[i].Get().Width
			if key == t.key {
				t.width = w
				if size.rows != nil {
					// Reflow can move a button without changing its own width.
					size.rows.size.Get()
					pos := size.rows.offset(i)
					t.x, t.y = pos.X, pos.Y
				}
				break
			}
			t.x += w + gap
		}
		return t
	}
	slide := ui.Animation{Duration: motionMillis250 * time.Millisecond, Ease: ui.EaseOut}
	if size.softSelection {
		// Start at rest and carry velocity through retargets on the same spring.
		slide = ui.Animation{Spring: ui.SpringOptions{Duration: motionMillis250 * time.Millisecond, Precision: ratio0p1}}
	}
	leftEdge, span := ui.NewAnimated(dip0, slide), ui.NewAnimated(dip0, slide)
	var topEdge *ui.Animated
	if size.rows != nil {
		topEdge = ui.NewAnimated(dip0, slide)
	}
	ui.Watch(measure, func(next, prev target) {
		settled := leftEdge.Settled() && span.Settled() && (topEdge == nil || topEdge.Settled())
		if prev.width == dip0 || next.width == dip0 || next.key == prev.key && settled {
			leftEdge.Jump(next.x)
			span.Jump(next.width)
			if topEdge != nil {
				topEdge.Jump(next.y)
				topEdge.Stop()
			}
			if size.softSelection {
				// Jump tracks velocity for drags. Layout changes aren't a fling.
				leftEdge.Stop()
				span.Stop()
			}
			return
		}
		a := slide
		if !size.softSelection && !settled {
			// Carry velocity through a second click instead of restarting
			// the fast part of the easing curve.
			a = ui.Animation{Spring: ui.SpringOptions{Duration: motionMillis180 * time.Millisecond, Precision: ratio0p1}}
		}
		leftEdge.Animate(next.x, a)
		span.Animate(next.width, a)
		if topEdge != nil {
			topEdge.Animate(next.y, a)
		}
	})
	// The moving mask paints just the text it covers in the selected color.
	// Keep the actual buttons stationary for focus, accessibility and clicks.
	pill := ui.Box().HitTest(func(_, _ float32, _ ui.Rect) bool { return false })
	pill.Style(s.Position(s.Absolute), s.Top(gap), s.Left(gap), s.Height(h), s.Dynamic(func() s.Attr {
		if size.rows != nil {
			bounds := size.rows.size.Get()
			return s.Of(s.Width(max(dip0, bounds.Width-dip2*gap)), s.Height(max(dip0, bounds.Height-dip2*gap)))
		}
		w := gap * float32(len(keys)-lastIndexOffset)
		for _, size := range widths {
			w += size.Get().Width
		}
		return s.Width(w)
	})).Draw(func(p *ui.Painter, r ui.Rect) {
		origin := ui.Point{X: r.X, Y: r.Y}
		r.X += leftEdge.Peek()
		if topEdge != nil {
			r.Y += topEdge.Peek()
			r.H = h
		}
		labelHeight := r.H
		r.W = span.Peek()
		fill, ink, corner := inverse, onInverse, radius
		if size.softSelection {
			// Inset only the paint, keeping the full hit area and focus ring.
			fill, ink = navSelectionColor, accentText
			corner -= gap
			r.X += gap
			r.Y += gap
			r.W -= dip2 * gap
			r.H -= dip2 * gap
		}
		if r.W <= dip0 {
			return
		}
		if !size.softSelection && selected != v.page {
			p.Shadow(r, corner, dip0, dip1, dip2, dip0, s.Hex(hex00000026))
		}
		p.Fill(r, p.Theme().Resolve(fill), corner)
		textColor := p.Theme().Resolve(ink)
		p.Clip(r, corner, func() {
			left, top := origin.X, origin.Y
			for i, key := range keys {
				w := widths[i].Get().Width
				if size.rows != nil {
					pos := size.rows.offset(i)
					left, top = origin.X+pos.X, origin.Y+pos.Y
				}
				if left < r.X+r.W && left+w > r.X && top < r.Y+r.H && top+labelHeight > r.Y {
					l := p.ShapeText(v.tabLabel(key, size), font, unconstrainedWidth)
					start := left + (w-l.Width)/centerDivisor
					if key == pageSettings {
						before, after := v.navPadding(key, len(keys))
						start += (before - after) / centerDivisor
					}
					if count != nil {
						n := p.ShapeText(count(key), font, unconstrainedWidth)
						start -= (n.Width + dip4) / centerDivisor
						p.Text(n, start+l.Width+dip4, top+(labelHeight-n.Height)/centerDivisor, textColor)
					}
					p.Text(l, start, top+(labelHeight-l.Height)/centerDivisor-lift, textColor)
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
	if topEdge != nil {
		ui.Watch(topEdge.Get, repaint)
	}
	ui.Watch(v.language.Get, func(_, _ string) { pill.Repaint() })
}

// Animate the existing panel. Rebuilding it on navigation loses input, focus
// and scroll state. MyGo settles immediately when reduced motion is enabled.
func pageArrival(selected *ui.Signal[string]) s.Attr {
	progress := ui.NewAnimated(fullProgress, ui.Animation{Duration: motionMillis160 * time.Millisecond, Ease: ui.EaseOut})
	ui.Watch(selected.Get, func(next, prev string) {
		if prev != emptyString && next != prev {
			progress.Jump(ratio0p78)
			progress.Set(fullProgress)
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
	pending.Set(pending.Peek() + workerStep)
	v.background(func() {
		defer v.post(func() { pending.Set(pending.Peek() - workerStep) })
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
	return v.feedbackAction(emptyString, label, run)
}

func (v *desktopShell) feedbackAction(icon string, label func() string, run func(done func(string))) ui.Element {
	result, done := v.buttonResult()
	return v.actionButton(icon, label, func() {
		done(emptyString)
		run(done)
	}, result)
}

const resultDuration = 1600 * time.Millisecond

func (v *desktopShell) buttonResult() (*ui.Signal[string], func(string)) {
	return v.buttonResultFor(resultDuration)
}

func (v *desktopShell) buttonResultFor(duration time.Duration) (*ui.Signal[string], func(string)) {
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
			cancel = v.window.After(duration, func() { key.Set(emptyString); cancel = nil })
		}
	}
}

func (v *desktopShell) actionButton(icon string, label func() string, run func(), result *ui.Signal[string]) ui.Element {
	pending := ui.NewSignal(emptyCount)
	waiting := func() bool { return pending.Get() > emptyCount }
	return v.progressButton(icon, label, waiting, result).OnClick(func() {
		if pending.Peek() > emptyCount {
			return
		}
		previous := v.actionPending
		v.actionPending = pending
		defer func() { v.actionPending = previous }()
		run()
	})
}

const buttonProgressDelay = motionMillis120 * time.Millisecond

// Dialogs can start work after the trigger's click handler has returned.
func (v *desktopShell) progressButton(icon string, label func() string, waiting func() bool, result *ui.Signal[string]) ui.Element {
	return v.renderProgress(icon, label, waiting, result, buttonProgressDelay)
}
func (v *desktopShell) renderProgress(icon string, label func() string, waiting func() bool, result *ui.Signal[string], delay time.Duration) ui.Element {
	return ui.Button(emptyString).Label(label).Busy(waiting).Children(func() {
		spinning := v.progressOverlay(waiting, delay)
		content := s.Dynamic(func() s.Attr {
			if spinning() || result != nil && result.Get() != emptyString {
				return s.Opacity(dip0)
			}
			return s.Opacity(dip1)
		})
		if icon != emptyString {
			ui.Icon(icons.Must(icon)).Style(content, s.Width(dip16), s.Height(dip16))
		}
		original := ui.Text(label).Style(s.SingleLine(true), content)
		if result != nil {
			// Keep the original as the sizing element even when a shorter
			// translation replaces it. The result cannot move adjacent actions.
			fade := ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: motionMillis120 * time.Millisecond, Ease: ui.EaseOut}})
			original.Style(fade)
			ui.Show(func() bool { return !waiting() && result.Get() != emptyString }, func() {
				ui.Text(v.tr(result.Peek())).Style(s.Attach(s.AnchorCenter, s.AnchorCenter), s.SingleLine(true), s.FontWeight(s.Medium), fade, s.Enter(s.Opacity(dip0)), s.Exit(s.Opacity(dip0)))
			})
		}
	})
}

// Both buttons and the trailing action of a clickable row keep their
// original contents for sizing. The spinner is centered over that space.
func (v *desktopShell) progressOverlay(waiting func() bool, delay time.Duration) func() bool {
	slow := ui.NewSignal(false)
	spinning := func() bool { return slow.Get() || delay == noDelay && waiting() }
	ui.Show(waiting, func() {
		if delay > noDelay {
			cancel := v.window.After(delay, func() { slow.Set(true) })
			ui.OnCleanup(func() { cancel(); slow.Set(false) })
		}
		visible := s.Dynamic(func() s.Attr {
			if spinning() {
				return s.Opacity(dip1)
			}
			return s.Opacity(dip0)
		})
		ui.Box().Style(visible, s.Attach(s.AnchorCenter, s.AnchorCenter), s.Width(dip22), s.Height(dip22), s.Radius(dip11), s.Background(insetColor), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Spinner().Style(s.Width(dip16), s.Height(dip16), s.TextColor(accentText)).Label(v.tr(keyWaitingIo))
		})
	})
	return spinning
}

func pillSwitch(value *ui.Signal[bool], track, off, thumb s.Color) ui.Element {
	toggle := ui.SwitchBase(value)
	drawSwitch(toggle, value, track, off, thumb)
	return toggle
}

func drawSwitch(toggle ui.Element, value *ui.Signal[bool], track, off, thumb s.Color) {
	position := func(on bool) float32 {
		if on {
			return dip16
		}
		return noProgress
	}
	knob := ui.NewAnimated(position(value.Peek()), ui.Animation{Spring: ui.SpringOptions{Duration: motionMillis145 * time.Millisecond, Precision: ratio0p05}})
	tint := ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: motionMillis130 * time.Millisecond, Ease: ui.EaseOut}})
	ui.Watch(value.Get, func(on, _ bool) { knob.Set(position(on)) })
	toggle.Style(s.Width(dip36), s.Height(dip20), s.Radius(dip10), s.Padding(dip2), s.Shadow(s.BoxShadow{Inset: true, Y: dip1, Blur: dip2, Color: s.Hex(hex00000026)}), tint, s.Dynamic(func() s.Attr {
		if value.Get() {
			return s.Background(track)
		}
		return s.Background(off)
	})).Children(func() {
		ui.Box().Style(s.Width(dip16), s.Height(dip16), s.Radius(dip8), s.Shadow(s.BoxShadow{Y: dip1, Blur: dip2, Color: s.Hex(hex00000040)}), tint, ui.LivePose(ui.AnimatedPose{X: knob}), s.Dynamic(func() s.Attr {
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

const (
	phaseOffset        = 2.4
	unconstrainedWidth = 0
	workerStep         = 1
)
