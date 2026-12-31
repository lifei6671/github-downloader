package github

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const searchTestParent = "/repos/a/b"

func TestSearchEmptyVersionPageAllowsManualNext(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := Client{Store: db, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == searchTestParent {
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		}
		if r.URL.RawQuery == listTestLargeQuery {
			res := apiResult(http.StatusOK, sampleEmptyArray)
			res.Header.Set(previewLinkHeader, listTestFullNext)
			return res, nil
		}
		return apiResult(http.StatusOK, listTestRows), nil
	})}
	s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.Menu(ctx, previewFirstPage, ReleasesPageSize)
	if err != nil || page.ConfirmedEmpty || !page.More || len(page.Items) != previewNoRows || c.cachedEmptyReleases(ctx, s.Owner, s.Repo, s.ID) {
		t.Fatal(page, err)
	}
	next, err := s.Menu(ctx, page.Number+singleItem, page.Size)
	if err != nil || next.ConfirmedEmpty || next.More || len(next.Items) != wantCount2 || c.cachedEmptyReleases(ctx, s.Owner, s.Repo, s.ID) {
		t.Fatal(next, err)
	}
}

func TestSearchEmptyReleasesPersistUntilExpiry(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	calls := previewNoRows
	c := &Client{Store: db, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch {
		case r.URL.Path == searchTestParent:
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		case strings.HasSuffix(r.URL.Path, previewTestLatestPath):
			return apiResult(http.StatusNotFound, emptyString), nil
		case r.URL.RawQuery == listTestLargeQuery:
			res := apiResult(http.StatusOK, sampleEmptyArray)
			res.Header.Set(previewLinkHeader, listTestFullNext)
			return res, nil
		default:
			return apiResult(http.StatusOK, sampleEmptyArray), nil
		}
	})}
	s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil || s.CachedEmpty {
		t.Fatal(err, s)
	}
	if _, err = s.Release(ctx, emptyString, false); err == nil || c.cachedEmptyReleases(ctx, s.Owner, s.Repo, s.ID) {
		t.Fatal(err)
	}
	isolated, err := s.Menu(ctx, previewFirstPage+singleItem, ReleasesPageSize)
	if err != nil || isolated.ConfirmedEmpty || c.cachedEmptyReleases(ctx, s.Owner, s.Repo, s.ID) {
		t.Fatal(isolated, err)
	}
	page, err := s.Menu(ctx, previewFirstPage, ReleasesPageSize)
	if err != nil || page.ConfirmedEmpty || !page.More || c.cachedEmptyReleases(ctx, s.Owner, s.Repo, s.ID) {
		t.Fatal(page, err)
	}
	last, err := s.Menu(ctx, page.Number+singleItem, page.Size)
	if err != nil || !last.ConfirmedEmpty || last.More || len(last.Items) != previewNoRows {
		t.Fatal(last, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reopened := &Client{Store: db, HTTP: c.HTTP}
	before := calls
	hit, err := reopened.SelectRepository(ctx, strings.ToUpper(s.Owner), s.Repo, s.ID)
	if err != nil || !hit.CachedEmpty || !hit.StillEmpty(ctx) || calls != before ||
		reopened.cachedEmptyReleases(ctx, s.Owner, s.Repo, sampleID2) ||
		reopened.cachedEmptyReleases(ctx, s.Owner, testV1, s.ID) {
		t.Fatal(err, calls, hit)
	}
	if err := db.Put(ctx, emptyReleaseKey(s.Owner, s.Repo, s.ID), time.Now().Add(-expectedReleaseLifetime)); err != nil {
		t.Fatal(err)
	}
	expired, err := reopened.SelectRepository(ctx, s.Owner, s.Repo, s.ID)
	if err != nil || expired.CachedEmpty || hit.StillEmpty(ctx) || calls != before+singleItem {
		t.Fatal(err, calls, expired)
	}
}

func TestSearchReleaseReplacesEmptyCache(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, time.Minute)
	key := emptyReleaseKey(r.Owner, r.Repo, r.RepositoryID)
	// A replacement must be strictly newer even on a coarse system clock.
	r.FetchedAt = time.Now()
	if err := c.Store.Put(ctx, key, r.FetchedAt.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveRepositoryRelease(ctx, r.RepositoryID, r, r.Tag, false); err != nil ||
		c.cachedEmptyReleases(ctx, r.Owner, r.Repo, r.RepositoryID) {
		t.Fatal(err, r)
	}
}

func TestSearchReleaseStaysPrivateUntilAccepted(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var parents int
	c := Client{Store: db, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == searchTestParent:
			parents++
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		case strings.HasSuffix(r.URL.Path, previewTestLatestPath):
			return apiResult(http.StatusNotFound, emptyString), nil
		case r.URL.RawQuery == listTestLargeQuery:
			return apiResult(http.StatusOK, listTestRows), nil
		case strings.HasSuffix(r.URL.Path, testV1):
			return apiResult(http.StatusOK, listTestEarlier), nil
		default:
			return nil, ErrSubscriptionPage
		}
	})}
	s, err := c.SelectRepository(ctx, anchorTag, testB, unsetID)
	if err != nil || s.ID != sampleID1 {
		t.Fatal(s, err)
	}
	if _, err = s.Release(ctx, emptyString, false); err == nil {
		t.Fatal(err)
	} else {
		var status *network.StatusError
		if !errors.As(err, &status) || status.Status != http.StatusNotFound {
			t.Fatal(err)
		}
	}
	page, err := s.Menu(ctx, previewFirstPage, ReleasesPageSize)
	if err != nil || parents != singleItem || len(page.Items) != wantCount2 || !page.Items[firstIndex].Prerelease || page.TrackingUpdated {
		t.Fatal(page, parents, err)
	}
	r, err := s.Release(ctx, testV1, false)
	if err != nil || r.RepositoryID != sampleID1 || !r.Prerelease {
		t.Fatal(r, err)
	}
	q := s.query(testV1)
	var list ReleaseListPage
	if _, ok := c.readRelease(ctx, q, emptyString); ok || c.loadCache(ctx, releasePageKey(q.cachePrefix, q.Owner, q.Repo, ReleasesPageSize, previewFirstPage), &list) {
		t.Fatal(r, list)
	}
	if err = s.Publish(ctx, r); err != nil {
		t.Fatal(err)
	}
	if cached, ok := c.readRelease(ctx, q, emptyString); !ok || cached.Tag != testV1 {
		t.Fatal(cached)
	}
	q.Tag = emptyString
	for _, mixed := range []bool{false, true} {
		q.includePrereleases = mixed
		if head, ok := c.readRelease(ctx, q, emptyString); ok {
			t.Fatal(head)
		}
	}
}

