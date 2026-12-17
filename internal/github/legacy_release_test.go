package github

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	legacyMixedKey   = "release/https://api.github.com/repos/a/b/releases?per_page=5&page=1"
	previousMixedKey = "release/mixed-first/https://api.github.com/repos/a/b/releases?per_page=5&page=1"
	legacyRepoPath   = "a/b"
	legacyOwner      = "A"
)

func TestLegacyMixedSnapshotIsDisplayOnly(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var requests int
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Header.Get(headerIfNoneMatch) != emptyString || req.Header.Get(headerIfModifiedSince) != emptyString {
			t.Error(req.Header)
		}
		return apiResult(http.StatusOK, listTestRows), nil
	})}
	old := Release{Owner: anchorTag, Repo: testB, Tag: testV2, ID: previewTestOtherID, PublishedAt: time.Now(), FetchedAt: time.Now(), ETag: testV2, LastModified: time.Now().UTC().Format(http.TimeFormat), Provider: sourceOfficialAPI}
	if err := db.Put(ctx, legacyMixedKey, old); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.CachedLatest(ctx, legacyOwner, testB, false); ok {
		t.Fatal(old)
	}
	cached, ok := c.CachedLatest(ctx, legacyOwner, testB, true)
	if !ok || !cached.LegacyOrder || !cached.Cached || cached.ID != old.ID || cached.ETag != emptyString || cached.LastModified != emptyString || requests != previewTestNoCalls {
		t.Fatal(cached, ok, requests)
	}
	if err := db.Put(ctx, previousMixedKey, old); err != nil {
		t.Fatal(err)
	}
	cached, ok = c.CachedLatest(ctx, legacyOwner, testB, true)
	if !ok || cached.LegacyOrder || cached.ID != old.ID || cached.ETag != emptyString || cached.LastModified != emptyString || requests != previewTestNoCalls {
		t.Fatal(cached, ok, requests)
	}
	current, err := c.Latest(ctx, legacyOwner, testB, true)
	if err != nil || current.ID != previewTestReleaseID || current.LegacyOrder || requests != previewFirstPage {
		t.Fatal(current, err, requests)
	}
	fresh, ok := c.CachedLatest(ctx, legacyOwner, testB, true)
	if !ok || fresh.ID != current.ID || fresh.LegacyOrder {
		t.Fatal(fresh, ok)
	}
	if err := db.BindReleaseCache(ctx, legacyRepoPath, previewTestRepositoryID); err != nil {
		t.Fatal(err)
	}
	if leaked, ok := c.CachedLatest(ctx, legacyOwner, testB, true); ok {
		t.Fatal(leaked)
	}
}
