package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

const testFeed = "https://github.com" + updateRoot + "latest/download/update-windows-amd64.json"

func TestUpdateOnlyFollowsProjectAssets(t *testing.T) {
	const api = "https://api.github.com/repos/lifei6671/github-downloader/releases/latest"
	const asset = "https://github.com" + updateRoot + "download/v1.0.0/github-downloader-1.0.0-windows-amd64.tar.gz"
	const delta = "https://github.com" + updateRoot + "download/v1.0.0/github-downloader-0.9.0-to-1.0.0-windows-amd64.delta"
	const cdn = "https://release-assets.githubusercontent.com/file"
	for _, tc := range []struct {
		start, target string
		want          int
		success       bool
	}{
		{testFeed, cdn, 2, true}, {asset, cdn, 2, true}, {testFeed, api, 1, false}, {asset, api, 1, false}, {api, "", 0, false},
		{delta, cdn, 2, true}, {delta, "https://example.org/patch.delta", 1, false},
		{"https://github.com/another/project/releases/download/v1/other.tar.gz", "", 0, false},
		{testFeed, "https://example.org/fallback", 1, false}, {cdn, "", 0, false},
	} {
		calls := 0
		client := &http.Client{Transport: updateTransport{func(req *http.Request) (*http.Response, error) {
			calls++
			res := &http.Response{StatusCode: 200, Header: make(http.Header), Request: req, Body: io.NopCloser(strings.NewReader("ok"))}
			if calls == 1 && tc.target != "" {
				res.StatusCode = 302
				res.Header.Set("Location", tc.target)
			}
			return res, nil
		}}}
		res, err := client.Get(tc.start)
		if res != nil {
			res.Body.Close()
		}
		if (err == nil) != tc.success || calls != tc.want {
			t.Fatal(tc, calls, err)
		}
	}
}

func TestSoftwareUpdateDailyCache(t *testing.T) {
	dir := t.TempDir()
	open := func() *App {
		a, err := Open(t.Context(), dir, false)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := open()
	calls := 0
	code := 200
	client := &http.Client{Transport: updateTransport{func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: code, Header: make(http.Header), Request: req, Body: io.NopCloser(strings.NewReader("manifest"))}, nil
	}}}
	check := func(auto bool) (time.Duration, error) {
		return a.CheckSoftware(t.Context(), auto, func(ctx context.Context) error {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, testFeed, nil)
			if err != nil {
				return err
			}
			res, err := client.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				return errors.New("updater rejected manifest")
			}
			b, err := io.ReadAll(res.Body)
			if string(b) != "manifest" {
				t.Fatal("missing cached manifest")
			}
			return err
		})
	}
	if delay, err := check(true); err != nil || calls != 1 || delay != 24*time.Hour {
		t.Fatal(delay, calls, err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a = open()
	defer a.Close()
	if delay, err := check(true); err != nil || calls != 1 || delay <= 23*time.Hour {
		t.Fatal(delay, calls, err)
	}
	code = 404
	var status *network.StatusError
	if _, err := check(false); !errors.As(err, &status) || status.Status != 404 || calls != 2 {
		t.Fatal(calls, err)
	}
	if _, err := check(true); err != nil || calls != 2 {
		t.Fatal("last known release lost", err, calls)
	}
	var cache updateCache
	if err := a.Store.Get(t.Context(), updateCacheKey, &cache); err != nil {
		t.Fatal(err)
	}
	cache.Checked = time.Now().Add(-25 * time.Hour)
	if err := a.Store.Put(t.Context(), updateCacheKey, cache); err != nil {
		t.Fatal(err)
	}
	code = 200
	if _, err := check(true); err != nil || calls != 3 {
		t.Fatal(calls, err)
	}
}
