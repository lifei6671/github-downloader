package github

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	releaseRevocationPrefix = "release-revoked/"
	parentConflictPrefix    = "parent-conflict/"
	verifiedReleasePrefix   = "verified/"
	emptyReleasePrefix      = "no-public-releases/"
	publicReleaseSuffix     = "/published"
)

func parentConflictKey(owner, repo string, id int64) string {
	return repositoryPrefix(id) + parentConflictPrefix + previewPath(owner, repo)
}

// CheckRepositoryIdentity applies a rejected public parent to offline actions.
// Release withdrawals and empty lists say nothing about the parent itself.
func (c *Client) CheckRepositoryIdentity(ctx context.Context, owner, repo string, id int64) error {
	if c.Store == nil {
		return nil
	}
	var conflict bool
	err := c.cachedValue(ctx, parentConflictKey(owner, repo, id), &conflict)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if conflict {
		return ErrSubscriptionIdentity
	}
	return nil
}

// Confirming a restored repository cannot revalidate a previous session.
type repositoryRevisions struct{ rejection, download uint64 }

func (c *Client) repositoryRevision(owner, repo string) repositoryRevisions {
	c.mu.Lock()
	defer c.mu.Unlock()
	if state := c.revisions[previewPath(owner, repo)]; state != nil {
		return *state
	}
	return repositoryRevisions{}
}

func (c *Client) invalidateDownloads(owner, repo string, reject bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revisions == nil {
		c.revisions = make(map[string]*repositoryRevisions)
	}
	key := previewPath(owner, repo)
	state := c.revisions[key]
	if state == nil {
		state = &repositoryRevisions{}
		c.revisions[key] = state
	}
	if reject {
		state.rejection++
	}
	state.download++
}

// RejectRepositoryIdentity revokes both live selections and stored releases.
func (c *Client) RejectRepositoryIdentity(ctx context.Context, owner, repo string, id int64) error {
	return c.rejectRepositoryAt(ctx, owner, repo, id, c.repositoryRevision(owner, repo).rejection)
}

// A result predating another rejection must not undo a subsequent recovery.
func (c *Client) rejectRepositoryAt(ctx context.Context, owner, repo string, id int64, revision uint64) error {
	if id <= unsetID || !validRepo(owner, repo) {
		return ErrSubscriptionIdentity
	}
	c.identityMu.Lock()
	defer c.identityMu.Unlock()
	if revision != c.repositoryRevision(owner, repo).rejection {
		return ErrSubscriptionIdentity
	}
	c.invalidateDownloads(owner, repo, true)
	var err error
	if c.Store != nil {
		err = c.Store.Put(ctx, parentConflictKey(owner, repo, id), true)
	}
	return errors.Join(err, c.InvalidateRepositoryRelease(ctx, owner, repo, id))
}

// Only a fresh public parent lookup for the same ID and path resolves a
// conflict. The separate release cutoff still rejects pre-conflict plans.
func (c *Client) confirmRepositoryIdentity(ctx context.Context, owner, repo string, id int64, revision uint64) error {
	c.identityMu.Lock()
	defer c.identityMu.Unlock()
	if revision != c.repositoryRevision(owner, repo).rejection {
		return ErrSubscriptionIdentity
	}
	err := c.CheckRepositoryIdentity(ctx, owner, repo, id)
	if errors.Is(err, ErrSubscriptionIdentity) {
		return c.Store.Put(ctx, parentConflictKey(owner, repo, id), false)
	}
	return err
}

func emptyReleaseKey(owner, repo string, id int64) string {
	return repositoryPrefix(id) + emptyReleasePrefix + previewPath(owner, repo)
}

// RecordEmptyReleases requires a complete list with no public releases.
// The observation expires for browsing but remains a cutoff for older plans.
func (c *Client) RecordEmptyReleases(ctx context.Context, owner, repo string, id int64, at time.Time) error {
	if id <= unsetID || !validRepo(owner, repo) || at.IsZero() {
		return ErrSubscriptionIdentity
	}
	c.discardPreview(owner, repo)
	if c.Store == nil {
		return nil
	}
	if err := c.Store.Put(ctx, emptyReleaseKey(owner, repo, id), at.UTC()); err != nil {
		return err
	}
	c.invalidateDownloads(owner, repo, false)
	c.savePresence(ctx, SearchResult{ID: id, Owner: owner, Repo: repo}, verifiedPresence, presenceRecord{NoReleases, at.UTC()})
	return nil
}

// DownloadRevision lets the UI discard a queued local check if download
// evidence changed before the callback reached the UI thread.
func (c *Client) DownloadRevision(owner, repo string) uint64 {
	return c.repositoryRevision(owner, repo).download
}

