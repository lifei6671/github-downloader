package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	trackedReleaseStable  = `{"id":1,"tag_name":"v1.0.0","published_at":"2026-01-01T00:00:00Z"}`
	trackedReleasePreview = `{"id":2,"tag_name":"v1.1.0-rc.1","published_at":"2026-02-01T00:00:00Z","prerelease":true,"body":"Changes","assets":[{"id":42,"browser_download_url":"https://github.com/o/r/releases/download/v1.1.0-rc.1/app.zip","size":50}]}`
	trackedReleaseDraft   = `{"tag_name":"draft","draft":true,"published_at":"2026-03-01T00:00:00Z"}`
)

func apiResult(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestTrackedPrereleaseUsesSeparateValidatedSnapshot(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	list := openBracket + trackedReleaseDraft + linkSeparator + trackedReleasePreview + linkSeparator + trackedReleaseStable + closeBracket
	var seenValidator string
	client := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case pathReposORReleasesLatest:
			return apiResult(http.StatusOK, trackedReleaseStable), nil
		case pathReposORReleases:
			seenValidator = req.Header.Get(headerIfNoneMatch)
			if list == emptyString {
				return apiResult(http.StatusNotModified, emptyString), nil
			}
			response := apiResult(http.StatusOK, list)
			response.Header.Set(headerETag, sampleListTag)
			return response, nil
		default:
			return nil, errors.New(sampleUnexpectedRequest)
		}
	})}
	if _, err := client.Latest(ctx, sampleO, sampleR, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := client.CachedLatest(ctx, sampleO, sampleR, true); ok {
		t.Fatal(msgStableSnapshotLeakedIntoPreviewTracking)
	}
	first, err := client.Latest(ctx, sampleO, sampleR, true)
	if err != nil || first.ID != sampleID2 || !first.Prerelease || first.Body != sampleChanges || len(first.Assets) != singleItem || seenValidator != emptyString {
		t.Fatal(first, err, seenValidator)
	}
	list = emptyString
	next, err := client.Latest(ctx, sampleO, sampleR, true)
	if err != nil || seenValidator != sampleListTag || next.ID != sampleID2 || next.Cached {
		t.Fatal(next, err, seenValidator)
	}
	for _, invalid := range []string{sampleEmptyArray, openBracket + trackedReleaseDraft + closeBracket, openBracket + strings.Replace(trackedReleasePreview, pathOR, pathOtherRepo, sampleCount1) + closeBracket} {
		list = invalid
		if _, err := client.Latest(ctx, sampleO, sampleR, true); err == nil {
			t.Fatal(msgAcceptedInvalidReleaseList, list)
		}
	}
	for include, want := range map[bool]int64{false: sampleCount1, true: sampleCount2} {
		if r, ok := client.CachedLatest(ctx, sampleO, sampleR, include); !ok || r.ID != want {
			t.Fatal(include, r, ok)
		}
	}
}

func TestReleaseCacheIsolatedAfterPathReuse(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	q := Query{Owner: testOld2, Repo: testTool}
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		body := fixtureReleaseCacheIsolatedAfterPathReuse
		if req.URL.RawQuery != emptyString {
			body = openBracket + body + closeBracket
		}
		res := apiResult(http.StatusOK, body)
		res.Header.Set(headerETag, quotedOld)
		return res, nil
	})}
	if _, err := c.Fetch(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListReleases(ctx, q.Owner, q.Repo, sampleCount1); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(ctx, releaseKey(q)+webCacheSuffix, Release{Tag: testOld, Provider: sourceOfficialWeb}); err != nil {
		t.Fatal(err)
	}
	if err := db.BindReleaseCache(ctx, testOldTool, sampleCount80); err != nil {
		t.Fatal(err)
	}
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get(headerIfNoneMatch) != emptyString {
			t.Error(msgOldRepositoryValidatorReused)
		}
		return nil, network.ErrBudget
	})
	if _, ok := c.CachedLatest(ctx, q.Owner, q.Repo, false); ok {
		t.Fatal(msgReusedCachedLatest)
	}
	if _, err := c.Fetch(ctx, q); !errors.Is(err, network.ErrBudget) {
		t.Fatalf(msgReusedOldRESTOrWebCache, err)
	}
	if _, err := c.ListReleases(ctx, q.Owner, q.Repo, sampleCount1); !errors.Is(err, network.ErrBudget) {
		t.Fatalf(msgReusedOldReleaseList, err)
	}
	c.HTTP = doerFunc(func(*http.Request) (*http.Response, error) {
		return apiResult(http.StatusOK, fixtureReleaseCacheIsolatedAfterPathReuse2), nil
	})
	if _, err := c.Latest(ctx, q.Owner, q.Repo, false); err != nil {
		t.Fatal(err)
	}
	if r, ok := c.CachedLatest(ctx, testOld, testTool2, false); !ok || r.ID != sampleID2 {
		t.Fatalf(msgNewScopedReleaseMissing, r)
	}
}

