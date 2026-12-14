package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestParse(t *testing.T) {
	for _, input := range []string{testOwnerRepo, urlGithubComOwnerRepo, urlGithubComOwnerRepoIssues, urlGithubComOwnerRepoReleasesLatest, urlGithubComOwnerRepoReleasesTagReleaseV1} {
		q, err := Parse(input)
		if err != nil || q.Owner != testOwner || q.Repo != testRepo {
			t.Fatalf(msgParse, input, q, err)
		}
	}
	input := fixtureParse
	q, err := Parse(input)
	if err != nil || q.AssetURL != input || q.Tag != emptyString {
		t.Fatalf(msgOpaqueIdentityLost, q, err)
	}
	for _, input := range []string{urlEvilTestOwnerRepo, urlGithubComOwnerRepo + "/unknown", urlUserGithubComAB, testOwner2} {
		if _, err := Parse(input); err == nil {
			t.Fatalf(msgAccepted, input)
		}
	}
}

func TestParseRepositoryPages(t *testing.T) {
	const base = "https://github.com/gelenmedya/rustyfiles"
	for _, path := range []string{
		"/issues", "/issues/", "/issues/42#issuecomment-17", "/issues?q=is%3Aopen+label%3Abug",
		"/pull/3/files", "/pulls", "/tree/main/src", "/blob/main/README.md?plain=1#L5",
		"/commit/abc", "/commits/main", "/discussions/9", "/actions/runs/1", "/wiki/Home",
		"/compare/a...b", "/tags", "?tab=readme-ov-file#install",
	} {
		got, err := Parse(base + path)
		if err != nil || got != (Query{Owner: "gelenmedya", Repo: "rustyfiles"}) {
			t.Errorf("%s: %+v %v", path, got, err)
		}
	}
	for _, input := range []string{
		"gelenmedya/rustyfiles/issues", "http://github.com/o/r/issues", "https://github.com.invalid/o/r/issues",
		"https://user@github.com/o/r/issues", "https://github.com/o/../issues",
		base + "/releases/download/v1/a.zip?raw=true", base + "/releases/tag", base + "/unknown?x=1",
	} {
		if got, err := Parse(input); err == nil {
			t.Errorf("accepted %q as %+v", input, got)
		}
	}
	if got, err := Parse(base + "/releases/tag/release/v1"); err != nil || got.Tag != "release/v1" || got.AssetURL != "" {
		t.Fatal(got, err)
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (brokenBody) Close() error             { return nil }

func TestTimeoutAndBodyFailureUseCacheButCancellationDoesNot(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	key := testReleaseHttpsApiGithubComReposABReleasesLatest
	if err = db.Put(context.Background(), key, Release{Tag: testV1, FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	c := Client{Store: db, timeout: 20 * time.Millisecond, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	r, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB})
	if err != nil || !r.Cached || r.Tag != testV1 {
		t.Fatalf(msgTimeoutCache, r, err)
	}
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: brokenBody{}, Header: make(http.Header)}, nil
	})
	r, err = c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB})
	if err != nil || !r.Cached {
		t.Fatalf(msgBodyFailureCache, r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) { return nil, req.Context().Err() })
	if _, err = c.Fetch(ctx, Query{Owner: anchorTag, Repo: testB}); !errors.Is(err, context.Canceled) {
		t.Fatalf(msgUserCancellationHidden, err)
	}
}

func TestOfflineCacheChecksReleaseIdentity(t *testing.T) {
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
	c := Client{Store: db, HTTP: doerFunc(func(*http.Request) (*http.Response, error) {
		return nil, network.ErrBudget
	})}
	q := Query{Owner: testOld, Repo: testProject, Tag: testV1}
	key := releaseKey(q)
	bad := Release{Tag: testV1, Provider: sourceOfficialAPI, Assets: []Asset{{URL: urlGithubComNewProjectReleasesDownloadV1File}}}
	if err := db.Put(ctx, key, bad); err != nil {
		t.Fatal(err)
	}
	if r, err := c.Fetch(ctx, q); !errors.Is(err, network.ErrBudget) {
		t.Fatalf(msgMismatchedAssetReturnedOffline, r, err)
	}
	web := Release{Tag: testV1, Provider: sourceOfficialWeb, Assets: []Asset{{URL: urlGithubComOldProjectReleasesDownloadV1File, Size: -1}}}
	if err := db.Put(ctx, key+webCacheSuffix, web); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []Release{
		bad, {Tag: testV2}, {Tag: testV1, Owner: testNew, Repo: testProject},
		{Tag: testV1, Provider: sourceOfficialAPI, Assets: web.Assets},
		{Tag: testV1, Assets: []Asset{{URL: urlGithubComOldProjectReleasesDownloadV2File}}},
	} {
		invalid.FetchedAt = time.Now()
		if err := db.Put(ctx, key, invalid); err != nil {
			t.Fatal(err)
		}
		r, err := c.Fetch(ctx, q)
		if err != nil || !r.Cached || r.Provider != web.Provider || len(r.Assets) != 1 || r.Assets[0] != web.Assets[0] {
			t.Fatalf(msgValidWebCacheLost, r, err)
		}
	}
}

type rewriteClient struct {
	url  string
	http *http.Client
}

func (c rewriteClient) Do(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	target, parseErr := req.URL.Parse(c.url)
	if parseErr != nil {
		return nil, parseErr
	}
	target.Path = req.URL.Path
	copy.URL = target
	return c.http.Do(copy)
}

func TestOfficialDigestAndAccessFailure(t *testing.T) {
	status := 200
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerAccept) != githubMediaType {
			t.Error(msgAcceptMissing)
		}
		w.WriteHeader(status)
		if status == 200 {
			if _, err := w.Write([]byte(fixtureOfficialDigestAndAccessFailure)); err != nil {
				t.Error(err)
			}
		}
	}))
	defer server.Close()
	c := Client{HTTP: rewriteClient{server.URL, server.Client()}}
	r, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB})
	if err != nil || len(r.Assets) != 1 || r.Assets[0].SHA256() == emptyString {
		t.Fatalf(msgOfficialDigestAndAccessFailure, r, err)
	}
	status = 429
	if _, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB}); err == nil {
		t.Fatal(msgRateLimitBecameASuccessfulRelease)
	}
}

func TestAPIConditionalRequestAndProviderCachesStaySeparate(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	q := Query{Owner: anchorTag, Repo: testB}
	key := releaseCachePrefix + apiEndpoint(q)
	if err := db.Put(context.Background(), key, Release{ID: 1, Tag: testV1, Provider: sourceOfficialAPI, ETag: quotedVersion1, FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(context.Background(), key+webCacheSuffix, Release{Tag: testV0, Provider: sourceOfficialWeb}); err != nil {
		t.Fatal(err)
	}
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get(headerIfNoneMatch) != quotedVersion1 {
			t.Fatal(msgConditionalRequestMissing)
		}
		return &http.Response{StatusCode: 304, Body: io.NopCloser(strings.NewReader(emptyString)), Header: make(http.Header)}, nil
	})}
	r, err := c.Fetch(context.Background(), q)
	if err != nil || r.Tag != testV1 || r.Cached || r.Provider != sourceOfficialAPI {
		t.Fatalf(msg304LostMetadata, r, err)
	}
	var page Release
	if err := db.Get(context.Background(), key+webCacheSuffix, &page); err != nil || page.Tag != testV0 {
		t.Fatal(msgAPICacheOverwrotePageCache)
	}
}
