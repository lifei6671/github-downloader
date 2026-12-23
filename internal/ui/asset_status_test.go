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
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{
		{ID: sampleID1, Name: testLinuxX64Zip, Size: sampleBytes3 << mibShift, URL: urlGithubComORReleasesDownload},
		{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2 << mibShift, URL: urlGithubComORReleasesDownloadAssetStatus},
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
	if !tt.HasText(fmt.Sprintf(v.tr(keyHiddenPicked)(), sampleCount1)) {
		t.Fatal(msgMissingHiddenSelectionCount, tt.Texts())
	}
	if !tt.HasText(fmt.Sprintf(v.tr(keySelectionSize)(), testDIP2, size(testDIP5<<mibShift))) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyDownloadSelected)())
	if len(submitted) != wantCount2 || submitted[firstIndex].Resource.AssetID != sampleID1 || submitted[secondIndex].Resource.AssetID != sampleID2 || submitted[firstIndex].Resource.ReleaseID != sampleID8 {
		t.Fatal(submitted)
	}
	click(t, tt, v.tr(keyClearVisible)())
	click(t, tt, v.tr(keyReleaseWindows)())
	if !tt.Checked(check) {
		t.Fatal(tt.Texts())
	}
	v.tasks.Set([]downloader.Task{{ID: testA, Resource: submitted[secondIndex].Resource, State: downloader.StateQueued}})
	tt.Frame()
	if !tt.HasText(v.tr(keyViewTask)()) || !tt.HasText(fmt.Sprintf(v.tr(keySelectionSize)(), sampleCount0, size(sampleCount0))) {
		t.Fatal(tt.Texts())
	}
	r.ID++
	r.Tag = sampleV3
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
	if !tt.HasText(fmt.Sprintf(v.tr(keySelectionUnknown)(), testDIP2, size(sampleCount0))) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyCancel)())
	click(t, tt, v.tr(keyMultiSelect)())
	if !tt.HasText(fmt.Sprintf(v.tr(keySelectionSize)(), sampleCount0, size(sampleCount0))) {
		t.Fatal(tt.Texts())
	}
}

func TestSearchAssetStatusRequiresIdentity(t *testing.T) {
	a := github.Asset{ID: sampleID2, URL: testWinX64Zip, Size: sampleBytes2}
	r := github.Release{RepositoryID: sampleID8, Owner: testO, Repo: testR, Assets: []github.Asset{a}}
	h := store.History{TaskID: testA, AssetID: a.ID, Size: a.Size}
	cards := []library.Card{{Entry: store.Entry{Repo: testOR, RepositoryID: sampleID1, History: []store.History{h}}}}
	tasks := []downloader.Task{
		{ID: testB, State: downloader.StateQueued, Resource: downloader.Resource{RepositoryID: sampleID1, AssetID: a.ID, URL: a.URL, Size: a.Size}},
		{ID: testC, State: downloader.StateQueued, Resource: downloader.Resource{URL: a.URL, Size: a.Size}},
	}
	if got := releaseStatuses(r, r.Assets, tasks, cards)[a]; len(got) != emptyCount {
		t.Fatal(got)
	}
	tasks[secondIndex].Resource.AssetID = a.ID
	if got := releaseStatuses(r, r.Assets, tasks, cards)[a]; len(got) != singleItem || got[firstIndex].id != testC {
		t.Fatal(got)
	}
}

func TestAssetStatusAfterMetadataEdit(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	a := github.Asset{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2, Digest: sampleSha256 + strings.Repeat(testA, testDIP64), UpdatedAt: sampleChanged}
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{a}}
	old := v.releaseResource(r, a)
	old.UpdatedAt = testB
	v.release.Set(r)
	v.tasks.Set([]downloader.Task{{ID: testA, Resource: old, State: downloader.StateQueued}})
	tt.Frame()
	if !tt.HasText(v.tr(keyViewTask)()) {
		t.Fatal(tt.Texts())
	}
	h := store.History{TaskID: testA, ReleaseID: r.ID, AssetID: a.ID, UpdatedAt: old.UpdatedAt, Size: a.Size, FinalSHA256: old.SHA256, DigestSource: old.DigestSource}
	cards := []library.Card{{Entry: store.Entry{Repo: testOR, History: []store.History{h}}}}
	if got := releaseStatuses(r, r.Assets, nil, cards)[a]; len(got) != singleItem || got[firstIndex].id != h.TaskID {
		t.Fatal(got)
	}
}

