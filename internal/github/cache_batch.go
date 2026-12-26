package github

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

// Batch readers are short-lived and never used for network requests, writes
// or queue authorization. Unplanned legacy keys keep their normal lookup.
func (c *Client) cachedValue(ctx context.Context, key string, dst any) error {
	if _, ok := c.snapshot[key]; ok {
		if err := ctx.Err(); err != nil {
			return err
		}
		return c.snapshot.Get(key, dst)
	}
	return c.Store.Get(ctx, key, dst)
}

func (c *Client) releaseCacheID(ctx context.Context, path string) (int64, error) {
	if c.snapshot == nil {
		return c.Store.ReleaseCacheID(ctx, path)
	}
	if raw, ok := c.snapshot[store.ReleaseCacheKey(path)]; ok {
		var id int64
		if raw == nil {
			return unsetID, nil
		}
		err := json.Unmarshal(raw, &id)
		return id, err
	}
	return c.Store.ReleaseCacheID(ctx, path)
}

// Bound transient release bodies to one batch, even for large imports.
const (
	cacheBatchSize       = 300
	singleCacheRead      = 1
	libraryKeysPerEntry  = 7
	presenceKeysPerEntry = 8
)

type ReleaseHeads struct {
	Tracked, Verified Release
	Found             bool
}

// CachedLibraryReleases preserves input order. The library applies its own
// path-reuse checks before comparing tracked and identity-bound evidence.
func (c *Client) CachedLibraryReleases(ctx context.Context, entries []store.Entry, mixed bool) []ReleaseHeads {
	heads := make([]ReleaseHeads, len(entries))
	offset := firstIndex
	for batch := range slices.Chunk(entries, cacheBatchSize) {
		if ctx.Err() != nil {
			break
		}
		c.readLibraryHeads(ctx, batch, mixed, heads[offset:])
		offset += len(batch)
	}
	return heads
}

func (c *Client) readLibraryHeads(ctx context.Context, entries []store.Entry, mixed bool, heads []ReleaseHeads) {
	items := make([]SearchResult, len(entries))
	bindings := make([]string, len(entries))
	for i, e := range entries {
		owner, repo, _ := strings.Cut(e.Repo, slash)
		items[i] = SearchResult{Owner: owner, Repo: repo, ID: e.RepositoryID}
		bindings[i] = store.ReleaseCacheKey(e.Repo)
	}
	reader := c
	if c.Store != nil {
		batch := &Client{Store: c.Store, snapshot: make(store.Settings, len(entries)*libraryKeysPerEntry)}
		if c.Store.ReadSettings(ctx, bindings, batch.snapshot) == nil && batch.prefetchHeads(ctx, items, true, mixed) {
			reader = batch
		}
	}
	for i, item := range items {
		if ctx.Err() != nil {
			break
		}
		heads[i].Tracked, _ = reader.CachedTrackedLatest(ctx, item.Owner, item.Repo, item.ID, mixed)
		heads[i].Verified, heads[i].Found = reader.CachedRepositoryRelease(ctx, item.Owner, item.Repo, item.ID, emptyString, mixed)
	}
}

