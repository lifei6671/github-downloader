package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	sampleIconIndex        = "/contents/icons-index.json"
	marketListRequests     = marketIdentityAttempts + singleItem
	marketRequests         = marketListRequests + singleItem
	marketTimeoutAttempts  = 2
	marketIdentityAttempts = 2
)

const (
	testMarketSVG    = `<svg width="64" height="64"><rect width="64" height="64"/></svg>`
	wrongMarketOwner = "another-owner"
)

const marketParent = `{"id":1500376503,"owner":{"id":3665700},"full_name":"lifei6671/github-downloader-registry","private":false}`

func marketReader(t testing.TB) *catalogHTTP {
	t.Helper()
	raw, err := os.ReadFile(sampleSourcePath)
	mustCatalog(t, err)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(raw, &c))
	c.Source.ID = store.MarketCatalog
	raw, err = json.Marshal(c)
	mustCatalog(t, err)
	return &catalogHTTP{data: raw, parent: marketParent, sha: sourceHashChar}
}

type marketStartupReader struct {
	*catalogHTTP
}

func (r marketStartupReader) Do(req *http.Request) (*http.Response, error) {
	if !network.IsBackground(req.Context()) {
		return nil, github.ErrCatalog
	}
	return r.catalogHTTP.Do(req)
}

func TestMarketMaintenanceFirstLaunch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	p := a.Preferences()
	p.Library.Auto = false
	mustCatalog(t, a.Save(ctx, p))
	r := marketReader(t)
	a.catalog.reader = marketStartupReader{r}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		a.RunMaintenance(ctx, func(err error) { t.Error(err) }, SubscriptionRunner{})
	}()
	until := time.Now().Add(joinWait)
	for a.CatalogChanges() == emptyCount && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-stopped
	if a.CatalogChanges() != singleItem || r.calls.Load() != marketListRequests {
		t.Fatal(a.CatalogChanges(), r.calls.Load())
	}
	mustCatalog(t, a.refreshMarket(t.Context()))
	view, err := a.MarketView(t.Context(), MarketCached)
	mustCatalog(t, err)
	if !view.Binding.IsMarket() || len(view.Items) != singleItem || r.calls.Load() != marketRequests {
		t.Fatal(view.Binding, len(view.Items), r.calls.Load())
	}
}

