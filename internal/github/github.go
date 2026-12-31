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
	"sync/atomic"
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
	repositoryID       int64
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
	if len(parts) < repoPathLength || !namePattern.MatchString(parts[firstIndex]) || !namePattern.MatchString(parts[secondIndex]) {
		return Query{}, errors.New(errMsgExpectedOwnerRepoOrAGitHubReleaseLink)
	}
	q := Query{Owner: parts[firstIndex], Repo: strings.TrimSuffix(parts[secondIndex], extGit)}
	if !validRepo(q.Owner, q.Repo) {
		return Query{}, errors.New(errMsgInvalidRepository)
	}
	if len(parts) == repoPathLength || (u != nil && repositoryPage(parts[repoSectionIndex])) {
		return q, nil
	}
	if parts[repoSectionIndex] != releasesSegment {
		return Query{}, errors.New(errMsgUnsupportedRepositoryPath)
	}
	// Explicit release and asset links retain their existing URL restrictions.
	if u != nil && (u.RawQuery != emptyString || u.Fragment != emptyString) {
		return Query{}, errors.New(errMsgExpectedAPublicGithubComHttpsLink)
	}
	if len(parts) == releasesPathLength || (len(parts) == latestPathLength && parts[releaseActionIndex] == latestRef) {
		return q, nil
	}
	if len(parts) >= minTagPathLength && parts[releaseActionIndex] == tagSegment {
		q.Tag = strings.Join(parts[tagPathIndex:], slash)
		return q, nil
	}
	if len(parts) >= minDownloadPathLength && parts[releaseActionIndex] == downloadSegment && u != nil {
		q.AssetURL = u.String()
		return q, nil
	}
	return Query{}, errors.New(errMsgUnsupportedReleaseLink)
}

// Only recognized repository tabs and their detail pages can stand in
// for the repository. In particular, never reinterpret malformed releases.
func repositoryPage(section string) bool {
	switch section {
	case sectionIssues, sectionPull, sectionPulls, sectionDiscussions, sectionLabels, sectionMilestones, sectionProjects,
		sectionTree, sectionBlob, sectionBlame, sectionCommit, sectionCommits, sectionCompare, sectionBranches, sectionTags,
		sectionActions, sectionWiki, sectionSecurity, sectionPulse, sectionGraphs, sectionActivity, sectionNetwork, sectionForks, sectionStargazers, sectionWatchers:
		return true
	}
	return false
}

type Asset struct {
	CatalogSHA256 string `json:"-"` // Local catalog expectation only. Never part of the official digest or API cache.
	DownloadCount *int64 `json:"-"` // Volatile observation from a complete asset page. Never persist it.
	State         string `json:"state,omitempty"`
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	URL           string `json:"browser_download_url"`
	Digest        string `json:"digest"`
	UpdatedAt     string `json:"updated_at"`
}

func (a Asset) SHA256() string {
	value := strings.TrimPrefix(a.Digest, sha256Prefix)
	if !strings.HasPrefix(a.Digest, sha256Prefix) || len(value) != sha256HexLength {
		return emptyString
	}
	if _, err := hex.DecodeString(value); err != nil {
		return emptyString
	}
	return strings.ToLower(value)
}

