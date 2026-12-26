package network

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const avatarByteLimit = 512 << 10

// Quota is the last reported resource allowance. A zero reset means unknown.
type Quota struct {
	Limit, Remaining, Used int
	Reset                  time.Time
}

type principalKey struct{}

func principal(ctx context.Context) int64   { id, _ := ctx.Value(principalKey{}).(int64); return id }
func IsBackground(ctx context.Context) bool { return ctx.Value(backgroundKey{}) != nil }

// BackgroundAPIRetryAt consults the same reservations and shared cooldowns as
// a library request. It neither takes a connection slot nor sends a request.
func (s *Service) BackgroundAPIRetryAt(id int64) time.Time {
	ctx := context.WithValue(Background(context.Background()), principalKey{}, id)
	return RetryAt(s.budget.take(ctx, apiHost, time.Now()))
}

func (s *Service) Quota(id int64) Quota {
	return s.quota(id, coreResource)
}

// SearchQuota reports the independent repository search allowance.
func (s *Service) SearchQuota(id int64) Quota {
	return s.quota(id, searchResource)
}

func (s *Service) quota(id int64, resource apiResource) Quota {
	s.budget.mu.Lock()
	defer s.budget.mu.Unlock()
	q := s.budget.quotas(resource)[id]
	if !q.Reset.After(time.Now()) {
		return Quota{}
	}
	return q
}

// APICooldown reports service-wide Retry-After and secondary limits.
func (s *Service) APICooldown() time.Time {
	s.budget.mu.Lock()
	defer s.budget.mu.Unlock()
	if until := s.budget.cooldown[apiHost]; until.After(time.Now()) {
		return until
	}
	return time.Time{}
}

var (
	ErrAccountEndpoint = errors.New(errMsgAccountEndpoint)
	ErrNotSent         = errors.New(errMsgOAuthNotSent)
	accountName        = regexp.MustCompile(repoPartPattern)
)

const avatarHost = "avatars.githubusercontent.com"

