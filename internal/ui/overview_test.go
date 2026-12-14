package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestCheckRingSeparatesFailedAndPending(t *testing.T) {
	light, dark := themes()
	for _, theme := range []*ui.Theme{light, dark} {
		var v desktopShell
		tt := ui.NewTester(func() {
			ui.Current().SetTheme(theme)
			v.language = ui.NewSignal(languageChinese)
			v.checks = ui.NewSignalFunc([]network.Check{}, nil)
			v.checking = ui.NewSignal(false)
			ui.Column().Style(pageFill).Children(v.checkRing)
		}, 200, 200)
		t.Cleanup(tt.Close)
		for _, tc := range []struct {
			checked, passed int
			want            string
		}{
			{0, 0, "----"}, {2, 1, "BR--"}, {4, 2, "BBRR"}, {4, 0, "RRRR"}, {4, 4, "BBBB"},
		} {
			var checks []network.Check
			for i, host := range network.DiagnosticHosts()[:tc.checked] {
				c := network.Check{Host: host, Status: 200}
				if i >= tc.passed {
					c.Error = codeConnectionFailed
				}
				checks = append(checks, c)
			}
			v.checking.Set(tc.checked > 0 && tc.checked < 4)
			v.checks.Set(checks)
			tt.Frame()
			img := tt.Image()
			// Scan each quadrant diagonally, away from text and segment joins.
			got := []byte("----")
			for i, dir := range [][2]int{{1, -1}, {1, 1}, {-1, 1}, {-1, -1}} {
				for d := 36; d < 65; d++ {
					c := img.RGBAAt(100+dir[0]*d, 100+dir[1]*d)
					if int(c.R)-int(c.B) > 40 {
						got[i] = 'R'
					} else if int(c.B)-int(c.R) > 40 {
						got[i] = 'B'
					}
				}
			}
			if string(got) != tc.want {
				t.Errorf("%d checked, %d passed: ring %s, want %s", tc.checked, tc.passed, got, tc.want)
			}
		}
	}
}

func TestOverviewNavigationAndRealActions(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	tt.Frame()
	if !tt.HasText(wantConnectionUnchecked) || !tt.HasText(wantHostsSource) {
		t.Fatal(msgOverviewDidNotExposeTheRequestedPanels)
	}
	called := testNotCalled
	v.check = func(host string) { called = host }
	click(t, tt, wantCheckAll)
	if called != emptyString {
		t.Fatal(msgCheckAllDidNotDispatch)
	}
	var enabled bool
	v.setMapping = func(on bool) { enabled = on }
	click(t, tt, wantMappingToggle)
	if enabled || v.mapping.Peek() {
		t.Fatal(msgMappingToggleDidNotDispatchItsNewValue)
	}
	v.checks.Set([]network.Check{{Host: apiHost, Status: 200, Duration: 134 * time.Millisecond, At: time.Now()}})
	tt.Frame()
	click(t, tt, wantDiagnostics)
	if !tt.HasText(wantDiagNormal) {
		t.Fatal(msgMissingConnectionResult)
	}
	click(t, tt, wantDiagnosticApi)
	if !tt.HasText(testHttpsHTTP200) {
		t.Fatal(msgDiagnosticsLostActualCheckResult)
	}
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: v.clock.Peek(), Entries: map[string][]string{githubHost: {test8888}}})
	click(t, tt, wantSettings)
	click(t, tt, wantIpDatabase)
	if !tt.HasText(test8888) {
		t.Fatal(msgIPPageDidNotUseCurrentHostSnapshot)
	}
	click(t, tt, wantChannels)
	if !tt.HasText(testGHProxy2) {
		t.Fatal(msgProxyPageLostReviewedService)
	}
	// The settings categories and main navigation remain reachable.
	tt.Resize(820, 600)
	tt.Frame()
	click(t, tt, wantAbout)
	if v.settingsTab.Peek() != keyAbout {
		t.Fatal(msgLastCategoryUnreachable)
	}
	click(t, tt, wantOverview)
	tt.Frame()
	click(t, tt, wantSettings)
	if v.page.Peek() != pageSettings {
		t.Fatal(msgSettingsUnreachableAtMinimumSize)
	}
}