type Release struct {
	ID          int64     `json:"id"`
	Owner       string    `json:"owner,omitempty"`
	Repo        string    `json:"repo,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	PublishedAt time.Time `json:"published_at"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
	Body        string    `json:"body,omitempty"`
	Prerelease  bool      `json:"prerelease"`
	Draft       bool      `json:"draft"`
	Tag         string    `json:"tag_name"`
	Name        string    `json:"name"`
	Assets      []Asset   `json:"assets"`
	URL         string    `json:"html_url"`
	FetchedAt   time.Time `json:"fetched_at"`
	Cached      bool      `json:"cached"`
	// ListedAPKs holds file names for displaying release history only. A nil
	// list means the page supplied no asset information. Never use it to
	// select a download or establish that an asset scan is complete.
	ListedNotes string   `json:"-"`
	ListedAPKs  []string `json:"-"`
	// Only a completed, paginated asset scan may set this local cache flag.
	AssetsScanned bool `json:"assets_scanned,omitempty"`
	// LegacyOrder marks a display-only snapshot selected by publication time.
	LegacyOrder  bool   `json:"-"`
	Provider     string `json:"provider,omitempty"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	// Local to a live response. Neither a saved cursor nor a 304 restores it.
	confirmedAssetsAt time.Time
	// RepositoryID is restored from a verified cache key, never from wire data.
	RepositoryID int64 `json:"-"`
	// MarketCommit binds a library preview to its catalog without changing Provider.
	MarketCommit string `json:"-"`
	searchTag    string
	// A failed lookup can return an official snapshot for browsing only.
	Fallback bool `json:"-"`
}

type Client struct {
	Account          Account
	HTTP             HTTPDoer
	Store            *store.Store
	snapshot         store.Settings // Read-only, scoped to a local cache batch.
	timeout          time.Duration
	mu               sync.Mutex
	mixedMu          sync.Mutex // Orders writes from the picker and background tracking.
	presenceRevision atomic.Uint64
	identityMu       sync.Mutex                      // Serializes conflict and confirmation writes, never HTTP.
	revisions        map[string]*repositoryRevisions // Protected by mu.
	pending          map[string]*releaseCall
	previews         map[string]*previewRepository
	picker           pickerDetails
}

// Only a missing tag endpoint can withdraw a selection. A missing asset
// fragment on an otherwise valid release page must leave the tag intact.
func tagLookupError(q Query, err error) error {
	if q.Tag != emptyString && releaseNotFound(err) {
		return errors.Join(err, ErrReleaseWithdrawn)
	}
	return err
}

// Fetch tries official API, official HTML, then a source-labelled local cache.
func (c *Client) Fetch(ctx context.Context, q Query) (Release, error) {
	if !validRepo(q.Owner, q.Repo) {
		return Release{}, errors.New(errMsgInvalidRepository)
	}
	callerCtx := ctx
	budget := c.timeout
	if budget == noTimeout {
		budget = lookupSeconds * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var err error
	q.cachePrefix, q.repositoryID, err = c.releaseIdentity(ctx, q.Owner, q.Repo)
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
func (c *Client) releaseIdentity(ctx context.Context, owner, repo string) (string, int64, error) {
	if c.Store == nil {
		return emptyString, previewUnknownID, nil
	}
	var id int64
	err := c.cachedValue(ctx, store.ReleaseCacheKey(owner+slash+repo), &id)
	if errors.Is(err, sql.ErrNoRows) {
		return emptyString, previewUnknownID, nil
	}
	if err != nil {
		return emptyString, previewUnknownID, err
	}
	// An explicit zero is a vacated path. Keep new lookups separate from
	// both the legacy path-only cache and the former owner's releases.
	return repositoryPrefix(id), id, nil
}

func repositoryPrefix(id int64) string {
	return repositoryCachePrefix + strconv.FormatInt(id, decimalBase) + slash
}

func releaseKey(q Query) string {
	return normalizedReleaseKey(q, releaseNamespace(q), ReleasesPageSize)
}

func releaseNamespace(q Query) string {
	if q.includePrereleases {
		return mixedReleaseCachePrefix
	}
	return releaseCachePrefix
}

func normalizedReleaseKey(q Query, prefix string, pageSize int) string {
	q.Owner, q.Repo = strings.ToLower(q.Owner), strings.ToLower(q.Repo)
	return q.cachePrefix + prefix + releaseEndpoint(q, pageSize)
}

// A cache read failure must not block a fresh request or expose the cache key.
func (c *Client) loadCache(ctx context.Context, key string, dst any) bool {
	err := c.cachedValue(ctx, key, dst)
	if err != nil && !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, context.Canceled) {
		slog.Warn(textReleaseCacheReadFailed, fieldErrorType, fmt.Sprintf(typeFormat, err))
	}
	return err == nil
}

func (c *Client) readRelease(ctx context.Context, q Query, suffix string) (Release, bool) {
	return c.readReleaseAt(ctx, q, suffix, releaseNamespace(q), ReleasesPageSize)
}

func (c *Client) readReleaseAt(ctx context.Context, q Query, suffix, prefix string, pageSize int) (Release, bool) {
	var r Release
	if c.Store == nil {
		return r, false
	}
	key := normalizedReleaseKey(q, prefix, pageSize) + suffix
	if !c.loadCache(ctx, key, &r) {
		r = Release{}
		legacy := q.cachePrefix + prefix + releaseEndpoint(q, pageSize) + suffix
		if legacy == key || !c.loadCache(ctx, legacy, &r) {
			return Release{}, false
		}
	}
	if (r.Owner != emptyString && !strings.EqualFold(r.Owner, q.Owner)) || (r.Repo != emptyString && !strings.EqualFold(r.Repo, q.Repo)) {
		return Release{}, false
	}
	if validateReleaseContent(&r, q, suffix == webCacheSuffix) != nil || c.checkRevocation(ctx, q, r) != nil {
		return Release{}, false
	}
	r.Owner, r.Repo = q.Owner, q.Repo
	r.Cached = false
	return r, true
}

func apiEndpoint(q Query) string {
	return releaseEndpoint(q, ReleasesPageSize)
}

func releaseEndpoint(q Query, pageSize int) string {
	if q.includePrereleases {
		return fmt.Sprintf(releasePageURLFormat, q.Owner, q.Repo, pageSize, previewFirstPage)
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
	if q.includePrereleases {
		return c.trackedRelease(ctx, q, a)
	}
	endpoint := apiEndpoint(q)
	req, err := apiRequest(ctx, endpoint)
	if err != nil {
		return Release{}, err
	}
	previous, ok := c.readRelease(ctx, q, emptyString)
	// Pre-library snapshots omitted the release ID, notes and publication date.
	// A 304 cannot restore those fields, even when the old ETag is still valid.
	conditional := !a.Active && ok && previous.ID > unsetID && previous.Provider == sourceOfficialAPI &&
		(previous.ETag != emptyString || previous.LastModified != emptyString)
	if conditional {
		setValidators(req, previous.ETag, previous.LastModified)
	}
	res, err := c.releaseREST(req, a, q)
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
	if err := decodeAPI(res, &release); err != nil {
		return Release{}, tagLookupError(q, err)
	}
	if err := validateRelease(&release, q); err != nil {
		return Release{}, err
	}
	release.ETag = res.Header.Get(headerETag)
	release.LastModified = res.Header.Get(headerLastModified)
	if q.repositoryID > previewUnknownID {
		c.confirmAssets(c.previewFor(q.Owner, q.Repo, q.repositoryID, a), &release)
	}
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
			newest.Cached, newest.Fallback = true, true
			return newest, nil
		}
	}
	return Release{}, cause
}

const (
	latestPathLength      = 4
	lookupSeconds         = 24
	minDownloadPathLength = 6
	minTagPathLength      = 5
	noTimeout             = 0
	releaseActionIndex    = 3
	releasesPathLength    = 3
	repoPathLength        = 2
	repoSectionIndex      = 2
	sectionActions        = "actions"
	sectionActivity       = "activity"
	sectionBlame          = "blame"
	sectionBlob           = "blob"
	sectionBranches       = "branches"
	sectionCommit         = "commit"
	sectionCommits        = "commits"
	sectionCompare        = "compare"
	sectionDiscussions    = "discussions"
	sectionForks          = "forks"
	sectionGraphs         = "graphs"
	sectionIssues         = "issues"
	sectionLabels         = "labels"
	sectionMilestones     = "milestones"
	sectionNetwork        = "network"
	sectionProjects       = "projects"
	sectionPull           = "pull"
	sectionPulls          = "pulls"
	sectionPulse          = "pulse"
	sectionSecurity       = "security"
	sectionStargazers     = "stargazers"
	sectionTags           = "tags"
	sectionTree           = "tree"
	sectionWatchers       = "watchers"
	sectionWiki           = "wiki"
	sha256HexLength       = 64
	tagPathIndex          = 4
)
