package ui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestTranslationPreferences(t *testing.T) {
	tt, v := shellFixture(t)
	tt.Resize(testDIP1180, testDIP1080)
	tt.SetReduceMotion(true)
	v.openSettings(keyAppearance)
	tt.Frame()
	menuPreview(t, tt, keyTranslationSettings)
	p := v.prefs.Peek()
	if p.AutoTranslateIntro || p.AutoTranslateNotes || p.Translator != network.Microsoft || !tt.HasText(v.tr(keyTranslationHint)()) {
		t.Fatal(p, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroMicrosoft)())
	click(t, tt, v.tr(keyIntroGoogle)())
	click(t, tt, v.tr(keyIntroAuto)())
	if p = v.prefs.Peek(); !p.AutoTranslateIntro || p.AutoTranslateNotes || p.Translator != network.Google {
		t.Fatal(p)
	}
	click(t, tt, v.tr(keyNotesAuto)())
	click(t, tt, v.tr(keyIntroAuto)())
	if p = v.prefs.Peek(); p.AutoTranslateIntro || !p.AutoTranslateNotes {
		t.Fatal(p)
	}
}

func TestDownloadPreferences(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1180, testDIP900)
	v.openSettings(keyDownloadPrefs)
	path, err := downloadDirectory(emptyString)
	if err != nil {
		t.Fatal(err)
	}
	v.volume.Set(diskSnapshot{path: path})
	tt.Frame()
	if !tt.HasText(path) {
		t.Fatal(msgResolvedPathMissing, tt.Texts())
	}
	if tt.HasText(wantSpeedUnit) || tt.HasText(wantSpeedApply) {
		t.Fatal(msgEditorOpenBeforeChoosingCustomLimit)
	}
	click(t, tt, wantUnlimited)
	trailingCheck(t, tt, ui.RoleListItem, wantUnlimited)
	click(t, tt, wantSpeedCustom)
	tt.Type(test12)
	v.openSettings(keyData)
	tt.Frame()
	v.openSettings(keyDownloadPrefs)
	tt.Frame()
	if tt.HasText(wantSpeedApply) || v.prefs.Peek().MaxBytesPerSecond != wantCount0 {
		t.Fatal(msgUnsavedSpeedSurvivedLeavingSettings, tt.Texts())
	}
	click(t, tt, wantUnlimited)
	click(t, tt, test5MiBS)
	if v.prefs.Peek().MaxBytesPerSecond != sampleSize5<<mibShift || !tt.HasText(test5MiBS) {
		t.Fatal(msgPresetNotApplied, tt.Texts())
	}
	edit := func(active string) {
		t.Helper()
		click(t, tt, active)
		if active == test5MiBS {
			trailingCheck(t, tt, ui.RoleListItem, active)
		} else {
			trailingCheck(t, tt, ui.RoleListItem, wantSpeedCustom)
			menuPreview(t, tt, sampleSpeedOptions)
		}
		click(t, tt, wantSpeedCustom)
		tt.Frame()
		if !tt.HasText(wantSpeedUnit) || !tt.HasText(wantCancel) {
			t.Fatal(tt.Texts())
		}
	}
	edit(test5MiBS)
	tt.Type(zeroText)
	tt.Frame()
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText(v.tr(keySpeedInvalid)()) || v.prefs.Peek().MaxBytesPerSecond != sampleSize5<<mibShift {
		t.Fatal(msgInvalidValueChangedLimit, tt.Texts())
	}
	click(t, tt, wantCancel)
	edit(test5MiBS)
	tt.Type(test15)
	tt.Frame()
	click(t, tt, wantSpeedApply)
	if v.prefs.Peek().MaxBytesPerSecond != wantCount1536<<kibShift || !tt.HasText(test15MiBS) || tt.HasText(wantSpeedApply) {
		t.Fatal(msgSpeedLimitNotApplied, tt.Texts())
	}
	edit(test15MiBS)
	tt.Type(test4)
	tt.KeyPress(sampleCount0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText(test15MiBS) || tt.HasText(wantCancel) {
		t.Fatal(msgEscapeDidNotDiscardEdit, tt.Texts())
	}
	edit(test15MiBS)
	tt.Type(test325)
	tt.KeyPress(sampleCount0, ui.KeyEnter)
	tt.Frame()
	if v.prefs.Peek().MaxBytesPerSecond != sampleSize13<<wantCount18 {
		t.Fatal(msgEnterDidNotSave, tt.Texts())
	}
	click(t, tt, test325MiBS)
	click(t, tt, wantUnlimited)
	if v.prefs.Peek().MaxBytesPerSecond != wantCount0 {
		t.Fatal(msgLimitNotRemoved)
	}
	click(t, tt, test3)
	trailingCheck(t, tt, ui.RoleListItem, test3)
	click(t, tt, wantUnlimited)
	if v.prefs.Peek().MaxActive != wantCount0 {
		t.Fatal(msgTaskCapNotRemoved, tt.Texts())
	}
	v.page.Set(pageDownloads)
	tt.Frame()
	if !tt.HasText(wantUnlimitedSlots) || !tt.HasText(wantUnlimitedSpeed) || !tt.HasText(sample00KiBS) {
		t.Fatal(tt.Texts())
	}
}

