package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	suggestedAddress = "1.1.1.1"
	localAddress     = "192.0.2.7"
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
	tt.Resize(testDIP1180, testDIP1100)
	v.app, v.ctx = a, t.Context()
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	v.report = func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	v.openSettings(pageIPs)
	now := v.clock.Peek()
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: now, Entries: map[string][]string{githubHost: {suggestedAddress}}})
	tt.Frame()
	for _, key := range []string{keyIpAuto, keyIpAddress, keyIpWeb, keyIpRelease, keyIpApi, keyIpObjects, keyIpIcons, keyNoMapping} {
		if !tt.HasText(v.tr(key)()) {
			t.Fatal(key, tt.Texts())
		}
	}
	if !tt.HasText(suggestedAddress) || tt.HasText(v.tr(keyPrefer)()) {
		t.Fatal(msgManualControlsVisibleBeforeExpansion, tt.Texts())
	}
	v.localIPs.Set(map[string]network.LocalChoice{githubHost: {IP: localAddress, Source: testAliDNS, Until: now.Add(time.Minute), Checked: now}})
	tt.Frame()
	if !tt.HasText(v.tr(keyIpLocal)()) || !tt.HasText(localAddress) {
		t.Fatal(msgLocalAddressMissing, tt.Texts())
	}
	click(t, tt, v.tr(keyIpEdit)())
	click(t, tt, v.tr(keyPrefer)())
	tt.Frame()
	ip, until := a.Hosts.PreferredUntil(githubHost)
	if ip != suggestedAddress || time.Until(until) < testMinutes59*time.Minute || !tt.HasText(fmt.Sprintf(v.tr(keyIpUntil)(), until.Local().Format(clockLayout))) {
		t.Fatal(msgManualPreferenceOrExpiryMissing, tt.Texts())
	}
	click(t, tt, v.tr(keyAutoIp)())
	tt.Frame()
	if a.Hosts.Preferred(githubHost) != emptyString || !tt.HasText(v.tr(keyIpLocal)()) || !tt.HasText(localAddress) {
		t.Fatal(msgManualResetLostLocalChoice, tt.Texts())
	}
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: now.Add(-testHours3 * time.Hour), Entries: map[string][]string{githubHost: {suggestedAddress}}})
	tt.Frame()
	if tt.HasText(suggestedAddress) || tt.HasText(v.tr(keyPrefer)()) {
		t.Fatal(msgExpiredIPStillOffered)
	}
	tt.Resize(testDIP820, testDIP1120)
	click(t, tt, v.tr(keyCollapse)())
	tt.Frame()
	if !tt.HasText(localAddress) || tt.HasText(v.tr(keyIpAddress)()) {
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
		tt.Resize(testDIP1180, testDIP1050)
		v.openSettings(pageIPs)
		now := v.clock.Peek()
		first := network.LocalChoice{IP: test8888, Source: network.DoHAli, Until: now.Add(time.Second)}
		second := network.LocalChoice{IP: sample1111, Source: network.DoHCloudflare, Until: now.Add(time.Minute)}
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
		if got.Choice.IP != emptyString || len(got.Verified) != singleItem || got.Verified[firstIndex].IP != second.IP ||
			tt.HasExactText(first.IP) || !tt.HasExactText(second.IP) || !tt.HasText(v.tr(keyPrefer)()) {
			t.Fatal(msgExpectedOnlyTheLiveAlternativeAfterRoute, got, tt.Texts())
		}
		v.applyLocalChoices(nil)
		tt.Frame()
		if tt.HasExactText(second.IP) || tt.HasText(v.tr(keyPrefer)()) {
			t.Fatal(msgNetworkChangeLeftTheAlternativeSelectable)
		}
	}
}

