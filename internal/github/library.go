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

const releaseTimeout = 8 * time.Second

type Repository struct {
	ID            int64    `json:"id"`
	FullName      string   `json:"full_name"`
	Description   string   `json:"description"`
	Language      string   `json:"language"`
	DefaultBranch string   `json:"default_branch"`
	Stars         *int64   `json:"stargazers_count"`
	Topics        []string `json:"topics,omitzero"`
	License       struct {
		SPDX string `json:"spdx_id"`
	} `json:"license,omitzero"`
	Archived     bool      `json:"archived"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
	FetchedAt    time.Time `json:"fetched_at"`
}

func validRepo(owner, repo string) bool {
	return namePattern.MatchString(owner) && owner != dot && owner != parentDir &&
		namePattern.MatchString(repo) && repo != dot && repo != parentDir
}

// CatalogRelease constructs public attachment URLs locally. A publisher
// cannot choose the host, supply a redirect or assert an official digest.
func CatalogRelease(r Release) (Release, error) {
	if !validRepo(r.Owner, r.Repo) {
		return Release{}, ErrCatalogIdentity
	}
	for _, part := range strings.Split(r.Tag, slash) {
		if part == dot || part == parentDir || part == emptyString {
			return Release{}, ErrCatalogIdentity
		}
	}
	prefix := githubBaseURL + r.Owner + slash + r.Repo + releaseDownloadPath + url.PathEscape(r.Tag) + slash
	for n, a := range r.Assets {
		if a.Name == dot || a.Name == parentDir {
			return Release{}, ErrCatalogIdentity
		}
		r.Assets[n].URL = prefix + url.PathEscape(a.Name)
		r.Assets[n].Digest = emptyString
	}
	return r, validateReleaseContent(&r, Query{Owner: r.Owner, Repo: r.Repo, Tag: r.Tag}, false)
}
func validateRelease(r *Release, q Query) error {
	r.AssetsScanned = false // Never trust cache provenance from a response.
	if err := validateReleaseContent(r, q, false); err != nil {
		return err
	}
	r.Owner, r.Repo = q.Owner, q.Repo
	r.Provider = sourceOfficialAPI
	r.Cached = false
	return nil
}

func validateReleaseContent(r *Release, q Query, web bool) error {
	if r.Tag == emptyString || (q.Tag != emptyString && q.Tag != r.Tag) || (q.Tag == emptyString && r.Prerelease && !q.includePrereleases) || r.Draft || len(r.Assets) > maxReleaseAssets {
		return errors.New(errMsgInvalidReleaseResponse)
	}
	minSize := int64(emptyBytes)
	if web {
		minSize = unknownSize // The official page does not provide exact asset sizes.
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
		key = fmt.Sprintf(releaseCacheKeyFormat, a.ID, a.Generation, key)
	}
	c.mu.Lock()
	call := c.pending[key]
	if call == nil {
		if c.pending == nil {
			c.pending = make(map[string]*releaseCall)
		}
		// All waiters need to see a move, including a tracker that joins
		// a foreground request after the transport has started.
		if q.Tag == emptyString {
			ctx = network.FirstHop(ctx)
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
		last := call.waiters == emptyCount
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
	ctx = ForRepositoryCheck(ctx)
	call.result, call.err = c.fetchFor(ctx, q, a)
	publicFallback := false
	if q.Tag != emptyString && canReadPublicRelease(ctx, call.err) {
		publicFallback = true
		call.result, call.err = c.fetchFor(ctx, q, auth.Snapshot{})
	}
	if a.Active && c.account().Generation != a.Generation && call.err == nil {
		call.result, call.err = Release{}, auth.ErrChanged
	}
	if call.err == nil {
		if !q.includePrereleases {
			call.result.FetchedAt = time.Now()
		}
		if c.Store != nil {
			if q.includePrereleases {
				call.err = c.saveMixed(ctx, q, call.result)
			} else {
				call.err = c.Store.Put(ctx, releaseKey(q), call.result)
				if call.err == nil && !publicFallback {
					id := c.ConfirmedRepositoryID(ctx, q.Owner, q.Repo)
					c.observeReleases(ctx, q.Owner, q.Repo, id, []Release{call.result}, false, call.result.FetchedAt)
				}
			}
		}
	}
}

// Latest confirms the tracked release against REST. It never silently returns
// stale or HTML data to a background check.
func (c *Client) Latest(ctx context.Context, owner, repo string, includePrereleases bool) (Release, error) {
	if !validRepo(owner, repo) {
		return Release{}, errors.New(errMsgInvalidRepository)
	}
	prefix, id, err := c.releaseIdentity(ctx, owner, repo)
	if err != nil {
		return Release{}, err
	}
	check := currentCheck(ctx)
	var p *previewRepository
	if check != nil {
		p = c.previewFor(owner, repo, id, c.account())
	}
	r, err := c.requestRelease(network.Background(ctx), Query{Owner: owner, Repo: repo, cachePrefix: prefix, repositoryID: id, includePrereleases: includePrereleases})
	if err == nil && p != nil && r.ID > previewUnknownID && !r.PublishedAt.IsZero() {
		summary := r
		summary.Assets = nil
		summary.Body = emptyString
		c.mu.Lock()
		if includePrereleases {
			p.mixedCheck, p.mixed = check, summary
		} else {
			p.latestCheck, p.latest = check, summary
		}
		c.mu.Unlock()
	}
	return r, err
}

func (c *Client) CachedLatest(ctx context.Context, owner, repo string, includePrereleases bool) (Release, bool) {
	return c.CachedTrackedLatest(ctx, owner, repo, unsetID, includePrereleases)
}

// CachedTrackedLatest applies the card's revocations even when a snapshot
// predates repository binding. A path-only result still has no verified ID.
func (c *Client) CachedTrackedLatest(ctx context.Context, owner, repo string, id int64, mixed bool) (Release, bool) {
	return c.CachedRelease(ctx, Query{Owner: owner, Repo: repo, repositoryID: id, includePrereleases: mixed})
}

// CachedRelease reuses the newest matching API snapshot. An explicit tag
// can share a latest result, but cannot establish which release is latest.
func (c *Client) CachedRelease(ctx context.Context, q Query) (Release, bool) {
	if !validRepo(q.Owner, q.Repo) {
		return Release{}, false
	}
	prefix, bound, err := c.releaseIdentity(ctx, q.Owner, q.Repo)
	if err != nil || q.repositoryID > unsetID && bound != unsetID && bound != q.repositoryID {
		return Release{}, false
	}
	q.cachePrefix = prefix
	r, ok := c.readRelease(ctx, q, emptyString)
	// The previous two formats both tracked five entries. Only reuse the
	// selected release for display, never the page size or its validators.
	if !ok && q.includePrereleases && q.Tag == emptyString {
		r, ok = c.readReleaseAt(ctx, q, emptyString, mixedReleaseCachePrefix, legacyTrackingPageSize)
		if !ok {
			r, ok = c.readReleaseAt(ctx, q, emptyString, releaseCachePrefix, legacyTrackingPageSize)
			r.LegacyOrder = true
		}
		ok = ok && r.ID > previewUnknownID && !r.PublishedAt.IsZero() && !r.FetchedAt.IsZero()
		r.ETag, r.LastModified = emptyString, emptyString
	}
	ok = ok && r.Provider == sourceOfficialAPI
	if q.includePrereleases && c.Store != nil && q.repositoryID == unsetID {
		// Only path-only consumers may restore an unverified menu head.
		menu := q.menuHead(bound)
		if head, found := c.readRelease(ctx, menu, emptyString); found && head.Provider == sourceOfficialAPI && head.FetchedAt.After(r.FetchedAt) {
			r, ok = head, true
		}
		if restored, found := c.menuDetail(ctx, q, r.FetchedAt); found {
			r, ok = restored, true
		}
	}
	if q.Tag != emptyString {
		if row, found := c.pickerRelease(q); found && (!ok || r.ID <= unsetID || row.FetchedAt.After(r.FetchedAt)) &&
			c.checkRevocation(ctx, q, row) == nil {
			r, ok = row, true
		}
		for _, mixed := range []bool{false, true} {
			latest := q
			latest.Tag, latest.includePrereleases = emptyString, mixed
			if other, found := c.readRelease(ctx, latest, emptyString); found && other.Provider == sourceOfficialAPI &&
				other.Tag == q.Tag && other.ID > unsetID && (!ok || r.ID <= unsetID || other.FetchedAt.After(r.FetchedAt)) {
				r, ok = other, true
			}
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

func (c *Client) RepositoryIfChanged(ctx context.Context, owner, repo string, previous Repository) (Repository, error) {
	return c.repositoryIfChanged(ctx, owner, repo, previous, c.account(), unsetID)
}

// RepositoryForAdd checks the ID already displayed in the dialog in the
// same request that supplies the library metadata.
func (c *Client) RepositoryForAdd(ctx context.Context, owner, repo string, id int64) (Repository, error) {
	return c.repositoryIfChanged(ctx, owner, repo, Repository{}, c.account(), id)
}

// MovedRepository resolves a known ID without following Location. The destination
// must independently confirm the public ID in the same account generation.
func (c *Client) MovedRepository(ctx context.Context, id int64) (Repository, error) {
	if id <= unsetID {
		return Repository{}, ErrSubscriptionIdentity
	}
	ctx, cancel := context.WithTimeout(network.Background(ctx), releaseTimeout)
	defer cancel()
	a := c.account()
	ctx, endpoint := network.RepositoryIDRequest(ctx, id)
	req, err := apiRequest(ctx, endpoint)
	if err != nil {
		return Repository{}, err
	}
	res, err := c.rest(req, a)
	if err != nil {
		return Repository{}, err
	}
	var parent publicRepository
	if err = errors.Join(decodeAPI(res, &parent), res.Body.Close()); err != nil {
		return Repository{}, err
	}
	owner, name, ok := strings.Cut(parent.FullName, slash)
	if !parent.public() || parent.ID != id || !ok || !validRepo(owner, name) {
		return Repository{}, ErrSubscriptionIdentity
	}
	if c.AccountGeneration() != a.Generation {
		return Repository{}, auth.ErrChanged
	}
	return c.repositoryIfChanged(ctx, owner, name, Repository{}, a, id)
}

func (c *Client) repositoryIfChanged(ctx context.Context, owner, repo string, previous Repository, a auth.Snapshot, expectedID int64) (result Repository, returnErr error) {
	if !validRepo(owner, repo) {
		return Repository{}, errors.New(errMsgInvalidRepository)
	}
	ctx, cancel := context.WithTimeout(network.Background(ctx), releaseTimeout)
	defer cancel()
	full := owner + slash + repo
	revision := c.repositoryRevision(owner, repo).rejection
	req, err := apiRequest(network.FirstHop(ctx), repositoryAPIBase+full)
	if err != nil {
		return Repository{}, err
	}
	conditional := !a.Active && previous.ID > unsetID && strings.EqualFold(full, previous.FullName) && (previous.ETag != emptyString || previous.LastModified != emptyString)
	if conditional {
		setValidators(req, previous.ETag, previous.LastModified)
	}
	reject := func(err error) error {
		if expectedID == unsetID || !(errors.Is(err, ErrSubscriptionIdentity) || RepositoryUnavailable(err) || ReleaseAccessDenied(err)) {
			return err
		}
		return errors.Join(ErrSubscriptionIdentity, err, c.rejectRepositoryAt(ctx, owner, repo, expectedID, revision))
	}
	res, err := c.rest(req, a)
	if err != nil {
		return Repository{}, reject(err)
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	if conditional && res.StatusCode == http.StatusNotModified {
		previous.FetchedAt = time.Now()
		c.verifiedParent(ctx, c.previewFor(owner, repo, previous.ID, a))
		return previous, nil
	}
	var wire publicRepository
	if err := decodeAPI(res, &wire); err != nil {
		return Repository{}, reject(err)
	}
	if expectedID != unsetID && (!wire.public() || wire.ID != expectedID || !strings.EqualFold(full, wire.FullName)) {
		return Repository{}, reject(ErrSubscriptionIdentity)
	}
	if a.Active && (!wire.public() || c.account().Generation != a.Generation) {
		c.discardPreview(owner, repo)
		return Repository{}, errors.New(errMsgInvalidRepositoryMetadata)
	}
	r := wire.Repository
	o, n, found := strings.Cut(r.FullName, slash)
	if !found || !validRepo(o, n) || r.ID <= unsetID || (r.Stars != nil && *r.Stars < emptyCount) {
		return Repository{}, errors.New(errMsgInvalidRepositoryMetadata)
	}
	if !strings.EqualFold(full, r.FullName) && (previous.ID != r.ID || !wire.public()) {
		return Repository{}, errors.New(errMsgUnconfirmedRepositoryTransfer)
	}
	r.ETag = res.Header.Get(headerETag)
	r.LastModified = res.Header.Get(headerLastModified)
	r.FetchedAt = time.Now()
	if wire.public() {
		if err := c.confirmRepositoryIdentity(ctx, o, n, r.ID, revision); err != nil {
			return Repository{}, err
		}
		c.verifiedParent(ctx, c.previewFor(o, n, r.ID, a))
	}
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

const responseOverflowByte = 1

func decodeAPI(res *http.Response, dst any) error {
	return decodeLimitedAPI(res, dst, network.MetadataResponseLimit)
}

func decodeLimitedAPI(res *http.Response, dst any, limit network.APIResponseLimit) error {
	if err := network.CheckStatus(res); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+responseOverflowByte))
	if err != nil {
		return &metadataTransportError{err}
	}
	if len(data) > int(limit) {
		if limit == network.ReleaseListResponseLimit {
			return network.ErrSubscriptionPageSize
		}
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
	if err := ctx.Err(); err != nil {
		return emptyString, err
	}
	probes, _ := ctx.Value(releaseProbesKey{}).(*releaseProbes)
	if probes == nil {
		return c.probeLatest(ctx, owner, repo)
	}
	a := c.account()
	key := tagProbeKey{client: c, path: previewPath(owner, repo), accountID: a.ID, generation: a.Generation, active: a.Active}
	probes.mu.Lock()
	saved, ok := probes.results[key]
	probes.mu.Unlock()
	if ok {
		return saved.tag, saved.err
	}
	tag, err := c.probeLatest(ctx, owner, repo)
	// A rejected web request must not be retried by the subscription pass.
	if ctx.Err() == nil {
		probes.mu.Lock()
		probes.results[key] = tagProbe{tag: tag, err: err}
		probes.mu.Unlock()
	}
	return tag, err
}

func (c *Client) probeLatest(ctx context.Context, owner, repo string) (string, error) {
	ctx, cancel := context.WithTimeout(network.FirstHop(network.Background(ctx)), releaseTimeout)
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
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
			if loc := res.Header.Get(headerLocation); loc != emptyString {
				target, err := req.URL.Parse(loc)
				if err != nil || network.ValidateURL(target) != nil || target.Host != githubHost || target.RawQuery != emptyString || target.Fragment != emptyString {
					return emptyString, errors.New(errMsgUnexpectedLatestReleaseLocation)
				}
				p, same := repositoryPath(target.Path, owner, repo)
				if !same && (res.StatusCode == http.StatusMovedPermanently || res.StatusCode == http.StatusPermanentRedirect) {
					return emptyString, network.CheckStatus(res)
				}
				tag, ok := strings.CutPrefix(p, releaseTagPath)
				if !same || !ok || tag == emptyString || strings.ContainsAny(tag, invalidLineChars) {
					return emptyString, errors.New(errMsgUnexpectedLatestReleaseTag)
				}
				return tag, nil
			}
		case http.StatusOK, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		default:
			if err := network.CheckStatus(res); err != nil {
				return emptyString, err
			}
		}
	}
	return emptyString, errors.New(errMsgLatestReleaseDidNotRedirectToATag)
}

const (
	releaseCacheKeyFormat = "%d:%d:%s"
)
