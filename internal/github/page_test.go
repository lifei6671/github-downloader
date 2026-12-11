package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func TestOfficialPageFallbackUsesRealDelayedAssets(t *testing.T) {
	main, err := os.ReadFile("testdata/jq-main.html")
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := os.ReadFile("testdata/jq-assets.html")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Host+req.URL.EscapedPath())
		if req.URL.Host == "api.github.com" {
			return nil, errors.New("API unavailable")
		}
		body := main
		if strings.Contains(req.URL.Path, "expanded_assets") {
			body = fragment
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	r, err := c.Fetch(context.Background(), Query{Owner: "jqlang", Repo: "jq", Tag: "jq-1.8.2"})
	if err != nil || r.Provider != "official-web" || r.Tag != "jq-1.8.2" || len(r.Assets) != 1 {
		t.Fatalf("page fallback: %+v %v", r, err)
	}
	asset := r.Assets[0]
	if asset.ID != 0 || asset.Size != -1 || asset.Name != "jq-1.8.2.tar.gz" || asset.SHA256() != "71b8d6e8f5fe81f6c6d0d110e3892251f6ce76ed095abd315e26e6e1193af3af" {
		t.Fatalf("invented or lost metadata: %+v", asset)
	}
	if len(calls) != 3 || !strings.Contains(calls[2], "expanded_assets") {
		t.Fatalf("wrong provider order: %v", calls)
	}
	upper, err := c.Fetch(context.Background(), Query{Owner: "JQLANG", Repo: "JQ", Tag: "jq-1.8.2"})
	if err != nil || len(upper.Assets) != 1 || upper.Assets[0].URL != asset.URL {
		t.Fatalf("canonical repository casing rejected: %+v %v", upper, err)
	}
}

func TestAccessAndMalformedAPIDoNotStartPageFallback(t *testing.T) {
	for _, status := range []int{200, 401, 403, 404, 429} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"bad":"schema"}`))}, nil
			})}
			if _, err := c.Fetch(context.Background(), Query{Owner: "a", Repo: "b"}); err == nil || calls != 1 {
				t.Fatalf("API error bypassed: %d calls", calls)
			}
		})
	}
}

func TestPageBudgetCancellationAndUnexpectedFragment(t *testing.T) {
	for _, fragment := range []string{"https://evil.test/a/b/releases/expanded_assets/v1", "https://github.com/x/b/releases/expanded_assets/v1", "https://github.com/a/b/releases/expanded_assets/v2"} {
		calls := 0
		c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return nil, errors.New("offline")
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`<include-fragment src="` + fragment + `"></include-fragment>`))}, nil
		})}
		if _, err := c.Fetch(context.Background(), Query{Owner: "a", Repo: "b", Tag: "v1"}); err == nil || calls != 2 {
			t.Fatal("unexpected fragment fetched")
		}
	}
	c := Client{timeout: 20 * time.Millisecond, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	if _, err := c.Fetch(context.Background(), Query{Owner: "a", Repo: "b"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("budget error lost: %v", err)
	}
}

func TestEmptyReleaseAndChangedStructureAreDistinct(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`<ul><li><a href="/a/b/archive/refs/tags/v1.zip">Source code</a></li></ul>`, true},
		{`<div>Sorry, failed to load</div>`, false},
		{`<a href="/a/b/archive/refs/tags/v2.zip">wrong Release</a>`, false},
		{`<ul><li><a href="https://evil.test/a/b/releases/download/v1/a.zip">a.zip</a></li></ul>`, false},
	} {
		doc, _ := html.Parse(strings.NewReader(tc.body))
		assets, err := pageAssets(doc, "a", "b", "v1")
		if (err == nil) != tc.valid || len(assets) != 0 {
			t.Fatalf("%q: %+v %v", tc.body, assets, err)
		}
	}
}
