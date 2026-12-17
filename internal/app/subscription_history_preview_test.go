package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	previewWithPrereleases SubscriptionChannel = "all"
	previewStableOnly      SubscriptionChannel = "stable"
)

const (
	previewTestMode             = "latest"
	previewTestOwner            = "example"
	previewTestRepo             = "client"
	previewTestStart            = "future"
	previewTestCount            = 5
	previewTestFirstIndex       = 0
	previewTestAlteredName      = "changed.zip"
	previewTestTagFive          = "v1.5"
	previewTestVersions         = 67
	previewTestFiles            = 22
	previewTestRepoCalls        = 1
	previewTestFirstStableCount = 2
	previewTestNewestCreated    = previewTestVersions - previewTestCount
	previewTestMatches          = 3
	previewTestNoItems          = 0
	previewTestFirst            = 1
	previewTestSecond           = 2
	previewTestFirstPage        = "1"
	previewTestPage             = "page"
	previewTestPageSize         = "per_page"
	previewTestList             = "/repos/example/client/releases"
	previewTestAssets           = "/assets"
	previewTestTag              = "v1.%d"
	previewTestFile             = "other-%d.zip"
	previewTestLink             = "Link"
	previewTestNext             = `<https://api.github.com/repos/example/client/releases?page=%d&per_page=%d>; rel="next"`
	previewTestAssetNext        = `<https://api.github.com/repos/example/client/releases/3/assets?page=2&per_page=100>; rel="next"`
	previewTestRetry            = "Retry-After"
	previewTestWait             = "60"
	previewTestEmpty            = "[]"
)

func TestSharedReleasePreviews(t *testing.T) {
	f := subscriptionSetup(t, previewTestMode, previewTestStart)
	f.version = previewTestCount
	f.calls = previewTestNoItems
	rows, err := f.a.GitHub.ListReleases(f.ctx, previewTestOwner, previewTestRepo, previewTestFirst)
	if err != nil || len(rows) != f.version || f.calls != previewTestFirst {
		t.Fatal(err, len(rows), f.calls)
	}
	latest := rows[previewTestFirstIndex]
	// The picker sorts its copy, not the official page used by validation.
	slices.Reverse(rows)
	full, err := f.a.RuleRelease(f.ctx, f.s, latest)
	if err != nil || len(full.Assets) != len(f.entries) || f.calls != previewTestFirst+previewTestRepoCalls+previewTestFirst {
		t.Fatal(err, full, f.calls)
	}
	full.Assets[previewTestFirstIndex].Name = previewTestAlteredName
	before := f.calls
	cached, err := f.a.RuleRelease(f.ctx, f.s, latest)
	if err != nil || !cached.Cached || cached.Assets[previewTestFirstIndex].Name != f.entries[previewTestFirstIndex] || before != f.calls {
		t.Fatal(err, cached, f.calls)
	}
	validate := func() {
		t.Helper()
		seen := previewTestNoItems
		err := f.a.CheckRuleReleases(f.ctx, f.s, latest.ID, func(r github.Release, total int, _ string) {
			if r.ID == latest.ID || len(r.Assets) != len(f.entries) || total != previewTestCount-previewTestFirst {
				t.Fatal(r, total)
			}
			seen++
		})
		if err != nil || seen != previewTestCount-previewTestFirst {
			t.Fatal(err, seen)
		}
	}
	validate()
	if f.calls != previewTestRepoCalls+previewTestFirst+previewTestCount {
		t.Fatal(f.calls)
	}
	before = f.calls
	validate()
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: previewTestCount})
	if b.Status != HistoryReady || len(b.Items) != previewTestCount*previewTestMatches || before != f.calls {
		t.Fatal(b.Status, len(b.Items), before, f.calls)
	}
	t.Log(before, f.calls-before)
	if err = f.a.GitHub.InvalidateReleasePreview(f.ctx, previewTestOwner, previewTestRepo); err != nil {
		t.Fatal(err)
	}
	f.entries[previewTestFirstIndex] = previewTestAlteredName
	refreshed, err := f.a.RuleRelease(f.ctx, f.s, latest)
	if err != nil || refreshed.Cached || refreshed.Assets[previewTestFirstIndex].Name != previewTestAlteredName || f.calls-before != previewTestRepoCalls+previewTestFirst {
		t.Fatal(err, refreshed, f.calls)
	}
}

