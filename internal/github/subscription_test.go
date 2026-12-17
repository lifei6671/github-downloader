package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type subAccount struct {
	mockAccount
	change bool
}

func (a *subAccount) Get(ctx context.Context, g uint64, endpoint string) (*http.Response, error) {
	if !network.IsBackground(ctx) {
		return nil, errors.New(sampleForeground)
	}
	if strings.Contains(endpoint, subscriptionReleasesPath) {
		if a.change {
			a.generation.Add(singleIncrement)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(jsonGetId1Tag))}, nil
	}
	return a.mockAccount.Get(ctx, g, endpoint)
}

func TestSubscriptionIdentity(t *testing.T) {
	a := &subAccount{}
	c := &Client{Account: a, HTTP: doerFunc(func(*http.Request) (*http.Response, error) { t.Fatal(msgAnonymousFallback); return nil, nil })}
	ctx := t.Context()
	if _, err := c.SubscriptionSource(ctx, anchorTag, testB, sampleCount2); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	a.private = true
	if _, err := c.SubscriptionSource(ctx, anchorTag, testB, sampleCount1); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	a.private = false
	s, err := c.SubscriptionSource(ctx, anchorTag, testB, sampleCount1)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := s.Release(ctx, sampleCount1); err != nil || r.Tag != testV1 {
		t.Fatal(r, err)
	}
	if _, err := s.Release(ctx, sampleCount2); err == nil {
		t.Fatal(msgWrongRelease)
	}
	a.change = true
	if _, err := s.Release(ctx, sampleCount1); !errors.Is(err, auth.ErrChanged) {
		t.Fatal(err)
	}
}

func TestSubscriptionLinks(t *testing.T) {
	s := &SubscriptionSource{owner: anchorTag, repo: testB, id: sampleID2}
	for _, path := range []string{sampleReposABReleasesPage101Per, sampleRepositories2ReleasesPerPage20Page, sampleReposXBReleasesPage101Per, sampleRepositories1ReleasesPage101PerPage, sampleReposABReleasesPage100Per, sampleReposABReleasesPage101PerSubscription} {
		link := htmlSubscriptionLinksHttpsApiGithub + path + sampleRelNext
		more, err := s.next([]string{link}, subscriptionReleasesPath, sampleCount20, sampleCount100)
		valid := strings.HasPrefix(path, sampleReposABReleasesPage101Per) && strings.Count(path, symbolU0026) == wantCount1 || strings.HasPrefix(path, sampleRepositories2)
		if more != valid || (err == nil) != valid {
			t.Fatal(path, more, err)
		}
	}
}

const (
	htmlSubscriptionLinksHttpsApiGithub         = "<https://api.github.com/"
	jsonGetId1Tag                               = `{"id":1,"tag_name":"v1","published_at":"2026-12-15T11:00:00Z"}`
	msgAnonymousFallback                        = "anonymous fallback"
	msgWrongRelease                             = "wrong release"
	sampleForeground                            = "foreground"
	sampleReposABReleasesPage100Per             = "repos/a/b/releases?page=100&per_page=20"
	sampleReposABReleasesPage101Per             = "repos/a/b/releases?page=101&per_page=20"
	sampleReposABReleasesPage101PerSubscription = "repos/a/b/releases?page=101&per_page=20&page=101"
	sampleReposXBReleasesPage101Per             = "repos/x/b/releases?page=101&per_page=20"
	sampleRepositories1ReleasesPage101PerPage   = "repositories/1/releases?page=101&per_page=20"
	sampleRepositories2                         = "repositories/2/"
	sampleRepositories2ReleasesPerPage20Page    = "repositories/2/releases?per_page=20&page=101"
	symbolU0026                                 = "&"
)
