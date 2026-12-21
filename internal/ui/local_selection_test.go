package ui

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestDoHPreferenceAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	for _, want := range []network.DoHSelection{{}, {true, false, true}, {false, false, true}} {
		a, err := app.Open(t.Context(), dir, false)
		if err != nil {
			t.Fatal(err)
		}
		tt, v := shellFixture(t)
		tt.SetReduceMotion(true)
		v.app, v.ctx = a, t.Context()
		v.background = func(f func()) { f() }
		v.post = func(f func()) { f() }
		v.report = func(err error) { t.Fatal(err) }
		v.prefs.Set(a.Preferences())
		v.openSettings(pageIPs)
		tt.Frame()
		if a.Preferences().DoHProviders != want || tt.HasText(v.tr(keyLocalStartDoh)()) != (want != (network.DoHSelection{})) {
			t.Fatal(msgIncorrectRestoredSelection, want, tt.Texts())
		}
		for i, name := range network.DoHProviders() {
			if !tt.HasExactText(name) || tt.Checked(name) != want[i] {
				t.Fatal(name, tt.Texts())
			}
		}
		click(t, tt, network.DoHAli)
		want[firstIndex] = !want[firstIndex]
		if !want[thirdIndex] {
			click(t, tt, network.DoHGoogle)
			want[thirdIndex] = true
		}
		if a.Preferences().DoHProviders != want || v.selecting.Peek() {
			t.Fatal(msgToggleMustSaveWithoutStartingAQuery, want)
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDoHSwitchDuringSave(t *testing.T) {
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	tt, v := shellFixture(t)
	v.app = a
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	v.ctx = ctx
	var save func()
	var reported error
	v.background = func(f func()) { save = f }
	v.post = func(f func()) { f() }
	v.report = func(err error) { reported = err }
	v.prefs.Set(a.Preferences())
	v.openSettings(pageIPs)
	tt.Advance(time.Second)
	initial, ok := tt.Find(network.DoHCloudflare)
	if !ok {
		t.Fatal(msgMissingProviderSwitch)
	}
	for _, on := range []bool{true, false} {
		save = nil
		click(t, tt, network.DoHAli)
		if save == nil || !v.saving.Peek() || a.Preferences().DoHProviders[firstIndex] == on {
			t.Fatal(msgExpectedAPendingDoHSave)
		}
		for range sampleCount18 {
			tt.Frame()
			if pos, found := tt.Find(network.DoHCloudflare); !found || pos != initial {
				t.Fatalf(msgProviderMovedDuringSaveVV, initial, pos)
			}
			if tt.Checked(network.DoHAli) != on || tt.HasText(v.tr(keySaving)()) || tt.HasExactText(v.tr(keyLocalStartDoh)()) != on {
				t.Fatal(msgTransientDoHSwitchOrHeaderState, tt.Texts())
			}
		}
		if !on {
			cancel()
		}
		save()
		tt.Frame()
		if v.saving.Peek() || !tt.Checked(network.DoHAli) || !a.Preferences().DoHProviders[firstIndex] || (reported != nil) == on {
			t.Fatal(msgUnexpectedStateAfterCommitOrRollback, reported)
		}
	}
}

func TestDoHChecksCanBeCleared(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.openSettings(pageIPs)
	tt.Frame()
	click(t, tt, network.DoHAli)
	click(t, tt, network.DoHCloudflare)
	click(t, tt, network.DoHAli)
	if v.prefs.Peek().DoHProviders != (network.DoHSelection{false, true, false}) {
		t.Fatal(v.prefs.Peek())
	}
	click(t, tt, network.DoHCloudflare)
	if v.prefs.Peek().DoHProviders != (network.DoHSelection{}) || tt.HasExactText(v.tr(keyLocalStartDoh)()) || !tt.HasExactText(v.tr(keyLocalStart)()) {
		t.Fatal(tt.Texts())
	}
}

func TestLocalChoicesInvalidateSavedChecksOnAddressChange(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	_, v := shellFixture(t)
	v.app, v.ctx = a, ctx
	v.background = func(fn func()) { fn() }
	v.post = func(fn func()) { fn() }
	v.report = func(err error) { t.Fatal(err) }
	host := network.DiagnosticHosts()[firstIndex]
	seed := func() {
		t.Helper()
		checks := []network.Check{{Host: host, IP: test8888, Status: http.StatusOK}}
		v.checks.Set(checks)
		if err := a.SaveChecks(ctx, checks); err != nil {
			t.Fatal(err)
		}
	}
	assertCount := func(want int) {
		t.Helper()
		saved, err := a.LastChecks(ctx)
		if err != nil || len(saved) != want || len(v.checks.Peek()) != want {
			t.Fatalf(msgWantDChecksUIVStoredV, want, v.checks.Peek(), saved, err)
		}
	}
	seed()
	v.localIPs.Set(map[string]network.LocalChoice{host: {IP: test8888}})
	v.applyLocalChoices(map[string]network.LocalChoice{host: {IP: test8888, Until: time.Now().Add(time.Minute)}})
	assertCount(sampleCount1)
	v.preferred.Set(map[string]manualIP{host: {ip: test8888}})
	v.applyLocalChoices(map[string]network.LocalChoice{host: {IP: sample1111}})
	assertCount(sampleCount1)
	v.preferred.Set(nil)
	v.applyLocalChoices(map[string]network.LocalChoice{host: {IP: test8888}})
	assertCount(sampleCount0)

	seed()
	v.clearSelection(host, func(string) {})
	assertCount(sampleCount0)
}

func TestLocalSelectionCountdown(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.openSettings(pageIPs)
	now := v.clock.Peek()
	v.nextSelection.Set(now.Add(testSeconds17 * time.Second))
	tt.Frame()
	label := fmt.Sprintf(v.tr(keyLocalCountdown)(), sampleCount17)
	if !tt.HasExactText(label) {
		t.Fatal(tt.Texts())
	}
	button, ok := tt.Find(label)
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(ui.Point{X: button.X + button.W/testDIP2, Y: button.Y + button.H/testDIP2})
	tt.Frame()
	if v.selecting.Peek() {
		t.Fatal(msgSelectionRestartedDuringCooldown)
	}
	click(t, tt, network.DoHAli)
	if !tt.HasExactText(label) {
		t.Fatal(tt.Texts())
	}
	v.clock.Set(now.Add(testSeconds17 * time.Second))
	tt.Frame()
	if !tt.HasExactText(v.tr(keyLocalStartDoh)()) || tt.HasExactText(label) {
		t.Fatal(tt.Texts())
	}
}

func TestLocalAutomaticSelectionIsSingleAndCancelable(t *testing.T) {
	_, v := shellFixture(t)
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	v.app, v.ctx = a, t.Context()
	var pending []func()
	v.background = func(fn func()) { pending = append(pending, fn) }
	v.post = func(fn func()) { fn() }
	v.mapping.Set(false)
	v.refreshLocalIfDue(time.Now())
	if len(pending) != emptyCount {
		t.Fatal(len(pending))
	}
	v.mapping.Set(true)
	v.refreshLocalIfDue(time.Now())
	v.refreshLocalIfDue(time.Now())
	if len(pending) != singleWorker || !v.selecting.Peek() {
		t.Fatal(msgMissingSelectionProgress, len(pending))
	}
	v.stopSelection()
	pending[firstIndex]()
	if v.selecting.Peek() || v.stopSelection != nil {
		t.Fatal(msgStopWasNotDelivered)
	}
}

func TestLocalSelectionCanStopAcrossNavigation(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	var pending func()
	v.background = func(fn func()) { pending = fn }
	v.post = func(fn func()) { fn() }
	v.openSettings(pageIPs)
	tt.Frame()
	click(t, tt, network.DoHAli)
	click(t, tt, v.tr(keyLocalStartDoh)())
	if pending == nil || !v.selecting.Peek() || !tt.HasText(v.tr(keyLocalStop)()) {
		t.Fatal(msgMissingSelectionProgress)
	}
	click(t, tt, v.tr(pageDiagnostics)())
	click(t, tt, v.tr(pageSettings)())
	if !v.selecting.Peek() {
		t.Fatal(msgSelectionLostOnNavigation)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stop := v.stopSelection
	v.stopSelection = func() { stop(); cancel() }
	click(t, tt, v.tr(keyLocalStop)())
	if ctx.Err() == nil {
		t.Fatal(msgStopWasNotDelivered)
	}
	if !tt.Checked(network.DoHAli) || !v.prefs.Peek().DoHProviders[firstIndex] {
		t.Fatal(msgStartingOrStoppingSelectionClearedAliDNS)
	}
}

func TestLocalSelectionScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == emptyString {
		t.Skip(msgOptionalLocalSelectionCaptures)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		tt.Resize(testDIP1280, testDIP1240)
		tt.SetScale(testRatio1p5)
		populateSamples(v)
		now := v.clock.Peek()
		checks := v.checks.Peek()
		for i, ms := range []time.Duration{testDIP250, testDIP400, testDIP438, testDIP336} {
			checks[i].Duration = ms * time.Millisecond
			checks[i].TLS = checks[i].Duration - checks[i].DNS - checks[i].TCP - checks[i].TTFB
			if checks[i].Baseline != nil {
				checks[i].Baseline.Duration = testMilliseconds510 * time.Millisecond
			}
		}
		for i := sampleCount2; i <= wantCount3; i++ {
			if i == wantCount2 {
				checks[i].Baseline = &network.Check{Host: checks[i].Host, Error: keyTimeout, TCP: testSeconds3 * time.Second}
			} else {
				checks[i].Baseline.Status = http.StatusNotFound
			}
			checks[i].Status = http.StatusNotFound
		}
		v.checks.Set(withCheck(checks, sampleArchiveCheck(now)))
		v.fallback.Set(true)
		v.page.Set(pageDiagnostics)
		save := func(name string) {
			tt.Frame()
			tt.Frame()
			if dark {
				name += testDark
			}
			savePreview(t, filepath.Join(dir, name+extPng), tt.Image())
		}
		save(testCollapsed)
		click(t, tt, v.tr(keyDiagnosticAssets)())
		if !tt.HasText(v.tr(keyDiagRecovered)()) || !tt.HasText(v.tr(keyDiagOptimized)()) {
			t.Fatal(msgRecoveryNotRepresented)
		}
		save(testDetail)
		v.openSettings(pageIPs)
		p := v.prefs.Peek()

		p.DoHProviders = network.DoHSelection{true, true, false}
		v.prefs.Set(p)
		v.localIPs.Set(map[string]network.LocalChoice{
			githubHost:        {IP: test192021, Source: textHelloGitHub, Level: textHttps, Samples: []time.Duration{testMilliseconds32 * time.Millisecond}, Checked: now, Until: now.Add(testMinutes29 * time.Minute)},
			releaseAssetsHost: {IP: sample2001Db81234Abcd1234, Source: network.DoHCloudflare, Level: keyLocalCdn, Samples: []time.Duration{testMilliseconds38 * time.Millisecond}, Checked: now, Until: now.Add(testMinutes2 * time.Minute)},
		})
		v.localResults.Set(map[string]network.LocalResult{
			githubHost:  {State: keyLocalVerified, TUN: true},
			apiHost:     {State: keyLocalPending},
			objectsHost: {State: keyLocalLimited, Reason: sampleLocalRate, Status: http.StatusTooManyRequests},
		})
		save(testSelection)
		tt.Resize(testDIP820, testDIP600)
		save(testSelectionCompact)
	}
}

const (
	msgExpectedAPendingDoHSave              = "expected a pending DoH save"
	msgMissingProviderSwitch                = "missing provider switch"
	msgProviderMovedDuringSaveVV            = "provider moved during save: %v -> %v"
	msgSelectionRestartedDuringCooldown     = "selection restarted during cooldown"
	msgTransientDoHSwitchOrHeaderState      = "transient DoH switch or header state"
	msgUnexpectedStateAfterCommitOrRollback = "unexpected state after commit or rollback"
	msgWantDChecksUIVStoredV                = "want %d checks, UI %v, stored %v, err %v"
	sample2001Db81234Abcd1234               = "2001:db8:1234:abcd::1234"
	sampleLocalRate                         = "local_rate"
)
