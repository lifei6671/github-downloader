package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

func TestLibraryLegacyReleaseRevocation(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	repo := p.Repository
	id := repo.NumericID()
	a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, marketCacheListPath) {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(marketCacheList))}, nil
		}
		return (&marketTransport{}).Do(req)
	})
	check := func(mixed, visible bool) {
		t.Helper()
		policy := a.Preferences().Library
		policy.IncludePrereleases = mixed
		// Recreate the readers so only persisted snapshots and denials survive.
		lib := library.New(a.Store, &github.Client{Store: a.Store}, nil)
		cards, err := lib.Cards(ctx, policy)
		mustCatalog(t, err)
		if len(cards) != singleItem || (cards[firstIndex].Latest.Tag != emptyString) != visible ||
			lib.FreshAddedRelease(ctx, cards[firstIndex].ID, policy) != visible {
			t.Fatal(mixed, visible, cards)
		}
	}
	fetch := func(mixed bool) github.Release {
		t.Helper()
		r, err := a.GitHub.Latest(ctx, repo.Owner, repo.Name, mixed)
		mustCatalog(t, err)
		check(mixed, true)
		return r
	}
	stable := fetch(false)
	fetch(true)
	mustCatalog(t, a.GitHub.WithdrawRelease(ctx, repo.Owner, repo.Name, id, emptyString))
	check(false, false)
	check(true, true)
	fetch(false)
	mustCatalog(t, a.GitHub.WithdrawRelease(ctx, repo.Owner, repo.Name, id, stable.Tag))
	check(false, false)
	check(true, false)
	fetch(true)
	mustCatalog(t, a.GitHub.InvalidateRepositoryRelease(ctx, repo.Owner, repo.Name, id))
	check(true, false)
}

func TestMarketReleaseSharedWithSearchAndLibrary(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	live, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	api := a.GitHub.HTTP.(*marketTransport)
	before := api.calls
	repo := p.Repository
	row := github.SearchResult{Owner: repo.Owner, Repo: repo.Name, ID: repo.NumericID()}
	facts, err := a.ProjectReleases(ctx, a.Account.Snapshot(), []github.SearchResult{row}, true)
	mustCatalog(t, err)
	if facts[row.ID] != github.ReleaseWithAssets || api.calls != before {
		t.Fatal(facts, before, api.calls)
	}
	selection, err := a.SelectRepository(ctx, repo.Owner, repo.Name, repo.NumericID())
	mustCatalog(t, err)
	detail, err := selection.Release(ctx, emptyString, false)
	mustCatalog(t, err)
	mustCatalog(t, a.AcceptSearchRelease(ctx, selection, detail))
	policy := a.Preferences().Library
	policy.IncludePrereleases = false
	cards, err := a.Library.Cards(ctx, policy)
	mustCatalog(t, err)
	if len(cards) != singleItem {
		t.Fatal(cards)
	}
	latest := cards[firstIndex].Latest
	tagged, err := a.LookupRepositoryRelease(ctx, github.Query{Owner: repo.Owner, Repo: repo.Name, Tag: live.Tag}, repo.NumericID(), false)
	mustCatalog(t, err)
	for _, hit := range []github.Release{detail, latest, tagged} {
		if !hit.Cached || hit.ID != live.ReleaseID || hit.RepositoryID != repo.NumericID() ||
			!hit.FetchedAt.Equal(live.CheckedAt) || len(hit.Assets) != singleItem || api.calls != before {
			t.Fatal(hit, live, before, api.calls)
		}
	}
}

func TestMarketReleaseSharing(t *testing.T) {
	ctx := t.Context()
	a, p, c := openMarketCase(t, marketReader(t))
	api := a.GitHub.HTTP.(*marketTransport)
	repo := p.Repository
	id := repo.NumericID()
	read := func() (github.Release, bool) {
		return a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, id, emptyString, false)
	}
	plan, err := a.PreviewMarketDownload(ctx, c)
	mustCatalog(t, err)
	if _, ok := read(); ok || !plan.MarketSnapshot() || api.calls != emptyCount {
		t.Fatal(plan, ok, api.calls)
	}

	live, err := a.PreviewCatalogDownload(ctx, c)
	mustCatalog(t, err)
	before := api.calls
	saved, ok := read()
	if !ok || saved.RepositoryID != id || !saved.FetchedAt.Equal(live.CheckedAt) || len(saved.Assets) != singleItem {
		t.Fatal(saved, live)
	}
	hit, err := a.PreviewMarketDownload(ctx, c)
	mustCatalog(t, err)
	if !hit.Cached || live.Cached || hit.seal != live.seal || before != api.calls {
		t.Fatal(hit, before, api.calls)
	}
	history := c
	history.History, history.HistoryTag = saved.ID, saved.Tag
	hit, err = a.PreviewMarketDownload(ctx, history)
	mustCatalog(t, err)
	if !hit.Cached || hit.ReleaseID != saved.ID || before != api.calls {
		t.Fatal(hit, before, api.calls)
	}
	history.History++
	if _, err = a.PreviewMarketDownload(ctx, history); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
	refreshed, err := a.PreviewCatalogDownload(ctx, c)
	mustCatalog(t, err)
	if refreshed.Cached || before >= api.calls {
		t.Fatal(refreshed, api.calls)
	}

	a.GitHub.HTTP = &interactiveHTTP{parent: strings.ReplaceAll(catalogParent, catalogParentKey, catalogReplacement)}
	if _, err = a.PreviewCatalogDownload(ctx, c); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	if r, ok := read(); ok {
		t.Fatal(r)
	}
}