func TestParseSpeed(t *testing.T) {
	for _, invalid := range []string{emptyString, zeroText, test10001, test00001, test1ParseSpeed, testNaN, testInf, test1e8, test151, test999999999999999999999} {
		if _, ok := parseSpeed(invalid); ok {
			t.Error(msgInvalidValueAccepted, invalid)
		}
	}
	for _, input := range []string{test0001, test0125, test15, test20} {
		n, ok := parseSpeed(input)
		if !ok || speedValue(n) != input {
			t.Error(input, n, ok)
		}
	}
}

func scrollToDataActions(t testing.TB, tt *ui.Tester, v *desktopShell) {
	t.Helper()
	title, found := tt.Find(v.tr(keyLocalData)())
	if !found {
		t.Fatal(tt.Texts())
	}
	tt.Scroll(title.Center(), dip0, v.viewport.Peek().Height)
	tt.Advance(time.Second)
}

func TestDataSettingsConfirmation(t *testing.T) {
	tt, v := shellFixture(t)
	v.openSettings(keyData)
	p := app.Defaults()
	p.MaxActive = sampleCount2
	v.prefs.Set(p)
	advance := func() {
		tt.Frame()
		tt.Advance(testMilliseconds250 * time.Millisecond)
		tt.Frame()
	}
	advance()
	scrollToDataActions(t, tt, v)
	for _, key := range []string{keyClearMapping, keyClearCompleted, keyRestoreDefaults} {
		trigger := v.tr(key + suffixAction)()
		confirm := v.tr(key + suffixConfirm)()
		click(t, tt, trigger)
		advance()
		if !tt.HasText(confirm) || !tt.HasText(v.tr(key+suffixHint)()) || !tt.Focused(wantCancel) || !reflect.DeepEqual(v.prefs.Peek(), p) {
			t.Fatal(key, tt.Focused(wantCancel), tt.Texts())
		}
		switch key {
		case keyClearMapping:
			click(t, tt, v.tr(keyClearCompletedAction)())
			advance()
			if tt.HasText(confirm) || !tt.HasText(v.tr(keyClearCompletedConfirm)()) {
				t.Fatal(msgCannotSwitchConfirmationRows, tt.Texts())
			}
			click(t, tt, wantCancel)
		case keyClearCompleted:
			tt.KeyPress(sampleCount0, ui.KeyEscape)
		case keyRestoreDefaults:
			click(t, tt, wantCancel)
		}
		advance()
		if tt.HasText(confirm) || !reflect.DeepEqual(v.prefs.Peek(), p) {
			t.Fatal(msgCancelDidNotDismiss, key)
		}
	}
	click(t, tt, wantRestoreDefaultsAction)
	advance()
	v.openSettings(keyDownloadPrefs)
	advance()
	v.openSettings(keyData)
	advance()
	if tt.HasText(wantRestoreDefaultsConfirm) {
		t.Fatal(msgStalePendingConfirmation)
	}
	click(t, tt, wantRestoreDefaultsAction)
	advance()
	click(t, tt, wantRestoreDefaultsConfirm)
	advance()
	if !reflect.DeepEqual(v.prefs.Peek(), app.Defaults()) || !tt.HasText(wantDefaultsRestored) {
		t.Fatal(v.prefs.Peek(), tt.Texts())
	}
	tt.Advance(resultDuration)
	advance()
	if tt.HasText(wantDefaultsRestored) || !tt.HasText(wantRestoreDefaultsAction) {
		t.Fatal(msgResetFeedbackDidNotClear)
	}
}

func TestRelaySaveFailureKeepsEffectiveSwitch(t *testing.T) {
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	tt, v := shellFixture(t)
	tt.Resize(testDIP1280, testDIP900)
	v.openSettings(pageChannels)
	tt.Frame()
	tt.Advance(time.Second)
	v.app = a
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v.ctx = ctx
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	var reported error
	v.report = func(err error) { reported = err }
	label := v.tr(keyRelayBuiltin)()
	click(t, tt, label)
	if !errors.Is(reported, context.Canceled) || !v.prefs.Peek().Relays[firstIndex].Enabled || !a.Preferences().Relays[firstIndex].Enabled {
		t.Fatalf(msgFailedSaveChangedRelaySettings, reported)
	}
	// A single retry must still disable the service, not turn it back on.
	v.ctx = t.Context()
	click(t, tt, label)
	if a.Preferences().Relays[firstIndex].Enabled || v.prefs.Peek().Relays[firstIndex].Enabled {
		t.Fatal(msgSwitchKeptTheFailedEdit)
	}
}

