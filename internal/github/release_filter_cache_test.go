package github

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	filterGraphPartial       = `{"data":{"r0":{"databaseId":1,"nameWithOwner":"Owner/sample","visibility":"PUBLIC","releases":null},"r1":{"databaseId":2,"nameWithOwner":"Other/sample","visibility":"PUBLIC","releases":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`
	filterGraphCursor        = `"next"`
	filterGraphOtherCursor   = `"later"`
	filterGraphEmpty         = `{"data":{"r0":{"databaseId":1,"nameWithOwner":"Owner/sample","visibility":"PUBLIC","releases":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`
	filterGraphNoAssets      = `{"data":{"r0":{"databaseId":1,"nameWithOwner":"Owner/sample","visibility":"PUBLIC","releases":{"nodes":[{"isDraft":false,"releaseAssets":{"totalCount":0}}],"pageInfo":{"hasNextPage":false}}}}}`
	filterGraphMoved         = `{"data":{"r0":{"databaseId":2,"nameWithOwner":"Owner/sample","visibility":"PUBLIC","releases":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`
	filterTestAsset          = "https://github.com/a/b/releases/download/v1/tool.zip"
	filterTestAssetLifetime  = 24 * time.Hour
	filterListWithOlderAsset = `[{"id":2,"tag_name":"v2","published_at":"2026-12-15T11:00:00Z","assets":[]},{"id":3,"tag_name":"v1","published_at":"2026-12-14T11:00:00Z","assets":[{"id":4,"browser_download_url":"https://github.com/a/b/releases/download/v1/tool.zip"}]}]`
)

func TestSearchPresenceFollowsVerifiedLists(t *testing.T) {
	ctx := t.Context()
	c := &Client{Store: openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename))}
	defer c.Store.Close()
	item := SearchResult{ID: sampleID1, Owner: anchorTag, Repo: testB}
	body := filterListWithOlderAsset
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == searchTestParent {
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		}
		return apiResult(http.StatusOK, body), nil
	})
	// A path-only request cannot promote a previous binding to proof.
	if _, err := c.MenuReleases(ctx, item.Owner, item.Repo, firstPage, ReleasesPageSize); err != nil || c.PresenceRevision() != emptyCount {
		t.Fatal(err, c.PresenceRevision())
	}
	list, err := c.RepositoryMenuReleases(ctx, item.Owner, item.Repo, item.ID, firstPage, ReleasesPageSize)
	if err != nil || len(list.Items) != wantCount2 || list.Items[firstIndex].Assets != nil {
		t.Fatal(list, err)
	}
	check := func(want ReleasePresence) {
		t.Helper()
		for _, account := range []auth.Snapshot{{}, (&mockAccount{}).Snapshot()} {
			if got, fresh := c.CachedSearchPresence(ctx, item, account); got != want || !fresh {
				t.Fatal(got, want)
			}
		}
	}
	check(ReleaseWithAssets)
	body = sampleEmptyArray
	src, err := c.SubscriptionSource(ctx, item.Owner, item.Repo, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = src.FreshReleasePage(ctx, ReleasesPageSize, listTestSecondPage); err != nil {
		t.Fatal(err)
	}
	check(ReleaseWithAssets)
	if _, _, err = src.FreshReleasePage(ctx, ReleasesPageSize, firstPage); err != nil {
		t.Fatal(err)
	}
	check(NoReleases)
	body = filterListWithOlderAsset
	catalog, _, err := c.CatalogSource(ctx, item.Owner, item.Repo, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = catalog.ReleasePage(ctx, ReleasesPageSize, firstPage); err != nil {
		t.Fatal(err)
	}
	check(ReleaseWithAssets)
}

func TestVerifiedCatalogReopensEmptySelection(t *testing.T) {
	ctx := t.Context()
	c := &Client{Store: openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename))}
	defer c.Store.Close()
	item := SearchResult{ID: sampleID1, Owner: anchorTag, Repo: testB}
	at := time.Now().Add(-time.Minute)
	if err := c.RecordEmptyReleases(ctx, item.Owner, item.Repo, item.ID, at); err != nil {
		t.Fatal(err)
	}
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == searchTestParent {
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		}
		return apiResult(http.StatusOK, filterListWithOlderAsset), nil
	})
	checkEmpty := func(want bool) {
		t.Helper()
		s, err := c.SelectRepository(ctx, item.Owner, item.Repo, item.ID)
		if err != nil || s.CachedEmpty != want {
			t.Fatal(s, err)
		}
	}
	// A search-only observation has not verified the public parent.
	c.savePresence(ctx, item, anonymousPresence, presenceRecord{ReleaseWithAssets, time.Now().UTC()})
	checkEmpty(true)
	catalog, _, err := c.CatalogSource(ctx, item.Owner, item.Repo, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = catalog.ReleasePage(ctx, ReleasesPageSize, firstPage); err != nil {
		t.Fatal(err)
	}
	checkEmpty(false)
	q := repositoryQuery(item.Owner, item.Repo, item.ID, emptyString, false)
	if err := c.checkRevocation(ctx, q, Release{FetchedAt: at}); !errors.Is(err, ErrReleaseWithdrawn) {
		t.Fatal(err)
	}
}

