package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

type routeStep struct {
	route network.AssetRoute
	pos   int
}

func (step routeStep) index() int {
	order := network.DefaultAssetOrder()
	return slices.Index(order[:], step.route)
}

func routeSteps(current func() network.AssetOrder, render func(routeStep)) {
	ui.For(func() []routeStep {
		order := current()
		return []routeStep{{order[firstRoute], firstRoute}, {order[secondRoute], secondRoute}, {order[thirdRoute], thirdRoute}}
	}, func(item routeStep) routeStep { return item }, render)
}

func (v *desktopShell) moveRoute(route network.AssetRoute, to int) {
	p := v.prefs.Peek()
	order := p.AssetOrder[:]
	from := slices.Index(order, route)
	if from < firstIndex || from == to || to < firstIndex || to >= len(order) || v.saving.Peek() {
		return
	}
	p.AssetOrder = reorderRoutes(p.AssetOrder, from, to)
	v.savePreferences(p)
}

func reorderRoutes(order network.AssetOrder, from, to int) network.AssetOrder {
	moveItem(order[:], from, to)
	return order
}

func moveItem[T any](order []T, from, to int) {
	item := order[from]
	if from < to {
		copy(order[from:to], order[from+indexStep:to+indexStep])
	} else {
		copy(order[to+indexStep:from+indexStep], order[to:from])
	}
	order[to] = item
}

// Keep the drop surface stationary. A handle captures the press point, so
// movement is relative to the grab, even when it is at the edge of a card.
type orderDrag struct {
	root        ui.Element
	vertical    bool
	gap         float32
	from, to    *ui.Signal[int]
	offset      []*ui.Animated
	start, step float32
	pressed     int
	shell       *desktopShell
	commit      func(int, int)
}

func (v *desktopShell) orderDrag(vertical bool, count int, gap float32, commit func(int, int)) *orderDrag {
	d := &orderDrag{vertical: vertical, gap: gap, shell: v, commit: commit, from: ui.NewSignal(missingIndex), to: ui.NewSignal(missingIndex)}
	for range count {
		d.offset = append(d.offset, ui.NewAnimated(dip0, ui.Animation{Duration: motionMillis145 * time.Millisecond, Ease: ui.EaseOut}))
	}
	return d
}

func (d *orderDrag) bind(root ui.Element) {
	d.root = root
	v := d.shell
	// A save may finish between two frames. Track the drop itself as well
	// as the busy flag, and only rebase if the saved order was applied.
	pending := ui.NewSignal(false)
	before := v.prefs.Peek()
	changed := func() bool {
		after := v.prefs.Peek()
		return after.AssetOrder != before.AssetOrder || !slices.Equal(after.Relays, before.Relays)
	}
	ui.Watch(func() bool { return pending.Get() && !v.saving.Get() }, func(ready, _ bool) {
		if ready {
			pending.Set(false)
			d.reset(changed())
		}
	})
	root.OnDragMove(func(src *orderDrag, p ui.Point) {
		if src == d {
			d.move(p, false)
		}
	}).OnDrop(func(src *orderDrag, p ui.Point) {
		if src != d || v.saving.Peek() {
			return
		}
		// MyGo ends the drag before dispatching Drop.
		d.from.Set(d.pressed)
		d.move(p, true)
		from, to := d.from.Peek(), d.to.Peek()
		if from == to {
			d.reset(false)
			return
		}
		before = v.prefs.Peek()
		d.commit(from, to)
		if v.saving.Peek() {
			pending.Set(true)
		} else {
			d.reset(changed())
		}
	})
}

func (d *orderDrag) axis(p ui.Point) float32 {
	if d.vertical {
		return p.Y
	}
	return p.X
}

func (d *orderDrag) move(p ui.Point, drop bool) {
	r := d.root.Bounds()
	length := r.W
	if d.vertical {
		length = r.H
	}
	step := (length + d.gap) / float32(len(d.offset))
	from := d.from.Peek()
	if step <= dip0 || from < firstIndex {
		return
	}
	d.step = step
	delta := d.axis(p) - d.axis(ui.Point{X: r.X, Y: r.Y}) - d.start
	delta = min(max(delta, -float32(from)*step), float32(len(d.offset)-lastIndexOffset-from)*step)
	to := int(math.Round(float64(float32(from) + delta/step)))
	d.to.Set(to)
	snap := float32(to-from) * step
	// A small attraction zone avoids jitter, without lag on free motion.
	distance := float32(math.Abs(float64(delta - snap)))
	if distance < snapThreshold {
		delta = snap + (delta-snap)*max(dip0, (distance-dip4)/dip8)
	}
	for i, x := range d.offset {
		switch {
		case i == from && !drop:
			x.Jump(delta)
		case i == from:
			x.Set(snap)
		case from < i && i <= to:
			x.Set(-step)
		case to <= i && i < from:
			x.Set(step)
		default:
			x.Set(dip0)
		}
	}
}

