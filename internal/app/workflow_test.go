package app

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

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
	if err != nil || len(cards) != 1 || cards[0].Repo != testNewProject || len(cards[0].History) != 1 || cards[0].Last().TaskID != testNew {
		t.Fatalf(msgUnexpectedHistory, cards, err)
	}
	if len(a.Downloads.Tasks()) != 2 {
		t.Fatal(msgReconciliationDiscardedACompletedTask)
	}
	if err := a.FinishDownload(ctx, testOld); err == nil {
		t.Fatal(msgDirectIndexingShouldStillReportARepositoryMismatc)
	}
	if err := a.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	if tasks := a.Downloads.Tasks(); len(tasks) != 1 || tasks[0].ID != testOld {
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
	p.Workspace = Workspace{Page: "my_apps", Order: "by_name", Category: 3}
	p.Language = languageEnglish
	p.Theme = themeDark
	p.MaxActive = 2
	p.MaxBytesPerSecond = 1536 << 10
	p.RefreshMinutes = 0
	p.Library.Auto = false
	p.Library.IncludePrereleases = true
	p.Relays[0], p.Relays[2] = p.Relays[2], p.Relays[0]
	p.Relays[1].Enabled = false
	must(a.Save(ctx, p))
	must(a.SetFallback(ctx, true))
	for _, bad := range []func(*Preferences){
		func(p *Preferences) { p.MaxActive = 50 }, func(p *Preferences) { p.MaxBytesPerSecond = -1 }, func(p *Preferences) { p.MaxBytesPerSecond = 1 }, func(p *Preferences) { p.Relays[1] = p.Relays[0] }, func(p *Preferences) { p.Directory = parentDir }, func(p *Preferences) { p.Library.CheckHours = 0 },
	} {
		b := p
		bad(&b)
		if a.Save(ctx, b) == nil || a.Preferences() != p {
			t.Fatal(msgInvalidPreferenceAccepted)
		}
	}
	path := filepath.Join(dir, testReleaseZip)
	must(os.WriteFile(path, []byte(testTest), 0600))
	task := downloader.Task{ID: testDownload, Path: path, Resource: downloader.Resource{URL: urlGithubComOwnerAppReleasesDownloadV1ReleaseZip, Tag: testV1, Size: 4, Prerelease: true}, State: downloader.StateCompleted, CompletedAt: time.Now()}
	must(a.Store.SaveTask(ctx, task.ID, task))
	must(a.Close())
	a = open(true)
	if a.Preferences() != p || a.MappingDue() || a.Network.MappingEnabled() || a.Network.FallbackEnabled() {
		t.Fatal(msgBaselineOrPreferences)
	}
	must(a.FinishDownload(ctx, task.ID))
	must(a.ClearCompleted(ctx))
	if len(a.Downloads.Tasks()) != 0 {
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
	if len(cards) != 1 || len(cards[0].History) != 1 || cards[0].Last().Tag != testV1 || !cards[0].Last().Prerelease {
		t.Fatal(cards)
	}
	must(a.Library.Change(ctx, cards[0].ID, testRemoveApp))
	must(a.Library.Reconcile(ctx, []downloader.Task{task}))
	cards, err = a.Library.Cards(ctx, a.Preferences().Library)
	must(err)
	if len(cards) != 0 {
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
		r := downloader.Resource{Owner: testO, Repo: testR, Tag: testReleaseV1, ReleaseID: 42, Size: 4,
			URL: urlGithubComORArchiveRefsTagsReleaseV1 + ext}
		task := downloader.Task{ID: ext, Path: filepath.Join(dir, testSource+ext), Resource: r, State: downloader.StateCompleted, CompletedAt: time.Now(), Source: sourceOfficial}
		if err := os.WriteFile(task.Path, []byte(testTest), 0600); err != nil {
			t.Fatal(err)
		}
		if err := a.Store.SaveTask(ctx, task.ID, task); err != nil {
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
	if err := a.ClearCompleted(ctx); err != nil || len(a.Downloads.Tasks()) != 0 {
		t.Fatal(msgClearArchives, err, a.Downloads.Tasks())
	}
	cards, err := a.Library.Cards(ctx, a.Preferences().Library)
	if err != nil || len(cards) != 1 || cards[0].Repo != testOR || len(cards[0].History) != 2 {
		t.Fatal(cards, err)
	}
	for _, h := range cards[0].History {
		data, err := os.ReadFile(h.Path)
		if err != nil || string(data) != testTest || h.Tag != testReleaseV1 || h.ReleaseID != 42 || h.Verified {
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
	calls := 0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/users/sample/starred" {
			t.Errorf("unexpected synchronous request %s", r.URL.Path)
		}
		body := `[{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":1,"full_name":"owner/tool"}}]`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	p, err := a.PreviewStars(ctx, "sample", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.Next(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := a.ImportStars(ctx, p, []int64{1}, 0)
	if err != nil || r.Added != 1 || len(a.wake) != 1 || calls != 1 {
		t.Fatal("missing post-import wake", r, err, calls)
	}
	<-a.wake
	r, err = a.ImportStars(ctx, p, []int64{1}, 0)
	if err != nil || r.Skipped != 1 || len(a.wake) != 0 || calls != 1 {
		t.Fatal("duplicate import scheduled extra work", r, err, calls)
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
	const key = "release/https://api.github.com/repos/org/tool/releases/latest"
	old := map[string]any{testTagName: testV1, testProvider: sourceOfficialAPI, testEtag: testSame, testLastModified: testOld, testFetchedAt: time.Now()}
	if err := a.Store.Put(ctx, key, old); err != nil {
		t.Fatal(err)
	}
	calls := 0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 2 && r.Header.Get(headerIfNoneMatch) != testSame {
			t.Error(msgUpgradedSnapshotLostItsValidator)
		}
		if r.Header.Get(headerIfNoneMatch) != emptyString || r.Header.Get(headerIfModifiedSince) != emptyString {
			return &http.Response{StatusCode: 304, Body: http.NoBody}, nil
		}
		body := fixtureLegacyReleaseCacheRefetchedOnce
		return &http.Response{StatusCode: 200, Header: http.Header{testEtag2: {testSame}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for i, force := range []bool{false, false, true} {
		r, err := a.Query(ctx, github.Query{Owner: testOrg, Repo: testTool}, force)
		if err != nil || r.ID != 42 || r.Body != testNotes || r.PublishedAt.IsZero() || r.Cached != (i == 1) {
			t.Fatalf(msgQuery, i, r, err)
		}
	}
	if calls != 2 {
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
	calls := 0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fixtureQueryCacheAndRefresh)), Header: http.Header{}}, nil
	})
	q := github.Query{Owner: testOrg, Repo: testTool}
	for i, force := range []bool{false, false, true} {
		r, err := a.Query(ctx, q, force)
		if err != nil || r.Cached != (i == 1) || r.Tag != testV1 {
			t.Fatal(r, err)
		}
	}
	recent, err := a.Recent(ctx)
	if err != nil || len(recent) != 1 || recent[0] != testOrgTool || calls != 2 {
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
	calls := 0
	a.GitHub.HTTP = fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		size := "10"
		if strings.HasSuffix(r.URL.Path, "/tags/v1") {
			size = "20"
		}
		body := `{"id":30,"tag_name":"v1","assets":[{"name":"tool.zip","size":` + size + `,"browser_download_url":"https://github.com/Org/tool/releases/download/v1/tool.zip"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, step := range []struct {
		tag             string
		refresh, cached bool
		size            int64
	}{
		{emptyString, false, false, 10},
		{testV1, false, true, 10},
		{testV1, true, false, 20},
		{testV1, false, true, 20},
	} {
		r, err := a.Query(ctx, github.Query{Owner: testOrg, Repo: testTool, Tag: step.tag}, step.refresh)
		if err != nil || r.Cached != step.cached || len(r.Assets) != 1 || r.Assets[0].Size != step.size {
			t.Fatalf("step %+v: got %+v, %v", step, r, err)
		}
	}
	if calls != 2 {
		t.Fatalf("expected two API requests, got %d", calls)
	}
}
