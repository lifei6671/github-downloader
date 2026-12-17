package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type mockAccount struct {
	generation atomic.Uint64
	private    bool
	entered    chan struct{}
	proceed    chan struct{}
}

func (m *mockAccount) Snapshot() auth.Snapshot {
	return auth.Snapshot{ID: sampleID5, Active: true, Generation: m.generation.Load()}
}
func (m *mockAccount) Bind(ctx context.Context, g uint64) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (m *mockAccount) Get(ctx context.Context, g uint64, endpoint string) (*http.Response, error) {
	body := jsonGetId1Full
	if m.private {
		body = jsonGetId1FullRaw
	}
	if strings.HasSuffix(endpoint, previewTestLatestPath) {
		if m.private {
			return nil, errors.New(sampleReadPrivateReleases)
		}
		if g == wantCount1 {
			close(m.entered)
			<-m.proceed
		}
		body = jsonGetId3Tag
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func TestAccountVisibility(t *testing.T) {
	for _, input := range []string{sampleEmptyObject, jsonAccountVisibilityPrivateFalseVisibility, jsonAccountVisibilityPrivateFalseVisibilityRaw, jsonAccountVisibilityPrivateFalseVisibilityRaw2, jsonAccountVisibilityPrivateTrueVisibility} {
		var repo publicRepository
		if err := json.Unmarshal([]byte(input), &repo); err == nil && repo.public() {
			t.Error(msgAcceptedContradictoryVisibility, input)
		}
	}
}

type refreshAccount struct {
	mockAccount
	requests []string
}

func (m *refreshAccount) Get(ctx context.Context, g uint64, endpoint string) (*http.Response, error) {
	if g != m.generation.Load() || !network.IsBackground(ctx) {
		return nil, errors.New(sampleRefreshLostAccountGenerationOrBackgroundBudget)
	}
	m.requests = append(m.requests, endpoint)
	return m.mockAccount.Get(ctx, g, endpoint)
}

func TestAuthenticatedStableRefresh(t *testing.T) {
	m := &refreshAccount{}
	m.generation.Store(sampleCount2)
	c := Client{Account: m, HTTP: doerFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New(sampleUnexpectedAnonymousRequest)
	})}
	if !c.Authenticated() {
		t.Fatal(msgConnectedSessionNotAvailableToScheduler)
	}
	r, err := c.Latest(t.Context(), anchorTag, testB, false)
	parent := repositoryAPIBase + legacyRepoPath
	if err != nil || r.Tag != testV1 || len(m.requests) != wantCount2 || m.requests[firstIndex] != parent || m.requests[secondIndex] != parent+latestReleasePath {
		t.Fatal(msgExpectedAuthenticatedPublicRepositoryCheckAndSta, m.requests, err)
	}
}

func TestAuthenticatedMetadataGeneration(t *testing.T) {
	m := &mockAccount{private: true, entered: make(chan struct{}), proceed: make(chan struct{})}
	c := Client{Account: m}
	q := Query{Owner: anchorTag, Repo: testB}
	if _, err := c.Fetch(t.Context(), q); err == nil || err.Error() != errMsgInvalidRepositoryMetadata {
		t.Fatal(msgPrivateParentAccepted, err)
	}
	if _, err := c.Repository(t.Context(), anchorTag, testB); err == nil {
		t.Fatal(msgPrivateMetadataAccepted)
	}
	m.private = false
	m.generation.Store(singleIncrement)
	first := make(chan error, signalBuffer)
	go func() { _, err := c.Fetch(t.Context(), q); first <- err }()
	<-m.entered
	m.generation.Store(sampleCount2)
	next, err := c.Fetch(t.Context(), q)
	close(m.proceed)
	if err != nil || next.ID != sampleID3 || !errors.Is(<-first, auth.ErrChanged) {
		t.Fatal(msgRequestCrossedGenerations, err)
	}
}

const (
	jsonAccountVisibilityPrivateFalseVisibility          = `{"private":false,"visibility":null}`
	jsonAccountVisibilityPrivateFalseVisibilityRaw       = `{"private":false,"visibility":""}`
	jsonAccountVisibilityPrivateFalseVisibilityRaw2      = `{"private":false,"visibility":"internal"}`
	jsonAccountVisibilityPrivateTrueVisibility           = `{"private":true,"visibility":"public"}`
	jsonGetId1Full                                       = `{"id":1,"full_name":"a/b","private":false,"visibility":"public"}`
	jsonGetId1FullRaw                                    = `{"id":1,"full_name":"a/b","private":true,"visibility":"private"}`
	jsonGetId3Tag                                        = `{"id":3,"tag_name":"v1","assets":[]}`
	msgAcceptedContradictoryVisibility                   = "accepted contradictory visibility"
	msgConnectedSessionNotAvailableToScheduler           = "connected session not available to scheduler"
	msgExpectedAuthenticatedPublicRepositoryCheckAndSta  = "expected authenticated public repository check and stable release"
	msgPrivateMetadataAccepted                           = "private metadata accepted"
	msgPrivateParentAccepted                             = "private parent accepted"
	msgRequestCrossedGenerations                         = "request crossed generations"
	sampleEmptyObject                                    = `{}`
	sampleReadPrivateReleases                            = "read private releases"
	sampleRefreshLostAccountGenerationOrBackgroundBudget = "refresh lost account generation or background budget"
	sampleUnexpectedAnonymousRequest                     = "unexpected anonymous request"
	singleIncrement                                      = 1
)
