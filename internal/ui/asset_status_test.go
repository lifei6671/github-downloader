package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestBatchAssetsAcrossFilters(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: 8, Provider: sourceOfficialAPI, Assets: []github.Asset{
		{ID: 1, Name: testLinuxX64Zip, Size: 3 << 20, URL: "https://github.com/o/r/releases/download/v2/linux-x64.zip"},
		{ID: 2, Name: testWinX64Zip, Size: 2 << 20, URL: "https://github.com/o/r/releases/download/v2/windows-x64.zip"},
	}}
	v.release.Set(r)
	var submitted []downloader.Selection
	v.downloadBatch = func(items []downloader.Selection) { submitted = items }
	tt.Frame()
	click(t, tt, v.tr(keyMultiSelect)())
	click(t, tt, v.tr(keyReleaseWindows)())
	click(t, tt, v.tr(keySelectVisible)())
	check := fmt.Sprintf(v.tr(keySelectAsset)(), testWinX64Zip)
	if !tt.Checked(check) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, check)
	if tt.Checked(check) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, check)
	click(t, tt, v.tr(keyReleaseLinux)())
	click(t, tt, v.tr(keySelectVisible)())
	if !tt.HasText(fmt.Sprintf(v.tr(keyHiddenPicked)(), 1)) {
		t.Fatal("missing hidden selection count", tt.Texts())
	}
	if !tt.HasText(fmt.Sprintf(v.tr(keySelectionSize)(), 2, size(5<<20))) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyDownloadSelected)())
	if len(submitted) != 2 || submitted[0].Resource.AssetID != 1 || submitted[1].Resource.AssetID != 2 || submitted[0].Resource.ReleaseID != 8 {
		t.Fatal(submitted)
	}
	click(t, tt, v.tr(keyClearVisible)())
	click(t, tt, v.tr(keyReleaseWindows)())
	if !tt.Checked(check) {
		t.Fatal(tt.Texts())
	}
	v.tasks.Set([]downloader.Task{{ID: testA, Resource: submitted[1].Resource, State: downloader.StateQueued}})
	tt.Frame()
	if !tt.HasText(v.tr(keyViewTask)()) || !tt.HasText(fmt.Sprintf(v.tr(keySelectionSize)(), 0, size(0))) {
		t.Fatal(tt.Texts())
	}
	r.ID++
	r.Tag = "v3"
	v.release.Set(r)
	tt.Frame()
	if tt.HasText(v.tr(keyDownloadSelected)()) || !tt.HasText(v.tr(keyMultiSelect)()) {
		t.Fatal(tt.Texts())
	}
}

func TestBatchSourceArchiveUnknownSize(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.release.Set(github.Release{Owner: testO, Repo: testR, Tag: testV2})
	tt.Frame()
	click(t, tt, v.tr(keyMultiSelect)())
	click(t, tt, v.tr(keySelectVisible)())
	if !tt.HasText(fmt.Sprintf(v.tr(keySelectionUnknown)(), 2, size(0))) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyCancel)())
	click(t, tt, v.tr(keyMultiSelect)())
	if !tt.HasText(fmt.Sprintf(v.tr(keySelectionSize)(), 0, size(0))) {
		t.Fatal(tt.Texts())
	}
}

func TestAssetHistoryAndRecoveryActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	dir := t.TempDir()
	path := filepath.Join(dir, testWinX64Zip)
	if err := os.WriteFile(path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: 8, Assets: []github.Asset{{ID: 2, Name: testWinX64Zip, Size: 2}}}
	card := library.Card{Entry: store.Entry{Repo: "o/r", History: []store.History{{TaskID: testA, ReleaseID: 8, AssetID: 2, Size: 2, Path: path}}}}
	v.release.Set(r)
	v.cards.Set([]library.Card{card})
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetDownloaded)()) || !tt.HasText(v.tr(keyOpenDir)()) {
		t.Fatal(tt.Texts())
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	v.page.Set(pageDownloads)
	tt.Frame()
	v.page.Set(pageRelease)
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetMissing)()) {
		t.Fatal(tt.Texts())
	}
	task := downloader.Task{ID: testB, State: downloader.StatePaused, Path: path, Resource: downloader.Resource{AssetID: 2, ReleaseID: 8, Size: 2}}
	v.tasks.Set([]downloader.Task{task})
	var resume, restart string
	v.resume = func(id string) { resume = id }
	v.restartDownload = func(id string) { restart = id }
	tt.Frame()
	click(t, tt, v.tr(keyResume)())
	if resume != testB || v.page.Peek() != pageDownloads {
		t.Fatal(resume)
	}
	task.State = downloader.StateResolving
	for step, key := range map[downloader.TransferStep]string{downloader.CheckingPrefix: keyCheckingPrefix, downloader.SwitchingRoute: keySwitchRoute, downloader.Reconnecting: keyReconnecting} {
		task.Step = step
		v.tasks.Set([]downloader.Task{task})
		tt.Frame()
		if !tt.HasText(v.tr(key)()) {
			t.Fatal(tt.Texts())
		}
	}
	task.State = downloader.StateFailed
	task.Error = network.ErrNoRange.Error()
	v.tasks.Set([]downloader.Task{task})
	tt.Frame()
	click(t, tt, v.tr(keyRestartDownload)())
	if restart != testB {
		t.Fatal(restart)
	}
}

