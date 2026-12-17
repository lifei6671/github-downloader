package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	latestTestTagURL     = "https://github.com/example/client/releases/tag/v1.%d"
	latestTestCheckDelay = 5 * time.Hour
	latestTestAssetPath  = "/repos/example/client/releases/%d/assets"
	latestTestGlobal     = "global"
)

func TestSubscriptionLatestWeeklyReview(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	now := f.now.Add(latestTestCheckDelay)
	var tags, rest int
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == githubHost {
			tags++
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{sampleLocation: {fmt.Sprintf(latestTestTagURL, f.latest)}}, Body: http.NoBody}, nil
		}
		rest++
		return f.Do(req)
	})
	if r := f.check(t, false, now); len(r.Tasks) != previewTestMatches {
		t.Fatal(r)
	}
	f.entries = append(f.entries, fileNewArmDmg)
	rest = emptyCount
	f.ctx = github.WithReleaseCheck(t.Context())
	if _, err := f.a.GitHub.CheckLatest(f.ctx, previewTestOwner, previewTestRepo); err != nil {
		t.Fatal(err)
	}
	if r := f.check(t, false, now.Add(DefaultCheckHours*time.Hour)); len(r.Tasks) != emptyCount || rest != emptyCount || tags != singleItem {
		t.Fatal(r, rest, tags)
	}
	f.ctx = t.Context()
	if r := f.check(t, false, now.Add(fullReviewDays*hoursPerDay*time.Hour)); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	f.latest++
	if r := f.check(t, false, now.Add((fullReviewDays+singleIncrement)*hoursPerDay*time.Hour)); len(r.Tasks) != wantCount4 || tags != wantCount2 {
		t.Fatal(r, tags)
	}
	f.entries = append(f.entries, fileMoreArmDmg)
	if r := f.check(t, true, now.Add((fullReviewDays+singleIncrement)*hoursPerDay*time.Hour)); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
}

func TestSubscriptionMixedLatestReview(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.s.Channel = ChannelAll
	var err error
	f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, f.now)
	if err != nil {
		t.Fatal(err)
	}
	now := f.now.Add(latestTestCheckDelay)
	if r := f.check(t, false, now); len(r.Tasks) != previewTestMatches {
		t.Fatal(r)
	}
	f.entries = append(f.entries, fileNewArmDmg)
	f.ctx = github.WithReleaseCheck(t.Context())
	if _, err = f.a.GitHub.Latest(f.ctx, previewTestOwner, previewTestRepo, true); err != nil {
		t.Fatal(err)
	}
	before := f.calls
	if r := f.check(t, false, now.Add(DefaultCheckHours*time.Hour)); f.calls != before || len(r.Tasks) != emptyCount || r.Reason != SubscriptionUnchanged {
		t.Fatal(r, f.calls-before)
	}
	// A new pass must discover the mixed head, but need not scan its assets.
	f.ctx = github.WithReleaseCheck(t.Context())
	now = now.Add(testHours24 * time.Hour)
	if r := f.check(t, false, now); f.calls-before != wantCount2 || r.Reason != SubscriptionUnchanged {
		t.Fatal(r, f.calls-before)
	}
	f.version++
	f.ctx = github.WithReleaseCheck(t.Context())
	if r := f.check(t, false, now.Add(testHours24*time.Hour)); len(r.Tasks) != wantCount4 {
		t.Fatal(r)
	}
}

func (f *subscriptionFixture) markPreviews(t *testing.T, ids ...int64) {
	t.Helper()
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		res, err := f.Do(req)
		if err != nil || req.URL.Path != previewTestList {
			return res, err
		}
		var rows []github.Release
		if err = json.NewDecoder(res.Body).Decode(&rows); err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		for i := range rows {
			rows[i].Prerelease = slices.Contains(ids, rows[i].ID)
		}
		data, err := json.Marshal(rows)
		res.Body = io.NopCloser(strings.NewReader(string(data)))
		return res, err
	})
}