func TestMarketEnqueueRejectsReplacedAsset(t *testing.T) {
	ctx := t.Context()
	a, _, choice := openMarketCase(t, marketReader(t))
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	snapshot, err := marketSnapshotRelease(view.Items[firstIndex])
	mustCatalog(t, err)
	old, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	file := old.Files[firstIndex]
	if !old.MarketSnapshot() || file.Expected != emptyString || file.Asset.SHA256() != emptyString {
		t.Fatal(old)
	}
	// The same tag, URL, name and byte length now refer to another asset.
	replacement := file.Asset
	replacement.State = marketUploaded
	replacement.ID++
	data, err := json.Marshal([]github.Asset{replacement})
	mustCatalog(t, err)
	a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, string(data)}
	live, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	if live.ReleaseID != old.ReleaseID || live.Files[firstIndex].Asset != replacement {
		t.Fatal(live)
	}
	api := &marketTransport{}
	a.GitHub.HTTP = api
	dir := t.TempDir()
	result, err := a.EnqueueCatalog(ctx, old, []int64{file.Asset.ID}, dir)
	if !errors.Is(err, catalog.ErrChanged) || len(result.Added) != emptyCount || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(result, err)
	}
	picks := []downloader.Selection{{Resource: ReleaseResource(old.RepoID, snapshot, file.Asset), Name: file.Asset.Name}}
	result, err = a.EnqueueRelease(ctx, dir, picks, &view)
	if !errors.Is(err, catalog.ErrChanged) || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(result, err)
	}
	result, err = a.EnqueueCatalog(ctx, live, []int64{replacement.ID}, dir)
	mustCatalog(t, err)
	if len(result.Added) != singleItem || result.Added[firstIndex].Resource.AssetID != replacement.ID || api.calls != emptyCount {
		t.Fatal(result, api.calls)
	}
}

const (
	testMarketSourceURL  = "https://github.com/example-owner/example-app/archive/refs/tags/v1.2.3.zip"
	testMarketSourceSize = -1
)

func TestLibrarySnapshotBatchFailures(t *testing.T) {
	ctx := t.Context()
	reader, _, sum := marketChecksumReader(t)
	a, _, choice := openMarketCase(t, reader)
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	file := plan.Files[firstIndex].Asset
	source := github.Asset{Name: testReleaseZip, URL: testMarketSourceURL, Size: testMarketSourceSize}
	picks := []downloader.Selection{
		{Resource: ReleaseResource(plan.RepoID, plan.release(), file), Name: file.Name},
		{Resource: ReleaseResource(plan.RepoID, plan.release(), source), Name: source.Name},
	}
	dir := t.TempDir()
	// A pending task without the required checksum blocks only the attachment.
	_, err = a.Downloads.EnqueueBatch(ctx, dir, picks[:singleItem])
	mustCatalog(t, err)
	// An official lookup can supply a digest while the original snapshot is open.
	file.State, file.Digest = marketUploaded, marketDigestPrefix+sum
	raw, err := json.Marshal([]github.Asset{file})
	mustCatalog(t, err)
	a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, string(raw)}
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	result, err := a.EnqueueRelease(ctx, dir, picks, &view)
	if !errors.Is(err, downloader.ErrAssetChanged) || len(result.Added) != singleItem ||
		result.Added[firstIndex].Resource.URL != source.URL || len(result.Failed) != singleItem || result.Failed[firstIndex].Name != file.Name {
		t.Fatal(result, err)
	}
	if !slices.Equal(result.Failed, picks[:singleItem]) {
		t.Error(result.Failed)
	}
	// A withdrawal must block both the failed subset and the original batch.
	mustCatalog(t, a.GitHub.WithdrawRelease(ctx, plan.Owner, plan.Repo, plan.RepoID, plan.Tag))
	result, err = a.EnqueueRelease(ctx, dir, result.Failed, &view)
	if !errors.Is(err, github.ErrReleaseWithdrawn) || !slices.Equal(result.Failed, picks[:singleItem]) {
		t.Error(result, err)
	}
	result, err = a.EnqueueRelease(ctx, dir, picks, &view)
	if !errors.Is(err, github.ErrReleaseWithdrawn) || len(result.Added) != emptyCount || result.Skipped != emptyCount || !slices.Equal(result.Failed, picks) {
		t.Fatal(result, err)
	}
}

func TestMarketEnqueueChecksSelectedFilesAgainstNewerTag(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	api := a.GitHub.HTTP.(*marketTransport)
	var r github.Release
	mustCatalog(t, json.Unmarshal([]byte(catalogRelease), &r))
	mustCatalog(t, json.Unmarshal([]byte(catalogAssets), &r.Assets))
	r.Owner, r.Repo, r.Provider = p.Repository.Owner, p.Repository.Name, sourceOfficialAPI
	r.FetchedAt = time.Now().Add(-time.Minute)
	keep := r.Assets[firstIndex]
	extra := keep
	extra.ID++
	extra.Name, extra.URL = testMarketExtra, testMarketEscaped
	r.Assets = append(r.Assets, extra)
	id := p.Repository.NumericID()
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, id, r, emptyString, false))
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	if !plan.Cached || len(plan.Files) != sampleCount2 {
		t.Fatal(plan)
	}
	// A tag lookup observed a removal after the stable head was cached.
	r.FetchedAt, r.Assets = time.Now(), []github.Asset{keep}
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, id, r, r.Tag, false))
	dir := t.TempDir()
	result, err := a.EnqueueCatalog(ctx, plan, []int64{keep.ID, extra.ID}, dir)
	if !errors.Is(err, catalog.ErrChanged) || len(result.Added) != emptyCount || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(result, err)
	}
	result, err = a.EnqueueCatalog(ctx, plan, []int64{keep.ID}, dir)
	mustCatalog(t, err)
	if len(result.Added) != singleItem || result.Added[firstIndex].Resource.AssetID != keep.ID || api.calls != emptyCount {
		t.Fatal(result, api.calls)
	}
}