func openFilterStore(t *testing.T, path string) *store.Store {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSearchReleasePresenceRestartAndBatchMisses(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	a := &filterAccount{replies: []string{filterGraphFirst}}
	c := &Client{Store: openFilterStore(t, path), Account: a}
	first := SearchResult{ID: sampleID1, Owner: filterTestOwner, Repo: searchFixtureTerm}
	second := SearchResult{ID: sampleID2, Owner: filterTestOther, Repo: searchFixtureTerm}
	got, err := c.SearchReleasePresence(ctx, []SearchResult{first, second}, false, a.Snapshot())
	if err != nil || got[first.ID] != HasRelease || got[second.ID] != NoReleases {
		t.Fatal(got, err)
	}
	if err := c.Store.Close(); err != nil {
		t.Fatal(err)
	}
	a.generation.Add(singleIncrement)
	c = &Client{Store: openFilterStore(t, path), Account: a}
	defer c.Store.Close()
	// Only first needs attachment evidence, so it must become alias r0 even
	// though it is second in the new query.
	a.replies = []string{filterGraphOlder}
	second.Owner = strings.ToUpper(second.Owner)
	rows := []SearchResult{second, first}
	for range wantCount2 {
		got, err = c.SearchReleasePresence(ctx, rows, true, a.Snapshot())
		if err != nil || got[first.ID] != ReleaseWithAssets || got[second.ID] != NoReleases || len(a.replies) != emptyCount {
			t.Fatal(got, err)
		}
	}
	other := a.Snapshot()
	other.ID = sampleID2
	moved, replaced := first, first
	moved.Owner, replaced.ID = filterTestOther, sampleID2
	for _, tc := range []struct {
		item    SearchResult
		account auth.Snapshot
	}{{first, other}, {first, auth.Snapshot{}}, {moved, a.Snapshot()}, {replaced, a.Snapshot()}} {
		if state, fresh := c.CachedSearchPresence(ctx, tc.item, tc.account); state != PresenceUnknown || fresh {
			t.Fatal(tc.item, state, fresh)
		}
	}
}

func TestSearchReleasePresenceExpiryAndFallback(t *testing.T) {
	ctx := t.Context()
	a := &filterAccount{}
	c := &Client{Store: openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename)), Account: a}
	defer c.Store.Close()
	item := SearchResult{ID: sampleID1, Owner: filterTestOwner, Repo: searchFixtureTerm}
	key := presenceKey(item, presenceScope(a.Snapshot()))
	query := func() (ReleasePresence, error) {
		got, err := c.SearchReleasePresence(ctx, []SearchResult{item}, true, a.Snapshot())
		return got[item.ID], err
	}
	for _, tc := range []struct {
		state ReleasePresence
		ttl   time.Duration
		next  string
		want  ReleasePresence
	}{
		{ReleaseWithAssets, filterTestAssetLifetime, filterGraphEmpty, NoReleases},
		{NoReleases, expectedReleaseLifetime, filterGraphNoAssets, ReleaseWithoutAssets},
		{ReleaseWithoutAssets, expectedReleaseLifetime, filterGraphOlder, ReleaseWithAssets},
	} {
		at := time.Now().UTC().Add(-tc.ttl)
		if err := c.Store.Put(ctx, key, presenceRecord{tc.state, at.Add(time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if got, err := query(); err != nil || got != tc.state {
			t.Fatal(got, err)
		}
		if err := c.Store.Put(ctx, key, presenceRecord{tc.state, at}); err != nil {
			t.Fatal(err)
		}
		if got, err := query(); !errors.Is(err, network.ErrAccountEndpoint) || got != tc.state || !c.readPresence(ctx, key).CheckedAt.Equal(at) {
			t.Fatal(got, err, c.readPresence(ctx, key))
		}
		a.replies = []string{tc.next}
		for range wantCount2 {
			if got, err := query(); err != nil || got != tc.want || len(a.replies) != emptyCount {
				t.Fatal(got, err)
			}
		}
	}
}

func TestSearchReleasePresencePartialAndIdentity(t *testing.T) {
	ctx := t.Context()
	a := &filterAccount{replies: []string{filterGraphFirst}}
	c := &Client{Store: openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename)), Account: a}
	defer c.Store.Close()
	first := SearchResult{ID: sampleID1, Owner: filterTestOwner, Repo: searchFixtureTerm}
	second := SearchResult{ID: sampleID2, Owner: filterTestOther, Repo: searchFixtureTerm}
	rows := []SearchResult{first, second}
	key := presenceKey(first, presenceScope(a.Snapshot()))
	old := presenceRecord{ReleaseWithAssets, time.Now().UTC().Add(-filterTestAssetLifetime)}
	if err := c.Store.Put(ctx, key, old); err != nil {
		t.Fatal(err)
	}
	got, err := c.SearchReleasePresence(ctx, rows, true, a.Snapshot())
	state, fresh := c.CachedSearchPresence(ctx, second, a.Snapshot())
	if err == nil || got[first.ID] != old.State || c.readPresence(ctx, key) != old || state != NoReleases || !fresh {
		t.Fatal(got, err)
	}
	a.replies = []string{filterGraphMoved}
	got, err = c.SearchReleasePresence(ctx, rows, true, a.Snapshot())
	state, fresh = c.CachedSearchPresence(ctx, first, a.Snapshot())
	if !errors.Is(err, ErrReleaseFilterIncomplete) || got[first.ID] != PresenceUnknown || state != PresenceUnknown || fresh {
		t.Fatal(got, err)
	}
	afterConflict := c.readPresence(ctx, key)
	a.replies, a.changed = []string{filterGraphEmpty}, true
	if got, err = c.SearchReleasePresence(ctx, rows, true, a.Snapshot()); !errors.Is(err, auth.ErrChanged) || got != nil || c.readPresence(ctx, key) != afterConflict {
		t.Fatal(got, err)
	}
}

