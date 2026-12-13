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

const traySupported = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

func mainWindowOptions(lang string, openedAtLogin, canHideToTray bool) mygo.WindowOptions {
	opts := mygo.WindowOptions{
		Title: locales.T(lang, keyTitle), Width: 1180, Height: 840, MinWidth: 820, MinHeight: 600,
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 36,
		Hidden: openedAtLogin && canHideToTray,
	}
	if runtime.GOOS == systemDarwin {
		opts.TrafficLightPosition = &mygo.Point{X: 18, Y: 25}
	}
	return opts
}

// Keep the standard macOS menus and route Settings to the existing window.
func (v *desktopShell) macMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout}, mygo.Separator(),
			{Label: v.tr(keyMenuSettings)(), Accelerator: "Cmd+,", Click: func(*mygo.MenuItem, *mygo.Window) {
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
	closeToTray, quitting, confirmed bool
	prompt                           *ui.Signal[bool]
	language                         string
}

func (c *windowControls) applyTrayPreferences(p app.Preferences) {
	c.language = p.Language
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
		c.preview.dismiss()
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
		panel.Style(detailMotion, s.Width(400), s.Padding(22), s.Gap(14), hairline, s.Background(s.Palette.Surface), s.Radius(20))
		ui.Text(v.tr(keyQuitDownloads)).Style(s.FontSize(20), s.FontWeight(s.Bold))
		ui.Text(v.tr(keyQuitResume)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		line(func() {
			space()
			ui.Button(v.tr(keyQuitKeep)).Style(controlStyle).OnClick(func() { c.prompt.Set(false) })
			ui.Button(v.tr(keyQuit)).Style(inverseStyle).OnClick(func() {
				c.prompt.Set(false)
				c.confirmed = true
				quit()
			})
		})
	})
}

func (c *windowControls) remove() {
	c.preview.dismiss()
	c.closeToTray = false
	if c.tray != nil {
		c.tray.Destroy()
		c.tray = nil
	}
}

func (c *windowControls) show() {
	c.preview.dismiss()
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
		tray.OnRightClick(func() {
			c.preview.dismiss()
			c.preview.menuOpen = true
			defer func() { c.preview.menuOpen = false }()
			tray.SetMenu(c.menu())
			defer tray.SetMenu(nil)
			tray.PopUpMenu()
		})
		tray.OnVisibleChange(func(visible bool) {
			if !visible {
				c.preview.dismiss()
			}
			if !visible && c.closeToTray && !c.quitting && c.win != nil {
				c.show()
			}
		})
	}
	return nil
}

func (c *windowControls) menu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: locales.T(c.language, keyShowWindow), Click: func(*mygo.MenuItem, *mygo.Window) { c.show() }},
		mygo.Separator(),
		{Label: locales.T(c.language, keyQuit), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

func (v *desktopShell) windowSettings() {
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyStartup)
		v.preferenceRow(keyLogin, func() string {
			if v.trayOn.Get() {
				return v.tr(keyLoginTrayHint)()
			}
			return v.tr(keyLoginHint)()
		}, func() {
			preferenceSwitch(v.login).Label(v.tr(keyLogin)).Disabled(func() bool { return v.loginBusy.Get() || v.saving.Get() }).OnChange(func() { v.setLogin(v.login.Peek()) })
		})
		if traySupported {
			v.preferenceRow(keyTray, v.tr(keyTrayHint), func() {
				preferenceSwitch(v.trayOn).Label(v.tr(keyTray)).Disabled(v.saving).OnChange(func() {
					p := v.prefs.Peek()
					p.CloseToTray = v.trayOn.Peek()
					v.savePreferences(p)
				})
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