func TestLatestTagIsSameRepoAndLightweight(t *testing.T) {
	for _, tc := range []struct {
		location string
		status   int
		expect   string
		calls    int
	}{
		{urlGithubComFooBarReleasesTagV1Test, http.StatusFound, testV1Test, sampleCount1},
		{testTagV2, http.StatusMethodNotAllowed, testV2, sampleCount2},
		{testFooBarReleasesTagV3, http.StatusOK, testV3, sampleCount2},
		{urlExampleComFooBarReleasesTagV1, http.StatusFound, emptyString, sampleCount1},
		{testFooOtherReleasesTagV1, http.StatusFound, emptyString, sampleCount1},
		{testFooBarReleases, http.StatusFound, emptyString, sampleCount1},
		{testLogin, http.StatusFound, emptyString, sampleCount1},
		{emptyString, http.StatusForbidden, emptyString, sampleCount1},
		{emptyString, http.StatusTooManyRequests, emptyString, sampleCount1},
		{emptyString, http.StatusNotFound, emptyString, sampleCount1},
	} {
		calls := sampleCount0
		c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Host != githubHost || req.URL.Path != testFooBarReleasesLatest || (calls == wantCount1 && req.Method != http.MethodHead) || (calls > wantCount1 && req.Method != http.MethodGet) {
				t.Fatalf(msgWrongRequest, req.Method, req.URL)
			}
			code := tc.status
			if calls > wantCount1 {
				code = http.StatusFound
			}
			res := apiResult(code, emptyString)
			res.Header.Set(headerLocation, tc.location)
			return res, nil
		})}
		tag, err := c.CheckLatest(context.Background(), testFoo, testBar)
		if tag != tc.expect || (err == nil) != (tag != emptyString) || calls != tc.calls {
			t.Fatalf(msgTagErrCalls, tc, tag, err, calls)
		}
	}
}

func TestRepositoryConditionalAndIdentity(t *testing.T) {
	ctx := context.Background()
	calls := sampleCount0
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != urlApiGithubComReposFooBar {
			t.Fatal(req.URL)
		}
		switch calls {
		case sampleCount1:
			res := apiResult(http.StatusOK, fixtureRepositoryConditionalAndIdentity)
			res.Header.Set(headerETag, testV1)
			return res, nil
		case sampleCount2:
			if req.Header.Get(headerIfNoneMatch) != testV1 {
				t.Fatal(msgMissingValidator)
			}
			return apiResult(http.StatusNotModified, emptyString), nil
		default:
			return apiResult(http.StatusOK, fixtureRepositoryConditionalAndIdentity2), nil
		}
	})}
	r, err := c.Repository(ctx, testFoo, testBar)
	if err != nil || r.ID != sampleID123 || r.DefaultBranch != testDev || r.Stars == nil || *r.Stars != wantCount0 || r.Language != testGo || r.FetchedAt.IsZero() {
		t.Fatalf(msgOfficialDigestAndAccessFailure, r, err)
	}
	r, err = c.RepositoryIfChanged(ctx, testFoo, testBar, r)
	if err != nil || r.ID != sampleID123 {
		t.Fatalf(msg304, r, err)
	}
	if _, err = c.RepositoryIfChanged(ctx, testFoo, testBar, r); err == nil {
		t.Fatal(msgUnverifiedRepositoryIdentity)
	}
}

