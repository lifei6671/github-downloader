package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	mobileNetAPK   = "net-sample.apk"
	mobileNetIPA   = "net-sample.ipa"
	mobilePreview  = "mobile-release-"
	androidPreview = "android-abi-"
	androidV7File  = "net-armeabi-v7a.apk"
	androidV8File  = "net-arm64-v8a.apk"
	androidX86File = "net-x86.apk"
	androidX64File = "net-x86_64.apk"
	singleMacRepo  = "0xCUB3/wBlock"
	singleMacName  = "wBlock"
	singleMacOwner = "0xCUB3"
	singleMacTag   = "4.0.2"
	singleMacFile  = "wBlock-4.0.2.dmg"
)

func TestSingleCachedMacRelease(t *testing.T) {
	tt, v := categoryFixture(t, false)
	tt.SetReduceMotion(true)
	cards := sampleCards(cardCount1)
	c := &cards[firstIndex]
	c.Repo = singleMacRepo
	c.Checked = v.clock.Peek().Add(-github.ReleaseCacheTTL)
	c.Latest = github.Release{
		Owner: singleMacOwner, Repo: singleMacName, Tag: singleMacTag, ID: sampleID8,
		Provider: sourceOfficialAPI, Cached: true, FetchedAt: c.Checked,
		Assets: []github.Asset{{ID: sampleID1, Name: singleMacFile, Size: sampleBytes20 << mibShift}},
	}
	v.cards.Set(cards)
	v.inspecting.Set(appInspection{id: c.ID, tab: keyReleaseAssets})
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasExactText(singleMacFile) || !tt.HasExactText(v.releaseSource(c.Latest)) ||
		!tt.HasExactText(v.tr(keyReleaseSources)()) || !tt.HasExactText(v.tr(keyDownload)()) ||
		tt.HasText(v.tr(keyTaskVersion)()+doubleSpace+singleMacTag) || tt.HasText(v.tr(keyMultiSelect)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, singleMacName)
}

func TestAndroidArchitectureTabs(t *testing.T) {
	variants := []struct{ name, key, generic string }{
		{androidV7File, keyAndroidArmv7, keyReleaseArmv7},
		{androidV8File, keyAndroidArm64, keyReleaseArm64},
		{androidX86File, keyReleaseX86, keyReleaseX86},
		{androidX64File, keyAndroidX64, keyReleaseAmd64},
	}
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI}
	for i, file := range variants {
		r.Assets = append(r.Assets, github.Asset{ID: int64(i + singleItem), Name: file.name, Size: sampleBytes3 << mibShift})
	}
	r.Assets = append(r.Assets, github.Asset{ID: sampleID5, Name: testWinX64Zip})
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellFixture(t)
		v.language.Set(lang)
		tt.SetReduceMotion(true)
		tt.Resize(testDIP820, testDIP600)
		v.showTestRelease(r)
		tt.Frame()
		click(t, tt, v.tr(keyReleaseAndroid)())
		if !tt.Checked(v.tr(keyReleaseArch)()) || tt.HasExactText(testWinX64Zip) {
			t.Fatal(lang, tt.Texts())
		}
		menuPreview(t, tt, androidPreview+lang)
		for _, variant := range variants {
			click(t, tt, v.tr(variant.key)())
			for _, file := range variants {
				if tt.HasExactText(file.name) != (variant == file) {
					t.Fatal(lang, variant, tt.Texts())
				}
			}
			click(t, tt, v.tr(keyReleasePlatform)())
			if !tt.Checked(v.tr(variant.generic)()) || !tt.HasExactText(variant.name) {
				t.Fatal(lang, variant, tt.Texts())
			}
			click(t, tt, v.tr(keyReleaseAndroid)())
		}
	}
}

func TestMobilePlatformTabs(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := shellFixture(t)
		v.language.Set(lang)
		tt.SetReduceMotion(true)
		tt.Resize(testDIP820, testDIP600)
		v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI,
			Assets: []github.Asset{
				{ID: sampleID1, Name: mobileNetAPK, Size: sampleBytes3 << mibShift},
				{ID: sampleID2, Name: mobileNetIPA, Size: sampleBytes2 << mibShift},
				{ID: sampleID3, Name: testWinX64Zip},
			}})
		tt.Frame()
		click(t, tt, v.tr(keyReleaseAndroid)())
		if !tt.HasExactText(mobileNetAPK) || tt.HasExactText(mobileNetIPA) || tt.HasExactText(testWinX64Zip) || tt.HasExactText(v.tr(keyReleaseExtras)()) {
			t.Fatal(lang, tt.Texts())
		}
		menuPreview(t, tt, mobilePreview+lang)
		click(t, tt, v.tr(keyReleaseIOS)())
		if !tt.HasExactText(mobileNetIPA) || tt.HasExactText(mobileNetAPK) {
			t.Fatal(lang, tt.Texts())
		}
		if tt.HasExactText(v.tr(keyReleaseOther)()) || tt.HasExactText(v.tr(keyReleaseArch)()) {
			t.Fatal(lang, tt.Texts())
		}
	}
}

