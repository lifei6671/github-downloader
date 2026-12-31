package library

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type testCatalog struct {
	authenticated    bool
	generation       uint64
	retryAt          *time.Time
	id               int64
	repo, head, full int
	release          github.Release
	preview          github.Release
	tag              string
	err, tagErr      error
	started          chan struct{}
	onRepository     func()
}

func TestAddedOrderKeepsPinnedFirst(t *testing.T) {
	now := time.Now()
	cards := []Card{
		{Entry: store.Entry{ID: sampleID1, Repo: sampleOOld, AddedAt: now.Add(-time.Hour), History: []store.History{{CompletedAt: now.Add(time.Hour)}}}},
		{Entry: store.Entry{ID: sampleID2, Repo: sampleOPin, Pinned: true, AddedAt: now.Add(-testHours2 * time.Hour)}},
		{Entry: store.Entry{ID: sampleID3, Repo: sampleOAdded, AddedAt: now}},
		{Entry: store.Entry{ID: sampleID4, Repo: sampleONewest, AddedAt: now}},
	}
	for i, c := range (Filter{}).Apply(cards) {
		if c.ID != []int64{sampleCount2, sampleCount4, sampleCount3, sampleCount1}[i] {
			t.Fatal(i, c)
		}
	}
	if first := (Filter{Order: keyByName}).Apply(cards)[secondIndex]; first.ID != sampleID3 {
		t.Fatal(first)
	}
}

func TestCustomAppOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), sampleOrderDb)
	ctx := t.Context()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l := New(db, nil, nil)
	if ids, err := l.AppOrder(ctx); err != nil || len(ids) != emptyCount {
		t.Fatal(ids, err)
	}
	if err := l.SaveAppOrder(ctx, []int64{sampleCount3, sampleCount9, sampleCount1}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ids, err := New(db, nil, nil).AppOrder(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Removed IDs are ignored. Unplaced apps precede saved positions,
	// newest first even when an older app is a favorite.
	now := time.Now()
	cards := []Card{
		{Entry: store.Entry{ID: sampleID1, Pinned: true, AddedAt: now.Add(-time.Hour)}},
		{Entry: store.Entry{ID: sampleID2, AddedAt: now}},
		{Entry: store.Entry{ID: sampleID3, AddedAt: now.Add(-testHours2 * time.Hour)}},
		{Entry: store.Entry{ID: sampleID4, Pinned: true, AddedAt: now.Add(-testHours3 * time.Hour)}},
		{Entry: store.Entry{ID: sampleID5, AddedAt: now}},
	}
	for _, tc := range []struct {
		order, want []int64
	}{
		{nil, []int64{sampleCount5, sampleCount2, sampleCount1, sampleCount3, sampleCount4}},
		{ids, []int64{sampleCount5, sampleCount2, sampleCount4, sampleCount3, sampleCount1}},
	} {
		got := (Filter{Order: keyByCustom, CustomOrder: tc.order}).Apply(cards)
		for i, id := range tc.want {
			if got[i].ID != id {
				t.Errorf(msgOrderVPositionDGotDWant, tc.order, i, got[i].ID, id)
			}
		}
	}
	if got := (Filter{CustomOrder: ids}).Apply(cards); got[firstIndex].ID != sampleID1 {
		t.Fatal(msgAutomaticSortsStillPinFavorites)
	}
}

func TestAddVerifiedRejectsChangedRepositoryBeforeWriting(t *testing.T) {
	l, client := testLib(t)
	client.id = sampleID101
	ctx := t.Context()
	q := github.Query{Owner: sampleOrg, Repo: sampleProject}
	if _, err := l.AddVerified(ctx, q, unsetID, sampleID80); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	if exists, err := l.db.HasRepository(ctx, sampleOrgProject, client.id); err != nil || exists {
		t.Fatal(exists, err)
	}
	if _, err := l.AddVerified(ctx, q, unsetID, client.id); err != nil {
		t.Fatal(err)
	}
}

func TestAddWithoutDownloadAndReuseHistory(t *testing.T) {
	l, client := testLib(t)
	client.id = sampleID101
	client.tag = testV2
	ctx := t.Context()
	q := github.Query{Owner: sampleOrg, Repo: sampleProject}
	category, err := l.SaveCategory(ctx, store.Category{Name: sampleProjects})
	if err != nil || category.Name != sampleProjectsTitle {
		t.Fatal(category, err)
	}
	id, err := l.Add(ctx, q, category.ID)
	if err != nil {
		t.Fatal(err)
	}
	card := func() Card {
		t.Helper()
		cards, err := l.Cards(ctx, schedule)
		if err != nil || len(cards) != wantCount2 || cards[secondIndex].ID != id {
			t.Fatal(cards, err)
		}
		return cards[secondIndex]
	}
	if c := card(); c.State != keyNotDownloaded || !c.Tracking || len(c.History) != emptyCount || c.Metadata.ID != sampleID101 || c.CategoryID != category.ID {
		t.Fatal(c)
	}
	q.Repo = samplePROJECT
	if _, err := l.Add(ctx, q, sampleCount0); !errors.Is(err, ErrAlreadyAdded) {
		t.Fatal(err)
	}
	client.release = github.Release{}
	if err := l.Check(ctx, Schedule{MetadataDays: sampleCount7, CheckHours: sampleCount12}, true, id, nil); err != nil {
		t.Fatal(err)
	}
	if c := card(); c.Latest.Tag != client.tag || c.State != keyNotDownloaded || client.repo != wantCount2 || client.full != wantCount1 {
		t.Fatal(c, client)
	}
	added := card().AddedAt
	if err := l.db.RecordDownload(ctx, sampleOrgProject, sampleCount0, store.History{TaskID: sampleManual, Tag: testV2}); err != nil {
		t.Fatal(err)
	}
	if c := card(); len(c.History) != singleItem || c.State != keyDownloadedLatest || !c.AddedAt.Equal(added) {
		t.Fatal(c)
	}
	if err := l.Change(ctx, id, keyRemoveApp); err != nil {
		t.Fatal(err)
	}
	readded := time.Now()
	if restored, err := l.Add(ctx, q, sampleCount0); err != nil || restored != id || !card().Tracking || len(card().History) != singleItem || card().AddedAt.Before(readded) {
		t.Fatal(restored, err)
	}
}

func (f *testCatalog) Authenticated() bool       { return f.authenticated }
func (f *testCatalog) AccountGeneration() uint64 { return f.generation }
func (f *testCatalog) BackgroundAPIRetryAt() (time.Time, bool) {
	if f.retryAt == nil {
		return time.Time{}, false
	}
	return *f.retryAt, true
}
func (f *testCatalog) CachedTrackedLatest(_ context.Context, _, _ string, _ int64, include bool) (github.Release, bool) {
	if include {
		return f.preview, f.preview.Tag != emptyString
	}
	return f.release, f.release.Tag != emptyString
}
func (f *testCatalog) RepositoryForAdd(ctx context.Context, owner, repo string, _ int64) (github.Repository, error) {
	return f.RepositoryIfChanged(ctx, owner, repo, github.Repository{})
}
func (f *testCatalog) RepositoryIfChanged(ctx context.Context, owner, name string, _ github.Repository) (github.Repository, error) {
	f.repo++
	if f.onRepository != nil {
		f.onRepository()
	}
	return github.Repository{ID: f.id, FullName: owner + slash + name, FetchedAt: time.Now()}, nil
}
func (f *testCatalog) Latest(_ context.Context, _, _ string, include bool) (github.Release, error) {
	f.full++
	if include {
		if f.err == nil {
			f.preview = github.Release{Tag: f.tag, Prerelease: true, FetchedAt: time.Now()}
		}
		return f.preview, f.err
	}
	if f.err == nil {
		f.release = github.Release{ID: sampleID1, RepositoryID: f.id, Tag: f.tag, FetchedAt: time.Now()}
	}
	return f.release, f.err
}
func (f *testCatalog) CheckLatest(ctx context.Context, owner, name string) (string, error) {
	f.head++
	if f.started != nil {
		close(f.started)
		<-ctx.Done()
		return emptyString, ctx.Err()
	}
	return f.tag, f.tagErr
}
func testLib(t *testing.T) (*Library, *testCatalog) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err = db.RecordDownload(t.Context(), testOR, sampleCount42, store.History{TaskID: oneText, Tag: testV100}); err != nil {
		t.Fatal(err)
	}
	f := &testCatalog{id: sampleID42, tag: testV100, release: github.Release{Tag: testV100, FetchedAt: time.Now()}}
	return New(db, f, nil), f
}