func useLocalMarketAsset(t testing.TB, a *App, asset github.Asset) string {
	t.Helper()
	ctx := t.Context()
	// Only the selected file is reachable. No metadata lookup is needed.
	body := strings.Repeat(sourceHashChar, int(asset.Size))
	a.Downloads.Shutdown()
	engine, err := downloader.New(ctx, a.Store, fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != asset.URL {
			return nil, network.ErrBudget
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), ContentLength: asset.Size, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	mustCatalog(t, err)
	a.Downloads = engine
	return body
}

func missingMarketReader(t *testing.T, status catalog.Status) *catalogHTTP {
	t.Helper()
	reader := marketReader(t)
	var source catalog.Catalog
	mustCatalog(t, json.Unmarshal(reader.data, &source))
	row := &source.Display[firstIndex]
	row.Status = status
	if status == catalog.Ready {
		for n := range row.Profiles {
			profile := &row.Profiles[n]
			profile.Status, profile.Count, profile.Assets = catalog.NoMatch, emptyCount, []catalog.Sample{}
		}
	} else {
		row.Release, row.Profiles = nil, []catalog.Result{}
	}
	var err error
	reader.data, err = json.Marshal(source)
	mustCatalog(t, err)
	return reader
}

func TestMarketAutoLookup(t *testing.T) {
	for _, status := range []catalog.Status{catalog.NoRelease, catalog.Unavailable, catalog.Ready} {
		t.Run(string(status), func(t *testing.T) {
			a, _, choice := openMarketCase(t, missingMarketReader(t, status))
			api := a.GitHub.HTTP.(*marketTransport)
			if api.calls != emptyCount {
				t.Fatal(api.calls)
			}
			plan, err := a.PreviewMarketDownload(t.Context(), choice)
			mustCatalog(t, err)
			if api.calls != sampleCount3 || plan.Provider != sourceOfficialAPI || len(plan.Files) != singleItem || plan.Cached {
				t.Fatal(api.calls, plan)
			}
			hit, err := a.PreviewMarketDownload(t.Context(), choice)
			mustCatalog(t, err)
			if !hit.Cached || hit.ReleaseID != plan.ReleaseID || api.calls != sampleCount3 {
				t.Fatal(api.calls, hit)
			}
		})
	}
}

func TestMarketAutoLookupConfirmedEmpty(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, missingMarketReader(t, catalog.NoRelease))
	api := marketListAPI(t, previewTestEmpty)
	lookups := emptyCount
	a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, catalogLatestPath) {
			lookups++
		}
		return api.Do(req)
	})
	check := func(want int) {
		t.Helper()
		plan, err := a.PreviewMarketDownload(ctx, choice)
		if !errors.Is(err, github.ErrReleaseWithdrawn) || plan.ReleaseID != unsetID || lookups != want {
			t.Fatal(plan, err, lookups, want)
		}
	}
	check(singleItem)
	check(singleItem)
	mustCatalog(t, a.GitHub.InvalidateReleasePreview(ctx, p.Repository.Owner, p.Repository.Name))
	check(sampleCount2)
	a.GitHub.HTTP = &marketTransport{}
	live, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	hit, err := a.PreviewMarketDownload(ctx, choice)
	if err != nil || !hit.Cached || hit.ReleaseID != live.ReleaseID {
		t.Fatal(hit, err)
	}
}

func TestMarketDownloadWithoutOfficialMetadata(t *testing.T) {
	ctx := t.Context()
	a, _, choice := openMarketCase(t, marketReader(t))
	api := a.GitHub.HTTP.(*marketTransport)
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	asset := plan.Files[firstIndex].Asset
	body := useLocalMarketAsset(t, a, asset)
	result, err := a.EnqueueCatalog(ctx, plan, []int64{asset.ID}, t.TempDir())
	mustCatalog(t, err)
	if len(result.Added) != singleItem || !plan.MarketSnapshot() || api.calls != emptyCount {
		t.Fatal(result, api.calls)
	}
	task := result.Added[firstIndex]
	mustCatalog(t, a.Downloads.RunQueued(ctx, task.ID, nil))
	data, err := os.ReadFile(task.Path)
	mustCatalog(t, err)
	if string(data) != body || a.Downloads.Tasks()[firstIndex].State != downloader.StateCompleted {
		t.Fatal(task)
	}
}

const marketDigestPrefix = "sha256:"

func marketChecksumReader(t *testing.T) (*catalogHTTP, string, string) {
	t.Helper()
	reader := marketReader(t)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(reader.data, &c))
	p, d := c.Packages[firstIndex], c.Display[firstIndex]
	sample := d.Profiles[firstIndex].Assets[firstIndex]
	body := strings.Repeat(sourceHashChar, int(sample.Size))
	sum := catalog.Digest([]byte(body))
	info := catalog.MarketApp{ID: p.ID, Repository: p.Repository, Checked: d.Observed, Release: d.Release,
		Assets: []catalog.Asset{{ID: sample.ID, Name: sample.Name, Size: sample.Size, SHA: sum}}}
	var err error
	reader.icons, err = json.Marshal(catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(reader.data), Icons: []catalog.ProjectIcon{}, Apps: []catalog.MarketApp{info}})
	mustCatalog(t, err)
	return reader, body, sum
}

func TestMarketProfilePreservesSelectionChecks(t *testing.T) {
	reader, _, sum := marketChecksumReader(t)
	a, pkg, choice := openMarketCase(t, reader)
	choice.Profile = pkg.Profiles[firstIndex].ID
	original, err := a.PreviewMarketDownload(t.Context(), choice)
	mustCatalog(t, err)
	manual, err := original.WithMarketProfile(pkg, emptyString)
	mustCatalog(t, err)
	if manual.Choice.Profile != emptyString || manual.Origin.Profile != emptyString || manual.Origin.Group != emptyString ||
		manual.Result.ID != emptyString || len(manual.Files[firstIndex].Rules) != emptyCount || manual.Files[firstIndex].Expected != sum {
		t.Fatal(manual)
	}
	if original.fingerprint() != original.seal || len(original.Files[firstIndex].Rules) != singleItem {
		t.Fatal(original)
	}
	changed := pkg
	changed.Name += nextHashChar
	if _, err := manual.WithMarketProfile(changed, choice.Profile); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
	manual.Files[firstIndex].Expected = emptyString
	if _, err := manual.WithMarketProfile(pkg, choice.Profile); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
}