func TestSubscriptionPreviewExpansion(t *testing.T) {
	for _, channel := range []SubscriptionChannel{ChannelGlobal, ChannelAll} {
		t.Run(string(channel), func(t *testing.T) {
			f := subscriptionSetup(t, ModeAll, StartFuture)
			f.now = time.Now().UTC().Add(-testHours2 * time.Hour)
			f.entries = []string{fileAppArm64Dmg}
			f.markPreviews(t, sampleID2, sampleID4)
			if r := f.check(t, true, f.now.Add(testHours2*time.Hour)); len(r.Tasks) != wantCount2 {
				t.Fatal(r)
			}
			if channel == ChannelGlobal {
				p := f.a.Preferences()
				p.Library.IncludePrereleases = true
				if err := f.a.Save(f.ctx, p); err != nil {
					t.Fatal(err)
				}
			} else {
				f.s.Channel = channel
				var err error
				f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, f.now.Add(testHours2*time.Hour))
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := f.a.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(f.ctx, f.dir, true)
			if err != nil {
				t.Fatal(err)
			}
			f.a = reopened
			f.markPreviews(t, sampleID2, sampleID4)
			f.version = sampleRevision4
			at := f.now.Add(testHours4 * time.Hour)
			r := f.check(t, true, at)
			if len(r.Tasks) != singleItem || len(r.Unconfirmed()) != singleItem ||
				r.Pending[firstIndex].Resource.ReleaseID != sampleID2 || r.Pending[firstIndex].Reason != SubscriptionPreviewBackfill {
				t.Fatal(r)
			}
			if err := f.a.ApproveSubscription(f.ctx, f.s, r, r.Unconfirmed()); err != nil {
				t.Fatal(err)
			}
			r = f.check(t, true, at.Add(time.Hour))
			if len(r.Tasks) != singleItem || len(r.Pending) != emptyCount || len(f.a.Downloads.Tasks()) != wantCount4 {
				t.Fatal(r)
			}
		})
	}
}

func TestSubscriptionPrereleaseAnchor(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	f.markPreviews(t, sampleID2)
	f.s.Channel, f.s.Start, f.s.InitialReleaseID = ChannelStable, StartHistory, sampleID2
	var err error
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b := f.history(t, HistoryScope{Kind: HistorySince, ReleaseID: sampleID2})
	if b.Status != HistoryReady || len(b.Items) != singleItem || b.Items[firstIndex].Planned.Resource.ReleaseID != sampleID3 {
		t.Fatal(b)
	}
	r := f.check(t, true, f.now.Add(latestTestCheckDelay))
	if len(r.Tasks) != singleItem || f.a.Downloads.Tasks()[firstIndex].Resource.ReleaseID != sampleID3 {
		t.Fatal(r)
	}
}

func TestArchiveCurrentUsesOfficialSelection(t *testing.T) {
	for _, channel := range []SubscriptionChannel{ChannelStable, ChannelAll} {
		t.Run(string(channel), func(t *testing.T) {
			f := subscriptionSetup(t, ModeAll, StartCurrent)
			now := f.now
			f.now = now.Add(-testHours10 * time.Hour)
			f.entries = []string{fileAppArm64Dmg}
			f.latest = sampleRevision2
			f.s.Channel = channel
			var err error
			f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, now)
			if err != nil {
				t.Fatal(err)
			}
			var latestCalls int
			f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
				res, err := f.Do(req)
				if req.URL.Path == guardLatestPath {
					latestCalls++
				}
				if err != nil || req.URL.Path != previewTestList || channel == ChannelStable {
					return res, err
				}
				var rows []github.Release
				if err = json.NewDecoder(res.Body).Decode(&rows); err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				// The first eligible preview precedes two releases tied for
				// the most recent publication time.
				slices.Reverse(rows)
				rows[firstIndex].Prerelease = true
				rows[secondIndex].PublishedAt = rows[len(rows)-lastIndexOffset].PublishedAt
				data, err := json.Marshal(rows)
				res.Body = io.NopCloser(strings.NewReader(string(data)))
				return res, err
			})
			wantID, wantCalls := int64(sampleID2), singleItem
			if channel == ChannelAll {
				wantID, wantCalls = sampleID1, emptyCount
			}
			result := f.check(t, true, now)
			tasks := f.a.Downloads.Tasks()
			if len(tasks) != singleItem || tasks[firstIndex].Resource.ReleaseID != wantID {
				t.Fatal(result.Reason, tasks)
			}
			f.latest = sampleRevision3
			if next := f.check(t, true, now.Add(time.Hour)); len(next.Tasks) != emptyCount || latestCalls != wantCalls {
				t.Fatal(next, latestCalls)
			}
		})
	}
}

func TestMixedLatestSharesLibraryCheckButVerifiesAssets(t *testing.T) {
	f := subscriptionSetup(t, previewTestMode, previewTestStart)
	f.s.Channel = previewWithPrereleases
	var err error
	f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.ctx = github.WithReleaseCheck(f.ctx)
	var pages, assets int
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == previewTestList {
			pages++
		}
		if strings.HasSuffix(req.URL.Path, previewTestAssets) {
			assets++
		}
		return f.Do(req)
	})
	r, err := f.a.GitHub.Latest(f.ctx, previewTestOwner, previewTestRepo, true)
	if err != nil || r.ID != int64(f.version) {
		t.Fatal(r, err)
	}
	result := f.check(t, true, f.now.Add(latestTestCheckDelay))
	if pages != previewTestFirst || assets != previewTestFirst || len(result.Tasks) != previewTestMatches {
		t.Fatal(pages, assets, result.Reason, len(result.Tasks))
	}
	f.ctx = github.WithReleaseCheck(t.Context())
	f.check(t, true, f.now.Add(latestTestCheckDelay+time.Hour))
	if pages != previewTestSecond {
		t.Fatal(pages)
	}
}

