package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const legacyReleaseCacheKey = "release/https://api.github.com/repos/org/tool/releases/latest"

func TestOpenDownload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, testReleaseZip)
	task := downloader.Task{State: downloader.StateCompleted, Path: path}
	var opened, launched string
	open := func(p string) error { opened = p; return os.ErrPermission }
	launch := func(p string) error { launched = p; return nil }
	if err := OpenDownload(t.Context(), task, launch, open); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(testTest), privateFileMode); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []downloader.Task{
		{Path: path, State: downloader.StateFailed},
		{Path: dir, State: downloader.StateCompleted},
		{Path: testReleaseZip, State: downloader.StateCompleted},
	} {
		if err := OpenDownload(t.Context(), invalid, launch, open); err == nil || opened != emptyString || launched != emptyString {
			t.Fatal(invalid, err, opened, launched)
		}
	}
	if err := OpenDownload(t.Context(), task, launch, open); err != os.ErrPermission || opened != path || launched != emptyString {
		t.Fatal(err, opened, launched)
	}
	if runtime.GOOS != systemWindows {
		if err := os.Chmod(path, directoryMode); err != nil {
			t.Fatal(err)
		}
		opened = emptyString
		if err := OpenDownload(t.Context(), task, launch, open); err != nil || launched != path || opened != emptyString {
			t.Fatal(err, opened, launched)
		}
	}
}

func TestOpenDownloadRejectsReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), testReleaseZip)
	hash := sha256.Sum256([]byte(testTest))
	task := downloader.Task{Path: path, State: downloader.StateCompleted, Committed: sampleBytes4, FinalSHA256: hex.EncodeToString(hash[:])}
	var calls int
	open := func(string) error { calls++; return nil }
	for _, data := range []string{testTest, testSame} {
		if err := os.WriteFile(path, []byte(data), privateFileMode); err != nil {
			t.Fatal(err)
		}
		err := OpenDownload(t.Context(), task, open, open)
		if (err == nil) != (data == testTest) || calls != singleItem {
			t.Fatal(data, err, calls)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, directoryMode); err != nil {
		t.Fatal(err)
	}
	if err := OpenDownload(t.Context(), task, open, open); err != ErrDownloadChanged || calls != singleItem {
		t.Fatal(err, calls)
	}
}

