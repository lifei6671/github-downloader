package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
)

func TestRateTickKeepsProgressIndependent(t *testing.T) {
	var rate transferRate
	task := downloader.Task{Generation: 1, Committed: 1 << 30}
	start := time.Now()
	check := func(elapsed time.Duration, delta int64, tick bool, want int64) {
		t.Helper()
		task.Transferred += delta
		if got := rate.update(task, start.Add(elapsed), tick); got != want {
			t.Fatalf(msgAtGotBSWant, elapsed, got, want)
		}
	}
	check(0, 0, false, 0)
	task.Transferred = task.Committed
	check(time.Second, 1000, true, 1000)
	check(1250*time.Millisecond, 2000, false, 1000)
	check(2*time.Second, 1000, true, 2000)
	check(3*time.Second, 0, true, 1000)
	check(4*time.Second, 0, true, 0)
	check(6*time.Second, 5000, true, 2500)
	task.Generation++
	check(7*time.Second, 100, true, 0)
}

func TestDiskCapacityAndFolderSelection(t *testing.T) {
	for n, want := range map[int64]string{1 << 30: test10GiB, 1 << 40: test10TiB, 16764 << 30: test164TiB, 16169 << 30: test158TiB} {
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
	if err := os.WriteFile(filepath.Join(blocked, downloadFolder), nil, 0600); err != nil {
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
	const folder = "Release Archives"
	path := filepath.Join(t.TempDir(), "Downloads", folder)
	v.volume.Set(diskSnapshot{path: path})
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText("Downloads") || !tt.HasExactText(folder) {
		t.Fatal(tt.Texts())
	}
	v.tasks.Set([]downloader.Task{{ID: "1", State: downloader.StateQueued, Path: filepath.Join(path, testAZip)}})
	tt.Resize(820, 820)
	tt.Frame()
	tt.Frame()
	if tt.HasExactText("Downloads") || !tt.HasExactText(folder) || v.directoryLabel() != path {
		t.Fatal(tt.Texts())
	}
	tt.Resize(1180, 840)
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText("Downloads") || !tt.HasExactText(folder) {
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
			tasks := []downloader.Task{{ID: "1", State: downloader.StateQueued, Path: testAZip}}
			v.tasks.Set(tasks)
			tt.Resize(1180, 840)
			tt.Frame()
			label := v.tr(key)()
			if err := tt.Focus(label); err != nil {
				t.Fatal(err)
			}
			// Hold the native operation pending without opening a system window.
			jobs := 0
			v.background = func(func()) { jobs++ }
			click(t, tt, label)
			check := func() {
				t.Helper()
				tt.Frame()
				if !tt.Focused(label) || !tt.HasExactText(v.tr(keyWaitingIo)()) {
					t.Fatal("directory button lost focus or progress", tt.Texts())
				}
				click(t, tt, label)
				if jobs != 1 {
					t.Fatal(msgDuplicateDispatch, jobs)
				}
			}
			check()
			tt.Resize(1180, 680)
			check()
			tt.Resize(1180, 840)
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
	calls := 0
	tt := ui.NewTester(func() {
		light, _ := themes()
		ui.Current().SetTheme(light)
		v := &desktopShell{language: ui.NewSignal(languageChinese)}
		v.quitDialog(&c, func() { calls++ })
	}, 820, 600)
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
	if calls != 0 || c.confirmed || c.prompt.Peek() {
		t.Fatal(msgDismissalMustNotQuit)
	}
	tt.Advance(time.Second)
	tt.Frame()
	open()
	click(t, tt, wantQuit)
	if calls != 1 || !c.confirmed || c.prompt.Peek() {
		t.Fatal(msgExpectedASingleConfirmedQuit)
	}
}

func TestSpeedAxisUsesLocalClock(t *testing.T) {
	tt, v := shellFixture(t)
	v.page.Set(pageDownloads)
	v.clock.Set(time.Date(2026, 12, 12, 0, 0, 15, 0, time.Local))
	tt.Frame()
	tt.Frame()
	for _, label := range []string{test235915, test235945, wantTaskNow} {
		if !tt.HasText(label) {
			t.Fatal(msgMissingChartLabel, label)
		}
	}
}