func TestMarketStartupSharesMaintenanceBackoff(t *testing.T) {
	for _, manual := range []bool{false, true} {
		ctx := t.Context()
		a, err := Open(ctx, t.TempDir(), true)
		mustCatalog(t, err)
		defer a.Close()
		now := time.Now().UTC()
		a.catalog.now = func() time.Time { return now }
		calls := emptyCount
		a.catalog.reader = fakeAPI(func(*http.Request) (*http.Response, error) {
			calls++
			return nil, context.DeadlineExceeded
		})
		if err := a.refreshMarket(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		view, err := a.MarketView(ctx, MarketStart)
		if err != nil || view.Binding.ID != unsetID || calls != marketTimeoutAttempts || a.CatalogChanges() != emptyCount {
			t.Fatal(err, view.Binding.ID, calls, a.CatalogChanges())
		}
		r := marketReader(t)
		a.catalog.reader = r
		mode := MarketRefresh
		if !manual {
			now = now.Add(marketFirstRetry)
			mustCatalog(t, a.refreshMarket(ctx))
			mode = MarketStart
		}
		view, err = a.MarketView(ctx, mode)
		if err != nil || !view.Binding.IsMarket() || r.calls.Load() != marketRequests || a.CatalogChanges() != singleItem {
			t.Fatal(manual, err, view.Binding.ID, r.calls.Load(), a.CatalogChanges())
		}
	}
}

func TestMarketResumeSharesFirstSync(t *testing.T) {
	ctx := t.Context()
	for _, failure := range []bool{true, false} {
		a, err := Open(ctx, t.TempDir(), true)
		mustCatalog(t, err)
		defer a.Close()
		now := time.Now().UTC()
		a.catalog.now = func() time.Time { return now }
		p := a.Preferences()
		p.Recommendations = false
		mustCatalog(t, a.Save(ctx, p))
		p.Recommendations = true
		mustCatalog(t, a.Save(ctx, p))
		if failure {
			calls := emptyCount
			a.catalog.reader = fakeAPI(func(*http.Request) (*http.Response, error) {
				calls++
				return nil, context.DeadlineExceeded
			})
			if err := a.refreshMarket(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			view, err := a.MarketView(ctx, MarketResume)
			if err != nil || view.Binding.ID != unsetID || calls != marketTimeoutAttempts || !a.catalog.marketRetry.Equal(now.Add(marketFirstRetry)) {
				t.Error(err, calls, a.catalog.marketRetry)
			}
			continue
		}
		r := marketReader(t)
		a.catalog.reader = r
		mustCatalog(t, a.refreshMarket(ctx))
		view, err := a.MarketView(ctx, MarketResume)
		if err != nil || !view.Binding.IsMarket() || r.calls.Load() != marketRequests || a.CatalogChanges() != singleItem {
			t.Error(err, r.calls.Load(), a.CatalogChanges())
		}
		mustCatalog(t, a.ChangeCatalog(ctx, view.Binding, false))
		r.sha = nextHashChar
		resumed, err := a.MarketView(ctx, MarketResume)
		if err != nil || !resumed.Binding.Enabled || resumed.Binding.Commit == view.Binding.Commit {
			t.Fatal(resumed.Binding, err)
		}
	}
}

func TestMarketResumeHonorsIdentityBackoff(t *testing.T) {
	for _, manual := range []bool{false, true} {
		ctx := t.Context()
		a, err := Open(ctx, t.TempDir(), true)
		mustCatalog(t, err)
		defer a.Close()
		r := marketReader(t)
		a.catalog.reader = r
		view, err := a.MarketView(ctx, MarketStart)
		mustCatalog(t, err)
		p := a.Preferences()
		p.Recommendations = false
		mustCatalog(t, a.Save(ctx, p))
		now := view.Binding.Due.Add(time.Minute)
		a.catalog.now = func() time.Time { return now }
		r.parent = sampleParent
		p.Recommendations = true
		mustCatalog(t, a.Save(ctx, p))
		if err := a.refreshMarket(ctx); !errors.Is(err, github.ErrCatalogIdentity) {
			t.Fatal(err)
		}
		calls, changes := r.calls.Load(), a.CatalogChanges()
		r.parent = marketParent
		for _, at := range []time.Time{now, now.Add(catalogDelay - time.Second)} {
			now = at
			cached, err := a.MarketView(ctx, MarketResume)
			if err != nil || cached.Binding.Enabled || cached.Binding.Reason != github.ErrCatalogIdentity.Error() ||
				cached.Binding.Hash != view.Binding.Hash || r.calls.Load() != calls || a.CatalogChanges() != changes {
				t.Fatal(manual, err, cached.Binding.Enabled, r.calls.Load(), calls, a.CatalogChanges(), changes)
			}
		}
		mode := MarketResume
		if manual {
			mode = MarketRefresh
		} else {
			now = now.Add(time.Second)
		}
		restored, err := a.MarketView(ctx, mode)
		if err != nil || !restored.Binding.Enabled || restored.Binding.Reason != emptyString || r.calls.Load() == calls {
			t.Fatal(manual, err, restored.Binding, r.calls.Load())
		}
	}
}

func TestMarketJoinedFailureHasOneReporter(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	defer cancel()
	entered, release := make(chan struct{}, joined), make(chan struct{})
	a.catalog.reader = fakeAPI(func(req *http.Request) (*http.Response, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return nil, context.DeadlineExceeded
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})
	maintenance, view := make(chan error, singleItem), make(chan error, singleItem)
	go func() { maintenance <- a.refreshMarket(ctx) }()
	select {
	case <-entered:
	case <-time.After(joinWait):
		t.Fatal(context.DeadlineExceeded)
	}
	go func() {
		_, err := a.MarketView(ctx, MarketStart)
		view <- err
	}()
	until := time.Now().Add(joinWait)
	for {
		a.catalog.mu.Lock()
		run := a.catalog.runs[unsetID]
		ready := run != nil && run.waiters == joined
		a.catalog.mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(until) {
			t.Fatal(context.DeadlineExceeded)
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	backgroundErr, viewErr := <-maintenance, <-view
	if backgroundErr != nil || !errors.Is(viewErr, context.DeadlineExceeded) || len(entered) != marketTimeoutAttempts-singleItem {
		t.Fatal(backgroundErr, viewErr, len(entered))
	}
}

func TestMarketMaintenanceRetriesMissingSnapshot(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := marketReader(t)
	a.catalog.reader = r
	now := time.Now().UTC()
	a.catalog.now = func() time.Time { return now }
	r.parent = sampleParent
	if _, err := a.MarketView(ctx, MarketStart); !errors.Is(err, github.ErrCatalogIdentity) {
		t.Fatal(err)
	}
	before := r.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	if a.CatalogChanges() != emptyCount || r.calls.Load() != before {
		t.Fatal(a.CatalogChanges(), r.calls.Load())
	}
	now = now.Add(marketFirstRetry)
	if err := a.refreshMarket(ctx); !errors.Is(err, github.ErrCatalogIdentity) {
		t.Fatal(err)
	}
	r.parent = marketParent
	before = r.calls.Load()
	now = now.Add(catalogDelay - time.Second)
	mustCatalog(t, a.refreshMarket(ctx))
	if r.calls.Load() != before || a.CatalogChanges() != emptyCount {
		t.Fatal(r.calls.Load(), a.CatalogChanges())
	}
	now = now.Add(time.Second)
	mustCatalog(t, a.refreshMarket(ctx))
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if !view.Binding.IsMarket() || len(view.Items) != singleItem || r.calls.Load() != before+marketRequests {
		t.Fatal(view.Binding, len(view.Items), r.calls.Load())
	}
}

func TestMarketMaintenanceSharesFirstLoadAndStopsOnDisable(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := marketReader(t)
	r.entered = make(chan struct{}, singleItem)
	r.release = make(chan struct{})
	a.catalog.reader = r
	done := make(chan error, singleItem)
	go func() { done <- a.refreshMarket(ctx) }()
	select {
	case <-r.entered:
	case err := <-done:
		t.Fatal(err)
	}
	mustCatalog(t, a.refreshMarket(ctx))
	p := a.Preferences()
	p.Recommendations = false
	mustCatalog(t, a.Save(ctx, p))
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(joinWait):
		t.Fatal(context.DeadlineExceeded)
	}
	mustCatalog(t, a.refreshMarket(ctx))
	if a.CatalogChanges() != emptyCount || r.calls.Load() != singleItem {
		t.Fatal(a.CatalogChanges(), r.calls.Load())
	}
	p.Recommendations = true
	mustCatalog(t, a.Save(ctx, p))
	go func() {
		_, err := a.MarketView(ctx, MarketStart)
		done <- err
	}()
	select {
	case <-r.entered:
	case err := <-done:
		t.Fatal(err)
	}
	mustCatalog(t, a.refreshMarket(ctx))
	close(r.release)
	mustCatalog(t, <-done)
	if a.CatalogChanges() != singleItem || r.calls.Load() != singleItem+marketRequests {
		t.Fatal(a.CatalogChanges(), r.calls.Load())
	}
}

func TestMarketFirstLoadAndOptOut(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	r := marketReader(t)
	a.catalog.reader = r
	if !a.Preferences().Recommendations {
		t.Fatal(a.Preferences())
	}
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if len(view.Items) != singleItem || !view.Binding.IsMarket() || r.calls.Load() != marketRequests {
		t.Fatal(view.Binding, r.calls.Load())
	}
	cached, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if cached.Binding.Hash != view.Binding.Hash || r.calls.Load() != marketRequests {
		t.Fatal(cached.Binding)
	}
	a.catalog.now = func() time.Time { return view.Binding.Due.Add(time.Second) }
	r.entered = make(chan struct{}, singleItem)
	r.release = make(chan struct{})
	done := make(chan error, singleItem)
	go func() { done <- a.RefreshCatalog(ctx, false) }()
	select {
	case <-r.entered:
	case err := <-done:
		t.Fatal(err)
	}
	p := a.Preferences()
	p.Recommendations = false
	mustCatalog(t, a.Save(ctx, p))
	close(r.release)
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	a.catalog.now = func() time.Time { return view.Binding.Due.Add(time.Second) }
	before := r.calls.Load()
	mustCatalog(t, a.RefreshCatalog(ctx, false))
	if _, err = a.MarketView(ctx, MarketStart); !errors.Is(err, context.Canceled) || r.calls.Load() != before {
		t.Fatal(err, r.calls.Load())
	}
	p.Recommendations = true
	mustCatalog(t, a.Save(ctx, p))
	cached, err = a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if cached.Binding.ID != view.Binding.ID || r.calls.Load() != before {
		t.Fatal(cached.Binding, r.calls.Load())
	}
}

func TestMarketSyncWithoutLibraryChecks(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := marketReader(t)
	a.catalog.reader = r
	p := a.Preferences()
	p.Library.Auto = false
	mustCatalog(t, a.Save(ctx, p))
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if view.Binding.Due.Sub(view.Binding.Success) != testHours6*time.Hour {
		t.Fatal(view.Binding.Success, view.Binding.Due)
	}
	now := view.Binding.Due.Add(-time.Second)
	a.catalog.now = func() time.Time { return now }
	before := r.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	if r.calls.Load() != before {
		t.Fatal(r.calls.Load())
	}
	now = view.Binding.Due
	mustCatalog(t, a.refreshMarket(ctx))
	source, err := a.Store.CatalogSource(ctx, view.Binding.ID)
	mustCatalog(t, err)
	if r.calls.Load() == before || !source.Success.Equal(now) || source.Due.Sub(now) != testHours6*time.Hour {
		t.Fatal(r.calls.Load(), source.Success, source.Due)
	}
	p.Recommendations = false
	mustCatalog(t, a.Save(ctx, p))
	now = source.Due
	before = r.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	if r.calls.Load() != before {
		t.Fatal(r.calls.Load())
	}
}

func TestMarketStartupWithDailySchedule(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	r := marketReader(t)
	a.catalog.reader = r
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	s := view.Binding
	s.Due = s.Success.Add(catalogPeriod)
	mustCatalog(t, a.Store.CheckCatalog(ctx, s))
	mustCatalog(t, a.Close())

	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	now := s.Success.Add(testHours6*time.Hour + time.Second)
	a.catalog.now = func() time.Time { return now }
	before := r.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	s, err = a.Store.CatalogSource(ctx, s.ID)
	mustCatalog(t, err)
	if r.calls.Load() == before || !s.Success.Equal(now) || s.Due.Sub(now) != testHours6*time.Hour {
		t.Fatal(r.calls.Load(), s.Success, s.Due)
	}

	// An overdue catalog must still wait after a failed attempt.
	now = s.Due
	s.Reason = context.DeadlineExceeded.Error()
	s.Due = now.Add(catalogDelay)
	mustCatalog(t, a.Store.CheckCatalog(ctx, s))
	before = r.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	if r.calls.Load() != before {
		t.Fatal(r.calls.Load())
	}
}

const (
	marketIndexOnly     = `{"version":1,"catalog_id":"` + store.MarketCatalog + `","snapshot_hash":"%s"}`
	marketTestBudgetKey = "network_request_budget"
	marketTestCore      = "core"
	marketBranchPage    = `<meta name="octolytics-dimension-repository_id" content="%d">
	<meta name="octolytics-dimension-user_id" content="%d">
	<meta name="octolytics-dimension-repository_nwo" content="%s">
	<meta name="octolytics-dimension-repository_public" content="true">
	<script data-target="react-app.embeddedData">{"payload":{"codeViewTreeRoute":{"refInfo":{"name":"catalog","refType":"branch","currentOid":"%s"}}}}</script>`
)

type marketSnapshotReader struct {
	github.HTTPDoer
	indexCommit, hash string
}

func (*marketSnapshotReader) CatalogIndex(context.Context, string) ([]byte, error) {
	return nil, nil
}

func (r *marketSnapshotReader) Index(_ context.Context, commit string) ([]byte, error) {
	r.indexCommit = commit
	return []byte(fmt.Sprintf(marketIndexOnly, r.hash)), nil
}

func (*marketSnapshotReader) Catalog(context.Context, string, string) ([]byte, error) {
	return nil, github.ErrCatalog
}

func (*marketSnapshotReader) IconPart(context.Context, string, int, string) ([]byte, error) {
	return nil, github.ErrCatalog
}

func TestMarketManualRefreshDuringAPICooldown(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	a.catalog.reader = marketReader(t)
	old, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	// Reproduce an older build's source-wide cooldown and persisted anonymous quota.
	s := old.Binding
	s.Retry = time.Now().Add(time.Hour).Truncate(time.Second)
	s.Due = s.Success
	s.Reason = network.ErrBudget.Error()
	mustCatalog(t, a.Store.CheckCatalog(ctx, s))
	budget := map[string]map[int64]network.Quota{marketTestCore: {unsetID: {Reset: s.Retry}}}
	mustCatalog(t, a.Store.Put(ctx, marketTestBudgetKey, budget))
	mustCatalog(t, a.Close())

	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	commit := strings.Repeat(nextHashChar, shaLength)
	page := fmt.Sprintf(marketBranchPage, s.RepoID, s.OwnerID, s.Name, commit)
	web, api := emptyCount, emptyCount
	r := &marketSnapshotReader{hash: s.Hash, HTTPDoer: fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == githubHost {
			web++
			return submissionResponse(page), nil
		}
		api++
		return nil, github.ErrCatalog
	})}
	a.catalog.reader = r
	mustCatalog(t, a.RefreshCatalog(ctx, false, s.ID))
	if web != emptyCount || api != emptyCount {
		t.Fatal(web, api)
	}
	mustCatalog(t, a.RefreshCatalog(ctx, true, s.ID))
	current, err := a.Store.CatalogSource(ctx, s.ID)
	mustCatalog(t, err)
	if current.Commit != commit || r.indexCommit != commit || web != marketIdentityAttempts || api != emptyCount ||
		!current.Retry.IsZero() || !a.Network.CoreAPIRetryAt(unsetID).Equal(s.Retry) {
		t.Fatal(current.Commit, r.indexCommit, web, api, current.Retry)
	}
}

func TestMarketMissingWebIdentityPreservesSnapshot(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	old, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	s := old.Binding
	page := fmt.Sprintf(marketBranchPage, s.RepoID, s.OwnerID, s.Name, s.Commit)
	web, api := emptyCount, emptyCount
	a.catalog.reader = &marketSnapshotReader{HTTPDoer: fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == githubHost {
			web++
			if web <= marketIdentityAttempts {
				return submissionResponse(emptyString), nil
			}
			return submissionResponse(page), nil
		}
		api++
		return nil, github.ErrCatalog
	})}
	err = a.RefreshCatalog(ctx, true, s.ID)
	limited, readErr := a.Store.CatalogSource(ctx, s.ID)
	mustCatalog(t, readErr)
	if err == nil || api != emptyCount || !limited.Retry.IsZero() ||
		limited.Commit != s.Commit || !limited.Success.Equal(s.Success) || limited.Hash != s.Hash {
		t.Fatal(err, limited.Due, limited.Commit)
	}
	mustCatalog(t, a.RefreshCatalog(ctx, true, s.ID))
	if web != marketIdentityAttempts+singleItem || api != emptyCount {
		t.Fatal(web, api)
	}
}