func TestOpenSkipsMismatchedLegacyDownload(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{testOld, testNew} {
		task := downloader.Task{ID: owner, State: downloader.StateCompleted, CompletedAt: time.Now(), Path: filepath.Join(dir, owner+extZip),
			Resource: downloader.Resource{Owner: owner, Repo: testProject, Tag: testV1, URL: urlGithubComNewProjectReleasesDownloadV1FileZip}}
		if err := a.Store.SaveTask(ctx, task.ID, task); err != nil {
			if err := a.Close(); err != nil {
				t.Error(err)
			}
			t.Fatal(err)
		}
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = Open(ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	cards, err := a.Library.Cards(ctx, a.Preferences().Library)
	if err != nil || len(cards) != singleItem || cards[firstIndex].Repo != testNewProject || len(cards[firstIndex].History) != singleItem || cards[firstIndex].Last().TaskID != testNew {
		t.Fatalf(msgUnexpectedHistory, cards, err)
	}
	if len(a.Downloads.Tasks()) != wantCount2 {
		t.Fatal(msgReconciliationDiscardedACompletedTask)
	}
	if err := a.FinishDownload(ctx, testOld); err == nil {
		t.Fatal(msgDirectIndexingShouldStillReportARepositoryMismatc)
	}
	if err := a.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	if tasks := a.Downloads.Tasks(); len(tasks) != singleItem || tasks[firstIndex].ID != testOld {
		t.Fatalf(msgClearedATaskWithoutDurableHistory, tasks)
	}
}

func TestPreferencesReconcileAndClear(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	open := func(baseline bool) *App {
		a, err := Open(ctx, dir, baseline)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := open(false)
	p := Defaults()
	p.Directory = dir
	p.CloseToTray = true
	p.RestoreWorkspace = true
	p.SearchScope = SearchWithReleases
	p.CompactLibrary = true
	p.CompactMarket = true
	p.AutoTranslateIntro = true
	p.AutoTranslateNotes = true
	p.Translator = network.Google
	p.Workspace = Workspace{Page: sampleMyApps, Order: sampleByName, Category: sampleCount3}
	p.Language = languageEnglish
	p.Theme = themeDark
	p.MaxActive = sampleCount2
	p.MaxBytesPerSecond = sampleSize1536 << kibShift
	p.RefreshMinutes = sampleCount0
	p.Library.Auto = false
	p.Library.IncludePrereleases = true
	p.Relays[firstIndex], p.Relays[thirdIndex] = p.Relays[thirdIndex], p.Relays[firstIndex]
	p.Relays[secondIndex].Enabled = false
	must(a.Save(ctx, p))
	must(a.SetFallback(ctx, true))
	for _, bad := range []func(*Preferences){
		func(p *Preferences) { p.Translator = emptyString },
		func(p *Preferences) { p.MaxActive = sampleCount50 }, func(p *Preferences) { p.MaxBytesPerSecond = -unitStep }, func(p *Preferences) { p.MaxBytesPerSecond = sampleCount1 }, func(p *Preferences) { p.Relays[secondIndex] = p.Relays[firstIndex] }, func(p *Preferences) { p.Directory = parentDir }, func(p *Preferences) { p.Library.CheckHours = sampleCount0 },
	} {
		b := p
		b.Relays = slices.Clone(p.Relays)
		bad(&b)
		if a.Save(ctx, b) == nil || !reflect.DeepEqual(a.Preferences(), p) {
			t.Fatal(msgInvalidPreferenceAccepted)
		}
	}
	path := filepath.Join(dir, testReleaseZip)
	must(os.WriteFile(path, []byte(testTest), privateFileMode))
	task := downloader.Task{ID: testDownload, Path: path, Resource: downloader.Resource{URL: urlGithubComOwnerAppReleasesDownloadV1ReleaseZip, Tag: testV1, Size: sampleBytes4, Prerelease: true}, State: downloader.StateCompleted, CompletedAt: time.Now()}
	must(a.Store.SaveTask(ctx, task.ID, task))
	must(a.Close())
	a = open(true)
	if !reflect.DeepEqual(a.Preferences(), p) || a.MappingDue() || a.Network.MappingEnabled() || a.Network.FallbackEnabled() {
		t.Fatal(msgBaselineOrPreferences)
	}
	must(a.FinishDownload(ctx, task.ID))
	must(a.ClearCompleted(ctx))
	if len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(msgTaskNotCleared)
	}
	must(a.Close())
	a = open(false)
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	if !a.Network.MappingEnabled() || !a.Network.FallbackEnabled() || a.MappingDue() {
		t.Fatal(msgNetworkSettings)
	}
	cards, err := a.Library.Cards(ctx, a.Preferences().Library)
	must(err)
	if len(cards) != singleItem || len(cards[firstIndex].History) != singleItem || cards[firstIndex].Last().Tag != testV1 || !cards[firstIndex].Last().Prerelease {
		t.Fatal(cards)
	}
	must(a.Library.Change(ctx, cards[firstIndex].ID, testRemoveApp))
	must(a.Library.Reconcile(ctx, []downloader.Task{task}))
	cards, err = a.Library.Cards(ctx, a.Preferences().Library)
	must(err)
	if len(cards) != emptyCount {
		t.Fatal(msgReappeared)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != testTest {
		t.Fatal(msgFileLost)
	}
}

func TestSourceArchivesReconcileAndClear(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	a, err := Open(ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{testZip, testTarGz} {
		r := downloader.Resource{Owner: testO, Repo: testR, Tag: testReleaseV1, ReleaseID: sampleID42, Size: sampleBytes4,
			URL: urlGithubComORArchiveRefsTagsReleaseV1 + ext}
		task := downloader.Task{ID: ext, Path: filepath.Join(dir, testSource+ext), Resource: r, State: downloader.StateCompleted, CompletedAt: time.Now(), Source: sourceOfficial}
		if err := os.WriteFile(task.Path, []byte(testTest), privateFileMode); err != nil {
			t.Fatal(err)
		}
		if err := a.Store.SaveTask(ctx, task.ID, task); err != nil {
			t.Fatal(err)
		}
		if ext == testZip {
			// Older desktop versions indexed the download without its URL.
			h := store.History{TaskID: task.ID, Path: task.Path, CompletedAt: task.CompletedAt,
				Tag: r.Tag, ReleaseID: r.ReleaseID, Size: r.Size}
			if err := a.Store.RecordDownload(ctx, testOR, r.RepositoryID, h); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = Open(ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := a.ClearCompleted(ctx); err != nil || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(msgClearArchives, err, a.Downloads.Tasks())
	}
	cards, err := a.Library.Cards(ctx, a.Preferences().Library)
	if err != nil || len(cards) != singleItem || cards[firstIndex].Repo != testOR || len(cards[firstIndex].History) != wantCount2 {
		t.Fatal(cards, err)
	}
	for _, h := range cards[firstIndex].History {
		data, err := os.ReadFile(h.Path)
		if err != nil || string(data) != testTest || h.Tag != testReleaseV1 || h.ReleaseID != sampleID42 || h.Verified ||
			h.OriginalURL != urlGithubComORArchiveRefsTagsReleaseV1+h.TaskID {
			t.Fatal(h, err)
		}
	}
}

type fakeAPI func(*http.Request) (*http.Response, error)

func (f fakeAPI) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestStarImportWakesMaintenance(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	calls := sampleCount0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != pathUsersSampleStarred {
			t.Errorf(msgUnexpectedSynchronousRequestS, r.URL.Path)
		}
		body := jsonStarImportWakesMaintenanceStarredAt2026
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	p, err := a.PreviewStars(ctx, sampleSample, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Next(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := a.ImportStars(ctx, p, []int64{sampleCount1}, sampleCount0)
	if err != nil || r.Added != wantCount1 || len(a.wake) != singleItem || calls != wantCount1 {
		t.Fatal(msgMissingPostImportWake, r, err, calls)
	}
	<-a.wake
	r, err = a.ImportStars(ctx, p, []int64{sampleCount1}, sampleCount0)
	if err != nil || r.Skipped != wantCount1 || len(a.wake) != emptyCount || calls != wantCount1 {
		t.Fatal(msgDuplicateImportScheduledExtraWork, r, err, calls)
	}
}

func TestLegacyReleaseCacheRefetchedOnce(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	old := map[string]any{testTagName: testV1, testProvider: sourceOfficialAPI, testEtag: testSame, testLastModified: testOld, testFetchedAt: time.Now()}
	if err := a.Store.Put(ctx, legacyReleaseCacheKey, old); err != nil {
		t.Fatal(err)
	}
	calls := sampleCount0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == wantCount2 && r.Header.Get(headerIfNoneMatch) != testSame {
			t.Error(msgUpgradedSnapshotLostItsValidator)
		}
		if r.Header.Get(headerIfNoneMatch) != emptyString || r.Header.Get(headerIfModifiedSince) != emptyString {
			return &http.Response{StatusCode: http.StatusNotModified, Body: http.NoBody}, nil
		}
		body := fixtureLegacyReleaseCacheRefetchedOnce
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{testEtag2: {testSame}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for i, force := range []bool{false, false, true} {
		r, err := a.Query(ctx, github.Query{Owner: testOrg, Repo: testTool}, force)
		if err != nil || r.ID != sampleID42 || r.Body != testNotes || r.PublishedAt.IsZero() || r.Cached != (i == wantCount1) {
			t.Fatalf(msgQuery, i, r, err)
		}
	}
	if calls != wantCount2 {
		t.Fatalf(msgExpectedOneFullFetchAndOneRefreshGotRequests, calls)
	}
}

func TestQueryCacheAndRefresh(t *testing.T) {
	ctx := context.Background()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	calls := sampleCount0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(fixtureQueryCacheAndRefresh)), Header: http.Header{}}, nil
	})
	q := github.Query{Owner: testOrg, Repo: testTool}
	for i, force := range []bool{false, false, true} {
		r, err := a.Query(ctx, q, force)
		if err != nil || r.Cached != (i == wantCount1) || r.Tag != testV1 {
			t.Fatal(r, err)
		}
	}
	recent, err := a.Recent(ctx)
	if err != nil || len(recent) != singleItem || recent[firstIndex] != testOrgTool || calls != wantCount2 {
		t.Fatal(recent, calls, err)
	}
}

func TestTagQueryKeepsRefreshedAssets(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	calls := sampleCount0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		size := text10
		if strings.HasSuffix(r.URL.Path, pathTagsV1) {
			size = text20
		}
		body := jsonTagQueryKeepsRefreshedAssetsId30Tag + size + urlGithubComOrgToolReleasesDownload
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, step := range []struct {
		tag             string
		refresh, cached bool
		size            int64
	}{
		{emptyString, false, false, sampleCount10},
		{testV1, false, true, sampleCount10},
		{testV1, true, false, sampleCount20},
		{testV1, false, true, sampleCount20},
	} {
		r, err := a.Query(ctx, github.Query{Owner: testOrg, Repo: testTool, Tag: step.tag}, step.refresh)
		if err != nil || r.Cached != step.cached || len(r.Assets) != singleItem || r.Assets[firstIndex].Size != step.size {
			t.Fatalf(msgStepVGotVV, step, r, err)
		}
	}
	if calls != wantCount2 {
		t.Fatalf(msgExpectedTwoAPIRequestsGotD, calls)
	}
}

const (
	menuCurrentTag      = "v0.6.4"
	menuOlderTag        = "v0.5.3"
	menuRepo            = "example-app"
	menuOwner           = "example-owner"
	menuHeadJSON        = `{"id":42,"tag_name":"v0.6.4","published_at":"2026-12-22T08:50:10Z","body":"notes","assets":[{"id":3,"name":"windows-x64.zip","size":1,"browser_download_url":"https://github.com/example-owner/example-app/releases/download/v0.6.4/windows-x64.zip"}]}`
	menuHistoryJSON     = `{"id":2,"tag_name":"v0.5.3","published_at":"2026-12-22T01:21:03Z","assets":[{"id":1,"name":"windows-x64.zip","size":1,"browser_download_url":"https://github.com/example-owner/example-app/releases/download/v0.5.3/windows-x64.zip"}]}`
	menuReleasesJSON    = "[" + menuHeadJSON + "," + menuHistoryJSON + "]"
	menuReleasesPath    = "/repos/example-owner/example-app/releases"
	menuMissingChange   = "missing library change notification"
	menuDownloadedState = "downloaded_latest"
)

func TestMenuAndDownloadReuseTrackedRelease(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	p := a.Preferences()
	p.Library.IncludePrereleases = true
	if err := a.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	a.Downloads.Shutdown()
	a.Downloads, err = downloader.New(ctx, a.Store, &interactiveHTTP{})
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Path)
		if req.URL.Path != menuReleasesPath {
			return nil, github.ErrSubscriptionPage
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(menuReleasesJSON))}, nil
	})
	consumeChange := func() {
		t.Helper()
		select {
		case <-a.Library.Changed:
		default:
			t.Fatal(menuMissingChange)
		}
	}
	consumeChange()
	page, err := a.MenuReleases(ctx, menuOwner, menuRepo, unsetID, sampleCount1, github.ReleasesPageSize)
	if err != nil || len(page.Items) != wantCount2 {
		t.Fatal(page, err)
	}
	consumeChange()
	for _, tag := range []string{menuCurrentTag, menuOlderTag} {
		r, err := a.Query(ctx, github.Query{Owner: menuOwner, Repo: menuRepo, Tag: tag}, false)
		if err != nil || r.Tag != tag || len(r.Assets) != singleItem || !r.Cached {
			t.Fatal(r, err)
		}
		consumeChange()
		asset := r.Assets[firstIndex]
		task, err := a.Downloads.Enqueue(ctx, ReleaseResource(unsetID, r, asset), filepath.Join(t.TempDir(), asset.Name))
		if err != nil {
			t.Fatal(err)
		}
		if err = a.Downloads.RunQueued(ctx, task.ID, nil); err != nil {
			t.Fatal(err)
		}
		if err = a.FinishDownload(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
		consumeChange()
		cards, err := a.Library.Cards(ctx, p.Library)
		if err != nil || len(cards) != singleItem {
			t.Fatal(cards, err)
		}
		card := cards[firstIndex]
		if card.State != menuDownloadedState || card.Last().Tag != tag || card.Latest.Tag != menuCurrentTag ||
			card.Latest.Body != testNotes || !card.Checked.Equal(page.FetchedAt) {
			t.Fatal(card)
		}
	}
	if !slices.Equal(calls, []string{menuReleasesPath}) {
		t.Fatal(calls)
	}
}

const (
	jsonStarImportWakesMaintenanceStarredAt2026 = `[{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":1,"full_name":"owner/tool"}}]`
	jsonTagQueryKeepsRefreshedAssetsId30Tag     = `{"id":30,"tag_name":"v1","assets":[{"name":"tool.zip","size":`
	msgDuplicateImportScheduledExtraWork        = "duplicate import scheduled extra work"
	msgExpectedTwoAPIRequestsGotD               = "expected two API requests, got %d"
	msgMissingPostImportWake                    = "missing post-import wake"
	msgStepVGotVV                               = "step %+v: got %+v, %v"
	msgUnexpectedSynchronousRequestS            = "unexpected synchronous request %s"
	pathTagsV1                                  = "/tags/v1"
	pathUsersSampleStarred                      = "/users/sample/starred"
	sampleByName                                = "by_name"
	sampleMyApps                                = "my_apps"
	sampleSample                                = "sample"
	text10                                      = "10"
	text20                                      = "20"
	urlGithubComOrgToolReleasesDownload         = `,"browser_download_url":"https://github.com/Org/tool/releases/download/v1/tool.zip"}]}`
)
