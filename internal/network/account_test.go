package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"testing"
	"time"
)

const subscriptionEndpointPrefix = "https://api.github.com/repos/a/b/releases"

func TestAccountAllowlist(t *testing.T) {
	for _, path := range []string{userPath, pathUserStarredPerPage100Page, rateLimitPath, pathReposAB, pathReposABReleasesLatest, pathReposABReleasesTagsA, pathReposABReleasesPerPage} {
		u, _ := url.Parse(urlApiGithubCom + path)
		if !allowedAccountURL(u) {
			t.Error(path)
		}
	}
	for _, target := range []string{urlApiGithubComUser, urlApiGithubComEvilTestUser, urlApiGithubCom444User, urlTokenApiGithubComUser, urlApiGithubCom75Ser, urlApiGithubComUserBad, urlApiGithubComUserX1, urlApiGithubComReposAReleases, urlApiGithubComReposABAccount, urlApiGithubComUserStarredPer, urlGithubComUser} {
		u, _ := url.Parse(target)
		if allowedAccountURL(u) {
			t.Error(target)
		}
	}
}

const (
	testLargeAssetsPage  = "/3/assets?per_page=100&page=1"
	testLargeReleasePage = "?per_page=100&page=1"
	testListOwner        = "a"
	testListRepo         = "b"
	testListAccountID    = 1
	testListCredential   = "fixture"
	testListBase         = "https://api.github.com/repos/a/b/releases"
	testListQuery        = "?per_page=20&page=1"
	testListTag          = "/tags/releases"
	testListVersionField = "X-GitHub-Api-Version-Selected"
	testListVersion      = "2026-03-10"
	testListPadding      = " "
	testListBodySize     = (2 << 20) + 1
	testListOverLimit    = (16 << 20) + 1
)

func TestAccountRepositoryIDScope(t *testing.T) {
	svc := New(nil, true)
	defer svc.Close()
	transport := svc.NewAccountTransport()
	ctx, endpoint := RepositoryIDRequest(t.Context(), testListAccountID)
	transport.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != endpoint {
			t.Fatal(req.URL)
		}
		res := budgetResponse(req, http.StatusOK)
		res.Header.Set(testListVersionField, testListVersion)
		return res, nil
	}))
	if _, err := transport.API(t.Context(), testListAccountID, endpoint, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
	for _, target := range []string{endpoint + testListTag, endpoint + testListQuery, endpoint + testListOwner} {
		if _, err := transport.API(ctx, testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(err)
		}
	}
	res, err := transport.API(ctx, testListAccountID, endpoint, testListCredential)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}

func TestAccountRepositoryMovePreservesStatus(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	p := s.NewAccountTransport()
	p.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return budgetResponse(req, http.StatusMovedPermanently), nil
	}))
	_, err := p.API(t.Context(), testListAccountID, urlApiGithubCom+pathReposAB, testListCredential)
	var status *StatusError
	if !errors.Is(err, ErrAccountEndpoint) || !errors.As(err, &status) || status.Status != http.StatusMovedPermanently {
		t.Fatal(err)
	}
}

func TestAccountReleaseListResponseLimits(t *testing.T) {
	service := New(nil, true)
	defer service.Close()
	transport := service.NewAccountTransport()
	ctx := SubscriptionRequest(t.Context(), testListOwner, testListRepo)
	var length int
	transport.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		res := budgetResponse(req, http.StatusOK)
		res.Header.Set(testListVersionField, testListVersion)
		res.Body = io.NopCloser(strings.NewReader(strings.Repeat(testListPadding, length)))
		return res, nil
	}))
	for _, tc := range []struct {
		path    string
		size    int
		wantErr error
	}{
		{testListQuery, testListBodySize, nil},
		{testLargeAssetsPage, testListBodySize, ErrSubscriptionPageSize},
		{testListTag, testListBodySize, ErrSubscriptionPageSize},
		{testListQuery, testListOverLimit, ErrSubscriptionPageSize},
	} {
		length = tc.size
		res, err := transport.API(ctx, testListAccountID, testListBase+tc.path, testListCredential)
		if res != nil {
			res.Body.Close()
		}
		if !errors.Is(err, tc.wantErr) || (res == nil) != (tc.wantErr != nil) {
			t.Fatal(tc, err)
		}
	}
}

