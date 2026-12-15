package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const ReleasesPageSize = 20

// Limit background checks to one small page of complete releases.
const trackingPageSize = 5
const releaseTimeout = 8 * time.Second

type Repository struct {
	ID            int64     `json:"id"`
	FullName      string    `json:"full_name"`
	Description   string    `json:"description"`
	Language      string    `json:"language"`
	DefaultBranch string    `json:"default_branch"`
	Stars         *int64    `json:"stargazers_count"`
	Archived      bool      `json:"archived"`
	ETag          string    `json:"etag,omitempty"`
	LastModified  string    `json:"last_modified,omitempty"`
	FetchedAt     time.Time `json:"fetched_at"`
}

func validRepo(owner, repo string) bool {
	return namePattern.MatchString(owner) && owner != dot && owner != parentDir &&
		namePattern.MatchString(repo) && repo != dot && repo != parentDir
}

func validateRelease(r *Release, q Query) error {
	if err := validateReleaseContent(r, q, false); err != nil {
		return err
	}
	r.Owner, r.Repo = q.Owner, q.Repo
	r.Provider = sourceOfficialAPI
	r.Cached = false
	return nil
}

func validateReleaseContent(r *Release, q Query, web bool) error {
	if r.Tag == emptyString || (q.Tag != emptyString && q.Tag != r.Tag) || (q.Tag == emptyString && r.Prerelease && !q.includePrereleases) || r.Draft || len(r.Assets) > 1000 {
		return errors.New(errMsgInvalidReleaseResponse)
	}
	minSize := int64(0)
	if web {
		minSize = -1 // The official page does not provide exact asset sizes.
	}
	prefix := releaseDownloadPath + r.Tag + slash
	for _, a := range r.Assets {
		u, err := url.Parse(a.URL)
		if err != nil || network.ValidateURL(u) != nil || u.Host != githubHost || u.RawQuery != emptyString || u.Fragment != emptyString || a.Size < minSize {
			return errors.New(errMsgInvalidAssetMetadata)
		}
		p, same := repositoryPath(u.Path, q.Owner, q.Repo)
		if !same || !strings.HasPrefix(p, prefix) || len(p) == len(prefix) || strings.Contains(p[len(prefix):], slash) {
			return errors.New(errMsgAssetDoesNotBelongToRequestedRelease)
		}
	}
	return nil
}

type releaseCall struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	result  Release
	err     error
}

// Join a matching foreground/background REST request. The final waiter
// owns cancellation and waits for the HTTP operation to finish before
// allowing Store or Service shutdown.
func (c *Client) requestRelease(ctx context.Context, q Query) (Release, error) {
	if err := ctx.Err(); err != nil {
		return Release{}, err
	}
	key := releaseKey(q)
	a := c.account()
	if a.Active {
		key = fmt.Sprintf("%d:%d:%s", a.ID, a.Generation, key)
	}
	c.mu.Lock()
	call := c.pending[key]
	if call == nil {
		if c.pending == nil {
			c.pending = make(map[string]*releaseCall)
		}
		apiCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
		call = &releaseCall{done: make(chan struct{}), cancel: cancel}
		c.pending[key] = call
		go c.fetchShared(apiCtx, q, key, call, a)
	}
	call.waiters++
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		c.mu.Lock()
		call.waiters--
		last := call.waiters == 0
		if last && c.pending[key] == call {
			delete(c.pending, key)
			call.cancel()
		}
		c.mu.Unlock()
		if last {
			<-call.done
		}
		return Release{}, &metadataTransportError{ctx.Err()}
	case <-call.done:
		return call.result, call.err
	}
}

func (c *Client) fetchShared(ctx context.Context, q Query, key string, call *releaseCall, a auth.Snapshot) {
	defer call.cancel()
	defer func() {
		c.mu.Lock()
		if c.pending[key] == call {
			delete(c.pending, key)
		}
		close(call.done)
		c.mu.Unlock()
	}()
	if a.Active {
		bound, stop := c.Account.Bind(ctx, a.Generation)
		defer stop()
		ctx = bound
	}
	call.result, call.err = c.fetchFor(ctx, q, a)
	if a.Active && c.account().Generation != a.Generation && call.err == nil {
		call.result, call.err = Release{}, auth.ErrChanged
	}
	if call.err == nil {
		call.result.FetchedAt = time.Now()
		if c.Store != nil {
			call.err = c.Store.Put(ctx, releaseKey(q), call.result)
		}
	}
}

