package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	archivePagePadding   = " "
	archiveOversizeBytes = int(network.ReleaseListResponseLimit) + 1
)

type archiveFeed struct {
	pages                int
	head, limit, highest int
	oversize             int
	repeated             bool
	sizes                []int
}

func (f *archiveFeed) Do(req *http.Request) (*http.Response, error) {
	res := &http.Response{Request: req, Header: make(http.Header), StatusCode: http.StatusOK}
	body := jsonDoId42Full
	if strings.HasSuffix(req.URL.Path, pathReleases) {
		page, _ := strconv.Atoi(req.URL.Query().Get(previewTestPage))
		size, _ := strconv.Atoi(req.URL.Query().Get(previewTestPageSize))
		f.sizes = append(f.sizes, size)
		if f.limit == wantCount0 {
			res.StatusCode = http.StatusTooManyRequests
			res.Header.Set(previewTestRetry, text15)
		} else {
			f.limit--
			f.highest = max(page, f.highest)
			id := f.pages + f.head + unitStep - page
			if f.repeated {
				id = sampleID11
			}
			body = fmt.Sprintf(jsonDoIdDTag, id, id, id%sampleCount15+unitStep, id == sampleID4)
			if id < sampleID1 {
				body = previewTestEmpty
			}
			if size > f.oversize {
				body = strings.Repeat(archivePagePadding, archiveOversizeBytes)
			}
			if id > sampleID1 {
				res.Header.Set(previewTestLink, fmt.Sprintf(previewTestNext, page+unitStep, size))
			}
		}
	}
	res.Body = io.NopCloser(strings.NewReader(body))
	return res, nil
}

