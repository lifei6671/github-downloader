package github

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

// SearchSelection owns a private preview. Browsing cannot update the library's
// shared picker, tracking caches, or in-flight requests for the same path.
type SearchSelection struct {
	ID          int64
	Owner, Repo string
	// Initial snapshots only. A subsequent lookup must recheck freshness.
	CachedLatest *Release
	CachedEmpty  bool
	source       SubscriptionSource
	shared       *Client
	parentMu     sync.Mutex // Only the parent lookup is shared, never the document or release transfer.
	parent       Repository
	check        atomic.Pointer[ReleaseCheck]
	revision     uint64
	invalid      atomic.Bool
	emptyThrough atomic.Int64
	firstMenu    atomic.Pointer[searchMenuPage]
}

type searchMenuPage struct {
	ReleaseListPage
	missingLatest bool
}

func (c *Client) searchSelection(owner, repo string, id int64) *SearchSelection {
	return &SearchSelection{
		Owner: owner, Repo: repo, ID: id, shared: c, revision: c.repositoryRevision(owner, repo).rejection,
		source: SubscriptionSource{
			client:  &Client{HTTP: c.HTTP, Account: c.Account},
			account: c.account(), owner: owner, repo: repo, foreground: true,
		},
	}
}

// LookupRepositoryRelease reads an exact tag or the stable head for a known
// repository. This lookup publishes the detail without recording a search.
func (c *Client) LookupRepositoryRelease(ctx context.Context, q Query, id int64, refresh bool) (Release, error) {
	if id <= unsetID || !validRepo(q.Owner, q.Repo) {
		return Release{}, ErrSubscriptionIdentity
	}
	s := c.searchSelection(q.Owner, q.Repo, id)
	r, err := s.Release(ctx, q.Tag, refresh)
	if err != nil {
		return r, err
	}
	return r, s.Publish(ctx, r)
}

// VerifyRepository always checks the public parent before a subscription write.
func (c *Client) VerifyRepository(ctx context.Context, owner, repo string, id int64) error {
	if id <= unsetID || !validRepo(owner, repo) {
		return ErrSubscriptionIdentity
	}
	s := c.searchSelection(owner, repo, id)
	_, err := s.verify(ctx)
	return err
}

// SelectRepository can bind an existing official snapshot by ID and path.
// An unknown ID always requires an official public parent lookup.
func (c *Client) SelectRepository(ctx context.Context, owner, repo string, id int64) (*SearchSelection, error) {
	if !validRepo(owner, repo) || id < unsetID {
		return nil, ErrSubscriptionIdentity
	}
	s := c.searchSelection(owner, repo, id)
	cached := s.loadSnapshots(ctx)
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	if cached || s.CachedEmpty {
		// The snapshot may be stale. Release checks freshness before use.
		// No live check is issued here, so any network read must verify first.
		return s, nil
	}
	s.check.Store(NewReleaseCheck())
	parent, err := s.verify(ctx)
	if err != nil {
		return nil, err
	}
	s.parent = parent
	s.ID = parent.ID
	s.Owner, s.Repo, _ = strings.Cut(parent.FullName, slash)
	if id == unsetID {
		s.loadSnapshots(ctx)
	}
	return s, nil
}

func (s *SearchSelection) loadSnapshots(ctx context.Context) bool {
	if s.ID == unsetID {
		return false
	}
	latest, cached := s.shared.CachedRepositoryRelease(ctx, s.Owner, s.Repo, s.ID, emptyString, false)
	if cached && !latest.Fallback && s.shared.PreviewFresh(ctx, s.Owner, s.Repo, latest.FetchedAt) {
		s.CachedLatest = &latest
	}
	s.CachedEmpty = !cached && s.StillEmpty(ctx)
	return cached
}

// StillEmpty includes empty results first observed while the README was open.
func (s *SearchSelection) StillEmpty(ctx context.Context) bool {
	return s.shared.cachedEmptyReleases(ctx, s.Owner, s.Repo, s.ID)
}

// FreshForUse excludes transport fallbacks even when a preview was
// explicitly invalidated before its normal expiration.
func (r Release) FreshForUse() bool {
	return !r.Fallback && freshPreview(r.FetchedAt, ReleaseCacheTTL)
}

