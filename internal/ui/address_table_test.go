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

func TestVerifiedAddressOutlivesPreferredRoute(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		tt.Resize(1180, 1050)
		v.openSettings(pageIPs)
		now := v.clock.Peek()
		first := network.LocalChoice{IP: "8.8.8.8", Source: network.DoHAli, Until: now.Add(time.Second)}
		second := network.LocalChoice{IP: "1.1.1.1", Source: network.DoHCloudflare, Until: now.Add(time.Minute)}
		v.localIPs.Set(map[string]network.LocalChoice{githubHost: first})
		v.localResults.Set(map[string]network.LocalResult{githubHost: {
			State: keyLocalVerified, Choice: first, Verified: []network.LocalChoice{first, second},
		}})
		tt.Frame()
		click(t, tt, v.tr(keyIpEdit)())
		v.clock.Set(first.Until)
		v.applyLocalChoices(map[string]network.LocalChoice{})
		tt.Frame()
		got := v.localResults.Peek()[githubHost]
		if got.Choice.IP != "" || len(got.Verified) != 1 || got.Verified[0].IP != second.IP ||
			tt.HasExactText(first.IP) || !tt.HasExactText(second.IP) || !tt.HasText(v.tr(keyPrefer)()) {
			t.Fatal("expected only the live alternative after route expiry", got, tt.Texts())
		}
		v.applyLocalChoices(nil)
		tt.Frame()
		if tt.HasExactText(second.IP) || tt.HasText(v.tr(keyPrefer)()) {
			t.Fatal("network change left the alternative selectable")
		}
	}
}

func TestVerifiedAddressDetails(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		tt.Resize(1180, 1050)
		v.openSettings(pageIPs)
		prefs := v.prefs.Peek()
		prefs.DoHProviders = network.DoHSelection{true, true, true}
		v.prefs.Set(prefs)
		now := v.clock.Peek()
		const host = githubHost
		good := network.LocalChoice{IP: "185.199.108.133", Sources: []string{network.DoHAli, network.DoHCloudflare}, Samples: []time.Duration{116 * time.Millisecond}, Checked: now, Until: now.Add(time.Minute)}
		other := network.LocalChoice{IP: "2606:50c0:8000::154", Sources: []string{network.DoHCloudflare}, Samples: []time.Duration{127 * time.Millisecond}, Checked: now, Until: now.Add(5 * time.Second)}
		v.localIPs.Set(map[string]network.LocalChoice{host: good})
		v.localResults.Set(map[string]network.LocalResult{host: {State: keyLocalVerified, Choice: good, Verified: []network.LocalChoice{good, other}, Checks: []network.LocalCheck{
			{Family: "IPv4", Reason: keyLocalVerified, Count: 1},
			{Family: "IPv4", Reason: "local_timeout", Count: 1},
			{Family: "IPv4", Reason: "local_untested", Count: 2},
			{Family: "IPv6", Reason: keyLocalVerified, Count: 1},
			{Family: "IPv6", Reason: "local_untested", Count: 3},
		}, Lookups: []network.DoHLookup{
			{Provider: network.DoHAli, Family: "IPv4", Duration: 8 * time.Millisecond, Answers: 4},
			{Provider: network.DoHAli, Family: "IPv6", Duration: 9 * time.Millisecond},
			{Provider: network.DoHCloudflare, Family: "IPv4", Duration: 176 * time.Millisecond, Answers: 4},
			{Provider: network.DoHCloudflare, Family: "IPv6", Duration: 182 * time.Millisecond, Answers: 4},
			{Provider: network.DoHGoogle, Family: "IPv4", Duration: 5 * time.Second, Reason: "local_timeout"},
			{Provider: network.DoHGoogle, Family: "IPv6", Duration: 194 * time.Millisecond},
		}}})
		tt.Frame()
		click(t, tt, v.tr(keyIpEdit)())
		tt.Frame()
		if !tt.HasText(v.tr(keyLocalChecks)()) || !tt.HasText(v.tr("local_untested")()) {
			t.Fatal(tt.Texts())
		}
		if !tt.HasExactText(other.IP) || !tt.HasExactText(v.localSources(good)) || !tt.HasText(v.tr("local_timeout")()) || !tt.HasText(v.tr(keyLocalNoAnswer)()) || !tt.HasText(phase(176*time.Millisecond)) {
			t.Fatal(tt.Texts())
		}
		v.clock.Set(now.Add(6 * time.Second))
		v.applyLocalChoices(v.localIPs.Peek())
		tt.Frame()
		if tt.HasText(other.IP) || len(v.localResults.Peek()[host].Verified) != 1 {
			t.Fatal("expired candidate retained")
		}
		v.preferred.Set(map[string]manualIP{host: {ip: good.IP, until: now.Add(time.Hour)}})
		v.applyLocalChoices(nil)
		tt.Frame()
		if len(v.localResults.Peek()[host].Verified) != 0 || tt.HasText(v.tr(keyPrefer)()) {
			t.Fatal("revoked candidates still available")
		}
	}
}
