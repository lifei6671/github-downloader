package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	searchTestTerm        = "C++ C# 截图"
	searchTestURL         = "https://api.github.com/search/repositories?page=1&per_page=100&q=C%2B%2B+C%23+%E6%88%AA%E5%9B%BE+in%3Aname%2Cdescription+is%3Apublic"
	searchTestQualifier   = "app is:private"
	searchTestOperator    = "foo OR bar"
	searchTestExclude     = "-test"
	searchTestToken       = "ghp_example"
	searchTestDoubleSpace = "one  two"
	searchTestDuplicate   = "&page=1"
	searchTestExtra       = "&sort=stars"
	searchTestFragment    = "#frag"
	searchTestPath        = "/search/issues"
	searchTestPublic      = "is%3Apublic"
	searchTestPrivate     = "is%3Aprivate"
	searchTestPage        = "page=1"
	searchTestExcess      = "page=2"
	searchTestLargePage   = "per_page=101"
	searchTestOldSize     = "per_page=20"
	searchTestSize        = "per_page=100"
)

func TestSearchEndpoints(t *testing.T) {
	endpoint, err := RepositorySearchURL(searchTestTerm)
	if err != nil || endpoint != searchTestURL {
		t.Fatal(endpoint, err)
	}
	for _, word := range []string{emptyString, searchTestOperator, searchTestQualifier, searchTestExclude, searchTestToken, searchTestDoubleSpace, strings.Repeat(testListOwner, SearchTermLimit+singleItem)} {
		if _, err := RepositorySearchURL(word); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(word, err)
		}
	}
	s := New(nil, true)
	defer s.Close()
	transport := s.NewAccountTransport()
	deny := diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		t.Fatal(req.URL)
		return nil, ErrAccountEndpoint
	})
	s.client.Transport = deny
	transport.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, deny)
	for _, target := range []string{
		endpoint + searchTestDuplicate, endpoint + searchTestFragment, endpoint + searchTestExtra,
		strings.ReplaceAll(endpoint, searchTestPublic, searchTestPrivate),
		strings.ReplaceAll(endpoint, searchTestPage, searchTestExcess),
		strings.ReplaceAll(endpoint, searchTestSize, searchTestLargePage),
		strings.ReplaceAll(endpoint, searchTestSize, searchTestOldSize),
		strings.ReplaceAll(endpoint, apiHost, apiHost+httpsPortSuffix),
		strings.ReplaceAll(endpoint, apiHost, githubHost),
		strings.ReplaceAll(endpoint, searchPath, searchTestPath),
	} {
		r, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Do(r); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(target, err)
		}
		if _, err := transport.API(t.Context(), testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(target, err)
		}
	}
	transport.registryOnly = true
	if _, err := transport.API(t.Context(), testListAccountID, endpoint, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
}

func TestSearchTransportRestrictions(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	account := s.NewAccountTransport()
	missing := false
	mock := diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != searchTestURL || req.Method != http.MethodGet || missing {
			t.Fatal(req.URL)
		}
		switch principal(req.Context()) {
		case anonymousPrincipal:
			if req.Header.Get(headerAuthorization) != emptyString {
				t.Fatal(msgCredentialLeaked)
			}
			r := budgetResponse(req, http.StatusFound)
			r.Header.Set(headerLocation, userURL)
			return r, nil
		case testListAccountID:
			if req.Header.Get(headerAuthorization) != bearerPrefix+testListCredential {
				t.Fatal(ErrAccountEndpoint)
			}
			r := budgetResponse(req, http.StatusOK)
			r.Header.Set(headerSelectedVersion, githubAPIVersion)
			r.Header.Set(headerXRateLimitRemaining, zeroText)
			r.Body = io.NopCloser(strings.NewReader(strings.Repeat(testListPadding, testListBodySize)))
			return r, nil
		default:
			t.Fatal(principal(req.Context()))
			return nil, nil
		}
	})
	s.client.Transport = mock
	account.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, mock)
	r, _ := http.NewRequest(http.MethodGet, searchTestURL, nil)
	r.Header.Set(headerAuthorization, testListCredential)
	res, err := s.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound {
		t.Fatal(res.StatusCode)
	}
	read := func(id int64) error {
		_, err := account.API(t.Context(), id, searchTestURL, testListCredential)
		return err
	}
	if err := read(testListAccountID); !errors.Is(err, ErrSearchSize) {
		t.Fatal(err)
	}
	quota := s.SearchQuota(testListAccountID)
	if quota.Reset.IsZero() || !s.Quota(testListAccountID).Reset.IsZero() || !s.SearchQuota(anonymousPrincipal).Reset.IsZero() {
		t.Fatal(quota)
	}
	if err := read(testListAccountID); !errors.Is(err, ErrBudget) || !RetryAt(err).Equal(quota.Reset) {
		t.Fatal(err)
	}
	missing = true
	s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, true)
	if _, err = s.Do(r); !errors.Is(err, ErrProxyCredentials) {
		t.Fatal(err)
	}
	if err := read(sampleCount77); !errors.Is(err, ErrOAuthTransport) {
		t.Fatal(err)
	}
}