// Rejected is independent of the account and document-cache generations.
func (s *SearchSelection) Rejected() bool {
	return s.invalid.Load() || s.revision != s.shared.repositoryRevision(s.Owner, s.Repo).rejection
}

// Valid rejects a previous account generation even after re-login.
func (s *SearchSelection) Valid() bool {
	return !s.Rejected() && s.source.Valid()
}

func (s *SearchSelection) ready(ctx context.Context) error {
	if s.Rejected() {
		return ErrSubscriptionIdentity
	}
	if !s.source.Valid() {
		return auth.ErrChanged
	}
	return ctx.Err()
}

func (s *SearchSelection) revoke(ctx context.Context, cause error) error {
	s.invalid.Store(true)
	if s.ID == unsetID {
		return cause
	}
	return errors.Join(cause, s.shared.InvalidateRepositoryRelease(ctx, s.Owner, s.Repo, s.ID))
}

// ReleaseAccessDenied distinguishes a policy denial from a quota response.
func ReleaseAccessDenied(err error) bool {
	var status *network.StatusError
	return errors.As(err, &status) && status.Status == http.StatusForbidden && !errors.Is(err, network.ErrBudget)
}

func releaseNotFound(err error) bool {
	var status *network.StatusError
	return errors.As(err, &status) && status.Status == http.StatusNotFound && !errors.Is(err, network.ErrBudget)
}

// RepositoryUnavailable applies to a public parent lookup, not a release URL.
func RepositoryUnavailable(err error) bool {
	var status *network.StatusError
	return errors.As(err, &status) && (status.Status == http.StatusNotFound ||
		status.Status == http.StatusMovedPermanently || status.Status == http.StatusPermanentRedirect)
}

func (s *SearchSelection) rejectParent(ctx context.Context, cause error) error {
	s.invalid.Store(true)
	if s.ID == unsetID {
		return cause
	}
	return errors.Join(cause, s.shared.rejectRepositoryAt(ctx, s.Owner, s.Repo, s.ID, s.revision))
}

type verifiedSearchParent struct{}

// WithSearchParent lets the caller keep a verified public observation even
// when the subsequent release lookup fails. Cached releases never report one.
func WithSearchParent(ctx context.Context, receive func(Repository) error) context.Context {
	return context.WithValue(ctx, verifiedSearchParent{}, receive)
}

func (s *SearchSelection) verify(ctx context.Context) (Repository, error) {
	var parent publicRepository
	if _, err := s.source.get(ctx, emptyString, &parent); err != nil {
		if RepositoryUnavailable(err) {
			return Repository{}, s.rejectParent(ctx, errors.Join(ErrSubscriptionIdentity, err))
		}
		if ReleaseAccessDenied(err) {
			return Repository{}, s.rejectParent(ctx, err)
		}
		return Repository{}, err
	}
	if !parent.public() || parent.ID <= unsetID || (s.ID != unsetID && s.ID != parent.ID) || !strings.EqualFold(parent.FullName, s.Owner+slash+s.Repo) {
		return Repository{}, s.rejectParent(ctx, ErrSubscriptionIdentity)
	}
	if err := s.shared.confirmRepositoryIdentity(ctx, s.Owner, s.Repo, parent.ID, s.revision); err != nil {
		return Repository{}, err
	}
	parent.FetchedAt = time.Now().UTC()
	if receive, ok := ctx.Value(verifiedSearchParent{}).(func(Repository) error); ok {
		if err := receive(parent.Repository); err != nil {
			return Repository{}, err
		}
	}
	return parent.Repository, nil
}

func (s *SearchSelection) query(tag string) Query {
	return repositoryQuery(s.Owner, s.Repo, s.ID, tag, false)
}

// CheckIdentity applies conflicts discovered by other readers since the dialog
// opened. An old check must never override evidence of an identity change.
func (s *SearchSelection) CheckIdentity(ctx context.Context) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	err := s.shared.CheckRepositoryIdentity(ctx, s.Owner, s.Repo, s.ID)
	if errors.Is(err, ErrSubscriptionIdentity) {
		s.invalid.Store(true)
	}
	return err
}

