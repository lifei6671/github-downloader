package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

// SubscriptionSource binds one bounded scan to a verified public repository
// and a single account generation. It never requests web or relay metadata.
type SubscriptionSource struct {
	Topics          []string
	Parent          Repository // Populated only when this scan verified the public parent.
	client          *Client
	presenceCache   *Client
	account         auth.Snapshot
	owner, repo     string
	id              int64
	foreground      bool
	keepReleaseBody bool
	preview         *previewRepository
	compareHead     *Release
	headMatched     bool
}

var ErrSubscriptionIdentity = errors.New(errMsgSubscriptionRepository)
var ErrSubscriptionPage = errors.New(errMsgSubscriptionPage)
var ErrReleaseWithdrawn = errors.New(errMsgReleaseWithdrawn)

func (c *Client) SubscriptionSource(ctx context.Context, owner, repo string, id int64) (*SubscriptionSource, error) {
	return c.subscriptionSource(ctx, owner, repo, id, false)
}

// HistoryPreviewSource is reserved for a user-initiated scan. Approval and
// subsequent background processing still use SubscriptionSource.
func (c *Client) HistoryPreviewSource(ctx context.Context, owner, repo string, id int64) (*SubscriptionSource, error) {
	return c.subscriptionSource(ctx, owner, repo, id, true)
}

func (c *Client) subscriptionSource(ctx context.Context, owner, repo string, id int64, foreground bool) (*SubscriptionSource, error) {
	if !validRepo(owner, repo) || id <= unsetID {
		return nil, ErrSubscriptionIdentity
	}
	s := &SubscriptionSource{client: c, presenceCache: c, account: c.account(), owner: owner, repo: repo, id: id, foreground: foreground}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.preview = c.previewFor(owner, repo, id, s.account)
	c.mu.Lock()
	check := currentCheck(ctx)
	verified := foreground && s.preview.verified || check != nil && s.preview.identityCheck == check
	c.mu.Unlock()
	if verified && s.Valid() {
		return s, nil
	}
	revision := c.repositoryRevision(owner, repo).rejection
	var parent publicRepository
	if _, err := s.get(ctx, emptyString, &parent); err != nil {
		return nil, err
	}
	if !parent.public() || parent.ID != id || !strings.EqualFold(parent.FullName, owner+slash+repo) {
		c.mu.Lock()
		if path := previewPath(owner, repo); c.previews[path] == s.preview {
			delete(c.previews, path)
		}
		c.mu.Unlock()
		return nil, ErrSubscriptionIdentity
	}
	if err := c.confirmRepositoryIdentity(ctx, owner, repo, id, revision); err != nil {
		return nil, err
	}
	s.Parent = parent.Repository
	s.Parent.FetchedAt = time.Now().UTC()
	s.Topics = parent.Topics
	c.verifiedParent(ctx, s.preview)
	return s, nil
}

// CatalogSource always binds a user request to fresh public repository metadata.
func (c *Client) CatalogSource(ctx context.Context, owner, repo string, id int64) (*SubscriptionSource, Repository, error) {
	revision := c.repositoryRevision(owner, repo).rejection
	fresh := &Client{HTTP: c.HTTP, Account: c.Account}
	src, err := fresh.HistoryPreviewSource(ctx, owner, repo, id)
	if err != nil {
		return nil, Repository{}, err
	}
	if err := c.confirmRepositoryIdentity(ctx, owner, repo, id, revision); err != nil {
		return nil, Repository{}, err
	}
	src.keepReleaseBody = true
	src.presenceCache = c
	return src, src.Parent, nil
}

func (s *SubscriptionSource) Valid() bool {
	a := s.client.account()
	return a.Generation == s.account.Generation && a.Active == s.account.Active && a.ID == s.account.ID
}

// AccountIdentity identifies the authorization context bound to this scan.
func (s *SubscriptionSource) AccountIdentity() (int64, uint64, bool) {
	return s.account.ID, s.account.Generation, s.account.Active
}