func TestAssetReloadRechecksFilesWithoutPollingOnProgress(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	path := filepath.Join(t.TempDir(), testWinX64Zip)
	if err := os.WriteFile(path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	var checks int
	v.background = func(f func()) { checks++; f() }
	v.post = func(f func()) { f() }
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{
		{ID: 2, Name: testWinX64Zip, Size: 2},
		{ID: 3, Name: testLinuxX64Zip, Size: 100},
	}}
	done := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: path, Resource: downloader.Resource{AssetID: 2, Size: 2}}
	active := downloader.Task{ID: testB, State: downloader.StateDownloading, Resource: downloader.Resource{AssetID: 3, Size: 100}}
	v.release.Set(r)
	v.tasks.Set([]downloader.Task{done, active})
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	before := checks
	active.Transferred = 42
	v.tasks.Set([]downloader.Task{done, active})
	tt.Frame()
	if checks != before {
		t.Fatal(checks, before)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	v.release.Set(r)
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetMissing)()) || !tt.HasText(v.tr(keyDownload)()) {
		t.Fatal(tt.Texts())
	}
	if err := os.WriteFile(path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	v.release.Set(r)
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
}

func TestAssetRedownloadUsesValidCopy(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	dir := t.TempDir()
	a := github.Asset{Name: testWinX64Zip, Size: -1, URL: "https://github.com/o/r/releases/download/v2/windows-x64.zip"}
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{a}}
	old := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: filepath.Join(dir, "old.zip"),
		Resource: downloader.Resource{URL: a.URL, Size: 2}, CompletedAt: time.Unix(1, 0)}
	recent := old
	recent.ID, recent.Path, recent.CompletedAt = testB, filepath.Join(dir, "new.zip"), time.Unix(2, 0)
	if err := os.WriteFile(recent.Path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	v.release.Set(r)
	v.tasks.Set([]downloader.Task{old, recent})
	tt.Frame()
	if !tt.HasText(v.tr(keyOpenDir)()) || tt.HasText(v.tr(keyAssetMissing)()) {
		t.Fatal(tt.Texts())
	}
	if err := os.WriteFile(old.Path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tasks := range [][]downloader.Task{{old, recent}, {recent, old}} {
		got := releaseStatuses(r, r.Assets, tasks, nil)[a].best(nil)
		if got.path != recent.Path {
			t.Fatal(got)
		}
	}
	if err := os.WriteFile(recent.Path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	v.tasks.Set([]downloader.Task{recent, old})
	v.release.Set(r)
	tt.Frame()
	if !tt.HasText(v.tr(keyOpenDir)()) || tt.HasText(v.tr(keyAssetMissing)()) {
		t.Fatal(tt.Texts())
	}
}

func TestReleaseControlScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == "" {
		t.Skip(msgOptionalNativeScreenshots)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		tt.Resize(1152, 800)
		r := github.Release{Owner: "owner", Repo: "Pulse", Tag: "v1.0.62", Provider: sourceOfficialAPI}
		for i, name := range []string{"Pulse-NativePreview-1.0.62-windows-x64.zip", "Pulse-NativeSDK-1.0.62-windows-x64.zip"} {
			r.Assets = append(r.Assets, github.Asset{ID: int64(i + 1), Name: name, Size: int64(12900000 + i*4300000), Digest: "sha256:" + strings.Repeat(fmt.Sprint(i), 64)}, github.Asset{ID: int64(i + 3), Name: name + ".sha256", Size: 96})
		}
		v.release.Set(r)
		tt.Frame()
		click(t, tt, v.tr(keyReleaseWindows)())
		click(t, tt, v.tr(keyReleaseAmd64)())
		for _, scale := range []int{100, 125, 150} {
			tt.SetScale(float32(scale) / 100)
			tt.Frame()
			tt.Frame()
			savePreview(t, filepath.Join(dir, fmt.Sprintf("release-controls-%t-%d.png", dark, scale)), tt.Image())
		}
	}
}

func TestSelectionScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == "" {
		t.Skip(msgOptionalNativeScreenshots)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		populateSamples(v)
		tt.Frame()
		click(t, tt, v.tr(keyReleasePlatform)())
		click(t, tt, v.tr(keyReleaseArch)())
		tasks := append([]downloader.Task(nil), v.tasks.Peek()...)
		for i := range tasks {
			tasks[i].Resource.Owner = testJqlang
			tasks[i].Resource.Repo = testJq
		}
		tasks[0].Resource.AssetID = 1
		tasks[0].State = downloader.StateResolving
		tasks[0].Step = downloader.SwitchingRoute
		tasks[2].Resource.AssetID = 3
		tasks[3].Error = network.ErrNoRange.Error()
		tasks[4].Resource.AssetID = 4
		v.tasks.Set(tasks)
		tt.Frame()
		capture := func(name string) {
			tt.Frame()
			tt.Frame()
			savePreview(t, filepath.Join(dir, fmt.Sprintf("%s-%t.png", name, dark)), tt.Image())
		}
		capture("asset-status")
		click(t, tt, v.tr(keyMultiSelect)())
		click(t, tt, v.tr(keySelectVisible)())
		capture("batch")
		tt.Resize(820, 600)
		v.language.Set(languageEnglish)
		capture("batch-small")
		v.page.Set(pageDownloads)
		capture("reconnect-small")
		tt.Resize(1180, 840)
		v.language.Set(languageChinese)
		capture("reconnect")
		v.page.Set(pageLibrary)
		tt.Frame()
		click(t, tt, v.tr(keySeeVersions)())
		click(t, tt, v.tr(keyReleaseAssets)())
		click(t, tt, v.tr(keyMultiSelect)())
		click(t, tt, v.tr(keySelectVisible)())
		if !tt.Checked(fmt.Sprintf(v.tr(keySelectAsset)(), testWinX64Zip)) {
			t.Fatal(tt.Texts())
		}
		capture("library-batch")
	}
}