// Only a complete public list can prove absence. Reuse the normal freshness
// and refresh rules, but never fall back to an expired absence on failure.
func (c *Client) cachedEmptyReleases(ctx context.Context, owner, repo string, id int64) bool {
	if c.Store == nil || id <= unsetID {
		return false
	}
	key := emptyReleaseKey(owner, repo, id)
	var at, published time.Time
	if !c.loadCache(ctx, key, &at) || !c.PreviewFresh(ctx, owner, repo, at) ||
		c.loadCache(ctx, key+publicReleaseSuffix, &published) && !published.Before(at) {
		return false
	}
	// Verified lists can prove publication without caching a release detail.
	// Keep the empty-list cutoff for plans issued before that observation.
	item := SearchResult{ID: id, Owner: owner, Repo: repo}
	public := c.readPresence(ctx, presenceKey(item, verifiedPresence))
	if public.CheckedAt.After(at) && public.State.Known(false) && public.State != NoReleases {
		return false
	}
	bound, err := c.releaseCacheID(ctx, previewPath(owner, repo))
	return err == nil && (bound == unsetID || bound == id)
}

func repositoryQuery(owner, repo string, id int64, tag string, mixed bool) Query {
	return Query{Owner: owner, Repo: repo, repositoryID: id, cachePrefix: verifiedReleasePrefix + repositoryPrefix(id),
		Tag: tag, includePrereleases: tag == emptyString && mixed}
}

// CachedRepositoryRelease includes stale data for use after a transport failure.
// An exact tag can reuse either head, but cannot establish either ordering.
func (c *Client) CachedRepositoryRelease(ctx context.Context, owner, repo string, id int64, tag string, mixed bool) (Release, bool) {
	if c.Store == nil || id <= unsetID || !validRepo(owner, repo) || ctx.Err() != nil {
		return Release{}, false
	}
	bound, err := c.releaseCacheID(ctx, previewPath(owner, repo))
	if err != nil || bound != unsetID && bound != id {
		return Release{}, false
	}
	var best Release
	read := func(q Query) {
		r, ok := c.readRelease(ctx, q, emptyString)
		// The original search key was exclusive to verified selections until
		// a path was rebound. After a rebind it may also hold path-only data.
		if !ok && bound == unsetID {
			q.cachePrefix = repositoryPrefix(id)
			r, ok = c.readRelease(ctx, q, emptyString)
		}
		if ok && r.Provider == sourceOfficialAPI && r.ID > unsetID && (tag == emptyString || r.Tag == tag) &&
			r.FetchedAt.After(best.FetchedAt) && !r.FetchedAt.After(time.Now()) {
			best = r
		}
	}
	read(repositoryQuery(owner, repo, id, tag, mixed))
	if tag != emptyString {
		read(repositoryQuery(owner, repo, id, emptyString, false))
		read(repositoryQuery(owner, repo, id, emptyString, true))
	}
	if best.ID == unsetID || ctx.Err() != nil {
		return Release{}, false
	}
	best.RepositoryID, best.Cached = id, true
	return best, true
}

// SaveRepositoryRelease publishes a live official detail after its caller
// has verified the public parent. Cache hits never extend their own lifetime.
func (c *Client) SaveRepositoryRelease(ctx context.Context, id int64, r Release, tag string, mixed bool) error {
	if id <= unsetID || r.RepositoryID != unsetID && r.RepositoryID != id || !validRepo(r.Owner, r.Repo) ||
		r.Provider != sourceOfficialAPI || r.ID <= unsetID || r.FetchedAt.IsZero() || r.LegacyOrder {
		return ErrSubscriptionIdentity
	}
	q := repositoryQuery(r.Owner, r.Repo, id, tag, mixed)
	if err := validateReleaseContent(&r, q, false); err != nil {
		return err
	}
	if c.Store == nil || r.Cached {
		return nil
	}
	if err := c.checkRevocation(ctx, q, r); err != nil {
		return err
	}
	if err := c.saveMixed(ctx, q, r); err != nil {
		return err
	}
	c.invalidateDownloads(r.Owner, r.Repo, false)
	c.observeReleases(ctx, r.Owner, r.Repo, id, []Release{r}, false, r.FetchedAt)
	// A single verified tag disproves absence. Keep the empty-list timestamp
	// so that this tag cannot restore other releases or older download plans.
	key := emptyReleaseKey(r.Owner, r.Repo, id)
	var at time.Time
	if c.loadCache(ctx, key, &at) && !r.FetchedAt.Before(at) && freshPreview(at, ReleaseCacheTTL) {
		return c.Store.Put(ctx, key+publicReleaseSuffix, r.FetchedAt.UTC())
	}
	return nil
}

