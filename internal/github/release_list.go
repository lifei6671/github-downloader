package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	legacyTrackingPageSize = 5
	reducedReleasePageSize = 5
	minReleasePageSize     = 1
	MaxPickerPage          = 100
	nextReleaseLink        = `rel="next"`
	menuHeadPrefix         = "path-menu/"
)

type ReleaseListPage struct {
	Items              []Release
	Number, Size       int
	More               bool
	ETag, LastModified string
	FetchedAt          time.Time
	TrackingUpdated    bool `json:"-"`
	ConfirmedEmpty     bool `json:"-"` // A complete search traversal found no public releases.
	links              []string
	rawCount           int
	reduced            bool
}

func releasePageKey(prefix, owner, repo string, size, page int) string {
	return prefix + releasePageCachePrefix + fmt.Sprintf(releasePageURLFormat, owner, repo, size, page)
}

// A nil Items slice indicates a validated 304. An empty 200 response must
// remain distinguishable even if every release on this page is a draft.
func (c *Client) readList(ctx context.Context, q Query, a auth.Snapshot, page, size int, etag, modified string) (result ReleaseListPage, err error) {
	result, err = c.fetchListPage(ctx, q, a, page, size, etag, modified)
	// Tracking relies on a continuous sequence. Interactive search can
	// instead let the user explicitly advance past an empty page.
	if err == nil && result.More && result.rawCount == previewNoRows {
		return result, ErrSubscriptionPage
	}
	return result, err
}

