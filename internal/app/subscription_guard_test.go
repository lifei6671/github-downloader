package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	guardLatest     = "latest"
	guardStart      = "future"
	guardLatestPath = "/repos/example/client/releases/latest"
	guardAssetPath  = "/repos/example/client/releases/3/assets"
	guardPageKey    = "per_page"
	guardReleaseID  = 3
	guardTag        = "v1.3"
	guardPublished  = 2 * time.Hour
	guardScan       = 5 * time.Hour
	guardNoCalls    = 0
	guardOne        = 1
	guardFirst      = 0
	guardTasks      = 3
	guardOriginal   = "app-v1.2-arm64.apk"
	guardNext       = "app-v1.3-aarch64.apk"
	guardExtra      = "app-v1.3-x64.apk"
	guardVersion    = "v1.2"
	guardFormat     = "apk"
)

func TestSubscriptionGuardCache(t *testing.T) {
	for _, changed := range []bool{false, true} {
		f := subscriptionSetup(t, guardLatest, guardStart)
		r := github.Release{ID: guardReleaseID, Tag: guardTag, PublishedAt: f.now.Add(guardPublished)}
		full, err := f.a.RuleRelease(f.ctx, f.s, r)
		if err != nil {
			t.Fatal(err)
		}
		if changed {
			full.Assets = full.Assets[guardOne:]
		}
		encoded, err := json.Marshal(full)
		if err != nil {
			t.Fatal(err)
		}
		pages := guardNoCalls
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case guardLatestPath:
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(encoded)), Request: req}, nil
			case guardAssetPath:
				pages++
				if req.URL.Query().Get(guardPageKey) != strconv.Itoa(network.SubscriptionAssetPageSize) {
					t.Fatal(req.URL)
				}
			}
			return f.Do(req)
		})
		result := f.check(t, true, f.now.Add(guardScan))
		want := guardNoCalls
		if changed {
			want = guardOne
		}
		if len(result.Tasks) != guardTasks || pages != want {
			t.Fatal(changed, pages, result)
		}
	}
}

func TestSubscriptionGuardSelection(t *testing.T) {
	for _, names := range [][]string{{guardNext}, {guardNext, guardExtra}, {guardExtra}} {
		f := subscriptionSetup(t, guardLatest, guardStart)
		r := github.Release{Tag: guardVersion, Assets: []github.Asset{{ID: guardOne, Name: guardOriginal}}}
		rules, err := assetmatch.Capture(r, []assetmatch.Rule{{ID: guardFormat, Extension: guardFormat, Enabled: true, Policy: assetmatch.All}})
		if err != nil {
			t.Fatal(err)
		}
		f.s, err = f.a.saveSubscription(f.ctx, f.s, rules, nil, f.now)
		if err != nil {
			t.Fatal(err)
		}
		f.entries = names
		at := f.now.Add(guardScan)
		result := f.check(t, true, at)
		if len(names) == guardOne && names[guardFirst] == guardNext {
			if len(result.Tasks) != guardOne {
				t.Fatal(result)
			}
			continue
		}
		if len(result.Tasks) != guardNoCalls || len(result.Pending) != len(names) {
			t.Fatal(result)
		}
		for _, item := range result.Pending {
			want := SubscriptionSelectionChanged
			if item.Asset.Name == guardExtra {
				want = SubscriptionUnexpectedAsset
			}
			if item.Reason != want {
				t.Fatal(item)
			}
		}
		if err = f.a.ApproveSubscription(f.ctx, f.s, result, []int{guardFirst}); err != nil {
			t.Fatal(err)
		}
		result = f.check(t, true, at)
		if len(result.Tasks) != guardOne || len(result.Pending) != len(names)-guardOne {
			t.Fatal(result)
		}
	}
}

func TestSubscriptionGuardMissingUpload(t *testing.T) {
	f := subscriptionSetup(t, guardLatest, guardStart)
	f.entries = []string{guardNext, guardExtra}
	r := github.Release{Tag: guardTag, Assets: []github.Asset{{ID: guardOne, Name: guardNext}, {ID: guardReleaseID, Name: guardExtra}}}
	rules, err := assetmatch.Capture(r, []assetmatch.Rule{{ID: guardFormat, Extension: guardFormat, Enabled: true, Policy: assetmatch.All}})
	if err != nil {
		t.Fatal(err)
	}
	f.s, err = f.a.saveSubscription(f.ctx, f.s, rules, nil, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.entries = f.entries[:guardOne]
	at := f.now.Add(guardScan)
	result := f.check(t, true, at)
	if len(result.Tasks) != guardNoCalls || len(result.Pending) != guardOne || result.Reason != SubscriptionSelectionChanged {
		t.Fatal(result)
	}
	f.entries = append(f.entries, guardExtra)
	result = f.check(t, true, at.Add(time.Hour))
	if len(result.Tasks) != len(f.entries) || len(result.Pending) != guardNoCalls {
		t.Fatal(result)
	}
}