func TestSingleUniversalReleaseKeepsAuxiliaryFiles(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI,
		Assets: []github.Asset{{ID: sampleID1, Name: boltUniversal}, {ID: sampleID2, Name: testSha256SumsTxt}}}
	v.showTestRelease(r)
	tt.Frame()
	if !tt.HasExactText(boltUniversal) || tt.HasExactText(v.tr(keyReleaseArch)()) ||
		!tt.HasExactText(v.tr(keyReleaseChecks)()) || !tt.HasExactText(v.tr(keyReleaseSources)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseChecks)())
	click(t, tt, v.tr(keyReleaseSources)())
	if !tt.HasExactText(testSha256SumsTxt) || !tt.HasExactText(fmt.Sprintf(v.tr(keyReleaseSourceFile)(), zipFormat)) {
		t.Fatal(tt.Texts())
	}
}

func TestReleaseAvailableTabs(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{
		{ID: sampleID1, Name: testWinX64Zip}, {ID: sampleID2, Name: testWinX64Zip + extSha256},
	}}
	v.showTestRelease(r)
	tt.Frame()
	for _, key := range []string{keyReleasePlatform, keyReleaseArch, keyMultiSelect, keyFindAsset, keyReleaseOther} {
		if tt.HasExactText(v.tr(key)()) {
			t.Fatal(key, tt.Texts())
		}
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if tt.HasText(v.tr(keyCloseSearch)()) || !tt.HasExactText(v.tr(keyReleaseSources)()) || !tt.HasExactText(testWinX64Zip) {
		t.Fatal(tt.Texts())
	}
	tt.Advance(testMilliseconds250 * time.Millisecond)
	menuPreview(t, tt, keyReleaseWindows)
	r.Assets = append(r.Assets, github.Asset{ID: sampleID4, Name: testWinArm64Zip})
	v.showTestRelease(r)
	tt.Frame()
	if tt.HasExactText(v.tr(keyReleasePlatform)()) || !tt.HasExactText(v.tr(keyReleaseArch)()) || !tt.HasExactText(v.tr(keyMultiSelect)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseArm64)())
	if !tt.HasExactText(testWinArm64Zip) || tt.HasExactText(testWinX64Zip) {
		t.Fatal(tt.Texts())
	}
	r.Assets = append(r.Assets, github.Asset{ID: sampleID3, Name: testLinuxArm64})
	v.showTestRelease(r)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseWindows)())
	click(t, tt, v.tr(keyReleaseAmd64)())
	click(t, tt, v.tr(keyReleaseLinux)())
	if tt.HasExactText(v.tr(keyReleaseArch)()) || !tt.HasExactText(testLinuxArm64) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMultiSelect)())
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type(sampleNothingHere)
	r.Assets = r.Assets[:secondIndex]
	v.showTestRelease(r)
	tt.Frame()
	if tt.HasExactText(v.tr(keyReleasePlatform)()) || tt.HasExactText(v.tr(keyReleaseArch)()) || !tt.HasExactText(testWinX64Zip) ||
		tt.HasText(v.tr(keyDownloadSelected)()) || tt.HasText(v.tr(keyCloseSearch)()) || !tt.HasExactText(v.tr(keyDownload)()) {
		t.Fatal(tt.Texts())
	}
	r.Tag, r.Assets = testV1, nil
	v.showTestRelease(r)
	tt.Frame()
	if tt.HasExactText(v.tr(keyReleasePlatform)()) || tt.HasExactText(v.tr(keyReleaseArch)()) || !tt.HasExactText(v.tr(keyReleaseSources)()) {
		t.Fatal(tt.Texts())
	}
}

