// Package github resolves public Release links and official asset metadata.
package github

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type Query struct {
	Owner              string
	Repo               string
	Tag                string
	AssetURL           string
	cachePrefix        string
	includePrereleases bool
}

var namePattern = regexp.MustCompile(patternVarNamePattern)

// Parse accepts owner/repo, repository pages, release tags and opaque asset URLs.
// A repository page identifies only its owner and name. Never forward page
// filters, fragments or file paths to release or repository requests.
func Parse(input string) (Query, error) {
	input = strings.TrimSpace(input)
	var u *url.URL
	if strings.Contains(input, schemeSeparator) {
		var err error
		u, err = url.Parse(input)
		if err != nil {
			return Query{}, errors.New(errMsgInvalidGitHubURL)
		}
		if u.Scheme != httpsScheme || u.Host != githubHost || u.User != nil {
			return Query{}, errors.New(errMsgExpectedAPublicGithubComHttpsLink)
		}
		input = strings.Trim(u.Path, slash)
	}
	parts := strings.Split(input, slash)
	if len(parts) < 2 || !namePattern.MatchString(parts[0]) || !namePattern.MatchString(parts[1]) {
		return Query{}, errors.New(errMsgExpectedOwnerRepoOrAGitHubReleaseLink)
	}
	q := Query{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], extGit)}
	if !validRepo(q.Owner, q.Repo) {
		return Query{}, errors.New(errMsgInvalidRepository)
	}
	if len(parts) == 2 || (u != nil && repositoryPage(parts[2])) {
		return q, nil
	}
	if parts[2] != releasesSegment {
		return Query{}, errors.New(errMsgUnsupportedRepositoryPath)
	}
	// Explicit release and asset links retain their existing URL restrictions.
	if u != nil && (u.RawQuery != emptyString || u.Fragment != emptyString) {
		return Query{}, errors.New(errMsgExpectedAPublicGithubComHttpsLink)
	}
	if len(parts) == 3 || (len(parts) == 4 && parts[3] == latestRef) {
		return q, nil
	}
	if len(parts) >= 5 && parts[3] == tagSegment {
		q.Tag = strings.Join(parts[4:], slash)
		return q, nil
	}
	if len(parts) >= 6 && parts[3] == downloadSegment && u != nil {
		q.AssetURL = u.String()
		return q, nil
	}
	return Query{}, errors.New(errMsgUnsupportedReleaseLink)
}

// Only recognized repository tabs and their detail pages can stand in
// for the repository. In particular, never reinterpret malformed releases.
func repositoryPage(section string) bool {
	switch section {
	case "issues", "pull", "pulls", "discussions", "labels", "milestones", "projects",
		"tree", "blob", "blame", "commit", "commits", "compare", "branches", "tags",
		"actions", "wiki", "security", "pulse", "graphs", "activity", "network", "forks", "stargazers", "watchers":
		return true
	}
	return false
}

type Asset struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	URL       string `json:"browser_download_url"`
	Digest    string `json:"digest"`
	UpdatedAt string `json:"updated_at"`
}

func (a Asset) SHA256() string {
	value := strings.TrimPrefix(a.Digest, sha256Prefix)
	if !strings.HasPrefix(a.Digest, sha256Prefix) || len(value) != 64 {
		return emptyString
	}
	if _, err := hex.DecodeString(value); err != nil {
		return emptyString
	}
	return strings.ToLower(value)
}

