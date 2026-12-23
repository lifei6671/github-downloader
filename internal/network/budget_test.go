package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

func TestBudgetRestoredOnRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFilename)
	ctx := context.Background()
	open := func() (*Service, *store.Store) {
		t.Helper()
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		h, err := NewHosts(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		s := New(h, false)
		if err := s.RestoreBudget(ctx); err != nil {
			t.Fatal(err)
		}
		return s, db
	}
	s, db := open()
	now := time.Now()
	low := budgetResponse(nil, http.StatusOK)
	low.Header.Set(headerXRateLimitRemaining, test15)
	s.budget.observe(apiHost, low, now)
	account := budgetResponse(nil, http.StatusOK)
	account.Header.Set(headerXRateLimitRemaining, text129)
	account.Header.Set(headerXRateLimitLimit, text5000)
	s.budget.observeFor(sampleCount77, apiHost, account, now)
	search := budgetResponse(nil, http.StatusOK)
	search.Header.Set(headerXRateLimitRemaining, zeroText)
	s.budget.observeResource(sampleCount77, apiHost, searchResource, search, now)
	s.budget.observeResource(anonymousPrincipal, apiHost, searchResource, search, now.Add(-time.Hour))
	res := budgetResponse(nil, http.StatusTooManyRequests)
	res.Header.Set(headerRetryAfter, test120)
	s.budget.observe(githubHost, res, now)
	s.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	next, db := open()
	if next.Quota(sampleCount77).Remaining != wantCount129 || next.Quota(sampleCount0).Remaining != wantCount15 {
		t.Fatal(msgPrincipalBalancesWereNotRestored)
	}
	if !next.SearchQuota(sampleCount77).Reset.Equal(now.Add(time.Minute)) || len(next.budget.search) != singleItem {
		t.Fatal(next.budget.search)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	defer next.Close()
	for _, test := range []struct {
		ctx   context.Context
		host  string
		until time.Time
	}{
		{Background(ctx), apiHost, now.Add(time.Hour)},
		{ctx, githubHost, now.Add(testMinutes2 * time.Minute)},
	} {
		err := next.budget.take(test.ctx, test.host, now)
		if !errors.Is(err, ErrBudget) || !RetryAt(err).Equal(test.until) {
			t.Fatalf(msgLostBudget, test.host, err, RetryAt(err))
		}
		if err := next.budget.take(test.ctx, test.host, test.until); err != nil {
			t.Fatalf(msgPastCooldown, err)
		}
	}
}

func budgetResponse(r *http.Request, status int) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Request: r, Body: io.NopCloser(strings.NewReader(emptyString))}
}

