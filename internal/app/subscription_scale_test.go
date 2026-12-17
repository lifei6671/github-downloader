package app

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

func TestSubscriptionWeeklyReview(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	start := f.now.Add(testHours4 * time.Hour)
	if r := f.check(t, false, start); len(r.Tasks) != wantCount9 {
		t.Fatal(r)
	}
	f.entries = append(f.entries, fileNewArmDmg)
	if r := f.check(t, false, start.Add(testHours24*time.Hour)); len(r.Tasks) != emptyCount || r.Reason != SubscriptionUnchanged {
		t.Fatal(r)
	}
	if r := f.check(t, false, start.Add(sampleCount7*testHours24*time.Hour)); len(r.Tasks) != wantCount3 {
		t.Fatal(r)
	}
}

func TestSubscriptionResumePage(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	feed := &archiveFeed{pages: sampleCount10, oversize: sampleCount20, limit: sampleCount100}
	f.a.GitHub.HTTP = feed
	r := f.check(t, true, f.now)
	if r.Scanned != wantCount2 {
		t.Fatal(r)
	}
	var err error
	f.s.Enabled = false
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r = f.check(t, true, f.now); r.EntryID != unsetID {
		t.Fatal(r)
	}
	if err = f.a.Close(); err != nil {
		t.Fatal(err)
	}
	f.a, err = Open(f.ctx, f.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	f.a.GitHub.HTTP = feed
	f.s.Enabled = true
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r = f.check(t, true, f.now); r.Scanned != wantCount4 || feed.highest != wantCount4 {
		t.Fatal(r, feed.highest)
	}
}

func subscriptionSchedulerFixture(t *testing.T, n int) *subscriptionFixture {
	t.Helper()
	f := subscriptionSetup(t, ModeAll, StartFuture)
	for i := sampleCount1; i < n; i++ {
		id, err := f.a.Store.AddRepository(f.ctx, fmt.Sprintf(formatExampleRepoD, i), int64(sampleID42+i), sampleCount0, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := f.a.Subscription(f.ctx, id, int64(sampleID42+i))
		if err != nil {
			t.Fatal(err)
		}
		s.Enabled = true
		s.Directory = f.dir
		if _, err = f.a.saveSubscription(f.ctx, s, f.s.Rules(), nil, f.now); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func schedulerRepositoryResponse(req *http.Request) (*http.Response, error) {
	parts := strings.Split(req.URL.Path, slash)
	i, _ := strconv.Atoi(strings.TrimPrefix(parts[fourthIndex], sampleRepo))
	status := http.StatusOK
	if len(parts) > wantCount4 {
		status = http.StatusNotFound
	}
	body := fmt.Sprintf(jsonSubscriptionSchedulerScaleFullNameExample, i, sampleID42+i)
	return &http.Response{Request: req, Header: make(http.Header), StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestSubscriptionManualCheckAll(t *testing.T) {
	f := subscriptionSchedulerFixture(t, sampleCount5)
	p := f.a.Preferences()
	p.Library.Auto = false
	if err := f.a.Save(f.ctx, p); err != nil {
		t.Fatal(err)
	}
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if strings.HasPrefix(req.URL.Path, pathReposExampleClient) {
			return f.Do(req)
		}
		return schedulerRepositoryResponse(req)
	})
	seen := map[int64]bool{}
	runner := SubscriptionRunner{Notify: func(r SubscriptionResult) {
		if seen[r.EntryID] || r.Reason != SubscriptionNoRelease && r.Reason != SubscriptionQueued {
			t.Fatal(r)
		}
		seen[r.EntryID] = true
	}}
	if err := f.a.CheckSubscriptions(f.ctx, unsetID, true, runner, f.now); err != nil || len(seen) != sampleCount5 {
		t.Fatal(err, seen)
	}
}

func TestSubscriptionSchedulerScale(t *testing.T) {
	for _, n := range []int{sampleCount100, sampleCount300} {
		f := subscriptionSchedulerFixture(t, n)
		feed := &archiveFeed{pages: sampleCount150, limit: sampleCount1000, oversize: sampleCount20}
		calls, foreground, active, peak := sampleCount0, sampleCount0, sampleCount0, sampleCount0
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			active++
			defer func() { active-- }()
			peak = max(peak, active)
			if !network.IsBackground(req.Context()) {
				foreground++
			} else {
				calls++
			}
			if strings.HasPrefix(req.URL.Path, pathReposExampleClient) {
				return feed.Do(req)
			}
			return schedulerRepositoryResponse(req)
		})
		seen := map[int64]int{}
		for turn := sampleCount0; turn < n/sampleCount4+sampleCount2; turn++ {
			err := f.a.CheckSubscriptions(f.ctx, sampleCount0, false, SubscriptionRunner{Notify: func(r SubscriptionResult) {
				if r.Reason != sampleSubScanning && r.Reason != sampleSubNoRelease {
					t.Fatal(r)
				}
				seen[r.EntryID]++
			}}, f.now.Add(time.Duration(turn)*time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			if turn == wantCount0 {
				req, _ := http.NewRequestWithContext(f.ctx, sampleGET, urlApiGithubComReposExampleRepo1, nil)
				resp, err := f.a.GitHub.HTTP.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if calls != wantCount9 || foreground != wantCount1 {
					t.Fatal(calls, foreground)
				}
			}
		}
		if len(seen) != n || feed.highest < wantCount4 || peak != wantCount1 || foreground != wantCount1 {
			t.Fatal(len(seen), feed.highest, peak, foreground)
		}
		for id, count := range seen {
			if id != f.s.EntryID && count != wantCount1 {
				t.Fatal(id, count)
			}
		}
		t.Logf(msgReposDVisitedDLongThroughPage, n, len(seen), feed.highest, calls-sampleCount9, peak)
	}
}

const (
	fileNewArmDmg                                 = "new-arm.dmg"
	formatExampleRepoD                            = "example/repo%d"
	jsonSubscriptionSchedulerScaleFullNameExample = `{"full_name":"example/repo%d","id":%d,"private":false}`
	msgReposDVisitedDLongThroughPage              = "repos=%d visited=%d long through page %d; 9 background, 1 foreground, %d background; peak=%d"
	sampleGET                                     = "GET"
	sampleRepo                                    = "repo"
	sampleSubScanning                             = "sub_scanning"
	urlApiGithubComReposExampleRepo1              = "https://api.github.com/repos/example/repo1"
)
