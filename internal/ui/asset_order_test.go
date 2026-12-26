package ui

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestDragDownloadRoutesAndOpenSettings(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	v.page.Set(pageOverview)
	tt.Resize(testDIP1280, testDIP900)
	tt.Frame()
	tt.Frame()
	drag := func(from, to string, cancel bool) {
		before := v.prefs.Peek().AssetOrder
		t.Helper()
		a, found := tt.Find(from)
		b, ok := tt.Find(to)
		if !found || !ok {
			t.Fatal(from, to, tt.Texts())
		}
		p := a.Center()
		tt.Press(p, primaryPointerButton)
		tt.MoveTo(ui.Point{X: p.X + testDIP8, Y: p.Y + testDIP8})
		tt.MoveTo(b.Center())
		tt.Frame()
		tt.Advance(testMilliseconds200 * time.Millisecond)
		tt.Frame()
		if v.prefs.Peek().AssetOrder != before {
			t.Fatal(msgDragPreviewSavedTooEarly)
		}
		if cancel {
			tt.KeyPress(sampleCount0, ui.KeyEscape)
		}
		tt.Release(b.Center())
		tt.Frame()
		tt.Advance(testMilliseconds200 * time.Millisecond)
		tt.Frame()
	}
	checkColumns := func(relayFirst bool) {
		t.Helper()
		relay, hasRelay := tt.Find(v.tr(keyDiagRelays)())
		ip, hasIP := tt.Find(v.tr(keyRoutePreferred)())
		dns, hasDNS := tt.Find(v.tr(keyRouteDirect)())
		host, hasHost := tt.Find(network.RelayHost)
		if !hasRelay || !hasIP || !hasDNS || !hasHost || (relay.X < ip.X) != relayFirst ||
			ip.X >= dns.X || relay.X >= dns.X || host.Center().X < relay.X || host.Center().X > relay.X+relay.W {
			t.Fatal(relay, ip, dns, host)
		}
	}
	checkColumns(true)
	drag(testDragDownloadRoutesAndOpenSettings, testIP, true)
	if v.prefs.Peek().AssetOrder != network.DefaultAssetOrder() || v.page.Peek() != pageOverview {
		t.Fatal(msgCancelledDragChangedOrderOrPage)
	}
	drag(testDragDownloadRoutesAndOpenSettings, testIP, false)
	if got := v.prefs.Peek().AssetOrder; got != (network.AssetOrder{network.PreferredIP, network.ThirdParty, network.SystemDNS}) || v.page.Peek() != pageOverview || v.fallback.Peek() {
		t.Fatal(got, v.page.Peek())
	}
	checkColumns(false)
	for _, label := range []string{wantRouteOrder, wantRoutePreferred, wantNetworkOff, wantDiagRelays, network.RelayHost, testReleaseAssets} {
		click(t, tt, label)
		if v.page.Peek() != pageSettings || v.settingsTab.Peek() != pageChannels || !tt.HasText(wantRouteOrder) {
			t.Fatal(msgMissingOrderSettings, label)
		}
		v.page.Set(pageOverview)
		tt.Frame()
	}
	click(t, tt, wantRouteOrder)
	drag(testDNS, testIP, false)
	if got := v.prefs.Peek().AssetOrder; got != (network.AssetOrder{network.SystemDNS, network.PreferredIP, network.ThirdParty}) {
		t.Fatal(got)
	}
	drag(testDragDownloadRoutesAndOpenSettings, testDNS, false)
	if v.prefs.Peek().AssetOrder[firstIndex] != network.ThirdParty {
		t.Fatal(msgDragBackFailed)
	}
	original := v.prefs.Peek().Relays
	drag(testGHProxy, testGHProxyNet, true)
	if !slices.Equal(original, v.prefs.Peek().Relays) {
		t.Fatal(msgCancelledServiceDragPersisted)
	}
	drag(testGHProxy, testGHProxyNet, false)
	if got := v.prefs.Peek().Relays; got[fourthIndex] != original[firstIndex] || got[firstIndex] != original[secondIndex] {
		t.Fatal(got)
	}
	click(t, tt, wantRestoreDefaultsAction)
	if v.prefs.Peek().AssetOrder != network.DefaultAssetOrder() {
		t.Fatal(msgResetFailed)
	}
}

func TestOrderHandleInput(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	tt.Resize(testDIP1280, testDIP900)
	v.page.Set(pageOverview)
	check := func(label string) {
		t.Helper()
		tt.Frame()
		tt.Advance(time.Second)
		click(t, tt, label)
		tt.MoveTo(ui.Point{X: testDIP2, Y: testDIP2})
		if tt.Focused(label) {
			t.Errorf(msgMouseClickFocusedS, label)
		}
	}
	check(testIP)
	v.openSettings(pageChannels)
	check(testIP)
	check(testGHProxy)
	if err := tt.Focus(testGHProxy); err != nil {
		t.Fatal(err)
	}
	first := v.prefs.Peek().Relays[firstIndex]
	tt.KeyPress(sampleCount0, ui.KeyDown)
	tt.Frame()
	if v.prefs.Peek().Relays[secondIndex] != first {
		t.Fatal(msgKeyboardReorderFailed)
	}
}