func TestBackgroundWithoutHourlyCapsAndForegroundReserve(t *testing.T) {
	now := time.Unix(sampleSize1700000000, timeField0)
	ctx := Background(context.Background())
	var b requestBudget
	take := func(host string, n int) {
		t.Helper()
		for i := firstIndex; i < n; i++ {
			if err := b.take(ctx, host, now); err != nil {
				t.Fatalf(msgBlockedRequest, host, i, err)
			}
		}
	}
	for _, host := range []string{apiHost, githubHost, iconHost} {
		take(host, sampleCount60)
		if err := b.take(context.Background(), host, now); err != nil {
			t.Fatal(err)
		}
	}
	res := budgetResponse(nil, http.StatusOK)
	res.Header.Set(headerXRateLimitRemaining, test15)
	res.Header.Set(headerXRateLimitReset, strconv.FormatInt(now.Add(time.Minute).Unix(), decimalBase))
	b.observe(apiHost, res, now)
	if err := b.take(ctx, apiHost, now); !errors.Is(err, ErrBudget) || !errors.Is(err, ErrBackgroundBudget) {
		t.Fatal(msgMissingForegroundReserve)
	}
	if err := b.take(context.Background(), apiHost, now); err != nil {
		t.Fatal(err)
	}
	if err := b.take(ctx, apiHost, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	res.Header.Set(headerXRateLimitRemaining, zeroText)
	b.observe(apiHost, res, now)
	for _, caller := range []context.Context{context.Background(), ctx} {
		if err := b.take(caller, apiHost, now); !errors.Is(err, ErrBudget) || errors.Is(err, ErrBackgroundBudget) {
			t.Fatal(msgHostCooldownMustBlockAllCallers, err)
		}
	}
}

func TestBackgroundRetryAndFirstHop(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		res := budgetResponse(r, http.StatusOK)
		switch calls {
		case sampleCount1:
			res.StatusCode = http.StatusServiceUnavailable
			res.Header.Set(headerRetryAfter, zeroText)
		case sampleCount2:
			res.StatusCode = http.StatusFound
			res.Header.Set(headerLocation, testAlternate)
		}
		return res, nil
	})
	req, requestErr := http.NewRequestWithContext(Background(context.Background()), http.MethodGet, urlApiGithubComReposAB, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if calls != wantCount3 {
		t.Fatalf(msgExpectedARetryAndRedirectGotD, calls)
	}
	req, requestErr = http.NewRequestWithContext(FirstHop(Background(context.Background())), http.MethodHead, urlGithubComABReleasesLatest, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	calls = sampleCount1
	res, err = s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if calls != wantCount2 || res.StatusCode != http.StatusFound {
		t.Fatal(msgFollowedFirstHop)
	}
}

func TestIconOnlyUsesRawAndNeverForwardsSecrets(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString || r.Header.Get(headerIfNoneMatch) != testV1 {
			t.Fatal(msgIncorrectRawHeaders)
		}
		res := budgetResponse(r, http.StatusFound)
		res.Header.Set(headerLocation, urlGithubComUnexpected)
		return res, nil
	})
	root := urlRawGithubusercontentComURMain
	for _, url := range []string{root + testASvgz, root + testASvgRaw1, root + testIconPng, root + testFileZip, root + testAPngTokenSecret, root + testOtherJson, root + testXTauriConfJson, root + testIconIcoRaw1, urlGithubComURMainAPng, urlLocalhostURMainAPng} {
		req, requestErr := http.NewRequest(http.MethodGet, url, nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		if _, err := s.DoIcon(req); err == nil {
			t.Fatalf(msgAccepted, url)
		}
	}
	for i := firstIndex; i < wantCount7; i++ {
		name := []string{testIconSvg, testIconIco, testSrcTauriTauriConfJson, packageFilename, readmeFilename, testIconPng2, testIconPng2}[i]
		req, requestErr := http.NewRequest(http.MethodGet, root+name, nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		req.Header.Set(headerAuthorization, testTest)
		req.Header.Set(headerCookie, testTest)
		req.Header.Set(headerIfNoneMatch, testV1)
		if _, err := s.Do(req); err == nil {
			t.Fatal(msgRawAllowedInOrdinaryRequest)
		}
		res, err := s.DoIcon(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		if res.StatusCode != http.StatusFound {
			t.Fatal(msgFollowedRawRedirect)
		}
	}
	if calls != wantCount7 {
		t.Fatalf(msgExpectedAllSevenIconRequestsGotD, calls)
	}
}

func TestCooldownAffectsForegroundAndRetainsHTTPStatus(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		r := budgetResponse(req, http.StatusForbidden)
		r.Header.Set(headerRetryAfter, test60)
		return r, nil
	})
	req, requestErr := http.NewRequest(http.MethodGet, urlApiGithubComReposAB, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	err = CheckStatus(res)
	var status *StatusError
	if !errors.Is(err, ErrBudget) || !errors.As(err, &status) || status.Status != http.StatusForbidden || time.Until(RetryAt(err)) < testSeconds55*time.Second {
		t.Fatalf(msgRateLimitLost, err)
	}
	if _, err = s.Do(req); !errors.Is(err, ErrBudget) || calls != wantCount1 {
		t.Fatalf(msgIgnoredCooldown, err, calls)
	}
	if errors.Is(CheckStatus(budgetResponse(req, http.StatusForbidden)), ErrBudget) {
		t.Fatal(msgOrdinaryForbiddenIsNotARateLimit)
	}
}

func TestServiceUnavailableCooldownAcrossRequests(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, retry := range []string{emptyString, zeroText, testBad, now.Add(-time.Minute).Format(http.TimeFormat)} {
		r := budgetResponse(nil, http.StatusServiceUnavailable)
		r.Header.Set(headerRetryAfter, retry)
		if until := limitUntil(r, now); !until.IsZero() {
			t.Fatalf(msgUnexpectedCooldownFor, retry, until)
		}
	}
	for _, retry := range []string{test120, now.Add(testMinutes2 * time.Minute).Format(http.TimeFormat)} {
		s := New(nil, true)
		defer s.Close()
		calls := sampleCount0
		s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			r := budgetResponse(req, http.StatusServiceUnavailable)
			r.Header.Set(headerRetryAfter, retry)
			return r, nil
		})
		req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		res, _, err := s.DoAsset(req, AssetPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		var status *StatusError
		if err := CheckStatus(res); !errors.As(err, &status) || status.Status != http.StatusServiceUnavailable || !errors.Is(err, ErrBudget) {
			t.Fatalf(msgLostServiceStatus, err)
		}
		if _, _, err := s.DoAsset(req, AssetPolicy{}); !errors.Is(err, ErrBudget) || calls != wantCount1 || RetryAt(err).Before(now.Add(testMinutes2*time.Minute)) {
			t.Fatalf(msgCooldownIgnoredCalls, err, calls)
		}
		if err := s.budget.take(t.Context(), apiHost, now); err != nil {
			t.Fatalf(msgUnrelatedHostBlocked, err)
		}
		if err := s.budget.take(t.Context(), req.URL.Hostname(), now.Add(testMinutes3*time.Minute)); err != nil {
			t.Fatalf(msgCooldownDidNotExpire, err)
		}
	}
}