func TestUncheckedStatusAndSingleDiagnosticAction(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	tt.Frame()
	if !tt.HasText(wantNotChecked) || tt.HasExactText("0/4") {
		t.Fatal(tt.Texts())
	}
	v.page.Set(pageDiagnostics)
	tt.Frame()
	if !tt.HasText(v.tr(keyDiagStart)()) || tt.HasText(v.tr(keyDiagRetry)()) {
		t.Fatal(tt.Texts())
	}
	var failed []network.Check
	for _, host := range network.DiagnosticHosts() {
		failed = append(failed, network.Check{Host: host, Error: codeConnectionFailed, At: time.Now()})
	}
	v.checks.Set(failed)
	tt.Frame()
	if tt.HasText(v.tr(keyDiagStart)()) || !tt.HasText(v.tr(keyDiagRetry)()) {
		t.Fatal(tt.Texts())
	}
	v.page.Set(pageOverview)
	tt.Frame()
	if !tt.HasExactText("0/4") {
		t.Fatal(tt.Texts())
	}
}

func TestLatencyWindowAndDiagnosticComparison(t *testing.T) {
	now := time.Now()
	pts, summary := latencySeries(now, []network.Observation{
		{Route: sourceSystemDNS, At: now.Add(-31 * time.Minute), Status: 200, Duration: time.Second},
		{Route: sourceSystemDNS, At: now.Add(-time.Minute), Status: 200, Duration: 20 * time.Millisecond},
		{Route: sourceOfficialMapping, At: now, Error: testConnectTimeout},
		{Route: sourceOfficialRedirect, At: now, Status: 302},
	})
	if len(pts) != 1 || pts[0].value != 20 || summary.total != 2 || summary.success != 1 {
		t.Fatal(pts, summary)
	}
	c := network.Check{Status: 200, Duration: 40 * time.Millisecond}
	if comparison([]network.Check{c}).value != emDash {
		t.Fatal(msgImprovementWithoutBaseline)
	}
	c.Baseline = &network.Check{Status: 200, Duration: 100 * time.Millisecond}
	for _, tc := range []struct {
		ms   int
		want latencyComparison
	}{
		{40, latencyComparison{keyImprovement, test60, 1}},
		{100, latencyComparison{keyLatencyChange, zeroPercent, 1}},
		{447, latencyComparison{keyLatencyIncrease, test347, 1}},
	} {
		c.Duration = time.Duration(tc.ms) * time.Millisecond
		if got := comparison([]network.Check{c}); got != tc.want {
			t.Fatalf(msgComparisonAtMsWant, tc.ms, got, tc.want)
		}
	}
	c.Baseline.SyntheticDNS = true
	if comparison([]network.Check{c}).value != emDash {
		t.Fatal(msgFakeIPWasTreatedAsABaseline)
	}
}

func TestRequestMetricsExcludeConnectionHopsAndDoNotCallTimeoutsResponses(t *testing.T) {
	stats := requestStats([]network.Observation{
		{Route: testConnectionAttempt, Error: testConnectOrTlsFailed},
		{Route: sourceOfficialRedirect, Status: 302},
		{Route: sourceOfficialMapping, Status: 200, Duration: 10 * time.Millisecond},
		{Route: sourceSystemDNS, Status: 500, Duration: 30 * time.Millisecond},
		{Route: sourceSystemDNS, Error: testRequestFailed, Duration: 8 * time.Second},
	})
	if stats.total != 3 || stats.success != 1 || stats.responded != 2 || stats.average != 20*time.Millisecond {
		t.Fatalf(msgMisleadingMetrics, stats)
	}
	if empty := requestStats(nil); empty.total != 0 || empty.responded != 0 {
		t.Fatal(msgEmptyHistoryFabricatedSamples)
	}
}

