package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestAddressTableDistinguishesSourcesAndPriority(t *testing.T) {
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
	tt.SetReduceMotion(true)
	tt.Resize(1180, 1100)
	v.app, v.ctx = a, t.Context()
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	v.report = func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	v.openSettings(pageIPs)
	const host = "github.com"
	const suggested = "1.1.1.1"
	const local = "192.0.2.7"
	now := v.clock.Peek()
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: now, Entries: map[string][]string{host: {suggested}}})
	tt.Frame()
	for _, key := range []string{keyIpAuto, keyIpAddress, keyIpWeb, keyIpRelease, keyIpApi, keyIpObjects, keyIpIcons, keyNoMapping} {
		if !tt.HasText(v.tr(key)()) {
			t.Fatal(key, tt.Texts())
		}
	}
	if !tt.HasText(suggested) || tt.HasText(v.tr(keyPrefer)()) {
		t.Fatal(msgManualControlsVisibleBeforeExpansion, tt.Texts())
	}
	v.localIPs.Set(map[string]network.LocalChoice{host: {IP: local, Source: testAliDNS, Until: now.Add(time.Minute), Checked: now}})
	tt.Frame()
	if !tt.HasText(v.tr(keyIpLocal)()) || !tt.HasText(local) {
		t.Fatal(msgLocalAddressMissing, tt.Texts())
	}
	click(t, tt, v.tr(keyIpEdit)())
	click(t, tt, v.tr(keyPrefer)())
	tt.Frame()
	ip, until := a.Hosts.PreferredUntil(host)
	if ip != suggested || time.Until(until) < 59*time.Minute || !tt.HasText(fmt.Sprintf(v.tr(keyIpUntil)(), until.Local().Format(clockLayout))) {
		t.Fatal(msgManualPreferenceOrExpiryMissing, tt.Texts())
	}
	click(t, tt, v.tr(keyAutoIp)())
	tt.Frame()
	if a.Hosts.Preferred(host) != emptyString || !tt.HasText(v.tr(keyIpLocal)()) || !tt.HasText(local) {
		t.Fatal(msgManualResetLostLocalChoice, tt.Texts())
	}
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: now.Add(-3 * time.Hour), Entries: map[string][]string{host: {suggested}}})
	tt.Frame()
	if tt.HasText(suggested) || tt.HasText(v.tr(keyPrefer)()) {
		t.Fatal(msgExpiredIPStillOffered)
	}
	tt.Resize(820, 1120)
	click(t, tt, v.tr(keyCollapse)())
	tt.Frame()
	if !tt.HasText(local) || tt.HasText(v.tr(keyIpAddress)()) {
		t.Fatal(msgCompactLayoutLostPreferredIP, tt.Texts())
	}
	v.mapping.Set(false)
	tt.Frame()
	if !tt.HasText(v.tr(keyIpOff)()) || tt.HasText(v.tr(keyIpAuto)()) {
		t.Fatal(msgDisabledIPSelectionShownAsActive, tt.Texts())
	}
}