func TestBatchAssetsAcrossFilters(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI, Assets: []github.Asset{
		{ID: sampleID1, Name: testLinuxX64Zip, Size: sampleBytes3 << mibShift, URL: urlGithubComORReleasesDownload},
		{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2 << mibShift, URL: urlGithubComORReleasesDownloadAssetStatus},
	}}
	v.showTestRelease(r)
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
	if !tt.HasText(v.tr(keyViewTask)()) || !tt.HasText(fmt.Sprintf(v.tr(keyTotalTasks)(), singleItem)) || tt.Checked(check) {
		t.Fatal(tt.Texts())
	}
	r.ID++
	r.Tag = sampleV3
	v.showTestRelease(r)
	tt.Frame()
	if tt.HasText(v.tr(keyDownloadSelected)()) || !tt.HasText(v.tr(keyMultiSelect)()) {
		t.Fatal(tt.Texts())
	}
}

func TestBatchSourceArchiveUnknownSize(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.showTestRelease(github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{
		{ID: sampleID1, Name: testWinX64Zip}, {ID: sampleID2, Name: testWindowsX64Exe},
	}})
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type(testR + hyphen + testV2)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseSources)())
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

func TestRestoredReleaseNeedsVerifiedRepository(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_, v := shellFixture(t)
	now := time.Now().UTC()
	in := store.BackupLibrary{Entries: []store.BackupEntry{{ID: sampleID1, Repo: testOR, RepositoryID: sampleID8, AddedAt: now}}}
	if _, err = a.Store.RestoreLibrary(ctx, in, false, nil, false, nil, false); err != nil {
		t.Fatal(err)
	}
	cards, err := a.Library.Cards(ctx, a.Preferences().Library)
	if err != nil || len(cards) != singleItem {
		t.Fatal(err, cards)
	}
	v.cards.Set(cards)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2}
	asset := github.Asset{Name: testWinX64Zip, URL: urlGithubComORReleasesDownloadAssetStatus, Size: sampleBytes2}
	resource := v.releaseResource(r, asset)
	if resource.RepositoryID != unsetID || releaseCard(r, cards) != nil {
		t.Error(resource.RepositoryID)
	}
	if err = a.Store.RecordDownload(ctx, testOR, resource.RepositoryID, store.History{TaskID: testA, CompletedAt: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Store.Library(ctx)
	if err != nil || len(rows) != wantCount2 || len(rows[firstIndex].History) != emptyCount || rows[singleItem].RepositoryID != unsetID {
		t.Fatal(err, rows)
	}
	r.RepositoryID = sampleID1
	if v.releaseResource(r, asset).RepositoryID != sampleID1 {
		t.Fatal(r)
	}
}

func TestPathOnlyReleaseStatusUsesEnqueuedRepository(t *testing.T) {
	_, v := shellFixture(t)
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2}
	cards := []library.Card{{Entry: store.Entry{Repo: testOR, RepositoryID: sampleID8}}}
	v.cards.Set(cards)
	assets := []github.Asset{
		sourceArchives(r)[firstIndex].Asset,
		{Name: testWinX64Zip, URL: urlGithubComORReleasesDownloadAssetStatus, Size: sampleBytes2},
	}
	for _, a := range assets {
		resource := v.releaseResource(r, a)
		if resource.RepositoryID != sampleID8 {
			t.Fatal(resource)
		}
		previous := resource
		previous.RepositoryID = sampleID1
		unverified := resource
		unverified.RepositoryID = unsetID
		tasks := []downloader.Task{
			{ID: testA, State: downloader.StateQueued, Resource: previous},
			{ID: testC, State: downloader.StateQueued, Resource: unverified},
			{ID: testB, State: downloader.StatePaused, Resource: resource},
		}
		got := releaseStatuses(r, assets, tasks, cards)[a]
		if status := got.best(nil); len(got) != singleItem || status.id != testB || status.state != downloader.StatePaused {
			t.Error(a, got)
		}
	}
}