const readmePublicParent = `{"id":1,"full_name":"a/b","private":false,"default_branch":"dev"}`

func TestSearchReadmeParentScope(t *testing.T) {
	ctx := t.Context()
	parent := readmePublicParent
	var requests int
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		return apiResult(http.StatusOK, parent), nil
	})}
	s, err := c.SelectRepository(ctx, anchorTag, testB, unsetID)
	if err != nil {
		t.Fatal(err)
	}
	initial := s.ReadmeContext(ctx)
	r, err := c.ReadmeParent(initial, legacyRepoPath, sampleID1)
	if err != nil || requests != singleItem || r.DefaultBranch != testDev {
		t.Fatal(r, err, requests)
	}
	if _, err = c.ReadmeParent(ctx, legacyRepoPath, sampleID1); err != nil || requests != wantCount2 {
		t.Fatal(err, requests)
	}
	if _, err = c.ReadmeParent(initial, legacyRepoPath, sampleID2); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	s.parent.FetchedAt = time.Now().Add(-releaseCheckTTL)
	parent = jsonGetId1FullRaw
	if _, err = c.ReadmeParent(initial, legacyRepoPath, sampleID1); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
}

func TestSearchReadmeParentNeedsLiveProof(t *testing.T) {
	ctx := t.Context()
	c, _ := searchCacheClient(t, time.Minute)
	var requests int
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		return apiResult(http.StatusOK, jsonGetId1FullRaw), nil
	})
	s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil || s.CachedLatest == nil || requests != emptyCount {
		t.Fatal(s, err, requests)
	}
	if _, err = c.ReadmeParent(s.ReadmeContext(ctx), legacyRepoPath, sampleID1); !errors.Is(err, ErrSubscriptionIdentity) || requests != singleItem {
		t.Fatal(err, requests)
	}
}

