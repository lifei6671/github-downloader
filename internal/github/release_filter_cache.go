package github

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
)

const (
	presencePrefix          = "search-presence/"
	verifiedPresence        = "verified"
	anonymousPresence       = "anonymous"
	assetPresenceTTL        = 24 * time.Hour
	textPresenceWriteFailed = "release filter cache write failed"
	presenceRevisionStep    = 1
)

// PresenceRevision changes only for writes from outside the search filter.
// Observing it never reads SQLite or schedules a GitHub request.
func (c *Client) PresenceRevision() uint64 { return c.presenceRevision.Load() }

// Only screening evidence is stored here. It cannot restore a release,
// bind a repository, advance tracking or authorize a download.
type presenceRecord struct {
	State     ReleasePresence
	CheckedAt time.Time
}

func (r presenceRecord) fresh() bool {
	ttl := ReleaseCacheTTL
	if r.State == ReleaseWithAssets {
		ttl = assetPresenceTTL
	}
	return freshPreview(r.CheckedAt, ttl)
}

func presenceScope(account auth.Snapshot) string {
	if !account.Active {
		return anonymousPresence
	}
	return strconv.FormatInt(account.ID, decimalBase)
}

func presenceKey(item SearchResult, scope string) string {
	return repositoryPrefix(item.ID) + presencePrefix + scope + slash + previewPath(item.Owner, item.Repo)
}

func (c *Client) readPresence(ctx context.Context, key string) presenceRecord {
	var r presenceRecord
	if !c.loadCache(ctx, key, &r) || r.State > ReleaseWithAssets ||
		r.CheckedAt.IsZero() || r.CheckedAt.After(time.Now()) {
		return presenceRecord{}
	}
	return r
}

func (c *Client) savePresence(ctx context.Context, item SearchResult, scope string, fact presenceRecord) {
	if c.Store == nil || ctx.Err() != nil {
		return
	}
	key := presenceKey(item, scope)
	c.mixedMu.Lock()
	defer c.mixedMu.Unlock()
	previous := c.readPresence(ctx, key)
	if previous.CheckedAt.After(fact.CheckedAt) || previous == fact {
		return
	}
	// The same page can also publish its first release as a separate
	// tracking head. Never downgrade the page to that weaker observation.
	if fact.State == HasRelease && (previous.State == ReleaseWithAssets || previous.State == ReleaseWithoutAssets && previous.fresh()) {
		return
	}
	if err := c.Store.Put(ctx, key, fact); err != nil {
		if ctx.Err() == nil {
			slog.Warn(textPresenceWriteFailed, fieldErrorType, fmt.Sprintf(typeFormat, err))
		}
		return
	}
	if scope == verifiedPresence {
		c.presenceRevision.Add(presenceRevisionStep)
	}
}

// Inspect the original rows before menus and subscription previews strip
// assets. A later page can prove presence, but cannot prove absence.
func (c *Client) observeReleases(ctx context.Context, owner, repo string, id int64, rows []Release, complete bool, at time.Time) {
	if c.Store == nil || id <= unsetID || rows == nil || at.IsZero() {
		return
	}
	state := PresenceUnknown
	for _, r := range rows {
		if r.Draft {
			continue
		}
		if r.ID <= unsetID {
			return
		}
		state = HasRelease
		if len(r.Assets) > emptyCount {
			state = ReleaseWithAssets
			break
		}
		if r.Assets == nil {
			complete = false
		}
	}
	if complete {
		state = state.complete()
	}
	if state != PresenceUnknown {
		c.savePresence(ctx, SearchResult{ID: id, Owner: owner, Repo: repo}, verifiedPresence, presenceRecord{state, at.UTC()})
	}
}

// CachedSearchPresence reports freshness separately because only failed
// checks may fall back to stale evidence.
func (c *Client) CachedSearchPresence(ctx context.Context, item SearchResult, account auth.Snapshot) (ReleasePresence, bool) {
	if item.ID <= unsetID || !validRepo(item.Owner, item.Repo) {
		return PresenceUnknown, false
	}
	record, fresh := c.cachedPresence(ctx, item, presenceScope(account))
	return record.State, fresh
}

// A single detail without assets proves publication, not the absence of
// attachments across all tags. Keep the last complete answer in that case.
func (c *Client) cachedPresence(ctx context.Context, item SearchResult, scope string) (presenceRecord, bool) {
	if c.Store == nil || c.CheckRepositoryIdentity(ctx, item.Owner, item.Repo, item.ID) != nil {
		return presenceRecord{}, false
	}
	path := previewPath(item.Owner, item.Repo)
	bound, err := c.Store.ReleaseCacheID(ctx, path)
	if err != nil || bound != unsetID && bound != item.ID {
		return presenceRecord{}, false
	}
	r := c.readPresence(ctx, presenceKey(item, scope))
	public := c.readPresence(ctx, presenceKey(item, verifiedPresence))
	if public.CheckedAt.After(r.CheckedAt) && (public.State != HasRelease || r.State == NoReleases || r.State == PresenceUnknown) {
		r = public
	}
	// A dated Unknown marks a denial for this principal. Only newer
	// evidence may supersede it, including when reading legacy heads.
	if r.CheckedAt.IsZero() {
		if c.cachedEmptyReleases(ctx, item.Owner, item.Repo, item.ID) {
			return presenceRecord{State: NoReleases}, true
		}
		for _, mixed := range []bool{true, false} {
			detail, ok := c.CachedRepositoryRelease(ctx, item.Owner, item.Repo, item.ID, emptyString, mixed)
			if !ok {
				continue
			}
			r = presenceRecord{HasRelease, detail.FetchedAt}
			if len(detail.Assets) > emptyCount {
				r.State = ReleaseWithAssets
				break
			}
		}
	}
	var revoked, refresh time.Time
	if r.State == PresenceUnknown || c.loadCache(ctx, repositoryPrefix(item.ID)+releaseRevocationPrefix+path, &revoked) && !r.CheckedAt.After(revoked) {
		return presenceRecord{}, false
	}
	return r, r.fresh() && (!c.loadCache(ctx, previewInvalidationPrefix+path, &refresh) || !r.CheckedAt.Before(refresh))
}
