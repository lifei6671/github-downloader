package ui

import (
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
)

const trayControlsWidth = 360

func (c *windowControls) dismissTray() {
	c.preview.dismiss()
	if c.panel != nil {
		c.panel.Destroy()
	}
}

func (c *windowControls) togglePanel() {
	if c.panel != nil || c.quitting || c.panelView == nil {
		c.dismissTray()
		return
	}
	c.preview.dismiss()
	panel := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: c.tray, Placement: mygo.PlacementBottom, Gap: dip8,
		Width: trayControlsWidth, Height: dip350, FitContent: true,
		MinWidth: trayControlsWidth, MaxWidth: trayControlsWidth,
		Focusable: true, Shadow: true, CornerRadius: dip14, Content: ui.View(c.panelView),
	})
	c.panel = panel
	// A focusable flyout also closes on Escape, focus loss or an outside click.
	panel.OnClosed(func() {
		if c.panel == panel {
			c.panel = nil
		}
	})
}

type trayQueue struct {
	rows                []downloader.Task
	total               int
	canPause, canResume bool
}

func panelQueue(tasks []downloader.Task) trayQueue {
	var q trayQueue
	var waiting []downloader.Task
	for i := range tasks {
		t := &tasks[i]
		switch {
		case taskMatches(t.State, keyActive):
			if len(q.rows) < panelQueueCount3 {
				q.rows = append(q.rows, *t)
			}
		case taskMatches(t.State, keyWaiting):
			if len(waiting) < panelQueueCount3 {
				waiting = append(waiting, *t)
			}
		default:
			continue
		}
		q.total++
		q.canPause = q.canPause || canPause(*t)
		q.canResume = q.canResume || t.State == downloader.StatePaused
	}
	q.rows = append(q.rows, waiting[:min(len(waiting), trayRowLimit-len(q.rows))]...)
	return q
}

func (v *desktopShell) trayControls(show, quit func()) {
	c := ui.Current()
	ui.Effect(func() { c.SetTheme(v.window.Theme()) })
	c.Root().Style(s.Background(s.Palette.Surface))
	v.trayWindow = c
	ui.OnCleanup(func() { v.trayWindow = nil })
	v.toastViewport()
	queue := ui.NewMemoFunc(func() trayQueue { return panelQueue(v.tasks.Get()) }, nil).Get
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip16), s.Gap(dip12)).Children(func() {
		line(func() {
			brandIcon(dip28)
			ui.Text(v.tr(keyTitle)).Style(headingStyle)
			space()
			ui.Text(buildVersion()).Style(captionStyle, s.Font(monospaceFont))
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(dip126), s.Radius(dip10), s.Padding(dip12), s.Gap(dip8), nightFill).Children(func() {
			line(func() {
				ui.Text(v.tr(keyTaskRate)).Style(captionStyle, s.TextColor(s.Hex(hexC3C6D7)))
				space()
				ui.Text(func() string { return size(speed(v.tasks.Get())) + perSecondSuffix }).Style(metricStyle, s.Font(monospaceFont), s.FontSize(fontSize20))
			})
			v.trend(v.clock, time.Minute, v.speedHistory.Get)
		})
		v.trayLatency()
		line(func() {
			ui.Text(v.tr(keyDownloads)).Style(headingStyle)
			ui.Text(func() string { return strconv.Itoa(queue().total) }).Style(captionStyle)
			space()
			ui.Button(v.tr(keyViewAll)).Style(quietButtonStyle, s.FontSize(fontSize13), s.Height(dip28), s.TextColor(accentText)).OnClick(func() {
				v.showDownloads()
				show()
			})
		})
		ui.Show(func() bool { return queue().total == emptyCount }, func() {
			trayInfoRow(keyDownload, v.tr(keyTrayIdle), nil, s.Of())
		})
		ui.ForStore(func() []downloader.Task { return queue().rows }, func(t downloader.Task) string { return t.ID }, v.trayControlTask)
		ui.Box().Style(s.Width(s.Fill), s.Height(float32(ratio0p5)), s.Background(separatorColor))
		line(func() {
			ui.Button(v.tr(keyShowWindow)).Style(primaryStyle).OnClick(show)
			space()
			ui.Show(func() bool { return !queue().canPause && queue().canResume }, func() {
				v.batchButton(v.tasks.Get, keyResumeAll)
			}, func() {
				v.batchButton(v.tasks.Get, keyPauseAll)
			})
			iconButton(iconSettings3, v.tr(pageSettings), func() {
				v.openSettings(keyAppearance)
				show()
			})
			iconButton(iconLogout, v.tr(keyQuit), quit).Style(s.Hover(s.TextColor(s.Palette.Danger)))
		})
	})
}

func (v *desktopShell) trayControlTask(item *ui.Store[downloader.Task]) {
	line(func() {
		ui.Box().Style(flexible).Children(func() { v.trayTask(item) })
		ui.Box().Style(s.Width(dip32), s.Height(dip32)).Children(func() {
			ui.Show(func() bool { return canPause(item.Get()) }, func() {
				iconButton(keyPause, v.tr(keyPause), func() { v.pause(item.Peek().ID) })
			})
			ui.Show(func() bool { return item.Get().State == downloader.StatePaused }, func() {
				iconButton(iconPlay, v.tr(keyResume), func() { v.resume(item.Peek().ID) }).Style(s.TextColor(accentText))
			})
		})
	})
}

const (
	panelQueueCount3 = 3
	trayRowLimit     = 3
)