func TestMarketArtworkOnlyCommitReusesList(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	source := marketReader(t)
	a.catalog.reader = source
	old, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	source.sha = nextHashChar
	r := &marketSnapshotReader{hash: old.Binding.Hash, HTTPDoer: fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != githubHost {
			return nil, github.ErrCatalog
		}
		return source.Do(req)
	})}
	a.catalog.reader = r
	mustCatalog(t, a.RefreshCatalog(ctx, true, old.Binding.ID))
	view, err := a.CatalogView(ctx, old.Binding.ID)
	mustCatalog(t, err)
	if view.Binding.Commit != strings.Repeat(nextHashChar, shaLength) || r.indexCommit != view.Binding.Commit ||
		view.Binding.Hash != old.Binding.Hash || len(view.Items) != len(old.Items) || view.Binding.Revision != old.Binding.Revision {
		t.Fatal(view.Binding.Commit, r.indexCommit, view.Binding.Hash, len(view.Items))
	}
}

func TestMarketTLSFailuresRetainSnapshot(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	original, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	calls := emptyCount
	a.catalog.reader = &marketSnapshotReader{HTTPDoer: fakeAPI(func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, errors.Join(network.ErrProxyTargetTLS, network.TLSAuthority)
	})}
	view, err := a.MarketView(ctx, MarketRefresh)
	if network.TLSReason(err) != network.TLSAuthority || calls != singleItem ||
		view.Binding.Reason != string(network.TLSAuthority) || !view.Binding.Enabled ||
		view.Binding.Hash != original.Binding.Hash || view.Binding.Commit != original.Binding.Commit || len(view.Items) != len(original.Items) {
		t.Fatal(err, calls, view.Binding.Reason, len(view.Items))
	}
}