func TestSearchConcurrentParentReads(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, ReleaseCacheTTL+time.Minute)
	var parents, latest atomic.Int32
	c.HTTP = doerFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == searchTestParent:
			parents.Add(singleItem)
			return apiResult(http.StatusOK, readmePublicParent), nil
		case strings.HasSuffix(r.URL.Path, previewTestLatestPath):
			latest.Add(singleItem)
			return apiResult(http.StatusOK, listTestLater), nil
		default:
			return nil, ErrSubscriptionPage
		}
	})
	s, err := c.SelectRepository(ctx, prior.Owner, prior.Repo, prior.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var work sync.WaitGroup
	work.Go(func() {
		<-start
		parent, err := c.ReadmeParent(s.ReadmeContext(ctx), legacyRepoPath, prior.RepositoryID)
		if err != nil || parent.ID != prior.RepositoryID {
			t.Error(parent, err)
		}
	})
	work.Go(func() {
		<-start
		r, err := s.Release(ctx, emptyString, false)
		if err != nil || r.Tag != testV2 {
			t.Error(r.Tag, err)
		}
	})
	close(start)
	work.Wait()
	if parents.Load() != singleItem || latest.Load() != singleItem {
		t.Fatal(parents.Load(), latest.Load())
	}
}

func TestSearchConflictAfterIndependentRead(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, time.Minute)
	parent := readmePublicParent
	var calls int
	c.HTTP = doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != searchTestParent {
			t.Fatal(r.URL)
		}
		return apiResult(http.StatusOK, parent), nil
	})
	s, err := c.SelectRepository(ctx, prior.Owner, prior.Repo, unsetID)
	if err != nil || s.CachedLatest == nil {
		t.Fatal(err, s)
	}
	parent = jsonGetId1FullRaw
	if _, err = c.ReadmeParent(ctx, legacyRepoPath, prior.RepositoryID); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	if _, err = s.Release(ctx, emptyString, false); !errors.Is(err, ErrSubscriptionIdentity) || s.Valid() || calls != wantCount2 {
		t.Fatal(err, calls)
	}
}

func TestSearchFallbackMenuLifetime(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var parents, latest, pages int
	c := Client{Store: db, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == searchTestParent:
			parents++
			return apiResult(http.StatusOK, readmePublicParent), nil
		case strings.HasSuffix(r.URL.Path, previewTestLatestPath):
			latest++
			return apiResult(http.StatusNotFound, emptyString), nil
		default:
			pages++
			return apiResult(http.StatusOK, listTestRows), nil
		}
	})}
	s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		_, page, err := s.LatestOrMenu(ctx)
		if err != nil || page == nil || len(page.Items) == emptyCount || latest != want || pages != want || parents != want {
			t.Fatal(err, page, parents, latest, pages)
		}
	}
	check(singleItem)
	check(singleItem)
	if err := c.InvalidateReleasePreview(ctx, anchorTag, testB); err != nil {
		t.Fatal(err)
	}
	check(wantCount2)
	old := *s.firstMenu.Load()
	old.FetchedAt = time.Now().Add(-pickerPageTTL)
	s.firstMenu.Store(&old)
	check(wantCount3)
}

func TestSearchSelectionRechecksIdentityAndAccount(t *testing.T) {
	ctx := t.Context()
	a := &mockAccount{}
	c := Client{Account: a}
	if _, err := c.SelectRepository(ctx, anchorTag, testB, sampleID2); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Release(ctx, emptyString, false)
	if err != nil || r.RepositoryID != sampleID1 {
		t.Fatal(r, err)
	}
	a.private = true
	if _, err = s.Release(ctx, testV1, false); !errors.Is(err, ErrSubscriptionIdentity) || s.Valid() {
		t.Fatal(err)
	}
	a.private = false
	s, err = c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil {
		t.Fatal(err)
	}
	a.generation.Add(singleItem)
	if _, err = c.ReadmeParent(s.ReadmeContext(ctx), legacyRepoPath, sampleID1); !errors.Is(err, auth.ErrChanged) {
		t.Fatal(err)
	}
	if _, err = s.Menu(ctx, previewFirstPage, ReleasesPageSize); !errors.Is(err, auth.ErrChanged) || s.Valid() {
		t.Fatal(err)
	}
}