func TestSourceValidityExpiresWithoutChangingSnapshot(t *testing.T) {
	tt, v := shellFixture(t)
	now := time.Now()
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: now.Add(-time.Hour)})
	v.page.Set(pageOverview)
	v.clock.Set(now)
	tt.Frame()
	if !tt.HasText(wantSourceValid) {
		t.Fatal(msgFreshSnapshotWasNotCurrent)
	}
	v.clock.Set(now.Add(2 * time.Hour))
	tt.Frame()
	if !tt.HasText(wantSourceStale) || tt.HasText(wantSourceValid) {
		t.Fatal(msgSourceStateRemainedCurrentAfterExpiry)
	}
}

func TestReviewedFallbackRequiresExplicitToggle(t *testing.T) {
	tt, v := shellFixture(t)
	v.openSettings(pageChannels)
	tt.Frame()
	called := false
	v.setFallback = func(enabled bool) { called = enabled }
	if v.fallback.Peek() || !tt.HasText(v.tr(keyRelayPreset)()) {
		t.Fatal(msgFallbackEnabledByDefault)
	}
	click(t, tt, wantFallbackToggle)
	if !called || !v.fallback.Peek() || tt.HasText(v.tr(keyRelayPreset)()) {
		t.Fatal(msgExplicitChannelChoiceNotDispatched)
	}
}

func TestRelayRowsShowRealCheckAndCooldownWithoutEnablingFallback(t *testing.T) {
	tt, v := shellFixture(t)
	v.openSettings(pageChannels)
	tt.Frame()
	for _, source := range network.RelaySources() {
		if !tt.HasText(source.Name) || !tt.HasText(source.Host) {
			t.Fatal(msgMissingEndpoint, source)
		}
	}
	called := emptyString
	v.probeRelay = func(id string) { called = id }
	click(t, tt, testGHProxyNet3)
	if called != testGhproxyNet || v.fallback.Peek() {
		t.Fatal(msgProbeChangedConsentOrSelectedWrongEndpoint, called)
	}
	now := time.Now()
	v.clock.Set(now)
	v.relays.Set([]network.RelayStatus{{RelaySource: network.RelaySources()[0], RangeReadable: true}, {RelaySource: network.RelaySources()[1], CoolingUntil: now.Add(time.Minute)}})
	tt.Frame()
	if !tt.HasText(wantRelayRangeReadable) || v.relayStatusText(testGhProxyCdn) != testRelayRowsShowRealCheckAndCooldownWithoutEnablingFallback+now.Add(time.Minute).Format(clockSecondsLayout) {
		t.Fatal(msgRealStatusNotRendered)
	}
	v.clock.Set(now.Add(2 * time.Minute))
	tt.Frame()
	if v.relayStatusText(testGhProxyCdn) != wantNotChecked {
		t.Fatal(msgCooldownDidNotExpire)
	}
}

func TestSparseLatencySeries(t *testing.T) {
	now := time.Date(2026, 12, 12, 17, 40, 0, 0, time.Local)
	obs := []network.Observation{
		{At: now, Route: sourceSystemDNS, Status: 200, Duration: 80 * time.Millisecond},
		{At: now.Add(-30 * time.Minute), Route: sourceOfficialMapping, Status: 200, Duration: 20 * time.Millisecond},
		{At: now.Add(-30*time.Minute + time.Second), Route: sourceLocalPreference, Status: 200, Duration: 50 * time.Millisecond},
		{At: now.Add(-10 * time.Minute), Route: sourceSystemDNS, Error: testRequestFailed},
		{At: now.Add(time.Second), Route: sourceSystemDNS, Status: 200, Duration: time.Second},
	}
	pts, stats := latencySeries(now, obs)
	if len(pts) != 2 || pts[0].value != 35 || pts[1].value != 80 || !pts[1].at.Equal(now) || stats.average != 50*time.Millisecond || stats.preferred != 2 || stats.total != 4 {
		t.Fatal(pts, stats)
	}
	for _, values := range [][]sample{pts, {{value: 0.2}}, {{value: 34}, {value: 45}}, {{value: 28}, {value: 5473}}} {
		axis := chartRange(values, true)
		if axis.low < 0 || axis.high <= axis.low || axis.low > values[0].value || axis.high < values[len(values)-1].value {
			t.Fatal(values, axis)
		}
	}
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	v.clock.Set(now)
	v.observations.Set(obs)
	tt.Frame()
	if !tt.HasText(test50Ms) || !tt.HasText(test1) || !tt.HasText(wantRouteMixed) {
		t.Fatal(tt.Texts())
	}
}