func TestMarketIdentityAndIndependentSources(t *testing.T) {
	a, custom, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	// The existing source has the same name, but a different repository ID.
	legacy, err := a.Store.CatalogSource(ctx)
	mustCatalog(t, err)
	a.catalog.now = func() time.Time { return legacy.Due.Add(time.Second) }
	if _, err := a.MarketView(ctx, MarketStart); !errors.Is(err, github.ErrCatalogIdentity) {
		t.Fatal(err)
	}
	r := marketReader(t)
	a.catalog.reader = r
	a.catalog.now = func() time.Time { return legacy.Due.Add(catalogDelay) }
	mustCatalog(t, a.refreshMarket(ctx))
	unchanged, err := a.Store.CatalogSource(ctx, legacy.ID)
	mustCatalog(t, err)
	if !unchanged.Success.Equal(legacy.Success) || !unchanged.Due.Equal(legacy.Due) || r.calls.Load() != marketListRequests {
		t.Fatal(unchanged.Success, unchanged.Due, r.calls.Load())
	}
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	a.catalog.reader = custom
	before := custom.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	if custom.calls.Load() != before {
		t.Fatal(custom.calls.Load())
	}
	p := a.Preferences()
	p.Recommendations = false
	mustCatalog(t, a.Save(ctx, p))
	a.catalog.now = func() time.Time { return view.Binding.Due.Add(catalogPeriod) }
	before = custom.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	if custom.calls.Load() != before {
		t.Fatal(custom.calls.Load())
	}
	mustCatalog(t, a.RefreshCatalog(ctx, false))
	if custom.calls.Load() == before {
		t.Fatal(before)
	}
	p.Recommendations = true
	mustCatalog(t, a.Save(ctx, p))
	a.catalog.reader = r
	oldCalls := r.calls.Load()
	mustCatalog(t, a.refreshMarket(ctx))
	if r.calls.Load() == oldCalls {
		t.Fatal(oldCalls)
	}
	view, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	revision := a.CatalogChanges()
	mustCatalog(t, a.ChangeCatalog(ctx, view.Binding, true))
	if a.CatalogChanges() == revision {
		t.Fatal(revision)
	}
	before = custom.calls.Load()
	view, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if view.Binding.ID != unsetID || custom.calls.Load() != before {
		t.Fatal(view.Binding, custom.calls.Load())
	}
}

const legacyMarketSourceName = "Legacy source %d"

func TestMarketWithFullLegacySources(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	reader := marketReader(t)
	a.catalog.reader = reader
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(reader.data, &c))
	file := filepath.Join(dir, catalogLocalFile)
	// Local copies may share the built-in catalog UUID. They still count.
	addLocal := func(n int) error {
		c.Source.Name = fmt.Sprintf(legacyMarketSourceName, n)
		raw, err := json.Marshal(c)
		mustCatalog(t, err)
		mustCatalog(t, os.WriteFile(file, raw, catalogLocalMode))
		preview, err := a.PreviewFile(ctx, file, unsetID)
		mustCatalog(t, err)
		return a.ConfirmCatalog(ctx, preview)
	}
	for n := range store.MaxCatalogSources {
		mustCatalog(t, addLocal(n))
	}
	before, err := a.Store.CatalogSources(ctx)
	mustCatalog(t, err)
	if len(before) != store.MaxCatalogSources {
		t.Fatal(len(before))
	}
	started, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	refreshed, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if refreshed.Changes <= started.Changes || refreshed.Changes != a.CatalogChanges() {
		t.Fatal(started.Changes, refreshed.Changes, a.CatalogChanges())
	}
	if !started.Binding.IsMarket() || started.Binding.ID != refreshed.Binding.ID || len(refreshed.Items) != len(c.Packages) {
		t.Fatal(started.Binding, refreshed.Binding)
	}
	after, err := a.Store.CatalogSources(ctx)
	mustCatalog(t, err)
	if len(after) != len(before)+singleItem {
		t.Fatal(len(after))
	}
	for n, old := range before {
		if after[n].ID != old.ID || after[n].Hash != old.Hash || after[n].Generation != old.Generation {
			t.Fatal(old, after[n])
		}
	}
	if err = addLocal(store.MaxCatalogSources); !errors.Is(err, store.ErrCatalogLimit) {
		t.Fatal(err)
	}
	mustCatalog(t, a.ChangeCatalog(ctx, before[firstIndex], true))
	mustCatalog(t, addLocal(store.MaxCatalogSources))
	if err = addLocal(store.MaxCatalogSources + singleItem); !errors.Is(err, store.ErrCatalogLimit) {
		t.Fatal(err)
	}
}

func TestMarketRemovedRepositorySurvivesRestart(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	r := marketReader(t)
	a.catalog.reader = r
	v, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	id := p.Repository.NumericID()
	repo := p.Repository.Owner + slash + p.Repository.Name
	stars := int64(testMarketStars)
	meta := github.Repository{ID: id, FullName: repo, Stars: &stars, Language: testMarketLanguage, FetchedAt: time.Now()}
	entry, err := a.Store.AddRepository(ctx, repo, id, unsetID, meta)
	mustCatalog(t, err)
	personal, err := a.Store.SaveCategory(ctx, store.Category{Name: testMarketLanguage})
	mustCatalog(t, err)
	mustCatalog(t, a.Store.MoveApps(ctx, []store.CategoryMove{{EntryID: entry, To: personal.ID}}))
	mustCatalog(t, a.Store.RemoveEntry(ctx, entry))
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	v, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	got := v.Repositories[id]
	if got.EntryID != entry || got.Repo != repo || got.Metadata.Language != meta.Language || got.Metadata.Stars == nil || *got.Metadata.Stars != stars {
		t.Fatal(got)
	}
	active, err := a.Store.Library(ctx)
	mustCatalog(t, err)
	if len(active) != emptyCount || r.calls.Load() != marketRequests {
		t.Fatal(active, r.calls.Load())
	}
	choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	active, err = a.Store.Library(ctx)
	mustCatalog(t, err)
	if len(active) != singleItem || active[firstIndex].CategoryID != personal.ID {
		t.Fatal(personal.ID, active)
	}
	var saved github.Repository
	mustCatalog(t, a.Store.Get(ctx, store.RepositoryMetadataKey(entry), &saved))
	if !saved.FetchedAt.Equal(meta.FetchedAt) || saved.Stars == nil || *saved.Stars != stars || saved.Language != meta.Language {
		t.Fatal(saved)
	}
}