func TestManualCheckInvalidatesSharedPreviews(t *testing.T) {
	f := subscriptionSetup(t, previewTestMode, previewTestStart)
	picker := func() []github.Release {
		t.Helper()
		rows, err := f.a.GitHub.ListReleases(f.ctx, previewTestOwner, previewTestRepo, previewTestFirst)
		if err != nil || len(rows) != f.version {
			t.Fatal(err, rows)
		}
		return rows
	}
	current := picker()[previewTestFirstIndex]
	if _, err := f.a.RuleRelease(f.ctx, f.s, current); err != nil {
		t.Fatal(err)
	}
	f.version++
	f.entries[previewTestFirstIndex] = previewTestAlteredName
	if err := f.a.Library.Check(f.ctx, f.a.Preferences().Library, true, f.s.EntryID, nil); err != nil {
		t.Fatal(err)
	}
	picker()
	full, err := f.a.RuleRelease(f.ctx, f.s, current)
	if err != nil || full.Cached || full.Assets[previewTestFirstIndex].Name != previewTestAlteredName {
		t.Fatal(err, full)
	}
}

func TestSharedPreviewHistoryFirst(t *testing.T) {
	f := subscriptionSetup(t, previewTestMode, previewTestStart)
	f.version = previewTestCount
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: previewTestCount})
	before := f.calls
	rows, err := f.a.GitHub.ListReleases(f.ctx, previewTestOwner, previewTestRepo, previewTestFirst)
	if err != nil || len(rows) != previewTestCount || rows[previewTestFirstIndex].Tag != previewTestTagFive {
		t.Fatal(rows, err)
	}
	for _, r := range b.Releases {
		got, err := f.a.RuleRelease(f.ctx, f.s, r)
		if err != nil || !got.Cached || len(got.Assets) != len(f.entries) {
			t.Fatal(got, err)
		}
	}
	if before != f.calls {
		t.Fatal(before, f.calls)
	}
}

const (
	arkeSecondPage   = "v0.11.0 v0.11.0-rc.1 v0.10.3 v0.10.2 v0.10.1 v0.10.0 v0.10.0-rc.3 v0.10.0-rc.2 v0.10.0-rc.1 v0.9.2 v0.9.1 v0.9.0 v0.9.0-rc.1 v0.8.1 v0.8.1-rc.1 v0.8.0 v0.8.0-rc.2 v0.8.0-rc.1 v0.7.3 v0.7.2"
	arkeStablePage   = "v0.13.2 v0.13.1 v0.13.0 v0.12.3 v0.12.2 v0.12.1 v0.12.0 v0.11.2 v0.11.1"
	arkeNextTags     = "v0.11.0 v0.11.0-rc.1"
	arkeNextStable   = "v0.11.0 v0.10.3"
	arkeTagSeparator = " "
)

