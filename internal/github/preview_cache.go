package github

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
)

const (
	ReleaseCacheTTL           = 2 * time.Hour
	ReleasePreviewTTL         = 15 * time.Minute
	releaseCheckTTL           = time.Minute
	pickerPageTTL             = 5 * time.Minute
	previewRepoLimit          = 16
	previewPageLimit          = 5
	previewReleaseLimit       = 64
	previewAssetLimit         = 2048
	previewFirstPage          = 1
	previewUnknownID          = 0
	previewInvalidationPrefix = "release-preview-refresh/"
	previewLinkHeader         = "Link"
	previewNoRows             = 0
	emptyAssetBytes           = 0
	previewMinAge             = time.Duration(0)
	assetUploaded             = "uploaded"
)

// A bucket belongs to a single path, repository and account generation.
// Replacing it detaches in-flight writes. Client.mu guards all bucket fields.
// Picker summaries may arrive before the repository has been identified.
type previewRepository struct {
	repositoryID     int64
	accountID        int64
	generation       uint64
	active, verified bool
	started          time.Time
	pages            map[int]previewPage
	assets           map[int64]previewAssets
	identityCheck    *ReleaseCheck
	latestCheck      *ReleaseCheck
	latest           Release
	mixedCheck       *ReleaseCheck
	mixed            Release
}

type previewPage struct {
	historyID int64 // Only a verified repository history may supply an Android picker.
	reduced   bool  // only a size-limit retry may shrink the menu's first page
	size      int
	rows      []Release
	more      bool
	at        time.Time
	// Anonymous picker responses may use a numeric repository link before
	// the subscription source has confirmed that ID. Validate it on use.
	pickerLinks []string
	rawCount    int
}

// Keep at most one full menu page across all repositories. The page cache
// itself only holds summaries, including on disk and in subscription previews.
type pickerDetails struct {
	prefix string
	page   int
	rows   []Release
}

func (c *Client) pickerRelease(q Query) (Release, bool) {
	a := c.account()
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.previews[previewPath(q.Owner, q.Repo)]
	if p == nil || p.accountID != a.ID || p.generation != a.Generation || p.active != a.Active || c.picker.prefix != q.cachePrefix {
		return Release{}, false
	}
	page, ok := p.pages[c.picker.page]
	if !ok || !freshPreview(page.at, pickerPageTTL) {
		return Release{}, false
	}
	for _, r := range c.picker.rows {
		if r.Tag == q.Tag && r.ID > previewUnknownID && !r.PublishedAt.IsZero() && r.FetchedAt.Equal(page.at) &&
			strings.EqualFold(r.Owner, q.Owner) && strings.EqualFold(r.Repo, q.Repo) {
			r.Assets = slices.Clone(r.Assets)
			return r, true
		}
	}
	return Release{}, false
}

type previewAssets struct {
	tag  string
	rows []Asset
	at   time.Time
}

func previewPath(owner, repo string) string { return strings.ToLower(owner + slash + repo) }

type releaseCheckKey struct{}

// ReleaseCheck shares live facts across operations with separate cancellation
// lifetimes, such as the add form and the subsequent version check.
type ReleaseCheck struct{ started time.Time }

func NewReleaseCheck() *ReleaseCheck {
	return &ReleaseCheck{started: time.Now()}
}

func (check *ReleaseCheck) Context(ctx context.Context) context.Context {
	return context.WithValue(ctx, releaseCheckKey{}, check)
}

// WithReleaseCheck scopes live facts to a single library + subscription pass.
// Preview data from a previous pass can never authorize a download.
func WithReleaseCheck(ctx context.Context) context.Context {
	ctx = context.WithValue(ctx, releaseProbesKey{}, &releaseProbes{results: make(map[tagProbeKey]tagProbe), mixed: make(map[mixedProbeKey]Release)})
	return NewReleaseCheck().Context(ctx)
}

