package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestOverviewNavigationAndRealActions(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageOverview)
	tt.Frame()
	if !tt.HasText("官方连接尚未检测") || !tt.HasText("HelloGitHub 数据源") {
		t.Fatal("overview did not expose the requested panels")
	}
	called := "not called"
	v.check = func(host string) { called = host }
	click(t, tt, "全部检测")
	if called != "" {
		t.Fatal("check all did not dispatch")
	}
	var enabled bool
	v.setMapping = func(on bool) { enabled = on }
	click(t, tt, "启用 HelloGitHub IP 优选")
	if enabled || v.mapping.Peek() {
		t.Fatal("mapping toggle did not dispatch its new value")
	}
	v.checks.Set([]network.Check{{Host: "api.github.com", Status: 200, Duration: 134 * time.Millisecond, At: time.Now()}})
	tt.Frame()
	click(t, tt, "网络诊断")
	if !tt.HasText("HTTPS / HTTP 200") {
		t.Fatal("diagnostics lost actual check result")
	}
	v.hosts.Set(network.HostsSnapshot{Entries: map[string][]string{"github.com": {"8.8.8.8"}}})
	click(t, tt, "IP 地址库")
	if !tt.HasText("8.8.8.8") {
		t.Fatal("IP page did not use current host snapshot")
	}
	click(t, tt, "代理通道")
	if !tt.HasText("GH-Proxy") {
		t.Fatal("proxy page lost reviewed service")
	}
	// The grouped sidebar scrolls at the minimum supported window height.
	tt.Resize(820, 600)
	tt.Frame()
	tt.Scroll(ui.Point{X: 90, Y: 260}, 0, 400)
	tt.Frame()
	click(t, tt, "应用设置")
	if v.page.Peek() != pageSettings {
		t.Fatal("settings unreachable at minimum size")
	}
}

func TestRequestMetricsExcludeConnectionHopsAndDoNotCallTimeoutsResponses(t *testing.T) {
	stats := requestStats([]network.Observation{
		{Route: "connection-attempt", Error: "connect_or_tls_failed"},
		{Route: "official-redirect", Status: 302},
		{Route: "official-mapping", Status: 200, Duration: 10 * time.Millisecond},
		{Route: "system-dns", Status: 500, Duration: 30 * time.Millisecond},
		{Route: "system-dns", Error: "request_failed", Duration: 8 * time.Second},
	})
	if stats.total != 3 || stats.success != 1 || stats.responded != 2 || stats.average != 20*time.Millisecond {
		t.Fatalf("misleading metrics: %+v", stats)
	}
	if empty := requestStats(nil); empty.total != 0 || empty.responded != 0 {
		t.Fatal("empty history fabricated samples")
	}
}

func TestSourceValidityExpiresWithoutChangingSnapshot(t *testing.T) {
	tt, v := shellFixture(t)
	now := time.Now()
	v.hosts.Set(network.HostsSnapshot{ConfirmedAt: now.Add(-time.Hour)})
	v.page.Set(pageOverview)
	v.clock.Set(now)
	tt.Frame()
	if !tt.HasText("数据有效") {
		t.Fatal("fresh snapshot was not current")
	}
	v.clock.Set(now.Add(2 * time.Hour))
	tt.Frame()
	if !tt.HasText("缓存已过期") || tt.HasText("数据有效") {
		t.Fatal("source state remained current after expiry")
	}
}

func TestReviewedFallbackRequiresExplicitToggle(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageChannels)
	tt.Frame()
	called := false
	v.setFallback = func(enabled bool) { called = enabled }
	if v.fallback.Peek() {
		t.Fatal("fallback enabled by default")
	}
	click(t, tt, "启用附件回退")
	if !called || !v.fallback.Peek() {
		t.Fatal("explicit channel choice not dispatched")
	}
}

func TestRelayRowsShowRealCheckAndCooldownWithoutEnablingFallback(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageChannels)
	tt.Frame()
	for _, source := range network.RelaySources() {
		if !tt.HasText(source.Name) || !tt.HasText(source.Host) {
			t.Fatal("missing endpoint", source)
		}
	}
	called := ""
	v.probeRelay = func(id string) { called = id }
	click(t, tt, "检测 GHProxy.net")
	if called != "ghproxy-net" || v.fallback.Peek() {
		t.Fatal("probe changed consent or selected wrong endpoint", called)
	}
	now := time.Now()
	v.clock.Set(now)
	v.relays.Set([]network.RelayStatus{{RelaySource: network.RelaySources()[0], RangeReadable: true}, {RelaySource: network.RelaySources()[1], CoolingUntil: now.Add(time.Minute)}})
	tt.Frame()
	if !tt.HasText("分段可读") || v.relayStatusText("gh-proxy-cdn") != "冷却中 / "+now.Add(time.Minute).Format("15:04:05") {
		t.Fatal("real status not rendered")
	}
	v.clock.Set(now.Add(2 * time.Minute))
	tt.Frame()
	if v.relayStatusText("gh-proxy-cdn") != "未检测" {
		t.Fatal("cooldown did not expire")
	}
}
