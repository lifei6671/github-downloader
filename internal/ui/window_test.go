package ui

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/lifei6671/github-downloader/internal/app"
)

func TestTraySurvivesPreferenceChanges(t *testing.T) {
	_, v := shellFixture(t)
	tray := &mygo.Tray{}
	v.controls = &windowControls{tray: tray}
	p := v.prefs.Peek()
	p.Language = languageEnglish
	v.savePreferences(p)
	if v.controls.tray != tray || v.language.Peek() != languageEnglish || v.controls.canHideToTray() {
		t.Fatal("changing language must keep the tray and the default close behavior")
	}
	p.CloseToTray = true
	v.trayOn.Set(true)
	v.savePreferences(p)
	if !v.controls.closeToTray || v.controls.tray != tray {
		t.Fatal("enabling close to tray must reuse the startup icon")
	}
	v.savePreferences(app.Defaults())
	if v.controls.tray != tray || v.trayOn.Peek() || v.controls.canHideToTray() {
		t.Fatal("restoring defaults must keep the tray without intercepting close")
	}
}

func TestUnavailableTrayKeepsWindowAccessible(t *testing.T) {
	c := &windowControls{}
	c.applyTrayPreferences(app.Preferences{CloseToTray: true})
	if c.canHideToTray() || mainWindowOptions(languageChinese, true, c.canHideToTray()).Hidden {
		t.Fatal("an unavailable tray must not hide the window")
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
			if opts.StateKey != "main" || mainWindowOptions(languageEnglish, tc.login, tc.tray).StateKey != opts.StateKey {
				t.Fatal("manual, login and tray launches must share the same main window state across languages")
			}
		})
	}
}
