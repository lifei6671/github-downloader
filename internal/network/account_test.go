package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAccountAllowlist(t *testing.T) {
	for _, path := range []string{"/user", "/user/starred?per_page=100&page=1&sort=created&direction=desc", "/rate_limit", "/repos/a/b", "/repos/a/b/releases/latest", "/repos/a/b/releases/tags/a%2Fb", "/repos/a/b/releases?per_page=20&page=2"} {
		u, _ := url.Parse("https://api.github.com" + path)
		if !allowedAccountURL(u) {
			t.Error(path)
		}
	}
	for _, target := range []string{"http://api.github.com/user", "https://api.github.com.evil.test/user", "https://api.github.com:444/user", "https://token@api.github.com/user", "https://api.github.com/%75ser", "https://api.github.com/user#bad", "https://api.github.com/user?x=1", "https://api.github.com/repos/a/../releases", "https://api.github.com/repos/a/b/releases/tags/..%2Fsecret", "https://api.github.com/user/starred?per_page=100&page=2&page=1&sort=created&direction=desc", "https://github.com/user"} {
		u, _ := url.Parse(target)
		if allowedAccountURL(u) {
			t.Error(target)
		}
	}
}
func TestAccountAvatarIsolation(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	calls := 0
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != "https://avatars.githubusercontent.com/u/123?s=96&v=4" || req.Method != http.MethodGet ||
			!IsBackground(req.Context()) || ValidateURL(req.URL) == nil || allowedAccountURL(req.URL) {
			t.Fatal("unexpected avatar endpoint or scope")
		}
		for _, h := range []string{"Cookie", "Authorization", "Proxy-Authorization"} {
			if req.Header.Get(h) != "" {
				t.Fatal("credentials on avatar fetch")
			}
		}
		r := budgetResponse(req, 200)
		switch calls {
		case 1:
			r.StatusCode = 302
			r.Header.Set("Location", "https://github.com/other")
		case 2:
			r.Body = io.NopCloser(strings.NewReader(strings.Repeat("x", 512<<10+1)))
		default:
			r.Body = io.NopCloser(strings.NewReader("image"))
		}
		return r, nil
	})
	for i, id := range []int64{0, 123, 123} {
		if data, err := s.Avatar(t.Context(), id); err == nil || data != nil || calls != i {
			t.Fatal("accepted invalid ID, redirect or oversized response", i, calls)
		}
	}
	if data, err := s.Avatar(t.Context(), 123); err != nil || string(data) != "image" {
		t.Fatal(err)
	}
}

func TestCoreQuotaIsolation(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	b := &s.budget
	now := time.Now()
	account := context.WithValue(t.Context(), principalKey{}, int64(123))
	r := budgetResponse(nil, 403)
	r.Header.Set(headerXRateLimitRemaining, "0")
	b.observe(apiHost, r, now)
	if s.BackgroundAPIRetryAt(0).IsZero() || !s.BackgroundAPIRetryAt(123).IsZero() {
		t.Fatal("anonymous wait leaked to signed-in checks")
	}
	if b.take(t.Context(), apiHost, now) == nil || b.take(account, apiHost, now) != nil {
		t.Fatal("primary quota shared")
	}
	r.StatusCode = 304
	r.Header.Set(headerXRateLimitRemaining, "250")
	r.Header.Set("X-RateLimit-Limit", "5000")
	b.observeFor(123, apiHost, r, now)
	if s.BackgroundAPIRetryAt(123).IsZero() || !s.BackgroundAPIRetryAt(234).IsZero() {
		t.Fatal("account reserve leaked across identities")
	}
	if !errors.Is(b.take(Background(account), apiHost, now), ErrBackgroundBudget) || b.take(account, apiHost, now) != nil || s.Quota(123).Remaining != 250 {
		t.Fatal("reserve")
	}
	r.StatusCode = 429
	r.Header.Set("Retry-After", "120")
	b.observeFor(123, apiHost, r, now)
	if !s.BackgroundAPIRetryAt(234).Equal(now.Add(120 * time.Second)) {
		t.Fatal("shared retry time lost")
	}
	if b.take(account, apiHost, now) == nil || b.take(context.WithValue(t.Context(), principalKey{}, int64(234)), apiHost, now) == nil {
		t.Fatal("secondary cooldown lost")
	}
}
func TestAnonymousStripsCredentials(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		for h := range req.Header {
			switch http.CanonicalHeaderKey(h) {
			case "Authorization", "Cookie", "Proxy-Authorization":
				t.Error("credential leaked")
			}
		}
		return budgetResponse(req, 200), nil
	})
	for _, endpoint := range []string{"https://api.github.com/user", "https://github.com/a/b", "https://release-assets.githubusercontent.com/path", assetTestURL} {
		r, _ := http.NewRequest("GET", endpoint, nil)
		r.Header["authorization"] = []string{"fixture"}
		r.Header.Set("Cookie", "test")
		res, err := s.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if endpoint == assetTestURL {
			if relayEligible(r, testSHA) {
				t.Fatal("credential-bearing download eligible for relay")
			}
			res, _, err := s.DoAsset(r, AssetPolicy{SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
		}
	}
}