type Release struct {
	ID           int64     `json:"id"`
	Owner        string    `json:"owner,omitempty"`
	Repo         string    `json:"repo,omitempty"`
	PublishedAt  time.Time `json:"published_at"`
	Body         string    `json:"body,omitempty"`
	Prerelease   bool      `json:"prerelease"`
	Draft        bool      `json:"draft"`
	Tag          string    `json:"tag_name"`
	Name         string    `json:"name"`
	Assets       []Asset   `json:"assets"`
	URL          string    `json:"html_url"`
	FetchedAt    time.Time `json:"fetched_at"`
	Cached       bool      `json:"cached"`
	Provider     string    `json:"provider,omitempty"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
}

type Client struct {
	Account Account
	HTTP    HTTPDoer
	Store   *store.Store
	timeout time.Duration
	mu      sync.Mutex
	pending map[string]*releaseCall
}

// Fetch tries official API, official HTML, then a source-labelled local cache.
func (c *Client) Fetch(ctx context.Context, q Query) (Release, error) {
	if !validRepo(q.Owner, q.Repo) {
		return Release{}, errors.New(errMsgInvalidRepository)
	}
	callerCtx := ctx
	budget := c.timeout
	if budget == 0 {
		budget = 24 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var err error
	q.cachePrefix, err = c.releasePrefix(ctx, q.Owner, q.Repo)
	if err != nil {
		return Release{}, err
	}
	apiCtx, stopAPI := context.WithTimeout(ctx, releaseTimeout)
	release, err := c.requestRelease(apiCtx, q)
	// A shared background call can be refused locally before sending.
	// Re-enter once under the foreground budget, within the original deadline.
	if errors.Is(err, network.ErrBackgroundBudget) && apiCtx.Err() == nil {
		release, err = c.requestRelease(apiCtx, q)
	}
	stopAPI()
	if err == nil {
		return release, nil
	}
	if errors.Is(err, network.ErrBudget) {
		return c.cached(callerCtx, q, err)
	}
	var transport *metadataTransportError
	var status *network.StatusError
	allowed := errors.As(err, &transport) || (errors.As(err, &status) && status.Retryable())
	if !allowed || callerCtx.Err() != nil {
		return Release{}, err
	}
	if ctx.Err() == nil {
		release, err = c.fetchPage(ctx, q)
	}
	if err != nil {
		return c.cached(callerCtx, q, err)
	}
	release.FetchedAt = time.Now()
	release.Owner, release.Repo = q.Owner, q.Repo
	if c.Store != nil {
		if err := c.Store.Put(callerCtx, releaseKey(q)+webCacheSuffix, release); err != nil {
			return Release{}, err
		}
	}
	return release, nil
}

// Resolve once per operation so a request started before a repository change
// can neither join a new owner's request nor write into its cache.
func (c *Client) releasePrefix(ctx context.Context, owner, repo string) (string, error) {
	if c.Store == nil {
		return emptyString, nil
	}
	id, err := c.Store.ReleaseCacheID(ctx, owner+slash+repo)
	if err != nil || id == 0 {
		return emptyString, err
	}
	return repositoryCachePrefix + strconv.FormatInt(id, 10) + slash, nil
}

func releaseKey(q Query) string {
	q.Owner, q.Repo = strings.ToLower(q.Owner), strings.ToLower(q.Repo)
	return q.cachePrefix + releaseCachePrefix + apiEndpoint(q)
}

// A cache read failure must not block a fresh request or expose the cache key.
func (c *Client) loadCache(ctx context.Context, key string, dst any) bool {
	err := c.Store.Get(ctx, key, dst)
	if err != nil && !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, context.Canceled) {
		slog.Warn(textReleaseCacheReadFailed, fieldErrorType, fmt.Sprintf(typeFormat, err))
	}
	return err == nil
}

func (c *Client) readRelease(ctx context.Context, q Query, suffix string) (Release, bool) {
	var r Release
	if c.Store == nil {
		return r, false
	}
	key := releaseKey(q) + suffix
	if !c.loadCache(ctx, key, &r) {
		r = Release{}
		legacy := q.cachePrefix + releaseCachePrefix + apiEndpoint(q) + suffix
		if legacy == key || !c.loadCache(ctx, legacy, &r) {
			return Release{}, false
		}
	}
	if (r.Owner != emptyString && !strings.EqualFold(r.Owner, q.Owner)) || (r.Repo != emptyString && !strings.EqualFold(r.Repo, q.Repo)) {
		return Release{}, false
	}
	if validateReleaseContent(&r, q, suffix == webCacheSuffix) != nil {
		return Release{}, false
	}
	r.Owner, r.Repo = q.Owner, q.Repo
	r.Cached = false
	return r, true
}

func apiEndpoint(q Query) string {
	if q.includePrereleases {
		return fmt.Sprintf(releasePageURLFormat, q.Owner, q.Repo, trackingPageSize, 1)
	}
	path := latestRef
	if q.Tag != emptyString {
		path = pathTags + url.PathEscape(q.Tag)
	}
	return repositoryAPIBase + url.PathEscape(q.Owner) + slash + url.PathEscape(q.Repo) + releasesPath + path
}

type metadataTransportError struct{ error }

func (e *metadataTransportError) Unwrap() error { return e.error }

func apiRequest(ctx context.Context, endpoint string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerAccept, githubMediaType)
	req.Header.Set(headerXGitHubApiVersion, githubAPIVersion)
	return req, nil
}

func (c *Client) fetchFor(ctx context.Context, q Query, a auth.Snapshot) (result Release, returnErr error) {
	endpoint := apiEndpoint(q)
	req, err := apiRequest(ctx, endpoint)
	if err != nil {
		return Release{}, err
	}
	previous, ok := c.readRelease(ctx, q, emptyString)
	// Pre-library snapshots omitted the release ID, notes and publication date.
	// A 304 cannot restore those fields, even when the old ETag is still valid.
	conditional := !a.Active && ok && previous.ID > 0 && previous.Provider == sourceOfficialAPI &&
		(previous.ETag != emptyString || previous.LastModified != emptyString)
	if conditional {
		setValidators(req, previous.ETag, previous.LastModified)
	}
	res, err := c.releaseREST(req, a, q.Owner, q.Repo)
	if err != nil {
		return Release{}, metadataFailure(a, err)
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	if res.StatusCode == http.StatusNotModified && conditional {
		return previous, nil
	}
	var release Release
	if q.includePrereleases {
		var releases []Release
		if err := decodeAPI(res, &releases); err != nil {
			return Release{}, err
		}
		if len(releases) > trackingPageSize {
			return Release{}, errors.New(errMsgInvalidReleaseList)
		}
		// Keep the full release (including notes and digests) under the
		// list's validators. Its ETag must never validate /latest or a tag.
		for _, r := range releases {
			if !r.Draft && r.PublishedAt.After(release.PublishedAt) {
				release = r
			}
		}
	} else if err := decodeAPI(res, &release); err != nil {
		return Release{}, err
	}
	if err := validateRelease(&release, q); err != nil {
		return Release{}, err
	}
	release.ETag = res.Header.Get(headerETag)
	release.LastModified = res.Header.Get(headerLastModified)
	return release, nil
}

func (c *Client) cached(ctx context.Context, q Query, cause error) (Release, error) {
	var status *network.StatusError
	if ctx.Err() == nil && c.Store != nil && (errors.Is(cause, network.ErrBudget) || !errors.As(cause, &status) || status.Retryable()) {
		var newest Release
		found := false
		for _, suffix := range []string{emptyString, webCacheSuffix} {
			if cached, ok := c.readRelease(ctx, q, suffix); ok && (!found || cached.FetchedAt.After(newest.FetchedAt)) {
				newest = cached
				found = true
			}
		}
		if found {
			newest.Cached = true
			return newest, nil
		}
	}
	return Release{}, cause
}