func TestOrderHandlesFollowAndSnap(t *testing.T) {
	tt, v := shellFixture(t)
	populateSamples(v)
	tt.Resize(testDIP1280, testDIP900)
	v.page.Set(pageOverview)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	find := func(name string) ui.Point {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatal(name)
		}
		return r.Center()
	}
	drag := func(label, target, body string, vertical bool) {
		t.Helper()
		a, b := find(label), find(target)
		tt.MoveTo(find(body))
		tt.Frame()
		if tt.Cursor() == s.CursorGrab {
			t.Fatal(msgBodyIsDraggable, body)
		}
		tt.Drag(find(body), b)
		tt.Frame()
		if v.prefs.Peek().AssetOrder != network.DefaultAssetOrder() || !slices.Equal(v.prefs.Peek().Relays, network.DefaultRelays()) {
			t.Fatal(msgDraggedWithoutHandle, body)
		}
		tt.MoveTo(a)
		tt.Frame()
		if tt.Cursor() != s.CursorGrab {
			t.Error(msgMissingGrabCursor, label, tt.Cursor())
		}
		tt.Press(a, primaryPointerButton)
		near, free := b, a
		if vertical {
			free.Y += testDIP24
			near.Y -= testDIP3
		} else {
			free.X += testDIP24
			near.X -= testDIP3
		}
		tt.MoveTo(free)
		tt.Frame()
		if got := find(label); math.Abs(float64(got.X-free.X))+math.Abs(float64(got.Y-free.Y)) > wantCount1 {
			t.Error(msgLag, label, free, got)
		}
		if tt.Cursor() != s.CursorGrabbing {
			t.Error(msgMissingGrabbingCursor, label, tt.Cursor(), s.CursorGrabbing)
		}
		tt.MoveTo(near)
		tt.Frame()
		if got := find(label); math.Abs(float64(got.X-b.X))+math.Abs(float64(got.Y-b.Y)) > wantCount1 {
			t.Error(msgNoSnap, label, b, got)
		}
		tt.KeyPress(sampleCount0, ui.KeyEscape)
		tt.Release(near)
		tt.Frame()
		tt.Advance(testMilliseconds200 * time.Millisecond)
		tt.Frame()
	}
	drag(testIP, testDNS, githubHost, false)
	v.openSettings(pageChannels)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	drag(testIP, testDNS, wantShortMapping, false)
	drag(testGHProxy, testGHProxyCDN, testGhProxyOrg, true)
}

func TestOrderDropPersistsAfterRestart(t *testing.T) {
	dir := t.TempDir()
	open := func() *app.App {
		t.Helper()
		a, err := app.Open(t.Context(), dir, false)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	tt, v := shellFixture(t)
	tt.Resize(testDIP1280, testDIP900)
	v.openSettings(pageChannels)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	a := open()
	func() {
		defer func() {
			if err := a.Close(); err != nil {
				t.Error(err)
			}
		}()
		v.app = a
		v.ctx = t.Context()
		v.prefs.Set(a.Preferences())
		v.post = func(f func()) { f() }
		var save func()
		v.background = func(f func()) { save = f }
		tt.Frame()
		for _, labels := range [][pairLength]string{{wantRouteRelayStep, wantShortMapping}, {testGHProxyNet2, testGHProxy2}} {
			src, ok := tt.Find(testOrderDropPersistsAfterRestart + labels[firstIndex])
			dst, ok2 := tt.Find(testOrderDropPersistsAfterRestart + labels[secondIndex])
			if !ok || !ok2 {
				t.Fatal(labels)
			}
			tt.Drag(src.Center(), dst.Center())
			tt.Frame()
			if !v.saving.Peek() || save == nil {
				t.Fatal(testSQLOrderDropPersistsAfterRestartDropDidNotStartASave, labels)
			}
			save()
			tt.Frame()
			tt.Advance(testMilliseconds300 * time.Millisecond)
			tt.Frame()
			after, ok := tt.Find(testOrderDropPersistsAfterRestart + labels[firstIndex])
			if !ok || math.Abs(float64(after.X-dst.X))+math.Abs(float64(after.Y-dst.Y)) > wantCount1 {
				t.Fatal(msgNotSettled, labels, after, dst)
			}
		}
	}()
	reopened := open()
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	}()
	if p := reopened.Preferences(); p.AssetOrder != (network.AssetOrder{network.PreferredIP, network.ThirdParty, network.SystemDNS}) || p.Relays[firstIndex] != network.DefaultRelays()[fourthIndex] || !reflect.DeepEqual(p, v.prefs.Peek()) {
		t.Fatal(msgIncorrectStoredOrder, p)
	}
}

const (
	msgKeyboardReorderFailed = "keyboard reorder failed"
	msgMouseClickFocusedS    = "mouse click focused %s"
)
