package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
)

type diskSnapshot struct {
	path    string
	missing bool
	downloader.Volume
}

const downloadFolder = "GitHub Downloader"

// Store the effective path. Previously saved directories and existing tasks
// keep their exact destinations until the user explicitly chooses a folder.
func prepareDownloadDirectory(base string) (string, error) {
	if !filepath.IsAbs(base) {
		return emptyString, os.ErrInvalid
	}
	dir := filepath.Clean(base)
	name := filepath.Base(dir)
	if name != downloadFolder && !(runtime.GOOS == systemWindows && strings.EqualFold(name, downloadFolder)) {
		dir = filepath.Join(dir, downloadFolder)
	}
	return dir, os.MkdirAll(dir, 0755)
}

func downloadDirectory(preferred string) (string, error) {
	if preferred != emptyString {
		return preferred, nil
	}
	base, err := systemDownloads()
	if err != nil {
		return emptyString, err
	}
	if !filepath.IsAbs(base) {
		return emptyString, os.ErrInvalid
	}
	return filepath.Join(base, downloadFolder), nil
}

func (v *desktopShell) initPlatform() {
	v.login = ui.NewSignal(v.controls != nil && mygo.App.OpenAtLogin())
	v.loginBusy = ui.NewSignal(false)
	v.trayOn = ui.NewSignal(v.controls != nil && v.controls.closeToTray)
	v.volume = ui.NewSignal(diskSnapshot{})
	v.usage = ui.NewSignal(app.LocalUsage{})
	v.computingUsage = ui.NewSignal(false)
	if v.controls == nil {
		return
	}
	if runtime.GOOS == systemDarwin {
		ui.Effect(func() { mygo.App.SetMenu(v.macMenu()) })
	}
	v.quitDialog(v.controls, mygo.App.Quit)
	if traySupported && v.controls.tray == nil {
		v.post(func() { v.alert(v.tr(keyTrayFailed)()) })
	}
	ui.Watch(func() bool { return v.page.Get() == pageSettings && v.settingsTab.Get() == keyAppearance }, func(visible, _ bool) {
		if visible && !v.loginBusy.Peek() {
			v.login.Set(mygo.App.OpenAtLogin())
		}
	})
	ui.Watch(func() bool { return v.page.Get() == pageSettings && v.settingsTab.Get() == keyData }, func(visible, _ bool) {
		if visible {
			v.readUsage()
		}
	})
	// Resolve the system path for settings without waiting for a volume query.
	ui.Watch(func() bool {
		return v.page.Get() == pageSettings && (v.settingsTab.Get() == keyAppearance || v.settingsTab.Get() == keyDownloadPrefs) && v.prefs.Get().Directory == emptyString
	}, func(visible, _ bool) {
		if visible {
			v.background(func() {
				path, err := downloadDirectory(emptyString)
				v.post(func() {
					if v.prefs.Peek().Directory == emptyString && (v.volume.Peek().path != path || err != nil) {
						v.volume.Set(diskSnapshot{path: path, missing: err != nil})
					}
				})
			})
		}
	})
	// A slow network volume must not start a new filesystem query on every tick.
	var pending bool
	var last time.Time
	var directory string
	ui.Effect(func() {
		if page := v.page.Get(); page != pageDownloads && page != pageRelease && !(page == pageLibrary && v.inspecting.Get().id != 0) {
			return
		}
		now := v.clock.Get()
		dir := v.prefs.Get().Directory
		if dir != directory {
			v.volume.Set(diskSnapshot{})
		}
		if pending || dir == directory && !last.IsZero() && now.Sub(last) < 10*time.Second {
			return
		}
		directory = dir
		pending = true
		last = now
		v.background(func() {
			path, err := downloadDirectory(dir)
			info := diskSnapshot{path: path, missing: err != nil}
			if err == nil {
				info.Volume, err = downloader.DiskUsage(path)
				if err != nil && dir == emptyString {
					info.Volume, err = downloader.DiskUsage(filepath.Dir(path))
				}
			}
			if err != nil {
				info.Volume = downloader.Volume{}
			}
			v.post(func() {
				pending = false
				if v.prefs.Peek().Directory == dir {
					v.volume.Set(info)
				}
			})
		})
	})
}

func (v *desktopShell) readUsage() {
	if v.computingUsage.Peek() {
		return
	}
	v.computingUsage.Set(true)
	v.background(func() {
		usage, err := v.app.LocalUsage(v.ctx)
		v.post(func() {
			v.computingUsage.Set(false)
			if err != nil {
				v.report(err)
				return
			}
			v.usage.Set(usage)
		})
	})
}

