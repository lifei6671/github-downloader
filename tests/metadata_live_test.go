package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type pageOnlyClient struct{ service *network.Service }

func (c pageOnlyClient) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "api.github.com" {
		return nil, errors.New("test API connection failure")
	}
	return c.service.Do(req)
}

func TestLiveOfficialPageFallback(t *testing.T) {
	if os.Getenv("GHD_PAGE_LIVE") != "1" {
		t.Skip("set GHD_PAGE_LIVE=1 for public official-page verification")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a, err := app.Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if raw := os.Getenv("GHD_LIVE_CANDIDATES"); raw != "" {
		var entries map[string][]string
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			t.Fatal(err)
		}
		for host, ips := range entries {
			if err := a.Hosts.Override(ctx, host, ips); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.GitHub.HTTP = pageOnlyClient{a.Network}
	r, err := a.GitHub.Fetch(ctx, github.Query{Owner: "JQLANG", Repo: "JQ", Tag: "jq-1.8.2"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Provider != "official-web" || len(r.Assets) == 0 {
		t.Fatalf("wrong provider: %+v", r)
	}
	for _, asset := range r.Assets {
		if asset.Name == "jq-1.8.2.tar.gz" {
			if asset.SHA256() != "71b8d6e8f5fe81f6c6d0d110e3892251f6ce76ed095abd315e26e6e1193af3af" {
				t.Fatal("official page digest missing")
			}
			t.Logf("provider=%s tag=%s assets=%d digest=%s", r.Provider, r.Tag, len(r.Assets), asset.SHA256())
			return
		}
	}
	t.Fatal("sample asset missing")
}