func TestOverviewUsesMeasuredRoutesAndConfiguredRelays(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	tt.Frame()
	populateSamples(v)
	tt.Frame()
	if got := v.domainRows(true); len(got) != 4 || got[0].origin != wantRouteBaseline || got[1].value != emDash || got[1].status != emDash {
		t.Fatal(got)
	}
	checks := append([]network.Check(nil), v.checks.Peek()...)
	checks[0].Route = sourceLocalPreference
	checks[2].Route = sourceSystemDNS
	checks[2].SyntheticDNS = true
	checks[3].Route = sourceSystemDNS
	checks[3].Error = testRequestFailed
	v.checks.Set(checks)
	tt.Frame()
	if got := v.domainRows(false); len(got) != 4 || got[0].origin != wantLocalLive || got[1].origin != textHelloGitHub || got[2].status != emDash || got[3].status != emDash {
		t.Fatal(got)
	}
	if got := v.domainRows(true); len(got) != 4 || got[0].origin != wantRouteBaseline || got[2].value != textTUNFakeIP || got[3].status != wantCheckFailed {
		t.Fatal(got)
	}
	if !tt.HasText(textTUNFakeIP) || !tt.HasText(wantRouteBaseline) {
		t.Fatal(tt.Texts())
	}
	if got := v.relayRows(); len(got) != len(v.prefs.Peek().Relays) || got[0].status != wantFallbackDisabled {
		t.Fatal(got)
	}
	click(t, tt, network.RelayHost)
	if v.settingsTab.Peek() != pageChannels {
		t.Fatal(msgRelayGroupDidNotOpenSettings)
	}
}

func TestSparseRouteGroupsAndRecheck(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	original := v.checks.Peek()
	v.page.Set(pageOverview)
	v.checks.Set(nil)
	hosts := v.hosts.Peek()
	delete(hosts.Entries, network.DiagnosticHosts()[2])
	v.hosts.Set(hosts)
	tt.Resize(1280, 900)
	tt.Frame()
	tt.Frame()
	primary, p := tt.Find(v.tr(keyRoutePreferred)())
	dns, d := tt.Find(v.tr(keyRouteDirect)())
	relay, r := tt.Find(v.tr(keyDiagRelays)())
	ipRows, dnsRows := v.domainRows(false), v.domainRows(true)
	if len(ipRows) != 4 || len(dnsRows) != 4 || ipRows[2].value != emDash || ipRows[0].value == emDash {
		t.Fatal(ipRows, dnsRows)
	}
	for i, host := range network.DiagnosticHosts() {
		if dnsRows[i].host != host || ipRows[i].host != host || dnsRows[i].value != emDash || dnsRows[i].status != emDash || ipRows[i].status != emDash {
			t.Fatal(ipRows[i], dnsRows[i])
		}
	}
	if !p || !d || !r || dns.Y != primary.Y || relay.Y != primary.Y || dns.X <= primary.X || relay.X <= dns.X {
		t.Fatal(primary, dns, relay)
	}
	current := original[2]
	current.Route = sourceSystemDNS
	current.Baseline = nil
	updated := withCheck(original, current)
	if len(updated) != 4 || original[2].Route == current.Route || updated[2] != current || updated[0] != original[0] {
		t.Fatal(updated)
	}
	v.checks.Set(withCheck(updated, network.Check{Host: network.ArchiveHost, Status: 200, At: v.clock.Peek()}))
	v.clock.Set(v.clock.Peek().Add(24 * time.Hour))
	tt.Frame()
	tt.Frame()
	after, _ := tt.Find(v.tr(keyRouteDirect)())
	if after.X != dns.X || after.Y != dns.Y || !tt.HasText(test44) || !tt.HasText(date(current.At)) || len(v.domainRows(true)) != 4 {
		t.Fatal(dns, tt.Texts())
	}
}
