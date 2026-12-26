package ui

import (
	_ "embed"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/locales"
)

const traySupported = runtime.GOOS == systemWindows || runtime.GOOS == systemDarwin

func mainWindowOptions(lang string, openedAtLogin, canHideToTray bool) mygo.WindowOptions {
	opts := mygo.WindowOptions{
		StateKey: mainWindowKey,
		Title:    locales.T(lang, keyTitle), Width: defaultWindowWidth, Height: defaultWindowHeight, MinWidth: minimumWindowWidth, MinHeight: minimumWindowHeight,
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: titleBarHeight,
		Hidden: openedAtLogin && canHideToTray,
	}
	if lang == languageEnglish {
		// Keep the longer English library filters on one line.
		opts.Width = defaultEnglishWindowWidth
	}
	if runtime.GOOS == systemDarwin {
		opts.TrafficLightPosition = &mygo.Point{X: trafficLightX, Y: trafficLightY}
	}
	return opts
}

// MyGo applies a saved window state after these first-launch defaults.
func fitMainWindow(opts *mygo.WindowOptions, work mygo.Rectangle) {
	if work.Width > dip0 {
		opts.Width = max(opts.MinWidth, min(opts.Width, work.Width))
	}
	if work.Height > dip0 {
		opts.Height = max(opts.MinHeight, min(opts.Height, work.Height))
	}
}

// Keep the standard macOS menus and route Settings to the existing window.
func (v *desktopShell) macMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout}, mygo.Separator(),
			{Label: v.tr(keyMenuSettings)(), Accelerator: settingsShortcut, Click: func(*mygo.MenuItem, *mygo.Window) {
				v.controls.show()
				v.openSettings(keyAppearance)
			}},
			mygo.Separator(), {Role: mygo.RoleServices}, mygo.Separator(),
			{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide},
			mygo.Separator(), {Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleFileMenu}, {Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu}, {Role: mygo.RoleWindowMenu},
	})
}

// Managed on MyGo's main thread. A failed tray must never intercept Close.
type windowControls struct {
	win                              *mygo.Window
	tray                             *mygo.Tray
	preview                          trayPreview
	panel                            *mygo.Window
	panelView                        func()
	closeToTray, quitting, confirmed bool
	prompt                           *ui.Signal[bool]
}

func (c *windowControls) applyTrayPreferences(p app.Preferences) {
	c.closeToTray = p.CloseToTray && c.tray != nil
}

func (c *windowControls) canHideToTray() bool {
	return c.closeToTray && c.tray != nil && c.tray.Visible()
}

func (c *windowControls) bind(w *mygo.Window, hasWork func() bool) {
	c.win = w
	mygo.App.OnActivate(func(visible bool) {
		if !visible && !c.quitting {
			c.show()
		}
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		c.dismissTray()
		if !c.quitting && c.canHideToTray() {
			e.PreventDefault()
			c.prompt.Set(false)
			w.Hide()
			return
		}
		if !c.confirmed && hasWork() {
			e.PreventDefault()
			c.show()
			c.prompt.Set(true)
		}
	})
	// App.Quit also traverses OnClose. A prevented quit must restore
	// close-to-tray behavior for the next window close.
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		c.quitting = true
		if e.SessionEnding {
			c.confirmed = true
		}
	})
	mygo.App.OnQuitCanceled(func() { c.quitting, c.confirmed = false, false })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { c.remove() })
}

func (v *desktopShell) quitDialog(c *windowControls, quit func()) {
	c.prompt = ui.NewSignal(false)
	ui.Dialog(c.prompt, func(panel ui.Element) {
		panel.Style(detailMotion, s.Width(compactWindowWidth), s.Padding(windowInset), s.Gap(windowGap), hairline, s.Background(s.Palette.Surface), s.Radius(windowPadding))
		ui.Text(v.tr(keyQuitDownloads)).Style(dialogTitleStyle)
		ui.Text(v.tr(keyQuitResume)).Style(bodyStyle, s.TextColor(s.Palette.TextMuted))
		line(func() {
			space()
			dialogActions(func() {
				ui.Button(v.tr(keyQuitKeep)).Style(controlStyle).OnClick(func() { c.prompt.Set(false) }).AutoFocus()
			}, func() {
				ui.Button(v.tr(keyQuit)).Style(inverseStyle).OnClick(func() {
					c.prompt.Set(false)
					c.confirmed = true
					quit()
				})
			})
		})
	})
}