func TestMarketDigestAcrossRefresh(t *testing.T) {
	for _, official := range []bool{true, false} {
		for _, valid := range []bool{true, false} {
			ctx := t.Context()
			reader, body, sum := marketChecksumReader(t)
			if official {
				reader.icons = nil
			}
			a, _, choice := openMarketCase(t, reader)
			old, err := a.PreviewMarketDownload(ctx, choice)
			mustCatalog(t, err)
			file := old.Files[firstIndex]
			if !old.MarketSnapshot() || (file.Expected == emptyString) != official {
				t.Fatal(file)
			}
			asset := file.Asset
			asset.State = marketUploaded
			if official {
				asset.Digest = marketDigestPrefix + sum
			}
			raw, err := json.Marshal([]github.Asset{asset})
			mustCatalog(t, err)
			a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, string(raw)}
			live, err := a.PreviewCatalogDownload(ctx, choice)
			mustCatalog(t, err)
			api := &marketTransport{}
			a.GitHub.HTTP = api
			cached, err := a.PreviewMarketDownload(ctx, choice)
			mustCatalog(t, err)
			if !cached.Cached || live.seal != cached.seal || !official && live.Files[firstIndex].Expected != sum {
				t.Fatal(official, live.Files, cached.Files)
			}
			// The user may still have an old snapshot open when another
			// entry point saves the official digest.
			plan := live
			if official {
				plan = old
			}
			if !valid {
				body = strings.Repeat(nextHashChar, len(body))
			}
			a.Downloads.Shutdown()
			a.Downloads, err = downloader.New(ctx, a.Store, fakeAPI(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != asset.URL {
					return nil, network.ErrBudget
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), ContentLength: asset.Size, Body: io.NopCloser(strings.NewReader(body))}, nil
			}))
			mustCatalog(t, err)
			result, err := a.EnqueueCatalog(ctx, plan, []int64{asset.ID}, t.TempDir())
			mustCatalog(t, err)
			if len(result.Added) != singleItem || api.calls != emptyCount {
				t.Fatal(result, api.calls)
			}
			task := result.Added[firstIndex]
			if official && (task.Resource.SHA256 != sum || task.Resource.DigestSource != sourceOfficialAPI) ||
				!official && (task.ExpectedSHA256 != sum || task.Resource.SHA256 != emptyString) {
				t.Error(official, task)
			}
			err = a.Downloads.RunQueued(ctx, task.ID, nil)
			end := a.Downloads.Tasks()[firstIndex]
			data, readErr := os.ReadFile(task.Path)
			if !valid {
				if err == nil || end.State != downloader.StateFailed || !os.IsNotExist(readErr) {
					t.Error(official, end, err, readErr)
				}
			} else if err != nil || readErr != nil || string(data) != body || end.Verified() != official || end.CatalogVerified() == official {
				t.Error(official, end, err, readErr)
			}
		}
	}
}

func TestMarketSnapshotDigestIdentity(t *testing.T) {
	ctx := t.Context()
	reader, _, sum := marketChecksumReader(t)
	a, _, choice := openMarketCase(t, reader)
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	asset := plan.Files[firstIndex].Asset
	asset.State = marketUploaded
	refresh := func(file github.Asset) (CatalogPlan, error) {
		raw, err := json.Marshal([]github.Asset{file})
		mustCatalog(t, err)
		a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, string(raw)}
		return a.PreviewCatalogDownload(ctx, choice)
	}
	other := asset
	other.Digest = replacementDigest
	if _, err := refresh(other); !errors.Is(err, catalog.ErrChanged) {
		t.Error(err)
	}
	if _, err := a.PreviewMarketDownload(ctx, choice); !errors.Is(err, catalog.ErrChanged) {
		t.Error(err)
	}
	if _, err := a.EnqueueCatalog(ctx, plan, []int64{asset.ID}, t.TempDir()); !errors.Is(err, catalog.ErrChanged) || len(a.Downloads.Tasks()) != emptyCount {
		t.Error(err)
	}
	for _, change := range []func(*github.Asset){
		func(f *github.Asset) { f.ID++ },
		func(f *github.Asset) { f.Size++ },
		func(f *github.Asset) { f.Name, f.URL = testMarketExtra, testMarketEscaped },
	} {
		next := asset
		change(&next)
		got, err := refresh(next)
		mustCatalog(t, err)
		if got.Files[firstIndex].Expected != emptyString {
			t.Error(sum, next, got.Files)
		}
	}
}

func TestMarketResumeAfterBackgroundCheck(t *testing.T) {
	for _, hasDigest := range []bool{false, true} {
		ctx := t.Context()
		reader, _, sum := marketChecksumReader(t)
		if !hasDigest {
			reader.icons = nil
		}
		a, _, choice := openMarketCase(t, reader)
		old, err := a.PreviewMarketDownload(ctx, choice)
		mustCatalog(t, err)
		file := old.Files[firstIndex].Asset
		dir := t.TempDir()
		result, err := a.EnqueueCatalog(ctx, old, []int64{file.ID}, dir)
		mustCatalog(t, err)
		task := result.Added[firstIndex]
		// Reopen the queue to verify persisted constraints, not just the UI copy.
		a.Downloads.Shutdown()
		api := a.GitHub.HTTP.(*marketTransport)
		a.Downloads, err = downloader.New(ctx, a.Store, api)
		mustCatalog(t, err)
		view, err := a.MarketView(ctx, MarketCached)
		mustCatalog(t, err)
		pick := downloader.Selection{Resource: ReleaseResource(old.RepoID, old.release(), file), Name: file.Name}
		checkResume := func(want error) {
			t.Helper()
			if err := a.CheckMarketResume(ctx, old, file.ID, task.ID); !errors.Is(err, want) {
				t.Fatal(hasDigest, err, want)
			}
			if err := a.CheckSnapshotResume(ctx, &view, pick, task.ID); !errors.Is(err, want) {
				t.Fatal(hasDigest, err, want)
			}
		}
		checkResume(nil)
		r := old.release()
		r.Provider, r.PublishedAt, r.FetchedAt = sourceOfficialAPI, old.PublishedAt, time.Now()
		file.State, file.Digest = marketUploaded, marketDigestPrefix+sum
		r.Assets = []github.Asset{file}
		mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, old.RepoID, r, r.Tag, false))
		if hasDigest {
			checkResume(nil)
		} else {
			checkResume(downloader.ErrAssetChanged)
		}
		r.FetchedAt, r.Assets[firstIndex].Digest = time.Now(), replacementDigest
		mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, old.RepoID, r, r.Tag, false))
		if hasDigest {
			checkResume(catalog.ErrChanged)
		} else {
			checkResume(downloader.ErrAssetChanged)
		}
		saved := a.Downloads.Tasks()[firstIndex]
		if api.calls != emptyCount || saved.State != downloader.StatePaused || saved.Resource != task.Resource || saved.ExpectedSHA256 != task.ExpectedSHA256 {
			t.Fatal(api.calls, saved)
		}
	}
}