func TestSearchReleasePresenceIncompleteWithFallback(t *testing.T) {
	ctx := t.Context()
	a := &filterAccount{replies: []string{filterGraphPartial}}
	c := &Client{Store: openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename)), Account: a}
	defer c.Store.Close()
	first := SearchResult{ID: sampleID1, Owner: filterTestOwner, Repo: searchFixtureTerm}
	second := SearchResult{ID: sampleID2, Owner: filterTestOther, Repo: searchFixtureTerm}
	key := presenceKey(first, presenceScope(a.Snapshot()))
	old := presenceRecord{ReleaseWithoutAssets, time.Now().UTC().Add(-expectedReleaseLifetime)}
	if err := c.Store.Put(ctx, key, old); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		got, err := c.SearchReleaseProgress(ctx, []SearchResult{first, second}, true, a.Snapshot(), nil)
		if !errors.Is(err, ErrReleaseFilterIncomplete) || got.Facts[first.ID] != old.State || got.Facts[second.ID] != NoReleases ||
			len(got.Stale) != singleItem || got.Stale[firstIndex] != first.ID ||
			c.readPresence(ctx, key) != old || len(a.replies) != emptyCount {
			t.Error(got, err, c.readPresence(ctx, key), len(a.replies))
		}
	}
	check()
	for page := range network.ReleaseFilterLastStep {
		reply := strings.ReplaceAll(filterGraphFirst, filterGraphCursor, filterGraphOtherCursor)
		if page%wantCount2 == emptyCount {
			reply = filterGraphFirst
		}
		a.replies = append(a.replies, reply)
	}
	check()
}

func TestSearchReleasePresenceAnonymousPageLimit(t *testing.T) {
	ctx := t.Context()
	c := &Client{Store: openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename))}
	defer c.Store.Close()
	item := SearchResult{ID: sampleID1, Owner: anchorTag, Repo: testB}
	old := presenceRecord{ReleaseWithoutAssets, time.Now().UTC().Add(-expectedReleaseLifetime)}
	key := presenceKey(item, anonymousPresence)
	c.savePresence(ctx, item, anonymousPresence, old)
	var calls int
	c.HTTP = doerFunc(func(*http.Request) (*http.Response, error) {
		calls++
		res := apiResult(http.StatusOK, listTestRows)
		res.Header.Set(previewLinkHeader, listTestFullNext)
		return res, nil
	})
	got, err := c.SearchReleasePresence(ctx, []SearchResult{item}, true, auth.Snapshot{})
	if !errors.Is(err, ErrReleaseFilterIncomplete) || calls != filterPageLimit || got[item.ID] != old.State || c.readPresence(ctx, key) != old {
		t.Fatal(got, err, calls)
	}
}

func TestSearchReleasePresenceVerifiedDetailAndRefresh(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, time.Hour)
	item := SearchResult{ID: r.RepositoryID, Owner: r.Owner, Repo: r.Repo}
	rows := []SearchResult{item}
	var calls int
	c.HTTP = doerFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, network.ErrBudget
	})
	query := func(want ReleasePresence, budget bool) {
		t.Helper()
		got, err := c.SearchReleasePresence(ctx, rows, true, auth.Snapshot{})
		if got[item.ID] != want || (budget && !errors.Is(err, network.ErrBudget)) || (!budget && err != nil) {
			t.Fatal(got, err)
		}
	}
	query(PresenceUnknown, true)
	r.Assets, r.FetchedAt = []Asset{{URL: filterTestAsset}}, time.Now()
	if err := c.SaveRepositoryRelease(ctx, item.ID, r, r.Tag, false); err != nil {
		t.Fatal(err)
	}
	query(ReleaseWithAssets, false)
	if err := c.InvalidateReleasePreview(ctx, item.Owner, item.Repo); err != nil {
		t.Fatal(err)
	}
	query(ReleaseWithAssets, true)
	if err := c.RecordEmptyReleases(ctx, item.Owner, item.Repo, item.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	query(NoReleases, false)
	if err := c.InvalidateRepositoryRelease(ctx, item.Owner, item.Repo, item.ID); err != nil {
		t.Fatal(err)
	}
	query(PresenceUnknown, true)
	if calls != wantCount2+singleItem {
		t.Fatal(calls)
	}
}
