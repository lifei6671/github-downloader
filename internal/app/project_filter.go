package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	projectFilterTimeout  = 30 * time.Second
	ProjectFilterLifetime = searchResultLifetime
)

// CachedProjectReleases omits stale evidence on background sync. An explicit
// unknown still clears a previous answer after an access or identity denial.
func (a *App) CachedProjectReleases(ctx context.Context, account auth.Snapshot, rows []github.SearchResult) map[int64]github.ReleasePresence {
	facts := make(map[int64]github.ReleasePresence, len(rows))
	for _, item := range rows {
		if ctx.Err() != nil {
			return nil
		}
		if state, fresh := a.GitHub.CachedSearchPresence(ctx, item, account); fresh || state == github.PresenceUnknown {
			facts[item.ID] = state
		}
	}
	return facts
}

// ProjectReleases returns usable facts even when a check is interrupted.
// Cached answers alone must not authorize fetching another search page.
func (a *App) ProjectReleases(ctx context.Context, account auth.Snapshot, rows []github.SearchResult, assets bool) (map[int64]github.ReleasePresence, error) {
	result, err := a.ProjectReleaseProgress(ctx, account, rows, assets, nil)
	return result.Facts, err
}

func (a *App) ProjectReleaseProgress(ctx context.Context, account auth.Snapshot, rows []github.SearchResult, assets bool, report github.AssetProgress) (github.ReleaseChecks, error) {
	request, cancel := context.WithTimeout(ctx, projectFilterTimeout)
	defer cancel()
	size := network.ReleaseFilterBatchSize
	if !account.Active {
		size = singleItem
	}
	facts := make(map[int64]github.ReleasePresence, len(rows))
	result := github.ReleaseChecks{Facts: facts}
	var checkErr error
	// Anonymous REST checks are serial. Surface fresh hits anywhere on the
	// page before waiting for the first uncached repository.
	if !account.Active && report != nil && assets {
		var hits, pending []github.SearchResult
		for _, item := range rows {
			if err := ctx.Err(); err != nil {
				return github.ReleaseChecks{}, err
			}
			state, fresh := a.GitHub.CachedSearchPresence(request, item, account)
			if !fresh || !state.Known(assets) {
				pending = append(pending, item)
				continue
			}
			facts[item.ID] = state
			if state == github.ReleaseWithAssets {
				hits = append(hits, item)
			}
		}
		if len(hits) != emptyCount {
			report(hits)
		}
		rows = pending
	}
	cacheOnly := false
	for batch := range slices.Chunk(rows, size) {
		if ctx.Err() != nil {
			return github.ReleaseChecks{}, ctx.Err()
		}
		if err := request.Err(); !cacheOnly && err != nil {
			checkErr, cacheOnly = err, true
		}
		if cacheOnly {
			for _, item := range batch {
				if state, fresh := a.GitHub.CachedSearchPresence(ctx, item, account); state != github.PresenceUnknown {
					facts[item.ID] = state
					if !fresh {
						result.Stale = append(result.Stale, item.ID)
					}
				}
			}
			continue
		}
		checked, err := a.GitHub.SearchReleaseProgress(request, batch, assets, account, report)
		if errors.Is(err, auth.ErrChanged) {
			return github.ReleaseChecks{}, err
		}
		maps.Copy(facts, checked.Facts)
		result.Stale = append(result.Stale, checked.Stale...)
		if err != nil {
			// A per-repository failure permits checking the rest of this page,
			// but even a complete stale fallback must stop automatic pagination.
			cacheOnly = account.Active || errors.Is(err, network.ErrBudget) || errors.Is(err, context.DeadlineExceeded)
			if checkErr == nil || cacheOnly {
				checkErr = err
			}
		}
	}
	if a.projectAccount() != (searchAccount{account.ID, account.Generation, account.Active}) {
		return github.ReleaseChecks{}, auth.ErrChanged
	}
	return result, checkErr
}