func TestReleaseTrackingChoices(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellFixture(t)
		tt.Resize(testDIP1180, testDIP980)
		tt.SetReduceMotion(true)
		v.language.Set(lang)
		p := v.prefs.Peek()
		p.Language = lang
		v.prefs.Set(p)
		v.openSettings(keyDownloadPrefs)
		tt.Frame()
		for _, interval := range []string{
			fmt.Sprintf(v.tr(keyIntervalHours)(), p.Library.CheckHours),
			fmt.Sprintf(v.tr(keyIntervalDays)(), p.Library.MetadataDays),
		} {
			click(t, tt, interval)
			trailingCheck(t, tt, ui.RoleListItem, interval)
			tt.Key(noModifiers, ui.KeyEscape)
			tt.Frame()
		}
		stable, all := v.tr(keyStableOnly)(), v.tr(keyIncludePrereleases)()
		if v.prefs.Peek().Library.IncludePrereleases || !tt.HasText(stable) {
			t.Fatal(lang, sampleStableShouldBeTheDefault)
		}
		click(t, tt, stable)
		trailingCheck(t, tt, ui.RoleListItem, stable)
		menuPreview(t, tt, sampleChannelOptions+lang)
		click(t, tt, all)
		if !v.prefs.Peek().Library.IncludePrereleases || !tt.HasText(all) {
			t.Fatal(lang, tt.Texts())
		}
		click(t, tt, v.tr(keyAutoCheck)())
		click(t, tt, all)
		trailingCheck(t, tt, ui.RoleListItem, all)
		click(t, tt, stable)
		if p := v.prefs.Peek().Library; p.IncludePrereleases || p.Auto || !tt.HasText(stable) {
			t.Fatal(lang, p, tt.Texts())
		}
	}
}

func TestAutoCheckSaveFailureKeepsEffectiveSettings(t *testing.T) {
	a, err := app.Open(t.Context(), t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.openSettings(keyDownloadPrefs)
	tt.Frame()
	v.app = a
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v.ctx = ctx
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	var reported error
	v.report = func(err error) { reported = err }
	click(t, tt, wantAutoCheck)
	if !errors.Is(reported, context.Canceled) || !v.prefs.Peek().Library.Auto || !tt.HasText(test12LibraryPreferences) {
		t.Fatalf(msgFailedSaveChangedAutoCheckSettings, reported, tt.Texts())
	}
	v.ctx = t.Context()
	click(t, tt, wantAutoCheck)
	if a.Preferences().Library.Auto || v.prefs.Peek().Library.Auto || tt.HasText(test12LibraryPreferences) {
		t.Fatal(msgSwitchDidNotRecoverAfterRetry)
	}
}

func TestCleanupFeedbackAfterConfirmation(t *testing.T) {
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	tt, v := shellFixture(t)
	v.app = a
	v.ctx = t.Context()
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	var reported error
	v.report = func(err error) {
		if err != nil {
			reported = err
		}
	}
	v.openSettings(keyData)
	advance := func(d time.Duration) { tt.Frame(); tt.Advance(d); tt.Frame() }
	advance(time.Second)
	scrollToDataActions(t, tt, v)
	for _, key := range []string{keyClearMapping, keyClearCompleted} {
		click(t, tt, v.tr(key+suffixAction)())
		advance(testMilliseconds250 * time.Millisecond)
		var work func()
		v.background = func(f func()) { work = f }
		click(t, tt, v.tr(key+suffixConfirm)())
		advance(testMilliseconds250 * time.Millisecond)
		if _, waiting := tt.Find(v.tr(keyWaitingIo)()); work == nil || !waiting || tt.HasText(wantCleared) {
			t.Fatal(msgMissingPendingState, key, tt.Texts())
		}
		v.background = func(f func()) { f() }
		work()
		advance(testMilliseconds250 * time.Millisecond)
		if reported != nil || !tt.HasText(wantCleared) {
			t.Fatal(key, reported, tt.Texts())
		}
		advance(resultDuration)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v.ctx = ctx
	click(t, tt, wantClearMappingAction)
	advance(testMilliseconds250 * time.Millisecond)
	click(t, tt, wantClearMappingConfirm)
	advance(testMilliseconds250 * time.Millisecond)
	if reported == nil || tt.HasText(wantCleared) {
		t.Fatal(msgFailedCleanupMustNotReportSuccess, reported)
	}
}

const (
	sample00KiBS                   = "0.0 KiB/s"
	sampleChannelOptions           = "channel-options-"
	sampleSpeedOptions             = "speed-options"
	sampleStableShouldBeTheDefault = "stable should be the default"
)
