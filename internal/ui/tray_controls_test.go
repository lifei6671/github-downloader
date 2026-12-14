package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestTrayControls(t *testing.T) {
	main, v := shellFixture(t)
	var pauses, resumes []string
	v.pause = func(id string) { pauses = append(pauses, id) }
	v.resume = func(id string) { resumes = append(resumes, id) }
	shown, quit := 0, false
	tt := ui.NewTester(func() {
		v.trayControls(func() { shown++ }, func() { quit = true })
	}, trayControlsWidth, 520)
	defer tt.Close()
	tt.SetReduceMotion(true)
	check := func(want ...string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for _, text := range want {
			if !tt.HasText(text) {
				t.Fatalf("missing %q in %v", text, tt.Texts())
			}
		}
	}
	check(v.tr(keyTrayIdle)(), v.tr(keyConnectionUnchecked)())
	tasks := []downloader.Task{
		{ID: "paused", State: downloader.StatePaused, Path: "paused.zip"},
		{ID: "one", State: downloader.StateDownloading, Path: "app.zip", Resource: downloader.Resource{Size: 100}, Transferred: 31, BytesPerSecond: 1 << 20},
		{ID: "verify", State: downloader.StateVerifying, Path: "verify.zip", Resource: downloader.Resource{Size: 100}, VerifiedBytes: 17},
		{ID: "queued", State: downloader.StateQueued, Path: "queued.zip"},
		{ID: "done", State: downloader.StateCompleted, Path: "done.zip"},
	}
	v.tasks.Set(tasks)
	v.observations.Set([]network.Observation{{At: v.clock.Peek(), Route: sourceSystemDNS, Status: 200, Duration: 125 * time.Millisecond}})
	v.clock.Set(v.clock.Peek().Add(time.Second))
	main.Frame()
	check("4", "app.zip", "31%", "verify.zip", "paused.zip", "125 ms", size(1<<20)+perSecondSuffix)
	if tt.HasText("done.zip") || tt.HasText("queued.zip") || tt.HasText(v.tr(keyTrayIdle)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyPause)())
	click(t, tt, v.tr(keyResume)())
	click(t, tt, v.tr(keyPauseAll)())
	if !slices.Equal(pauses, []string{"one", "one", "queued"}) || !slices.Equal(resumes, []string{"paused"}) {
		t.Fatalf("pause %v resume %v", pauses, resumes)
	}
	next := slices.Clone(tasks[:3])
	next[1].State = downloader.StatePaused
	v.tasks.Set(next)
	v.language.Set(languageEnglish)
	check(v.tr(keyTaskRate)(), v.tr(downloader.StatePaused)()+doubleSpace+"31%")
	click(t, tt, v.tr(keyResumeAll)())
	if !slices.Equal(resumes, []string{"paused", "paused", "one"}) || shown != 0 {
		t.Fatalf("resume %v, show %d", resumes, shown)
	}
	v.tasks.Set(nil)
	check(v.tr(keyTrayIdle)())
	click(t, tt, v.tr(keyViewAll)())
	if v.page.Peek() != pageDownloads || shown != 1 {
		t.Fatal("view all did not open downloads")
	}
	click(t, tt, v.tr(pageSettings)())
	if v.page.Peek() != pageSettings || v.settingsTab.Peek() != keyAppearance || shown != 2 {
		t.Fatal("settings did not open")
	}
	click(t, tt, v.tr(keyShowWindow)())
	click(t, tt, v.tr(keyQuit)())
	if !quit || shown != 3 {
		t.Fatal("missing tray window action")
	}
	v.alert("tray operation failed")
	check("tray operation failed")
}

func TestTrayControlScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == emptyString {
		t.Skip(msgOptionalNativeScreenshots)
	}
	for _, dark := range []bool{false, true} {
		_, v := shellWithTheme(t, dark)
		populateSamples(v)
		tasks := slices.Clone(v.tasks.Peek())
		tasks[0].Path = "GitHub-Downloader-long-filename-windows-amd64-setup.exe"
		tt := ui.NewTester(func() { v.trayControls(func() {}, func() {}) }, trayControlsWidth, 520)
		tt.SetReduceMotion(true)
		for _, lang := range []string{languageChinese, languageEnglish} {
			v.language.Set(lang)
			for _, idle := range []bool{false, true} {
				if idle {
					v.tasks.Set(nil)
				} else {
					v.tasks.Set(tasks)
				}
				tt.Resize(trayControlsWidth, 520)
				tt.Frame()
				tt.Frame()
				button, ok := tt.Find(v.tr(keyShowWindow)())
				if !ok {
					t.Fatal(tt.Texts())
				}
				tt.Resize(trayControlsWidth, button.Y+button.H+16)
				for _, scale := range []int{100, 125, 150, 200} {
					tt.SetScale(float32(scale) / 100)
					tt.Frame()
					name := fmt.Sprintf("panel-%s-dark%t-idle%t-%d.png", lang, dark, idle, scale)
					savePreview(t, filepath.Join(dir, name), tt.Image())
				}
			}
		}
		tt.Close()
	}
}
