package ui

import (
	"fmt"
	"math"
	"net/http"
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
		if !o.At.After(now) && now.Sub(o.At) <= trendMinutes*time.Minute && o.IsOfficialRequest() {
			recent = append(recent, o)
		}
	}
	slices.SortFunc(recent, func(a, b network.Observation) int { return a.At.Compare(b.At) })
	var points []sample
	var minute time.Time
	var sum time.Duration
	var count int
	for _, o := range recent {
		if o.Status <= noHTTPStatus {
			continue
		}
		if bucket := o.At.Truncate(time.Minute); len(points) == emptyCount || !bucket.Equal(minute) {
			minute, sum, count = bucket, noLatency, emptyCount
			points = append(points, sample{})
		}
		sum += o.Duration
		count++
		points[len(points)-lastIndexOffset] = sample{o.At, float64(sum) / float64(count) / float64(time.Millisecond)}
	}
	return points, requestStats(recent)
}

type plotRange struct{ low, high float64 }

func chartRange(points []sample, latency bool) plotRange {
	if len(points) == emptyCount {
		return plotRange{}
	}
	lo, hi := points[firstIndex].value, points[firstIndex].value
	for _, pt := range points[secondIndex:] {
		lo = min(lo, pt.value)
		hi = max(hi, pt.value)
	}
	if !latency {
		return plotRange{noLatency, hi}
	}
	// Three equally spaced, rounded ticks with headroom on both sides.
	step := max(minChartStep, math.Ceil(max((hi-lo)*ratio0p65, hi*ratio0p25)/chartStep)*chartStep)
	mid := math.Round((lo+hi)/centerDivisor/step) * step
	step = max(step, math.Ceil((max(mid-lo, hi-mid)+chartStepPadding)/chartStep)*chartStep)
	base := max(ratio0p0, mid-step)
	return plotRange{base, base + dip2*step}
}

// A shared tangent on both sides of a reading avoids a flat spot at
// every marker. Limit it to the smaller slope to avoid invented peaks.
func latencySlope(points []sample, i int, position func(sample) ui.Point) float32 {
	if i == firstIndex || i == len(points)-lastIndexOffset {
		return noSlope
	}
	a, b, c := position(points[i-indexStep]), position(points[i]), position(points[i+indexStep])
	if a.X >= b.X || b.X >= c.X {
		return noSlope
	}
	left, right := (b.Y-a.Y)/(b.X-a.X), (c.Y-b.Y)/(c.X-b.X)
	if left > noSlope && right > noSlope {
		return min(left, right)
	}
	if left < noSlope && right < noSlope {
		return max(left, right)
	}
	return noSlope
}