func TestRecentHistoryArke(t *testing.T) {
	for _, tc := range []struct {
		channel SubscriptionChannel
		want    []string
		pages   int
	}{
		{previewWithPrereleases, []string{arkeCurrent, arkeFirstRC, arkeSecondRC, arkePatch, arkePatchRC}, previewTestFirst},
		{previewStableOnly, []string{arkeCurrent, arkePatch, arkeMinor, arkePrevious, arkePreviousPatch}, previewTestFirst},
		{previewStableOnly, strings.Fields(arkeStablePage + arkeTagSeparator + arkeNextStable), previewTestSecond},
		{previewWithPrereleases, strings.Fields(arkeTags + arkeTagSeparator + arkeNextTags), previewTestSecond},
	} {
		f := subscriptionSetup(t, previewTestMode, previewTestStart)
		f.s.Channel = tc.channel
		var pages, assets int
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			header := make(http.Header)
			body := previewTestEmpty
			switch {
			case req.URL.Path == previewTestList:
				pages++
				tags := arkeTags
				if pages == previewTestSecond {
					tags = arkeSecondPage
				}
				var rows []github.Release
				for i, tag := range strings.Fields(tags) {
					id := (pages-previewTestFirst)*releaseListPageSize + i + previewTestFirst
					rows = append(rows, github.Release{ID: int64(id), Tag: tag, Prerelease: strings.Contains(tag, arkeMarker), PublishedAt: f.now.Add(-time.Duration(id) * time.Minute)})
				}
				data, err := json.Marshal(rows)
				if err != nil {
					t.Fatal(err)
				}
				body = string(data)
				header.Set(previewTestLink, fmt.Sprintf(previewTestNext, pages+previewTestFirst, releaseListPageSize))
			case strings.HasSuffix(req.URL.Path, previewTestAssets):
				assets++
			default:
				return f.Do(req)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: len(tc.want)})
		for range len(tc.want) / historyRecentAssetLimit {
			if b.Status != HistoryPreview {
				break
			}
			var err error
			b, err = f.a.PreviewHistory(f.ctx, b.ID)
			if err != nil {
				t.Fatal(err)
			}
		}
		var displayed []string
		for _, r := range slices.Backward(b.Releases) {
			displayed = append(displayed, r.Tag)
		}
		if !slices.Equal(displayed, tc.want) || pages != tc.pages || assets != len(tc.want) || b.Status != HistoryReady {
			t.Fatal(tc.channel, displayed, pages, assets, b.Status)
		}
		t.Log(tc.channel, displayed, pages, assets)
	}
}

func TestRecentHistoryAcrossReleasePages(t *testing.T) {
	for _, channel := range []SubscriptionChannel{previewWithPrereleases, previewStableOnly} {
		t.Run(string(channel), func(t *testing.T) { testRecentPages(t, channel) })
	}
}

// The sixth release has the newest creation time. Neither it nor a later
// publication on the final page should displace the first menu entry.
func testRecentPages(t *testing.T, channel SubscriptionChannel) {
	f := subscriptionSetup(t, previewTestMode, previewTestStart)
	f.s.Channel = channel
	for len(f.entries) < previewTestFiles {
		f.entries = append(f.entries, fmt.Sprintf(previewTestFile, len(f.entries)))
	}
	calls := previewTestNoItems
	var pages []int
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		calls++
		if network.IsBackground(req.Context()) {
			t.Fatal(req.URL.Path)
		}
		if req.URL.Path != previewTestList {
			if strings.HasSuffix(req.URL.Path, previewTestAssets) && req.URL.Query().Get(previewTestPageSize) != strconv.Itoa(network.SubscriptionAssetPageSize) {
				t.Fatal(req.URL)
			}
			return f.Do(req)
		}
		page, err := strconv.Atoi(req.URL.Query().Get(previewTestPage))
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, page)
		start := (page - previewTestFirst) * releaseListPageSize
		end := min(start+releaseListPageSize, previewTestVersions)
		var releases []github.Release
		for i := start; i < end; i++ {
			id := previewTestVersions - i
			published := f.now.Add(time.Duration(id) * time.Minute)
			created := published.Add(-time.Hour)
			if id == previewTestNewestCreated {
				created = published.Add(-time.Minute)
			}
			if id == previewTestFirst {
				published = f.now.Add(time.Duration(previewTestVersions) * time.Hour)
			}
			preview := i >= previewTestFirstStableCount && i < releaseListPageSize
			releases = append(releases, github.Release{ID: int64(id), Tag: fmt.Sprintf(previewTestTag, id), CreatedAt: created, PublishedAt: published, Prerelease: preview})
		}
		data, err := json.Marshal(releases)
		if err != nil {
			t.Fatal(err)
		}
		h := make(http.Header)
		if end < previewTestVersions {
			h.Set(previewTestLink, fmt.Sprintf(previewTestNext, page+previewTestFirst, releaseListPageSize))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: previewTestCount})
	wantPages := []int{previewTestFirst}
	wantNewest := int64(previewTestVersions)
	if channel == previewStableOnly {
		wantPages = append(wantPages, previewTestSecond)
		for _, r := range b.Releases {
			if r.Prerelease {
				t.Fatal(r.Tag)
			}
		}
	}
	if b.Status != HistoryReady || b.Index != previewTestCount || len(b.Releases) != previewTestCount || b.Releases[b.Index-previewTestFirst].ID != wantNewest ||
		len(b.Items) != previewTestMatches*previewTestCount || !slices.Equal(pages, wantPages) || calls != previewTestRepoCalls+len(wantPages)+previewTestCount {
		t.Fatal(b.Status, releaseIDs(b.Releases), len(b.Items), pages, calls)
	}
	t.Log(b.Status, releaseIDs(b.Releases), pages, calls)
}

