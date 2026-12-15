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
	if f.calls == 2 {
		return nil, errors.New("interrupted")
	}
	h := http.Header{}
	if f.calls == 1 {
		h.Set("Link", `<https://api.github.com/users/test/starred?per_page=100&page=2&sort=created&direction=desc>; rel="next"`)
	}
	item := `{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":1,"full_name":"owner/app"}}`
	if f.calls == 3 {
		item += "," + strings.NewReplacer("\"id\":1", "\"id\":2", "owner/app", "owner/second").Replace(item)
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader("[" + item + "]"))}, nil
}

func TestStarPartialResumeAndConcurrentAdd(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &github.Client{HTTP: &changingStars{}}
	l := New(db, c, nil)
	source, _ := c.StarSource("test", false)
	p, err := l.PreviewStars(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	rows, more, err := p.Next(ctx)
	if err != nil || !more || len(rows) != 1 {
		t.Fatal("unexpected first page", err)
	}
	if _, more, err = p.Next(ctx); err == nil || !more {
		t.Fatal("partial marked complete")
	}
	if _, err = db.AddRepository(ctx, "owner/renamed", 1, 0, "existing"); err != nil {
		t.Fatal(err)
	}
	r, err := l.ImportStars(ctx, p, []int64{1}, 0)
	if err != nil || r.Skipped != 1 {
		t.Fatal("lost concurrent add", err)
	}
	rows, more, err = p.Next(ctx)
	if err != nil || more || len(rows) != 1 || rows[0].ID != 2 {
		t.Fatal("retry did not deduplicate", err)
	}
}

func (f *starPages) Do(r *http.Request) (*http.Response, error) {
	if f.releases != nil && strings.HasSuffix(r.URL.Path, "/releases/latest") {
		if f.releases[r.URL.Path] || !network.IsBackground(r.Context()) {
			f.t.Error("duplicate release or missing background budget", r.URL.Path)
		}
		f.releases[r.URL.Path] = true
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":1,"tag_name":"v1"}`))}, nil
	}
	f.calls++
	if r.URL.Path != "/users/test/starred" || r.URL.Query().Get("page") != fmt.Sprint(f.calls) {
		f.t.Fatal("unexpected detail or duplicate request")
	}
	rows := []string{}
	for i := (f.calls-1)*100 + 1; i <= min(f.total, f.calls*100); i++ {
		rows = append(rows, fmt.Sprintf(`{"starred_at":"2026-12-10T00:00:00Z","repo":{"private":false,"id":%d,"full_name":"owner/repo%d","stargazers_count":3}}`, i, i))
	}
	h := http.Header{}
	if f.calls*100 < f.total {
		h.Set("Link", fmt.Sprintf(`<https://api.github.com/users/test/starred?page=%d&per_page=100&sort=created&direction=desc>; rel="next"`, f.calls+1))
	}
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader("[" + strings.Join(rows, ",") + "]"))}, nil
}

func TestStarImportBatchesAndRestart(t *testing.T) {
	for _, n := range []int{0, 1, 100, 101, 1000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			ctx := t.Context()
			db, e := store.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			pages := &starPages{t: t, total: n}
			client := &github.Client{HTTP: pages, Store: db}
			l := New(db, client, nil)
			source, _ := client.StarSource("test", false)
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
					if r.Stars == nil || *r.Stars != 3 || r.Stars == p.byID[r.ID].Stars {
						t.Fatal("preview should expose an independent star count")
					}
					ids = append(ids, r.ID)
				}
				more = next
			}
			if len(ids) != n || pages.calls != max(1, (n+99)/100) {
				t.Fatal(len(ids), pages.calls)
			}
			if _, e = l.ImportStars(ctx, p, []int64{99999}, 0); !errors.Is(e, ErrSelection) {
				t.Fatal("fabricated row")
			}
			canceled, stop := context.WithCancel(ctx)
			stop()
			r, _ := l.ImportStars(canceled, p, ids, 0)
			if r.Canceled != n {
				t.Fatal("cancel", r)
			}
			cat, e := db.SaveCategory(ctx, store.Category{Name: "test"})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = db.DeleteCategory(ctx, cat.ID); e != nil {
				t.Fatal(e)
			}
			if _, e = l.ImportStars(ctx, p, ids, cat.ID); n > 0 && !errors.Is(e, store.ErrImportCategory) {
				t.Fatal("category", e)
			}
			start := time.Now()
			r, e = l.ImportStars(ctx, p, ids, 0)
			if e != nil || r.Added != n {
				t.Fatal(r, e)
			}
			t.Logf("rows=%d requests=%d local write=%v", n, pages.calls, time.Since(start))
			r, e = l.ImportStars(ctx, p, ids, 0)
			if e != nil || r.Skipped != n || len(l.Changed) != min(n, 1) {
				t.Fatal("duplicate", r, e)
			}
			if n == 1000 {
				if pages.calls != 10 {
					t.Fatal("import itself should only request Star pages", pages.calls)
				}
				pages.releases = make(map[string]bool)
				for pass := 1; pass <= 2; pass++ {
					if e = l.Check(ctx, schedule, false, 0, nil); e != nil || len(pages.releases) != pass*initialReleaseBatch || pages.calls != 10 {
						t.Fatal("unexpected background batch", e, len(pages.releases), pages.calls)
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
				t.Fatal("restart", e)
			}
			for _, entry := range all {
				if len(entry.History) != 0 {
					t.Fatal("fabricated history")
				}
			}
		})
	}
}

