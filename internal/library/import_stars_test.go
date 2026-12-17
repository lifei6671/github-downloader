package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type starPages struct {
	t            *testing.T
	total, calls int
	releases     map[string]bool
}

type changingStars struct{ calls int }

func (f *changingStars) Do(req *http.Request) (*http.Response, error) {
	f.calls++
	if f.calls == wantCount2 {
		return nil, errors.New(sampleInterrupted)
	}
	h := http.Header{}
	if f.calls == wantCount1 {
		h.Set(sampleLink, htmlDoHttpsApiGithub)
	}
	item := jsonDoStarredAt2026
	if f.calls == wantCount3 {
		item += comma + strings.NewReplacer(sampleId1, sampleId2, testOwnerApp, sampleOwnerSecond).Replace(item)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(sampleLeftBracket + item + sampleRightBracket))}, nil
}

func TestStarPartialResumeAndConcurrentAdd(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), sampleDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &github.Client{HTTP: &changingStars{}}
	l := New(db, c, nil)
	source, _ := c.StarSource(sampleTest, false)
	p, err := l.PreviewStars(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	rows, more, err := p.Next(ctx)
	if err != nil || !more || len(rows) != singleItem {
		t.Fatal(msgUnexpectedFirstPage, err)
	}
	if _, more, err = p.Next(ctx); err == nil || !more {
		t.Fatal(msgPartialMarkedComplete)
	}
	if _, err = db.AddRepository(ctx, sampleOwnerRenamed, sampleCount1, sampleCount0, sampleExisting); err != nil {
		t.Fatal(err)
	}
	r, err := l.ImportStars(ctx, p, []int64{sampleCount1}, sampleCount0)
	if err != nil || r.Skipped != wantCount1 {
		t.Fatal(msgLostConcurrentAdd, err)
	}
	rows, more, err = p.Next(ctx)
	if err != nil || more || len(rows) != singleItem || rows[firstIndex].ID != sampleID2 {
		t.Fatal(msgRetryDidNotDeduplicate, err)
	}
}

func (f *starPages) Do(r *http.Request) (*http.Response, error) {
	if f.releases != nil && strings.HasSuffix(r.URL.Path, pathReleasesLatest) {
		if f.releases[r.URL.Path] || !network.IsBackground(r.Context()) {
			f.t.Error(msgDuplicateReleaseOrMissingBackgroundBudget, r.URL.Path)
		}
		f.releases[r.URL.Path] = true
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(jsonDoId1Tag))}, nil
	}
	f.calls++
	if r.URL.Path != pathUsersTestStarred || r.URL.Query().Get(samplePage) != fmt.Sprint(f.calls) {
		f.t.Fatal(msgUnexpectedDetailOrDuplicateRequest)
	}
	rows := []string{}
	for i := (f.calls-unitStep)*sampleCount100 + unitStep; i <= min(f.total, f.calls*sampleCount100); i++ {
		rows = append(rows, fmt.Sprintf(jsonDoStarredAt2026Raw, i, i))
	}
	h := http.Header{}
	if f.calls*sampleCount100 < f.total {
		h.Set(sampleLink, fmt.Sprintf(htmlDoHttpsApiGithubRaw, f.calls+unitStep))
	}
	return &http.Response{StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(sampleLeftBracket + strings.Join(rows, comma) + sampleRightBracket))}, nil
}

