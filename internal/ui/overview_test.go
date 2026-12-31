package ui

import (
	"net/http"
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
		}, testDIP200, testDIP200)
		t.Cleanup(tt.Close)
		for _, tc := range []struct {
			checked, passed int
			want            string
		}{
			{sampleCount0, sampleCount0, sampleTestCheckRingSeparatesFailedAndPending}, {sampleCount2, sampleCount1, sampleBR}, {sampleCount4, sampleCount2, sampleBBRR}, {sampleCount4, sampleCount0, sampleRRRR}, {sampleCount4, sampleCount4, sampleBBBB},
		} {
			var checks []network.Check
			for i, host := range network.DiagnosticHosts()[:tc.checked] {
				c := network.Check{Host: host, Status: http.StatusOK}
				if i >= tc.passed {
					c.Error = codeConnectionFailed
				}
				checks = append(checks, c)
			}
			v.checking.Set(tc.checked > wantCount0 && tc.checked < wantCount4)
			v.checks.Set(checks)
			tt.Frame()
			img := tt.Image()
			// Scan each quadrant diagonally, away from text and segment joins.
			got := []byte(sampleTestCheckRingSeparatesFailedAndPending)
			for i, dir := range [][pairLength]int{{sampleCount1, -unitStep}, {sampleCount1, sampleCount1}, {-unitStep, sampleCount1}, {-unitStep, -unitStep}} {
				for d := testDIP36; d < wantCount65; d++ {
					c := img.RGBAAt(testDIP100+dir[firstIndex]*d, testDIP100+dir[secondIndex]*d)
					if int(c.R)-int(c.B) > wantCount40 {
						got[i] = sampleR
					} else if int(c.B)-int(c.R) > wantCount40 {
						got[i] = sampleB
					}
				}
			}
			if string(got) != tc.want {
				t.Errorf(msgDCheckedDPassedRingSWant, tc.checked, tc.passed, got, tc.want)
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
	v.checks.Set([]network.Check{{Host: apiHost, Status: http.StatusOK, Duration: testMilliseconds134 * time.Millisecond, At: time.Now()}})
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
	if !tt.HasText(v.tr(keyRelayBuiltin)()) {
		t.Fatal(msgProxyPageLostReviewedService)
	}
	// The settings categories and main navigation remain reachable.
	tt.Resize(testDIP820, testDIP600)
	tt.Frame()
	click(t, tt, wantAbout)
	if v.settingsTab.Peek() != keyAbout {
		t.Fatal(msgLastCategoryUnreachable)
	}
	click(t, tt, wantMyApps)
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
	if !tt.HasText(wantNotChecked) || tt.HasExactText(sample04) {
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
	if !tt.HasExactText(sample04) {
		t.Fatal(tt.Texts())
	}
}

func TestLatencyWindowAndDiagnosticComparison(t *testing.T) {
	now := time.Now()
	pts, summary := latencySeries(now, []network.Observation{
		{Route: sourceSystemDNS, At: now.Add(-testMinutes31 * time.Minute), Status: http.StatusOK, Duration: time.Second},
		{Route: sourceSystemDNS, At: now.Add(-time.Minute), Status: http.StatusOK, Duration: testMilliseconds20 * time.Millisecond},
		{Route: sourceOfficialMapping, At: now, Error: testConnectTimeout},
		{Route: sourceOfficialRedirect, At: now, Status: http.StatusFound},
	})
	if len(pts) != singleItem || pts[firstIndex].value != wantCount20 || summary.total != wantCount2 || summary.success != wantCount1 {
		t.Fatal(pts, summary)
	}
	c := network.Check{Status: http.StatusOK, Duration: testMilliseconds40 * time.Millisecond}
	if comparison([]network.Check{c}).value != emDash {
		t.Fatal(msgImprovementWithoutBaseline)
	}
	c.Baseline = &network.Check{Status: http.StatusOK, Duration: testMilliseconds100 * time.Millisecond}
	for _, tc := range []struct {
		ms   int
		want latencyComparison
	}{
		{testDIP40, latencyComparison{keyImprovement, test60, sampleCount1}},
		{testDIP100, latencyComparison{keyLatencyChange, zeroPercent, sampleCount1}},
		{testDIP447, latencyComparison{keyLatencyIncrease, test347, sampleCount1}},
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
		{Route: sourceOfficialRedirect, Status: http.StatusFound},
		{Route: sourceOfficialMapping, Status: http.StatusOK, Duration: testMilliseconds10 * time.Millisecond},
		{Route: sourceSystemDNS, Status: http.StatusInternalServerError, Duration: testMilliseconds30 * time.Millisecond},
		{Route: sourceSystemDNS, Error: testRequestFailed, Duration: testSeconds8 * time.Second},
	})
	if stats.total != wantCount3 || stats.success != wantCount1 || stats.responded != wantCount2 || stats.average != testMilliseconds20*time.Millisecond {
		t.Fatalf(msgMisleadingMetrics, stats)
	}
	if empty := requestStats(nil); empty.total != wantCount0 || empty.responded != wantCount0 {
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
	v.clock.Set(now.Add(testHours2 * time.Hour))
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

func TestRelayRefreshInBuiltinActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.openSettings(pageChannels)
	tt.Frame()
	var queued int
	v.background = func(func()) { queued++ }
	for _, width := range []float32{testDIP1440, testDIP900} {
		if width == testDIP900 {
			v.language.Set(languageEnglish)
		}
		tt.Resize(width, testDIP900)
		tt.Frame()
		if !tt.HasExactText(v.tr(keyRelayBuiltin)()) {
			t.Fatal(tt.Texts())
		}
		check, found := tt.AccessByRole(ui.RoleButton, v.tr(keyCheck)()+singleSpace+v.tr(keyRelayBuiltin)())
		refresh, ok := tt.AccessByRole(ui.RoleButton, v.tr(keyRelayRefresh)())
		if !found || !ok || check.Bounds.Center().Y != refresh.Bounds.Center().Y ||
			refresh.Bounds.X < check.Bounds.X+check.Bounds.W || refresh.Bounds.X+refresh.Bounds.W > width {
			t.Fatal(width, check.Bounds, refresh.Bounds)
		}
	}
	click(t, tt, v.tr(keyRelayRefresh)())
	click(t, tt, v.tr(keyRelayRefresh)())
	if queued != singleItem || v.fallback.Peek() || !v.prefs.Peek().BuiltinEnabled() {
		t.Fatal(msgExplicitChannelChoiceNotDispatched, queued, tt.Texts())
	}
}

func TestRelayRowsShowRealCheckAndCooldownWithoutEnablingFallback(t *testing.T) {
	tt, v := shellFixture(t)
	v.openSettings(pageChannels)
	tt.Frame()
	for _, source := range network.RelaySources() {
		if tt.HasText(source.Name) || tt.HasText(source.Host) {
			t.Fatal(msgMissingEndpoint, source)
		}
	}
	called := emptyString
	v.probeRelay = func(id string) { called = id }
	check := v.tr(keyCheck)() + singleSpace + v.tr(keyRelayBuiltin)()
	click(t, tt, check)
	if called != emptyString || v.fallback.Peek() {
		t.Fatal(msgProbeChangedConsentOrSelectedWrongEndpoint, called)
	}
	v.fallback.Set(true)
	tt.Frame()
	click(t, tt, check)
	if called != network.BuiltinRelayID || !v.fallback.Peek() {
		t.Fatal(msgProbeChangedConsentOrSelectedWrongEndpoint, called)
	}
	now := time.Now()
	v.clock.Set(now)
	v.relays.Set([]network.RelayStatus{{RelaySource: network.RelaySources()[firstIndex], Enabled: true, CheckedAt: now, RangeReadable: true}, {RelaySource: network.RelaySources()[secondIndex], Enabled: true, CoolingUntil: now.Add(time.Minute)}})
	tt.Frame()
	if !tt.HasText(wantRelayRangeReadable) {
		t.Fatal(msgRealStatusNotRendered)
	}
	v.relays.Set(v.relays.Peek()[secondIndex:])
	tt.Frame()
	if v.relayStatusText(network.BuiltinRelayID) != testRelayRowsShowRealCheckAndCooldownWithoutEnablingFallback+now.Add(time.Minute).Format(clockSecondsLayout) {
		t.Fatal(msgRealStatusNotRendered)
	}
	v.clock.Set(now.Add(testMinutes2 * time.Minute))
	tt.Frame()
	if v.relayStatusText(network.BuiltinRelayID) != wantNotChecked {
		t.Fatal(msgCooldownDidNotExpire)
	}
}

func TestSparseLatencySeries(t *testing.T) {
	now := time.Date(timeField2026, timeField12, timeField12, timeField17, timeField40, timeField0, timeField0, time.Local)
	obs := []network.Observation{
		{At: now, Route: sourceSystemDNS, Status: http.StatusOK, Duration: testMilliseconds80 * time.Millisecond},
		{At: now.Add(-testMinutes30 * time.Minute), Route: sourceOfficialMapping, Status: http.StatusOK, Duration: testMilliseconds20 * time.Millisecond},
		{At: now.Add(-testMinutes30*time.Minute + time.Second), Route: sourceLocalPreference, Status: http.StatusOK, Duration: testMilliseconds50 * time.Millisecond},
		{At: now.Add(-testMinutes10 * time.Minute), Route: sourceSystemDNS, Error: testRequestFailed},
		{At: now.Add(time.Second), Route: sourceSystemDNS, Status: http.StatusOK, Duration: time.Second},
	}
	pts, stats := latencySeries(now, obs)
	if len(pts) != wantCount2 || pts[firstIndex].value != wantCount35 || pts[secondIndex].value != wantCount80 || !pts[secondIndex].at.Equal(now) || stats.average != testMilliseconds50*time.Millisecond || stats.preferred != wantCount2 || stats.total != wantCount4 {
		t.Fatal(pts, stats)
	}
	for _, values := range [][]sample{pts, {{value: testRatio0p2}}, {{value: testDIP34}, {value: testDIP45}}, {{value: sampleCount28}, {value: testDIP5473}}} {
		axis := chartRange(values, true)
		if axis.low < wantCount0 || axis.high <= axis.low || axis.low > values[firstIndex].value || axis.high < values[len(values)-lastIndexOffset].value {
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
	if got := v.domainRows(true); len(got) != wantCount4 || got[firstIndex].origin != wantRouteBaseline || got[secondIndex].value != emDash || got[secondIndex].status != emDash {
		t.Fatal(got)
	}
	checks := append([]network.Check(nil), v.checks.Peek()...)
	checks[firstIndex].Route = sourceLocalPreference
	checks[thirdIndex].Route = sourceSystemDNS
	checks[thirdIndex].SyntheticDNS = true
	checks[fourthIndex].Route = sourceSystemDNS
	checks[fourthIndex].Error = testRequestFailed
	v.checks.Set(checks)
	tt.Frame()
	if got := v.domainRows(false); len(got) != wantCount4 || got[firstIndex].origin != wantLocalLive || got[secondIndex].origin != textHelloGitHub || got[thirdIndex].status != emDash || got[fourthIndex].status != emDash {
		t.Fatal(got)
	}
	if got := v.domainRows(true); len(got) != wantCount4 || got[firstIndex].origin != wantRouteBaseline || got[thirdIndex].value != textTUNFakeIP || got[fourthIndex].status != wantCheckFailed {
		t.Fatal(got)
	}
	if !tt.HasText(textTUNFakeIP) || !tt.HasText(wantRouteBaseline) {
		t.Fatal(tt.Texts())
	}
	if got := v.relayRows(); len(got) != wantCount1 || got[firstIndex].id != network.BuiltinRelayID || got[firstIndex].status != wantFallbackDisabled {
		t.Fatal(got)
	}
	click(t, tt, v.tr(keyRelayBuiltin)())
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
	delete(hosts.Entries, network.DiagnosticHosts()[thirdIndex])
	v.hosts.Set(hosts)
	tt.Resize(testDIP1280, testDIP900)
	tt.Frame()
	tt.Frame()
	primary, p := tt.Find(v.tr(keyRoutePreferred)())
	dns, d := tt.Find(v.tr(keyRouteDirect)())
	relay, r := tt.Find(v.tr(keyDiagRelays)())
	ipRows, dnsRows := v.domainRows(false), v.domainRows(true)
	if len(ipRows) != wantCount4 || len(dnsRows) != wantCount4 || ipRows[thirdIndex].value != emDash || ipRows[firstIndex].value == emDash {
		t.Fatal(ipRows, dnsRows)
	}
	for i, host := range network.DiagnosticHosts() {
		if dnsRows[i].host != host || ipRows[i].host != host || dnsRows[i].value != emDash || dnsRows[i].status != emDash || ipRows[i].status != emDash {
			t.Fatal(ipRows[i], dnsRows[i])
		}
	}
	if !p || !d || !r || dns.Y != primary.Y || relay.Y != primary.Y || relay.X >= primary.X || primary.X >= dns.X {
		t.Fatal(primary, dns, relay)
	}
	current := original[thirdIndex]
	current.Route = sourceSystemDNS
	current.Baseline = nil
	updated := withCheck(original, current)
	if len(updated) != wantCount4 || original[thirdIndex].Route == current.Route || updated[thirdIndex] != current || updated[firstIndex] != original[firstIndex] {
		t.Fatal(updated)
	}
	v.checks.Set(withCheck(updated, network.Check{Host: network.ArchiveHost, Status: http.StatusOK, At: v.clock.Peek()}))
	v.clock.Set(v.clock.Peek().Add(testHours24 * time.Hour))
	tt.Frame()
	tt.Frame()
	after, _ := tt.Find(v.tr(keyRouteDirect)())
	if after.X != dns.X || after.Y != dns.Y || !tt.HasText(test44) || !tt.HasText(date(current.At)) || len(v.domainRows(true)) != wantCount4 {
		t.Fatal(dns, tt.Texts())
	}
}

const (
	msgDCheckedDPassedRingSWant                  = "%d checked, %d passed: ring %s, want %s"
	sample04                                     = "0/4"
	sampleB                                      = 'B'
	sampleBBBB                                   = "BBBB"
	sampleBBRR                                   = "BBRR"
	sampleBR                                     = "BR--"
	sampleR                                      = 'R'
	sampleRRRR                                   = "RRRR"
	sampleTestCheckRingSeparatesFailedAndPending = "----"
	timeField40                                  = 40
)
