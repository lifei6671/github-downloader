package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

// SearchSelection owns a private preview. Browsing cannot update the library's
// shared picker, tracking caches, or in-flight requests for the same path.
type SearchSelection struct {
	ID          int64
	Owner, Repo string
	// CachedEmpty is a snapshot for the initial "view releases" action only.
	CachedEmpty  bool
	source       SubscriptionSource
	shared       *Client
	check        atomic.Pointer[ReleaseCheck]
	invalid      atomic.Bool
	emptyThrough atomic.Int64
}

func (c *Client) searchSelection(owner, repo string, id int64) *SearchSelection {
	return &SearchSelection{
		Owner: owner, Repo: repo, ID: id, shared: c,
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
	_, cached := c.CachedRepositoryRelease(ctx, owner, repo, id, emptyString, false)
	s.CachedEmpty = !cached && c.cachedEmptyReleases(ctx, owner, repo, id)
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
	s.ID = parent.ID
	s.Owner, s.Repo, _ = strings.Cut(parent.FullName, slash)
	if id == unsetID {
		s.CachedEmpty = c.cachedEmptyReleases(ctx, s.Owner, s.Repo, s.ID)
	}
	return s, nil
}

// Valid rejects a previous account generation even after re-login.
func (s *SearchSelection) Valid() bool {
	return !s.invalid.Load() && s.source.Valid()
}

func (s *SearchSelection) ready(ctx context.Context) error {
	if s.invalid.Load() {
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

// RepositoryUnavailable applies to a public parent lookup, not a release URL.
func RepositoryUnavailable(err error) bool {
	var status *network.StatusError
	return errors.As(err, &status) && (status.Status == http.StatusNotFound ||
		status.Status == http.StatusMovedPermanently || status.Status == http.StatusPermanentRedirect)
}

func (s *SearchSelection) rejectParent(ctx context.Context, cause error) error {
	if s.ID != unsetID && s.shared.Store != nil {
		key := parentConflictKey(s.Owner, s.Repo, s.ID)
		cause = errors.Join(cause, s.shared.Store.Put(ctx, key, true))
	}
	return s.revoke(ctx, cause)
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
	return parent.Repository, s.shared.confirmRepositoryIdentity(ctx, s.Owner, s.Repo, parent.ID)
}

func (s *SearchSelection) query(tag string) Query {
	return repositoryQuery(s.Owner, s.Repo, s.ID, tag, false)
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
	// Consume a live check once. A missing latest can pass it to the
	// first-page picker, but opening a new menu must verify the ID again.
	check := s.check.Swap(nil)
	if check == nil || recheck || !freshPreview(check.started, releaseCheckTTL-releaseTimeout) {
		if _, err := s.verify(ctx); err != nil {
			return err
		}
		check = NewReleaseCheck()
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
	return s.ready(ctx)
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
	if !refresh {
		if cached, ok := s.cached(ctx, tag, false); ok {
			if err := s.ready(ctx); err != nil {
				return Release{}, err
			}
			s.check.Store(nil)
			return cached, nil
		}
	}
	q := s.query(tag)
	var r Release
	err := s.read(ctx, refresh || tag != emptyString, func(ctx context.Context) error {
		var err error
		r, err = s.source.client.fetchFor(ctx, q, s.source.account)
		if err != nil {
			var status *network.StatusError
			if errors.As(err, &status) && status.Status == http.StatusNotFound {
				if !refresh && tag == emptyString {
					s.check.Store(currentCheck(ctx))
				}
				// Marketplace plans and legacy library heads may exist even
				// when this selection has never cached a detail.
				return errors.Join(err, ErrReleaseWithdrawn, s.shared.WithdrawRelease(ctx, s.Owner, s.Repo, s.ID, tag))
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
			if cached, ok := s.cached(ctx, tag, true); ok {
				if denied := s.ready(ctx); denied != nil {
					return Release{}, denied
				}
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

// Menu returns only visible releases. A draft-only page may still have a next page.
func (s *SearchSelection) Menu(ctx context.Context, page, size int) (ReleaseListPage, error) {
	list, err := s.readMenu(ctx, page, size)
	if err != nil {
		return ReleaseListPage{}, err
	}
	list.summarize()
	return list, nil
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
