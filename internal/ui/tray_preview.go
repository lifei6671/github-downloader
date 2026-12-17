package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	trayPollInterval = 100 * time.Millisecond
	trayHoverDelay   = 300 * time.Millisecond
	trayLeaveDelay   = 140 * time.Millisecond
	trayPreviewWidth = 250 // 375 physical pixels at 150% scaling.
)

type trayPreview struct {
	panel      *mygo.Window
	entered    time.Time
	last       mygo.Point
	left       time.Time
	suppressed bool
}

// A click dismisses the preview until the pointer leaves the icon.
func (p *trayPreview) dismiss() {
	p.suppressed = true
	p.entered = time.Time{}
	p.left = time.Time{}
	p.closePanel()
}

func (p *trayPreview) closePanel() {
	if p.panel != nil {
		p.panel.Destroy()
		p.panel = nil
	}
}

func (p *trayPreview) hover(now time.Time, pt mygo.Point, icon mygo.Rectangle) bool {
	p.last = pt
	if pt.X < icon.X || pt.Y < icon.Y || pt.X >= icon.X+icon.Width || pt.Y >= icon.Y+icon.Height {
		p.entered = time.Time{}
		p.suppressed = false
		return false
	}
	if p.suppressed {
		return false
	}
	if p.entered.IsZero() {
		p.entered = now
	}
	return now.Sub(p.entered) >= trayHoverDelay
}

// A prevented quit must resume hover detection. Own the outstanding timer
// for precisely the lifetime of the main view, including while hidden.
func (v *desktopShell) watchTray() {
	c := v.controls
	var stop, poll func()
	poll = func() {
		if !c.quitting && c.tray != nil && c.panel == nil {
			v.updateTrayHover(mygo.Screen.CursorScreenPoint())
		}
		interval := trayPollInterval
		if !c.preview.entered.IsZero() || !c.preview.left.IsZero() {
			interval = delayMillis50 * time.Millisecond
		}
		stop = v.window.After(interval, poll)
	}
	stop = v.window.After(trayPollInterval, poll)
	ui.OnCleanup(func() { stop(); c.panelView = nil })
}

func (v *desktopShell) updateTrayHover(pt mygo.Point) {
	c := v.controls
	p := &c.preview
	// Avoid a round trip to the shell for a stationary pointer away from the tray.
	if pt == p.last && p.entered.IsZero() && !p.suppressed && p.panel == nil {
		return
	}
	if !p.previewVisible(time.Now(), pt, c.tray.Bounds()) {
		p.closePanel()
		return
	}
	if p.panel == nil {
		p.panel = mygo.NewFlyout(mygo.FlyoutOptions{
			Tray: c.tray, Placement: mygo.PlacementBottom, Gap: dip8,
			Width: trayPreviewWidth, Height: dip164, FitContent: true,
			MinWidth: trayPreviewWidth, MaxWidth: trayPreviewWidth,
			Shadow: true, CornerRadius: dip12, Content: ui.View(v.trayPanel),
		})
	}
}

// Keep an open preview through brief pointer jitter at the icon boundary.
func (p *trayPreview) previewVisible(now time.Time, pt mygo.Point, icon mygo.Rectangle) bool {
	if p.hover(now, pt, icon) {
		p.left = time.Time{}
		return true
	}
	if p.panel == nil || icon.Width <= dip0 || icon.Height <= dip0 || p.suppressed {
		p.left = time.Time{}
		return false
	}
	if !p.entered.IsZero() {
		p.left = time.Time{}
		return true
	}
	if p.left.IsZero() {
		p.left = now
	}
	if now.Sub(p.left) < trayLeaveDelay {
		return true
	}
	p.left = time.Time{}
	return false
}

type trayDownloads struct {
	rows                    []downloader.Task
	active, waiting, failed int
}

func previewDownloads(tasks []downloader.Task) trayDownloads {
	var d trayDownloads
	for i := range tasks {
		t := &tasks[i]
		switch {
		case taskMatches(t.State, keyActive):
			d.active++
			if len(d.rows) < previewDownloadsCount3 {
				d.rows = append(d.rows, *t)
			}
		case taskMatches(t.State, keyWaiting):
			d.waiting++
		case taskMatches(t.State, keyFailed):
			d.failed++
		}
	}
	return d
}