// Latest confirms the tracked release against REST. It never silently returns
// stale or HTML data to a background check.
func (c *Client) Latest(ctx context.Context, owner, repo string, includePrereleases bool) (Release, error) {
	if !validRepo(owner, repo) {
		return Release{}, errors.New(errMsgInvalidRepository)
	}
	prefix, err := c.releasePrefix(ctx, owner, repo)
	if err != nil {
		return Release{}, err
	}
	return c.requestRelease(network.Background(ctx), Query{Owner: owner, Repo: repo, cachePrefix: prefix, includePrereleases: includePrereleases})
}

func (c *Client) CachedLatest(ctx context.Context, owner, repo string, includePrereleases bool) (Release, bool) {
	return c.CachedRelease(ctx, Query{Owner: owner, Repo: repo, includePrereleases: includePrereleases})
}

// CachedRelease reuses the newest matching API snapshot. An explicit tag
// can share a latest result, but cannot establish which release is latest.
func (c *Client) CachedRelease(ctx context.Context, q Query) (Release, bool) {
	if !validRepo(q.Owner, q.Repo) {
		return Release{}, false
	}
	var err error
	q.cachePrefix, err = c.releasePrefix(ctx, q.Owner, q.Repo)
	if err != nil {
		return Release{}, false
	}
	r, ok := c.readRelease(ctx, q, emptyString)
	ok = ok && r.Provider == sourceOfficialAPI
	if q.Tag != emptyString {
		latest := q
		latest.Tag = emptyString
		if other, found := c.readRelease(ctx, latest, emptyString); found && other.Provider == sourceOfficialAPI &&
			other.Tag == q.Tag && other.ID > 0 && (!ok || r.ID <= 0 || other.FetchedAt.After(r.FetchedAt)) {
			r, ok = other, true
		}
	}
	if !ok {
		return Release{}, false
	}
	r.Cached = true
	return r, true
}

func (c *Client) Repository(ctx context.Context, owner, repo string) (Repository, error) {
	return c.RepositoryIfChanged(ctx, owner, repo, Repository{})
}

func (c *Client) RepositoryIfChanged(ctx context.Context, owner, repo string, previous Repository) (result Repository, returnErr error) {
	if !validRepo(owner, repo) {
		return Repository{}, errors.New(errMsgInvalidRepository)
	}
	ctx, cancel := context.WithTimeout(network.Background(ctx), 8*time.Second)
	defer cancel()
	full := owner + slash + repo
	req, err := apiRequest(ctx, repositoryAPIBase+full)
	if err != nil {
		return Repository{}, err
	}
	a := c.account()
	conditional := !a.Active && previous.ID > 0 && strings.EqualFold(full, previous.FullName) && (previous.ETag != emptyString || previous.LastModified != emptyString)
	if conditional {
		setValidators(req, previous.ETag, previous.LastModified)
	}
	res, err := c.rest(req, a)
	if err != nil {
		return Repository{}, err
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	if conditional && res.StatusCode == http.StatusNotModified {
		previous.FetchedAt = time.Now()
		return previous, nil
	}
	var wire publicRepository
	if err := decodeAPI(res, &wire); err != nil {
		return Repository{}, err
	}
	if a.Active && (!wire.public() || c.account().Generation != a.Generation) {
		return Repository{}, errors.New(errMsgInvalidRepositoryMetadata)
	}
	r := wire.Repository
	o, n, found := strings.Cut(r.FullName, slash)
	if !found || !validRepo(o, n) || r.ID <= 0 || (r.Stars != nil && *r.Stars < 0) {
		return Repository{}, errors.New(errMsgInvalidRepositoryMetadata)
	}
	if !strings.EqualFold(full, r.FullName) && previous.ID != r.ID {
		return Repository{}, errors.New(errMsgUnconfirmedRepositoryTransfer)
	}
	r.ETag = res.Header.Get(headerETag)
	r.LastModified = res.Header.Get(headerLastModified)
	r.FetchedAt = time.Now()
	return r, nil
}

func setValidators(req *http.Request, etag, modified string) {
	if etag != emptyString {
		req.Header.Set(headerIfNoneMatch, etag)
	}
	if modified != emptyString {
		req.Header.Set(headerIfModifiedSince, modified)
	}
}

func decodeAPI(res *http.Response, dst any) error {
	if err := network.CheckStatus(res); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if err != nil {
		return &metadataTransportError{err}
	}
	if len(data) > 2<<20 {
		return errors.New(errMsgGitHubResponseExceeds2MiB)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf(errMsgDecodeGitHubMetadata, err)
	}
	return nil
}

// CheckLatest observes only a same-repository tag redirect. Never infer a
// stable version from HTML content, a login redirect, or an error page.
func (c *Client) CheckLatest(ctx context.Context, owner, repo string) (string, error) {
	if !validRepo(owner, repo) {
		return emptyString, errors.New(errMsgInvalidRepository)
	}
	ctx, cancel := context.WithTimeout(network.FirstHop(network.Background(ctx)), 8*time.Second)
	defer cancel()
	endpoint := githubBaseURL + owner + slash + repo + latestReleasePath
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
		if err != nil {
			return emptyString, err
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			return emptyString, err
		}
		if closeErr := res.Body.Close(); closeErr != nil {
			return emptyString, errors.Join(network.CheckStatus(res), closeErr)
		}
		switch res.StatusCode {
		case 301, 302, 303, 307, 308:
			if loc := res.Header.Get(headerLocation); loc != emptyString {
				target, err := req.URL.Parse(loc)
				if err != nil || network.ValidateURL(target) != nil || target.Host != githubHost || target.RawQuery != emptyString || target.Fragment != emptyString {
					return emptyString, errors.New(errMsgUnexpectedLatestReleaseLocation)
				}
				p, same := repositoryPath(target.Path, owner, repo)
				tag, ok := strings.CutPrefix(p, releaseTagPath)
				if !same || !ok || tag == emptyString || strings.ContainsAny(tag, invalidLineChars) {
					return emptyString, errors.New(errMsgUnexpectedLatestReleaseTag)
				}
				return tag, nil
			}
		case 200, 405, 501:
		default:
			if err := network.CheckStatus(res); err != nil {
				return emptyString, err
			}
		}
	}
	return emptyString, errors.New(errMsgLatestReleaseDidNotRedirectToATag)
}

