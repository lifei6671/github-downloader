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

const (
	updateFixtureApi   = "https://api.github.com/repos/lifei6671/github-downloader/releases/latest"
	updateFixtureAsset = "https://github.com" + updateRoot + "download/v1.0.0/github-downloader-1.0.0-windows-amd64.tar.gz"
	updateFixtureDelta = "https://github.com" + updateRoot + "download/v1.0.0/github-downloader-0.9.0-to-1.0.0-windows-amd64.delta"
	updateFixtureCdn   = "https://release-assets.githubusercontent.com/file"
	testFeed           = "https://github.com/lifei6671/github-downloader/releases/latest/download/update-windows-amd64.json"
	macFeed            = "https://github.com/lifei6671/github-downloader/releases/latest/download/update-darwin-universal.json"
	renamedMacFeed     = "https://github.com/lifei6671/gittrove/releases/latest/download/update-darwin-universal.json"
	renamedFeed        = "https://github.com/lifei6671/gittrove/releases/latest/download/update-windows-amd64.json"
	renamedDownload    = "https://github.com/lifei6671/gittrove/releases/download/v1.0.0/"
	renamedManifest    = renamedDownload + "update-windows-amd64.json"
	renamedAsset       = renamedDownload + "github-downloader-1.0.0-windows-amd64.tar.gz"
	renamedDelta       = renamedDownload + "github-downloader-0.9.0-to-1.0.0-windows-amd64.delta"
	otherOwnerFeed     = "https://github.com/another/gittrove/releases/latest/download/update-windows-amd64.json"
	similarRepoFeed    = "https://github.com/lifei6671/gittrove-registry/releases/latest/download/update-windows-amd64.json"
	nonAssetURL        = "https://github.com/lifei6671/gittrove/releases/tag/v1.0.0"
	uncleanAssetURL    = renamedDownload + "%2e%2e/file"
)

func TestUpdateOnlyFollowsProjectAssets(t *testing.T) {
	for _, tc := range []struct {
		start, target string
		want          int
		success       bool
	}{
		{testFeed, updateFixtureCdn, sampleCount2, true}, {updateFixtureAsset, updateFixtureCdn, sampleCount2, true}, {testFeed, updateFixtureApi, sampleCount1, false}, {updateFixtureAsset, updateFixtureApi, sampleCount1, false}, {updateFixtureApi, emptyString, sampleCount0, false},
		{updateFixtureDelta, updateFixtureCdn, sampleCount2, true}, {updateFixtureDelta, urlExampleOrgPatchDelta, sampleCount1, false},
		{renamedAsset, updateFixtureCdn, sampleCount2, true}, {renamedDelta, updateFixtureCdn, sampleCount2, true},
		{macFeed, renamedMacFeed, sampleCount2, true},
		{testFeed, otherOwnerFeed, sampleCount1, false}, {testFeed, similarRepoFeed, sampleCount1, false},
		{renamedFeed, nonAssetURL, sampleCount1, false}, {renamedAsset, uncleanAssetURL, sampleCount1, false},
		{urlGithubComAnotherProjectReleasesDownload, emptyString, sampleCount0, false},
		{testFeed, urlExampleOrgFallback, sampleCount1, false}, {updateFixtureCdn, emptyString, sampleCount0, false},
	} {
		calls := sampleCount0
		client := &http.Client{Transport: updateTransport{func(req *http.Request) (*http.Response, error) {
			calls++
			res := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Request: req, Body: io.NopCloser(strings.NewReader(codeOK))}
			if calls == wantCount1 && tc.target != emptyString {
				res.StatusCode = http.StatusFound
				res.Header.Set(sampleLocation, tc.target)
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

func TestSoftwareUpdateRepositoryRename(t *testing.T) {
	for _, chain := range [][]string{
		{testFeed, renamedFeed, renamedManifest, updateFixtureCdn},
		{updateFixtureAsset, renamedAsset, updateFixtureCdn},
		{updateFixtureDelta, renamedDelta, updateFixtureCdn},
	} {
		start := chain[firstIndex]
		client := (&App{}).UpdateClient()
		client.Transport = updateTransport{func(req *http.Request) (*http.Response, error) {
			if len(chain) == emptyCount || req.URL.String() != chain[firstIndex] || !network.IsFirstHop(req.Context()) {
				t.Fatal(start, req.URL, chain)
			}
			chain = chain[secondIndex:]
			res := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Request: req, Body: http.NoBody}
			if len(chain) == emptyCount {
				res.Body = io.NopCloser(strings.NewReader(sampleManifest))
			} else {
				res.StatusCode = http.StatusFound
				if req.Response == nil {
					res.StatusCode = http.StatusMovedPermanently
				}
				res.Header.Set(sampleLocation, chain[firstIndex])
			}
			return res, nil
		}}
		check := &feedCheck{}
		ctx := t.Context()
		if start == testFeed {
			ctx = context.WithValue(ctx, checkKey{}, check)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, start, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Error(start, err)
			continue
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || len(chain) != emptyCount || string(body) != sampleManifest {
			t.Fatal(start, chain, err)
		}
		if start == testFeed && (check.cache.Path != req.URL.Path || string(check.cache.Manifest) != sampleManifest) {
			t.Fatal(check.cache)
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
	calls := sampleCount0
	code := http.StatusOK
	client := &http.Client{Transport: updateTransport{func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: code, Header: make(http.Header), Request: req, Body: io.NopCloser(strings.NewReader(sampleManifest))}, nil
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
			if res.StatusCode != http.StatusOK {
				return errors.New(sampleUpdaterRejectedManifest)
			}
			b, err := io.ReadAll(res.Body)
			if string(b) != sampleManifest {
				t.Fatal(msgMissingCachedManifest)
			}
			return err
		})
	}
	if delay, err := check(true); err != nil || calls != wantCount1 || delay != testHours24*time.Hour {
		t.Fatal(delay, calls, err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a = open()
	defer a.Close()
	if delay, err := check(true); err != nil || calls != wantCount1 || delay <= testHours23*time.Hour {
		t.Fatal(delay, calls, err)
	}
	code = http.StatusNotFound
	var status *network.StatusError
	if _, err := check(false); !errors.As(err, &status) || status.Status != http.StatusNotFound || calls != wantCount2 {
		t.Fatal(calls, err)
	}
	if _, err := check(true); err != nil || calls != wantCount2 {
		t.Fatal(msgLastKnownReleaseLost, err, calls)
	}
	var cache updateCache
	if err := a.Store.Get(t.Context(), updateCacheKey, &cache); err != nil {
		t.Fatal(err)
	}
	cache.Checked = time.Now().Add(-testHours25 * time.Hour)
	if err := a.Store.Put(t.Context(), updateCacheKey, cache); err != nil {
		t.Fatal(err)
	}
	code = http.StatusOK
	if _, err := check(true); err != nil || calls != wantCount3 {
		t.Fatal(calls, err)
	}
}

const (
	msgLastKnownReleaseLost                    = "last known release lost"
	msgMissingCachedManifest                   = "missing cached manifest"
	sampleLocation                             = "Location"
	sampleManifest                             = "manifest"
	sampleUpdaterRejectedManifest              = "updater rejected manifest"
	urlExampleOrgFallback                      = "https://example.org/fallback"
	urlExampleOrgPatchDelta                    = "https://example.org/patch.delta"
	urlGithubComAnotherProjectReleasesDownload = "https://github.com/another/project/releases/download/v1/other.tar.gz"
)
