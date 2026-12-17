package ui

import (
	"net/http"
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
	icon := mygo.Rectangle{X: -testDIP100, Y: testDIP20, Width: testDIP28, Height: testDIP30}
	inside := mygo.Point{X: -testDIP82, Y: testDIP37}
	outside := mygo.Point{X: -testDIP72, Y: testDIP37}
	start := time.Now()
	hover := func(ms int, pt mygo.Point) bool {
		return p.hover(start.Add(time.Duration(ms)*time.Millisecond), pt, icon)
	}
	if hover(sampleCount0, inside) || hover(testDIP180, outside) || hover(testDIP260, inside) || hover(testDIP550, inside) || !hover(testDIP560, inside) {
		t.Fatal(msgHoverMustBeContinuousFor300Ms)
	}
	p.dismiss()
	if hover(testDIP600, inside) || hover(testDIP1000, inside) || hover(testDIP1100, outside) || hover(testDIP1200, inside) || !hover(testDIP1500, inside) {
		t.Fatal(msgClickMustSuppressReOpeningUntilThe)
	}
	if p.hover(start.Add(testSeconds2*time.Second), inside, mygo.Rectangle{}) {
		t.Fatal(msgMissingTrayBoundsShouldHideThePanel)
	}
}

func TestTrayPanelLiveSnapshots(t *testing.T) {
	_, v := shellFixture(t)
	tt := ui.NewTester(v.trayPanel, trayPreviewWidth, testDIP320)
	defer tt.Close()
	tt.SetReduceMotion(true)
	check := func(want ...string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for _, s := range want {
			if !tt.HasText(s) {
				t.Fatalf(msgMissingQInTrayV, s, tt.Texts())
			}
		}
	}
	check(v.tr(keyTrayIdle)(), v.tr(keyConnectionUnchecked)())
	v.cards.Set([]library.Card{{State: keyUpdateAvailable}, {State: keyUpdateAvailable}, {}})
	v.observations.Set([]network.Observation{{At: v.clock.Peek(), Route: sourceSystemDNS, Status: http.StatusOK, Duration: testMilliseconds128 * time.Millisecond}})
	check(sample128Ms, test2)
	tasks := []downloader.Task{
		{ID: testA, Path: testAppZip, State: downloader.StateDownloading, Resource: downloader.Resource{Size: sampleBytes100}, Transferred: testDIP42, BytesPerSecond: bitUnit << mibShift},
		{ID: testB, Path: fileVerifyZip, State: downloader.StateVerifying, Resource: downloader.Resource{Size: sampleBytes100}, VerifiedBytes: sampleBytes17},
		{ID: testC, Path: testUnknownZip, State: downloader.StateDownloading, Resource: downloader.Resource{Size: -unitStep}},
		{ID: testD, Path: fileFourthZip, State: downloader.StateDownloading, BytesPerSecond: sampleSize2 << mibShift},
		{ID: testE, State: downloader.StateQueued}, {ID: sampleF, State: downloader.StatePaused}, {ID: sampleG, State: downloader.StateFailed},
	}
	v.tasks.Set(tasks)
	check(testAppZip, format42, v.tr(downloader.StateVerifying)()+doubleSpace+format17, testUnknownZip, v.tr(downloader.StateDownloading)(), size(testDIP3<<mibShift)+perSecondSuffix,
		v.tr(keyActive)()+doubleSpace+test4, v.tr(keyTaskPending)()+doubleSpace+test2, v.tr(keyFailed)()+doubleSpace+oneText)
	if tt.HasText(fileFourthZip) || tt.HasText(v.tr(keyTrayIdle)()) {
		t.Fatal(tt.Texts())
	}
	next := tasks[firstIndex]
	next.Transferred = testDIP68
	v.tasks.Set([]downloader.Task{next})
	check(format68)
	v.tasks.Set(nil)
	v.language.Set(languageEnglish)
	check(v.tr(keyTrayIdle)(), v.tr(keyTrayMenu)())
	if tt.HasText(testAppZip) {
		t.Fatal(tt.Texts())
	}
}

const (
	fileFourthZip                          = "fourth.zip"
	format17                               = "17%"
	format42                               = "42%"
	format68                               = "68%"
	msgClickMustSuppressReOpeningUntilThe  = "click must suppress re-opening until the cursor leaves"
	msgHoverMustBeContinuousFor300Ms       = "hover must be continuous for 300ms"
	msgMissingQInTrayV                     = "missing %q in tray %v"
	msgMissingTrayBoundsShouldHideThePanel = "missing tray bounds should hide the panel"
	sample128Ms                            = "128 ms"
	sampleF                                = "f"
	sampleG                                = "g"
)