// Tracking uses the path binding and older page formats. Search consults
// both verified heads only when no scoped or public presence was recorded.
func (c *Client) prefetchHeads(ctx context.Context, items []SearchResult, tracking, mixed bool) bool {
	if len(items) == emptyCount {
		return true
	}
	keys := make([]string, emptyCount, len(items)*libraryKeysPerEntry)
	tags := make(map[string]string, len(items))
	var pages []Query
	// readReleaseAt also tries the original spelling for older cache keys.
	add := func(q Query, namespace string, size int, revoke string) {
		key := normalizedReleaseKey(q, namespace, size)
		keys = append(keys, key)
		if revoke != emptyString {
			tags[key] = revoke
		}
		if legacy := q.cachePrefix + namespace + releaseEndpoint(q, size); legacy != key {
			keys = append(keys, legacy)
			if revoke != emptyString {
				tags[legacy] = revoke
			}
		}
	}
	for _, item := range items {
		path := previewPath(item.Owner, item.Repo)
		bound, err := c.releaseCacheID(ctx, path)
		if err != nil || bound != unsetID && item.ID != unsetID && item.ID != bound {
			continue
		}
		id := item.ID
		if id == unsetID {
			id = bound
		}
		var prefix, revoke string
		if id > unsetID {
			prefix = repositoryPrefix(id)
			revoke = prefix + releaseRevocationPrefix + path
			keys = append(keys, revoke, revoke+slash+latestRef, emptyReleaseKey(item.Owner, item.Repo, id))
		}
		for _, preview := range []bool{false, true} {
			if tracking && preview != mixed {
				continue
			}
			q := repositoryQuery(item.Owner, item.Repo, id, emptyString, preview)
			if item.ID > unsetID {
				add(q, releaseNamespace(q), ReleasesPageSize, revoke)
				if bound == unsetID {
					q.cachePrefix = prefix
					add(q, releaseNamespace(q), ReleasesPageSize, revoke)
				}
			}
			if !tracking {
				continue
			}
			q.repositoryID = item.ID
			q.cachePrefix = prefix
			if bound == unsetID {
				q.cachePrefix = emptyString
			}
			add(q, releaseNamespace(q), ReleasesPageSize, revoke)
			if !preview {
				continue
			}
			add(q, mixedReleaseCachePrefix, legacyTrackingPageSize, revoke)
			add(q, releaseCachePrefix, legacyTrackingPageSize, revoke)
			if item.ID != unsetID {
				continue
			}
			// Only path-only tracking can restore the picker's head. Until
			// the path is bound, its revocations use the menu's own prefix.
			menu := q.menuHead(bound)
			menuRevoke := revoke
			if bound == unsetID {
				menuRevoke = menu.cachePrefix + releaseRevocationPrefix + path
				keys = append(keys, menuRevoke, menu.cachePrefix+emptyReleasePrefix+path)
			}
			add(menu, releaseNamespace(menu), ReleasesPageSize, menuRevoke)
			keys = append(keys, q.menuPageKey())
			pages = append(pages, q)
		}
	}
	if err := c.Store.ReadSettings(ctx, keys, c.snapshot); err != nil {
		return false
	}
	// Tag revocations depend on the fetched heads. Only fetch those exact keys.
	keys = keys[:emptyCount]
	for key, prefix := range tags {
		if data := c.snapshot[key]; data != nil {
			var head struct {
				Tag string `json:"tag_name"`
			}
			if json.Unmarshal(data, &head) == nil {
				keys = append(keys, prefix+slash+pathTags+head.Tag)
			}
		}
	}
	// Older menu pages reference a separate tag detail. Fetch those in
	// the same second batch as revocations, leaving validation to menuDetail.
	for _, q := range pages {
		var page ReleaseListPage
		if data := c.snapshot[q.menuPageKey()]; data == nil || json.Unmarshal(data, &page) != nil {
			continue
		}
		head := page.trackedHead()
		if head.Tag == emptyString {
			continue
		}
		q.Tag, q.includePrereleases = head.Tag, false
		add(q, releaseNamespace(q), ReleasesPageSize, emptyString)
		if q.cachePrefix != emptyString {
			keys = append(keys, q.cachePrefix+releaseRevocationPrefix+previewPath(q.Owner, q.Repo)+slash+pathTags+q.Tag)
		}
	}
	return c.Store.ReadSettings(ctx, keys, c.snapshot) == nil
}

type CachedPresence struct {
	State ReleasePresence
	Fresh bool
}

func (c *Client) CachedSearchPresences(ctx context.Context, items []SearchResult, account auth.Snapshot) []CachedPresence {
	hits := make([]CachedPresence, len(items))
	offset := firstIndex
	for batch := range slices.Chunk(items, cacheBatchSize) {
		if ctx.Err() != nil {
			break
		}
		reader := c.presenceReader(ctx, batch, presenceScope(account))
		for _, item := range batch {
			if ctx.Err() != nil {
				return hits
			}
			hits[offset].State, hits[offset].Fresh = reader.CachedSearchPresence(ctx, item, account)
			offset++
		}
	}
	return hits
}

func (c *Client) presenceReader(ctx context.Context, items []SearchResult, scope string) *Client {
	if c.Store == nil || len(items) <= singleCacheRead {
		return c
	}
	reader := &Client{Store: c.Store, snapshot: make(store.Settings, len(items)*presenceKeysPerEntry)}
	keys := make([]string, emptyCount, len(items)*presenceKeysPerEntry)
	for _, item := range items {
		path := previewPath(item.Owner, item.Repo)
		empty := emptyReleaseKey(item.Owner, item.Repo, item.ID)
		keys = append(keys, store.ReleaseCacheKey(path), parentConflictKey(item.Owner, item.Repo, item.ID),
			presenceKey(item, scope), presenceKey(item, verifiedPresence), empty, empty+publicReleaseSuffix,
			repositoryPrefix(item.ID)+releaseRevocationPrefix+path, previewInvalidationPrefix+path)
	}
	if err := c.Store.ReadSettings(ctx, keys, reader.snapshot); err != nil {
		return c
	}
	var fallback []SearchResult
	for _, item := range items {
		if reader.readPresence(ctx, presenceKey(item, scope)).CheckedAt.IsZero() && reader.readPresence(ctx, presenceKey(item, verifiedPresence)).CheckedAt.IsZero() {
			fallback = append(fallback, item)
		}
	}
	if !reader.prefetchHeads(ctx, fallback, false, false) {
		return c
	}
	return reader
}