func TestMetadataReturnsServiceCooldownBeforeDeadline(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		r := budgetResponse(req, http.StatusServiceUnavailable)
		r.Header.Set(headerRetryAfter, test120)
		return r, nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, urlApiGithubComReposORReleasesLatest, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if res.StatusCode != http.StatusServiceUnavailable || !errors.Is(CheckStatus(res), ErrBudget) {
		t.Fatal(msgExpectedServiceCooldownInsteadOfMetadataFallback)
	}
}

func TestSecondaryLimitWithOnlyAPIMessage(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		res := budgetResponse(req, http.StatusForbidden)
		res.Body = io.NopCloser(strings.NewReader(fixtureSecondaryLimitWithOnlyAPIMessage))
		return res, nil
	})
	req, requestErr := http.NewRequest(http.MethodGet, urlApiGithubComReposAB, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	for i := firstIndex; i < wantCount2; i++ {
		if _, err := s.Do(req); !errors.Is(err, ErrBudget) || time.Until(RetryAt(err)) < testSeconds55*time.Second {
			t.Fatalf(msgSecondaryLimitNotEnforced, err)
		}
	}
	if calls != wantCount1 {
		t.Fatalf(msgCalls, calls)
	}
}

func TestComparisonReusesRecentAPIProbe(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	calls := sampleCount0
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return budgetResponse(req, http.StatusOK), nil
	})
	first := s.CompareEndpoint(context.Background(), apiHost)
	second := s.CompareEndpoint(context.Background(), apiHost)
	if first.Status != http.StatusOK || first.Baseline != nil || !second.At.Equal(first.At) || calls != wantCount1 {
		t.Fatalf(msgAPIProbeRepeated, first, second, calls)
	}
}

const (
	msgExpectedARetryAndRedirectGotD    = "expected a retry and redirect, got %d calls"
	msgExpectedAllSevenIconRequestsGotD = "expected all seven icon requests, got %d"
	msgPrincipalBalancesWereNotRestored = "principal balances were not restored"
	text129                             = "129"
	timeField0                          = 0
)