func TestRecentHistoryPageReduction(t *testing.T) {
	f := &archiveFeed{pages: previewTestVersions, limit: historyRecentPageLimit, oversize: previewTestCount}
	b := HistoryBatch{Scope: HistoryScope{Kind: HistoryRecent, Count: previewTestFirst}}
	more, err := b.Page.advanceBounded(t.Context(), f.source(t), historyRecentPageLimit, b.enoughRecent, func([]github.Release) error { return nil })
	if err != nil || more || f.highest != previewTestFirst || b.Page.Size != previewTestCount || !b.enoughRecent(b.Page.Rows) {
		t.Fatal(err, more, f.highest, f.sizes, releaseIDs(b.Page.Rows))
	}
}

func TestHistoryPreviewResumeAfterTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := subscriptionSetup(t, previewTestMode, previewTestStart)
		var pages []int
		f.serveAssetPages(t, previewTestSecond, &pages)
		normal := f.a.GitHub.HTTP
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == guardAssetPath && req.URL.Query().Get(previewTestPage) != previewTestFirstPage {
				time.Sleep(historyPreviewTimeout)
				return nil, req.Context().Err()
			}
			return normal.Do(req)
		})
		b, err := f.a.CreateHistory(f.ctx, f.s, f.s.Rules(), HistoryScope{Kind: HistoryRecent, Count: singleItem})
		if !errors.Is(err, context.DeadlineExceeded) || b.Status != HistoryPreview || len(b.Items) != emptyCount {
			t.Fatal(err, b.Status, b.Index)
		}
		f.a.GitHub.HTTP = normal
		b, err = f.a.PreviewHistory(f.ctx, b.ID)
		if err != nil || b.Status != HistoryReady || len(b.Items) != singleItem ||
			!slices.Equal(pages, []int{previewTestFirst, previewTestSecond}) {
			t.Fatal(err, b.Status, pages, len(b.Items))
		}
	})
}

func TestHistoryPreviewResumeAfterRateLimit(t *testing.T) {
	f := subscriptionSetup(t, previewTestMode, previewTestStart)
	first, second := previewTestNoItems, previewTestNoItems
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, previewTestAssets) {
			return f.Do(req)
		}
		if req.URL.Query().Get(previewTestPage) == previewTestFirstPage {
			first++
			res, err := f.Do(req)
			if err != nil {
				return nil, err
			}
			res.Header.Set(previewTestLink, previewTestAssetNext)
			return res, nil
		}
		second++
		res := &http.Response{Header: make(http.Header), StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(previewTestEmpty))}
		if second == previewTestFirst {
			res.StatusCode = http.StatusTooManyRequests
			res.Header.Set(previewTestRetry, previewTestWait)
		}
		return res, nil
	})
	b, err := f.a.CreateHistory(f.ctx, f.s, f.s.Rules(), HistoryScope{Kind: HistoryRecent, Count: previewTestFirst})
	if !errors.Is(err, network.ErrBudget) || network.RetryAt(err).IsZero() || b.Status != HistoryPreview || len(b.Items) != previewTestNoItems {
		t.Fatal(err, b.Status, b.Index)
	}
	b, err = f.a.PreviewHistory(f.ctx, b.ID)
	if err != nil || b.Status != HistoryReady || first != previewTestFirst || second != previewTestSecond || len(b.Items) != previewTestMatches {
		t.Fatal(err, b.Status, first, second, len(b.Items))
	}
}