func TestSearchAllowanceAndCooldown(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	now := time.Now().Truncate(time.Second)
	search := context.WithValue(t.Context(), searchRequest{}, true)
	account := context.WithValue(search, principalKey{}, int64(sampleCount77))
	b := s.budget
	limited := budgetResponse(nil, http.StatusForbidden)
	limited.Header.Set(headerXRateLimitRemaining, zeroText)
	b.observe(apiHost, limited, now)
	if err := b.take(search, apiHost, now); err != nil {
		t.Fatal(err)
	}
	limited.Header.Set(headerXRateLimitResource, string(searchResource))
	b.observeResource(sampleCount77, apiHost, searchResource, limited, now)
	if err := b.take(account, apiHost, now); !errors.Is(err, ErrBudget) || !RetryAt(err).Equal(now.Add(time.Minute)) {
		t.Fatal(err, RetryAt(err))
	}
	if err := b.take(context.WithValue(t.Context(), principalKey{}, int64(sampleCount77)), apiHost, now); err != nil {
		t.Fatal(err)
	}
	other := budgetResponse(nil, http.StatusOK)
	other.Header.Set(headerXRateLimitRemaining, zeroText)
	other.Header.Set(headerXRateLimitResource, string(coreResource))
	b.observeResource(anonymousPrincipal, apiHost, searchResource, other, now)
	if !s.SearchQuota(anonymousPrincipal).Reset.IsZero() || !s.APICooldown().IsZero() {
		t.Fatal(s.SearchQuota(anonymousPrincipal), s.APICooldown())
	}
	limited.Header.Set(headerRetryAfter, test120)
	limited.Header.Set(headerXRateLimitReset, strconv.FormatInt(now.Add(time.Hour).Unix(), decimalBase))
	b.observeResource(sampleCount77, apiHost, searchResource, limited, now)
	if !s.APICooldown().Equal(now.Add(testMinutes2*time.Minute)) ||
		!RetryAt(b.take(search, apiHost, now)).Equal(s.APICooldown()) ||
		!RetryAt(b.take(account, apiHost, now)).Equal(now.Add(time.Hour)) {
		t.Fatal(s.APICooldown(), s.SearchQuota(sampleCount77))
	}
}

func TestSearchSecondaryLimitWithExhaustedPrimary(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		res := budgetResponse(req, http.StatusForbidden)
		res.Header.Set(headerXRateLimitRemaining, zeroText)
		res.Body = io.NopCloser(strings.NewReader(fixtureSecondaryLimitWithOnlyAPIMessage))
		return res, nil
	})
	req, _ := http.NewRequest(http.MethodGet, searchTestURL, nil)
	if _, err := s.Do(req); !errors.Is(err, ErrBudget) || s.APICooldown().IsZero() ||
		s.SearchQuota(anonymousPrincipal).Reset.IsZero() || !s.Quota(anonymousPrincipal).Reset.IsZero() {
		t.Fatal(err, s.APICooldown(), s.SearchQuota(anonymousPrincipal))
	}
}

func TestAnonymousSearchPageScope(t *testing.T) {
	const nextPage = firstPage + singleItem
	endpoint, err := RepositorySearchPageURL(searchTestTerm, nextPage)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithSearchPage(t.Context(), searchTestTerm, nextPage)
	if allowedSearchURL(t.Context(), req.URL) || !allowedSearchURL(ctx, req.URL) || allowedAccountURL(req.URL) {
		t.Fatal(req.URL)
	}
	req.URL.RawQuery += searchTestDuplicate
	if allowedSearchURL(ctx, req.URL) {
		t.Fatal(req.URL)
	}
	if _, err = RepositorySearchPageURL(searchTestTerm, SearchPageLimit+singleItem); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
}

func TestSearchAccountPageScope(t *testing.T) {
	const nextPage = firstPage + singleItem
	s := New(nil, false)
	defer s.Close()
	account := s.NewAccountTransport()
	calls := firstIndex
	var want string
	mock := diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != want || r.Method != http.MethodGet || principal(r.Context()) != testListAccountID ||
			r.Header.Get(headerAuthorization) != bearerPrefix+testListCredential || r.Context().Value(searchRequest{}) == nil {
			t.Fatal(r.URL)
		}
		res := budgetResponse(r, http.StatusOK)
		res.Header.Set(headerSelectedVersion, githubAPIVersion)
		return res, nil
	})
	account.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, mock)
	for _, n := range []int{nextPage, SearchPageLimit} {
		var err error
		want, err = RepositorySearchPageURL(searchTestTerm, n)
		if err != nil {
			t.Fatal(err)
		}
		ctx := WithSearchPage(t.Context(), searchTestTerm, n)
		res, err := account.API(ctx, testListAccountID, want, testListCredential)
		if err != nil {
			t.Fatal(n, err)
		}
		res.Body.Close()
		if res.Request != nil || res.Header.Get(headerAuthorization) != emptyString {
			t.Fatal(msgCredentialLeaked)
		}
	}
	before := calls
	ctx := WithSearchPage(t.Context(), searchTestTerm, nextPage)
	endpoint, err := RepositorySearchPageURL(searchTestTerm, nextPage)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(ctx context.Context, target string) {
		t.Helper()
		if _, err := account.API(ctx, testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) || calls != before {
			t.Fatal(target, err, calls)
		}
	}
	reject(t.Context(), endpoint)
	reject(WithSearchPage(t.Context(), testListRepo, nextPage), endpoint)
	reject(WithSearchPage(t.Context(), searchTestTerm, SearchPageLimit+singleItem), endpoint)
	for _, target := range []string{searchTestURL, want, endpoint + searchTestExtra, endpoint + searchTestDuplicate, endpoint + searchTestFragment,
		strings.ReplaceAll(endpoint, searchTestPublic, searchTestPrivate),
		strings.ReplaceAll(endpoint, searchTestSize, searchTestLargePage),
		strings.ReplaceAll(endpoint, apiHost, githubHost)} {
		reject(ctx, target)
	}
	account.registryOnly = true
	reject(ctx, endpoint)
}
