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

const repositoryPageBase = "https://github.com/gelenmedya/rustyfiles"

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
	for _, input := range []string{urlEvilTestOwnerRepo, urlGithubComOwnerRepo + pathUnknown, urlUserGithubComAB, testOwner2} {
		if _, err := Parse(input); err == nil {
			t.Fatalf(msgAccepted, input)
		}
	}
}

func TestParseRepositoryPages(t *testing.T) {
	for _, path := range []string{
		pathIssues, pathIssuesPrefix, pathIssues42Issuecomment17, pathIssuesQIs3AopenLabel,
		pathPull3Files, pathPulls, pathTreeMainSrc, pathBlobMainREADMEMdPlain1,
		pathCommitAbc, pathCommitsMain, pathDiscussions9, pathActionsRuns1, pathWikiHome,
		pathCompareAB, pathTagsGithub, sampleTabReadmeOvFileInstall,
	} {
		got, err := Parse(repositoryPageBase + path)
		if err != nil || got != (Query{Owner: sampleGelenmedya, Repo: sampleRustyfiles}) {
			t.Errorf(msgParse, path, got, err)
		}
	}
	for _, input := range []string{
		sampleGelenmedyaRustyfilesIssues, urlGithubComORIssues, urlGithubComInvalidORIssues,
		urlUserGithubComORIssues, urlGithubComOIssues,
		repositoryPageBase + pathReleasesDownloadV1AZipRaw, repositoryPageBase + pathReleasesTag, repositoryPageBase + pathUnknownX1,
	} {
		if got, err := Parse(input); err == nil {
			t.Errorf(msgAcceptedQAsV, input, got)
		}
	}
	if got, err := Parse(repositoryPageBase + pathReleasesTagReleaseV1); err != nil || got.Tag != sampleReleaseV1 || got.AssetURL != emptyString {
		t.Fatal(got, err)
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return sampleCount0, io.ErrUnexpectedEOF }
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
	c := Client{Store: db, timeout: testMilliseconds20 * time.Millisecond, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	r, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB})
	if err != nil || !r.Cached || r.Tag != testV1 {
		t.Fatalf(msgTimeoutCache, r, err)
	}
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: brokenBody{}, Header: make(http.Header)}, nil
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
	web := Release{Tag: testV1, Provider: sourceOfficialWeb, Assets: []Asset{{URL: urlGithubComOldProjectReleasesDownloadV1File, Size: -unitStep}}}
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
		if err != nil || !r.Cached || r.Provider != web.Provider || len(r.Assets) != singleItem || r.Assets[firstIndex] != web.Assets[firstIndex] {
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
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerAccept) != githubMediaType {
			t.Error(msgAcceptMissing)
		}
		w.WriteHeader(status)
		if status == http.StatusOK {
			if _, err := w.Write([]byte(fixtureOfficialDigestAndAccessFailure)); err != nil {
				t.Error(err)
			}
		}
	}))
	defer server.Close()
	c := Client{HTTP: rewriteClient{server.URL, server.Client()}}
	r, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB})
	if err != nil || len(r.Assets) != singleItem || r.Assets[firstIndex].SHA256() == emptyString {
		t.Fatalf(msgOfficialDigestAndAccessFailure, r, err)
	}
	status = http.StatusTooManyRequests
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
	if err := db.Put(context.Background(), key, Release{ID: sampleID1, Tag: testV1, Provider: sourceOfficialAPI, ETag: quotedVersion1, FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(context.Background(), key+webCacheSuffix, Release{Tag: testV0, Provider: sourceOfficialWeb}); err != nil {
		t.Fatal(err)
	}
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get(headerIfNoneMatch) != quotedVersion1 {
			t.Fatal(msgConditionalRequestMissing)
		}
		return &http.Response{StatusCode: http.StatusNotModified, Body: io.NopCloser(strings.NewReader(emptyString)), Header: make(http.Header)}, nil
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

const (
	msgAcceptedQAsV                  = "accepted %q as %+v"
	pathActionsRuns1                 = "/actions/runs/1"
	pathBlobMainREADMEMdPlain1       = "/blob/main/README.md?plain=1#L5"
	pathCommitAbc                    = "/commit/abc"
	pathCommitsMain                  = "/commits/main"
	pathCompareAB                    = "/compare/a...b"
	pathDiscussions9                 = "/discussions/9"
	pathIssues                       = "/issues"
	pathIssues42Issuecomment17       = "/issues/42#issuecomment-17"
	pathIssuesPrefix                 = "/issues/"
	pathIssuesQIs3AopenLabel         = "/issues?q=is%3Aopen+label%3Abug"
	pathPull3Files                   = "/pull/3/files"
	pathPulls                        = "/pulls"
	pathReleasesDownloadV1AZipRaw    = "/releases/download/v1/a.zip?raw=true"
	pathReleasesTag                  = "/releases/tag"
	pathReleasesTagReleaseV1         = "/releases/tag/release/v1"
	pathTagsGithub                   = "/tags"
	pathTreeMainSrc                  = "/tree/main/src"
	pathUnknown                      = "/unknown"
	pathUnknownX1                    = "/unknown?x=1"
	pathWikiHome                     = "/wiki/Home"
	sampleGelenmedya                 = "gelenmedya"
	sampleGelenmedyaRustyfilesIssues = "gelenmedya/rustyfiles/issues"
	sampleReleaseV1                  = "release/v1"
	sampleRustyfiles                 = "rustyfiles"
	sampleTabReadmeOvFileInstall     = "?tab=readme-ov-file#install"
	urlGithubComInvalidORIssues      = "https://github.com.invalid/o/r/issues"
	urlGithubComOIssues              = "https://github.com/o/../issues"
	urlGithubComORIssues             = "http://github.com/o/r/issues"
	urlUserGithubComORIssues         = "https://user@github.com/o/r/issues"
)
