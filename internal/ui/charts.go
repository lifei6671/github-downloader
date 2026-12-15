package ui

import (
	"fmt"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

type sample struct {
	at    time.Time
	value float64
}

// Preserve the actual response times. Combine bursts in the same minute
// for drawing only, leaving the request-weighted statistics untouched.
func latencySeries(now time.Time, observations []network.Observation) ([]sample, requestSummary) {
	var recent []network.Observation
	for _, o := range observations {
		if !o.At.After(now) && now.Sub(o.At) <= 30*time.Minute && o.IsOfficialRequest() {
			recent = append(recent, o)
		}
	}
	slices.SortFunc(recent, func(a, b network.Observation) int { return a.At.Compare(b.At) })
	var points []sample
	var minute time.Time
	var sum time.Duration
	var count int
	for _, o := range recent {
		if o.Status <= 0 {
			continue
		}
		if bucket := o.At.Truncate(time.Minute); len(points) == 0 || !bucket.Equal(minute) {
			minute, sum, count = bucket, 0, 0
			points = append(points, sample{})
		}
		sum += o.Duration
		count++
		points[len(points)-1] = sample{o.At, float64(sum) / float64(count) / float64(time.Millisecond)}
	}
	return points, requestStats(recent)
}

type plotRange struct{ low, high float64 }

func chartRange(points []sample, latency bool) plotRange {
	if len(points) == 0 {
		return plotRange{}
	}
	lo, hi := points[0].value, points[0].value
	for _, pt := range points[1:] {
		lo = min(lo, pt.value)
		hi = max(hi, pt.value)
	}
	if !latency {
		return plotRange{0, hi}
	}
	// Three equally spaced, rounded ticks with headroom on both sides.
	step := max(10.0, math.Ceil(max((hi-lo)*.65, hi*.25)/10)*10)
	mid := math.Round((lo+hi)/2/step) * step
	step = max(step, math.Ceil((max(mid-lo, hi-mid)+1)/10)*10)
	base := max(0.0, mid-step)
	return plotRange{base, base + 2*step}
}

// A shared tangent on both sides of a reading avoids a flat spot at
// every marker. Limit it to the smaller slope to avoid invented peaks.
func latencySlope(points []sample, i int, position func(sample) ui.Point) float32 {
	if i == 0 || i == len(points)-1 {
		return 0
	}
	a, b, c := position(points[i-1]), position(points[i]), position(points[i+1])
	if a.X >= b.X || b.X >= c.X {
		return 0
	}
	left, right := (b.Y-a.Y)/(b.X-a.X), (c.Y-b.Y)/(c.X-b.X)
	if left > 0 && right > 0 {
		return min(left, right)
	}
	if left < 0 && right < 0 {
		return max(left, right)
	}
	return 0
}

func (v *desktopShell) trend(clock *ui.Signal[time.Time], window time.Duration, series func() []sample) {
	data := ui.NewMemoFunc(series, nil)
	latency := window > time.Minute
	axis := ui.NewMemo(func() plotRange { return chartRange(data.Get(), latency) })
	label := s.Of(s.FontSize(12), s.TextColor(s.Hex(hexE3F5F1)))
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(64), s.Gap(8),
		s.Columns(s.Tracks(s.FitContent(), s.Fr(1))), s.Rows(s.Tracks(s.Fr(1), s.FitContent()))).Children(func() {
		ui.Show(func() bool { return axis.Get().high > 0 }, func() {
			ui.Column().Style(s.Justify(s.SpaceBetween), s.Shrink(0)).Children(func() {
				if latency {
					for _, factor := range []float64{1, .5, 0} {
						ui.Text(func() string {
							return fmt.Sprintf(millisecondFormat, axis.Get().low+factor*(axis.Get().high-axis.Get().low))
						}).Style(label)
					}
				} else {
					for _, factor := range []float64{1, .5} {
						ui.Text(func() string { return size(int64(axis.Get().high*factor)) + perSecondSuffix }).Style(label)
					}
					ui.Text(zeroText).Style(label)
				}
			})
		})
		var end time.Time
		var points []sample
		var bounds plotRange
		plot := ui.Box().Style(s.ColumnStart(2), s.RowStart(1)).Draw(func(p *ui.Painter, r ui.Rect) {
			for _, y := range []float32{r.Y + 8, r.Y + r.H/2, r.Y + r.H - 8} {
				for x := r.X; x < r.X+r.W-3; x += 7 {
					p.Line(x, y, x+3, y, .6, s.Hex(hexFFFFFF38))
				}
			}
			mint := s.Hex(hex9CF2CF)
			position := func(pt sample) ui.Point {
				return ui.Point{X: r.X + 5 + (r.W-10)*(1-float32(end.Sub(pt.at))/float32(window)), Y: r.Y + r.H - 8 - (r.H-16)*float32((pt.value-bounds.low)/max(1.0, bounds.high-bounds.low))}
			}
			for i := 0; i < len(points); {
				start := position(points[i])
				a := start
				path := new(ui.Path).MoveTo(a.X, a.Y)
				j := i + 1
				for j < len(points) && (latency || points[j].at.Sub(points[j-1].at) <= window/15) {
					b := position(points[j])
					dx := (b.X - a.X) / 3
					y1, y2 := a.Y, b.Y
					if latency {
						y1 += dx * latencySlope(points, j-1, position)
						y2 -= dx * latencySlope(points, j, position)
					}
					path.CubeTo(a.X+dx, y1, a.X+2*dx, y2, b.X, b.Y)
					a = b
					j++
				}
				if j > i+1 {
					p.StrokePath(path, 2, mint)
					path.LineTo(a.X, r.Y+r.H).LineTo(start.X, r.Y+r.H).Close()
					p.FillPathGradient(path, ui.LinearGradient{From: s.Hex(hex90FFCC49), To: s.Hex(hex90FFCC00), Angle: 180})
				}
				if latency {
					for _, pt := range points[i : j-1] {
						pos := position(pt)
						p.FillPath(new(ui.Path).Circle(pos.X, pos.Y, 3), mint)
					}
					p.FillPath(new(ui.Path).Circle(a.X, a.Y, 5), s.Hex(hex097B53))
					p.FillPath(new(ui.Path).Circle(a.X, a.Y, 3), white)
				} else {
					p.FillPath(new(ui.Path).Circle(a.X, a.Y, 3), mint)
				}
				i = j
			}
		})
		ui.Effect(func() {
			end = clock.Get()
			points = data.Get()
			bounds = axis.Get()
			plot.Repaint()
		})
		intervals := 3
		if window == time.Minute {
			intervals = 2
		}
		ui.Row().Style(rowStyle, s.Gap(0), s.ColumnStart(2), s.RowStart(2)).Children(func() {
			for i := 0; i <= intervals; i++ {
				if i > 0 {
					space()
				}
				ui.Text(func() string {
					offset := window * time.Duration(intervals-i) / time.Duration(intervals)
					if window == time.Minute {
						if offset == 0 {
							return v.tr(keyTaskNow)()
						}
						return clock.Get().Add(-offset).Format(clockSecondsLayout)
					}
					return clock.Get().Add(-offset).Format(clockLayout)
				}).Style(label)
			}
		})
	})
}