// A conflict invalidates all tags and both heads, including after restart.
// An ordinary refresh only expires freshness and permits an offline fallback.
func (c *Client) InvalidateRepositoryRelease(ctx context.Context, owner, repo string, id int64) error {
	if id <= unsetID || !validRepo(owner, repo) {
		return ErrSubscriptionIdentity
	}
	if c.Store == nil {
		return c.InvalidateReleasePreview(ctx, owner, repo)
	}
	key := repositoryPrefix(id) + releaseRevocationPrefix + previewPath(owner, repo)
	err := c.Store.Put(ctx, key, time.Now().UTC())
	if err == nil {
		c.presenceRevision.Add(presenceRevisionStep)
	}
	return errors.Join(err, c.InvalidateReleasePreview(ctx, owner, repo))
}

// A missing latest only disqualifies the stable head. A missing tag also
// disqualifies a stable or mixed head that would restore that exact tag.
func (c *Client) WithdrawRelease(ctx context.Context, owner, repo string, id int64, tag string) error {
	if c.Store == nil {
		return nil
	}
	err := c.Store.Put(ctx, withdrawnReleaseKey(owner, repo, id, tag), time.Now().UTC())
	if err == nil {
		c.invalidateDownloads(owner, repo, false)
	}
	return err
}

func withdrawnReleaseKey(owner, repo string, id int64, tag string) string {
	prefix := repositoryPrefix(id) + releaseRevocationPrefix + previewPath(owner, repo) + slash
	if tag == emptyString {
		return prefix + latestRef
	}
	return prefix + pathTags + tag
}

// RecentlyMissingRelease limits automatic lookups only. A missing stable
// release says nothing about prereleases. The revocation itself never expires.
func (c *Client) RecentlyMissingRelease(ctx context.Context, owner, repo string, id int64, tag string, mixed bool) bool {
	if c.cachedEmptyReleases(ctx, owner, repo, id) {
		return true
	}
	if c.Store == nil || mixed {
		return false
	}
	var at time.Time
	return c.loadCache(ctx, withdrawnReleaseKey(owner, repo, id, tag), &at) && c.PreviewFresh(ctx, owner, repo, at)
}

// CheckRepositoryRelease also applies persisted revocations to marketplace
// snapshots and plans that were already open when a refresh failed.
func (c *Client) CheckRepositoryRelease(ctx context.Context, r Release, tag string, mixed bool) error {
	return c.checkRevocation(ctx, repositoryQuery(r.Owner, r.Repo, r.RepositoryID, tag, mixed), r)
}

func (c *Client) checkRevocation(ctx context.Context, q Query, r Release) error {
	if c.Store == nil || q.cachePrefix == emptyString && q.repositoryID == unsetID {
		return nil
	}
	prefix := q.cachePrefix
	if q.repositoryID > unsetID {
		prefix = repositoryPrefix(q.repositoryID)
	}
	path := previewPath(q.Owner, q.Repo)
	key := prefix + releaseRevocationPrefix + path
	check := func(key string, reason error) error {
		var revoked time.Time
		err := c.cachedValue(ctx, key, &revoked)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !r.FetchedAt.After(revoked) {
			return reason
		}
		return nil
	}
	if err := check(key, ErrSubscriptionIdentity); err != nil {
		return err
	}
	if err := check(prefix+emptyReleasePrefix+path, ErrReleaseWithdrawn); err != nil {
		return err
	}
	if err := check(key+slash+pathTags+r.Tag, ErrReleaseWithdrawn); err != nil {
		return err
	}
	if q.Tag == emptyString && !q.includePrereleases {
		return check(key+slash+latestRef, ErrReleaseWithdrawn)
	}
	return nil
}

// ConfirmedRepositoryID only accepts a public parent checked in this operation.
func (c *Client) ConfirmedRepositoryID(ctx context.Context, owner, repo string) int64 {
	check := currentCheck(ctx)
	if check == nil {
		return unsetID
	}
	a := c.account()
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.previews[previewPath(owner, repo)]
	if p != nil && p.verified && p.identityCheck == check && p.accountID == a.ID && p.generation == a.Generation && p.active == a.Active {
		return p.repositoryID
	}
	return unsetID
}

// CanReuseRelease excludes explicit denials, cancellation and invalid metadata.
func CanReuseRelease(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, auth.ErrChanged) ||
		errors.Is(err, ErrSubscriptionIdentity) || errors.Is(err, ErrReleaseWithdrawn) || errors.Is(err, network.ErrProxyAuth) {
		return false
	}
	var status *network.StatusError
	if errors.As(err, &status) {
		return status.Retryable() || status.Status == http.StatusTooManyRequests ||
			status.Status == http.StatusForbidden && errors.Is(err, network.ErrBudget)
	}
	var transport *metadataTransportError
	var netErr net.Error
	return errors.As(err, &transport) || errors.As(err, &netErr) || errors.Is(err, network.ErrBudget) ||
		errors.Is(err, network.ErrOAuthTransport) || errors.Is(err, network.ErrSyntheticDNS) ||
		errors.Is(err, network.ErrProxyConnect) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