func (v *desktopShell) directoryLabel() string {
	if dir := v.prefs.Get().Directory; dir != emptyString {
		return dir
	}
	if path := v.volume.Get().path; path != emptyString {
		return path
	}
	if v.volume.Get().missing {
		return v.tr(keyDirectoryMissing)()
	}
	return v.tr(keyAskSave)()
}

func (v *desktopShell) storageCard() {
	line(func() {
		ui.Text(v.tr(keyStorage)).Style(headingStyle, s.TextColor(white), s.Shrink(1), s.MinWidth(0)).TooltipTruncated()
		space()
		ui.Show(func() bool { return v.layout.Get().width >= 920 }, func() { taskChip(v.tr(keyTaskAuto)).Tooltip(v.tr(keyVerifyAutomatically)) })
	})
	ui.Text(v.directoryLabel).Style(s.FontSize(13), s.TextColor(white), s.SingleLine(true)).TooltipTruncated()
	capacity := func() string {
		disk := v.volume.Get()
		if disk.Total == 0 {
			return v.tr(keySpaceUnknown)()
		}
		return fmt.Sprintf(v.tr(keySpaceFree)(), size(int64(disk.Available)), size(int64(disk.Total)))
	}
	ui.Text(func() string {
		disk := v.volume.Get()
		if disk.Total != 0 && v.layout.Get().width < 930 {
			return fmt.Sprintf(v.tr(keyTaskFree)(), size(int64(disk.Available)))
		}
		return capacity()
	}).Style(s.FontSize(12), s.TextColor(white), s.SingleLine(true)).Tooltip(capacity)
	ui.Text(func() string {
		var bytes int64
		dir := v.volume.Get().path
		for _, task := range v.tasks.Get() {
			if task.State == downloader.StateCompleted && filepath.Dir(task.Path) == dir {
				bytes += task.Committed
			}
		}
		return fmt.Sprintf(v.tr(keyTaskRecorded)(), size(bytes))
	}).Style(s.FontSize(12), s.TextColor(white), s.SingleLine(true)).TooltipTruncated()
	ui.Show(func() bool { return v.volume.Get().Total > 0 }, func() {
		used := func() int {
			d := v.volume.Get()
			if d.Total == 0 {
				return 0
			}
			return int(1000 * (1 - float64(min(d.Available, d.Total))/float64(d.Total)))
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(5), s.Radius(3), s.Background(s.Hex(hexFFFFFF44))).Children(func() {
			ui.Box().Style(s.Height(5), s.Radius(3), s.Background(white), s.Dynamic(func() s.Attr { return s.Grow(used()) }))
			ui.Box().Style(s.Dynamic(func() s.Attr { return s.Grow(1000 - used()) }))
		})
	})
	space()
	line(func() {
		buttonLabel := func(key, short string) func() string {
			return func() string {
				if v.layout.Get().width < 930 {
					return v.tr(short)()
				}
				return v.tr(key)()
			}
		}
		v.ioButton(buttonLabel(keyOpenDir, keyTaskOpenShort), func() {
			path := v.volume.Peek().path
			v.work(func() {
				if err := os.MkdirAll(path, 0755); err != nil {
					v.report(err)
					return
				}
				v.report(mygo.Shell.OpenPath(path))
			})
		}).Style(whiteButton, s.FontSize(12), s.Padding(0, 4), flexible).Tooltip(v.tr(keyOpenDir)).Disabled(func() bool { return v.volume.Get().path == emptyString })
		v.ioButton(buttonLabel(keyTaskChangeDir, keyTaskChangeShort), v.chooseDirectory).Tooltip(v.tr(keyTaskChangeDir)).Style(primaryStyle, s.BorderWidth(float32(.5)), s.BorderColor(s.Hex(hexFFFFFF60)), s.FontSize(12), s.Padding(0, 3), flexible).Disabled(v.saving)
	})
}

func (v *desktopShell) logSettings() {
	v.preferenceRow(keyLogDirectory, v.tr(keyLogDirectoryHint), func() {
		v.ioButton(v.tr(keyOpenDir), func() {
			v.work(func() {
				path := v.app.LogDirectory()
				err := os.MkdirAll(path, 0700)
				if err == nil {
					err = mygo.Shell.OpenPath(path)
				}
				v.report(err)
			})
		}).Style(settingsAction)
	})
	v.preferenceRow(keyDiagnosticSummary, v.tr(keyDiagnosticHint), func() {
		v.feedbackButton(v.tr(keyCopySummary), func(done func(string)) {
			v.window.WriteClipboard(v.app.DiagnosticSummary(mygo.App.Version()))
			done(keyCopied)
		}).Style(settingsAction)
	})
}