func TestSubscriptionEndpoints(t *testing.T) {
	ctx := SubscriptionRequest(t.Context(), testListOwner, testListRepo)
	for _, path := range []string{testLargeAssetsPage, path1, path9223372036854775807AssetsPerPage1Page, samplePerPage20Page101, samplePerPage10Page2} {
		u, _ := url.Parse(subscriptionEndpointPrefix + path)
		if !allowedSubscriptionURL(ctx, u) || allowedAccountURL(u) || allowedSubscriptionURL(t.Context(), u) {
			t.Error(path)
		}
	}
	for _, path := range []string{testLargeReleasePage, path0, path1Account, path01, path9223372036854775808, path1Prefix, path1Extra1, path1Assets, path1AssetsPerPage20Page, samplePerPage50Page3, samplePerPage20Page2147483648, samplePerPage1Page0, path31, path1AssetsPerPage20PageAccount} {
		u, _ := url.Parse(subscriptionEndpointPrefix + path)
		if allowedSubscriptionURL(ctx, u) {
			t.Error(path)
		}
	}
	u, _ := url.Parse(urlApiGithubComReposAC)
	if allowedSubscriptionURL(ctx, u) {
		t.Fatal(msgCrossRepositoryRequest)
	}
}
func TestAccountAvatarIsolation(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != urlAvatarsGithubusercontentComU123S || req.Method != http.MethodGet ||
			!IsBackground(req.Context()) || ValidateURL(req.URL) == nil || allowedAccountURL(req.URL) {
			t.Fatal(msgUnexpectedAvatarEndpointOrScope)
		}
		for _, h := range []string{headerCookie, headerAuthorization, headerProxyAuthorization} {
			if req.Header.Get(h) != emptyString {
				t.Fatal(msgCredentialsOnAvatarFetch)
			}
		}
		r := budgetResponse(req, http.StatusOK)
		switch calls {
		case sampleCount1:
			r.StatusCode = http.StatusFound
			r.Header.Set(headerLocation, urlGithubComOther)
		case sampleCount2:
			r.Body = io.NopCloser(strings.NewReader(strings.Repeat(sampleX, sampleSize512<<kibShift+unitStep)))
		default:
			r.Body = io.NopCloser(strings.NewReader(sampleImage))
		}
		return r, nil
	})
	for i, id := range []int64{sampleCount0, sampleCount123, sampleCount123} {
		if data, err := s.Avatar(t.Context(), id); err == nil || data != nil || calls != i {
			t.Fatal(msgAcceptedInvalidIDRedirectOrOversizedResponse, i, calls)
		}
	}
	if data, err := s.Avatar(t.Context(), sampleCount123); err != nil || string(data) != sampleImage {
		t.Fatal(err)
	}
}

