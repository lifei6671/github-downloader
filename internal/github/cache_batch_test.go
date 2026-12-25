package github

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestBatchReadsMatchSingleReleaseRules(t *testing.T) {
	ctx := t.Context()
	c := &Client{Store: openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename))}
	defer c.Store.Close()
	first := SearchResult{ID: sampleID1, Owner: filterTestOwner, Repo: searchFixtureTerm}
	second := SearchResult{ID: sampleID2, Owner: filterTestOther, Repo: searchFixtureTerm}
	path := first.Owner + slash + first.Repo
	entries := []store.Entry{{RepositoryID: first.ID, Repo: path}, {RepositoryID: second.ID, Repo: second.Owner + slash + second.Repo}, {Repo: path}}
	items := []SearchResult{first, second}
	account := auth.Snapshot{Active: true, ID: sampleID3}
	now := time.Now().UTC().Add(-time.Minute)
	put := func(k string, v any) {
		t.Helper()
		if err := c.Store.Put(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	check := func() {
		t.Helper()
		for _, mixed := range []bool{false, true} {
			got := c.CachedLibraryReleases(ctx, entries, mixed)
			for i, e := range entries {
				owner, repo, _ := strings.Cut(e.Repo, slash)
				tracked, _ := c.CachedTrackedLatest(ctx, owner, repo, e.RepositoryID, mixed)
				verified, found := c.CachedRepositoryRelease(ctx, owner, repo, e.RepositoryID, emptyString, mixed)
				if !reflect.DeepEqual(got[i], ReleaseHeads{tracked, verified, found}) {
					t.Fatal(i, mixed, got[i], tracked, verified)
				}
			}
		}
		for _, a := range []auth.Snapshot{{}, account} {
			hits := c.CachedSearchPresences(ctx, items, a)
			for i, item := range items {
				state, fresh := c.CachedSearchPresence(ctx, item, a)
				if hits[i] != (CachedPresence{state, fresh}) {
					t.Fatal(i, hits[i], state, fresh)
				}
			}
		}
	}
	r := Release{ID: first.ID, Owner: first.Owner, Repo: first.Repo, Tag: testV1, Provider: sourceOfficialAPI, FetchedAt: now, PublishedAt: now.Add(-time.Hour)}
	q := Query{Owner: first.Owner, Repo: first.Repo}
	put(releaseKey(q), r)
	q.includePrereleases = true
	put(normalizedReleaseKey(q, mixedReleaseCachePrefix, legacyTrackingPageSize), r)
	put(releaseKey(repositoryQuery(r.Owner, r.Repo, first.ID, emptyString, false)), r)
	put(presenceKey(second, presenceScope(account)), presenceRecord{ReleaseWithAssets, now})
	check()
	if hits := c.CachedSearchPresences(ctx, items, account); hits[firstIndex].State != HasRelease || hits[secondIndex].State != ReleaseWithAssets {
		t.Fatal(hits)
	}
	if err := c.WithdrawRelease(ctx, r.Owner, r.Repo, first.ID, r.Tag); err != nil {
		t.Fatal(err)
	}
	check()
	if got := c.CachedSearchPresences(ctx, items, account); got[firstIndex].State != PresenceUnknown {
		t.Fatal(got)
	}
	put(presenceKey(second, verifiedPresence), presenceRecord{NoReleases, now.Add(-assetPresenceTTL)})
	put(parentConflictKey(second.Owner, second.Repo, second.ID), true)
	if err := c.Store.BindReleaseCache(ctx, path, second.ID); err != nil {
		t.Fatal(err)
	}
	check()
	if err := c.Store.BindReleaseCache(ctx, path, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.InvalidateRepositoryRelease(ctx, first.Owner, first.Repo, first.ID); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestBatchPathMenuDetailAndRevocation(t *testing.T) {
	ctx := t.Context()
	db := openFilterStore(t, filepath.Join(t.TempDir(), databaseFilename))
	defer db.Close()
	item := SearchResult{Owner: filterTestOwner, Repo: searchFixtureTerm}
	path := item.Owner + slash + item.Repo
	now := time.Now().UTC().Add(-time.Minute)
	head := Release{ID: sampleID1, Owner: item.Owner, Repo: item.Repo, Tag: testV1, Provider: sourceOfficialAPI, Prerelease: true, PublishedAt: now.Add(-time.Hour), FetchedAt: now}
	page := ReleaseListPage{Items: []Release{head}, Number: previewFirstPage, Size: ReleasesPageSize, FetchedAt: now}
	for _, bound := range []int64{unsetID, sampleID2} {
		q := Query{Owner: item.Owner, Repo: item.Repo, Tag: head.Tag}
		if bound != unsetID {
			if err := db.BindReleaseCache(ctx, path, bound); err != nil {
				t.Fatal(err)
			}
			q.cachePrefix = repositoryPrefix(bound)
		}
		if err := db.Put(ctx, q.menuPageKey(), page); err != nil {
			t.Fatal(err)
		}
		if err := db.Put(ctx, releaseKey(q), head); err != nil {
			t.Fatal(err)
		}
		batch := Client{Store: db, snapshot: make(store.Settings)}
		if !batch.prefetchHeads(ctx, []SearchResult{item}, true, true) {
			t.Fatal(item)
		}
		if _, ok := batch.snapshot[releaseKey(q)]; !ok {
			t.Fatal(q)
		}
		if got, ok := batch.CachedLatest(ctx, item.Owner, item.Repo, true); !ok || got.ID != head.ID || !got.Prerelease {
			t.Fatal(got)
		}
		if bound == unsetID {
			continue
		}
		key := q.cachePrefix + releaseRevocationPrefix + previewPath(item.Owner, item.Repo) + slash + pathTags + head.Tag
		if _, ok := batch.snapshot[key]; !ok {
			t.Fatal(key)
		}
		if err := db.Put(ctx, key, now.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		if got := batch.CachedLibraryReleases(ctx, []store.Entry{{Repo: path}}, true); got[firstIndex].Tracked.ID != unsetID {
			t.Fatal(got)
		}
	}
}