func TestLibraryReusesForegroundMetadataAndNoStaleConfirmation(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx := context.Background()
	calls := sampleCount0
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case sampleCount1:
			resp := apiResult(http.StatusOK, fixtureLibraryReusesForegroundMetadataAndNoStaleConfirmation)
			resp.Header.Set(headerETag, tagSegment)
			return resp, nil
		case sampleCount2:
			if req.Header.Get(headerIfNoneMatch) != tagSegment {
				t.Fatal(msgCaseInsensitiveCacheNotReused)
			}
			return apiResult(http.StatusNotModified, emptyString), nil
		case sampleCount4:
			return apiResult(http.StatusTooManyRequests, emptyString), nil
		default:
			return nil, network.ErrBudget
		}
	})}
	first, err := c.Fetch(ctx, Query{Owner: testOwner3, Repo: testRepo2})
	if err != nil || first.Owner != testOwner3 || first.Repo != testRepo2 || first.ID != sampleID44 || first.PublishedAt.IsZero() || first.Body != testReleaseNotes {
		t.Fatalf(msgOfficialDigestAndAccessFailure, first, err)
	}
	cached, ok := c.CachedLatest(ctx, testOwner, testRepo, false)
	if !ok || !cached.Cached || cached.ID != sampleID44 || calls != wantCount1 {
		t.Fatalf(msgCached, cached)
	}
	latest, err := c.Latest(ctx, testOwner, testRepo, false)
	if err != nil || latest.Cached || latest.ID != sampleID44 {
		t.Fatalf(msgLatest, latest, err)
	}
	if _, err = c.Latest(ctx, testOwner, testRepo, false); !errors.Is(err, network.ErrBudget) || calls != wantCount3 {
		t.Fatalf(msgBudgetDenialBecameSuccessfulCheckCalls, err, calls)
	}
	cached, err = c.Fetch(ctx, Query{Owner: testOwner, Repo: testRepo})
	if err != nil || !cached.Cached || calls != wantCount4 {
		t.Fatalf(msgRateLimitTriggeredHTMLFallbackCalls, err, calls)
	}
}

func TestReleasePageCachesSummariesAndRejectsCrossRepositoryAssets(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	ctx := context.Background()
	calls := sampleCount0
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Query().Get(testPage) != test2 || req.URL.Query().Get(testPerPage) != test20 {
			t.Fatal(req.URL)
		}
		return apiResult(http.StatusOK, fixtureReleasePageCachesSummariesAndRejectsCrossRepositoryAssets), nil
	})}
	for i := firstIndex; i < wantCount2; i++ {
		items, err := c.ListReleases(ctx, anchorTag, testB, sampleCount2)
		if err != nil || len(items) != wantCount2 || items[firstIndex].Tag != testTestV1 || !items[firstIndex].Prerelease || items[firstIndex].Body != emptyString || calls != wantCount1 {
			t.Fatalf(msgPageCalls, items, err, calls)
		}
	}
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		return apiResult(http.StatusOK, fixtureReleasePageCachesSummariesAndRejectsCrossRepositoryAssets2), nil
	})
	if _, err := c.Latest(ctx, anchorTag, testB, false); err == nil {
		t.Fatal(msgCrossRepositoryAssetAccepted)
	}
}

func TestBackgroundWaiterCanCancelWithoutStoppingForeground(t *testing.T) {
	started := make(chan struct{})
	finish := make(chan struct{})
	calls := sampleCount0
	ctx := context.Background()
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls != wantCount1 {
			t.Error(msgDuplicateMetadataRequest)
			return nil, errors.New(testDuplicate)
		}
		close(started)
		select {
		case <-finish:
			return apiResult(http.StatusOK, fixtureBackgroundWaiterCanCancelWithoutStoppingForeground), nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})}
	done := make(chan error, signalBuffer)
	go func() { _, err := c.Fetch(ctx, Query{Owner: testOwner3, Repo: testNAME}); done <- err }()
	<-started
	bg, cancel := context.WithTimeout(ctx, testMilliseconds10*time.Millisecond)
	defer cancel()
	_, err := c.Latest(bg, testOwner, testName, false)
	close(finish)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := <-done; err != nil || calls != wantCount1 {
		t.Fatalf(msgForegroundCanceledCalls, err, calls)
	}
}

