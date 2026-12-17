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

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

// Koimsurai/Arke, page one with the RC releases interleaved by GitHub.
const (
	arkeCurrent       = "v0.13.2"
	arkeFirstRC       = "v0.13.2-rc.2"
	arkeSecondRC      = "v0.13.2-rc.1"
	arkePatch         = "v0.13.1"
	arkePatchRC       = "v0.13.1-rc.1"
	arkeMinor         = "v0.13.0"
	arkePrevious      = "v0.12.3"
	arkePreviousPatch = "v0.12.2"
	arkeMarker        = "-rc."
	arkeTags          = "v0.13.2 v0.13.2-rc.2 v0.13.2-rc.1 v0.13.1 v0.13.1-rc.1 v0.13.0 v0.13.0-rc.3 v0.13.0-rc.2 v0.13.0-rc.1 v0.12.3 v0.12.2 v0.12.1 v0.12.0 v0.12.0-rc.2 v0.12.0-rc.1 v0.11.2 v0.11.2-rc.2 v0.11.2-rc.1 v0.11.1 v0.11.1-rc.1"
)

func TestArkeRuleValidationOrder(t *testing.T) {
	for _, tc := range []struct {
		channel    SubscriptionChannel
		tags, want []string
	}{
		{previewWithPrereleases, strings.Fields(arkeTags), []string{arkeFirstRC, arkeSecondRC, arkePatch, arkePatchRC}},
		{previewStableOnly, strings.Fields(arkeTags), []string{arkePatch, arkeMinor, arkePrevious, arkePreviousPatch}},
		{previewWithPrereleases, []string{arkeCurrent, arkeFirstRC, arkeSecondRC, arkePatch}, []string{arkeFirstRC, arkeSecondRC, arkePatch}},
		{previewStableOnly, []string{arkeCurrent, arkeFirstRC, arkeSecondRC, arkePatch}, []string{arkePatch}},
	} {
		f := subscriptionSetup(t, previewTestMode, previewTestStart)
		f.s.Channel = tc.channel
		var page []github.Release
		for i, tag := range tc.tags {
			page = append(page, github.Release{ID: int64(i + previewTestFirst), Tag: tag, PublishedAt: f.now, Prerelease: strings.Contains(tag, arkeMarker)})
		}
		data, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		var requests int
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			body := previewTestEmpty
			switch {
			case req.URL.Path == previewTestList:
				body = string(data)
			case strings.HasSuffix(req.URL.Path, previewTestAssets):
				requests++
			default:
				return f.Do(req)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		var got []string
		err = f.a.CheckRuleReleases(f.ctx, f.s, previewTestFirst, func(r github.Release, _ int, _ string) { got = append(got, r.Tag) })
		if err != nil || !slices.Equal(got, tc.want) || requests != len(tc.want) {
			t.Fatal(err, got, tc.want, requests)
		}
		t.Log(tc.channel, got)
	}
}

func TestSubscriptionRuleTagPages(t *testing.T) {
	for _, size := range []int{smallReleasePageSize, singleReleasePageSize} {
		f := subscriptionSetup(t, ModeLatest, StartFuture)
		var last int
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			if req.URL.Path != previewTestList {
				return f.Do(req)
			}
			limit, _ := strconv.Atoi(req.URL.Query().Get(previewTestPageSize))
			if limit > size {
				return nil, network.ErrSubscriptionPageSize
			}
			page, _ := strconv.Atoi(req.URL.Query().Get(previewTestPage))
			last = page * limit
			var rows []github.Release
			for id := last - limit + singleIncrement; id <= last; id++ {
				rows = append(rows, github.Release{ID: int64(id), Tag: fmt.Sprintf(previewTestTag, id), PublishedAt: f.now})
			}
			data, err := json.Marshal(rows)
			h := make(http.Header)
			h.Set(previewTestLink, fmt.Sprintf(previewTestNext, page+pageStep, limit))
			return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(string(data))), Request: req}, err
		})
		for _, id := range []int{size + singleIncrement, releaseListPageSize, releaseListPageSize + singleIncrement} {
			full, err := f.a.RuleRelease(f.ctx, f.s, github.Release{Tag: fmt.Sprintf(previewTestTag, id)})
			if id > releaseListPageSize {
				if !errors.Is(err, github.ErrSubscriptionIdentity) || last > releaseListPageSize {
					t.Fatal(size, last, full.ID, err)
				}
			} else if err != nil || full.ID != int64(id) || len(full.Assets) != len(f.entries) || last > id+size-singleIncrement {
				t.Fatal(size, last, full.ID, err)
			}
		}
	}
}

func TestSubscriptionRuleValidation(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.version = sampleRevision7
	var seen []int64
	var pending []string
	err := f.a.CheckRuleReleases(f.ctx, f.s, sampleCount7, func(r github.Release, total int, next string) {
		pending = append(pending, next)
		if total != wantCount4 || len(r.Assets) != len(f.entries) {
			t.Fatal(total, r)
		}
		seen = append(seen, r.ID)
	})
	if err != nil || !slices.Equal(seen, []int64{sampleCount6, sampleCount5, sampleCount4, sampleCount3}) {
		t.Fatal(seen, err)
	}
	if !slices.Equal(pending, []string{previewTestTagFive, sampleV14, guardTag, emptyString}) {
		t.Fatal(pending)
	}
	if b, err := f.a.History(f.ctx, sampleID42); err != nil || b.ID != emptyString || len(f.a.Downloads.Tasks()) != emptyCount {
		t.Fatal(b, err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	cancel()
	if err := f.a.CheckRuleReleases(ctx, f.s, sampleCount7, func(github.Release, int, string) { t.Fatal(msgUsedCanceledResult) }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	f.repoID++
	if err := f.a.GitHub.InvalidateReleasePreview(f.ctx, previewTestOwner, previewTestRepo); err != nil {
		t.Fatal(err)
	}
	if err := f.a.CheckRuleReleases(f.ctx, f.s, sampleCount7, func(github.Release, int, string) { t.Fatal(msgWrongRepository) }); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
}

const (
	msgUsedCanceledResult = "used canceled result"
	msgWrongRepository    = "wrong repository"
	sampleRevision7       = 7
	sampleV14             = "v1.4"
)
