package github

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const expectedReleaseLifetime = 2 * time.Hour

func TestEmptyListCutoffOutlivesSearchCache(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, expectedReleaseLifetime+time.Hour)
	id := prior.RepositoryID
	if err := c.RecordEmptyReleases(ctx, prior.Owner, prior.Repo, id, time.Now().Add(-expectedReleaseLifetime)); err != nil {
		t.Fatal(err)
	}
	reopened := &Client{Store: c.Store}
	if reopened.cachedEmptyReleases(ctx, prior.Owner, prior.Repo, id) {
		t.Fatal(prior)
	}
	if r, ok := reopened.CachedRepositoryRelease(ctx, prior.Owner, prior.Repo, id, emptyString, false); ok {
		t.Fatal(r)
	}
	if err := reopened.SaveRepositoryRelease(ctx, id, prior, prior.Tag, false); !errors.Is(err, ErrReleaseWithdrawn) || errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	if err := reopened.CheckRepositoryIdentity(ctx, prior.Owner, prior.Repo, id); err != nil {
		t.Fatal(err)
	}
}

func TestRecentlyMissingReleaseFollowsPolicy(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, time.Minute)
	id := r.RepositoryID
	missing := func(tag string, mixed bool) bool {
		return c.RecentlyMissingRelease(ctx, r.Owner, r.Repo, id, tag, mixed)
	}
	if err := c.WithdrawRelease(ctx, r.Owner, r.Repo, id, emptyString); err != nil {
		t.Fatal(err)
	}
	if !missing(emptyString, false) || missing(emptyString, true) || missing(r.Tag, false) {
		t.Fatal(r.Tag)
	}
	if err := c.InvalidateReleasePreview(ctx, r.Owner, r.Repo); err != nil {
		t.Fatal(err)
	}
	if missing(emptyString, false) {
		t.Fatal(r.Tag)
	}
	if err := c.CheckRepositoryRelease(ctx, r, emptyString, false); !errors.Is(err, ErrReleaseWithdrawn) {
		t.Fatal(err)
	}
	if err := c.RecordEmptyReleases(ctx, r.Owner, r.Repo, id, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !missing(emptyString, false) || !missing(emptyString, true) || !missing(r.Tag, false) {
		t.Fatal(r.Tag)
	}
}

func TestRepositoryReleasePolicyAndAge(t *testing.T) {
	ctx := t.Context()
	c, stable := searchCacheClient(t, expectedReleaseLifetime-time.Minute)
	if !c.PreviewFresh(ctx, stable.Owner, stable.Repo, stable.FetchedAt) ||
		c.PreviewFresh(ctx, stable.Owner, stable.Repo, time.Now().Add(-expectedReleaseLifetime)) {
		t.Fatal(stable.FetchedAt)
	}
	read := func(tag string, mixed bool) Release {
		t.Helper()
		r, ok := c.CachedRepositoryRelease(ctx, strings.ToUpper(stable.Owner), stable.Repo, stable.RepositoryID, tag, mixed)
		if !ok || !r.Cached || r.RepositoryID != stable.RepositoryID {
			t.Fatal(r, ok)
		}
		return r
	}
	if r := read(stable.Tag, false); !r.FetchedAt.Equal(stable.FetchedAt) {
		t.Fatal(r)
	}
	mixed := stable
	mixed.Prerelease, mixed.ID, mixed.Tag, mixed.FetchedAt = true, sampleID2, testV2, time.Now().Add(-time.Minute)
	if err := c.SaveRepositoryRelease(ctx, stable.RepositoryID, mixed, emptyString, false); err == nil {
		t.Fatal(mixed)
	}
	if err := c.SaveRepositoryRelease(ctx, stable.RepositoryID, mixed, emptyString, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveRepositoryRelease(ctx, stable.RepositoryID, stable, emptyString, true); err != nil {
		t.Fatal(err)
	}
	if head := read(emptyString, true); head.Tag != mixed.Tag || !head.Prerelease {
		t.Fatal(head)
	}
	detail := mixed
	detail.FetchedAt = time.Now()
	if err := c.SaveRepositoryRelease(ctx, stable.RepositoryID, detail, detail.Tag, false); err != nil {
		t.Fatal(err)
	}
	if r := read(detail.Tag, true); !r.FetchedAt.Equal(detail.FetchedAt) {
		t.Fatal(r)
	}
	if r := read(emptyString, false); r.Tag != stable.Tag || !r.FetchedAt.Equal(stable.FetchedAt) {
		t.Fatal(r)
	}
	if r := read(emptyString, true); !r.FetchedAt.Equal(mixed.FetchedAt) {
		t.Fatal(r)
	}
	if err := c.InvalidateRepositoryRelease(ctx, stable.Owner, stable.Repo, stable.RepositoryID); err != nil {
		t.Fatal(err)
	}
	reopened := &Client{Store: c.Store}
	for _, tag := range []string{emptyString, stable.Tag, mixed.Tag} {
		for _, policy := range []bool{false, true} {
			if r, ok := reopened.CachedRepositoryRelease(ctx, stable.Owner, stable.Repo, stable.RepositoryID, tag, policy); ok {
				t.Fatal(r)
			}
		}
	}
	if err := reopened.SaveRepositoryRelease(ctx, stable.RepositoryID, detail, detail.Tag, false); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
}

func TestRepositoryReleaseRejectsUnverifiedPathData(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, time.Minute)
	if _, ok := c.CachedRepositoryRelease(ctx, prior.Owner, testTool, prior.RepositoryID, emptyString, false); ok {
		t.Fatal(prior)
	}
	if err := c.Store.BindReleaseCache(ctx, previewPath(prior.Owner, prior.Repo), sampleID2); err != nil {
		t.Fatal(err)
	}
	legacy := Query{Owner: prior.Owner, Repo: prior.Repo, cachePrefix: repositoryPrefix(sampleID2)}
	if err := c.Store.Put(ctx, releaseKey(legacy), prior); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{unsetID, prior.RepositoryID, sampleID2} {
		if r, ok := c.CachedRepositoryRelease(ctx, prior.Owner, prior.Repo, id, emptyString, false); ok {
			t.Fatal(r)
		}
	}
	if err := c.SaveRepositoryRelease(ctx, sampleID2, prior, emptyString, false); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	prior.Provider = sourceOfficialWeb
	if err := c.SaveRepositoryRelease(ctx, prior.RepositoryID, prior, emptyString, false); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
}