var schedule = Schedule{Auto: true, CheckHours: sampleCount12, MetadataDays: sampleCount7}

const (
	checkLatestWeb   = "https://github.com/o/r/releases/latest"
	checkTagURL      = "https://github.com/o/r/releases/tag/"
	checkLocation    = "Location"
	checkRepoURL     = "https://api.github.com/repos/o/r"
	checkLatestURL   = checkRepoURL + "/releases/latest"
	checkMixedURL    = checkRepoURL + "/releases?per_page=20&page=1"
	checkRepoBody    = `{"id":42,"full_name":"o/r","private":false,"language":"Rust","stargazers_count":42,"default_branch":"main"}`
	checkRepoCleared = `{"id":42,"full_name":"o/r","private":false,"language":null,"stargazers_count":0,"default_branch":"main","topics":[]}`
	checkReleaseBody = `{"id":1,"tag_name":"v1.0.0","published_at":"2026-12-15T11:00:00Z","assets":[]}`
	checkMixedBody   = "[" + checkReleaseBody + "]"
	checkAPIProvider = "official-api"
)

type checkAccount struct {
	repos, releases, probes int
	err                     error
	repoBody                string
}

func (*checkAccount) Snapshot() auth.Snapshot {
	return auth.Snapshot{Active: true, ID: sampleID1, Generation: sampleCount1}
}

func (*checkAccount) Bind(ctx context.Context, _ uint64) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}

func (a *checkAccount) Get(_ context.Context, _ uint64, endpoint string) (*http.Response, error) {
	var body string
	switch endpoint {
	case checkRepoURL:
		a.repos++
		if a.err != nil {
			return nil, a.err
		}
		body = checkRepoBody
		if a.repoBody != emptyString {
			body = a.repoBody
		}
	case checkLatestURL:
		a.releases++
		body = checkReleaseBody
	case checkMixedURL:
		a.releases++
		body = checkMixedBody
	default:
		return nil, errors.New(endpoint)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func (a *checkAccount) Do(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodHead && req.URL.String() == checkLatestWeb && len(req.Header) == emptyCount {
		a.probes++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{checkLocation: {checkTagURL + testV100}}, Body: http.NoBody}, nil
	}
	return a.Get(req.Context(), unsetID, req.URL.String())
}

const checkRecycledRepoBody = `{"id":80,"full_name":"o/r","private":false}`

func TestLibraryRejectsRecycledPathOnLiveReleaseCheck(t *testing.T) {
	checkRecycledPath(t, nil)
}

func TestLibraryRejectsRecycledPathInLongBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		checkRecycledPath(t, func(p Progress) {
			if p.Current != unsetID {
				// Earlier work used up the batch's original identity check.
				time.Sleep(time.Minute + time.Second)
			}
		})
	})
}

func checkRecycledPath(t *testing.T, progress func(Progress)) {
	t.Helper()
	ctx := t.Context()
	l, _ := testLib(t)
	account := &checkAccount{repoBody: checkRecycledRepoBody}
	client := &github.Client{Account: account, Store: l.db}
	l.client = client
	meta := github.Repository{ID: sampleID42, FullName: testOR, FetchedAt: time.Now(), Stars: new(int64), Language: testGo}
	if err := l.db.Put(ctx, store.RepositoryMetadataKey(sampleID1), meta); err != nil {
		t.Fatal(err)
	}
	// A bulk check skips fresh metadata. The authenticated release read
	// still verifies the public parent, which now has a different ID.
	if err := l.Check(ctx, schedule, true, unsetID, progress); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || account.repos != singleItem || account.releases != singleItem ||
		len(cards) != singleItem || cards[firstIndex].Problem != keyIdentityChanged || cards[firstIndex].Latest.Tag != emptyString {
		t.Fatal(err, cards)
	}
	owner, name, _ := strings.Cut(testOR, slash)
	if r, ok := client.CachedRepositoryRelease(ctx, owner, name, meta.ID, emptyString, false); ok {
		t.Fatal(r)
	}
}

func TestLibraryDoesNotShareAnUnverifiedTrackingResult(t *testing.T) {
	ctx := t.Context()
	l, _ := testLib(t)
	httpClient := &checkAccount{}
	client := &github.Client{HTTP: httpClient, Store: l.db}
	l.client = client
	meta := github.Repository{ID: sampleID42, FullName: testOR, FetchedAt: time.Now(), Stars: new(int64), Language: testGo}
	if err := l.db.Put(ctx, store.RepositoryMetadataKey(sampleID1), meta); err != nil {
		t.Fatal(err)
	}
	if err := l.Check(ctx, schedule, false, unsetID, nil); err != nil || httpClient.repos != emptyCount || httpClient.releases != singleItem {
		t.Fatal(err, httpClient)
	}
	owner, name, _ := strings.Cut(testOR, slash)
	if shared, ok := client.CachedRepositoryRelease(ctx, owner, name, meta.ID, emptyString, false); ok {
		t.Fatal(shared)
	}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != singleItem || cards[firstIndex].Latest.Tag != testV100 || cards[firstIndex].Latest.RepositoryID != unsetID {
		t.Fatal(err, cards)
	}
}

