package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
)

const fixtureArchiveFolder = "Release Archives"

func TestRateTickKeepsProgressIndependent(t *testing.T) {
	var rate transferRate
	task := downloader.Task{Generation: sampleRevision1, Committed: bitUnit << gibShift}
	start := time.Now()
	check := func(elapsed time.Duration, delta int64, tick bool, want int64) {
		t.Helper()
		task.Transferred += delta
		if got := rate.update(task, start.Add(elapsed), tick); got != want {
			t.Fatalf(msgAtGotBSWant, elapsed, got, want)
		}
	}
	check(sampleCount0, sampleCount0, false, sampleCount0)
	task.Transferred = task.Committed
	check(time.Second, testDIP1000, true, testDIP1000)
	check(testMilliseconds1250*time.Millisecond, testDIP2000, false, testDIP1000)
	check(testSeconds2*time.Second, testDIP1000, true, testDIP2000)
	check(testSeconds3*time.Second, sampleCount0, true, testDIP1000)
	check(testSeconds4*time.Second, sampleCount0, true, sampleCount0)
	check(testSeconds6*time.Second, testDIP5000, true, testDIP2500)
	task.Generation++
	check(testSeconds7*time.Second, testDIP100, true, sampleCount0)
}

func TestDiskCapacityAndFolderSelection(t *testing.T) {
	for n, want := range map[int64]string{bitUnit << gibShift: test10GiB, bitUnit << wantCount40: test10TiB, testDIP16764 << gibShift: test164TiB, testDIP16169 << gibShift: test158TiB} {
		if got := size(n); got != want {
			t.Fatalf(msgWant, n, got, want)
		}
	}
	base := t.TempDir()
	want := filepath.Join(base, downloadFolder)
	for _, input := range []string{base, want, base} {
		dir, err := prepareDownloadDirectory(input)
		if err != nil || dir != want {
			t.Fatal(dir, err)
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatal(info, err)
		}
	}
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, downloadFolder), nil, privateFileMode); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareDownloadDirectory(blocked); err == nil {
		t.Fatal(msgAcceptedAFileAsADirectory)
	}
}

func TestStorageDirectoryKeepsDestinationOnResize(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.page.Set(pageDownloads)
	path := filepath.Join(t.TempDir(), sampleDownloads, fixtureArchiveFolder)
	v.volume.Set(diskSnapshot{path: path})
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText(sampleDownloads) || !tt.HasExactText(fixtureArchiveFolder) {
		t.Fatal(tt.Texts())
	}
	v.tasks.Set([]downloader.Task{{ID: oneText, State: downloader.StateQueued, Path: filepath.Join(path, testAZip)}})
	tt.Resize(testDIP820, testDIP820)
	tt.Frame()
	tt.Frame()
	if tt.HasExactText(sampleDownloads) || !tt.HasExactText(fixtureArchiveFolder) || v.directoryLabel() != path {
		t.Fatal(tt.Texts())
	}
	tt.Resize(testDIP1180, testDIP840)
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText(sampleDownloads) || !tt.HasExactText(fixtureArchiveFolder) {
		t.Fatal(tt.Texts())
	}
}

func TestDirectoryActionsSurviveDashboardChanges(t *testing.T) {
	for _, key := range []string{keyOpenDir, keyTaskChangeDir} {
		t.Run(key, func(t *testing.T) {
			tt, v := shellFixture(t)
			tt.SetReduceMotion(true)
			v.page.Set(pageDownloads)
			v.volume.Set(diskSnapshot{path: t.TempDir()})
			tasks := []downloader.Task{{ID: oneText, State: downloader.StateQueued, Path: testAZip}}
			v.tasks.Set(tasks)
			tt.Resize(testDIP1180, testDIP840)
			tt.Frame()
			label := v.tr(key)()
			if err := tt.Focus(label); err != nil {
				t.Fatal(err)
			}
			// Hold the native operation pending without opening a system window.
			jobs := sampleCount0
			v.background = func(func()) { jobs++ }
			click(t, tt, label)
			check := func() {
				t.Helper()
				tt.Frame()
				if !tt.Focused(label) || !tt.HasExactText(v.tr(keyWaitingIo)()) {
					t.Fatal(msgDirectoryButtonLostFocusOrProgress, tt.Texts())
				}
				click(t, tt, label)
				if jobs != wantCount1 {
					t.Fatal(msgDuplicateDispatch, jobs)
				}
			}
			check()
			tt.Resize(testDIP1180, testDIP680)
			check()
			tt.Resize(testDIP1180, testDIP840)
			check()
			v.tasks.Set(nil)
			check()
			v.tasks.Set(tasks)
			check()
		})
	}
}

func TestQuitDownloadConfirmation(t *testing.T) {
	var c windowControls
	calls := sampleCount0
	tt := ui.NewTester(func() {
		light, _ := themes()
		ui.Current().SetTheme(light)
		v := &desktopShell{language: ui.NewSignal(languageChinese)}
		v.quitDialog(&c, func() { calls++ })
	}, testDIP820, testDIP600)
	defer tt.Close()
	tt.Frame()
	open := func() {
		c.prompt.Set(true)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	open()
	click(t, tt, wantQuitKeep)
	if calls != wantCount0 || c.confirmed || c.prompt.Peek() {
		t.Fatal(msgDismissalMustNotQuit)
	}
	tt.Advance(time.Second)
	tt.Frame()
	open()
	click(t, tt, wantQuit)
	if calls != wantCount1 || !c.confirmed || c.prompt.Peek() {
		t.Fatal(msgExpectedASingleConfirmedQuit)
	}
}

func TestSpeedAxisUsesLocalClock(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageDownloads)
	v.clock.Set(time.Date(timeField2026, timeField12, timeField12, timeField0, timeField0, timeField15, timeField0, time.Local))
	tt.Frame()
	tt.Frame()
	for _, label := range []string{test235915, test235945, wantTaskNow} {
		if !tt.HasText(label) {
			t.Fatal(msgMissingChartLabel, label)
		}
	}
}

const (
	msgDirectoryButtonLostFocusOrProgress = "directory button lost focus or progress"
	sampleDownloads                       = "Downloads"
	sampleRevision1                       = 1
)