func waitForJoinedRelease(t *testing.T, c *Client, q Query) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		call := c.pending[releaseKey(q)]
		both := call != nil && call.waiters == wantCount2
		c.mu.Unlock()
		if both {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal(msgForegroundDidNotJoin)
}

func TestJoinedForegroundOnlyRetriesLocalBackgroundLimit(t *testing.T) {
	for _, tc := range []struct {
		name      string
		limit     error
		wantCalls int
	}{
		{testBackgroundAllowance, errors.Join(network.ErrBudget, network.ErrBackgroundBudget), sampleCount2},
		{testHostCooldown, network.ErrBudget, sampleCount1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started, finish := make(chan struct{}), make(chan struct{})
			calls := sampleCount0
			c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls == wantCount1 {
					close(started)
					select {
					case <-finish:
						return nil, tc.limit
					case <-req.Context().Done():
						return nil, req.Context().Err()
					}
				}
				return apiResult(http.StatusOK, fixtureBackgroundWaiterCanCancelWithoutStoppingForeground), nil
			})}
			bg, front := make(chan error, signalBuffer), make(chan error, signalBuffer)
			q := Query{Owner: anchorTag, Repo: testB}
			go func() { _, err := c.Latest(t.Context(), q.Owner, q.Repo, false); bg <- err }()
			<-started
			go func() { _, err := c.Fetch(t.Context(), q); front <- err }()
			waitForJoinedRelease(t, &c, q)
			close(finish)
			if err := <-bg; !errors.Is(err, network.ErrBudget) {
				t.Fatal(msgBackgroundEscapedLimit, err)
			}
			err := <-front
			if calls != tc.wantCalls || tc.wantCalls == wantCount2 && err != nil || tc.wantCalls == wantCount1 && !errors.Is(err, network.ErrBudget) {
				t.Fatalf(msgCallsForeground, calls, err)
			}
		})
	}
}

func TestStoppingManualBatchDoesNotAbortJoinedForeground(t *testing.T) {
	started := make(chan struct{})
	finish := make(chan struct{})
	calls := sampleCount0
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls != wantCount1 {
			return nil, errors.New(testIssuedSecondRequest)
		}
		close(started)
		select {
		case <-finish:
			return apiResult(http.StatusOK, fixtureBackgroundWaiterCanCancelWithoutStoppingForeground), nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manual := make(chan error, signalBuffer)
	go func() { _, err := c.Latest(ctx, anchorTag, testB, false); manual <- err }()
	<-started
	q := Query{Owner: anchorTag, Repo: testB}
	front := make(chan error, signalBuffer)
	go func() { _, err := c.Fetch(context.Background(), q); front <- err }()
	waitForJoinedRelease(t, &c, q)
	cancel()
	if err := <-manual; !errors.Is(err, context.Canceled) {
		t.Fatalf(msgManualStop, err)
	}
	close(finish)
	if err := <-front; err != nil || calls != wantCount1 {
		t.Fatalf(msgSharedResultLostCalls, err, calls)
	}
}

const (
	msgAcceptedInvalidReleaseList              = "accepted invalid release list"
	msgStableSnapshotLeakedIntoPreviewTracking = "stable snapshot leaked into preview tracking"
	pathOR                                     = "/o/r/"
	pathOtherRepo                              = "/other/repo/"
	pathReposORReleases                        = "/repos/o/r/releases"
	pathReposORReleasesLatest                  = "/repos/o/r/releases/latest"
	sampleChanges                              = "Changes"
	sampleListTag                              = "list-tag"
	sampleO                                    = "o"
	sampleR                                    = "r"
	sampleUnexpectedRequest                    = "unexpected request"
)