func searchCacheClient(t *testing.T, age time.Duration) (*Client, Release) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	c := &Client{Store: db}
	r := Release{
		Owner: anchorTag, Repo: testB, ID: sampleID3, RepositoryID: sampleID1,
		Provider: sourceOfficialAPI, Tag: testV1, FetchedAt: time.Now().Add(-age),
	}
	if err := c.SaveRepositoryRelease(t.Context(), sampleID1, r, emptyString, false); err != nil {
		t.Fatal(err)
	}
	return c, r
}

func TestSearchMovedParentRevokesCachedSelection(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, time.Minute)
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != searchTestParent {
			t.Fatal(req.URL)
		}
		return apiResult(http.StatusMovedPermanently, emptyString), nil
	})
	s, err := c.SelectRepository(ctx, prior.Owner, prior.Repo, prior.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Release(ctx, emptyString, true); !errors.Is(err, ErrSubscriptionIdentity) || s.Valid() {
		t.Fatal(err, s.Valid())
	}
	if _, err = c.SelectRepository(ctx, prior.Owner, prior.Repo, prior.RepositoryID); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
}

func TestSearchMissingReleaseRevokesOnlyAffectedCache(t *testing.T) {
	for _, tag := range []string{emptyString, testV1} {
		ctx := t.Context()
		c, prior := searchCacheClient(t, time.Minute)
		id := prior.RepositoryID
		other := prior
		other.Tag, other.ID = testV2, sampleID2
		for _, r := range []Release{prior, other} {
			if err := c.SaveRepositoryRelease(ctx, id, r, r.Tag, false); err != nil {
				t.Fatal(err)
			}
		}
		c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == searchTestParent {
				return apiResult(http.StatusOK, jsonGetId1Full), nil
			}
			return apiResult(http.StatusNotFound, emptyString), nil
		})
		s, err := c.SelectRepository(ctx, prior.Owner, prior.Repo, id)
		if err != nil {
			t.Fatal(err)
		}
		var status *network.StatusError
		if _, err = s.Release(ctx, tag, true); !errors.As(err, &status) || status.Status != http.StatusNotFound {
			t.Fatal(err)
		}
		reopened := &Client{Store: c.Store}
		read := func(key string) bool {
			_, ok := reopened.CachedRepositoryRelease(ctx, prior.Owner, prior.Repo, id, key, false)
			return ok
		}
		if read(emptyString) || read(testV1) != (tag == emptyString) || !read(testV2) {
			t.Fatal(tag, read(emptyString), read(testV1), read(testV2))
		}
		if err := s.Publish(ctx, prior); err == nil {
			t.Fatal(prior)
		}
		// The persisted timestamp has no monotonic component. A lookup in
		// the same wall-clock tick must not resurrect the withdrawn release.
		var withdrawn time.Time
		if err := c.Store.Get(ctx, withdrawnReleaseKey(prior.Owner, prior.Repo, id, tag), &withdrawn); err != nil {
			t.Fatal(err)
		}
		prior.FetchedAt = withdrawn
		if err := s.Publish(ctx, prior); !errors.Is(err, ErrReleaseWithdrawn) {
			t.Fatal(err)
		}
		if !time.Now().After(withdrawn) {
			time.Sleep(time.Millisecond)
		}
		prior.FetchedAt = time.Now()
		if err := s.Publish(ctx, prior); err != nil || !read(emptyString) {
			t.Fatal(err)
		}
	}
}