func (d *orderDrag) reset(applied bool) {
	// Rebase the in-flight translations onto the new slots before settling.
	if applied {
		offsets := make([]float32, len(d.offset))
		for i, x := range d.offset {
			next := d.position(i)
			offsets[next] = x.Peek() + float32(i-next)*d.step
		}
		for i, x := range d.offset {
			x.Jump(offsets[i])
		}
	}
	d.from.Set(missingIndex)
	d.to.Set(missingIndex)
	for _, x := range d.offset {
		x.Set(dip0)
	}
}

func (d *orderDrag) position(i int) int {
	from, to := d.from.Get(), d.to.Get()
	switch {
	case i == from:
		return to
	case from < i && i <= to:
		return i - indexStep
	case to <= i && i < from:
		return i + indexStep
	}
	return i
}

func (d *orderDrag) style(i int) s.Attr {
	pose := ui.AnimatedPose{X: d.offset[i]}
	if d.vertical {
		pose = ui.AnimatedPose{Y: d.offset[i]}
	}
	return s.Of(ui.LivePose(pose), s.Dynamic(func() s.Attr {
		if d.from.Get() != i {
			return s.Of()
		}
		return s.Of(s.ZIndex(dip2), s.Background(s.Palette.Surface), s.Radius(dip14), s.Shadow(s.BoxShadow{Y: dip5, Blur: dip16, Color: pair(hex004BC326, hex00000060)}), s.Cursor(s.CursorGrabbing))
	}))
}

func (d *orderDrag) grip(i int, name func() string) {
	active := func() bool { return d.from.Get() == i }
	label := func() string { return fmt.Sprintf(d.shell.tr(keyDragOrder)(), name()) }
	// Only this hit area is draggable. The painted dots stay attached to
	// the moving row while MyGo drags an invisible handle.
	ui.Box().Style(s.Width(dip24), s.Height(dip24), s.Shrink(dip0), s.Cursor(s.CursorGrab)).Draw(func(p *ui.Painter, r ui.Rect) {
		color := pair(hex858DA4, hexA3ABC0)
		if active() {
			color = accentText
		}
		for x := range dip2 {
			for y := range dip3 {
				p.FillPath(new(ui.Path).Circle(r.X+dip10+dip4*float32(x), r.Y+dip8+dip4*float32(y), dip1p2), p.Theme().Resolve(color))
			}
		}
	}).Children(func() {
		// Tab can focus the grip for arrow keys. A pointer press only starts a drag.
		ui.Box().Focusable().KeepFocus().Label(label).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(dip8), s.Cursor(s.CursorGrab), s.Dynamic(func() s.Attr {
			if active() {
				return s.Cursor(s.CursorGrabbing)
			}
			return s.Of()
		})).OnPointer(func(e ui.PointerEvent) {
			if e.Kind == ui.PointerPress {
				r := d.root.Bounds()
				d.start = d.axis(e.Window) - d.axis(ui.Point{X: r.X, Y: r.Y}) - d.offset[i].Peek()
			}
		}).DragFrom(func() any {
			if d.shell.saving.Peek() {
				return nil
			}
			return d
		}).OnDragging(func(on bool) {
			if on {
				d.pressed = i
				d.from.Set(i)
				d.to.Set(i)
			} else {
				d.reset(false)
			}
		}).OnKey(func(e ui.KeyEvent) bool {
			if d.from.Peek() >= firstIndex || d.shell.saving.Peek() {
				return false
			}
			prev, next := ui.KeyLeft, ui.KeyRight
			if d.vertical {
				prev, next = ui.KeyUp, ui.KeyDown
			}
			switch e.Key {
			case prev:
				if i > firstIndex {
					d.commit(i, i-indexStep)
				}
			case next:
				if i+indexStep < len(d.offset) {
					d.commit(i, i+indexStep)
				}
			default:
				return false
			}
			return true
		})
	})
}

func (v *desktopShell) routeGrid(gap float32, heading func(func() network.AssetOrder), render func(routeStep, func() string, func())) {
	current := func() network.AssetOrder { return v.prefs.Get().AssetOrder }
	d := v.orderDrag(false, dip3, gap, func(from, to int) { v.moveRoute(v.prefs.Peek().AssetOrder[from], to) })
	preview := func() network.AssetOrder {
		order := current()

		if from, to := d.from.Get(), d.to.Get(); from >= firstIndex && to >= firstIndex && from != to {
			return reorderRoutes(order, from, to)
		}
		return order
	}
	if heading != nil {
		heading(preview)
	}
	grid := ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(dip3, s.Fr(flexUnit))), s.Gap(gap), s.Grow(flexUnit))
	d.bind(grid)
	grid.Children(func() {
		routeSteps(current, func(step routeStep) {
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(dip0), d.style(step.pos)).Children(func() {
				render(step, v.routeRole(step.route, preview), func() { d.grip(step.pos, v.tr(routeKey(step.route))) })
			})
		})
	})
}

