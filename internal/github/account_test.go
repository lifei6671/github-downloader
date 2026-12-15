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
	return auth.Snapshot{ID: 5, Active: true, Generation: m.generation.Load()}
}
func (m *mockAccount) Bind(ctx context.Context, g uint64) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (m *mockAccount) Get(ctx context.Context, g uint64, endpoint string) (*http.Response, error) {
	body := `{"id":1,"full_name":"a/b","private":false,"visibility":"public"}`
	if m.private {
		body = `{"id":1,"full_name":"a/b","private":true,"visibility":"private"}`
	}
	if strings.HasSuffix(endpoint, "/latest") {
		if m.private {
			return nil, errors.New("read private releases")
		}
		if g == 1 {
			close(m.entered)
			<-m.proceed
		}
		body = `{"id":3,"tag_name":"v1","assets":[]}`
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func TestAccountVisibility(t *testing.T) {
	for _, input := range []string{`{}`, `{"private":false,"visibility":null}`, `{"private":false,"visibility":""}`, `{"private":false,"visibility":"internal"}`, `{"private":true,"visibility":"public"}`} {
		var repo publicRepository
		if err := json.Unmarshal([]byte(input), &repo); err == nil && repo.public() {
			t.Error("accepted contradictory visibility", input)
		}
	}
}

type refreshAccount struct {
	mockAccount
	requests []string
}

func (m *refreshAccount) Get(ctx context.Context, g uint64, endpoint string) (*http.Response, error) {
	if g != m.generation.Load() || !network.IsBackground(ctx) {
		return nil, errors.New("refresh lost account generation or background budget")
	}
	m.requests = append(m.requests, endpoint)
	return m.mockAccount.Get(ctx, g, endpoint)
}

func TestAuthenticatedStableRefresh(t *testing.T) {
	m := &refreshAccount{}
	m.generation.Store(2)
	c := Client{Account: m, HTTP: doerFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("unexpected anonymous request")
	})}
	if !c.Authenticated() {
		t.Fatal("connected session not available to scheduler")
	}
	r, err := c.Latest(t.Context(), "a", "b", false)
	parent := repositoryAPIBase + "a/b"
	if err != nil || r.Tag != "v1" || len(m.requests) != 2 || m.requests[0] != parent || m.requests[1] != parent+"/releases/latest" {
		t.Fatal("expected authenticated public repository check and stable release", m.requests, err)
	}
}

func TestAuthenticatedMetadataGeneration(t *testing.T) {
	m := &mockAccount{private: true, entered: make(chan struct{}), proceed: make(chan struct{})}
	c := Client{Account: m}
	q := Query{Owner: "a", Repo: "b"}
	if _, err := c.Fetch(t.Context(), q); err == nil || err.Error() != errMsgInvalidRepositoryMetadata {
		t.Fatal("private parent accepted", err)
	}
	if _, err := c.Repository(t.Context(), "a", "b"); err == nil {
		t.Fatal("private metadata accepted")
	}
	m.private = false
	m.generation.Store(1)
	first := make(chan error, 1)
	go func() { _, err := c.Fetch(t.Context(), q); first <- err }()
	<-m.entered
	m.generation.Store(2)
	next, err := c.Fetch(t.Context(), q)
	close(m.proceed)
	if err != nil || next.ID != 3 || !errors.Is(<-first, auth.ErrChanged) {
		t.Fatal("request crossed generations", err)
	}
}