func (v *desktopShell) trend(clock *ui.Signal[time.Time], window time.Duration, series func() []sample) {
	data := ui.NewMemoFunc(series, nil)
	latency := window > time.Minute
	axis := ui.NewMemo(func() plotRange { return chartRange(data.Get(), latency) })
	label := s.Of(s.FontSize(fontSize12), s.TextColor(s.Hex(hexE3F5F1)))
	ui.Box().Style(s.Width(s.Fill), s.Grow(flexUnit), s.MinHeight(dip64), s.Gap(dip8),
		s.Columns(s.Tracks(s.FitContent(), s.Fr(flexUnit))), s.Rows(s.Tracks(s.Fr(flexUnit), s.FitContent()))).Children(func() {
		ui.Show(func() bool { return axis.Get().high > noLatency }, func() {
			ui.Column().Style(s.Justify(s.SpaceBetween), s.Shrink(dip0)).Children(func() {
				if latency {
					for _, factor := range []float64{fullProgress, ratio0p5, noProgress} {
						ui.Text(func() string {
							return fmt.Sprintf(millisecondFormat, axis.Get().low+factor*(axis.Get().high-axis.Get().low))
						}).Style(label)
					}
				} else {
					for _, factor := range []float64{fullProgress, ratio0p5} {
						ui.Text(func() string { return size(int64(axis.Get().high*factor)) + perSecondSuffix }).Style(label)
					}
					ui.Text(zeroText).Style(label)
				}
			})
		})
		var end time.Time
		var points []sample
		var bounds plotRange
		plot := ui.Box().Style(s.ColumnStart(dip2), s.RowStart(dip1)).Draw(func(p *ui.Painter, r ui.Rect) {
			for _, y := range []float32{r.Y + dip8, r.Y + r.H/centerDivisor, r.Y + r.H - dip8} {
				for x := r.X; x < r.X+r.W-dip3; x += dip7 {
					p.Line(x, y, x+dip3, y, ratio0p6, s.Hex(hexFFFFFF38))
				}
			}
			mint := s.Hex(hex9CF2CF)
			position := func(pt sample) ui.Point {
				return ui.Point{X: r.X + dip5 + (r.W-dip10)*(fullProgress-float32(end.Sub(pt.at))/float32(window)), Y: r.Y + r.H - dip8 - (r.H-dip16)*float32((pt.value-bounds.low)/max(ratio1p0, bounds.high-bounds.low))}
			}
			for i := firstIndex; i < len(points); {
				start := position(points[i])
				a := start
				path := new(ui.Path).MoveTo(a.X, a.Y)
				j := i + indexStep
				for j < len(points) && (latency || points[j].at.Sub(points[j-indexStep].at) <= window/gapDivisor) {
					b := position(points[j])
					dx := (b.X - a.X) / cubicDivisor
					y1, y2 := a.Y, b.Y
					if latency {
						y1 += dx * latencySlope(points, j-indexStep, position)
						y2 -= dx * latencySlope(points, j, position)
					}
					path.CubeTo(a.X+dx, y1, a.X+dip2*dx, y2, b.X, b.Y)
					a = b
					j++
				}
				if j > i+indexStep {
					p.StrokePath(path, dip2, mint)
					path.LineTo(a.X, r.Y+r.H).LineTo(start.X, r.Y+r.H).Close()
					p.FillPathGradient(path, ui.LinearGradient{From: s.Hex(hex90FFCC49), To: s.Hex(hex90FFCC00), Angle: gradientAngle180})
				}
				if latency {
					for _, pt := range points[i : j-indexStep] {
						pos := position(pt)
						p.FillPath(new(ui.Path).Circle(pos.X, pos.Y, dip3), mint)
					}
					p.FillPath(new(ui.Path).Circle(a.X, a.Y, dip5), s.Hex(hex097B53))
					p.FillPath(new(ui.Path).Circle(a.X, a.Y, dip3), white)
				} else {
					p.FillPath(new(ui.Path).Circle(a.X, a.Y, dip3), mint)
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
		intervals := defaultIntervals
		if window == time.Minute {
			intervals = compactIntervals
		}
		ui.Row().Style(rowStyle, s.Gap(dip0), s.ColumnStart(dip2), s.RowStart(dip2)).Children(func() {
			for i := firstIndex; i <= intervals; i++ {
				if i > firstIndex {
					space()
				}
				ui.Text(func() string {
					offset := window * time.Duration(intervals-i) / time.Duration(intervals)
					if window == time.Minute {
						if offset == firstIndex {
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
	return c.Error == emptyString && (c.Status >= http.StatusOK && c.Status < http.StatusBadRequest || cdnRootResponse(c))
}
func countPassed(checks []network.Check, baseline bool) int {
	n := firstIndex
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
	ring := ui.Column().Style(s.Width(s.Fill), s.Grow(flexUnit), s.Justify(s.Center), s.Align(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X+r.W/centerDivisor, r.Y+r.H/centerDivisor
		radius := min(float32(dip72), min(r.H, r.W)/centerDivisor-dip5)
		if radius <= dip0 {
			return
		}
		stats := latest.Get()
		theme := p.Theme()
		// Paint completed checks under passes so only pending checks stay gray.
		stroke := func(count int, color s.Color) {
			if count == total {
				p.StrokePath(new(ui.Path).Circle(x, y, radius), dip8, color)
				return
			}
			arc := new(ui.Path).Cap(ui.ButtCap).MoveTo(x, y-radius)
			for i := firstSegment; i <= count*arcSegments; i++ {
				a := fullCircleFactor * math.Pi * float64(i) / float64(total*arcSegments)
				arc.LineTo(x+radius*float32(math.Sin(a)), y-radius*float32(math.Cos(a)))
			}
			p.StrokePath(arc, dip8, color)
		}
		if stats.checked < total {
			stroke(total, theme.SurfaceHover)
		}
		if stats.checked > stats.passed {
			stroke(stats.checked, theme.Danger)
		}
		if stats.passed > emptyCount {
			stroke(stats.passed, theme.Resolve(accentText))
		}
	})
	ring.Role(ui.RoleImage).Label(func() string {
		r := latest.Get()
		return fmt.Sprintf(v.tr(keyRingSummary)(), r.passed, r.checked-r.passed, total-r.checked)
	})
	ring.Children(func() {
		ui.Show(func() bool { return latest.Get().checked > emptyCount }, func() {
			ui.Text(func() string { return fmt.Sprintf(countFormat, latest.Get().passed, total) }).Style(s.Font(monospaceFont), s.FontSize(fontSize24), s.FontWeight(s.Semibold))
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
			}).Style(s.FontSize(fontSize13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
		})
	})
	ui.Watch(latest.Get, func(_, _ result) { ring.Repaint() })
}

const (
	arcSegments      = 32
	chartStep        = 10
	chartStepPadding = 1
	defaultIntervals = 3
	gapDivisor       = 15
	compactIntervals = 2
	cubicDivisor     = 3
	firstSegment     = 1
	fullCircleFactor = 2
	minChartStep     = 10.0

	noSlope = 0
)
