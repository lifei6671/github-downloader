package ui

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/lifei6671/github-downloader/internal/app"
)

func TestFirstWindowFitsWorkArea(t *testing.T) {
	for _, work := range []mygo.Rectangle{
		{Width: testDIP1280, Height: testDIP800},
		{Width: testDIP1920, Height: testDIP1080},
		{Width: testDIP2560, Height: testDIP1440},
	} {
		opts := mainWindowOptions(languageChinese, false, false)
		fitMainWindow(&opts, work)
		if opts.Width != min(defaultWindowWidth, work.Width) || opts.Height != min(defaultWindowHeight, work.Height) ||
			opts.MinWidth != minimumWindowWidth || opts.MinHeight != minimumWindowHeight || opts.StateKey != mainWindowKey {
			t.Fatal(work, opts.Width, opts.Height, opts.StateKey)
		}
	}
}

func TestTraySurvivesPreferenceChanges(t *testing.T) {
	_, v := shellFixture(t)
	tray := &mygo.Tray{}
	v.controls = &windowControls{tray: tray}
	p := v.prefs.Peek()
	p.Language = languageEnglish
	v.savePreferences(p)
	if v.controls.tray != tray || v.language.Peek() != languageEnglish || v.controls.canHideToTray() {
		t.Fatal(msgChangingLanguageMustKeepTheTrayAnd)
	}
	p.CloseToTray = true
	v.trayOn.Set(true)
	v.savePreferences(p)
	if !v.controls.closeToTray || v.controls.tray != tray {
		t.Fatal(msgEnablingCloseToTrayMustReuseThe)
	}
	v.savePreferences(app.Defaults())
	if v.controls.tray != tray || v.trayOn.Peek() || v.controls.canHideToTray() {
		t.Fatal(msgRestoringDefaultsMustKeepTheTrayWithout)
	}
}

func TestUnavailableTrayKeepsWindowAccessible(t *testing.T) {
	c := &windowControls{}
	c.applyTrayPreferences(app.Preferences{CloseToTray: true})
	if c.canHideToTray() || mainWindowOptions(languageChinese, true, c.canHideToTray()).Hidden {
		t.Fatal(msgAnUnavailableTrayMustNotHideThe)
	}
}

func TestStartupVisibility(t *testing.T) {
	for _, tc := range []struct {
		name                string
		login, tray, hidden bool
	}{
		{msgManual, false, false, false},
		{testManualWithTray, false, true, false},
		{testLoginWithoutUsableTray, true, false, false},
		{testLoginWithTray, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := mainWindowOptions(languageChinese, tc.login, tc.tray)
			if opts.Hidden != tc.hidden {
				t.Fatalf(msgHiddenWant, opts.Hidden, tc.hidden)
			}
			if opts.StateKey != mainWindowKey || mainWindowOptions(languageEnglish, tc.login, tc.tray).StateKey != opts.StateKey {
				t.Fatal(msgManualLoginAndTrayLaunchesMustShare)
			}
		})
	}
}

const (
	msgAnUnavailableTrayMustNotHideThe         = "an unavailable tray must not hide the window"
	msgChangingLanguageMustKeepTheTrayAnd      = "changing language must keep the tray and the default close behavior"
	msgEnablingCloseToTrayMustReuseThe         = "enabling close to tray must reuse the startup icon"
	msgManualLoginAndTrayLaunchesMustShare     = "manual, login and tray launches must share the same main window state across languages"
	msgRestoringDefaultsMustKeepTheTrayWithout = "restoring defaults must keep the tray without intercepting close"
)