func passed(c network.Check) bool {
	// A CDN root can have no document. Only the HTTPS path was tested.
	return c.Error == emptyString && (c.Status >= 200 && c.Status < 400 || cdnRootResponse(c))
}
func countPassed(checks []network.Check, baseline bool) int {
	n := 0
	for _, c := range checks {
		if baseline {
			if c.Baseline == nil {
				continue
			}
			c = *c.Baseline
		}
		if passed(c) {
			n++
		}
	}
	return n
}

func (v *desktopShell) checkRing() {
	total := len(network.DiagnosticHosts())
	type result struct{ checked, passed int }
	latest := ui.NewMemo(func() result {
		var r result
		for _, host := range network.DiagnosticHosts() {
			if c, ok := latestCheck(v.checks.Get(), host); ok {
				r.checked++
				if passed(c) {
					r.passed++
				}
			}
		}
		return r
	})
	ring := ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Justify(s.Center), s.Align(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W/2, r.Y+r.H/2
		radius := min(float32(72), min(r.H, r.W)/2-5)
		if radius <= 0 {
			return
		}
		stats := latest.Get()
		theme := p.Theme()
		// Paint completed checks under passes so only pending checks stay gray.
		stroke := func(count int, color s.Color) {
			if count == total {
				p.StrokePath(new(ui.Path).Circle(x, y, radius), 8, color)
				return
			}
			arc := new(ui.Path).Cap(ui.ButtCap).MoveTo(x, y-radius)
			for i := 1; i <= count*32; i++ {
				a := 2 * math.Pi * float64(i) / float64(total*32)
				arc.LineTo(x+radius*float32(math.Sin(a)), y-radius*float32(math.Cos(a)))
			}
			p.StrokePath(arc, 8, color)
		}
		if stats.checked < total {
			stroke(total, theme.SurfaceHover)
		}
		if stats.checked > stats.passed {
			stroke(stats.checked, theme.Danger)
		}
		if stats.passed > 0 {
			stroke(stats.passed, theme.Resolve(accentText))
		}
	})
	ring.Role(ui.RoleImage).Label(func() string {
		r := latest.Get()
		return fmt.Sprintf(v.tr(keyRingSummary)(), r.passed, r.checked-r.passed, total-r.checked)
	})
	ring.Children(func() {
		ui.Show(func() bool { return latest.Get().checked > 0 }, func() {
			ui.Text(func() string { return fmt.Sprintf(countFormat, latest.Get().passed, total) }).Style(s.Font(monospaceFont), s.FontSize(24), s.FontWeight(s.Semibold))
			ui.Text(func() string {
				if v.checking.Get() {
					return v.tr(keyChecking)()
				}
				return v.tr(keyPassed)()
			}).Style(captionStyle)
		}, func() {
			ui.Text(func() string {
				if v.checking.Get() {
					return v.tr(keyChecking)()
				}
				return v.tr(keyNotChecked)()
			}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
		})
	})
	ui.Watch(latest.Get, func(_, _ result) { ring.Repaint() })
}