func (s *SubscriptionSource) get(ctx context.Context, tail string, out any) (links []string, err error) {
	if !s.foreground {
		ctx = network.Background(ctx)
	}
	ctx, cancel := context.WithTimeout(network.SubscriptionRequest(ctx, s.owner, s.repo), releaseTimeout)
	defer cancel()
	if s.account.Active {
		bound, stop := s.client.Account.Bind(ctx, s.account.Generation)
		defer stop()
		ctx = bound
	}
	if !s.Valid() {
		return nil, auth.ErrChanged
	}
	req, err := apiRequest(network.FirstHop(ctx), repositoryAPIBase+s.owner+slash+s.repo+tail)
	if err != nil {
		return nil, err
	}
	res, err := s.client.rest(req, s.account)
	if err != nil {
		return nil, metadataFailure(s.account, err)
	}
	defer func() { err = errors.Join(err, res.Body.Close()) }()
	if err = network.CheckStatus(res); err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, ErrSubscriptionPage
	}
	limit := network.RepositoryResponseLimit(req.URL)
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+responseOverflowByte))
	if err != nil {
		return nil, err
	}
	if len(data) > int(limit) {
		return nil, network.ErrSubscriptionPageSize
	}
	if err = json.Unmarshal(data, out); err != nil {
		return nil, err
	}
	if !s.Valid() {
		return nil, auth.ErrChanged
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return res.Header.Values(previewLinkHeader), nil
}

func (s *SubscriptionSource) next(links []string, tail string, size, page int) (bool, error) {
	more := false
	for _, header := range links {
		for _, part := range strings.Split(header, linkSeparator) {
			raw, rel, ok := strings.Cut(strings.TrimSpace(part), linkDelimiter)
			if !ok || !strings.HasPrefix(raw, linkStart) {
				return false, ErrSubscriptionPage
			}
			switch strings.TrimSpace(rel) {
			case linkFirst, linkLast, linkPrevious:
				continue
			case nextReleaseLink:
			default:
				return false, ErrSubscriptionPage
			}
			u, err := url.Parse(raw[secondIndex:])
			if err != nil || more || page >= math.MaxInt32 || u.Scheme != httpsScheme || u.Host != apiHost || u.User != nil || u.Fragment != emptyString || u.RawPath != emptyString {
				return false, ErrSubscriptionPage
			}
			if !strings.EqualFold(u.Path, reposPath+s.owner+slash+s.repo+tail) && u.Path != fmt.Sprintf(repositoryIDPathFormat, s.id, tail) {
				return false, ErrSubscriptionPage
			}
			q, err := url.ParseQuery(u.RawQuery)
			if err != nil || q.Encode() != fmt.Sprintf(pageQueryFormat, page+pageStep, size) {
				return false, ErrSubscriptionPage
			}
			more = true
		}
	}
	return more, nil
}

const subscriptionAssetsSuffix = "/assets"

func (s *SubscriptionSource) page(ctx context.Context, path string, size, page int, dst any) (bool, error) {
	largeAssetPage := size == network.SubscriptionAssetPageSize && strings.HasSuffix(path, subscriptionAssetsSuffix)
	if page <= invalidPage || page > math.MaxInt32 || (!largeAssetPage && size != ReleasesPageSize && size != halfPageSize && size != reducedReleasePageSize && size != minReleasePageSize) {
		return false, ErrSubscriptionPage
	}
	links, err := s.get(ctx, fmt.Sprintf(releasesPageFormat, path, size, page), dst)
	if err != nil {
		return false, err
	}
	return s.next(links, path, size, page)
}

// CompareHead checks only the next published summary against an existing
// complete scan. The result is local to this source, never download proof.
func (s *SubscriptionSource) CompareHead(previous Release) {
	s.compareHead = &previous
	s.headMatched = false
}

func (s *SubscriptionSource) HeadMatched() bool { return s.headMatched }

func (s *SubscriptionSource) summary(r *Release) error {
	if old := s.compareHead; old != nil {
		s.compareHead = nil
		s.headMatched = old.AssetsScanned && old.RepositoryID == s.id && r.ID == old.ID &&
			r.Tag == old.Tag && r.Prerelease == old.Prerelease && sameListedAssets(old.Assets, r.Assets)
	}
	s.client.confirmAssets(s.preview, r)
	r.summarizeAssets()
	if r.ID <= unsetID || r.PublishedAt.IsZero() {
		return ErrSubscriptionPage
	}
	if err := validateRelease(r, Query{Owner: s.owner, Repo: s.repo, Tag: r.Tag}); err != nil {
		return err
	}
	r.FetchedAt = time.Now().UTC()
	return nil
}

