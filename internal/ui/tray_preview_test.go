package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestTrayHover(t *testing.T) {
	var p trayPreview
	icon := mygo.Rectangle{X: -100, Y: 20, Width: 28, Height: 30}
	inside := mygo.Point{X: -82, Y: 37}
	outside := mygo.Point{X: -72, Y: 37}
	start := time.Now()
	hover := func(ms int, pt mygo.Point) bool {
		return p.hover(start.Add(time.Duration(ms)*time.Millisecond), pt, icon)
	}
	if hover(0, inside) || hover(180, outside) || hover(260, inside) || hover(550, inside) || !hover(560, inside) {
		t.Fatal("hover must be continuous for 300ms")
	}
	p.dismiss()
	if hover(600, inside) || hover(1000, inside) || hover(1100, outside) || hover(1200, inside) || !hover(1500, inside) {
		t.Fatal("click must suppress re-opening until the cursor leaves")
	}
	if p.hover(start.Add(2*time.Second), inside, mygo.Rectangle{}) {
		t.Fatal("missing tray bounds should hide the panel")
	}
}

func TestTrayPanelLiveSnapshots(t *testing.T) {
	_, v := shellFixture(t)
	tt := ui.NewTester(v.trayPanel, trayPreviewWidth, 320)
	defer tt.Close()
	tt.SetReduceMotion(true)
	check := func(want ...string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for _, s := range want {
			if !tt.HasText(s) {
				t.Fatalf("missing %q in tray %v", s, tt.Texts())
			}
		}
	}
	check(v.tr(keyTrayIdle)(), v.tr(keyConnectionUnchecked)())
	v.cards.Set([]library.Card{{State: keyUpdateAvailable}, {State: keyUpdateAvailable}, {}})
	v.observations.Set([]network.Observation{{At: v.clock.Peek(), Route: sourceSystemDNS, Status: 200, Duration: 128 * time.Millisecond}})
	check("128 ms", "2")
	tasks := []downloader.Task{
		{ID: "a", Path: "app.zip", State: downloader.StateDownloading, Resource: downloader.Resource{Size: 100}, Transferred: 42, BytesPerSecond: 1 << 20},
		{ID: "b", Path: "verify.zip", State: downloader.StateVerifying, Resource: downloader.Resource{Size: 100}, VerifiedBytes: 17},
		{ID: "c", Path: "unknown.zip", State: downloader.StateDownloading, Resource: downloader.Resource{Size: -1}},
		{ID: "d", Path: "fourth.zip", State: downloader.StateDownloading, BytesPerSecond: 2 << 20},
		{ID: "e", State: downloader.StateQueued}, {ID: "f", State: downloader.StatePaused}, {ID: "g", State: downloader.StateFailed},
	}
	v.tasks.Set(tasks)
	check("app.zip", "42%", v.tr(downloader.StateVerifying)()+doubleSpace+"17%", "unknown.zip", v.tr(downloader.StateDownloading)(), size(3<<20)+perSecondSuffix,
		v.tr(keyActive)()+doubleSpace+"4", v.tr(keyTaskPending)()+doubleSpace+"2", v.tr(keyFailed)()+doubleSpace+"1")
	if tt.HasText("fourth.zip") || tt.HasText(v.tr(keyTrayIdle)()) {
		t.Fatal(tt.Texts())
	}
	next := tasks[0]
	next.Transferred = 68
	v.tasks.Set([]downloader.Task{next})
	check("68%")
	v.tasks.Set(nil)
	v.language.Set(languageEnglish)
	check(v.tr(keyTrayIdle)(), v.tr(keyTrayMenu)())
	if tt.HasText("app.zip") {
		t.Fatal(tt.Texts())
	}
}