// Keep lightweight probes only for this serial library + subscription pass. Unlike
// picker previews they should neither evict details nor disappear after 16
// repositories. A probe can skip work, never authorize a download.
type releaseProbesKey struct{}
type releaseProbes struct {
	mu      sync.Mutex
	results map[tagProbeKey]tagProbe
	mixed   map[mixedProbeKey]Release
}

type tagProbeKey struct {
	client     *Client
	path       string
	accountID  int64
	generation uint64
	active     bool
}
type tagProbe struct {
	tag string
	err error
}

// ForRepositoryCheck keeps a parent lookup and its release request in the
// same live check even near the end of a long batch. Never extend old facts.
func ForRepositoryCheck(ctx context.Context) context.Context {
	if check := currentCheck(ctx); check != nil && freshPreview(check.started, releaseCheckTTL-releaseTimeout) {
		return ctx
	}
	return NewReleaseCheck().Context(ctx)
}

func currentCheck(ctx context.Context) *ReleaseCheck {
	check, _ := ctx.Value(releaseCheckKey{}).(*ReleaseCheck)
	if check != nil && freshPreview(check.started, releaseCheckTTL) {
		return check
	}
	return nil
}

func (c *Client) verifiedParent(ctx context.Context, p *previewRepository) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p.verified = true
	p.identityCheck = currentCheck(ctx)
}

// ProbeSubscriptionHead can skip work for a settled subscription, never
// authorize a download. An empty result requires normal REST discovery.
func (c *Client) ProbeSubscriptionHead(ctx context.Context, owner, repo string, id int64, mixed bool) (Release, error) {
	a := c.account()
	if check := currentCheck(ctx); check != nil {
		c.mu.Lock()
		var head Release
		p := c.previews[previewPath(owner, repo)]
		if p != nil && p.matches(id, a) {
			switch {
			case mixed && p.mixedCheck == check:
				head = p.mixed
			case !mixed && p.latestCheck == check:
				head = p.latest
			}
		}
		c.mu.Unlock()
		if head.Tag != emptyString {
			return head, ctx.Err()
		}
	}
	if mixed {
		return c.mixedObservation(ctx, owner, repo, id), ctx.Err()
	}
	tag, err := c.CheckLatest(ctx, owner, repo)
	return Release{Tag: tag}, err
}

// Only a live library result from this same check can replace discovery.
// A picker page or a previous check cannot authorize a download.
func (s *SubscriptionSource) CheckedMixedLatest(ctx context.Context) (Release, bool) {
	check := currentCheck(ctx)
	if check == nil || s.preview == nil || ctx.Err() != nil || !s.Valid() {
		return Release{}, false
	}
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return s.preview.mixed, s.preview.mixedCheck == check
}

// A fresh preview may have negotiated a smaller page for large releases.
func (s *SubscriptionSource) ReleasePageSize() int {
	if s.foreground && s.preview != nil {
		if first, ok := s.client.previewPage(s.preview, previewFirstPage, ReleasePreviewTTL); ok {
			return first.size
		}
	}
	return ReleasesPageSize
}

// A picker response can supply a preview only if its pagination and release
// identities pass the same checks as a subscription page.
func (c *Client) rememberPickerPage(p *previewRepository, saved ReleaseListPage) {
	for _, r := range saved.Items {
		if r.ID <= previewUnknownID || r.PublishedAt.IsZero() {
			return
		}
	}
	c.savePreviewPage(p, saved.Number, previewPage{size: saved.Size, rows: saved.Items, at: saved.FetchedAt, pickerLinks: saved.links, rawCount: saved.rawCount, more: saved.More, reduced: saved.reduced})
}

func freshPreview(at time.Time, ttl time.Duration) bool {
	age := time.Since(at)
	return age >= previewMinAge && age < ttl
}

func (p *previewRepository) matches(id int64, a auth.Snapshot) bool {
	return p.accountID == a.ID && p.generation == a.Generation && p.active == a.Active &&
		(id == previewUnknownID || p.repositoryID == previewUnknownID || id == p.repositoryID) && freshPreview(p.started, ReleasePreviewTTL)
}