func TestRecentCopiesWithoutAssetID(t *testing.T) {
	_, v := shellFixture(t)
	v.ctx = t.Context()
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	dir := t.TempDir()
	sum := sha256.Sum256([]byte(sampleOk))
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, RepositoryID: sampleID1}
	archives := sourceArchives(r)
	zip := archives[firstIndex].Asset
	last := store.History{TaskID: testA, Path: filepath.Join(dir, testA), ReleaseID: r.ID, Tag: r.Tag, OriginalURL: zip.URL,
		Size: sampleBytes2, FinalSHA256: hex.EncodeToString(sum[:]), CompletedAt: time.Now()}
	older := last
	older.TaskID, older.Path, older.CompletedAt = testB, filepath.Join(dir, testB), last.CompletedAt.Add(-time.Hour)
	if err := os.WriteFile(older.Path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	c := library.Card{Entry: store.Entry{RepositoryID: r.RepositoryID, Repo: testOR, History: []store.History{last, older}}}
	for _, change := range []func(*store.History){
		func(h *store.History) { h.OriginalURL = archives[secondIndex].Asset.URL },
		func(h *store.History) { h.OriginalURL = emptyString },
		func(h *store.History) { h.FinalSHA256 = testB },
		func(h *store.History) { h.Size++ },
		func(h *store.History) { h.ReleaseID++ },
		func(h *store.History) { h.Tag = testA },
	} {
		other := older
		other.TaskID = testC
		change(&other)
		c.History = append(c.History, other)
	}
	copies := recentCopies(c)
	v.inspectAssetFiles(copies, false)
	if got := copies.best(&v.assetFiles); len(copies) != wantCount2 || got.path != older.Path {
		t.Error(got, copies)
	}
	// The task list can be cleared while the history still owns the file.
	c.History = []store.History{older}
	if got := releaseStatuses(r, []github.Asset{zip}, nil, []library.Card{c})[zip]; len(got) != singleItem || got[firstIndex].id != older.TaskID {
		t.Error(got)
	}
}

func TestRecentCopiesAcrossWebAndAPI(t *testing.T) {
	sum := sha256.Sum256([]byte(sampleOk))
	api := store.History{TaskID: testA, Path: testA, Tag: testV2, OriginalURL: urlGithubComORReleasesDownloadAssetStatus,
		AssetID: sampleID1, ReleaseID: sampleID8, Size: sampleBytes2, FinalSHA256: hex.EncodeToString(sum[:]), DigestSource: sourceOfficialAPI}
	web := api
	web.TaskID, web.Path, web.ReleaseID, web.AssetID, web.DigestSource = testB, testB, unsetID, unsetID, sourceOfficialWeb
	c := library.Card{Entry: store.Entry{Repo: testOR, RepositoryID: sampleID1}}
	for _, history := range [][]store.History{{web, api}, {api, web}} {
		c.History = history
		if got := recentCopies(c); len(got) != wantCount2 || got[secondIndex].path != history[secondIndex].Path {
			t.Error(history, got)
		}
	}
	web.ReleaseID = sampleID2
	c.History = []store.History{web, api}
	if got := recentCopies(c); len(got) != singleItem {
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
	v.showTestRelease(r)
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

func TestClearedTaskHistoryKeepsFileDigest(t *testing.T) {
	_, v := shellFixture(t)
	v.ctx = t.Context()
	v.background = func(f func()) { f() }
	v.post = v.background
	path := filepath.Join(t.TempDir(), testWinX64Zip)
	sum := sha256.Sum256([]byte(sampleOk))
	digest := hex.EncodeToString(sum[:])
	for _, tc := range []struct{ official, legacy bool }{{true, false}, {false, false}, {true, true}} {
		a := github.Asset{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2}
		r := github.Release{Owner: testO, Repo: testR, Tag: testV2, ID: sampleID8, Provider: sourceOfficialAPI}
		h := store.History{TaskID: testA, ReleaseID: r.ID, AssetID: a.ID, Size: a.Size, Path: path}
		if tc.official {
			a.Digest = sampleSha256 + digest
			if !tc.legacy {
				h.SHA256, h.DigestSource = digest, sourceOfficialAPI
			}
		} else {
			a.CatalogSHA256, h.ExpectedSHA256 = digest, digest
		}
		card := library.Card{Entry: store.Entry{Repo: testOR, History: []store.History{h}}}
		copies := releaseStatuses(r, []github.Asset{a}, nil, []library.Card{card})[a]
		if len(copies) != singleItem || !tc.legacy && recentCopies(card)[firstIndex].digest != digest {
			t.Error(tc, copies)
			continue
		}
		if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
			t.Fatal(err)
		}
		v.inspectAssetFiles(copies, false)
		_, saved := copies.taskAndCopy(&v.assetFiles)
		if saved.path != path {
			t.Fatal(tc, saved)
		}
		// Replace the file after inspection, before the explicit open action.
		if err := os.WriteFile(path, []byte(testA+testB), privateFileMode); err != nil {
			t.Fatal(err)
		}
		open := func(path string) error { t.Error(path); return nil }
		if err := app.OpenDownload(v.ctx, saved.openTask(nil), open, open); !errors.Is(err, app.ErrDownloadChanged) {
			t.Fatal(tc, err)
		}
		if saved.digest != digest {
			t.Fatal(tc, saved.digest)
		}
		v.inspectAssetFiles(copies, false)
		if tc.legacy {
			// Recent downloads can inspect the same task without release metadata.
			v.inspectAssetFiles(recentCopies(card), false)
		}
		if !v.assetFiles.missing.PeekHas(h.TaskID) {
			t.Fatal(tc, saved)
		}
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
	v.showTestRelease(r)
	v.cards.Set([]library.Card{card})
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetDownloaded)()) || !tt.HasText(v.tr(keyOpenDir)()) || !tt.HasExactText(v.tr(keyOpenDownload)()) {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, keyOpenDownload)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	click(t, tt, v.tr(keyOpenDownload)())
	tt.Frame()
	if tt.HasExactText(v.tr(keyOpenDownload)()) || !tt.HasText(v.tr(keyAssetMissing)()) {
		t.Fatal(tt.Texts())
	}
	v.page.Set(pageDownloads)
	tt.Frame()
	v.page.Set(pageRelease)
	v.projects.exactOpen.Set(true)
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
	if resume != testB || v.page.Peek() != pageRelease {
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
	if restart != testB || v.page.Peek() != pageRelease {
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
	v.showTestRelease(r)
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
	v.showTestRelease(r)
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetMissing)()) || !tt.HasText(v.tr(keyDownload)()) {
		t.Fatal(tt.Texts())
	}
	if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	v.showTestRelease(r)
	tt.Frame()
	if !tt.HasText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
}