func marketListAPI(t *testing.T, list string) fakeAPI {
	t.Helper()
	return func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(req.URL.Path, catalogTestRepo):
			return (&marketTransport{}).Do(req)
		case strings.HasSuffix(req.URL.Path, catalogLatestPath):
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: http.NoBody}, nil
		case strings.HasSuffix(req.URL.Path, marketCacheListPath):
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(list))}, nil
		default:
			t.Fatal(req.URL)
			return nil, github.ErrSubscriptionPage
		}
	}
}

func searchMissingStable(t *testing.T, a *App, p catalog.Package, list string) *SearchSelection {
	t.Helper()
	ctx, repo := t.Context(), p.Repository
	a.GitHub.HTTP = marketListAPI(t, list)
	s, err := a.SelectRepository(ctx, repo.Owner, repo.Name, repo.NumericID())
	mustCatalog(t, err)
	var status *network.StatusError
	if _, err = s.Release(ctx, emptyString, false); !errors.As(err, &status) || status.Status != http.StatusNotFound {
		t.Fatal(s, err)
	}
	return s
}

const marketPreviewOnly = `[{"id":234568,"tag_name":"v2-beta","prerelease":true,"published_at":"2026-12-15T10:00:00Z"}]`

func TestSearchMissingStableRevokesSnapshotOnlyPlan(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	s := searchMissingStable(t, a, p, marketPreviewOnly)
	list, err := s.Menu(ctx, sampleCount1, github.ReleasesPageSize)
	if err != nil || len(list.Items) != singleItem || !list.Items[firstIndex].Prerelease {
		t.Fatal(list, err)
	}
	if _, err := a.PreviewMarketDownload(ctx, choice); !errors.Is(err, github.ErrReleaseWithdrawn) {
		t.Error(err)
	}
	result, err := a.EnqueueCatalog(ctx, plan, []int64{plan.Files[firstIndex].Asset.ID}, t.TempDir())
	if !errors.Is(err, github.ErrReleaseWithdrawn) || len(result.Added) != emptyCount {
		t.Fatal(result, err)
	}
}

func TestSearchEmptyListRevokesMarketPlans(t *testing.T) {
	checkEmptyListRevokesMarketPlans(t, false)
}

func TestRepositoryMenuEmptyListRevokesMarketPlans(t *testing.T) {
	checkEmptyListRevokesMarketPlans(t, true)
}

func checkEmptyListRevokesMarketPlans(t *testing.T, libraryMenu bool) {
	t.Helper()
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	repo := p.Repository
	id := repo.NumericID()
	var old github.Release
	mustCatalog(t, json.Unmarshal([]byte(catalogRelease), &old))
	old.Owner, old.Repo, old.Provider = repo.Owner, repo.Name, sourceOfficialAPI
	old.FetchedAt = time.Now().Add(-time.Minute)
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, id, old, emptyString, true))
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, id, old, old.Tag, false))
	if libraryMenu {
		a.GitHub.HTTP = marketListAPI(t, previewTestEmpty)
		_, err = a.MenuReleases(ctx, repo.Owner, repo.Name, id, sampleCount1, github.ReleasesPageSize)
	} else {
		s := searchMissingStable(t, a, p, previewTestEmpty)
		if _, ok := a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, id, emptyString, true); !ok {
			t.Fatal(old)
		}
		_, err = s.Menu(ctx, sampleCount1, github.ReleasesPageSize)
	}
	mustCatalog(t, err)
	reopened := &github.Client{Store: a.Store, HTTP: a.GitHub.HTTP}
	hit, err := reopened.SelectRepository(ctx, repo.Owner, repo.Name, id)
	if err != nil || !hit.CachedEmpty {
		t.Fatal(hit, err)
	}
	for _, tag := range []string{emptyString, old.Tag} {
		if r, ok := reopened.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, id, tag, true); ok {
			t.Error(r)
		}
	}
	if _, err := a.PreviewMarketDownload(ctx, choice); !errors.Is(err, github.ErrReleaseWithdrawn) {
		t.Error(err)
	}
	rejectOldPlan := func() {
		t.Helper()
		result, err := a.EnqueueCatalog(ctx, plan, []int64{plan.Files[firstIndex].Asset.ID}, t.TempDir())
		if !errors.Is(err, github.ErrReleaseWithdrawn) || len(result.Added) != emptyCount {
			t.Fatal(result, err)
		}
	}
	rejectOldPlan()
	// The parent is public. A new release ends the empty state without
	// restoring anything observed before the complete empty list.
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	old.FetchedAt = time.Now()
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, id, old, old.Tag, false))
	if _, ok := reopened.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, id, old.Tag, false); !ok {
		t.Fatal(old)
	}
	rejectOldPlan()
}

func TestSearchIdentityConflictBlocksMarketBookmark(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	repo := p.Repository
	id := repo.NumericID()
	a.GitHub.HTTP = &interactiveHTTP{parent: strings.ReplaceAll(catalogParent, catalogParentKey, catalogReplacement)}
	if _, err := a.SelectRepository(ctx, repo.Owner, repo.Name, id); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	// A successful lookup of the replacement must not rehabilitate the old ID.
	_, err := a.SelectRepository(ctx, repo.Owner, repo.Name, unsetID)
	mustCatalog(t, err)
	a.GitHub = &github.Client{Store: a.Store, HTTP: &marketTransport{}}
	if err := a.AddMarketApp(ctx, choice); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	if entries, err := a.Store.Library(ctx); err != nil || len(entries) != emptyCount {
		t.Fatal(entries, err)
	}
	_, err = a.SelectRepository(ctx, repo.Owner, repo.Name, id)
	mustCatalog(t, err)
	mustCatalog(t, a.AddMarketApp(ctx, choice))
}

func TestMarketRefreshResolvesSearchConflictWithoutRestoringOldPlans(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	repo := p.Repository
	old, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: http.NoBody}, nil
	})
	if _, err := a.SelectRepository(ctx, strings.ToUpper(repo.Owner), repo.Name, repo.NumericID()); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	if err := a.AddMarketApp(ctx, choice); !errors.Is(err, github.ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	a.GitHub.HTTP = &marketTransport{}
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	result, err := a.EnqueueCatalog(ctx, old, []int64{old.Files[firstIndex].Asset.ID}, t.TempDir())
	if !errors.Is(err, github.ErrSubscriptionIdentity) || len(result.Added) != emptyCount {
		t.Fatal(result, err)
	}
}