func newPreview(id int64, a auth.Snapshot) *previewRepository {
	return &previewRepository{repositoryID: id, accountID: a.ID, generation: a.Generation, active: a.Active, started: time.Now(),
		pages: make(map[int]previewPage), assets: make(map[int64]previewAssets)}
}

func (c *Client) previewFor(owner, repo string, id int64, a auth.Snapshot) *previewRepository {
	path := previewPath(owner, repo)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.previews == nil {
		c.previews = make(map[string]*previewRepository)
	}
	if p := c.previews[path]; p != nil && p.matches(id, a) {
		if id != previewUnknownID {
			p.repositoryID = id
		}
		return p
	}
	if len(c.previews) >= previewRepoLimit {
		var oldest string
		for key, p := range c.previews {
			if oldest == emptyString || p.started.Before(c.previews[oldest].started) {
				oldest = key
			}
		}
		delete(c.previews, oldest)
	}
	p := newPreview(id, a)
	c.previews[path] = p
	return p
}

// PreviewRepositoryID resolves a pasted path only within a live, verified
// preview for the same account. The caller must still validate cached data.
func (c *Client) PreviewRepositoryID(owner, repo string) int64 {
	a := c.account()
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.previews[previewPath(owner, repo)]
	if p != nil && p.verified && p.accountID == a.ID && p.generation == a.Generation && p.active == a.Active && freshPreview(p.started, ReleasePreviewTTL) {
		return p.repositoryID
	}
	return previewUnknownID
}

func (c *Client) discardPreview(owner, repo string) {
	c.mu.Lock()
	delete(c.previews, previewPath(owner, repo))
	c.mu.Unlock()
}

// Explicit refresh bypasses both in-memory previews and pre-refresh picker
// results. Keep the validators and the last known tracked version for 304s.
func (c *Client) InvalidateReleasePreview(ctx context.Context, owner, repo string) error {
	c.discardPreview(owner, repo)
	return c.expirePreview(ctx, owner, repo)
}

// RefreshTrackedPreview drops details before a full library lookup without
// losing the public parent just verified in the same check. Revocations
// always use InvalidateReleasePreview and discard the parent as well.
func (c *Client) RefreshTrackedPreview(ctx context.Context, owner, repo string) error {
	check, a, path := currentCheck(ctx), c.account(), previewPath(owner, repo)
	c.mu.Lock()
	p := c.previews[path]
	delete(c.previews, path)
	if check != nil && p != nil && p.identityCheck == check && p.matches(previewUnknownID, a) {
		next := newPreview(p.repositoryID, a)
		next.started, next.verified, next.identityCheck = p.started, p.verified, check
		c.previews[path] = next
	}
	c.mu.Unlock()
	return c.expirePreview(ctx, owner, repo)
}

func (c *Client) expirePreview(ctx context.Context, owner, repo string) error {
	if c.Store == nil {
		return nil
	}
	err := c.Store.Put(ctx, previewInvalidationPrefix+previewPath(owner, repo), time.Now().UTC())
	if err == nil {
		c.invalidateDownloads(owner, repo, false)
	}
	return err
}

func (c *Client) PreviewFresh(ctx context.Context, owner, repo string, at time.Time) bool {
	return c.previewFresh(ctx, owner, repo, at, ReleaseCacheTTL)
}

// MobilePreviewFresh uses the Android history lifetime. Refreshing the
// history list alone does not invalidate independently verified details.
func (c *Client) MobilePreviewFresh(ctx context.Context, owner, repo string, at time.Time) bool {
	return c.previewFresh(ctx, owner, repo, at, mobilePreviewTTL)
}

func (c *Client) previewFresh(ctx context.Context, owner, repo string, at time.Time, ttl time.Duration) bool {
	if !freshPreview(at, ttl) {
		return false
	}
	var refresh time.Time
	return c.Store == nil || !c.loadCache(ctx, previewInvalidationPrefix+previewPath(owner, repo), &refresh) || !at.Before(refresh)
}