func TestCoreQuotaIsolation(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	b := s.budget
	now := time.Now()
	account := context.WithValue(t.Context(), principalKey{}, int64(sampleCount123))
	r := budgetResponse(nil, http.StatusForbidden)
	r.Header.Set(headerXRateLimitRemaining, zeroText)
	b.observe(apiHost, r, now)
	if s.BackgroundAPIRetryAt(sampleCount0).IsZero() || !s.BackgroundAPIRetryAt(sampleCount123).IsZero() {
		t.Fatal(msgAnonymousWaitLeakedToSignedInChecks)
	}
	if b.take(t.Context(), apiHost, now) == nil || b.take(account, apiHost, now) != nil {
		t.Fatal(msgPrimaryQuotaShared)
	}
	r.StatusCode = http.StatusNotModified
	r.Header.Set(headerXRateLimitRemaining, text250)
	r.Header.Set(headerXRateLimitLimit, text5000)
	b.observeFor(sampleCount123, apiHost, r, now)
	if s.BackgroundAPIRetryAt(sampleCount123).IsZero() || !s.BackgroundAPIRetryAt(sampleCount234).IsZero() {
		t.Fatal(msgAccountReserveLeakedAcrossIdentities)
	}
	if !errors.Is(b.take(Background(account), apiHost, now), ErrBackgroundBudget) || b.take(account, apiHost, now) != nil || s.Quota(sampleCount123).Remaining != wantCount250 {
		t.Fatal(msgReserve)
	}
	r.StatusCode = http.StatusTooManyRequests
	r.Header.Set(headerRetryAfter, test120)
	b.observeFor(sampleCount123, apiHost, r, now)
	if !s.BackgroundAPIRetryAt(sampleCount234).Equal(now.Add(testSeconds120 * time.Second)) {
		t.Fatal(msgSharedRetryTimeLost)
	}
	if b.take(account, apiHost, now) == nil || b.take(context.WithValue(t.Context(), principalKey{}, int64(sampleCount234)), apiHost, now) == nil {
		t.Fatal(msgSecondaryCooldownLost)
	}
}
func TestAnonymousStripsCredentials(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		for h := range req.Header {
			switch http.CanonicalHeaderKey(h) {
			case headerAuthorization, headerCookie, headerProxyAuthorization:
				t.Error(msgCredentialLeaked)
			}
		}
		return budgetResponse(req, http.StatusOK), nil
	})
	for _, endpoint := range []string{userURL, urlGithubComAB, urlReleaseAssetsGithubusercontentComPath, assetTestURL} {
		r, _ := http.NewRequest(sampleGET, endpoint, nil)
		r.Header[testAuthorization] = []string{testListCredential}
		r.Header.Set(headerCookie, testTest)
		res, err := s.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if endpoint == assetTestURL {
			if relayEligible(r, testSHA) {
				t.Fatal(msgCredentialBearingDownloadEligibleForRelay)
			}
			res, _, err := s.DoAsset(r, AssetPolicy{SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
		}
	}
}

const (
	msgAcceptedInvalidIDRedirectOrOversizedResponse = "accepted invalid ID, redirect or oversized response"
	msgAccountReserveLeakedAcrossIdentities         = "account reserve leaked across identities"
	msgAnonymousWaitLeakedToSignedInChecks          = "anonymous wait leaked to signed-in checks"
	msgCredentialBearingDownloadEligibleForRelay    = "credential-bearing download eligible for relay"
	msgCredentialLeaked                             = "credential leaked"
	msgCredentialsOnAvatarFetch                     = "credentials on avatar fetch"
	msgCrossRepositoryRequest                       = "cross-repository request"
	msgPrimaryQuotaShared                           = "primary quota shared"
	msgReserve                                      = "reserve"
	msgSecondaryCooldownLost                        = "secondary cooldown lost"
	msgSharedRetryTimeLost                          = "shared retry time lost"
	msgUnexpectedAvatarEndpointOrScope              = "unexpected avatar endpoint or scope"
	path0                                           = "/0"
	path1                                           = "/1"
	path01                                          = "/01"
	path1Account                                    = "/-1"
	path1Assets                                     = "/1/assets"
	path1AssetsPerPage20Page                        = "/1/assets?per_page=20&page=1&page=2"
	path1AssetsPerPage20PageAccount                 = "/1/assets?per_page=20&page=1#bad"
	path1Extra1                                     = "/1?extra=1"
	path1Prefix                                     = "/1/"
	path31                                          = "/%31"
	path9223372036854775807AssetsPerPage1Page       = "/9223372036854775807/assets?per_page=1&page=101"
	path9223372036854775808                         = "/9223372036854775808"
	pathReposAB                                     = "/repos/a/b"
	pathReposABReleasesLatest                       = "/repos/a/b/releases/latest"
	pathReposABReleasesPerPage                      = "/repos/a/b/releases?per_page=20&page=2"
	pathReposABReleasesTagsA                        = "/repos/a/b/releases/tags/a%2Fb"
	pathUserStarredPerPage100Page                   = "/user/starred?per_page=100&page=1&sort=created&direction=desc"
	sampleImage                                     = "image"
	samplePerPage1Page0                             = "?per_page=1&page=0"
	samplePerPage10Page2                            = "?per_page=10&page=2"
	samplePerPage20Page101                          = "?per_page=20&page=101"
	samplePerPage20Page2147483648                   = "?per_page=20&page=2147483648"
	samplePerPage50Page3                            = "?per_page=50&page=3"
	text250                                         = "250"
	urlApiGithubCom                                 = "https://api.github.com"
	urlApiGithubCom75Ser                            = "https://api.github.com/%75ser"
	urlApiGithubCom444User                          = "https://api.github.com:444/user"
	urlApiGithubComEvilTestUser                     = "https://api.github.com.evil.test/user"
	urlApiGithubComReposABAccount                   = "https://api.github.com/repos/a/b/releases/tags/..%2Fsecret"
	urlApiGithubComReposAC                          = "https://api.github.com/repos/a/c/releases/3"
	urlApiGithubComReposAReleases                   = "https://api.github.com/repos/a/../releases"
	urlApiGithubComUser                             = "http://api.github.com/user"
	urlApiGithubComUserBad                          = "https://api.github.com/user#bad"
	urlApiGithubComUserStarredPer                   = "https://api.github.com/user/starred?per_page=100&page=2&page=1&sort=created&direction=desc"
	urlApiGithubComUserX1                           = "https://api.github.com/user?x=1"
	urlAvatarsGithubusercontentComU123S             = "https://avatars.githubusercontent.com/u/123?s=96&v=4"
	urlGithubComAB                                  = "https://github.com/a/b"
	urlGithubComOther                               = "https://github.com/other"
	urlGithubComUser                                = "https://github.com/user"
	urlReleaseAssetsGithubusercontentComPath        = "https://release-assets.githubusercontent.com/path"
	urlTokenApiGithubComUser                        = "https://token@api.github.com/user"
)

func TestMixedProbeQuotaIsolation(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	now := time.Now()
	r := budgetResponse(nil, http.StatusForbidden)
	r.Header.Set(headerXRateLimitRemaining, zeroText)
	r.Header.Set(headerXRateLimitResource, string(graphResource))
	s.budget.observeResource(sampleCount123, apiHost, graphResource, r, now)
	if s.BackgroundGraphRetryAt(sampleCount123).IsZero() || !s.BackgroundGraphRetryAt(sampleCount234).IsZero() || !s.BackgroundAPIRetryAt(sampleCount123).IsZero() {
		t.Fatal(msgPrimaryQuotaShared)
	}
	r.Header.Set(headerRetryAfter, test120)
	s.budget.observeResource(sampleCount123, apiHost, graphResource, r, now)
	if !s.BackgroundGraphRetryAt(sampleCount234).Equal(now.Add(testSeconds120 * time.Second)) {
		t.Fatal(msgSharedRetryTimeLost)
	}
}

func TestMarketAccountRefScopeAndAPILog(t *testing.T) {
	const endpoint = catalogRepositoryURL
	s := New(nil, true)
	defer s.Close()
	var events []RouteEvent
	s.SetAPILog(func(e RouteEvent) { events = append(events, e) })
	transport := s.NewAccountTransport()
	ctx := MarketRequest(t.Context())
	transport.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != endpoint {
			t.Fatal(r.URL)
		}
		httptrace.ContextClientTrace(r.Context()).WroteRequest(httptrace.WroteRequestInfo{})
		res := budgetResponse(r, http.StatusOK)
		res.Header.Set(testListVersionField, testListVersion)
		return res, nil
	}))
	if _, err := transport.API(t.Context(), testListAccountID, endpoint+CatalogRefPath, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
	for _, target := range []string{endpoint + CatalogRefPath, endpoint + testListQuery, endpoint + testListTag, catalogRepositoryURL + CatalogFilePath, urlApiGithubCom + pathReposAB + CatalogRefPath} {
		if _, err := transport.API(ctx, testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(target, err)
		}
	}
	if _, err := transport.API(ctx, testListAccountID, endpoint, testListCredential); !errors.Is(err, ErrMarketAPI) || len(events) != singleItem || events[firstIndex].API != APIBlocked || !events[firstIndex].Authenticated {
		t.Fatal(err, events)
	}
	events = nil
	res, err := transport.API(t.Context(), testListAccountID, endpoint, testListCredential)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(events) != singleItem || events[firstIndex].API != APISent || !events[firstIndex].Authenticated || events[firstIndex].Resource != coreResource || events[firstIndex].Stage != apiRepository {
		t.Fatal(events)
	}
	limited := budgetResponse(nil, http.StatusForbidden)
	limited.Header.Set(headerXRateLimitRemaining, zeroText)
	s.budget.observe(apiHost, limited, time.Now())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = (budgetTransport{budget: s.budget}).RoundTrip(req); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
	if len(events) != sampleCount2 || events[secondIndex].API != APIBlocked || events[secondIndex].Authenticated || events[secondIndex].Stage != apiRepository {
		t.Fatal(events)
	}
}