func TestMarketIconBindingAndCache(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	r := marketReader(t)
	a.catalog.reader = r
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	repo := c.Packages[firstIndex].Repository
	icon := catalog.ProjectIcon{Repository: repo, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))}
	pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(r.data), Icons: []catalog.ProjectIcon{icon}}
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if view.Icons[repo.NumericID()] != icon || r.calls.Load() != marketRequests {
		t.Fatal(view.Icons, r.calls.Load())
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	view, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if view.Icons[repo.NumericID()] != icon || r.calls.Load() != marketRequests {
		t.Fatal(view.Icons, r.calls.Load())
	}
	// A new commit can supply different icons without increasing the catalog revision.
	r.sha = nextHashChar
	r.icons = nil
	updated, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if updated.Binding.Commit == view.Binding.Commit || updated.Binding.Hash != view.Binding.Hash || len(updated.Icons) != emptyCount || r.calls.Load() != marketRequests+marketRequests {
		t.Fatal(updated.Binding, r.calls.Load())
	}
	view = updated
	before := r.calls.Load()
	// Neither a different snapshot nor a renamed repository may supply artwork.
	for _, bad := range []catalog.IconPack{
		{ID: c.ID, Snapshot: catalog.Digest(nil), Icons: pack.Icons},
		{ID: c.ID, Snapshot: pack.Snapshot, Icons: []catalog.ProjectIcon{icon, icon}},
		{ID: c.ID, Snapshot: pack.Snapshot, Icons: []catalog.ProjectIcon{{Repository: catalog.Repository{ID: repo.ID, Owner: wrongMarketOwner, Name: repo.Name}, SVG: true, Data: icon.Data}}},
	} {
		raw, err := json.Marshal(bad)
		mustCatalog(t, err)
		mustCatalog(t, a.Store.Put(ctx, marketIconCacheKey, marketIconCache{Commit: view.Binding.Commit, Data: raw}))
		view, err = a.MarketView(ctx, MarketCached)
		mustCatalog(t, err)
		if len(view.Icons) != emptyCount || len(view.Items) != singleItem || r.calls.Load() != before {
			t.Fatal(view.Icons, r.calls.Load())
		}
	}
}

type marketTransport struct {
	calls  int
	signed int
}

func (r *marketTransport) Do(req *http.Request) (*http.Response, error) {
	r.calls++
	return (&interactiveHTTP{catalogParent, catalogRelease, catalogAssets}).Do(req)
}
func (r *marketTransport) Snapshot() auth.Snapshot {
	return auth.Snapshot{Active: true, Generation: singleItem, ID: singleItem}
}
func (r *marketTransport) Bind(ctx context.Context, _ uint64) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (r *marketTransport) Get(ctx context.Context, generation uint64, endpoint string) (*http.Response, error) {
	if generation != singleItem {
		return nil, context.Canceled
	}
	r.signed++
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if e != nil {
		return nil, e
	}
	return r.Do(req)
}

const (
	testMarketLanguage = "Go"
	testMarketStars    = 42
	testMarketExtra    = "test+file.zip"
	testMarketEscaped  = "https://github.com/example-owner/example-app/releases/download/v1.2.3/test+file.zip"
)

func TestMarketSnapshotAndExplicitRefresh(t *testing.T) {
	for _, signed := range []bool{false, true} {
		ctx := t.Context()
		a, err := Open(ctx, t.TempDir(), true)
		mustCatalog(t, err)
		defer a.Close()
		api := &marketTransport{}
		a.GitHub.HTTP = api
		if signed {
			a.GitHub.Account = api
		} else {
			a.GitHub.Account = nil
		}
		r := marketReader(t)
		a.catalog.reader = r
		var c catalog.Catalog
		mustCatalog(t, json.Unmarshal(r.data, &c))
		p, d := c.Packages[firstIndex], c.Display[firstIndex]
		stars := int64(testMarketStars)
		sum := catalog.Digest(nil)
		sample := d.Profiles[firstIndex].Assets[firstIndex]
		info := catalog.MarketApp{ID: p.ID, Repository: p.Repository, Stars: &stars, Language: testMarketLanguage, Checked: d.Observed, Release: d.Release, Assets: []catalog.Asset{{ID: sample.ID, Name: sample.Name, Size: sample.Size}, {ID: catalogReplacement, Name: testMarketExtra, Size: singleItem, SHA: sum}}}
		r.icons, err = json.Marshal(catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(r.data), Icons: []catalog.ProjectIcon{}, Apps: []catalog.MarketApp{info}})
		mustCatalog(t, err)
		v, err := a.MarketView(ctx, MarketStart)
		mustCatalog(t, err)
		item := v.Items[firstIndex]
		if item.Market.Stars == nil || *item.Market.Stars != stars || item.Market.Language != info.Language {
			t.Fatal(item.Market)
		}
		choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
		mustCatalog(t, a.AddMarketApp(ctx, choice))
		policy := a.Preferences().Library
		policy.Auto = true
		mustCatalog(t, a.Library.Check(ctx, policy, false, unsetID, nil))
		plan, err := a.PreviewMarketDownload(ctx, choice)
		mustCatalog(t, err)
		if plan.PublishedAt.UTC().Format(time.RFC3339) != d.Release.Published {
			t.Fatal(plan.PublishedAt, d.Release.Published)
		}
		if len(plan.Files) != len(info.Assets) {
			t.Fatal(plan.Files)
		}
		f := plan.Files[singleItem]
		if f.Asset.URL != testMarketEscaped || f.Asset.SHA256() != emptyString || f.Expected != sum {
			t.Fatal(f)
		}
		ids := []int64{f.Asset.ID}
		bad := plan
		bad.Tag = emptyString
		if _, err = a.EnqueueCatalog(ctx, bad, ids, t.TempDir()); !errors.Is(err, catalog.ErrChanged) {
			t.Fatal(err)
		}
		tasks, err := a.EnqueueCatalog(ctx, plan, ids, t.TempDir())
		mustCatalog(t, err)
		if len(tasks.Added) != singleItem || api.calls != emptyCount || r.calls.Load() != marketRequests {
			t.Fatal(tasks, api.calls, r.calls.Load())
		}
		live, err := a.PreviewCatalogDownload(ctx, choice)
		mustCatalog(t, err)
		calls := api.calls
		if calls == emptyCount || signed && calls != api.signed || !signed && api.signed != emptyCount {
			t.Fatal(signed, calls, api.signed)
		}
		_, err = a.EnqueueCatalog(ctx, live, []int64{live.Files[firstIndex].Asset.ID}, t.TempDir())
		mustCatalog(t, err)
		if calls != api.calls {
			t.Fatal(api.calls)
		}
		r.sha = nextHashChar
		_, err = a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, err)
		if calls != api.calls {
			t.Fatal(signed, calls, api.calls)
		}
		if _, err = a.EnqueueCatalog(ctx, plan, ids, t.TempDir()); !errors.Is(err, store.ErrCatalogStale) {
			t.Fatal(err)
		}
	}
}