func (c *Client) previewPage(p *previewRepository, page int, ttl time.Duration) (previewPage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := p.pages[page]
	if !ok || !freshPreview(v.at, ttl) {
		return previewPage{}, false
	}
	v.rows = slices.Clone(v.rows)
	return v, true
}

func (c *Client) savePreviewPage(p *previewRepository, page int, v previewPage) {
	if page > previewPageLimit {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if page == previewFirstPage {
		clear(p.pages)
	}
	v.rows = slices.Clone(v.rows)
	p.pages[page] = v
}

// A live response can corroborate a complete scan, never establish
// completeness by itself. Compare every field, including upload state.
func (c *Client) confirmAssets(p *previewRepository, r *Release) {
	r.confirmedAssetsAt = time.Time{}
	if p == nil || len(r.Assets) == previewNoRows {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := p.assets[r.ID]
	if ok && v.tag == r.Tag && freshPreview(v.at, ReleasePreviewTTL) && sameListedAssets(v.rows, r.Assets) {
		r.confirmedAssetsAt = v.at
	}
}

// The embedded list may corroborate a complete scan, never replace it.
// A missing size decodes as zero, so recheck zero-byte files separately.
func sameListedAssets(complete, listed []Asset) bool {
	return len(complete) != previewNoRows && slices.Equal(complete, listed) &&
		!slices.ContainsFunc(complete, func(a Asset) bool { return a.Size == emptyAssetBytes })
}

// CheckedAssets is restricted to the exact scan verified by this live
// release response. Refresh, eviction and account changes revoke the proof.
func (s *SubscriptionSource) CheckedAssets(ctx context.Context, r Release) ([]Asset, bool) {
	if s.preview == nil || r.confirmedAssetsAt.IsZero() || ctx.Err() != nil || !s.Valid() {
		return nil, false
	}
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	v, ok := s.preview.assets[r.ID]
	if !ok || s.client.previews[previewPath(s.owner, s.repo)] != s.preview || v.tag != r.Tag || !v.at.Equal(r.confirmedAssetsAt) || !freshPreview(v.at, ReleasePreviewTTL) {
		return nil, false
	}
	return slices.Clone(v.rows), true
}

// Only complete official asset scans feed this preview cache.
func (s *SubscriptionSource) CachedAssets(ctx context.Context, r Release) (Release, bool) {
	if !s.foreground || s.preview == nil || ctx.Err() != nil || !s.Valid() {
		return Release{}, false
	}
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	v, ok := s.preview.assets[r.ID]
	if !ok || v.tag != r.Tag || !freshPreview(v.at, ReleasePreviewTTL) {
		return Release{}, false
	}
	r.Assets = slices.Clone(v.rows)
	r.Provider = sourceOfficialAPI
	r.Cached = true
	r.FetchedAt = v.at
	return r, true
}

func (s *SubscriptionSource) rememberAssets(scan *AssetScan) {
	if s.preview == nil {
		return
	}
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	p := s.preview
	if prior, ok := p.assets[scan.ReleaseID]; ok && prior.at.After(scan.StartedAt) {
		return
	}
	delete(p.assets, scan.ReleaseID)
	if scan.Status != AssetsComplete || !freshPreview(scan.StartedAt, ReleasePreviewTTL) || scan.StartedAt.Before(p.started) || len(scan.Assets) > previewAssetLimit {
		return
	}
	count := len(scan.Assets)
	for _, saved := range p.assets {
		count += len(saved.rows)
	}
	if count > previewAssetLimit || len(p.assets) >= previewReleaseLimit {
		clear(p.assets)
	}
	// Keep discovery counters on the scan only. Embedded release assets do
	// not include them in the identity checked by confirmAssets.
	rows := slices.Clone(scan.Assets)
	for i := range rows {
		rows[i].DownloadCount = nil
	}
	p.assets[scan.ReleaseID] = previewAssets{tag: scan.Tag, rows: rows, at: scan.StartedAt}
}