func TestStarInitialReleaseFallback(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "db")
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
	meta := github.Repository{ID: 1, FullName: "owner/tool", FetchedAt: now}
	_, err = db.ImportBatch(ctx, []store.StarEntry{{ID: 1, Repo: meta.FullName, Metadata: meta, Fetched: now}}, 0, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	client := &testCatalog{err: io.ErrUnexpectedEOF, tag: "v2"}
	l := New(db, client, nil)
	check := func(want int) {
		t.Helper()
		if err := l.Check(ctx, schedule, false, 0, nil); err != nil || client.full != want || client.repo+client.head != 0 {
			t.Fatal("unexpected first release checks", client, err)
		}
	}
	check(1)
	state, err := db.Refresh(ctx, 1, releaseKind)
	if err != nil || state.LastAttemptAt.IsZero() || state.FailureCount != 1 {
		t.Fatal("missing failed attempt", state, err)
	}
	// Simulate ordinary backoff having elapsed before the staggered date.
	state.NextDueAt, state.CooldownUntil = now, now
	if err := db.SaveRefresh(ctx, 1, releaseKind, state); err != nil {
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
	check(1)
	// Reaching the original date permits another anonymous check.
	if err := db.SaveRefresh(ctx, 1, "initial_release", store.RefreshState{NextDueAt: now}); err != nil {
		t.Fatal(err)
	}
	client.err = nil
	check(2)
	check(2)
}

func TestStarInitialReleaseAccountBatch(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var entries []store.StarEntry
	for id := int64(1); id <= initialReleaseBatch+3; id++ {
		r := github.Repository{ID: id, FullName: fmt.Sprintf("owner/tool%d", id), FetchedAt: time.Now()}
		entries = append(entries, store.StarEntry{ID: id, Repo: r.FullName, Metadata: r, Fetched: r.FetchedAt})
	}
	if _, err := db.ImportBatch(ctx, entries, 0, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTracking(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
	client := &testCatalog{authenticated: true, err: errors.Join(network.ErrBudget, &network.StatusError{Status: http.StatusTooManyRequests})}
	l := New(db, client, nil)
	policy := Schedule{IncludePrereleases: true, CheckHours: 12, MetadataDays: 7}
	check := func(want int) {
		t.Helper()
		if err := l.Check(ctx, policy, false, 0, nil); err != nil || client.full != want || client.head+client.repo != 0 {
			t.Fatal("unexpected release checks", client, err)
		}
	}
	check(0)
	policy.Auto = true
	check(1)
	client.err = io.ErrUnexpectedEOF
	check(1 + initialReleaseBatch)
	check(len(entries) - 1)
	states, err := db.RefreshStates(ctx)
	if err != nil || !states[1][releaseListKind].LastAttemptAt.IsZero() || states[2][releaseListKind].LastError != keyCheckLimited {
		t.Fatal("lost paused state or cooldown", err)
	}
}

func TestStarLocalReservePreservesAttempt(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r := github.Repository{ID: 1, FullName: "owner/tool", FetchedAt: time.Now()}
	if _, err := db.ImportBatch(ctx, []store.StarEntry{{ID: 1, Repo: r.FullName, Metadata: r, Fetched: r.FetchedAt}}, 0, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	client := &testCatalog{err: errors.Join(network.ErrBudget, network.ErrBackgroundBudget), tag: "v2"}
	l := New(db, client, nil)
	if err := l.Check(ctx, schedule, false, 0, nil); err != nil {
		t.Fatal(err)
	}
	state, err := db.Refresh(ctx, 1, releaseKind)
	if err != nil || state != (store.RefreshState{}) || client.full != 1 {
		t.Fatal("local reserve consumed the initial check", state, err)
	}
	client.authenticated, client.err = true, nil
	if err := l.Check(ctx, schedule, false, 0, nil); err != nil || client.release.Tag != "v2" || client.full != 2 {
		t.Fatal("sign-in did not resume pending release check", client, err)
	}
}