func TestVerifiedCardDoesNotInheritProvisionalConflict(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	client := &github.Client{Store: db}
	l := New(db, client, nil)
	owner, name, _ := strings.Cut(testOR, slash)
	r := github.Release{RepositoryID: sampleID42, ID: sampleID1, Owner: owner, Repo: name,
		Provider: checkAPIProvider, Tag: testV200, FetchedAt: time.Now()}
	if err := client.SaveRepositoryRelease(ctx, r.RepositoryID, r, emptyString, false); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordDownload(ctx, testOR, unsetID, store.History{TaskID: testV100, CompletedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordDownload(ctx, testOR, r.RepositoryID, store.History{TaskID: testV200, CompletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != wantCount2 {
		t.Fatal(cards, err)
	}
	for _, c := range cards {
		if c.RepositoryID == unsetID {
			if c.Problem != IdentityChanged || c.Latest.Tag != emptyString || len(c.History) != singleItem || c.History[firstIndex].TaskID != testV100 {
				t.Fatal(c)
			}
		} else if c.Problem != emptyString || c.Latest.RepositoryID != r.RepositoryID || c.Latest.Tag != r.Tag ||
			len(c.History) != singleItem || c.History[firstIndex].TaskID != testV200 {
			t.Fatal(c)
		}
	}
}

func TestLibraryPicksOnlyCompatibleSharedRelease(t *testing.T) {
	ctx := t.Context()
	l, _ := testLib(t)
	client := &github.Client{Store: l.db}
	l.client = client
	owner, name, _ := strings.Cut(testOR, slash)
	now := time.Now()
	meta := github.Repository{ID: sampleID42, FullName: testOR, FetchedAt: now, Stars: new(int64), Language: testGo}
	if err := l.db.Put(ctx, store.RepositoryMetadataKey(sampleID1), meta); err != nil {
		t.Fatal(err)
	}
	save := func(id int64, tag string, at time.Time) {
		t.Helper()
		r := github.Release{RepositoryID: id, ID: sampleID1, Owner: owner, Repo: name, Provider: checkAPIProvider,
			Tag: tag, FetchedAt: at, PublishedAt: at.Add(-time.Hour), Body: testGo}
		if err := client.SaveRepositoryRelease(ctx, id, r, emptyString, false); err != nil {
			t.Fatal(err)
		}
	}
	card := func(policy Schedule) Card {
		t.Helper()
		cards, err := l.Cards(ctx, policy)
		if err != nil || len(cards) != singleItem {
			t.Fatal(cards, err)
		}
		return cards[firstIndex]
	}
	save(sampleID80, testV300, now)
	if c := card(schedule); c.Latest.Tag != emptyString {
		t.Fatal(c)
	}
	expired := now.Add(-github.ReleaseCacheTTL - time.Minute)
	save(meta.ID, testV100, expired)
	if c := card(schedule); c.Latest.Tag != testV100 || !c.Checked.Equal(expired) || l.FreshAddedRelease(ctx, c.ID, schedule) {
		t.Fatal(c)
	}
	save(meta.ID, testV200, now)
	if c := card(schedule); c.Latest.Tag != testV200 || c.Latest.Body != testGo || !c.Checked.Equal(now) ||
		c.State != keyUpdateAvailable || !l.FreshAddedRelease(ctx, c.ID, schedule) {
		t.Fatal(c)
	}
	mixed := schedule
	mixed.IncludePrereleases = true
	if c := card(mixed); c.Latest.Tag != emptyString || l.FreshAddedRelease(ctx, c.ID, mixed) {
		t.Fatal(c)
	}
}

func TestFirstReleaseSharesAddedRepository(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account := &checkAccount{}
	client := &github.Client{Account: account, HTTP: account, Store: db}
	l := New(db, client, nil)
	q, err := github.Parse(testOR)
	if err != nil {
		t.Fatal(err)
	}
	check := github.NewReleaseCheck()
	form, closeForm := context.WithCancel(ctx)
	id, err := l.Add(check.Context(form), q, unsetID)
	closeForm()
	if err != nil {
		t.Fatal(err)
	}
	request := CheckRequest{ID: id, Manual: true, AfterAdd: check}
	if err := l.CheckWithSubscriptions(ctx, schedule, request, nil, nil); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != singleItem || cards[firstIndex].Latest.Tag != testV100 ||
		account.repos != wantCount1 || account.releases != wantCount1 {
		t.Fatal(cards, account, err)
	}
	// The next explicit refresh rechecks statistics even with a fresh tag.
	account.repoBody = checkRepoCleared
	before := time.Now()
	if err := l.CheckWithSubscriptions(ctx, schedule, CheckRequest{ID: id, Manual: true}, nil, func(ctx context.Context) error {
		head, err := client.ProbeSubscriptionHead(ctx, q.Owner, q.Repo, sampleID42, false)
		if err != nil || head.Tag != testV100 || head.ID != unsetID {
			t.Fatal(head, err)
		}
		return nil
	}); err != nil || account.repos != wantCount2 || account.releases != wantCount1 || account.probes != singleItem {
		t.Fatal(account, err)
	}
	updated, err := l.Cards(ctx, schedule)
	if err != nil || len(updated) != singleItem || updated[firstIndex].Checked.Before(before) ||
		updated[firstIndex].Metadata.Stars == nil || *updated[firstIndex].Metadata.Stars != emptyCount ||
		updated[firstIndex].Metadata.Language != emptyString || updated[firstIndex].Metadata.Topics == nil ||
		len(updated[firstIndex].Metadata.Topics) != emptyCount || updated[firstIndex].Metadata.FetchedAt.Before(before) ||
		!updated[firstIndex].Latest.FetchedAt.Equal(cards[firstIndex].Latest.FetchedAt) ||
		!client.PreviewFresh(ctx, q.Owner, q.Repo, before) {
		t.Fatal(updated, err)
	}
}

func TestRecheckSharesRepositoryWithRelease(t *testing.T) {
	for _, previews := range []bool{false, true} {
		ctx := t.Context()
		l, _ := testLib(t)
		a := &checkAccount{}
		client := &github.Client{Account: a, Store: l.db}
		l.client = client
		policy := schedule
		policy.IncludePrereleases = previews
		meta := github.Repository{ID: sampleID42, FullName: testOR, FetchedAt: time.Now(), Stars: new(int64), Language: testGo}
		if previews {
			meta.Stars, meta.Language = nil, emptyString
		}
		if err := l.db.Put(ctx, store.RepositoryMetadataKey(sampleID1), meta); err != nil {
			t.Fatal(err)
		}
		var result Progress
		check := func() Card {
			t.Helper()
			if err := l.Check(ctx, policy, true, sampleID1, func(p Progress) { result = p }); err != nil {
				t.Fatal(err)
			}
			cards, err := l.Cards(ctx, policy)
			if err != nil || len(cards) != singleItem {
				t.Fatal(cards, err)
			}
			return cards[firstIndex]
		}
		c := check()
		if result.Issue != nil || a.repos != wantCount1 || a.releases != wantCount1 || c.Latest.Tag != testV100 ||
			c.Metadata.Stars == nil || *c.Metadata.Stars != sampleCount42 || c.Metadata.Language != textRust {
			t.Fatal(previews, result.Issue, a, c)
		}
		owner, name, _ := strings.Cut(c.Repo, slash)
		shared, found := client.CachedRepositoryRelease(ctx, owner, name, sampleID42, emptyString, previews)
		if !found || shared.Tag != c.Latest.Tag || !shared.FetchedAt.Equal(c.Latest.FetchedAt) || c.Latest.RepositoryID != sampleID42 {
			t.Fatal(shared, c.Latest)
		}
		// A due metadata lookup must still surface the failure and keep the old release.
		meta = c.Metadata
		meta.FetchedAt = time.Now().Add(-time.Duration(policy.MetadataDays) * hoursPerDay * time.Hour)
		if err := l.db.Put(ctx, store.RepositoryMetadataKey(c.ID), meta); err != nil {
			t.Fatal(err)
		}
		if err := l.db.SaveRefresh(ctx, c.ID, repositoryKind, store.RefreshState{}); err != nil {
			t.Fatal(err)
		}
		a.err = io.ErrUnexpectedEOF
		failed := check()
		if result.Failed != wantCount1 || failed.Metadata.Language != textRust || !failed.Metadata.FetchedAt.Equal(meta.FetchedAt) {
			t.Fatal(result, failed)
		}
		if !failed.Latest.Cached || failed.Latest.RepositoryID != sampleID42 || failed.Latest.Tag != shared.Tag ||
			!failed.Latest.FetchedAt.Equal(shared.FetchedAt) || failed.Problem != keyRefreshFailed {
			t.Fatal(failed)
		}
		check()
		if a.repos != wantCount2 || a.releases != wantCount1 {
			t.Fatal(a)
		}
	}
}

func TestBackupFirstRefreshKeepsActiveAppSettings(t *testing.T) {
	l, client := testLib(t)
	ctx := t.Context()
	if err := l.db.SetTracking(ctx, sampleID1, false); err != nil {
		t.Fatal(err)
	}
	before, err := l.db.BackupLibrary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	local := before.Entries[firstIndex]
	in := store.BackupLibrary{
		Categories: []store.Category{{ID: sampleID1, Name: testNew}},
		Entries: []store.BackupEntry{{
			ID: sampleID1, Repo: testOR, AddedAt: local.AddedAt.Add(-time.Hour),
			Tracking: true, Pinned: true, CategoryID: sampleID1,
		}},
	}
	if _, err := l.db.RestoreLibrary(ctx, in, false, nil, false, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := l.Check(ctx, schedule, false, unsetID, nil); err != nil {
		t.Fatal(err)
	}
	after, err := l.db.BackupLibrary(ctx)
	if err != nil || client.repo != wantCount1 || len(after.Entries) != wantCount1 || after.Entries[firstIndex] != local {
		t.Fatal(local, after, client.repo, err)
	}
}

func TestBackupFirstRefreshKeepsRestoredApp(t *testing.T) {
	checkRestoredApp(t, true, time.Now().UTC().Add(time.Second))
}

func TestBackupFirstRefreshAfterReplacingWithOlderSnapshot(t *testing.T) {
	// The replacement itself removes the local repository after the backup
	// was taken. Only the local repository has actual download history.
	checkRestoredApp(t, false, time.Now().UTC().Add(-time.Hour))
}

func checkRestoredApp(t *testing.T, alreadyRemoved bool, added time.Time) {
	t.Helper()
	l, client := testLib(t)
	ctx := t.Context()
	if alreadyRemoved {
		if err := l.db.RemoveEntry(ctx, sampleID1); err != nil {
			t.Fatal(err)
		}
	}
	in := store.BackupLibrary{
		Entries: []store.BackupEntry{{ID: sampleID1, Repo: testOR, AddedAt: added, Tracking: true, Pinned: true}},
		Order:   []int64{sampleID1},
	}
	if _, err := l.db.RestoreLibrary(ctx, in, true, nil, false, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := l.Check(ctx, schedule, false, unsetID, nil); err != nil {
		t.Fatal(err)
	}
	snapshot, err := l.db.BackupLibrary(ctx)
	if err != nil || client.repo != wantCount1 || len(snapshot.Entries) != wantCount1 || len(snapshot.Order) != wantCount1 {
		t.Fatal(snapshot, client.repo, err)
	}
	e := snapshot.Entries[firstIndex]
	if e.ID != sampleID1 || e.RepositoryID != client.id || !e.Pinned || !e.Tracking || e.ID != snapshot.Order[firstIndex] || !e.AddedAt.Equal(added) {
		t.Fatal(snapshot)
	}
	rows, err := l.db.Library(ctx)
	if err != nil || len(rows) != wantCount1 || rows[firstIndex].RestorePending || len(rows[firstIndex].History) != wantCount1 ||
		rows[firstIndex].History[firstIndex].TaskID != oneText {
		t.Fatal(rows, err)
	}
}

func TestIncompleteImportRefreshesOnce(t *testing.T) {
	for _, manual := range []bool{true, false} {
		l, f := testLib(t)
		ctx := t.Context()
		meta := github.Repository{ID: f.id, FullName: testOR, FetchedAt: time.Now()}
		if err := l.db.Put(ctx, store.RepositoryMetadataKey(sampleID1), meta); err != nil {
			t.Fatal(err)
		}
		for range sampleCount2 {
			if err := l.Check(ctx, schedule, manual, unsetID, nil); err != nil || f.repo != wantCount1 {
				t.Fatal(manual, f, err)
			}
		}
	}
}

func TestBatchKeepsKnownZeroStarsAndNoLanguage(t *testing.T) {
	l, f := testLib(t)
	ctx := t.Context()
	meta := github.Repository{ID: f.id, FullName: testOR, FetchedAt: time.Now(), Stars: new(int64), DefaultBranch: testMain}
	if err := l.db.Put(ctx, store.RepositoryMetadataKey(sampleID1), meta); err != nil {
		t.Fatal(err)
	}
	if err := l.Check(ctx, schedule, true, unsetID, nil); err != nil || f.repo != wantCount0 || f.head != wantCount1 {
		t.Fatal(f, err)
	}
}

func TestLoginReevaluatesSavedQuota(t *testing.T) {
	for _, previews := range []bool{false, true} {
		l, f := testLib(t)
		ctx := t.Context()
		policy := schedule
		policy.IncludePrereleases = previews
		now := time.Now()
		old := now.Add(time.Hour)
		for _, kind := range []string{repositoryKind, policy.releaseKind()} {
			if err := l.db.SaveRefresh(ctx, sampleCount1, kind, store.RefreshState{
				LastError: keyCheckLimited, LastAttemptAt: now, CooldownUntil: old, NextDueAt: old,
			}); err != nil {
				t.Fatal(err)
			}
		}
		shared := now.Add(time.Minute)
		f.authenticated, f.retryAt = true, &shared
		var result Progress
		if err := l.Check(ctx, policy, true, sampleCount1, func(p Progress) { result = p }); err != nil ||
			result.Waiting != wantCount1 || result.Issue == nil || !result.Issue.RetryAt.Equal(shared) || f.full+f.repo != wantCount0 {
			t.Fatal(msgDidNotRespectCurrentCooldown, result, err)
		}
		f.retryAt = new(time.Time)
		if cards, err := l.Cards(ctx, policy); err != nil || len(cards) != singleItem || cards[firstIndex].Problem != emptyString {
			t.Fatal(msgStaleAnonymousErrorOnCard, cards, err)
		}
		if err := l.Check(ctx, policy, previews, sampleCount1, func(p Progress) { result = p }); err != nil ||
			result.Issue != nil || f.repo != wantCount1 || f.full != wantCount1 || f.head != wantCount0 {
			t.Fatal(msgLoginDidNotUnblockRESTRefresh, result, f, err)
		}
	}
}

func TestSharedAuthFailurePreservesLibraryAndRetries(t *testing.T) {
	for _, manual := range []bool{false, true} {
		ctx := t.Context()
		l, f := testLib(t)
		f.authenticated = true
		policy := schedule
		policy.Auto, policy.IncludePrereleases = !manual, true
		if err := l.db.RecordDownload(ctx, testOtherProject, sampleID43, store.History{TaskID: test2, Tag: testV100}); err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		f.preview = github.Release{Tag: testV200, FetchedAt: now}
		if !manual {
			f.preview.FetchedAt = now.Add(-testHours13 * time.Hour)
		}
		for id, repo := range map[int64]string{sampleID1: testOR, sampleID2: testOtherProject} {
			meta := github.Repository{FullName: repo, Stars: new(int64), Language: testGo, FetchedAt: now}
			if err := l.db.Put(ctx, store.RepositoryMetadataKey(id), meta); err != nil {
				t.Fatal(err)
			}
		}
		cards := func() []Card {
			t.Helper()
			list, err := l.Cards(ctx, policy)
			if err != nil || len(list) != wantCount2 {
				t.Fatal(list, err)
			}
			return list
		}
		before := cards()
		f.err = auth.ErrRefreshNotSent
		var progress Progress
		var subscriptions bool
		if err := l.CheckWithSubscriptions(ctx, policy, CheckRequest{Manual: manual}, func(p Progress) {
			progress = p
		}, func(context.Context) error {
			subscriptions = true
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		states, err := l.db.RefreshStates(ctx)
		if err != nil || len(states) != emptyCount || !reflect.DeepEqual(before, cards()) ||
			!l.AuthPaused() || f.full != wantCount1 || progress.Failed != emptyCount || progress.Issue != nil || subscriptions {
			t.Fatal(manual, states, err, f, progress, subscriptions, l.AuthPaused())
		}
		f.err = nil
		if err := l.Check(ctx, policy, false, unsetID, nil); err != nil || f.full != wantCount1 || !l.AuthPaused() {
			t.Fatal(manual, err, f)
		}
		l.retry.at = time.Now().Add(-time.Second)
		if err := l.Check(ctx, policy, false, unsetID, nil); err != nil || f.full != wantCount3 || l.AuthPaused() {
			t.Fatal(manual, err, f)
		}
		for _, card := range cards() {
			if card.Problem != emptyString || !card.Checked.After(now) || card.Latest.Tag != f.tag {
				t.Fatal(manual, card)
			}
		}
	}
}

func TestSharedAuthFailureDuringRepositoryLookup(t *testing.T) {
	for _, cause := range []error{auth.ErrRefreshNotSent, network.ErrNotSent, auth.ErrReconnect, auth.ErrStorage, auth.ErrChanged} {
		ctx := t.Context()
		l, _ := testLib(t)
		account := &checkAccount{err: cause}
		l.client = &github.Client{Account: account, Store: l.db}
		if err := l.Check(ctx, schedule, true, sampleID1, nil); err != nil {
			t.Fatal(err)
		}
		states, err := l.db.RefreshStates(ctx)
		if err != nil || len(states) != emptyCount || account.repos != wantCount1 || account.releases != emptyCount ||
			l.AuthPaused() != errors.Is(cause, network.ErrNotSent) {
			t.Fatal(cause, err, states, account, l.AuthPaused())
		}
	}
}

func TestManualAuthRetryStaysWithSessionAndUnfinishedApps(t *testing.T) {
	for _, switched := range []bool{false, true} {
		ctx := t.Context()
		l, f := testLib(t)
		f.authenticated = true
		policy := schedule
		policy.Auto = false
		if err := l.db.RecordDownload(ctx, testOtherProject, sampleID43, store.History{TaskID: test2, Tag: testV100}); err != nil {
			t.Fatal(err)
		}
		for id, repo := range map[int64]string{sampleID1: testOR, sampleID2: testOtherProject} {
			meta := github.Repository{FullName: repo, Stars: new(int64), Language: testGo, FetchedAt: time.Now()}
			if err := l.db.Put(ctx, store.RepositoryMetadataKey(id), meta); err != nil {
				t.Fatal(err)
			}
		}
		if err := l.Check(ctx, policy, true, unsetID, func(p Progress) {
			if p.Done == wantCount1 {
				f.err = auth.ErrRefreshNotSent
			}
		}); err != nil || f.full != wantCount2 || !l.AuthPaused() {
			t.Fatal(err, f)
		}
		want := wantCount3
		if switched {
			f.generation++
			want = wantCount2
		}
		f.err = nil
		l.retry.at = time.Now().Add(-time.Second)
		if err := l.Check(ctx, policy, false, unsetID, nil); err != nil || f.full != want || l.AuthPaused() {
			t.Fatal(switched, err, f)
		}
	}
}

func TestSignedInStableRefresh(t *testing.T) {
	l, f := testLib(t)
	check := func(manual bool) Progress {
		t.Helper()
		var last Progress
		if err := l.Check(t.Context(), schedule, manual, sampleCount0, func(p Progress) { last = p }); err != nil {
			t.Fatal(err)
		}
		return last
	}
	f.authenticated = true
	f.release.ID, f.release.RepositoryID = sampleID1, f.id
	f.release.FetchedAt = time.Now().Add(-testHours13 * time.Hour)
	check(false)
	check(false)
	if f.full != emptyCount || f.head != singleItem {
		t.Fatal(f)
	}
	f.tag = testV200
	check(true)
	if f.full != singleItem || f.head != wantCount2 || f.release.Tag != f.tag {
		t.Fatal(f)
	}
	f.authenticated = false
	check(true)
	if f.full != singleItem || f.head != wantCount3 {
		t.Fatal(f)
	}
	f.authenticated = true
	f.err, f.tag = network.ErrBudget, testV300
	for range sampleCount2 {
		if p := check(true); p.Waiting != wantCount1 || f.full != wantCount2 || f.head != wantCount4 {
			t.Fatal(msgLimitedRESTChecksShouldRespectCooldownWithout, p, f)
		}
	}
}

func TestSignedInSingleCheckRespectsPendingCooldown(t *testing.T) {
	l, f := testLib(t)
	f.authenticated = true
	f.release.ID, f.release.RepositoryID = sampleID1, f.id
	f.tag, f.err = testV200, network.ErrBudget
	for range sampleCount2 {
		var last Progress
		if err := l.Check(t.Context(), schedule, true, sampleID1, func(p Progress) { last = p }); err != nil || last.Waiting != singleItem ||
			f.repo != singleItem || f.head != singleItem || f.full != singleItem {
			t.Fatal(f, last, err)
		}
	}
}

func TestSignedInWeeklyReviewDoesNotSlide(t *testing.T) {
	l, f := testLib(t)
	f.authenticated = true
	f.release.ID, f.release.RepositoryID = sampleID1, f.id
	f.release.FetchedAt = time.Now().Add(-testHours13 * time.Hour)
	if err := l.Check(t.Context(), schedule, true, unsetID, nil); err != nil || f.head != singleItem || f.full != emptyCount {
		t.Fatal(f, err)
	}
	f.release.FetchedAt = time.Now().Add(-fullCheckDays * hoursPerDay * time.Hour)
	if err := l.Check(t.Context(), schedule, false, unsetID, nil); err != nil || f.full != singleItem || f.head != singleItem {
		t.Fatal(f, err)
	}
}

func TestPrereleaseChecksFollowSelectedChannel(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	policy := schedule
	policy.IncludePrereleases = true
	f.tag = sampleV110Beta1
	check := func(manual bool) Progress {
		t.Helper()
		var last Progress
		if err := l.Check(ctx, policy, manual, sampleCount0, func(p Progress) { last = p }); err != nil {
			t.Fatal(err)
		}
		return last
	}
	card := func(p Schedule) Card {
		t.Helper()
		cards, err := l.Cards(ctx, p)
		if err != nil || len(cards) != singleItem {
			t.Fatal(cards, err)
		}
		return cards[firstIndex]
	}
	check(false)
	check(false)
	if c := card(policy); c.State != keyUpdateAvailable || !c.Latest.Prerelease || f.full != wantCount1 || f.head != wantCount0 {
		t.Fatal(c, f)
	}
	policy.Auto = false
	f.tag = sampleV110Rc1
	check(false)
	if f.full != wantCount1 {
		t.Fatal(msgAutoDisabled)
	}
	check(true)
	if c := card(policy); c.Latest.Tag != f.tag || f.full != wantCount2 || f.head != wantCount0 {
		t.Fatal(c, f)
	}
	f.err = network.ErrBudget
	if p := check(true); p.Waiting != wantCount1 || card(policy).Latest.Tag != f.tag {
		t.Fatal(msgFailedRefreshDiscardedConfirmedRelease, p)
	}
	if c := card(schedule); c.Latest.Tag != testV100 || c.Problem != emptyString || c.State != keyDownloadedLatest {
		t.Fatal(msgPreviewCheckChangedStableResult, c)
	}
}

func TestVersionWithPrereleaseHistory(t *testing.T) {
	policy := Schedule{IncludePrereleases: true}
	history := []store.History{{Tag: testV100}, {Tag: sampleV200Beta2, ReleaseID: sampleID2, Prerelease: true}}
	for _, tc := range []struct {
		release github.Release
		want    string
	}{
		{github.Release{Tag: sampleV200Beta1, Prerelease: true}, keyDifferentVersion},
		{github.Release{Tag: sampleV200Beta2, Prerelease: true, ID: sampleID2}, keyDownloadedLatest},
		{github.Release{Tag: sampleV200Rc1, Prerelease: true}, keyUpdateAvailable},
		{github.Release{Tag: testV200}, keyUpdateAvailable},
		{github.Release{Tag: testNightly, Prerelease: true}, keyDifferentVersion},
		{github.Release{Tag: testV300, Draft: true}, keyUnknownVersion},
	} {
		if got := policy.Version(tc.release, history); got != tc.want {
			t.Errorf(msgSGotSWantS, tc.release.Tag, got, tc.want)
		}
	}
}

func TestManualCheckContinuesAfterRemoval(t *testing.T) {
	t.Run(testMissingMetadata, func(t *testing.T) { testManualRemoval(t, false) })
	t.Run(testFreshMetadata, func(t *testing.T) { testManualRemoval(t, true) })
}

func testManualRemoval(t *testing.T, fresh bool) {
	ctx := t.Context()
	l, f := testLib(t)
	if fresh {
		cards, err := l.Cards(ctx, schedule)
		if err != nil || len(cards) != singleItem {
			t.Fatal(cards, err)
		}
		meta := github.Repository{ID: f.id, FullName: cards[firstIndex].Repo, FetchedAt: time.Now()}
		if err := l.db.Put(ctx, store.RepositoryMetadataKey(cards[firstIndex].ID), meta); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.db.RecordDownload(ctx, testOtherProject, sampleCount43, store.History{TaskID: test2, Tag: f.tag}); err != nil {
		t.Fatal(err)
	}
	var removed int64
	var result Progress
	err := l.Check(ctx, schedule, true, sampleCount0, func(p Progress) {
		result = p
		if p.Current == wantCount0 {
			return
		}
		if p.Done == wantCount0 {
			removed = p.Current
			if err := l.Change(ctx, removed, keyRemoveApp); err != nil {
				t.Fatal(err)
			}
		} else {
			f.id = sampleID43
		}
	})
	if err != nil || result.Done != wantCount2 || result.Issue != nil || f.head != wantCount1 || f.repo != wantCount1 || f.full != wantCount0 {
		t.Fatalf(msgBatchRequestsErr, result, f, err)
	}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != singleItem || cards[firstIndex].Repo != testOtherProject {
		t.Fatal(cards, err)
	}
	states, err := l.db.RefreshStates(ctx)
	if err != nil || len(states[removed]) != emptyCount || states[cards[firstIndex].ID][tagKind].LastSuccessAt.IsZero() {
		t.Fatal(states, err)
	}
}

func TestManualRemovalDuringRepositoryRequest(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	var current int64
	f.onRepository = func() {
		if err := l.Change(ctx, current, keyRemoveApp); err != nil {
			t.Fatal(err)
		}
	}
	err := l.Check(ctx, schedule, true, sampleCount0, func(p Progress) { current = p.Current })
	if err != nil || f.repo != wantCount1 || f.head != wantCount0 || f.full != wantCount0 || current != wantCount0 {
		t.Fatalf(msgRemovalDuringLookupErr, f, err)
	}
}

func TestFreshCacheAndTagConfirmation(t *testing.T) {
	l, f := testLib(t)
	check := func(manual bool) Progress {
		t.Helper()
		var result Progress
		if err := l.Check(t.Context(), schedule, manual, sampleCount0, func(p Progress) { result = p }); err != nil {
			t.Fatal(err)
		}
		return result
	}
	check(false)
	check(false)
	if f.repo != wantCount1 || f.head != wantCount0 || f.full != wantCount0 {
		t.Fatal(f)
	}
	check(true)
	if f.head != wantCount1 || f.full != wantCount0 {
		t.Fatal(msgUnchangedTagFetchedRelease)
	}
	f.tag = testV200
	check(true)
	cards, err := l.Cards(t.Context(), schedule)
	if err != nil || cards[firstIndex].State != keyUpdateAvailable || f.full != wantCount1 {
		t.Fatal(cards, err)
	}
	f.tag = testV300
	f.err = network.ErrBudget
	if check(true).Waiting != wantCount1 || check(true).Waiting != wantCount1 || f.full != wantCount2 || f.head != wantCount3 {
		t.Fatal(msgCooldown, f)
	}
	cards, err = l.Cards(t.Context(), schedule)
	if err != nil || cards[firstIndex].Candidate != testV300 || cards[firstIndex].Latest.Tag != testV200 || cards[firstIndex].Problem != keyCheckLimited {
		t.Fatal(cards, err)
	}
}
func TestNoRefreshForRecycledRepository(t *testing.T) {
	l, f := testLib(t)
	f.id = sampleID80
	f.release.Tag = testV5
	if err := l.Check(t.Context(), schedule, true, sampleCount0, nil); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(t.Context(), schedule)
	if err != nil || cards[firstIndex].Latest.Tag != emptyString || cards[firstIndex].Problem != keyIdentityChanged || f.full+f.head != wantCount0 {
		t.Fatal(cards, err)
	}
	if err = l.db.RecordDownload(t.Context(), testOR, sampleCount0, store.History{TaskID: testAnother, Tag: testV5}); err != nil {
		t.Fatal(err)
	}
	cards, err = l.Cards(t.Context(), schedule)
	if err != nil || len(cards) != wantCount2 || len(cards[firstIndex].History) != singleItem || cards[secondIndex].Latest.Tag != emptyString {
		t.Fatal(msgReusedNameMergedIntoOldHistory, cards, err)
	}
}
func TestRecycledPathDoesNotInheritPreviousRelease(t *testing.T) {
	ctx := t.Context()
	l, f := testLib(t)
	f.id = sampleID80
	check := func() []Card {
		t.Helper()
		if err := l.Check(ctx, schedule, true, sampleCount0, nil); err != nil {
			t.Fatal(err)
		}
		cards, err := l.Cards(ctx, schedule)
		if err != nil {
			t.Fatal(err)
		}
		return cards
	}
	check() // The original entry now has a confirmed identity mismatch.
	if id, err := l.db.ReleaseCacheID(ctx, testOR2); err != nil || id != f.id {
		t.Fatalf(msgCacheBindingIdErr, id, err)
	}
	if err := l.db.RecordDownload(ctx, testOR2, sampleCount0, store.History{TaskID: testNew, Tag: testV010, CompletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	f.err = io.ErrUnexpectedEOF
	cards := check()
	if len(cards) != wantCount2 || cards[secondIndex].RepositoryID != sampleID80 || cards[secondIndex].Problem != keyRefreshFailed ||
		cards[secondIndex].Latest.Tag != emptyString || cards[secondIndex].State != keyUnknownVersion || !cards[secondIndex].Checked.IsZero() {
		t.Fatalf(msgFailedConfirmationReusedPreviousRepository, cards)
	}
	// A later foreground query for the new owner can supply the fresh result.
	f.release = github.Release{ID: sampleID88, Tag: testV020, FetchedAt: time.Now().Add(time.Second)}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != wantCount2 || cards[firstIndex].Latest.Tag != emptyString || cards[secondIndex].Latest.ID != sampleID88 || cards[secondIndex].State != keyUpdateAvailable {
		t.Fatalf(msgFreshReleaseAssignedToWrongRepository, cards, err)
	}
}

func TestStopBatch(t *testing.T) {
	l, f := testLib(t)
	f.started = make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds5*time.Second)
	defer cancel()
	done := make(chan error, signalBuffer)
	go func() { done <- l.Check(ctx, schedule, true, sampleCount0, nil) }()
	select {
	case <-f.started:
		cancel()
	case <-ctx.Done():
		t.Fatal(msgNotStarted)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f.started = nil
	f.err = errors.New(testOffline)
	f.tag = testV2
	if err := l.Check(t.Context(), schedule, true, sampleCount0, nil); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(t.Context(), schedule)
	if err != nil || cards[firstIndex].Problem != keyRefreshFailed || cards[firstIndex].Latest.Tag != testV100 {
		t.Fatal(cards, err)
	}
}

func TestVersionEvidence(t *testing.T) {
	history := []store.History{{Tag: testV123, ReleaseID: sampleID1}, {Tag: testV200, ReleaseID: sampleID2, AssetID: sampleID33, SHA256: strings.Repeat(testA, sampleCount64)}}
	for _, tc := range []struct {
		r    github.Release
		want string
	}{
		{github.Release{Tag: testV200, ID: sampleID2, Assets: []github.Asset{{ID: sampleID33}}}, keyDownloadedLatest},
		{github.Release{Tag: testV200, ID: sampleID2, Assets: []github.Asset{{ID: sampleID33, Digest: sha256Prefix + strings.Repeat(testBVersionEvidence, sampleCount64)}}}, keyAssetChanged},
		{github.Release{Tag: testV300, ID: sampleID3}, keyUpdateAvailable},
		{github.Release{Tag: testNightly, ID: sampleID4}, keyDifferentVersion},
		{github.Release{Tag: testV300, Prerelease: true}, keyUnknownVersion},
	} {
		if got := schedule.Version(tc.r, history); got != tc.want {
			t.Errorf(msgVersionEvidence, tc.want, got)
		}
	}
}

func TestVersionChecksLatestDownloadOfEachAsset(t *testing.T) {
	latest := github.Release{ID: sampleID1, Tag: testV1, Assets: []github.Asset{{ID: sampleID1, UpdatedAt: testNew}, {ID: sampleID2}}}
	history := []store.History{
		{ReleaseID: sampleID1, Tag: testV1, AssetID: sampleID2},
		{ReleaseID: sampleID1, Tag: testV1, AssetID: sampleID1, UpdatedAt: testOld},
	}
	if got := schedule.Version(latest, history); got != keyAssetChanged {
		t.Fatal(msgUnrelatedDownloadMaskedAChange, got)
	}
	history = append([]store.History{{ReleaseID: sampleID1, Tag: testV1, AssetID: sampleID1, UpdatedAt: testNew}}, history...)
	if got := schedule.Version(latest, history); got != keyDownloadedLatest {
		t.Fatal(msgStaleDownloadMaskedTheReplacement, got)
	}
	latest.Assets = latest.Assets[:sampleCount1]
	if got := schedule.Version(latest, history); got != keyAssetChanged {
		t.Fatal(msgRemovedAssetWasMissed, got)
	}
}

func TestVersionSkipsOfficialPrereleasesWithStableLookingTags(t *testing.T) {
	latest := github.Release{ID: sampleID2, Tag: testV200}
	history := []store.History{{ReleaseID: sampleID3, Tag: testV300, Prerelease: true}, {ReleaseID: sampleID1, Tag: testV100}}
	if got := schedule.Version(latest, history); got != keyUpdateAvailable {
		t.Fatal(got)
	}
	if got := schedule.Version(latest, history[:sampleCount1]); got != keyUnknownVersion {
		t.Fatal(msgNoStableDownload, got)
	}
	promoted := github.Release{ID: sampleID3, Tag: testV300}
	if got := schedule.Version(promoted, history); got != keyDownloadedLatest {
		t.Fatal(msgSameReleasePromotedInPlace, got)
	}
	promoted.ID = unsetID
	if got := schedule.Version(promoted, history); got != keyUpdateAvailable {
		t.Fatal(msgPreviewTagAloneCountedAsStable, got)
	}
	history[firstIndex].Prerelease = false
	if got := schedule.Version(latest, history); got != keyDifferentVersion {
		t.Fatal(msgNewerStableDownloadIgnored, got)
	}
}

func TestVersionAfterDowngrade(t *testing.T) {
	latest := github.Release{Tag: testV200, ID: sampleID2}
	for _, tc := range []struct{ previous, want string }{
		{testV300, keyDifferentVersion},
		{test200, keyDifferentVersion},
		{testV300Beta1, keyUpdateAvailable},
		{testV190, keyUpdateAvailable},
	} {
		history := []store.History{{Tag: testV100, ReleaseID: sampleID1}, {Tag: tc.previous, ReleaseID: sampleID3}}
		if got := schedule.Version(latest, history); got != tc.want {
			t.Errorf(msgAfterV100GotWant, tc.previous, got, tc.want)
		}
	}
}

func TestManualTagFailureAndCooldown(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		tagErr, apiErr        error
		full, failed, waiting int
	}{
		{testEarlyCloseRecovered, io.EOF, nil, sampleCount1, sampleCount0, sampleCount0},
		{testTimeoutRecovered, context.DeadlineExceeded, nil, sampleCount1, sampleCount0, sampleCount0},
		{testTimeoutThenQuota, context.DeadlineExceeded, network.ErrBudget, sampleCount1, sampleCount0, sampleCount1},
		{testTimeoutThenOffline, context.DeadlineExceeded, context.DeadlineExceeded, sampleCount1, sampleCount1, sampleCount0},
		{testDenied, &network.StatusError{Status: http.StatusForbidden}, nil, sampleCount0, sampleCount1, sampleCount0},
		{testRateLimited, network.ErrBudget, nil, sampleCount0, sampleCount0, sampleCount1},
		{testUnexpectedRedirect, errors.New(testUnexpectedLatestReleaseLocation), nil, sampleCount0, sampleCount1, sampleCount0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, f := testLib(t)
			f.tag, f.tagErr, f.err = testV200, tc.tagErr, tc.apiErr
			check := func() Progress {
				var result Progress
				if err := l.Check(t.Context(), schedule, true, sampleCount0, func(p Progress) { result = p }); err != nil {
					t.Fatal(err)
				}
				if result.Failed != tc.failed || result.Waiting != tc.waiting || f.full != tc.full || f.head != wantCount1 {
					t.Fatal(result, f)
				}
				return result
			}
			p := check()
			cards, err := l.Cards(t.Context(), schedule)
			if err != nil || len(cards) != singleItem || cards[firstIndex].Candidate != emptyString {
				t.Fatal(cards, err)
			}
			if tc.failed+tc.waiting == wantCount0 {
				if p.Issue != nil || cards[firstIndex].Latest.Tag != f.tag || cards[firstIndex].State != keyUpdateAvailable {
					t.Fatal(p, cards)
				}
				return
			}
			wantErr := tc.tagErr
			if tc.apiErr != nil {
				wantErr = tc.apiErr
			}
			if p.Issue == nil || p.Issue.Repo != testOR || !errors.Is(p.Issue.Cause, wantErr) || !p.Issue.RetryAt.After(time.Now()) || cards[firstIndex].Latest.Tag != testV100 {
				t.Fatal(p.Issue, cards)
			}
			if next := check(); next.Issue == nil || next.Issue.Cause != nil || !next.Issue.RetryAt.Equal(p.Issue.RetryAt) {
				t.Fatal(next.Issue)
			}
			var notes Progress
			request := CheckRequest{Manual: true, ID: cards[firstIndex].ID, RefreshNotes: true}
			err = l.CheckWithSubscriptions(t.Context(), schedule, request, func(p Progress) { notes = p }, nil)
			if err != nil || notes.Issue == nil || !notes.Issue.RetryAt.Equal(p.Issue.RetryAt) || f.full != tc.full || f.head != wantCount1 {
				t.Fatal(err, notes.Issue, f)
			}
		})
	}
}

const (
	msgAutoDisabled                                  = "auto disabled"
	msgAutomaticSortsStillPinFavorites               = "automatic sorts still pin favorites"
	msgDidNotRespectCurrentCooldown                  = "did not respect current cooldown"
	msgFailedRefreshDiscardedConfirmedRelease        = "failed refresh discarded confirmed release"
	msgLimitedRESTChecksShouldRespectCooldownWithout = "limited REST checks should respect cooldown without a webpage fallback"
	msgLoginDidNotUnblockRESTRefresh                 = "login did not unblock REST refresh"
	msgOrderVPositionDGotDWant                       = "order %v, position %d: got %d, want %d"
	msgPreviewCheckChangedStableResult               = "preview check changed stable result"
	msgSGotSWantS                                    = "%s: got %s, want %s"
	msgStaleAnonymousErrorOnCard                     = "stale anonymous error on card"
	sampleManual                                     = "manual"
	sampleOAdded                                     = "o/added"
	sampleONewest                                    = "o/newest"
	sampleOOld                                       = "o/old"
	sampleOPin                                       = "o/pin"
	sampleOrderDb                                    = "order.db"
	sampleOrg                                        = "org"
	sampleOrgProject                                 = "org/project"
	samplePROJECT                                    = "PROJECT"
	sampleProject                                    = "project"
	sampleProjects                                   = " Projects "
	sampleProjectsTitle                              = "Projects"
	sampleV110Beta1                                  = "v1.1.0-beta.1"
	sampleV110Rc1                                    = "v1.1.0-rc.1"
	sampleV200Beta1                                  = "v2.0.0-beta.1"
	sampleV200Beta2                                  = "v2.0.0-beta.2"
	sampleV200Rc1                                    = "v2.0.0-rc.1"
)

func TestManualTagFallbackBudgetFollowsAccount(t *testing.T) {
	l, f := testLib(t)
	ctx := t.Context()
	f.authenticated = true
	f.release.ID, f.release.RepositoryID = sampleID1, f.id
	retry := time.Now().Add(time.Hour)
	f.retryAt = &retry
	f.tagErr, f.err = context.DeadlineExceeded, network.ErrBudget
	var result Progress
	check := func() {
		if err := l.Check(ctx, schedule, true, unsetID, func(p Progress) { result = p }); err != nil {
			t.Fatal(err)
		}
	}
	check()
	if result.Issue == nil || result.Issue.Kind != releaseKind || result.Waiting != singleItem || f.head != singleItem || f.full != singleItem {
		t.Fatal(result.Issue, f)
	}
	check()
	if result.Waiting != singleItem || f.head != singleItem || f.full != singleItem {
		t.Fatal(result.Issue, f)
	}
	f.generation++
	retry = time.Time{}
	f.err = nil
	f.tag = testV200
	check()
	if result.Issue != nil || f.full != wantCount2 || f.release.Tag != testV200 {
		t.Fatal(result.Issue, f)
	}
}
