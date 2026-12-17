package ui

import (
	"fmt"
	"net/http"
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
	shown, quit := sampleCount0, false
	tt := ui.NewTester(func() {
		v.trayControls(func() { shown++ }, func() { quit = true })
	}, trayControlsWidth, testDIP520)
	defer tt.Close()
	tt.SetReduceMotion(true)
	check := func(want ...string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		for _, text := range want {
			if !tt.HasText(text) {
				t.Fatalf(msgMissingQInV, text, tt.Texts())
			}
		}
	}
	check(v.tr(keyTrayIdle)(), v.tr(keyConnectionUnchecked)())
	tasks := []downloader.Task{
		{ID: samplePaused, State: downloader.StatePaused, Path: testPausedZip},
		{ID: sampleOne, State: downloader.StateDownloading, Path: testAppZip, Resource: downloader.Resource{Size: sampleBytes100}, Transferred: testDIP31, BytesPerSecond: bitUnit << mibShift},
		{ID: sampleVerify, State: downloader.StateVerifying, Path: fileVerifyZip, Resource: downloader.Resource{Size: sampleBytes100}, VerifiedBytes: sampleBytes17},
		{ID: sampleQueued, State: downloader.StateQueued, Path: fileQueuedZip},
		{ID: sampleDone, State: downloader.StateCompleted, Path: fileDoneZip},
	}
	v.tasks.Set(tasks)
	v.observations.Set([]network.Observation{{At: v.clock.Peek(), Route: sourceSystemDNS, Status: http.StatusOK, Duration: testMilliseconds125 * time.Millisecond}})
	v.clock.Set(v.clock.Peek().Add(time.Second))
	main.Frame()
	check(test4, testAppZip, format31, fileVerifyZip, testPausedZip, sample125Ms, size(bitUnit<<mibShift)+perSecondSuffix)
	if tt.HasText(fileDoneZip) || tt.HasText(fileQueuedZip) || tt.HasText(v.tr(keyTrayIdle)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyPause)())
	click(t, tt, v.tr(keyResume)())
	click(t, tt, v.tr(keyPauseAll)())
	if !slices.Equal(pauses, []string{sampleOne, sampleOne, sampleQueued}) || !slices.Equal(resumes, []string{samplePaused}) {
		t.Fatalf(msgPauseVResumeV, pauses, resumes)
	}
	next := slices.Clone(tasks[:sampleCount3])
	next[secondIndex].State = downloader.StatePaused
	v.tasks.Set(next)
	v.language.Set(languageEnglish)
	check(v.tr(keyTaskRate)(), v.tr(downloader.StatePaused)()+doubleSpace+format31)
	click(t, tt, v.tr(keyResumeAll)())
	if !slices.Equal(resumes, []string{samplePaused, samplePaused, sampleOne}) || shown != wantCount0 {
		t.Fatalf(msgResumeVShowD, resumes, shown)
	}
	v.tasks.Set(nil)
	check(v.tr(keyTrayIdle)())
	click(t, tt, v.tr(keyViewAll)())
	if v.page.Peek() != pageDownloads || shown != wantCount1 {
		t.Fatal(msgViewAllDidNotOpenDownloads)
	}
	click(t, tt, v.tr(pageSettings)())
	if v.page.Peek() != pageSettings || v.settingsTab.Peek() != keyAppearance || shown != wantCount2 {
		t.Fatal(msgSettingsDidNotOpen)
	}
	click(t, tt, v.tr(keyShowWindow)())
	click(t, tt, v.tr(keyQuit)())
	if !quit || shown != wantCount3 {
		t.Fatal(msgMissingTrayWindowAction)
	}
	v.alert(sampleTrayOperationFailed)
	check(sampleTrayOperationFailed)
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
		tasks[firstIndex].Path = fileGitHubDownloaderLongFilenameWindowsAmd64Setup
		tt := ui.NewTester(func() { v.trayControls(func() {}, func() {}) }, trayControlsWidth, testDIP520)
		tt.SetReduceMotion(true)
		for _, lang := range []string{languageChinese, languageEnglish} {
			v.language.Set(lang)
			for _, idle := range []bool{false, true} {
				if idle {
					v.tasks.Set(nil)
				} else {
					v.tasks.Set(tasks)
				}
				tt.Resize(trayControlsWidth, testDIP520)
				tt.Frame()
				tt.Frame()
				button, ok := tt.Find(v.tr(keyShowWindow)())
				if !ok {
					t.Fatal(tt.Texts())
				}
				tt.Resize(trayControlsWidth, button.Y+button.H+testDIP16)
				for _, scale := range []int{testDIP100, testDIP125, testDIP150, testDIP200} {
					tt.SetScale(float32(scale) / testDIP100)
					tt.Frame()
					name := fmt.Sprintf(filePanelSDarkTIdleTD, lang, dark, idle, scale)
					savePreview(t, filepath.Join(dir, name), tt.Image())
				}
			}
		}
		tt.Close()
	}
}

const (
	fileDoneZip                                       = "done.zip"
	fileGitHubDownloaderLongFilenameWindowsAmd64Setup = "GitHub-Downloader-long-filename-windows-amd64-setup.exe"
	filePanelSDarkTIdleTD                             = "panel-%s-dark%t-idle%t-%d.png"
	fileQueuedZip                                     = "queued.zip"
	format31                                          = "31%"
	msgMissingQInV                                    = "missing %q in %v"
	msgMissingTrayWindowAction                        = "missing tray window action"
	msgPauseVResumeV                                  = "pause %v resume %v"
	msgResumeVShowD                                   = "resume %v, show %d"
	msgSettingsDidNotOpen                             = "settings did not open"
	msgViewAllDidNotOpenDownloads                     = "view all did not open downloads"
	sample125Ms                                       = "125 ms"
	sampleDone                                        = "done"
	sampleOne                                         = "one"
	samplePaused                                      = "paused"
	sampleQueued                                      = "queued"
	sampleTrayOperationFailed                         = "tray operation failed"
	sampleVerify                                      = "verify"
)