func routeKey(route network.AssetRoute) string {
	switch route {
	case network.PreferredIP:
		return keyRouteMainStep
	case network.SystemDNS:
		return keyRouteDnsStep
	default:
		return keyRouteRelayStep
	}
}

func (v *desktopShell) routeEnabled(route network.AssetRoute) bool {
	switch route {
	case network.PreferredIP:
		return v.mapping.Get()
	case network.ThirdParty:
		if v.fallback.Get() {
			for _, choice := range v.prefs.Get().Relays {
				if choice.Enabled {
					return true
				}
			}
		}
		return false
	default:
		return true
	}
}

func (v *desktopShell) routeRole(route network.AssetRoute, preview func() network.AssetOrder) func() string {
	return func() string {
		if !v.routeEnabled(route) {
			return keyFallbackDisabled
		}
		rank := firstIndex
		for _, earlier := range preview() {
			if earlier == route {
				break
			}
			if v.routeEnabled(earlier) {
				rank++
			}
		}
		return []string{keyRoutePrimary, keyRouteSecondary, keyRouteBackup}[rank]
	}
}

func (v *desktopShell) routeBadge(role func() string) {
	ui.Text(func() string { return v.tr(role())() }).Style(s.Dynamic(func() s.Attr {
		switch role() {
		case keyRoutePrimary:
			return badgeStyle(latencyInk.fast, latencyFill.fast)
		case keyRouteSecondary:
			return badgeStyle(latencyInk.moderate, latencyFill.moderate)
		case keyRouteBackup:
			return badgeStyle(latencyInk.slow, latencyFill.slow)
		default:
			return badgeStyle(s.Palette.TextMuted, pair(hexE4E4E9, hex2E3135))
		}
	}), s.FontWeight(s.Medium))
}

func (v *desktopShell) downloadPath() string {
	var names []string
	order := v.prefs.Get().AssetOrder
	if v.proxyActive() {
		for _, route := range order.ProxyRoutes() {
			if route == network.OfficialProxy {
				names = append(names, v.tr(keyProxyOfficial)())
			} else if v.routeEnabled(route) {
				names = append(names, v.tr(keyProxyRelay)())
			}
		}
		return strings.Join(names, arrowSeparator)
	}
	for _, route := range order {
		if v.routeEnabled(route) {
			names = append(names, v.tr(routeKey(route))())
		}
	}
	return strings.Join(names, arrowSeparator)
}

func (v *desktopShell) orderSettings() {
	ui.Show(v.proxyActive, func() {
		ui.Row().Style(panelStyle, preferenceStyle).Children(func() {
			ui.Text(v.tr(keyRouteOrder)).Style(headingStyle)
			ui.Text(v.downloadPath).Style(labelStyle, flexible)
		})
	})
	ui.Show(func() bool { return !v.proxyActive() }, v.directOrderSettings)
}
func (v *desktopShell) directOrderSettings() {
	ui.Column().Style(panelStyle, s.Padding(dip12, dip16), s.Gap(dip8), s.Shrink(dip0)).Children(func() {
		line(func() {
			ui.Text(v.tr(keyRouteOrder)).Style(headingStyle)
			ui.Text(v.tr(keyRouteDrag)).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
			v.ioButton(v.tr(keyRouteReset), func() { p := v.prefs.Peek(); p.AssetOrder = network.DefaultAssetOrder(); v.savePreferences(p) }).Style(controlStyle, s.Height(dip26), s.FontSize(fontSize12), s.Padding(dip0, dip10)).Disabled(func() bool { return v.saving.Get() || v.prefs.Get().AssetOrder == network.DefaultAssetOrder() })
		})
		v.routeGrid(dip8, nil, func(step routeStep, role func() string, grip func()) {
			name := v.tr(routeKey(step.route))
			card := ui.Row().Style(rowStyle, s.MinWidth(dip0), s.Background(insetColor), s.Radius(dip14), s.Padding(dip6, dip4), s.Gap(dip2))
			card.Children(func() {
				ui.Box().Style(s.Width(dip24))
				ui.Column().Style(flexible, s.Align(s.Center), s.Gap(dip2)).Children(func() {
					ui.Text(name).Style(s.FontSize(fontSize13), s.FontWeight(s.Medium), s.SingleLine(true)).TooltipTruncated()
					v.routeBadge(role)
				})
				grip()
			})
		})
	})
}

const (
	firstRoute = 0

	secondRoute   = 1
	snapThreshold = 12
	thirdRoute    = 2
)