func (s *SearchSelection) releaseCheck(ctx context.Context, recheck bool) (*ReleaseCheck, error) {
	s.parentMu.Lock()
	defer s.parentMu.Unlock()
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	check := s.check.Swap(nil)
	if !recheck && check != nil && s.shared.previewFresh(ctx, s.Owner, s.Repo, check.started, releaseCheckTTL-releaseTimeout) {
		return check, s.CheckIdentity(ctx)
	}
	// A new operation may resolve a persisted conflict only with live proof.
	// The revision check above still rejects any pre-conflict session.
	parent, err := s.verify(ctx)
	if err != nil {
		return nil, err
	}
	s.parent = parent
	return NewReleaseCheck(), nil
}

func (s *SearchSelection) read(ctx context.Context, recheck bool, fn func(context.Context) error) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(network.FirstHop(ctx), releaseTimeout)
	defer cancel()
	a := s.source.account
	if a.Active {
		bound, stop := s.shared.Account.Bind(ctx, a.Generation)
		defer stop()
		ctx = bound
	}
	check, err := s.releaseCheck(ctx, recheck)
	if err != nil {
		return err
	}
	ctx = check.Context(ctx)
	private := s.source.client
	private.verifiedParent(ctx, private.previewFor(s.Owner, s.Repo, s.ID, a))
	if err := fn(ctx); err != nil {
		if ReleaseAccessDenied(err) {
			return s.revoke(ctx, err)
		}
		return err
	}
	return s.CheckIdentity(ctx)
}

func (s *SearchSelection) cached(ctx context.Context, tag string, stale bool) (Release, bool) {
	r, ok := s.shared.CachedRepositoryRelease(ctx, s.Owner, s.Repo, s.ID, tag, false)
	if !ok || !stale && !s.shared.PreviewFresh(ctx, s.Owner, s.Repo, r.FetchedAt) {
		return Release{}, false
	}
	r.searchTag = tag
	return r, true
}

// Release returns an official detail without publishing it. A 404 is preserved
// for the caller to distinguish a missing latest from an unavailable tag.
func (s *SearchSelection) Release(ctx context.Context, tag string, refresh bool) (Release, error) {
	return s.release(ctx, tag, refresh, time.Time{})
}

// LatestSince binds an exact lookup without replacing it with an older
// verified preview. A failed confirmation cannot authorize an old file.
func (s *SearchSelection) LatestSince(ctx context.Context, displayed time.Time) (Release, error) {
	return s.release(ctx, emptyString, false, displayed)
}

func (s *SearchSelection) release(ctx context.Context, tag string, refresh bool, notBefore time.Time) (Release, error) {
	if !refresh {
		if cached, ok := s.cached(ctx, tag, false); ok && !cached.FetchedAt.Before(notBefore) {
			if err := s.CheckIdentity(ctx); err != nil {
				return Release{}, err
			}
			return cached, nil
		}
	}
	q := s.query(tag)
	var r Release
	err := s.read(ctx, refresh || tag != emptyString, func(ctx context.Context) error {
		var err error
		r, err = s.source.client.fetchFor(ctx, q, s.source.account)
		if err != nil {
			if tag == emptyString && releaseNotFound(err) {
				if !refresh {
					s.check.Store(currentCheck(ctx))
				}
				err = errors.Join(err, ErrReleaseWithdrawn)
			}
			if errors.Is(err, ErrReleaseWithdrawn) {
				// Marketplace plans and legacy library heads may exist even
				// when this selection has never cached a detail.
				return errors.Join(err, s.shared.WithdrawRelease(ctx, s.Owner, s.Repo, s.ID, tag))
			}
			return err
		}
		if r.ID <= unsetID {
			return ErrSubscriptionPage
		}
		r.FetchedAt = time.Now()
		return nil
	})
	if err != nil {
		// Re-read after transport failure: a concurrent identity change may
		// have revoked the snapshot while this request was running.
		if CanReuseRelease(ctx, err) {
			if cached, ok := s.cached(ctx, tag, true); ok && !cached.FetchedAt.Before(notBefore) {
				if denied := s.CheckIdentity(ctx); denied != nil {
					return Release{}, denied
				}
				cached.Fallback = true
				if refresh {
					// A manual refresh must still report the failed attempt.
					return cached, err
				}
				return cached, nil
			}
		}
		return Release{}, err
	}
	r.RepositoryID, r.searchTag = s.ID, tag
	return r, nil
}