func TestStarImportBatchesAndRestart(t *testing.T) {
	for _, n := range []int{sampleCount0, sampleCount1, sampleCount100, sampleCount101, sampleCount1000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), sampleDb)
			ctx := t.Context()
			db, e := store.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			pages := &starPages{t: t, total: n}
			client := &github.Client{HTTP: pages, Store: db}
			l := New(db, client, nil)
			source, _ := client.StarSource(sampleTest, false)
			p, e := l.PreviewStars(ctx, source)
			if e != nil {
				t.Fatal(e)
			}
			var ids []int64
			for more := true; more; {
				rows, next, err := p.Next(ctx)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range rows {
					if r.Stars == nil || *r.Stars != wantCount3 || r.Stars == p.byID[r.ID].Stars {
						t.Fatal(msgPreviewShouldExposeAnIndependentStarCount)
					}
					ids = append(ids, r.ID)
				}
				more = next
			}
			if len(ids) != n || pages.calls != max(sampleCount1, (n+sampleCount99)/sampleCount100) {
				t.Fatal(len(ids), pages.calls)
			}
			if _, e = l.ImportStars(ctx, p, []int64{sampleSize99999}, sampleCount0); !errors.Is(e, ErrSelection) {
				t.Fatal(msgFabricatedRow)
			}
			canceled, stop := context.WithCancel(ctx)
			stop()
			r, _ := l.ImportStars(canceled, p, ids, sampleCount0)
			if r.Canceled != n {
				t.Fatal(msgCancel, r)
			}
			cat, e := db.SaveCategory(ctx, store.Category{Name: sampleTest})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = db.DeleteCategory(ctx, cat.ID); e != nil {
				t.Fatal(e)
			}
			if _, e = l.ImportStars(ctx, p, ids, cat.ID); n > firstIndex && !errors.Is(e, store.ErrImportCategory) {
				t.Fatal(msgCategory, e)
			}
			start := time.Now()
			r, e = l.ImportStars(ctx, p, ids, sampleCount0)
			if e != nil || r.Added != n {
				t.Fatal(r, e)
			}
			t.Logf(msgRowsDRequestsDLocalWriteV, n, pages.calls, time.Since(start))
			r, e = l.ImportStars(ctx, p, ids, sampleCount0)
			if e != nil || r.Skipped != n || len(l.Changed) != min(n, sampleCount1) {
				t.Fatal(msgDuplicate, r, e)
			}
			if n == wantCount1000 {
				if pages.calls != wantCount10 {
					t.Fatal(msgImportItselfShouldOnlyRequestStarPages, pages.calls)
				}
				pages.releases = make(map[string]bool)
				for pass := sampleCount1; pass <= wantCount2; pass++ {
					if e = l.Check(ctx, schedule, false, sampleCount0, nil); e != nil || len(pages.releases) != pass*initialReleaseBatch || pages.calls != wantCount10 {
						t.Fatal(msgUnexpectedBackgroundBatch, e, len(pages.releases), pages.calls)
					}
				}
			}
			if e = db.Close(); e != nil {
				t.Fatal(e)
			}
			db, e = store.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			all, e := db.Library(ctx)
			if e != nil || len(all) != n {
				t.Fatal(msgRestart, e)
			}
			for _, entry := range all {
				if len(entry.History) != emptyCount {
					t.Fatal(msgFabricatedHistory)
				}
			}
		})
	}
}

func TestStarInitialReleaseFallback(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), sampleDb)
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			db.Close()
		}
	})
	now := time.Now()
	meta := github.Repository{ID: sampleID1, FullName: sampleOwnerTool, FetchedAt: now}
	_, err = db.ImportBatch(ctx, []store.StarEntry{{ID: sampleID1, Repo: meta.FullName, Metadata: meta, Fetched: now}}, sampleCount0, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	client := &testCatalog{err: io.ErrUnexpectedEOF, tag: testV2}
	l := New(db, client, nil)
	check := func(want int) {
		t.Helper()
		if err := l.Check(ctx, schedule, false, sampleCount0, nil); err != nil || client.full != want || client.repo+client.head != wantCount0 {
			t.Fatal(msgUnexpectedFirstReleaseChecks, client, err)
		}
	}
	check(sampleCount1)
	state, err := db.Refresh(ctx, sampleCount1, releaseKind)
	if err != nil || state.LastAttemptAt.IsZero() || state.FailureCount != wantCount1 {
		t.Fatal(msgMissingFailedAttempt, state, err)
	}
	// Simulate ordinary backoff having elapsed before the staggered date.
	state.NextDueAt, state.CooldownUntil = now, now
	if err := db.SaveRefresh(ctx, sampleCount1, releaseKind, state); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l = New(db, client, nil)
	check(sampleCount1)
	// Reaching the original date permits another anonymous check.
	if err := db.SaveRefresh(ctx, sampleCount1, initialReleaseKey, store.RefreshState{NextDueAt: now}); err != nil {
		t.Fatal(err)
	}
	client.err = nil
	check(sampleCount2)
	check(sampleCount2)
}

func TestStarInitialReleaseAccountBatch(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), sampleDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var entries []store.StarEntry
	for id := int64(sampleCount1); id <= initialReleaseBatch+sampleCount3; id++ {
		r := github.Repository{ID: id, FullName: fmt.Sprintf(formatOwnerToolD, id), FetchedAt: time.Now()}
		entries = append(entries, store.StarEntry{ID: id, Repo: r.FullName, Metadata: r, Fetched: r.FetchedAt})
	}
	if _, err := db.ImportBatch(ctx, entries, sampleCount0, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTracking(ctx, sampleCount1, false); err != nil {
		t.Fatal(err)
	}
	client := &testCatalog{authenticated: true, err: errors.Join(network.ErrBudget, &network.StatusError{Status: http.StatusTooManyRequests})}
	l := New(db, client, nil)
	policy := Schedule{IncludePrereleases: true, CheckHours: sampleCount12, MetadataDays: sampleCount7}
	check := func(want int) {
		t.Helper()
		if err := l.Check(ctx, policy, false, sampleCount0, nil); err != nil || client.full != want || client.head+client.repo != wantCount0 {
			t.Fatal(msgUnexpectedReleaseChecks, client, err)
		}
	}
	check(sampleCount0)
	policy.Auto = true
	check(sampleCount1)
	client.err = io.ErrUnexpectedEOF
	check(sampleCount1 + initialReleaseBatch)
	check(len(entries) - lastIndexOffset)
	states, err := db.RefreshStates(ctx)
	if err != nil || !states[secondIndex][releaseListKind].LastAttemptAt.IsZero() || states[thirdIndex][releaseListKind].LastError != keyCheckLimited {
		t.Fatal(msgLostPausedStateOrCooldown, err)
	}
}