func TestAssetFileCheckOrder(t *testing.T) {
	_, v := shellFixture(t)
	var results []func()
	v.background = func(f func()) { f() }
	v.post = func(f func()) { results = append(results, f) }
	path := filepath.Join(t.TempDir(), testWinX64Zip)
	files := []assetStatus{{id: testA, path: path, bytes: sampleBytes2, state: downloader.StateCompleted}}
	v.inspectAssetFiles(files, false)
	if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	v.inspectAssetFiles(files, false)
	if len(results) != sampleCount2 {
		t.Fatal(len(results))
	}
	results[len(results)-singleItem]()
	results[firstIndex]()
	if v.assetFiles.missing.PeekHas(testA) || len(v.assetFiles.pending) != emptyCount {
		t.Fatal(v.assetFiles.pending)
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
	v.showTestRelease(r)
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
	v.showTestRelease(r)
	tt.Frame()
	if !tt.HasText(v.tr(keyOpenDir)()) || tt.HasText(v.tr(keyAssetMissing)()) {
		t.Fatal(tt.Texts())
	}
}

func TestAssetRetryKeepsExistingCopyOnFocus(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.background = func(f func()) { f() }
	v.post = v.background
	a := github.Asset{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2}
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{a}}
	path := filepath.Join(t.TempDir(), a.Name)
	done := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: path, Resource: downloader.Resource{AssetID: a.ID, Size: a.Size}}
	failed := done
	failed.ID, failed.State, failed.Path = testB, downloader.StateFailed, filepath.Join(t.TempDir(), testNewZip)
	v.showTestRelease(r)
	v.tasks.Set([]downloader.Task{failed, done})
	var retried string
	v.resume = func(id string) { retried = id }
	check := func(saved bool) {
		t.Helper()
		tt.Frame()
		if tt.HasExactText(v.tr(keyAssetDownloaded)()) != saved || !tt.HasExactText(v.tr(keyAssetRetry)()) {
			t.Fatal(saved, tt.Texts())
		}
	}
	check(false)
	tt.SetWindowActive(false)
	tt.Frame()
	if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	tt.SetWindowActive(true)
	check(true)
	click(t, tt, v.tr(keyAssetRetry)())
	if retried != failed.ID {
		t.Fatal(retried)
	}
	tt.SetWindowActive(false)
	tt.Frame()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	tt.SetWindowActive(true)
	check(false)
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
		v.showTestRelease(r)
		tt.Frame()
		if tt.HasExactText(v.tr(keyReleasePlatform)()) || tt.HasExactText(v.tr(keyReleaseArch)()) {
			t.Fatal(tt.Texts())
		}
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
		v.projects.exactOpen.Set(true)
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