// The next row is published later. Neither that timestamp nor the presence
// of a next page should displace the first eligible release.
func TestMixedLatestStopsAtFirstRelease(t *testing.T) {
	for _, tc := range []struct {
		drafts          int
		firstIsPreview  bool
		channel         SubscriptionChannel
		publishOnResume bool
		rounds          [][]int
	}{
		{previewTestNoItems, true, previewWithPrereleases, false, [][]int{{previewTestFirst}}},
		{previewTestFirst, false, previewWithPrereleases, false, [][]int{{previewTestFirst}}},
		{releaseListPageSize, true, latestTestGlobal, false, [][]int{{previewTestFirst, previewTestSecond}}},
		{maintenancePagesPerDirection * releaseListPageSize, true, previewWithPrereleases, true, [][]int{
			{previewTestFirst, previewTestSecond}, {wantCount3, previewTestSecond, previewTestFirst},
		}},
		{maintenancePagesPerDirection * releaseListPageSize, true, previewWithPrereleases, false, [][]int{
			{previewTestFirst, previewTestSecond}, {wantCount3, previewTestSecond, previewTestFirst},
		}},
		{sampleCount4 * releaseListPageSize, true, previewWithPrereleases, false, [][]int{
			{previewTestFirst, previewTestSecond}, {wantCount3, wantCount4},
			{wantCount5, wantCount4, wantCount3}, {previewTestSecond, previewTestFirst, wantCount5},
		}},
	} {
		f := subscriptionSetup(t, previewTestMode, previewTestStart)
		f.s.Channel = tc.channel
		if tc.channel == latestTestGlobal {
			prefs := f.a.Preferences()
			prefs.Library.IncludePrereleases = true
			if err := f.a.Save(f.ctx, prefs); err != nil {
				t.Fatal(err)
			}
			// This test follows newly published releases after the channel change.
			f.now = time.Now().UTC()
		}
		var err error
		f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, f.now)
		if err != nil {
			t.Fatal(err)
		}
		var pages []int
		var assetPaths []string
		versions := max(previewTestVersions, tc.drafts+singleItem)
		firstPublished := tc.drafts
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != previewTestList {
				if strings.HasSuffix(req.URL.Path, previewTestAssets) {
					assetPaths = append(assetPaths, req.URL.Path)
				}
				return f.Do(req)
			}
			page, err := strconv.Atoi(req.URL.Query().Get(previewTestPage))
			if err != nil {
				t.Fatal(err)
			}
			pages = append(pages, page)
			start := (page - previewTestFirst) * releaseListPageSize
			end := min(start+releaseListPageSize, versions)
			var rows []github.Release
			for i := start; i < end; i++ {
				id := versions - i
				rows = append(rows, github.Release{
					ID: int64(id), Tag: fmt.Sprintf(previewTestTag, id), Draft: i < tc.drafts && i != firstPublished,
					Prerelease:  (i == firstPublished) == tc.firstIsPreview,
					PublishedAt: f.now.Add(time.Duration(i+previewTestFirst) * time.Minute),
				})
			}
			data, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			h := make(http.Header)
			if end < versions {
				h.Set(previewTestLink, fmt.Sprintf(previewTestNext, page+previewTestFirst, releaseListPageSize))
			}
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
		})
		for round, want := range tc.rounds {
			if round > firstIndex && tc.publishOnResume {
				firstPublished = firstIndex
			}
			pages = nil
			result := f.check(t, true, f.now.Add(latestTestCheckDelay+time.Duration(round)*time.Minute))
			if !slices.Equal(pages, want) {
				t.Fatal(tc, round, pages, want)
			}
			if round+singleIncrement < len(tc.rounds) {
				if result.Reason != SubscriptionScanning || len(result.Tasks) != emptyCount || len(assetPaths) != emptyCount {
					t.Fatal(result, assetPaths)
				}
			} else if len(result.Tasks) != previewTestMatches {
				t.Fatal(result)
			}
		}
		wantID := versions - firstPublished
		if !slices.Equal(assetPaths, []string{fmt.Sprintf(latestTestAssetPath, wantID)}) {
			t.Fatal(tc, assetPaths, wantID)
		}
		for _, task := range f.a.Downloads.Tasks() {
			if task.Resource.ReleaseID != int64(wantID) || task.Resource.Prerelease != tc.firstIsPreview {
				t.Fatal(tc, task.Resource)
			}
		}
		t.Log(tc, pages, assetPaths)
	}
}