type releasePage struct {
	Items              []Release
	ETag, LastModified string
	FetchedAt          time.Time
}

// ListReleases returns one page. Cache only data required for the version
// chooser. Selection uses Fetch to obtain the complete release and digests.
func (c *Client) ListReleases(ctx context.Context, owner, repo string, page int) (result []Release, returnErr error) {
	if !validRepo(owner, repo) || page < 1 || page > 100 {
		return nil, errors.New(errMsgInvalidReleasePage)
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	endpoint := fmt.Sprintf(releasePageURLFormat, owner, repo, ReleasesPageSize, page)
	req, err := apiRequest(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	prefix, err := c.releasePrefix(ctx, owner, repo)
	if err != nil {
		return nil, err
	}
	key := prefix + releasePageCachePrefix + endpoint
	a := c.account()
	if a.Active {
		bound, stop := c.Account.Bind(ctx, a.Generation)
		defer stop()
		ctx = bound
	}
	var saved releasePage
	if c.Store != nil && c.loadCache(ctx, key, &saved) {
		if time.Since(saved.FetchedAt) < 5*time.Minute {
			return saved.Items, nil
		}
		if !a.Active {
			setValidators(req, saved.ETag, saved.LastModified)
		}
	} else {
		saved = releasePage{}
	}
	res, err := c.releaseREST(req.WithContext(ctx), a, owner, repo)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	if !a.Active && res.StatusCode == 304 && (saved.ETag != emptyString || saved.LastModified != emptyString) {
		saved.FetchedAt = time.Now()
	} else {
		var releases []Release
		if err := decodeAPI(res, &releases); err != nil {
			return nil, err
		}
		if releases == nil || len(releases) > ReleasesPageSize {
			return nil, errors.New(errMsgInvalidReleaseList)
		}
		saved = releasePage{ETag: res.Header.Get(headerETag), LastModified: res.Header.Get(headerLastModified), FetchedAt: time.Now()}
		for _, r := range releases {
			if r.Draft {
				continue
			}
			if err := validateRelease(&r, Query{Owner: owner, Repo: repo, Tag: r.Tag}); err != nil {
				return nil, err
			}
			r.Assets = nil
			r.Body = emptyString
			r.FetchedAt = saved.FetchedAt
			saved.Items = append(saved.Items, r)
		}
	}
	if c.Store != nil {
		if err := c.Store.Put(ctx, key, saved); err != nil {
			return nil, err
		}
	}
	return saved.Items, nil
}