func (s *SubscriptionSource) ReleasePage(ctx context.Context, size, page int) ([]Release, bool, error) {
	if s.foreground && ctx.Err() == nil && s.Valid() {
		if cached, ok := s.client.previewPage(s.preview, page, ReleasePreviewTTL); ok && cached.size == size {
			if cached.pickerLinks == nil {
				return cached.rows, cached.more, nil
			}
			more, err := s.next(cached.pickerLinks, slash+releasesSegment, size, page)
			if err == nil && (!more || cached.rawCount > previewNoRows) {
				return cached.rows, more, nil
			}
		}
	}
	return s.FreshReleasePage(ctx, size, page)
}

// FreshReleasePage bypasses the preview cache for drift checks and retries.
func (s *SubscriptionSource) FreshReleasePage(ctx context.Context, size, page int) ([]Release, bool, error) {
	var rows []Release
	next, err := s.page(ctx, subscriptionReleasesPath, size, page, &rows)
	if err != nil {
		return nil, false, err
	}
	if rows == nil || len(rows) > size || next && len(rows) == emptyCount {
		return nil, false, ErrSubscriptionPage
	}
	result := make([]Release, emptyCount, len(rows))
	for _, r := range rows {
		if r.Draft {
			continue
		}
		if err = s.summary(&r); err != nil {
			return nil, false, err
		}
		if !s.keepReleaseBody {
			r.Body = emptyString
		}
		result = append(result, r)
	}
	if s.preview != nil {
		s.client.savePreviewPage(s.preview, page, previewPage{historyID: s.id, size: size, rows: result, more: next, at: time.Now()})
	}
	if s.presenceCache != nil && s.Valid() {
		s.presenceCache.observeReleases(ctx, s.owner, s.repo, s.id, rows, page == firstPage && !next, time.Now())
	}
	return result, next, nil
}

// Release retrieves an exact ID, or GitHub's official latest when id is zero.
func (s *SubscriptionSource) Release(ctx context.Context, id int64) (Release, error) {
	if check := currentCheck(ctx); check != nil && id == previewUnknownID && s.preview != nil && s.Valid() && ctx.Err() == nil {
		s.client.mu.Lock()
		r, ok := s.preview.latest, s.preview.latestCheck == check
		s.client.mu.Unlock()
		if ok {
			return r, nil
		}
	}
	tail := latestReleasePath
	if id < unsetID {
		return Release{}, ErrSubscriptionPage
	}
	if id > unsetID {
		tail = fmt.Sprintf(releaseIDPathFormat, id)
	}
	var r Release
	if _, err := s.get(ctx, tail, &r); err != nil {
		return Release{}, err
	}
	if id != unsetID && r.ID != id || id == unsetID && r.Prerelease {
		return Release{}, ErrSubscriptionPage
	}
	// A maintainer can still read a withdrawn release by ID. A draft
	// may no longer have a publication time, so classify it first.
	if id != unsetID && r.Draft {
		return Release{}, ErrReleaseWithdrawn
	}
	original := r
	if err := s.summary(&r); err != nil {
		return Release{}, err
	}
	if s.presenceCache != nil && s.Valid() {
		s.presenceCache.observeReleases(ctx, s.owner, s.repo, s.id, []Release{original}, false, r.FetchedAt)
	}
	return r, nil
}

const (
	errMsgSubscriptionPage       = "invalid subscription page"
	errMsgReleaseWithdrawn       = "release withdrawn from publication"
	errMsgSubscriptionRepository = "unconfirmed subscription repository"
	halfPageSize                 = 10
	invalidPage                  = 0
	pageQueryFormat              = "page=%d&per_page=%d"
	releaseIDPathFormat          = "/releases/%d"
	releasesPageFormat           = "%s?per_page=%d&page=%d"
	reposPath                    = "/repos/"
	repositoryIDPathFormat       = "/repositories/%d%s"
	subscriptionReleasesPath     = "/releases"
)