func (f *archiveFeed) source(t *testing.T) *github.SubscriptionSource {
	t.Helper()
	c := github.Client{HTTP: f}
	src, err := c.SubscriptionSource(t.Context(), previewTestOwner, previewTestRepo, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestSubscriptionPages(t *testing.T) {
	for _, count := range []int{sampleCount7, sampleCount101} {
		f := &archiveFeed{pages: count, oversize: sampleCount20}
		var p releasePages
		var saved []byte
		for tick := sampleCount0; tick < wantCount400; tick++ {
			f.limit = sampleCount1
			if count == wantCount7 && tick < wantCount4 {
				f.head++
			}
			if count == wantCount7 && tick == wantCount5 {
				f.head -= sampleCount2
			}
			more, err := p.advance(t.Context(), f.source(t), func([]github.Release) error {
				var err error
				saved, err = json.Marshal(p)
				return err
			})
			if err != nil {
				var status *network.StatusError
				if !errors.As(err, &status) || status.Status != http.StatusTooManyRequests {
					t.Fatal(err)
				}
			}
			p = releasePages{}
			if err = json.Unmarshal(saved, &p); err != nil {
				t.Fatal(err)
			}
			if !more {
				break
			}
		}
		if !p.Complete || f.highest < count || len(p.Rows) != count+f.head-indexStep {
			t.Fatal(p.Complete, f.highest, len(p.Rows))
		}
		seen := map[int64]bool{}
		for _, r := range p.Rows {
			if seen[r.ID] || r.ID == sampleID4 || r.ID > int64(count+f.head) {
				t.Fatal(r)
			}
			seen[r.ID] = true
		}
		t.Log(msgPages, count, sampleMax, f.highest, sampleConfirmed, len(seen))
	}
}

func TestSubscriptionDuplicatePageRecovery(t *testing.T) {
	// Page one stays identical after the duplicate second page clears.
	f := &archiveFeed{pages: sampleID11, limit: sampleCount100, oversize: sampleCount20, repeated: true}
	var p releasePages
	var saved []byte
	save := func([]github.Release) error {
		var err error
		saved, err = json.Marshal(p)
		return err
	}
	if _, err := p.advance(t.Context(), f.source(t), save); !errors.Is(err, github.ErrSubscriptionPage) || p.Complete {
		t.Fatal(err, p)
	}
	f.repeated = false
	for range sampleCount20 {
		p = releasePages{}
		if err := json.Unmarshal(saved, &p); err != nil {
			t.Fatal(err)
		}
		more, err := p.advance(t.Context(), f.source(t), save)
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
	}
	if !p.Complete || len(p.Rows) != sampleCount10 || p.Rows[secondIndex].ID != sampleCount10 {
		t.Fatal(p)
	}
}

func TestSubscriptionDriftKeepsDeepPages(t *testing.T) {
	for _, shrink := range []bool{false, true} {
		t.Run(strconv.FormatBool(shrink), func(t *testing.T) {
			checkArchiveDrift(t, shrink)
		})
	}
}

func checkArchiveDrift(t *testing.T, shrink bool) {
	t.Helper()
	f := &archiveFeed{pages: sampleCount10, oversize: sampleCount20}
	var p releasePages
	var saved []byte
	step := func() {
		t.Helper()
		f.limit = singleItem
		_, err := p.advance(t.Context(), f.source(t), func([]github.Release) error {
			var e error
			saved, e = json.Marshal(p)
			return e
		})
		var status *network.StatusError
		if err != nil && (!errors.As(err, &status) || status.Status != http.StatusTooManyRequests) {
			t.Fatal(err)
		}
		p = releasePages{}
		if err := json.Unmarshal(saved, &p); err != nil {
			t.Fatal(err)
		}
	}
	for range f.pages {
		step()
	}
	deep, discovered := p.Verify, len(p.Rows)
	if deep != f.pages {
		t.Fatal(p)
	}
	for range sampleCount3 {
		f.head++
		step()
		if p.Complete || len(p.Rows) < discovered || p.Next <= deep {
			t.Fatal(p)
		}
	}
	if p.Verify >= deep || len(p.Rows) == discovered {
		t.Fatal(p)
	}
	if shrink {
		// Withdraw more releases than were added while the repair is live.
		f.head = -singleItem
	}
	for range sampleCount100 {
		if p.Complete {
			break
		}
		step()
	}
	if !p.Complete || len(p.Rows) != f.pages+f.head-singleItem {
		t.Fatal(p)
	}
	want := int64(f.pages + f.head)
	for _, r := range p.Rows {
		if want == sampleID4 { // draft
			want--
		}
		if r.ID != want {
			t.Fatal(r.ID, want)
		}
		want--
	}
}

const driftInitialReleases = 3*releaseListPageSize + 1

func TestSubscriptionDriftAfterTailVerification(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	count, tailReads := driftInitialReleases, emptyCount
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != previewTestList {
			return f.Do(req)
		}
		page, err := strconv.Atoi(req.URL.Query().Get(previewTestPage))
		if err != nil {
			t.Fatal(err)
		}
		first := count - (page-releaseFirstPage)*releaseListPageSize
		rows := make([]github.Release, emptyCount, releaseListPageSize)
		for id := first; id > unsetID && len(rows) < releaseListPageSize; id-- {
			rows = append(rows, github.Release{ID: int64(id), Tag: fmt.Sprintf(previewTestTag, id), PublishedAt: f.now.Add(time.Duration(id) * time.Minute)})
		}
		header := make(http.Header)
		if first > releaseListPageSize {
			header.Set(previewTestLink, fmt.Sprintf(previewTestNext, page+pageStep, releaseListPageSize))
		} else {
			tailReads++
			if tailReads == sampleCount2 {
				// Publish only after the reverse scan saw the old final page.
				count++
			}
		}
		data, err := json.Marshal(rows)
		return &http.Response{Request: req, Header: header, StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}, err
	})
	src, err := f.a.GitHub.SubscriptionSource(f.ctx, previewTestOwner, previewTestRepo, f.s.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	var p releasePages
	for range sampleCount20 {
		var saved []byte
		more, err := p.advance(f.ctx, src, func([]github.Release) error {
			var e error
			saved, e = json.Marshal(p)
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
		p = releasePages{}
		if err = json.Unmarshal(saved, &p); err != nil {
			t.Fatal(err)
		}
	}
	if !p.Complete || count != driftInitialReleases+singleItem || len(p.Rows) != count {
		t.Fatal(p.Complete, count, len(p.Rows), p.Anchors)
	}
	for i, r := range p.Rows {
		if r.ID != int64(count-i) {
			t.Fatal(i, r.ID)
		}
	}
}

func TestSubscriptionPageLimits(t *testing.T) {
	for _, cap := range []int{sampleCount1, sampleCount0} {
		f := &archiveFeed{pages: firstPage, limit: sampleCount20, oversize: cap}
		var p releasePages
		var err error
		for range sampleCount4 {
			_, err = p.advance(t.Context(), f.source(t), func([]github.Release) error { return nil })
		}
		if fmt.Sprint(f.sizes) != jsonSubscriptionPageLimits20105 || cap == wantCount0 && !errors.Is(err, network.ErrSubscriptionPageSize) || cap == wantCount1 && !p.Complete {
			t.Fatal(p, err, f.sizes)
		}
	}
	f := &archiveFeed{pages: sampleCount5, limit: sampleCount10, oversize: sampleCount20, repeated: true}
	var p releasePages
	if _, err := p.advance(t.Context(), f.source(t), func([]github.Release) error { return nil }); !errors.Is(err, github.ErrSubscriptionPage) {
		t.Fatal(err)
	}
}

func TestSubscriptionArchiveLimits(t *testing.T) {
	plans := []subscriptionPlan{{Items: make([]plannedAsset, sampleCount15), Bytes: sampleBytes5 << gibShift}, {Items: make([]plannedAsset, sampleCount15), Bytes: sampleBytes5 << gibShift}}
	if exceedsRecovery(plans) {
		t.Fatal(msgBoundary)
	}
	plans[firstIndex].Bytes++
	if !exceedsRecovery(plans) {
		t.Fatal(msgBytes)
	}
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = sampleRevision4
	for i := firstIndex; i < wantCount5; i++ {
		f.entries = append(f.entries, fmt.Sprintf(fileFileDArmDmg, i))
	}
	r := f.check(t, true, f.now)
	if len(r.Tasks) != emptyCount || len(r.Pending) != wantCount32 || r.Reason != sampleSubBatchLimit {
		t.Fatal(r.Reason, len(r.Pending), len(r.Tasks))
	}
	job, err := f.a.Store.ScanJob(f.ctx, recurringID(sampleID42))
	if err != nil || job.RecoveryID == emptyString {
		t.Fatal(err)
	}
	if err = f.a.ApproveSubscription(f.ctx, f.s, r, []int{sampleCount0, sampleCount1, sampleCount2}); err != nil {
		t.Fatal(err)
	}
	if err = f.a.Close(); err != nil {
		t.Fatal(err)
	}
	f.a, err = Open(f.ctx, f.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	f.a.GitHub.HTTP = f
	f.entries = append(f.entries, fileLaterArmDmg)
	r = f.check(t, true, f.now)
	if len(r.Tasks) != wantCount3 || len(r.Pending) != wantCount33 {
		t.Fatal(r.Reason, len(r.Pending), len(r.Tasks))
	}
	next, err := f.a.Store.ScanJob(f.ctx, job.ID)
	if err != nil || next.RecoveryID != job.RecoveryID {
		t.Fatal(err, next.RecoveryID)
	}
}

func TestSubscriptionArchiveExplicitCurrentAfterSwitch(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	f.s.Mode = ModeAll
	switched := f.now.Add(testHours4 * time.Hour)
	var err error
	f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, switched)
	if err != nil {
		t.Fatal(err)
	}
	if r := f.check(t, true, switched); len(r.Tasks) != emptyCount {
		t.Fatal(r)
	}
	f.s.Start = StartCurrent
	f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, switched.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	r := f.check(t, true, switched.Add(time.Hour))
	if len(r.Tasks) != singleItem || f.a.Downloads.Tasks()[firstIndex].Resource.ReleaseID != sampleID3 {
		t.Fatal(r, f.a.Downloads.Tasks())
	}
}

func TestSubscriptionArchiveSwitch(t *testing.T) {
	for _, fill := range []bool{false, true} {
		f := subscriptionSetup(t, ModeLatest, StartFuture)
		f.s.Mode = ModeAll
		f.s.Backfill = fill
		var err error
		f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, f.now.Add(testMinutes90*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		want := sampleCount3
		if fill {
			want = sampleCount9
		}
		if r := f.check(t, true, f.now.Add(testHours3*time.Hour)); len(r.Tasks) != want {
			t.Fatal(fill, r)
		}
	}
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.s.InitialReleaseID = sampleID2
	f.s.Start = StartHistory
	var err error
	f.s, err = f.a.SaveSubscription(context.Background(), f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := f.check(t, true, f.now)
	if len(r.Tasks) != wantCount6 {
		t.Fatal(r)
	}
	for i, item := range r.Tasks {
		for _, task := range f.a.Downloads.Tasks() {
			if task.ID == item && task.Resource.ReleaseID != int64(sampleCount2+i/sampleCount3) {
				t.Fatal(i, task)
			}
		}
	}
}

const (
	fileFileDArmDmg                 = "file-%d-arm.dmg"
	fileLaterArmDmg                 = "later-arm.dmg"
	jsonDoId42Full                  = `{"id":42,"full_name":"example/client","private":false}`
	jsonDoIdDTag                    = `[{"id":%d,"tag_name":"v%d","published_at":"2026-12-%02dT12:00:00Z","draft":%t}]`
	jsonSubscriptionPageLimits20105 = "[20 10 5 1]"
	msgBoundary                     = "boundary"
	msgBytes                        = "bytes"
	msgPages                        = "pages"
	pathReleases                    = "/releases"
	sampleConfirmed                 = "confirmed"
	sampleMax                       = "max"
	sampleRevision4                 = 4
	sampleSubBatchLimit             = "sub_batch_limit"
	text15                          = "15"
)