func (c *Client) fetchListPage(ctx context.Context, q Query, a auth.Snapshot, page, size int, etag, modified string) (result ReleaseListPage, err error) {
	endpoint := fmt.Sprintf(releasePageURLFormat, q.Owner, q.Repo, size, page)
	req, err := apiRequest(network.SubscriptionRequest(ctx, q.Owner, q.Repo), endpoint)
	if err != nil {
		return result, err
	}
	if !a.Active {
		setValidators(req, etag, modified)
	}
	res, err := c.releaseREST(req, a, q.Owner, q.Repo)
	if err != nil {
		return result, metadataFailure(a, err)
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	result.Number, result.Size = page, size
	result.FetchedAt = time.Now()
	if !a.Active && res.StatusCode == http.StatusNotModified && (etag != emptyString || modified != emptyString) {
		return result, nil
	}
	var rows []Release
	if err = decodeLimitedAPI(res, &rows, network.ReleaseListResponseLimit); err != nil {
		return result, err
	}
	if rows == nil || len(rows) > size {
		return result, errors.New(errMsgInvalidReleaseList)
	}
	result.ETag, result.LastModified = res.Header.Get(headerETag), res.Header.Get(headerLastModified)
	result.links = res.Header.Values(previewLinkHeader)
	result.rawCount = len(rows)
	for _, link := range result.links {
		if strings.Contains(link, nextReleaseLink) {
			result.More = true
		}
	}
	result.Items = make([]Release, previewNoRows, len(rows))
	for _, r := range rows {
		if r.Draft {
			continue
		}
		if err = validateRelease(&r, Query{Owner: q.Owner, Repo: q.Repo, Tag: r.Tag}); err != nil {
			return result, err
		}
		r.FetchedAt = result.FetchedAt
		result.Items = append(result.Items, r)
	}
	return result, nil
}

func smallerListSize(size int, err error) (int, bool) {
	if size <= minReleasePageSize || !errors.Is(err, network.ErrSubscriptionPageSize) {
		return size, false
	}
	if size > reducedReleasePageSize {
		return reducedReleasePageSize, true
	}
	return minReleasePageSize, true
}

func (p *ReleaseListPage) summarize() {
	for i := range p.Items {
		p.Items[i].Assets = nil
		p.Items[i].Body = emptyString
	}
}

// Take a copy before summarize drops the body and assets. A reduced page
// establishes order, but its validators cannot be sent for a standard page.
func (p ReleaseListPage) trackedHead() Release {
	r := FirstPublished(p.Items)
	r.ETag, r.LastModified = emptyString, emptyString
	if p.Number == previewFirstPage && p.Size == ReleasesPageSize {
		r.ETag, r.LastModified = p.ETag, p.LastModified
	}
	return r
}

func (c *Client) saveMixed(ctx context.Context, q Query, r Release) error {
	c.mixedMu.Lock()
	defer c.mixedMu.Unlock()
	if previous, ok := c.readRelease(ctx, q, emptyString); ok && previous.FetchedAt.After(r.FetchedAt) {
		return nil
	}
	return c.Store.Put(ctx, releaseKey(q), r)
}

func (q Query) menuHead(bound int64) Query {
	q.repositoryID = bound
	q.cachePrefix += menuHeadPrefix
	return q
}

func (q Query) menuPageKey() string {
	return releasePageKey(q.cachePrefix, q.Owner, q.Repo, ReleasesPageSize, previewFirstPage)
}

// Older pickers saved only summaries. The first page proves order, while a
// matching official tag lookup supplies the missing body and assets.
func (c *Client) menuDetail(ctx context.Context, q Query, checked time.Time) (Release, bool) {
	var page ReleaseListPage
	key := q.menuPageKey()
	if !c.loadCache(ctx, key, &page) || page.Number != previewFirstPage || page.Size != ReleasesPageSize || !page.FetchedAt.After(checked) {
		return Release{}, false
	}
	head := page.trackedHead()
	if head.ID <= previewUnknownID || head.Provider != sourceOfficialAPI || !strings.EqualFold(head.Owner, q.Owner) || !strings.EqualFold(head.Repo, q.Repo) {
		return Release{}, false
	}
	q.Tag, q.includePrereleases = head.Tag, false
	detail, ok := c.readRelease(ctx, q, emptyString)
	if !ok || detail.Provider != sourceOfficialAPI || detail.ID != head.ID || detail.Prerelease != head.Prerelease ||
		!detail.PublishedAt.Equal(head.PublishedAt) || detail.FetchedAt.Before(head.FetchedAt) {
		return Release{}, false
	}
	detail.FetchedAt = page.FetchedAt
	detail.ETag, detail.LastModified = emptyString, emptyString
	return detail, true
}

// trackedRelease retains the full first eligible release. Subsequent pages
// cannot validate the first page, even when the first page was all drafts.
func (c *Client) trackedRelease(ctx context.Context, q Query, a auth.Snapshot) (Release, error) {
	preview := c.previewFor(q.Owner, q.Repo, q.repositoryID, a)
	previous, ok := c.readRelease(ctx, q, emptyString)
	var etag, modified string
	if ok && previous.Provider == sourceOfficialAPI && previous.ID > previewUnknownID && !previous.PublishedAt.IsZero() {
		etag, modified = previous.ETag, previous.LastModified
	}
	src := SubscriptionSource{owner: q.Owner, repo: q.Repo, id: q.repositoryID}
	key := q.menuPageKey()
	for page, size := previewFirstPage, ReleasesPageSize; page <= MaxPickerPage; {
		list, err := c.readList(ctx, q, a, page, size, etag, modified)
		etag, modified = emptyString, emptyString
		if smaller, retry := smallerListSize(size, err); retry {
			page, size = previewFirstPage, smaller
			continue
		}
		if err != nil {
			return Release{}, err
		}
		if list.Items == nil {
			// A 304 confirms only the exact page that supplied the validators.
			// Refresh its menu summary even after a manual check cleared memory.
			var saved ReleaseListPage
			if c.Store != nil && c.loadCache(ctx, key, &saved) && saved.Size == size && saved.Number == page &&
				saved.ETag == previous.ETag && saved.LastModified == previous.LastModified {
				saved.FetchedAt = list.FetchedAt
				if err := c.Store.Put(ctx, key, saved); err != nil {
					return Release{}, err
				}
			}
			previous.FetchedAt = list.FetchedAt
			return previous, nil
		}
		if id := c.ConfirmedRepositoryID(ctx, q.Owner, q.Repo); id > unsetID {
			c.observeReleases(ctx, q.Owner, q.Repo, id, list.Items, page == firstPage && !list.More, list.FetchedAt)
		}
		selected := list.trackedHead()
		list.summarize()
		list.reduced = size < ReleasesPageSize
		c.rememberPickerPage(preview, list)
		if selected.ID > previewUnknownID {
			if page == previewFirstPage && size == ReleasesPageSize {
				if c.Store != nil {
					if err := c.Store.Put(ctx, key, list); err != nil {
						return Release{}, err
					}
				}
			}
			c.confirmAssets(preview, &selected)
			return selected, nil
		}
		if !list.More {
			break
		}
		if more, err := src.next(list.links, slash+releasesSegment, size, page); err != nil || !more {
			return Release{}, ErrSubscriptionPage
		}
		page++
	}
	return Release{}, errors.New(errMsgInvalidReleaseResponse)
}

// ListReleases returns summaries only.
func (c *Client) ListReleases(ctx context.Context, owner, repo string, page int) ([]Release, error) {
	list, err := c.MenuReleases(ctx, owner, repo, page, ReleasesPageSize)
	return list.Items, err
}

func (c *Client) cachedRepositoryMenu(ctx context.Context, q Query, page, size int) (ReleaseListPage, bool) {
	key := releasePageKey(q.cachePrefix, q.Owner, q.Repo, size, page)
	var saved ReleaseListPage
	if c.Store == nil || !c.loadCache(ctx, key, &saved) || saved.Number != page || saved.Size != size ||
		!freshPreview(saved.FetchedAt, pickerPageTTL) || !c.PreviewFresh(ctx, q.Owner, q.Repo, saved.FetchedAt) {
		return ReleaseListPage{}, false
	}
	bound, err := c.Store.ReleaseCacheID(ctx, previewPath(q.Owner, q.Repo))
	if err != nil || bound != unsetID && bound != q.repositoryID {
		return ReleaseListPage{}, false
	}
	for i := range saved.Items {
		if c.checkRevocation(ctx, q, saved.Items[i]) != nil {
			return ReleaseListPage{}, false
		}
		saved.Items[i].RepositoryID = q.repositoryID
	}
	return saved, true
}

// RepositoryMenuReleases never joins an unverified path preview. Only the
// first verified page can establish the mixed tracking head.
func (c *Client) RepositoryMenuReleases(ctx context.Context, owner, repo string, id int64, page, size int) (ReleaseListPage, error) {
	if id == unsetID {
		return c.MenuReleases(ctx, owner, repo, page, size)
	}
	if id < unsetID || !validRepo(owner, repo) {
		return ReleaseListPage{}, ErrSubscriptionIdentity
	}
	q := repositoryQuery(owner, repo, id, emptyString, true)
	if saved, ok := c.cachedRepositoryMenu(ctx, q, page, size); ok {
		return saved, nil
	}
	list, err := c.searchSelection(owner, repo, id).readMenu(ctx, page, size)
	if err != nil {
		return ReleaseListPage{}, err
	}
	if c.Store != nil && list.Number == previewFirstPage {
		if head := list.trackedHead(); head.ID > unsetID {
			if err := c.SaveRepositoryRelease(ctx, id, head, emptyString, true); err != nil {
				return ReleaseListPage{}, err
			}
			list.TrackingUpdated = true
		}
	}
	list.summarize()
	if c.Store != nil {
		key := releasePageKey(q.cachePrefix, owner, repo, list.Size, list.Number)
		if err := c.Store.Put(ctx, key, list); err != nil {
			return ReleaseListPage{}, err
		}
	}
	return list, nil
}

func (c *Client) MenuReleases(ctx context.Context, owner, repo string, page, size int) (ReleaseListPage, error) {
	if !validRepo(owner, repo) || page < previewFirstPage || page > MaxPickerPage || (size != ReleasesPageSize && size != reducedReleasePageSize && size != minReleasePageSize) {
		return ReleaseListPage{}, errors.New(errMsgInvalidReleasePage)
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	prefix, id, err := c.releaseIdentity(ctx, owner, repo)
	if err != nil {
		return ReleaseListPage{}, err
	}
	a := c.account()
	p := c.previewFor(owner, repo, id, a)
	if a.Active {
		bound, stop := c.Account.Bind(ctx, a.Generation)
		defer stop()
		ctx = bound
	}
	if currentCheck(ctx) == nil {
		ctx = WithReleaseCheck(ctx)
	}
	requestedSize := size
	// A path-only picker may supply unbound downloads but must not overwrite
	// a card's tracking snapshot.
	q := Query{Owner: owner, Repo: repo, cachePrefix: prefix, includePrereleases: true}.menuHead(id)
	for {
		if cached, ok := c.previewPage(p, page, pickerPageTTL); ok && ctx.Err() == nil && (cached.size == size || page == previewFirstPage && cached.reduced && cached.size < size) {
			return ReleaseListPage{Items: cached.rows, Number: page, Size: cached.size, More: cached.more, FetchedAt: cached.at}, nil
		}
		key := releasePageKey(prefix, owner, repo, size, page)
		var saved ReleaseListPage
		if c.Store != nil && c.loadCache(ctx, key, &saved) && saved.Size == size && saved.Number == page {
			if freshPreview(saved.FetchedAt, pickerPageTTL) && c.PreviewFresh(ctx, owner, repo, saved.FetchedAt) {
				return saved, nil
			}
		} else {
			saved = ReleaseListPage{}
		}
		list, err := c.readList(ctx, q, a, page, size, saved.ETag, saved.LastModified)
		publicFallback := canReadPublicRelease(ctx, err)
		if publicFallback {
			list, err = c.readList(ctx, q, auth.Snapshot{}, page, size, emptyString, emptyString)
		}
		if smaller, retry := smallerListSize(size, err); retry {
			page = (page-previewFirstPage)*size/smaller + previewFirstPage
			size = smaller
			if page > MaxPickerPage {
				return ReleaseListPage{}, errors.New(errMsgInvalidReleasePage)
			}
			continue
		}
		if err != nil {
			return ReleaseListPage{}, err
		}
		var head Release
		if list.Items == nil {
			saved.FetchedAt = list.FetchedAt
			list = saved
			if page == previewFirstPage && size == ReleasesPageSize {
				previous, ok := c.readRelease(ctx, q, emptyString)
				if ok && previous.ID == FirstPublished(saved.Items).ID && previous.ETag == saved.ETag && previous.LastModified == saved.LastModified {
					head = previous
					head.FetchedAt = list.FetchedAt
				}
			}
		} else {
			if verified := c.ConfirmedRepositoryID(ctx, owner, repo); !publicFallback && verified > unsetID {
				c.observeReleases(ctx, owner, repo, verified, list.Items, page == firstPage && !list.More, list.FetchedAt)
			}
			if page == previewFirstPage {
				head = list.trackedHead()
			}
			if !publicFallback && page <= previewPageLimit {
				c.mu.Lock()
				c.picker = pickerDetails{prefix: prefix, page: page, rows: slices.Clone(list.Items)}
				c.mu.Unlock()
			}
			list.summarize()
			list.reduced = size < requestedSize
			// Keep anonymous rows out of the account's subscription preview.
			if !publicFallback {
				c.rememberPickerPage(p, list)
			}
		}
		if c.Store != nil {
			if err = c.Store.Put(ctx, key, list); err != nil {
				return ReleaseListPage{}, err
			}
			if head.ID > previewUnknownID {
				if err = c.saveMixed(ctx, q, head); err != nil {
					return ReleaseListPage{}, err
				}
				list.TrackingUpdated = true
			}
		}
		return list, nil
	}
}