func TestSearchStaleReleaseRequiresTransientFailure(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, ReleaseCacheTTL+time.Minute)
	status, detail := http.StatusServiceUnavailable, http.StatusOK
	parents, requests := emptyCount, emptyCount
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == searchTestParent {
			parents++
			return apiResult(status, jsonGetId1Full), nil
		}
		requests++
		return apiResult(detail, listTestLater), nil
	})
	load := func(refresh bool) (Release, error) {
		s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
		if err != nil {
			return Release{}, err
		}
		if s.CachedLatest != nil {
			t.Fatal(s.CachedLatest)
		}
		return s.Release(ctx, emptyString, refresh)
	}
	if r, err := load(false); err != nil || !r.Cached || r.FreshForUse() || !r.FetchedAt.Equal(prior.FetchedAt) || parents != singleItem || requests != emptyCount {
		t.Fatal(r, err, parents, requests)
	}
	status, detail = http.StatusOK, http.StatusBadGateway
	if r, err := load(false); err != nil || !r.Cached || r.ID != prior.ID || requests != singleItem {
		t.Fatal(r, err, requests)
	}
	if r, err := load(true); err == nil || !r.Cached || r.ID != prior.ID || requests != wantCount2 {
		t.Fatal(r, err, requests)
	}
	detail = http.StatusOK
	if r, err := load(false); err != nil || r.Cached || r.ID != sampleID2 {
		t.Fatal(r, err)
	}
	if saved, ok := c.CachedRepositoryRelease(ctx, anchorTag, testB, sampleID1, emptyString, false); !ok || !saved.FetchedAt.Equal(prior.FetchedAt) {
		t.Fatal(saved)
	}
	for _, detail = range []int{http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden} {
		var failure *network.StatusError
		if r, err := load(false); !errors.As(err, &failure) || failure.Status != detail || r.Cached {
			t.Fatal(r, err, detail)
		}
	}
}

func TestSearchCachedSelectionRechecksBeforeNetwork(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, time.Minute)
	parent := jsonGetId1Full
	calls := emptyCount
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Path != searchTestParent {
			t.Fatal(req.URL)
		}
		return apiResult(http.StatusOK, parent), nil
	})
	s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil {
		t.Fatal(err)
	}
	if s.CachedLatest == nil || !s.CachedLatest.Cached || s.CachedLatest.ID != prior.ID || calls != emptyCount {
		t.Fatal(s.CachedLatest, calls)
	}
	if hit, err := s.Release(ctx, emptyString, false); err != nil || !hit.Cached || !hit.FreshForUse() || calls != emptyCount {
		t.Fatal(hit, err, calls)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Release(canceled, emptyString, false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	parent = jsonGetId1FullRaw
	if _, err := s.Menu(ctx, previewFirstPage, ReleasesPageSize); !errors.Is(err, ErrSubscriptionIdentity) || calls != singleItem || s.Valid() {
		t.Fatal(err, calls)
	}
	if err := s.Publish(ctx, prior); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	if _, ok := c.CachedRepositoryRelease(ctx, anchorTag, testB, sampleID1, emptyString, false); ok {
		t.Fatal(prior)
	}
	if _, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1); !errors.Is(err, ErrSubscriptionIdentity) || calls != wantCount2 {
		t.Fatal(err, calls)
	}
}

func TestSearchCachedSelectionRejectsChangedAccount(t *testing.T) {
	ctx := t.Context()
	c, _ := searchCacheClient(t, time.Minute)
	a := &mockAccount{}
	c.Account = a
	s, err := c.SelectRepository(ctx, anchorTag, testB, sampleID1)
	if err != nil {
		t.Fatal(err)
	}
	a.generation.Add(singleItem)
	if _, err := s.Release(ctx, emptyString, false); !errors.Is(err, auth.ErrChanged) {
		t.Fatal(err)
	}
}