func (c *windowControls) remove() {
	c.dismissTray()
	c.closeToTray = false
	if c.tray != nil {
		c.tray.Destroy()
		c.tray = nil
	}
}

func (c *windowControls) show() {
	c.dismissTray()
	c.win.Show()
	if c.win.IsMinimized() {
		c.win.Restore()
	}
	c.win.Focus()
}

//go:embed brand/tray.png
var trayPNG []byte

//go:embed brand/menu.png
var menuTemplatePNG []byte

func (c *windowControls) ensureTray() error {
	if c.tray == nil {
		icon := trayPNG
		if runtime.GOOS == systemDarwin {
			icon = menuTemplatePNG
		}
		// The hover panel replaces the system text tooltip.
		tray, err := mygo.NewTray(mygo.TrayOptions{Icon: icon, IconIsTemplate: runtime.GOOS == systemDarwin})
		if err != nil {
			return err
		}
		c.tray = tray
		tray.OnClick(c.show)
		tray.OnRightClick(c.togglePanel)
		tray.OnVisibleChange(func(visible bool) {
			if !visible {
				c.dismissTray()
			}
			if !visible && c.closeToTray && !c.quitting && c.win != nil {
				c.show()
			}
		})
	}
	return nil
}

// Physical order and default focus are independent. Destructive actions
// must leave the safe choice focused on every platform.
func dialogActions(cancel, accept func()) {
	if runtime.GOOS == systemWindows {
		accept()
		cancel()
		return
	}
	cancel()
	accept()
}

func (v *desktopShell) windowSettings() {
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyStartup)
		restore := ui.NewSignal(v.prefs.Peek().RestoreWorkspace)
		ui.Watch(v.saving.Get, func(busy, _ bool) {
			if !busy {
				restore.Set(v.prefs.Peek().RestoreWorkspace)
			}
		})
		v.switchRow(keyRestoreWorkspace, v.tr(keyWorkspaceHint), restore).Disabled(v.saving).OnChange(func() {
			p := v.prefs.Peek()
			p.RestoreWorkspace = restore.Peek()
			v.savePreferences(p)
		})
		v.switchRow(keyLogin, func() string {
			if v.trayOn.Get() {
				return v.tr(keyLoginTrayHint)()
			}
			return v.tr(keyLoginHint)()
		}, v.login).Disabled(func() bool { return v.loginBusy.Get() || v.saving.Get() }).OnChange(func() { v.setLogin(v.login.Peek()) })
		if traySupported {
			v.switchRow(keyTray, v.tr(keyTrayHint), v.trayOn).Disabled(v.saving).OnChange(func() {
				p := v.prefs.Peek()
				p.CloseToTray = v.trayOn.Peek()
				v.savePreferences(p)
			})
		}
	})
}

func (v *desktopShell) setLogin(want bool) {
	if v.loginBusy.Peek() {
		return
	}
	v.loginBusy.Set(true)
	v.background(func() {
		err := mygo.App.SetOpenAtLogin(want)
		actual := mygo.App.OpenAtLogin()
		v.post(func() {
			v.login.Set(actual)
			v.loginBusy.Set(false)
			if err != nil || actual != want {
				v.alert(v.tr(keyLoginFailed)())
			}
		})
	})
}

const (
	compactWindowWidth = 400
	defaultAppColumns  = 3
	defaultAppRows     = 3
	defaultGridHeight  = defaultAppRows*appCellPitch - appCellGap
	// Includes title, page heading, library summary, filters and margins.
	defaultWindowChrome       = 272
	defaultWindowHeight       = defaultGridHeight + defaultWindowChrome
	defaultWindowWidth        = 1360
	defaultEnglishWindowWidth = 1400
	mainWindowKey             = "main"
	minimumWindowHeight       = 600
	minimumWindowWidth        = 820
	settingsShortcut          = "Cmd+,"
	titleBarHeight            = 36
	trafficLightX             = 18
	trafficLightY             = 25
	windowGap                 = 14
	windowInset               = 22
	windowPadding             = 20
)