const (
	testMarketArchive = "windows-x64-%d.zip"
	testMarketBranch  = "main"
)

func openMarketCase(t testing.TB, reader *catalogHTTP) (*App, catalog.Package, CatalogChoice) {
	t.Helper()
	a, err := Open(t.Context(), t.TempDir(), true)
	mustCatalog(t, err)
	t.Cleanup(func() { mustCatalog(t, a.Close()) })
	a.catalog.reader = reader
	a.GitHub.Account = nil
	a.GitHub.HTTP = &marketTransport{}
	view, err := a.MarketView(t.Context(), MarketStart)
	mustCatalog(t, err)
	p := view.Items[firstIndex].Package
	return a, p, CatalogChoice{SourceID: view.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: view.Binding.Hash, Commit: view.Binding.Commit}
}

func TestMarketPinnedWithoutFullList(t *testing.T) {
	ctx := t.Context()
	reader := marketReader(t)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(reader.data, &c))
	p, d := &c.Packages[firstIndex], &c.Display[firstIndex]
	p.Policy = catalog.Policy{Mode: catalog.Pinned, ID: d.Release.ID, Tag: d.Release.Tag}
	result := &d.Profiles[firstIndex]
	sample := result.Assets[firstIndex]
	result.Count, result.Assets = sampleCount4, nil
	for n := range result.Count {
		sample.ID, sample.Name = fmt.Sprint(n+singleItem), fmt.Sprintf(testMarketArchive, n)
		p.Policy.Locked = append(p.Policy.Locked, catalog.Asset{ID: sample.ID, Name: sample.Name, Size: sample.Size, SHA: catalog.Digest([]byte(sample.Name))})
		if n < sampleCount3 {
			result.Assets = append(result.Assets, sample)
		}
	}
	var err error
	reader.data, err = json.Marshal(c)
	mustCatalog(t, err)
	a, _, choice := openMarketCase(t, reader)
	choice.Profile = result.ID
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	if len(plan.Files) != result.Count || plan.Result.Count != result.Count {
		t.Fatal(plan.Files, plan.Result)
	}
	last := plan.Files[len(result.Assets)]
	lock := p.Policy.Locked[len(result.Assets)]
	if last.Asset.Name != lock.Name || last.Expected != lock.SHA || last.Asset.SHA256() != emptyString {
		t.Fatal(last)
	}
	tasks, err := a.EnqueueCatalog(ctx, plan, []int64{last.Asset.ID}, t.TempDir())
	mustCatalog(t, err)
	if len(tasks.Added) != singleItem || tasks.Added[firstIndex].ExpectedSHA256 != lock.SHA || a.GitHub.HTTP.(*marketTransport).calls != emptyCount {
		t.Fatal(tasks)
	}

	// An explicitly supplied list missing a locked asset is a conflict, not an omitted list.
	info := catalog.MarketApp{ID: p.ID, Repository: p.Repository, Checked: d.Observed, Release: d.Release, Assets: p.Policy.Locked[:len(result.Assets)]}
	reader.sha = nextHashChar
	reader.icons, err = json.Marshal(catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(reader.data), Icons: []catalog.ProjectIcon{}, Apps: []catalog.MarketApp{info}})
	mustCatalog(t, err)
	view, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	choice.Commit = view.Binding.Commit
	if _, err = a.PreviewMarketDownload(ctx, choice); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}

	// A conflict with a displayed sample must not turn into an absent list.
	// JSON omitempty drops an empty slice on marshal, so exercise [] directly.
	info.Assets = []catalog.Asset{}
	if err = info.Validate(*p, *d); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
	resized := slices.Clone(p.Policy.Locked)
	resized[firstIndex].Size++
	renamed := slices.Clone(p.Policy.Locked)
	renamed[firstIndex].Name = testMarketExtra
	for _, assets := range [][]catalog.Asset{p.Policy.Locked[singleItem:], resized, renamed} {
		info.Assets = assets
		reader.icons, err = json.Marshal(catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(reader.data), Icons: []catalog.ProjectIcon{}, Apps: []catalog.MarketApp{info}})
		mustCatalog(t, err)
		other, _, pick := openMarketCase(t, reader)
		pick.Profile = result.ID
		view, err = other.MarketView(ctx, MarketCached)
		mustCatalog(t, err)
		if files := view.Items[firstIndex].MarketAssets(); len(files) != emptyCount {
			t.Error(files)
		}
		if _, err = other.PreviewMarketDownload(ctx, pick); !errors.Is(err, catalog.ErrChanged) {
			t.Error(assets, err)
		}
	}
}

func TestMarketConflictAfterPreview(t *testing.T) {
	ctx := t.Context()
	reader := marketReader(t)
	a, p, choice := openMarketCase(t, reader)
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	file := plan.Files[firstIndex].Asset
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	d := view.Items[firstIndex].Display
	info := catalog.MarketApp{
		ID: p.ID, Repository: p.Repository, Checked: d.Observed, Release: d.Release,
		Assets: []catalog.Asset{{ID: fmt.Sprint(file.ID), Name: file.Name, Size: file.Size + singleItem}},
	}
	raw, err := json.Marshal(catalog.IconPack{ID: view.Binding.UUID, Snapshot: choice.Snapshot, Icons: []catalog.ProjectIcon{}, Apps: []catalog.MarketApp{info}})
	mustCatalog(t, err)
	mustCatalog(t, a.Store.Put(ctx, marketIconCacheKey, marketIconCache{Commit: choice.Commit, Data: raw}))
	_, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	tasks, err := a.EnqueueCatalog(ctx, plan, []int64{file.ID}, t.TempDir())
	if !errors.Is(err, catalog.ErrChanged) || len(tasks.Added) != emptyCount {
		t.Fatal(tasks, err)
	}
	// An explicit official check supplies its own complete release.
	live, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	tasks, err = a.EnqueueCatalog(ctx, live, []int64{live.Files[firstIndex].Asset.ID}, t.TempDir())
	mustCatalog(t, err)
	if len(tasks.Added) != singleItem {
		t.Fatal(tasks)
	}
}