func TestVerifiedAddressDetails(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		tt.Resize(testDIP1180, testDIP1050)
		v.openSettings(pageIPs)
		prefs := v.prefs.Peek()
		prefs.DoHProviders = network.DoHSelection{true, true, true}
		v.prefs.Set(prefs)
		now := v.clock.Peek()
		good := network.LocalChoice{IP: sample185199108133, Sources: []string{network.DoHAli, network.DoHCloudflare}, Samples: []time.Duration{testMilliseconds116 * time.Millisecond}, Checked: now, Until: now.Add(time.Minute)}
		other := network.LocalChoice{IP: sample260650C08000154, Sources: []string{network.DoHCloudflare}, Samples: []time.Duration{testMilliseconds127 * time.Millisecond}, Checked: now, Until: now.Add(testSeconds5 * time.Second)}
		v.localIPs.Set(map[string]network.LocalChoice{githubHost: good})
		v.localResults.Set(map[string]network.LocalResult{githubHost: {State: keyLocalVerified, Choice: good, Verified: []network.LocalChoice{good, other}, Checks: []network.LocalCheck{
			{Family: network.FamilyIPv4, Reason: keyLocalVerified, Count: sampleCount1},
			{Family: network.FamilyIPv4, Reason: sampleLocalTimeout, Count: sampleCount1},
			{Family: network.FamilyIPv4, Reason: sampleLocalUntested, Count: sampleCount2},
			{Family: network.FamilyIPv6, Reason: keyLocalVerified, Count: sampleCount1},
			{Family: network.FamilyIPv6, Reason: sampleLocalUntested, Count: sampleCount3},
		}, Lookups: []network.DoHLookup{
			{Provider: network.DoHAli, Family: network.FamilyIPv4, Duration: testMilliseconds8 * time.Millisecond, Answers: sampleCount4},
			{Provider: network.DoHAli, Family: network.FamilyIPv6, Duration: testMilliseconds9 * time.Millisecond},
			{Provider: network.DoHCloudflare, Family: network.FamilyIPv4, Duration: testMilliseconds176 * time.Millisecond, Answers: sampleCount4},
			{Provider: network.DoHCloudflare, Family: network.FamilyIPv6, Duration: testMilliseconds182 * time.Millisecond, Answers: sampleCount4},
			{Provider: network.DoHGoogle, Family: network.FamilyIPv4, Duration: testSeconds5 * time.Second, Reason: sampleLocalTimeout},
			{Provider: network.DoHGoogle, Family: network.FamilyIPv6, Duration: testMilliseconds194 * time.Millisecond},
		}}})
		tt.Frame()
		click(t, tt, v.tr(keyIpEdit)())
		tt.Frame()
		if !tt.HasText(v.tr(keyLocalChecks)()) || !tt.HasText(v.tr(sampleLocalUntested)()) {
			t.Fatal(tt.Texts())
		}
		if !tt.HasExactText(other.IP) || !tt.HasExactText(v.localSources(good)) || !tt.HasText(v.tr(sampleLocalTimeout)()) || !tt.HasText(v.tr(keyLocalNoAnswer)()) || !tt.HasText(phase(testMilliseconds176*time.Millisecond)) {
			t.Fatal(tt.Texts())
		}
		v.clock.Set(now.Add(testSeconds6 * time.Second))
		v.applyLocalChoices(v.localIPs.Peek())
		tt.Frame()
		if tt.HasText(other.IP) || len(v.localResults.Peek()[githubHost].Verified) != singleItem {
			t.Fatal(msgExpiredCandidateRetained)
		}
		v.preferred.Set(map[string]manualIP{githubHost: {ip: good.IP, until: now.Add(time.Hour)}})
		v.applyLocalChoices(nil)
		tt.Frame()
		if len(v.localResults.Peek()[githubHost].Verified) != emptyCount || tt.HasText(v.tr(keyPrefer)()) {
			t.Fatal(msgRevokedCandidatesStillAvailable)
		}
	}
}

const (
	msgExpectedOnlyTheLiveAlternativeAfterRoute  = "expected only the live alternative after route expiry"
	msgExpiredCandidateRetained                  = "expired candidate retained"
	msgNetworkChangeLeftTheAlternativeSelectable = "network change left the alternative selectable"
	msgRevokedCandidatesStillAvailable           = "revoked candidates still available"
	sample260650C08000154                        = "2606:50c0:8000::154"
	sample185199108133                           = "185.199.108.133"
	sampleLocalTimeout                           = "local_timeout"
	sampleLocalUntested                          = "local_untested"
)
