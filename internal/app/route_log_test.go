package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestRouteLogMarketAndDownload(t *testing.T) {
	const proxyAuthCode = "proxy_auth"
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	_, err = a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	_, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	a.catalog.reader = nil

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, urlExampleOrgSecretPrivate, http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	ep, err := network.ParseProxy(proxy.URL)
	mustCatalog(t, err)
	a.Network.SetProxy(ep, network.ProxyLogin{Username: testLoginName, Password: testLoginPassword}, false)
	a.Network.SetFallbackEnabled(true)
	if _, err = a.MarketView(ctx, MarketRefresh); !errors.Is(err, network.ErrProxyAuth) {
		t.Fatal(err)
	}
	task, err := a.Downloads.Enqueue(ctx, downloader.Resource{URL: urlGithubComOwnerAppReleasesDownloadV1ReleaseZip, Size: sampleBytes4}, filepath.Join(t.TempDir(), testReleaseZip))
	mustCatalog(t, err)
	if err = a.Downloads.Run(ctx, task.ID, nil); !errors.Is(err, network.ErrProxyAuth) {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(a.LogDirectory(), pathDesktopLog))
	mustCatalog(t, err)
	for _, secret := range []string{testLoginName, testLoginPassword, testReleaseZip, urlExampleOrgSecretPrivate, task.Path, github.ProjectCatalog} {
		if strings.Contains(string(data), secret) {
			t.Fatal(msgStoredProxySecret)
		}
	}
	seen := make(map[network.RouteStage]network.RouteEvent)
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var record struct {
			Msg   string
			Route network.RouteEvent
		}
		mustCatalog(t, dec.Decode(&record))
		if record.Msg != eventRoute {
			continue
		}
		e := record.Route
		if e.Fallback || e.ID == emptyString {
			t.Fatal(e)
		}
		if e.Stage == network.MarketIconCache && seen[network.MarketCache].ID != e.ID {
			continue
		}
		seen[e.Stage] = e
	}
	if cached := seen[network.MarketCache]; cached.ID == emptyString || cached.ID != seen[network.MarketIconCache].ID {
		t.Fatal(seen)
	}
	for _, stage := range []network.RouteStage{network.MarketIdentity, network.DownloadRequest} {
		e := seen[stage]
		if e.Failure != proxyAuthCode || !e.Proxy || e.Channel != network.OfficialProxy || e.IP != emptyString || e.ProxyIP != ep.Host {
			t.Fatal(seen)
		}
	}
	if req := seen[network.DownloadRequest]; req.Task != task.ID || req.ID != seen[network.DownloadDone].ID || req.ID == seen[network.MarketIdentity].ID {
		t.Fatal(seen)
	}
}