// Keep full details until the caller decides whether to update tracking.
func (s *SearchSelection) readMenu(ctx context.Context, page, size int) (ReleaseListPage, error) {
	if page < previewFirstPage || page > MaxPickerPage || (size != ReleasesPageSize && size != reducedReleasePageSize && size != minReleasePageSize) {
		return ReleaseListPage{}, errors.New(errMsgInvalidReleasePage)
	}
	var list ReleaseListPage
	err := s.read(ctx, page != previewFirstPage, func(ctx context.Context) error {
		for {
			var err error
			list, err = s.source.client.fetchListPage(ctx, s.query(emptyString), s.source.account, page, size, emptyString, emptyString)
			smaller, retry := smallerListSize(size, err)
			if !retry {
				if err == nil && page == previewFirstPage {
					// The header menu may be the first half of a latest lookup.
					s.check.Store(currentCheck(ctx))
				}
				return err
			}
			page = (page-previewFirstPage)*size/smaller + previewFirstPage
			size = smaller
			if page > MaxPickerPage {
				return errors.New(errMsgInvalidReleasePage)
			}
		}
	})
	if err != nil {
		return ReleaseListPage{}, err
	}
	for i := range list.Items {
		list.Items[i].RepositoryID = s.ID
	}
	page, size = list.Number, list.Size
	// Follow consecutive empty pages only. A draft-only page can have a
	// successor, and a later page by itself says nothing about earlier ones.
	previous := s.emptyThrough.Swap(previewNoRows)
	if len(list.Items) == previewNoRows && (page == previewFirstPage || int64((page-previewFirstPage)*size) == previous) {
		if list.More {
			s.emptyThrough.Store(int64(page * size))
		} else {
			if err := s.shared.RecordEmptyReleases(ctx, s.Owner, s.Repo, s.ID, list.FetchedAt); err != nil {
				return ReleaseListPage{}, err
			}
			list.ConfirmedEmpty = true
		}
	} else if len(list.Items) != previewNoRows {
		s.shared.observeReleases(ctx, s.Owner, s.Repo, s.ID, list.Items, page == firstPage && !list.More, list.FetchedAt)
	}
	return list, nil
}

// LatestOrMenu remembers a missing stable head only after its lookup.
// Opening the menu alone cannot prove that there is no stable release.
func (s *SearchSelection) LatestOrMenu(ctx context.Context) (Release, *ReleaseListPage, error) {
	if list, err := s.cachedMenu(ctx, true); err != nil || list != nil {
		return Release{}, list, err
	}
	r, err := s.Release(ctx, emptyString, false)
	if errors.Is(err, ErrSubscriptionIdentity) || !releaseNotFound(err) {
		return r, nil, err
	}
	list, err := s.Menu(ctx, previewFirstPage, ReleasesPageSize)
	s.check.Store(nil)
	if err != nil {
		return Release{}, nil, err
	}
	if !list.ConfirmedEmpty {
		s.firstMenu.Store(&searchMenuPage{ReleaseListPage: list, missingLatest: true})
	}
	return Release{}, &list, nil
}

func (s *SearchSelection) cachedMenu(ctx context.Context, requireMissing bool) (*ReleaseListPage, error) {
	page := s.firstMenu.Load()
	if page == nil || requireMissing && !page.missingLatest {
		return nil, nil
	}
	if err := s.CheckIdentity(ctx); err != nil {
		return nil, err
	}
	if !s.shared.previewFresh(ctx, s.Owner, s.Repo, page.FetchedAt, pickerPageTTL) {
		return nil, nil
	}
	if latest, ok := s.cached(ctx, emptyString, false); ok && latest.FetchedAt.After(page.FetchedAt) {
		// A successful lookup of the same release does not invalidate its
		// menu. A new head or a previous 404 does change the result.
		if page.missingLatest || !slices.ContainsFunc(page.Items, func(row Release) bool {
			return row.ID == latest.ID && row.Tag == latest.Tag && row.Prerelease == latest.Prerelease && row.UpdatedAt.Equal(latest.UpdatedAt)
		}) {
			return nil, nil
		}
	}
	// A tag can disappear after the list arrived. Check all withdrawals in
	// one local read, without changing the page held by another consumer.
	list := page.ReleaseListPage
	list.Items = slices.Clone(list.Items)
	if db := s.shared.Store; db != nil {
		keys := make([]string, len(list.Items))
		for i, item := range list.Items {
			keys[i] = withdrawnReleaseKey(s.Owner, s.Repo, s.ID, item.Tag)
		}
		values := make(store.Settings, len(keys))
		if err := db.ReadSettings(ctx, keys, values); err != nil {
			return nil, err
		}
		visible := list.Items[:emptyCount]
		for i, item := range list.Items {
			if values[keys[i]] != nil {
				var at time.Time
				if err := values.Get(keys[i], &at); err != nil {
					return nil, err
				}
				if !list.FetchedAt.After(at) {
					continue
				}
			}
			visible = append(visible, item)
		}
		list.Items = visible
	}
	return &list, nil
}