func TestMarketPinnedDigestCase(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	reader := marketReader(t)
	a.catalog.reader = reader
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(reader.data, &c))
	p, d := &c.Packages[firstIndex], c.Display[firstIndex]
	sample := d.Profiles[firstIndex].Assets[firstIndex]
	sum := catalog.Digest(nil)
	lock := catalog.Asset{ID: sample.ID, Name: sample.Name, Size: sample.Size, SHA: strings.ToUpper(sum)}
	p.Policy = catalog.Policy{Mode: catalog.Pinned, ID: d.Release.ID, Tag: d.Release.Tag, Locked: []catalog.Asset{lock}}
	reader.data, err = json.Marshal(c)
	mustCatalog(t, err)
	asset := lock
	asset.SHA = sum
	info := catalog.MarketApp{ID: p.ID, Repository: p.Repository, Checked: d.Observed, Release: d.Release, Assets: []catalog.Asset{asset}}
	pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(reader.data), Icons: []catalog.ProjectIcon{}, Apps: []catalog.MarketApp{info}}
	reader.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	choice := CatalogChoice{SourceID: view.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: view.Binding.Hash, Commit: view.Binding.Commit}
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	if len(plan.Files) != singleItem || !strings.EqualFold(plan.Files[firstIndex].Expected, sum) || plan.Files[firstIndex].Asset.SHA256() != emptyString {
		t.Fatal(plan.Files)
	}
	reader.sha = nextHashChar
	info.Assets[firstIndex].SHA = catalog.Digest(reader.data)
	reader.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	view, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	choice.Commit = view.Binding.Commit
	if _, err = a.PreviewMarketDownload(ctx, choice); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
}

const testRepositoryKind = "repository"

func TestMarketResolveRenamedConflict(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	id := p.Repository.NumericID()
	repo := p.Repository.Owner + slash + p.Repository.Name
	entry, err := a.Store.AddRepository(ctx, testORepo, id, unsetID, github.Repository{ID: id, FullName: testORepo})
	mustCatalog(t, err)
	conflict := store.RefreshState{LastError: library.IdentityChanged}
	mustCatalog(t, a.Store.SaveRefresh(ctx, entry, testRepositoryKind, conflict))
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	if _, err = a.PreviewMarketDownload(ctx, choice); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	mustCatalog(t, a.Store.RemoveEntry(ctx, entry))
	if _, err = a.PreviewMarketDownload(ctx, choice); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	_, err = a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	rows, err := a.Store.Library(ctx)
	mustCatalog(t, err)
	if len(rows) != singleItem || rows[firstIndex].ID != entry || rows[firstIndex].Repo != repo {
		t.Fatal(rows)
	}

	// The confirmed path may also occur in a removed entry for a different ID.
	other, err := a.Store.AddRepository(ctx, repo, sampleID42, unsetID, github.Repository{ID: sampleID42, FullName: repo})
	mustCatalog(t, err)
	mustCatalog(t, a.Store.SaveRefresh(ctx, other, testRepositoryKind, conflict))
	mustCatalog(t, a.Store.RemoveEntry(ctx, other))
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	state, err := a.Store.Refresh(ctx, other, testRepositoryKind)
	mustCatalog(t, err)
	if state.LastError != library.IdentityChanged {
		t.Fatal(state)
	}
}

func TestMarketRestoreRenamedMetadata(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	id := p.Repository.NumericID()
	repo := p.Repository.Owner + slash + p.Repository.Name
	stars := int64(testMarketStars)
	for _, old := range []string{testORepo, strings.ToUpper(repo)} {
		meta := github.Repository{
			ID: id, FullName: old, Stars: &stars, Language: testMarketLanguage,
			DefaultBranch: testMarketBranch, FetchedAt: time.Now(),
			ETag: sampleETag, LastModified: time.Now().UTC().Format(http.TimeFormat),
		}
		entry, err := a.Store.AddRepository(ctx, old, id, unsetID, meta)
		mustCatalog(t, err)
		mustCatalog(t, a.Store.RemoveEntry(ctx, entry))
		mustCatalog(t, a.AddMarketApp(ctx, choice))
		var saved github.Repository
		mustCatalog(t, a.Store.Get(ctx, store.RepositoryMetadataKey(entry), &saved))
		if saved.FullName != repo || saved.ID != id || saved.Stars == nil || *saved.Stars != stars || saved.Language != meta.Language ||
			saved.DefaultBranch != meta.DefaultBranch || !saved.FetchedAt.Equal(meta.FetchedAt) || saved.ETag != emptyString || saved.LastModified != emptyString {
			t.Fatal(old, saved)
		}
	}
}

func TestMarketKnownIdentityConflict(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	a.GitHub.Account = nil
	v, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	ids := []int64{plan.Files[firstIndex].Asset.ID}
	denied := func() {
		t.Helper()
		if _, err := a.PreviewMarketDownload(ctx, choice); !errors.Is(err, github.ErrSubscriptionIdentity) {
			t.Fatal(err)
		}
		if _, err := a.EnqueueCatalog(ctx, plan, ids, t.TempDir()); !errors.Is(err, github.ErrSubscriptionIdentity) {
			t.Fatal(err)
		}
	}
	a.GitHub.HTTP = &interactiveHTTP{strings.ReplaceAll(catalogParent, catalogParentKey, catalogReplacement), catalogRelease, catalogAssets}
	if _, err = a.PreviewCatalogDownload(ctx, choice); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	denied()
	a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, catalogAssets}
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	_, err = a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	entries, err := a.Store.Library(ctx)
	mustCatalog(t, err)
	entry := entries[firstIndex].ID
	mustCatalog(t, a.Store.SaveRefresh(ctx, entry, testRepositoryKind, store.RefreshState{LastError: library.IdentityChanged}))
	denied()
	mustCatalog(t, a.Store.RemoveEntry(ctx, entry))
	denied()
	if err := a.AddMarketApp(ctx, choice); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	_, err = a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	entries, err = a.Store.Library(ctx)
	mustCatalog(t, err)
	if len(entries) != emptyCount {
		t.Fatal(entries)
	}
	mustCatalog(t, a.AddMarketApp(ctx, choice))
}

func TestMarketResumeRequiresValidSource(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	reader := marketReader(t)
	a.catalog.reader = reader
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	mustCatalog(t, a.ChangeCatalog(ctx, view.Binding, false))
	cached, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if cached.Binding.Enabled {
		t.Fatal(cached.Binding)
	}
	reader.sha = nextHashChar
	resumed, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if !resumed.Binding.Enabled || resumed.Binding.Commit == view.Binding.Commit || reader.calls.Load() != marketRequests+marketRequests {
		t.Fatal(resumed.Binding, reader.calls.Load())
	}
	original := reader.data
	reader.data, err = os.ReadFile(sampleSourcePath)
	mustCatalog(t, err)
	reader.sha = sourceHashChar
	blocked, err := a.MarketView(ctx, MarketRefresh)
	if !errors.Is(err, github.ErrCatalogIdentity) || blocked.Binding.Enabled {
		t.Fatal(err, blocked.Binding)
	}
	reader.sha = nextHashChar
	blocked, err = a.MarketView(ctx, MarketRefresh)
	if !errors.Is(err, github.ErrCatalogIdentity) || blocked.Binding.Enabled {
		t.Fatal(err, blocked.Binding)
	}
	reader.data = original
	restored, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if !restored.Binding.Enabled || restored.Binding.Reason != emptyString || restored.Binding.Hash != view.Binding.Hash {
		t.Fatal(restored.Binding)
	}
}