// Avatar uses only the verified numeric identity, never a caller-supplied
// URL, request headers, redirect or authenticated transport.
func (s *Service) Avatar(ctx context.Context, id int64) ([]byte, error) {
	if id <= unsetID {
		return nil, ErrAccountEndpoint
	}
	ctx, cancel := context.WithTimeout(ctx, avatarTimeoutSeconds*time.Second)
	defer cancel()
	target := httpsPrefix + avatarHost + avatarPath + strconv.FormatInt(id, decimalBase) + avatarQuery
	req, err := http.NewRequestWithContext(FirstHop(Background(ctx)), http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(headerAccept, avatarAccept)
	res, err := s.do(req, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &StatusError{Status: res.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, avatarByteLimit+overflowByte))
	if len(data) > avatarByteLimit {
		return nil, errors.New(errMsgAvatarSize)
	}
	return data, err
}

type subscriptionRequest struct{}

// Only the dedicated assets endpoint supports the larger scan page.
const SubscriptionAssetPageSize = 100
const subscriptionAssetsSuffix = "/assets"

type APIResponseLimit int64
type accountMediaType string

const (
	MetadataResponseLimit          APIResponseLimit = 2 << 20
	ReleaseListResponseLimit       APIResponseLimit = 16 << 20
	starredResponseLimit           APIResponseLimit = 16 << 20
	accountJSON                    accountMediaType = "application/vnd.github+json"
	starredJSON                    accountMediaType = "application/vnd.github.star+json"
	starredAPIPath                                  = "/user/starred"
	errSubscriptionPageSizeMessage                  = "subscription page exceeds response size limit"
)

var ErrSubscriptionPageSize = errors.New(errSubscriptionPageSizeMessage)

// Release lists embed assets for every release. Among the allowed endpoints
// only the paginated list ends in /releases and has a query string.
func RepositoryResponseLimit(u *url.URL) APIResponseLimit {
	if u.RawQuery != emptyString && strings.HasSuffix(u.EscapedPath(), slash+releasesSegment) {
		return ReleaseListResponseLimit
	}
	return MetadataResponseLimit
}

// SubscriptionRequest scopes extra read-only REST paths to one public repository.
// Scheduling priority comes from the caller, independently of URL authorization.
func SubscriptionRequest(ctx context.Context, owner, repo string) context.Context {
	return context.WithValue(ctx, subscriptionRequest{}, reposPath+owner+slash+repo)
}

func allowedSubscriptionURL(ctx context.Context, u *url.URL) bool {
	parent, ok := ctx.Value(subscriptionRequest{}).(string)
	if !ok || u == nil || u.Scheme != httpsScheme || u.Host != apiHost || u.User != nil || u.Fragment != emptyString || u.RawPath != emptyString || u.ForceQuery {
		return false
	}
	parts := strings.Split(parent, slash)
	if len(parts) != repositoryPathParts {
		return false
	}
	for _, p := range parts[ownerIndex:] {
		if p == dot || p == parentDir || !accountName.MatchString(p) {
			return false
		}
	}
	tail, ok := strings.CutPrefix(u.EscapedPath(), parent+releasesPath)
	if !ok {
		return false
	}
	if tail != emptyString {
		id, assets := strings.CutSuffix(tail, subscriptionAssetsSuffix)
		n, err := strconv.ParseInt(strings.TrimPrefix(id, slash), decimalBase, idBits)
		if err != nil || n <= firstIndex || id != slash+strconv.FormatInt(n, decimalBase) {
			return false
		}
		if !assets {
			return u.RawQuery == emptyString
		}
	}
	q := u.Query()
	n, err := strconv.ParseInt(q.Get(pageParam), decimalBase, pageBits)
	size := q.Get(pageSizeParam)
	switch size {
	case fullPageText, halfPageText, smallPageText, singlePageText:
	case strconv.Itoa(SubscriptionAssetPageSize):
		if !strings.HasSuffix(tail, subscriptionAssetsSuffix) {
			return false
		}
	default:
		return false
	}
	return err == nil && n > firstIndex && u.RawQuery == pageSizePrefix+size+pageSeparator+strconv.FormatInt(n, decimalBase)
}

func allowedAccountURL(u *url.URL) bool {
	if u == nil || u.Scheme != httpsScheme || (u.Host != apiHost && u.Host != apiHost+httpsPortSuffix) || u.User != nil || u.Opaque != emptyString || u.Fragment != emptyString || u.RawFragment != emptyString || u.ForceQuery {
		return false
	}
	path := u.EscapedPath()
	switch path {
	case searchPath:
		return allowedSearchURL(u)
	case userPath, rateLimitPath:
		return u.RawQuery == emptyString
	case starredAPIPath:
		n, e := strconv.Atoi(u.Query().Get(pageParam))
		return e == nil && n >= firstPage && n <= maxStarPage && u.RawQuery == starQueryPrefix+strconv.Itoa(n)+starSortQuery
	}
	parts := strings.SplitN(path, slash, tagPathParts)
	if len(parts) < repositoryPathParts || parts[firstIndex] != emptyString || parts[secondIndex] != reposSegment {
		return false
	}
	for _, s := range parts[ownerIndex:repositoryPathParts] {
		if !accountName.MatchString(s) || s == dot || s == parentDir {
			return false
		}
	}
	switch len(parts) {
	case repositoryPathParts:
		return u.RawQuery == emptyString
	case releasesPathParts:
		n, e := strconv.Atoi(u.Query().Get(pageParam))
		return parts[sectionIndex] == releasesSegment && e == nil && n >= firstPage && n <= maxReleasePage && (u.RawQuery == releaseQueryPrefix+strconv.Itoa(n) || u.RawQuery == recentReleasesQuery)
	case releaseActionParts:
		return u.RawQuery == emptyString && parts[sectionIndex] == releasesSegment && parts[releaseActionIndex] == latestSegment
	case tagPathParts:
		tag, e := url.PathUnescape(parts[tagIndex])
		if e != nil || tag == emptyString || strings.ContainsAny(tag, invalidTagChars) || url.PathEscape(tag) != parts[tagIndex] {
			return false
		}
		for _, segment := range strings.Split(tag, slash) {
			if segment == dot || segment == parentDir || segment == emptyString {
				return false
			}
		}
		return u.RawQuery == emptyString && parts[sectionIndex] == releasesSegment && parts[releaseActionIndex] == tagsSegment
	}
	return false
}

// API accepts no caller headers. Neither credentials nor the original
// request are reachable from the returned response.
func (p *AccountTransport) API(ctx context.Context, id int64, endpoint, token string) (*http.Response, error) {
	if endpoint == releaseFilterEndpoint && !p.registryOnly && id > unsetID && token != emptyString && ctx.Value(filterDocument{}) != nil {
		return p.readAPI(context.WithValue(ctx, graphRequest{}, true), id, endpoint, token, jsonMediaType, MetadataResponseLimit)
	}
	u, err := url.Parse(endpoint)
	if err != nil || id <= unsetID || token == emptyString || (!allowedAccountURL(u) && !allowedSubscriptionURL(ctx, u) && (p.registryOnly || !allowedReadme(ctx, u))) || strings.Contains(endpoint, fragmentMarker) {
		return nil, ErrAccountEndpoint
	}
	accept, limit := accountJSON, RepositoryResponseLimit(u)
	if u.Path == searchPath {
		if p.registryOnly {
			return nil, ErrAccountEndpoint
		}
		ctx = context.WithValue(ctx, searchRequest{}, true)
	}
	if u.Path == starredAPIPath {
		accept, limit = starredJSON, starredResponseLimit
	}
	return p.readAPI(ctx, id, endpoint, token, accept, limit)
}

// Callers must authorize the exact endpoint and select its response format.
func (p *AccountTransport) readAPI(ctx context.Context, id int64, endpoint, token string, accept accountMediaType, limit APIResponseLimit) (*http.Response, error) {
	ctx = context.WithValue(ctx, principalKey{}, id)
	h := make(http.Header)
	data, status, err := p.send(ctx, endpoint, nil, token, accept, int64(limit), h)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

const (
	avatarAccept          = "image/png, image/jpeg"
	avatarPath            = "/u/"
	avatarQuery           = "?s=96&v=4"
	avatarTimeoutSeconds  = 8
	errMsgAccountEndpoint = "unsupported account endpoint"
	errMsgAvatarSize      = "GitHub avatar too large"
	errMsgOAuthNotSent    = "OAuth request not sent"
	fragmentMarker        = "#"
	fullPageText          = "20"
	halfPageText          = "10"
	idBits                = 64
	invalidTagChars       = "\\\r\n\x00"
	latestSegment         = "latest"
	maxReleasePage        = 100
	maxStarPage           = 100

	ownerIndex          = 2
	pageBits            = 32
	pageParam           = "page"
	pageSeparator       = "&page="
	pageSizeParam       = "per_page"
	pageSizePrefix      = "per_page="
	recentReleasesQuery = "per_page=5&page=1"
	releaseActionIndex  = 5
	releaseActionParts  = 6
	releaseQueryPrefix  = "per_page=20&page="
	releasesPath        = "/releases"
	releasesPathParts   = 5
	repoPartPattern     = "^[A-Za-z0-9_.-]+$"
	reposPath           = "/repos/"
	reposSegment        = "repos"
	repositoryPathParts = 4
	sectionIndex        = 4
	singlePageText      = "1"
	smallPageText       = "5"
	starQueryPrefix     = "per_page=100&page="
	starSortQuery       = "&sort=created&direction=desc"
	tagIndex            = 6
	tagPathParts        = 7
	userPath            = "/user"
)
