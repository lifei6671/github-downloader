package ui

import (
	"context"
	"fmt"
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
		want[0] = !want[0]
		if !want[2] {
			click(t, tt, network.DoHGoogle)
			want[2] = true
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
		t.Fatal("missing provider switch")
	}
	for _, on := range []bool{true, false} {
		save = nil
		click(t, tt, network.DoHAli)
		if save == nil || !v.saving.Peek() || a.Preferences().DoHProviders[0] == on {
			t.Fatal("expected a pending DoH save")
		}
		for range 18 {
			tt.Frame()
			if pos, found := tt.Find(network.DoHCloudflare); !found || pos != initial {
				t.Fatalf("provider moved during save: %v -> %v", initial, pos)
			}
			if tt.Checked(network.DoHAli) != on || tt.HasText(v.tr(keySaving)()) || tt.HasExactText(v.tr(keyLocalStartDoh)()) != on {
				t.Fatal("transient DoH switch or header state", tt.Texts())
			}
		}
		if !on {
			cancel()
		}
		save()
		tt.Frame()
		if v.saving.Peek() || !tt.Checked(network.DoHAli) || !a.Preferences().DoHProviders[0] || (reported != nil) == on {
			t.Fatal("unexpected state after commit or rollback", reported)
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
	host := network.DiagnosticHosts()[0]
	seed := func() {
		t.Helper()
		checks := []network.Check{{Host: host, IP: "8.8.8.8", Status: 200}}
		v.checks.Set(checks)
		if err := a.SaveChecks(ctx, checks); err != nil {
			t.Fatal(err)
		}
	}
	assertCount := func(want int) {
		t.Helper()
		saved, err := a.LastChecks(ctx)
		if err != nil || len(saved) != want || len(v.checks.Peek()) != want {
			t.Fatalf("want %d checks, UI %v, stored %v, err %v", want, v.checks.Peek(), saved, err)
		}
	}
	seed()
	v.localIPs.Set(map[string]network.LocalChoice{host: {IP: "8.8.8.8"}})
	v.applyLocalChoices(map[string]network.LocalChoice{host: {IP: "8.8.8.8", Until: time.Now().Add(time.Minute)}})
	assertCount(1)
	v.preferred.Set(map[string]manualIP{host: {ip: "8.8.8.8"}})
	v.applyLocalChoices(map[string]network.LocalChoice{host: {IP: "1.1.1.1"}})
	assertCount(1)
	v.preferred.Set(nil)
	v.applyLocalChoices(map[string]network.LocalChoice{host: {IP: "8.8.8.8"}})
	assertCount(0)

	seed()
	v.clearSelection(host, func(string) {})
	assertCount(0)
}

func TestLocalSelectionCountdown(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.openSettings(pageIPs)
	now := v.clock.Peek()
	v.nextSelection.Set(now.Add(17 * time.Second))
	tt.Frame()
	label := fmt.Sprintf(v.tr(keyLocalCountdown)(), 17)
	if !tt.HasExactText(label) {
		t.Fatal(tt.Texts())
	}
	button, ok := tt.Find(label)
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
	tt.Frame()
	if v.selecting.Peek() {
		t.Fatal("selection restarted during cooldown")
	}
	click(t, tt, network.DoHAli)
	if !tt.HasExactText(label) {
		t.Fatal(tt.Texts())
	}
	v.clock.Set(now.Add(17 * time.Second))
	tt.Frame()
	if !tt.HasExactText(v.tr(keyLocalStartDoh)()) || tt.HasExactText(label) {
		t.Fatal(tt.Texts())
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
	if !tt.Checked(network.DoHAli) || !v.prefs.Peek().DoHProviders[0] {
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
		tt.Resize(1280, 1240)
		tt.SetScale(1.5)
		populateSamples(v)
		now := v.clock.Peek()
		checks := v.checks.Peek()
		for i, ms := range []time.Duration{250, 400, 438, 336} {
			checks[i].Duration = ms * time.Millisecond
			checks[i].TLS = checks[i].Duration - checks[i].DNS - checks[i].TCP - checks[i].TTFB
			if checks[i].Baseline != nil {
				checks[i].Baseline.Duration = 510 * time.Millisecond
			}
		}
		for i := 2; i <= 3; i++ {
			if i == 2 {
				checks[i].Baseline = &network.Check{Host: checks[i].Host, Error: keyTimeout, TCP: 3 * time.Second}
			} else {
				checks[i].Baseline.Status = 404
			}
			checks[i].Status = 404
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
			githubHost:        {IP: test192021, Source: textHelloGitHub, Level: textHttps, Samples: []time.Duration{32 * time.Millisecond}, Checked: now, Until: now.Add(29 * time.Minute)},
			releaseAssetsHost: {IP: "2001:db8:1234:abcd::1234", Source: network.DoHCloudflare, Level: keyLocalCdn, Samples: []time.Duration{38 * time.Millisecond}, Checked: now, Until: now.Add(2 * time.Minute)},
		})
		v.localResults.Set(map[string]network.LocalResult{
			githubHost:  {State: keyLocalVerified, TUN: true},
			apiHost:     {State: keyLocalPending},
			objectsHost: {State: keyLocalLimited, Reason: "local_rate", Status: 429},
		})
		save(testSelection)
		tt.Resize(820, 600)
		save(testSelectionCompact)
	}
}
