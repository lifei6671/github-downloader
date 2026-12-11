package github

import (
	"context"
	"errors"
	"github.com/lifei6671/github-downloader/internal/store"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, input := range []string{"owner/repo", "https://github.com/owner/repo", "https://github.com/owner/repo/releases/latest", "https://github.com/owner/repo/releases/tag/release/v1"} {
		q, err := Parse(input)
		if err != nil || q.Owner != "owner" || q.Repo != "repo" {
			t.Fatalf("%s: %+v %v", input, q, err)
		}
	}
	input := "https://github.com/owner/repo/releases/download/release/v1/a.zip"
	q, err := Parse(input)
	if err != nil || q.AssetURL != input || q.Tag != "" {
		t.Fatalf("opaque identity lost: %+v %v", q, err)
	}
	for _, input := range []string{"https://evil.test/owner/repo", "https://github.com/owner/repo/issues", "https://user@github.com/a/b", "owner/.."} {
		if _, err := Parse(input); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (brokenBody) Close() error             { return nil }

func TestTimeoutAndBodyFailureUseCacheButCancellationDoesNot(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	key := "release/https://api.github.com/repos/a/b/releases/latest"
	if err = db.Put(context.Background(), key, Release{Tag: "v1", FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	c := Client{Store: db, timeout: 20 * time.Millisecond, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	r, err := c.Fetch(context.Background(), Query{Owner: "a", Repo: "b"})
	if err != nil || !r.Cached || r.Tag != "v1" {
		t.Fatalf("timeout cache: %+v %v", r, err)
	}
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: brokenBody{}, Header: make(http.Header)}, nil
	})
	r, err = c.Fetch(context.Background(), Query{Owner: "a", Repo: "b"})
	if err != nil || !r.Cached {
		t.Fatalf("body failure cache: %+v %v", r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) { return nil, req.Context().Err() })
	if _, err = c.Fetch(ctx, Query{Owner: "a", Repo: "b"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("user cancellation hidden: %v", err)
	}
}

type rewriteClient struct {
	url  string
	http *http.Client
}

func (c rewriteClient) Do(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	target, _ := req.URL.Parse(c.url)
	target.Path = req.URL.Path
	copy.URL = target
	return c.http.Do(copy)
}

func TestOfficialDigestAndAccessFailure(t *testing.T) {
	status := 200
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Error("Accept missing")
		}
		w.WriteHeader(status)
		if status == 200 {
			w.Write([]byte(`{"tag_name":"v1","assets":[{"id":1,"name":"a.zip","size":2,"browser_download_url":"https://github.com/a/b/releases/download/v1/a.zip","digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`))
		}
	}))
	defer server.Close()
	c := Client{HTTP: rewriteClient{server.URL, server.Client()}}
	r, err := c.Fetch(context.Background(), Query{Owner: "a", Repo: "b"})
	if err != nil || len(r.Assets) != 1 || r.Assets[0].SHA256() == "" {
		t.Fatalf("%+v %v", r, err)
	}
	status = 429
	if _, err := c.Fetch(context.Background(), Query{Owner: "a", Repo: "b"}); err == nil {
		t.Fatal("rate limit became a successful release")
	}
}

func TestAPIConditionalRequestAndProviderCachesStaySeparate(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := Query{Owner: "a", Repo: "b"}
	key := "release/" + apiEndpoint(q)
	if err := db.Put(context.Background(), key, Release{Tag: "v1", Provider: "official-api", ETag: `"version-1"`, FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(context.Background(), key+"/web", Release{Tag: "v0", Provider: "official-web"}); err != nil {
		t.Fatal(err)
	}
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("If-None-Match") != `"version-1"` {
			t.Fatal("conditional request missing")
		}
		return &http.Response{StatusCode: 304, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	r, err := c.Fetch(context.Background(), q)
	if err != nil || r.Tag != "v1" || r.Cached || r.Provider != "official-api" {
		t.Fatalf("304 lost metadata: %+v %v", r, err)
	}
	var page Release
	if err := db.Get(context.Background(), key+"/web", &page); err != nil || page.Tag != "v0" {
		t.Fatal("API cache overwrote page cache")
	}
}