func TestStarLocalReservePreservesAttempt(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), sampleDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := github.Repository{ID: sampleID1, FullName: sampleOwnerTool, FetchedAt: time.Now()}
	if _, err := db.ImportBatch(ctx, []store.StarEntry{{ID: sampleID1, Repo: r.FullName, Metadata: r, Fetched: r.FetchedAt}}, sampleCount0, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	client := &testCatalog{err: errors.Join(network.ErrBudget, network.ErrBackgroundBudget), tag: testV2}
	l := New(db, client, nil)
	if err := l.Check(ctx, schedule, false, sampleCount0, nil); err != nil {
		t.Fatal(err)
	}
	state, err := db.Refresh(ctx, sampleCount1, releaseKind)
	if err != nil || state != (store.RefreshState{}) || client.full != wantCount1 {
		t.Fatal(msgLocalReserveConsumedTheInitialCheck, state, err)
	}
	client.authenticated, client.err = true, nil
	if err := l.Check(ctx, schedule, false, sampleCount0, nil); err != nil || client.release.Tag != testV2 || client.full != wantCount2 {
		t.Fatal(msgSignInDidNotResumePendingRelease, client, err)
	}
}

const (
	formatOwnerToolD                             = "owner/tool%d"
	htmlDoHttpsApiGithub                         = `<https://api.github.com/users/test/starred?per_page=100&page=2&sort=created&direction=desc>; rel="next"`
	htmlDoHttpsApiGithubRaw                      = `<https://api.github.com/users/test/starred?page=%d&per_page=100&sort=created&direction=desc>; rel="next"`
	jsonDoId1Tag                                 = `{"id":1,"tag_name":"v1"}`
	jsonDoStarredAt2026                          = `{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":1,"full_name":"owner/app"}}`
	jsonDoStarredAt2026Raw                       = `{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":%d,"full_name":"owner/repo%d","stargazers_count":3}}`
	msgCancel                                    = "cancel"
	msgCategory                                  = "category"
	msgDuplicate                                 = "duplicate"
	msgDuplicateReleaseOrMissingBackgroundBudget = "duplicate release or missing background budget"
	msgFabricatedHistory                         = "fabricated history"
	msgFabricatedRow                             = "fabricated row"
	msgImportItselfShouldOnlyRequestStarPages    = "import itself should only request Star pages"
	msgLocalReserveConsumedTheInitialCheck       = "local reserve consumed the initial check"
	msgLostConcurrentAdd                         = "lost concurrent add"
	msgLostPausedStateOrCooldown                 = "lost paused state or cooldown"
	msgMissingFailedAttempt                      = "missing failed attempt"
	msgPartialMarkedComplete                     = "partial marked complete"
	msgPreviewShouldExposeAnIndependentStarCount = "preview should expose an independent star count"
	msgRestart                                   = "restart"
	msgRetryDidNotDeduplicate                    = "retry did not deduplicate"
	msgRowsDRequestsDLocalWriteV                 = "rows=%d requests=%d local write=%v"
	msgSignInDidNotResumePendingRelease          = "sign-in did not resume pending release check"
	msgUnexpectedBackgroundBatch                 = "unexpected background batch"
	msgUnexpectedDetailOrDuplicateRequest        = "unexpected detail or duplicate request"
	msgUnexpectedFirstPage                       = "unexpected first page"
	msgUnexpectedFirstReleaseChecks              = "unexpected first release checks"
	msgUnexpectedReleaseChecks                   = "unexpected release checks"
	pathReleasesLatest                           = "/releases/latest"
	pathUsersTestStarred                         = "/users/test/starred"
	sampleDb                                     = "db"
	sampleExisting                               = "existing"
	sampleId1                                    = "\"id\":1"
	sampleId2                                    = "\"id\":2"
	sampleInterrupted                            = "interrupted"
	sampleLeftBracket                            = "["
	sampleLink                                   = "Link"
	sampleOwnerRenamed                           = "owner/renamed"
	sampleOwnerSecond                            = "owner/second"
	sampleOwnerTool                              = "owner/tool"
	samplePage                                   = "page"
	sampleRightBracket                           = "]"
	sampleTest                                   = "test"
)