func (v *desktopShell) trayPanel() {
	c := ui.Current()
	ui.Effect(func() { c.SetTheme(v.window.Theme()) })
	c.Root().Style(s.Background(s.Palette.Surface))
	downloads := ui.NewMemoFunc(func() trayDownloads { return previewDownloads(v.tasks.Get()) }, nil)
	active := func() bool { return downloads.Get().active > emptyCount }
	fade := ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: motionMillis120 * time.Millisecond, Ease: ui.EaseOut}})
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip13), s.Gap(dip10), fade, s.Enter(s.Opacity(dip0))).Children(func() {
		line(func() {
			brandIcon(dip20)
			ui.Text(v.tr(keyTitle)).Style(headingStyle)
		})
		ui.Show(active, func() {
			line(func() {
				ui.Text(v.tr(keyTaskRate)).Style(captionStyle)
				space()
				ui.Text(func() string { return size(speed(v.tasks.Get())) + perSecondSuffix }).Style(s.Font(monospaceFont), s.FontSize(fontSize14), s.FontWeight(s.Medium), s.TextColor(accentText), s.SingleLine(true))
			})
		})
		ui.ForStore(func() []downloader.Task { return downloads.Get().rows }, func(t downloader.Task) string { return t.ID }, v.trayTask)
		ui.Show(func() bool { return !active() }, v.trayIdle)
		ui.Show(func() bool {
			d := downloads.Get()
			return d.active+d.waiting+d.failed > emptyCount
		}, func() {
			line(func() {
				counter := func(key string, n func() int) {
					ui.Text(func() string { return v.tr(key)() + doubleSpace + strconv.Itoa(n()) }).Style(captionStyle, s.SingleLine(true))
				}
				counter(keyActive, func() int { return downloads.Get().active })
				space()
				counter(keyTaskPending, func() int { return downloads.Get().waiting })
				space()
				counter(keyFailed, func() int { return downloads.Get().failed })
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(float32(ratio0p5)), s.Background(separatorColor))
		line(func() {
			ui.Text(v.tr(keyTrayOpen)).Style(captionStyle)
			space()
			ui.Text(v.tr(keyTrayMenu)).Style(captionStyle)
		})
	})
}

func (v *desktopShell) trayTask(item *ui.Store[downloader.Task]) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(dip6)).Children(func() {
		line(func() {
			ui.Text(func() string { return filepath.Base(item.Get().Path) }).TruncateMiddle().Style(flexible, s.SingleLine(true), s.FontSize(fontSize13))
			ui.Text(func() string {
				t := item.Get()
				label := v.tr(t.State)()
				if progress, ok := taskProgress(t); ok {
					percent := fmt.Sprintf(percentFormat, progress)
					if t.State == downloader.StateDownloading {
						return percent
					}
					return label + doubleSpace + percent
				}
				return label
			}).Style(captionStyle, s.Dynamic(func() s.Attr {
				_, ink, _ := taskAppearance(item.Get().State)
				return s.TextColor(ink)
			}), s.SingleLine(true))
		})
		taskBar(item.Get)
	})
}

func trayInfoRow(icon string, label, value func() string, ink s.Attr) {
	line(func() {
		ui.Icon(icons.Must(icon)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(accentText))
		ui.Text(label).Style(flexible, s.SingleLine(true), s.FontSize(fontSize13))
		if value != nil {
			ui.Text(value).Style(s.Font(monospaceFont), s.FontWeight(s.Medium), s.FontSize(fontSize13), ink)
		}
	})
}

func (v *desktopShell) trayIdle() {
	v.trayLatency()
	trayInfoRow(keyDownload, v.tr(keyTrayIdle), nil, s.Of())
	trayInfoRow(iconApps2, v.tr(keyTrayUpdates), func() string {
		n := firstIndex
		for _, card := range v.cards.Get() {
			if card.State == keyUpdateAvailable {
				n++
			}
		}
		return strconv.Itoa(n)
	}, s.TextColor(accentText))
}

func (v *desktopShell) trayLatency() {
	latency := ui.NewMemo(func() time.Duration {
		_, stats := latencySeries(v.clock.Get(), v.observations.Get())
		if stats.responded == emptyCount || v.checking.Get() || countPassed(v.checks.Get(), false) < len(v.checks.Get()) {
			return noProgress
		}
		return stats.average
	})
	trayInfoRow(iconRouter, func() string {
		if latency.Get() > emptyCount {
			return v.tr(keyTrayLatency)()
		}
		return v.conclusion()
	}, func() string {
		if latency.Get() <= emptyCount {
			return emptyString
		}
		return fmt.Sprintf(millisecondFormat, float64(latency.Get())/float64(time.Millisecond))
	}, s.Dynamic(func() s.Attr { return s.TextColor(latencyInk.color(latency.Get(), false)) }))
}

const (
	previewDownloadsCount3 = 3
)