func TestMarketRefreshRevokesPlans(t *testing.T) {
	for _, code := range []int{http.StatusMovedPermanently, http.StatusPermanentRedirect, http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			ctx := t.Context()
			a, p, choice := openMarketCase(t, marketReader(t))
			snapshot, err := a.PreviewMarketDownload(ctx, choice)
			mustCatalog(t, err)
			live, err := a.PreviewCatalogDownload(ctx, choice)
			mustCatalog(t, err)
			moved := code == http.StatusMovedPermanently || code == http.StatusPermanentRedirect
			a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
				if !moved && strings.HasSuffix(req.URL.Path, catalogTestRepo) {
					return (&marketTransport{}).Do(req)
				}
				return &http.Response{StatusCode: code, Header: make(http.Header), Body: http.NoBody}, nil
			})
			_, err = a.PreviewCatalogDownload(ctx, choice)
			if err == nil || moved && !errors.Is(err, github.ErrSubscriptionIdentity) ||
				code == http.StatusNotFound && !errors.Is(err, github.ErrReleaseWithdrawn) {
				t.Error(code, err)
			}
			repo := p.Repository
			reopened := &github.Client{Store: a.Store}
			if r, ok := reopened.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), emptyString, false); ok {
				t.Fatal(code, r.Tag)
			}
			if plan, err := a.PreviewMarketDownload(ctx, choice); err == nil || plan.ReleaseID != unsetID {
				t.Fatal(code, plan, err)
			}
			for _, plan := range []CatalogPlan{live, snapshot} {
				result, err := a.EnqueueCatalog(ctx, plan, []int64{plan.Files[firstIndex].Asset.ID}, t.TempDir())
				if err == nil || len(result.Added) != emptyCount {
					t.Fatal(code, plan.Provider, result, err)
				}
			}
			a.GitHub.HTTP = &marketTransport{}
			_, err = a.PreviewCatalogDownload(ctx, choice)
			mustCatalog(t, err)
			if hit, err := a.PreviewMarketDownload(ctx, choice); err != nil || !hit.Cached || hit.ReleaseID != live.ReleaseID {
				t.Fatal(code, hit, err)
			}
		})
	}
}

func TestMarketForbiddenWithRetryKeepsRelease(t *testing.T) {
	ctx := t.Context()
	a, _, choice := openMarketCase(t, marketReader(t))
	live, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, catalogTestRepo) {
			return (&marketTransport{}).Do(req)
		}
		header := make(http.Header)
		header.Set(previewTestRetry, previewTestWait)
		return &http.Response{StatusCode: http.StatusForbidden, Header: header, Body: http.NoBody}, nil
	})
	plan, err := a.PreviewCatalogDownload(ctx, choice)
	if !errors.Is(err, network.ErrBudget) || !plan.Cached || plan.seal != live.seal {
		t.Fatal(plan, err)
	}
}

func TestMarketExpiredRelease(t *testing.T) {
	ctx := t.Context()
	a, p, c := openMarketCase(t, marketReader(t))
	var r github.Release
	mustCatalog(t, json.Unmarshal([]byte(catalogRelease), &r))
	mustCatalog(t, json.Unmarshal([]byte(catalogAssets), &r.Assets))
	r.Owner, r.Repo, r.Provider = p.Repository.Owner, p.Repository.Name, sourceOfficialAPI
	r.FetchedAt = time.Now().Add(-github.ReleaseCacheTTL - time.Minute)
	id := p.Repository.NumericID()
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, id, r, emptyString, false))
	calls := emptyCount
	var failure error
	a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, failure
	})
	for _, failure = range []error{context.DeadlineExceeded, network.ErrBudget} {
		before := calls
		hit, err := a.PreviewMarketDownload(ctx, c)
		if !errors.Is(err, failure) || !hit.Cached || !hit.CheckedAt.Equal(r.FetchedAt) ||
			len(hit.Files) != singleItem || hit.Files[firstIndex].Asset != r.Assets[firstIndex] || calls != before+singleItem {
			t.Fatal(hit, err, calls)
		}
	}
	failure = context.Canceled
	if hit, err := a.PreviewMarketDownload(ctx, c); !errors.Is(err, failure) || hit.ReleaseID != unsetID {
		t.Fatal(hit, err)
	}
	// A well-formed response without release metadata is not a transport error.
	a.GitHub.HTTP = &interactiveHTTP{parent: catalogParent, release: catalogParent}
	if hit, err := a.PreviewMarketDownload(ctx, c); !errors.Is(err, github.ErrSubscriptionPage) || hit.ReleaseID != unsetID {
		t.Fatal(hit, err)
	}
	a.GitHub.HTTP = &marketTransport{}
	fresh, err := a.PreviewMarketDownload(ctx, c)
	mustCatalog(t, err)
	if fresh.Cached || fresh.MarketSnapshot() || !fresh.CheckedAt.After(r.FetchedAt) {
		t.Fatal(fresh)
	}
}

func TestMarketRejectsUnusableCachedFiles(t *testing.T) {
	var r github.Release
	mustCatalog(t, json.Unmarshal([]byte(catalogRelease), &r))
	mustCatalog(t, json.Unmarshal([]byte(catalogAssets), &r.Assets))
	original := r.Assets[firstIndex]
	invalid, renamed, pending := original, original, original
	invalid.ID, renamed.Name, pending.State = unsetID, testReleaseZip, emptyString
	for _, files := range [][]github.Asset{{invalid}, {renamed}, {pending}, {original, original}} {
		r.Assets = files
		if validatedMarketAssets(r) != nil {
			t.Fatal(files)
		}
	}
}

const (
	marketCacheRelease  = `{"id":234567,"tag_name":"v1.2.3","body":"Notes","published_at":"2026-12-14T10:00:00Z"}`
	marketCacheList     = "[" + marketCacheRelease + "]"
	marketCacheListPath = "/releases"
	marketCacheNotes    = "Notes"
)