func bookmarkCategory(t *testing.T, a *App, name string) store.Category {
	t.Helper()
	list, err := a.Library.Categories(t.Context())
	mustCatalog(t, err)
	for _, c := range list {
		if c.Name == name {
			return c
		}
	}
	t.Fatal(name)
	return store.Category{}
}

func TestBookmarkCategoryNames(t *testing.T) {
	selected := selectedCatalog{categories: []catalog.Category{{ID: submitNetworkID, Name: submitNetworkName}}}
	if names := selected.bookmarkCategory(submitNetworkID, languageEnglish); names.Name != submitNetworkEN || names.Alternate != submitNetworkName {
		t.Fatal(names)
	}
	selected.categories[firstIndex].Name = samplePersonal
	if names := selected.bookmarkCategory(submitNetworkID, languageEnglish); names.Name != samplePersonal || names.Alternate != emptyString {
		t.Fatal(names)
	}
	if names := selected.bookmarkCategory(emptyString, languageChinese); names != (store.MarketCategory{}) {
		t.Fatal(names)
	}
}

func TestMarketBookmarkCategory(t *testing.T) {
	ctx := t.Context()
	a, _, choice := openMarketCase(t, marketReader(t))
	local := bookmarkCategory(t, a, submitNetworkName)
	english, err := a.Store.SaveCategory(ctx, store.Category{Name: strings.ToUpper(submitNetworkEN)})
	mustCatalog(t, err)
	// Prefer the displayed category when both languages are present.
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	check := func(want int64) int64 {
		t.Helper()
		cards, err := a.Library.Cards(ctx, a.Preferences().Library)
		mustCatalog(t, err)
		if len(cards) != singleItem || cards[firstIndex].CategoryID != want {
			t.Fatal(want, cards)
		}
		return cards[firstIndex].ID
	}
	id := check(local.ID)
	// Explicitly moving an active entry to Uncategorized survives a duplicate click.
	mustCatalog(t, a.Store.MoveApps(ctx, []store.CategoryMove{{EntryID: id, From: local.ID, To: unsetID}}))
	if err = a.AddMarketApp(ctx, choice); !errors.Is(err, library.ErrAlreadyAdded) {
		t.Fatal(err)
	}
	check(unsetID)
	mustCatalog(t, a.Store.RemoveEntry(ctx, id))
	_, err = a.Library.DeleteCategory(ctx, local.ID)
	mustCatalog(t, err)
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	check(english.ID)
	// A similarly named category must not count as a match.
	mustCatalog(t, a.Store.RemoveEntry(ctx, id))
	_, err = a.Library.DeleteCategory(ctx, english.ID)
	mustCatalog(t, err)
	_, err = a.Store.SaveCategory(ctx, store.Category{Name: submitNetworkName + samplePersonal})
	mustCatalog(t, err)
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	check(unsetID)
}

func TestMarketProvisionalBookmark(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	v, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	repo := p.Repository.Owner + slash + p.Repository.Name
	choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
	mustCatalog(t, a.Store.RecordDownload(ctx, repo, unsetID, store.History{TaskID: catalogAssetKey, CompletedAt: time.Now()}))
	entries, err := a.Store.Library(ctx)
	mustCatalog(t, err)
	id := entries[firstIndex].ID
	personal, err := a.Store.SaveCategory(ctx, store.Category{Name: testMarketLanguage})
	mustCatalog(t, err)
	mustCatalog(t, a.Store.MoveApps(ctx, []store.CategoryMove{{EntryID: id, To: personal.ID}}))
	mustCatalog(t, a.Store.SetTracking(ctx, id, false))
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	select {
	case <-a.Library.Changed:
	default:
		t.Fatal(repo)
	}
	entries, err = a.Store.Library(ctx)
	mustCatalog(t, err)
	if len(entries) != wantCount2 {
		t.Fatal(entries)
	}
	old, added := entries[firstIndex], entries[secondIndex]
	if old.ID != id || old.RepositoryID != unsetID || old.Tracking || old.CategoryID != personal.ID ||
		len(old.History) != singleItem || old.History[firstIndex].TaskID != catalogAssetKey ||
		added.ID == id || added.RepositoryID != p.Repository.NumericID() || !added.Tracking ||
		added.CategoryID != bookmarkCategory(t, a, submitNetworkName).ID || len(added.History) != emptyCount {
		t.Fatal(entries)
	}
	var meta github.Repository
	mustCatalog(t, a.Store.Get(ctx, store.RepositoryMetadataKey(added.ID), &meta))
	state, err := a.Store.Refresh(ctx, added.ID, store.MarketImport)
	mustCatalog(t, err)
	if meta.ID != p.Repository.NumericID() || state.LastSuccessAt.IsZero() {
		t.Fatal(meta, state)
	}
	if err = a.AddMarketApp(ctx, choice); !errors.Is(err, library.ErrAlreadyAdded) {
		t.Fatal(err)
	}
}

const (
	testClassAI       = "ai"
	testSearchAI      = "AI 工具"
	testSearchEnglish = "AI Tools"
)

func TestMarketClassCaseInsensitive(t *testing.T) {
	v := CatalogView{Binding: store.CatalogSource{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, UUID: store.MarketCatalog}, Source: catalog.Source{ID: store.MarketCatalog, Categories: []catalog.Category{{ID: testClassAI, Name: testSearchAI}}}, Items: []CatalogItem{{Package: catalog.Package{ID: catalogAssetKey, Category: testClassAI}}}}
	terms := v.MarketSearch()
	for _, query := range []string{testSearchAI, strings.ToLower(testSearchAI), testSearchEnglish} {
		if !v.Items[firstIndex].MatchesMarket(query, terms) {
			t.Fatal(query)
		}
	}
}

func TestMarketMaintenanceTimeoutIsSilent(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	now := view.Binding.Due
	a.catalog.now = func() time.Time { return now }
	a.catalog.reader = fakeAPI(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })
	before := a.CatalogChanges()
	stopped := make(chan struct{})
	reports := make(chan error, marketTimeoutAttempts)
	go func() {
		defer close(stopped)
		a.RunMaintenance(ctx, func(err error) { reports <- err }, SubscriptionRunner{})
	}()
	until := time.Now().Add(joinWait)
	var recorded bool
	for time.Now().Before(until) {
		log, _ := os.ReadFile(filepath.Join(a.LogDirectory(), pathDesktopLog))
		if strings.Contains(string(log), eventMarketMaintenance) && strings.Contains(string(log), codeTimeout) {
			recorded = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-stopped
	if len(reports) != emptyCount || !recorded || a.CatalogChanges() == before {
		t.Fatal(len(reports), recorded, a.CatalogChanges())
	}
	source, err := a.Store.CatalogSource(t.Context(), view.Binding.ID)
	mustCatalog(t, err)
	if !source.Success.Equal(view.Binding.Success) || !source.Due.Equal(now.Add(catalogDelay)) || source.Reason == emptyString {
		t.Fatal(source.Success, source.Due, source.Reason)
	}
	if _, err = a.MarketView(t.Context(), MarketRefresh); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
