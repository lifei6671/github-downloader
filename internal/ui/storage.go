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
	"github.com/lifei6671/github-downloader/internal/ui/icons"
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
	return dir, os.MkdirAll(dir, directoryMode)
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
		if page := v.page.Get(); page != pageDownloads && page != pageRelease && !(page == pageLibrary && v.inspecting.Get().id != unsetID) {
			return
		}
		now := v.clock.Get()
		dir := v.prefs.Get().Directory
		if dir != directory {
			v.volume.Set(diskSnapshot{})
		}
		if pending || dir == directory && !last.IsZero() && now.Sub(last) < storageSeconds10*time.Second {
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

func (v *desktopShell) freeSpace() string {
	disk := v.volume.Get()
	if disk.Total == emptyBytes {
		return v.tr(keySpaceUnknown)()
	}
	return fmt.Sprintf(v.tr(keyTaskFree)(), size(int64(disk.Available)))
}

// The default leaf is the same under every chosen folder. Keep its parent
// visible when there is room, and expose the exact destination on hover.
func (v *desktopShell) storageDirectory(onBlue bool) {
	width, icon, muted, text := flexible, accentText, s.Palette.TextMuted, s.Palette.Text
	if onBlue {
		width, icon, muted, text = s.Width(s.Fill), white, s.Hex(hexFFFFFFF2), white
	}
	row := ui.Row().Style(width, s.Align(s.Center), s.Gap(dip5)).Label(v.directoryLabel).Tooltip(v.directoryLabel)
	area := row.Size()
	row.Children(func() {
		ui.Icon(icons.Must(iconFolder)).Style(s.Width(dip16), s.Height(dip16), s.Shrink(dip0), s.TextColor(icon))
		ui.DynamicOn(v.directoryLabel, func(path string) {
			name := path
			if dir := filepath.Dir(filepath.Clean(path)); filepath.IsAbs(path) && dir != filepath.Dir(dir) {
				name = filepath.Base(path)
				ui.Show(func() bool { return area.Get().Width >= dip224 }, func() {
					ui.Text(filepath.Base(dir)).Style(captionStyle, s.TextColor(muted), s.SingleLine(true), s.MaxWidth(s.Percent(dip32)))
					ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip12), s.Height(dip12), s.TextColor(muted), s.Shrink(dip0))
				})
			}
			ui.Text(name).TruncateMiddle().Style(flexible, s.FontSize(fontSize13), s.TextColor(text), s.SingleLine(true))
		})
	})
}

func (v *desktopShell) storageSummary() {
	line(func() {
		ui.Text(v.tr(keyStorage)).Style(headingStyle, s.TextColor(white), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
		space()
		ui.Show(func() bool { return v.layout.Get().width >= dip920 }, func() { taskChip(v.tr(keyTaskAuto)).Tooltip(v.tr(keyVerifyAutomatically)) })
	})
	v.storageDirectory(true)
	ui.Text(func() string {
		var bytes int64
		dir := v.volume.Get().path
		for _, task := range v.tasks.Get() {
			if task.State == downloader.StateCompleted && filepath.Dir(task.Path) == dir {
				bytes += task.Committed
			}
		}
		return fmt.Sprintf(v.tr(keyTaskRecorded)(), size(bytes))
	}).Style(s.FontSize(fontSize12), s.TextColor(white), s.SingleLine(true)).TooltipTruncated()
	usage := func() float64 {
		d := v.volume.Get()
		if d.Total == emptyBytes {
			return noProgress
		}
		return fullProgress - float64(min(d.Available, d.Total))/float64(d.Total)
	}
	line(func() {
		ui.Text(v.freeSpace).Style(captionStyle, s.TextColor(white), flexible, s.SingleLine(true)).Tooltip(func() string {
			disk := v.volume.Get()
			if disk.Total == emptyBytes {
				return v.tr(keySpaceUnknown)()
			}
			return fmt.Sprintf(v.tr(keySpaceFree)(), size(int64(disk.Available)), size(int64(disk.Total)))
		})
		ui.Show(func() bool { return v.volume.Get().Total > emptyBytes }, func() {
			ui.Text(func() string {
				return fmt.Sprintf(v.tr(keyDiskUsed)(), percentScale*usage())
			}).Style(captionStyle, s.TextColor(white))
		})
	})
	ui.Show(func() bool { return v.volume.Get().Total > emptyBytes }, func() {
		used := func() int { return int(diskUsageScale * usage()) }
		ui.Row().Style(s.Width(s.Fill), s.Height(dip5), s.Radius(dip3), s.Background(s.Hex(hexFFFFFF44))).Children(func() {
			ui.Box().Style(s.Height(dip5), s.Radius(dip3), s.Background(white), s.Dynamic(func() s.Attr { return s.Grow(used()) }))
			ui.Box().Style(s.Dynamic(func() s.Attr { return s.Grow(diskUsageScale - used()) }))
		})
	})
	space()
}

func (v *desktopShell) directoryButtons() {
	line(func() {
		buttonLabel := func(key, short string) func() string {
			return func() string {
				if v.layout.Get().width < dip930 {
					return v.tr(short)()
				}
				return v.tr(key)()
			}
		}
		v.ioButton(buttonLabel(keyOpenDir, keyTaskOpenShort), func() {
			path := v.volume.Peek().path
			v.work(func() {
				if err := os.MkdirAll(path, directoryMode); err != nil {
					v.report(err)
					return
				}
				v.report(mygo.Shell.OpenPath(path))
			})
		}).Style(whiteButton, s.FontSize(fontSize12), s.Padding(dip0, dip4), flexible).Tooltip(v.tr(keyOpenDir)).Disabled(func() bool { return v.volume.Get().path == emptyString })
		v.ioButton(buttonLabel(keyTaskChangeDir, keyTaskChangeShort), v.chooseDirectory).Tooltip(v.tr(keyTaskChangeDir)).Style(primaryStyle, s.BorderWidth(float32(hairlineWidth)), s.BorderColor(s.Hex(hexFFFFFF60)), s.FontSize(fontSize12), s.Padding(dip0, dip3), flexible).Disabled(v.saving)
	})
}

func (v *desktopShell) logSettings() {
	v.preferenceRow(keyLogDirectory, v.tr(keyLogDirectoryHint), func() {
		v.ioButton(v.tr(keyOpenDir), func() {
			v.work(func() {
				path := v.app.LogDirectory()
				err := os.MkdirAll(path, privateDirMode)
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

const (
	diskUsageScale   = 1000
	storageSeconds10 = 10
)