func TestMarketReleasePolicy(t *testing.T) {
	for _, pinned := range []bool{false, true} {
		ctx := t.Context()
		reader := marketReader(t)
		var cat catalog.Catalog
		var assets []github.Asset
		mustCatalog(t, json.Unmarshal(reader.data, &cat))
		mustCatalog(t, json.Unmarshal([]byte(catalogAssets), &assets))
		d, p := &cat.Display[firstIndex], &cat.Packages[firstIndex]
		f := assets[firstIndex]
		p.Policy.Channel = catalog.Mixed
		tag := emptyString
		if pinned {
			sample := &d.Profiles[firstIndex].Assets[firstIndex]
			sample.Name, sample.Size = f.Name, f.Size
			tag = d.Release.Tag
			lock := catalog.Asset{ID: sample.ID, Name: sample.Name, Size: sample.Size}
			p.Policy = catalog.Policy{Mode: catalog.Pinned, ID: d.Release.ID, Tag: tag, Locked: []catalog.Asset{lock}}
		}
		var err error
		reader.data, err = json.Marshal(cat)
		mustCatalog(t, err)
		a, _, c := openMarketCase(t, reader)
		extra := f
		extra.ID++
		extra.Name, extra.URL = testMarketExtra, testMarketEscaped
		files, err := json.Marshal(append(assets, extra))
		mustCatalog(t, err)
		a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			body := marketCacheRelease
			switch {
			case strings.HasSuffix(req.URL.Path, catalogTestRepo):
				body = catalogParent
			case strings.HasSuffix(req.URL.Path, marketCacheListPath):
				body = marketCacheList
			case strings.HasSuffix(req.URL.Path, catalogAssetTail):
				body = string(files)
			}
			return &http.Response{Request: req, Header: make(http.Header), StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		plan, err := a.PreviewCatalogDownload(ctx, c)
		mustCatalog(t, err)
		repo := p.Repository
		read := func(tag string, mixed bool) (github.Release, bool) {
			return a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag, mixed)
		}
		if r, ok := read(emptyString, false); ok {
			t.Fatal(r)
		}
		r, ok := read(tag, !pinned)
		if !ok || len(r.Assets) != sampleCount2 || r.Body != marketCacheNotes || pinned && len(plan.Files) != singleItem {
			t.Fatal(r, plan)
		}
		hit, err := a.PreviewMarketDownload(ctx, c)
		mustCatalog(t, err)
		if !hit.Cached || hit.seal != plan.seal {
			t.Fatal(hit)
		}
		a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, catalogTestRepo) {
				return (&marketTransport{}).Do(req)
			}
			if pinned {
				return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(previewTestEmpty))}, nil
		})
		if _, err := a.PreviewCatalogDownload(ctx, c); !errors.Is(err, github.ErrReleaseWithdrawn) {
			t.Fatal(pinned, err)
		}
		if r, ok := read(tag, !pinned); ok {
			t.Fatal(pinned, r)
		}
	}
}

func TestLibrarySnapshotChecksOfficialTag(t *testing.T) {
	ctx := t.Context()
	reader, _, sum := marketChecksumReader(t)
	a, p, choice := openMarketCase(t, reader)
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	snapshot, err := marketSnapshotRelease(view.Items[firstIndex])
	mustCatalog(t, err)
	id := p.Repository.NumericID()
	official := snapshot
	official.Provider = sourceOfficialAPI
	file := snapshot.Assets[firstIndex]
	file.State, file.Digest, file.CatalogSHA256 = marketUploaded, marketDigestPrefix+sum, emptyString
	check := func(r github.Release, asset github.Asset, want bool) {
		t.Helper()
		r.Assets = []github.Asset{asset}
		mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, id, r, r.Tag, false))
		cards, err := a.Library.Cards(ctx, a.Preferences().Library)
		mustCatalog(t, err)
		state := cards[firstIndex].State
		mustCatalog(t, a.ShareMarketSnapshots(ctx, &view, cards, false))
		card := cards[firstIndex]
		if (card.Snapshot != nil) != want || card.Latest.Tag != emptyString || !card.Checked.IsZero() || !want && card.State != state {
			t.Error(want, r.Tag, r.ID, asset.ID, asset.Digest, card)
		}
		if card.Snapshot != nil && (card.Snapshot.Provider != MarketSnapshotProvider || card.Snapshot.Assets[firstIndex].SHA256() != emptyString) {
			t.Fatal(card.Snapshot)
		}
	}
	replaced := file
	replaced.ID++
	official.FetchedAt = snapshot.FetchedAt.Add(-time.Minute)
	check(official, replaced, true)
	official.FetchedAt = time.Now().Add(-time.Minute)
	check(official, file, true)
	official.FetchedAt = time.Now()
	check(official, replaced, false)
	conflict := file
	conflict.Digest = replacementDigest
	official.FetchedAt = time.Now()
	check(official, conflict, false)
	official.ID++
	official.FetchedAt = time.Now()
	check(official, file, false)
}