func TestAssetHistoryAndRecoveryActions(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	dir := t.TempDir()
	path := filepath.Join(dir, testWinX64Zip)
	if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Assets: []github.Asset{{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2}}}
	card := library.Card{Entry: store.Entry{Repo: testOR, History: []store.History{{TaskID: testA, ReleaseID: sampleID8, AssetID: sampleID2, Size: sampleBytes2, Path: path}}}}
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
	task := downloader.Task{ID: testB, State: downloader.StatePaused, Path: path, Resource: downloader.Resource{AssetID: sampleID2, ReleaseID: sampleID8, Size: sampleBytes2}}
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
	if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	var checks int
	v.background = func(f func()) { checks++; f() }
	v.post = func(f func()) { f() }
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{
		{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2},
		{ID: sampleID3, Name: testLinuxX64Zip, Size: sampleBytes100},
	}}
	done := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: path, Resource: downloader.Resource{AssetID: sampleID2, Size: sampleBytes2}}
	active := downloader.Task{ID: testB, State: downloader.StateDownloading, Resource: downloader.Resource{AssetID: sampleID3, Size: sampleBytes100}}
	v.release.Set(r)
	v.tasks.Set([]downloader.Task{done, active})
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	before := checks
	active.Transferred = testDIP42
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
	if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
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
	a := github.Asset{Name: testWinX64Zip, Size: unknownSize, URL: urlGithubComORReleasesDownloadAssetStatus}
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{a}}
	old := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: filepath.Join(dir, testOldZip),
		Resource: downloader.Resource{URL: a.URL, Size: sampleBytes2}, CompletedAt: time.Unix(timeField1, timeField0)}
	recent := old
	recent.ID, recent.Path, recent.CompletedAt = testB, filepath.Join(dir, testNewZip), time.Unix(timeField2, timeField0)
	if err := os.WriteFile(recent.Path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	v.release.Set(r)
	v.tasks.Set([]downloader.Task{old, recent})
	tt.Frame()
	if !tt.HasText(v.tr(keyOpenDir)()) || tt.HasText(v.tr(keyAssetMissing)()) {
		t.Fatal(tt.Texts())
	}
	if err := os.WriteFile(old.Path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	for _, tasks := range [][]downloader.Task{{old, recent}, {recent, old}} {
		got := releaseStatuses(r, r.Assets, tasks, nil)[a].best(nil)
		if got.path != recent.Path {
			t.Fatal(got)
		}
	}
	if err := os.WriteFile(recent.Path, []byte(sampleChanged), privateFileMode); err != nil {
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
	if dir == emptyString {
		t.Skip(msgOptionalNativeScreenshots)
	}
	for _, dark := range []bool{false, true} {
		tt, v := shellWithTheme(t, dark)
		tt.SetReduceMotion(true)
		tt.Resize(testDIP1152, testDIP800)
		r := github.Release{Owner: sampleOwner, Repo: samplePulse, Tag: sampleV1062, Provider: sourceOfficialAPI}
		for i, name := range []string{filePulseNativePreview1062WindowsX64, filePulseNativeSDK1062WindowsX64} {
			r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: name, Size: int64(testDIP12900000 + i*testDIP4300000), Digest: sampleSha256 + strings.Repeat(fmt.Sprint(i), testDIP64)}, github.Asset{ID: int64(i + testDIP3), Name: name + extSha256, Size: sampleBytes96})
		}
		v.release.Set(r)
		tt.Frame()
		click(t, tt, v.tr(keyReleaseWindows)())
		click(t, tt, v.tr(keyReleaseAmd64)())
		for _, scale := range []int{testDIP100, testDIP125, testDIP150} {
			tt.SetScale(float32(scale) / testDIP100)
			tt.Frame()
			tt.Frame()
			savePreview(t, filepath.Join(dir, fmt.Sprintf(fileReleaseControlsTDPng, dark, scale)), tt.Image())
		}
	}
}

func TestSelectionScreens(t *testing.T) {
	dir := os.Getenv(testStitchPreview)
	if dir == emptyString {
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
		tasks[firstIndex].Resource.AssetID = sampleID1
		tasks[firstIndex].State = downloader.StateResolving
		tasks[firstIndex].Step = downloader.SwitchingRoute
		tasks[thirdIndex].Resource.AssetID = sampleID3
		tasks[fourthIndex].Error = network.ErrNoRange.Error()
		tasks[fifthIndex].Resource.AssetID = sampleID4
		v.tasks.Set(tasks)
		tt.Frame()
		capture := func(name string) {
			tt.Frame()
			tt.Frame()
			savePreview(t, filepath.Join(dir, fmt.Sprintf(fileSTPng, name, dark)), tt.Image())
		}
		capture(sampleAssetStatus)
		click(t, tt, v.tr(keyMultiSelect)())
		click(t, tt, v.tr(keySelectVisible)())
		capture(sampleBatch)
		tt.Resize(testDIP820, testDIP600)
		v.language.Set(languageEnglish)
		capture(sampleBatchSmall)
		v.page.Set(pageDownloads)
		capture(sampleReconnectSmall)
		tt.Resize(testDIP1180, testDIP840)
		v.language.Set(languageChinese)
		capture(sampleReconnect)
		v.page.Set(pageLibrary)
		tt.Frame()
		click(t, tt, v.tr(keySeeVersions)())
		click(t, tt, v.tr(keyReleaseAssets)())
		click(t, tt, v.tr(keyMultiSelect)())
		click(t, tt, v.tr(keySelectVisible)())
		if !tt.Checked(fmt.Sprintf(v.tr(keySelectAsset)(), testWinX64Zip)) {
			t.Fatal(tt.Texts())
		}
		capture(sampleLibraryBatch)
	}
}

const (
	filePulseNativePreview1062WindowsX64      = "Pulse-NativePreview-1.0.62-windows-x64.zip"
	filePulseNativeSDK1062WindowsX64          = "Pulse-NativeSDK-1.0.62-windows-x64.zip"
	fileReleaseControlsTDPng                  = "release-controls-%t-%d.png"
	fileSTPng                                 = "%s-%t.png"
	msgMissingHiddenSelectionCount            = "missing hidden selection count"
	sampleAssetStatus                         = "asset-status"
	sampleBatch                               = "batch"
	sampleBatchSmall                          = "batch-small"
	sampleChanged                             = "changed"
	sampleLibraryBatch                        = "library-batch"
	sampleOk                                  = "ok"
	sampleOwner                               = "owner"
	samplePulse                               = "Pulse"
	sampleReconnect                           = "reconnect"
	sampleReconnectSmall                      = "reconnect-small"
	sampleV3                                  = "v3"
	sampleV1062                               = "v1.0.62"
	timeField1                                = 1
	timeField2                                = 2
	urlGithubComORReleasesDownload            = "https://github.com/o/r/releases/download/v2/linux-x64.zip"
	urlGithubComORReleasesDownloadAssetStatus = "https://github.com/o/r/releases/download/v2/windows-x64.zip"
)