func TestLookupRepositoryReleaseTagUsesSingleCheck(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	parents, details := emptyCount, emptyCount
	status := http.StatusOK
	c := &Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == searchTestParent:
			parents++
			return apiResult(status, jsonGetId1Full), nil
		case strings.HasSuffix(req.URL.Path, testV1):
			details++
			return apiResult(http.StatusOK, listTestEarlier), nil
		default:
			t.Fatal(req.URL)
			return nil, ErrSubscriptionPage
		}
	})}
	q := Query{Owner: anchorTag, Repo: testB, Tag: testV1}
	if live, err := c.LookupRepositoryRelease(ctx, q, sampleID1, false); err != nil || live.Cached || live.RepositoryID != sampleID1 || !live.Prerelease {
		t.Fatal(live, err)
	}
	if hit, err := c.LookupRepositoryRelease(ctx, q, sampleID1, false); err != nil || !hit.Cached || parents != singleItem || details != singleItem {
		t.Fatal(hit, err, parents, details)
	}
	status = http.StatusServiceUnavailable
	if hit, err := c.LookupRepositoryRelease(ctx, q, sampleID1, true); err == nil || !hit.Cached || parents != wantCount2 || details != singleItem {
		t.Fatal(hit, err, parents, details)
	}
	if _, ok := c.CachedRepositoryRelease(ctx, anchorTag, testB, sampleID1, emptyString, false); ok {
		t.Fatal(q)
	}
	status = http.StatusOK
	if hit, err := c.LookupRepositoryRelease(ctx, q, sampleID2, false); !errors.Is(err, ErrSubscriptionIdentity) || hit.Cached || details != singleItem {
		t.Fatal(hit, err, details)
	}
}

func TestSearchConflictOvertakesVerification(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, ReleaseCacheTTL+time.Minute)
	var parents, latest atomic.Int32
	started, resume := make(chan struct{}), make(chan struct{})
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == searchTestParent {
			if parents.Add(singleItem) == singleItem {
				close(started)
				select {
				case <-resume:
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
				return apiResult(http.StatusOK, readmePublicParent), nil
			}
			return apiResult(http.StatusOK, jsonGetId1FullRaw), nil
		}
		latest.Add(singleItem)
		return apiResult(http.StatusOK, listTestLater), nil
	})
	s, err := c.SelectRepository(ctx, r.Owner, r.Repo, r.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, singleItem)
	go func() { _, err := s.Release(ctx, emptyString, false); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	}
	_, conflict := c.ReadmeParent(ctx, legacyRepoPath, r.RepositoryID)
	close(resume)
	err = <-done
	if !errors.Is(conflict, ErrSubscriptionIdentity) || !errors.Is(err, ErrSubscriptionIdentity) || latest.Load() != emptyCount ||
		!errors.Is(c.CheckRepositoryIdentity(ctx, r.Owner, r.Repo, r.RepositoryID), ErrSubscriptionIdentity) {
		t.Fatal(conflict, err, latest.Load())
	}
}

func TestSearchConflictNewCheckRestoresAccess(t *testing.T) {
	for _, menu := range []bool{true, false} {
		ctx := t.Context()
		c, r := searchCacheClient(t, time.Minute)
		parent := jsonGetId1FullRaw
		var parents int
		c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == searchTestParent {
				parents++
				return apiResult(http.StatusOK, parent), nil
			}
			if menu {
				return apiResult(http.StatusOK, listTestRows), nil
			}
			return apiResult(http.StatusOK, listTestLater), nil
		})
		old, err := c.SelectRepository(ctx, r.Owner, r.Repo, r.RepositoryID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.ReadmeParent(ctx, legacyRepoPath, r.RepositoryID); !errors.Is(err, ErrSubscriptionIdentity) {
			t.Fatal(err)
		}
		parent = readmePublicParent
		if menu {
			_, err = c.RepositoryMenuReleases(ctx, r.Owner, r.Repo, r.RepositoryID, previewFirstPage, ReleasesPageSize)
		} else {
			_, err = c.LookupRepositoryRelease(ctx, Query{Owner: r.Owner, Repo: r.Repo}, r.RepositoryID, true)
		}
		if err != nil || parents != wantCount2 || c.CheckRepositoryIdentity(ctx, r.Owner, r.Repo, r.RepositoryID) != nil {
			t.Fatal(menu, err, parents)
		}
		if _, err = old.Release(ctx, emptyString, false); !errors.Is(err, ErrSubscriptionIdentity) || parents != wantCount2 {
			t.Fatal(err, parents)
		}
	}
}