func TestDownloadSharesMarketSnapshotWithoutConfirmingLatest(t *testing.T) {
	ctx := t.Context()
	reader, _, sum := marketChecksumReader(t)
	a, p, choice := openMarketCase(t, reader)
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	repo := p.Repository
	id := repo.NumericID()
	file := plan.Files[firstIndex].Asset
	mustCatalog(t, a.Library.Record(ctx, downloader.Task{
		ID: sampleTask, State: downloader.StateCompleted, CompletedAt: time.Now(), Path: file.Name,
		Resource: downloader.Resource{RepositoryID: id, ReleaseID: plan.ReleaseID, AssetID: file.ID, Tag: plan.Tag, URL: file.URL},
	}))
	read := func(mixed bool) library.Card {
		t.Helper()
		policy := a.Preferences().Library
		policy.IncludePrereleases = mixed
		cards, err := a.Library.Cards(ctx, policy)
		mustCatalog(t, err)
		if len(cards) != singleItem {
			t.Fatal(cards)
		}
		mustCatalog(t, a.ShareMarketSnapshots(ctx, &view, cards, mixed))
		return cards[firstIndex]
	}
	card := read(false)
	r := card.DisplayRelease()
	if r.Provider != MarketSnapshotProvider || r.Tag != plan.Tag || r.ID != plan.ReleaseID || !r.PublishedAt.Equal(plan.PublishedAt) ||
		len(r.Assets) != len(plan.Files) || r.Assets[firstIndex].Name != file.Name || r.Assets[firstIndex].Digest != emptyString ||
		r.Assets[firstIndex].CatalogSHA256 != sum || plan.Files[firstIndex].Expected != sum ||
		card.State != menuDownloadedState || card.Latest.Tag != emptyString || !card.Checked.IsZero() || card.Last().Tag != plan.Tag ||
		read(true).Snapshot != nil {
		t.Fatal(card, r)
	}
	// Sharing only changes the observed cards, never the scheduler's input.
	policy := a.Preferences().Library
	cards, err := a.Library.Cards(ctx, policy)
	mustCatalog(t, err)
	other := &cards[firstIndex]
	if other.State == menuDownloadedState || other.Snapshot != nil {
		t.Fatal(other)
	}
	// A reused tag cannot turn a different release into a matching download.
	other.History[firstIndex].ReleaseID++
	mustCatalog(t, a.ShareMarketSnapshots(ctx, &view, cards, false))
	if other.State == menuDownloadedState || other.State != policy.Version(r, other.History) {
		t.Fatal(other)
	}
	other.History[firstIndex].Tag = menuOlderTag
	mustCatalog(t, a.ShareMarketSnapshots(ctx, &view, cards, false))
	if updates := (library.Filter{Updates: true}).Apply(cards); len(updates) != singleItem || !other.Checked.IsZero() {
		t.Fatal(other)
	}
	if _, ok := a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, id, emptyString, false); ok || a.GitHub.HTTP.(*marketTransport).calls != emptyCount {
		t.Fatal(r)
	}
	item := &view.Items[firstIndex]
	assets := item.Market.Assets
	item.Market.Assets = nil
	other.History[firstIndex] = card.Last()
	other.History[firstIndex].AssetID++
	mustCatalog(t, a.ShareMarketSnapshots(ctx, &view, cards, false))
	if other.State != menuDownloadedState || len(other.Snapshot.Assets) == emptyCount {
		t.Fatal(other)
	}
	item.Market.Assets = assets
	item.assetConflict = true
	if read(false).Snapshot != nil {
		t.Fatal(item.Package.ID)
	}
	item.assetConflict = false
	item.Package.Policy.Mode = catalog.Pinned
	if read(false).Snapshot != nil {
		t.Fatal(item.Package.ID)
	}
	item.Package = p
	live, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	if got := read(false); got.Snapshot != nil || got.Latest.ID != live.ReleaseID || !got.Checked.Equal(live.CheckedAt) {
		t.Fatal(got)
	}
	mustCatalog(t, a.GitHub.WithdrawRelease(ctx, repo.Owner, repo.Name, id, emptyString))
	if got := read(false); got.DisplayRelease().Tag != emptyString {
		t.Fatal(got)
	}
}

func TestMarketDownloadBookmarkBeforeCompletion(t *testing.T) {
	ctx := t.Context()
	a, _, choice := openMarketCase(t, marketReader(t))
	local := bookmarkCategory(t, a, submitNetworkName)
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	ids := []int64{plan.Files[firstIndex].Asset.ID}
	useLocalMarketAsset(t, a, plan.Files[firstIndex].Asset)
	dialog, cancel := context.WithCancel(ctx)
	defer cancel()
	dir := t.TempDir()
	result, err := a.EnqueueMarket(dialog, plan, ids, dir, true)
	cancel()
	mustCatalog(t, err)
	mustCatalog(t, result.BookmarkErr)
	if len(result.Added) != singleItem {
		t.Fatal(result)
	}
	task := result.Added[firstIndex]
	entries, err := a.Store.Library(ctx)
	mustCatalog(t, err)
	if len(entries) != singleItem || entries[firstIndex].CategoryID != local.ID {
		t.Fatal(entries)
	}
	mustCatalog(t, a.Downloads.RunQueued(ctx, task.ID, nil))
	mustCatalog(t, a.FinishDownload(ctx, task.ID))
	cards, err := a.Library.Cards(ctx, a.Preferences().Library)
	mustCatalog(t, err)
	if len(cards) != singleItem || cards[firstIndex].CategoryID != local.ID || len(cards[firstIndex].History) != singleItem {
		t.Fatal(local.ID, cards)
	}
}

func TestMarketDownloadBookmarkRequiresAdmission(t *testing.T) {
	ctx := t.Context()
	a, _, choice := openMarketCase(t, marketReader(t))
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	ids := []int64{plan.Files[firstIndex].Asset.ID}
	dir := t.TempDir()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if result, err := a.EnqueueMarket(canceled, plan, ids, dir, true); err == nil || len(result.Added) != emptyCount {
		t.Fatal(result, err)
	}
	first, err := a.EnqueueMarket(ctx, plan, ids, dir, false)
	mustCatalog(t, err)
	again, err := a.EnqueueMarket(ctx, plan, ids, dir, true)
	mustCatalog(t, err)
	entries, err := a.Store.Library(ctx)
	mustCatalog(t, err)
	if len(first.Added) != singleItem || again.Skipped != singleItem || len(entries) != emptyCount {
		t.Fatal(first, again, entries)
	}
}

func BenchmarkMarketDownloadBookmark(b *testing.B) {
	a, _, choice := openMarketCase(b, marketReader(b))
	ctx, dir := b.Context(), b.TempDir()
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(b, err)
	asset := plan.Files[firstIndex].Asset
	useLocalMarketAsset(b, a, asset)
	ids := []int64{asset.ID}
	b.ReportAllocs()
	for b.Loop() {
		result, err := a.EnqueueMarket(ctx, plan, ids, dir, true)
		if err != nil || result.BookmarkErr != nil || len(result.Added) != singleItem {
			b.Fatal(result, err)
		}
		b.StopTimer()
		task := result.Added[firstIndex]
		mustCatalog(b, a.Downloads.RunQueued(ctx, task.ID, nil))
		mustCatalog(b, a.ClearCompleted(ctx))
		mustCatalog(b, os.Remove(task.Path))
		entries, err := a.Store.Library(ctx)
		mustCatalog(b, err)
		mustCatalog(b, a.Store.RemoveEntry(ctx, entries[firstIndex].ID))
		b.StartTimer()
	}
}