// Menu returns only visible releases. A draft-only page may still have a next page.
func (s *SearchSelection) Menu(ctx context.Context, page, size int) (ReleaseListPage, error) {
	first := page == previewFirstPage && size == ReleasesPageSize
	if first {
		list, err := s.cachedMenu(ctx, false)
		if err != nil {
			return ReleaseListPage{}, err
		}
		if list != nil {
			return *list, nil
		}
	}
	list, err := s.readMenu(ctx, page, size)
	if err != nil {
		return ReleaseListPage{}, err
	}
	list.summarize()
	if first && !list.ConfirmedEmpty {
		s.firstMenu.Store(&searchMenuPage{ReleaseListPage: list})
	}
	return list, nil
}

// DownloadReplacement checks only local records. Nil means the displayed
// snapshot can be used. A newer, different release requires a manual choice.
func (c *Client) DownloadReplacement(ctx context.Context, r Release, tag string, recommended bool) (*Release, error) {
	if recommended && (!r.FreshForUse() || !c.PreviewFresh(ctx, r.Owner, r.Repo, r.FetchedAt)) {
		return nil, ErrReleaseWithdrawn
	}
	if r.RepositoryID == unsetID {
		if recommended {
			return nil, ErrReleaseWithdrawn
		}
		return nil, ctx.Err()
	}
	if err := c.CheckRepositoryIdentity(ctx, r.Owner, r.Repo, r.RepositoryID); err != nil {
		return nil, err
	}
	if err := c.CheckRepositoryRelease(ctx, r, tag, false); err != nil {
		return nil, err
	}
	// Prefer the current stable head if it moved. For the same tag an
	// exact or mixed lookup can have observed a newer set of files.
	current := r
	if tag == emptyString {
		if head, ok := c.CachedRepositoryRelease(ctx, r.Owner, r.Repo, r.RepositoryID, tag, false); ok && head.FetchedAt.After(r.FetchedAt) {
			current = head
		}
	}
	if exact, ok := c.CachedRepositoryRelease(ctx, r.Owner, r.Repo, r.RepositoryID, current.Tag, false); ok && exact.FetchedAt.After(current.FetchedAt) {
		current = exact
	}
	if current.ID == r.ID && current.Tag == r.Tag && current.UpdatedAt.Equal(r.UpdatedAt) && current.Prerelease == r.Prerelease && slices.Equal(current.Assets, r.Assets) {
		return nil, ctx.Err()
	}
	if !current.FreshForUse() || !c.PreviewFresh(ctx, current.Owner, current.Repo, current.FetchedAt) || tag == emptyString && current.Prerelease {
		return nil, ErrReleaseWithdrawn
	}
	if err := c.CheckRepositoryRelease(ctx, current, tag, false); err != nil {
		return nil, err
	}
	return &current, ctx.Err()
}

// Publish stores an accepted detail only under its verified ID. A chosen tag
// cannot become either the stable latest or the mixed tracking head.
func (s *SearchSelection) Publish(ctx context.Context, r Release) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	if r.RepositoryID != s.ID || r.Owner != s.Owner || r.Repo != s.Repo {
		return ErrSubscriptionIdentity
	}
	return s.shared.SaveRepositoryRelease(ctx, s.ID, r, r.searchTag, false)
}
