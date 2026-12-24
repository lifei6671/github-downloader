package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

// FinishDownload may fail to index a published file. Leave Completed intact
// and retry through reconciliation on the next startup/library visit.
func (a *App) FinishDownload(ctx context.Context, id string) error {
	for _, task := range a.Downloads.Tasks() {
		if task.ID != id || task.State != downloader.StateCompleted {
			continue
		}
		if err := a.Library.Record(ctx, task); err != nil {
			return err
		}
		a.Library.Notify()
		a.Wake()
		break
	}
	return nil
}
func (a *App) ClearCompleted(ctx context.Context) error {
	if err := a.Library.Reconcile(ctx, a.Downloads.Tasks()); err != nil {
		return err
	}
	return a.Downloads.ClearCompleted(ctx)
}

func (a *App) Recent(ctx context.Context) ([]string, error) {
	var list []string
	err := a.Store.Get(ctx, recentQueriesKey, &list)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return list, err
}

// MenuReleases uses the same notification as download completion. Reading
// the updated card does not schedule another release request.
func (a *App) MenuReleases(ctx context.Context, owner, repo string, id int64, page, size int) (github.ReleaseListPage, error) {
	list, err := a.GitHub.RepositoryMenuReleases(ctx, owner, repo, id, page, size)
	if list.TrackingUpdated && a.Preferences().Library.IncludePrereleases {
		a.Library.Notify()
	}
	return list, err
}

// LookupRelease shares the query cache without recording a search or refreshing
// the library when a user browses a specific tag in the app dialog.
func (a *App) LookupRelease(ctx context.Context, q github.Query, refresh bool) (github.Release, error) {
	if !refresh {
		cached, ok := a.GitHub.CachedRelease(ctx, q)
		if ok && cached.ID > unsetID && a.GitHub.PreviewFresh(ctx, q.Owner, q.Repo, cached.FetchedAt) {
			return cached, nil
		}
	} else if err := a.GitHub.InvalidateReleasePreview(ctx, q.Owner, q.Repo); err != nil {
		return github.Release{}, err
	}
	return a.GitHub.Fetch(ctx, q)
}

// LookupRepositoryRelease keeps tag switches bound to the app's repository.
func (a *App) LookupRepositoryRelease(ctx context.Context, q github.Query, id int64, refresh bool) (github.Release, error) {
	if id <= unsetID {
		return a.LookupRelease(ctx, q, refresh)
	}
	return a.GitHub.LookupRepositoryRelease(ctx, q, id, refresh)
}

func (a *App) Query(ctx context.Context, q github.Query, refresh bool) (github.Release, error) {
	r, err := a.LookupRelease(ctx, q, refresh)
	if err != nil {
		return github.Release{}, err
	}
	defer a.Library.Notify()
	return r, a.recordRecent(ctx, q.Owner+slash+q.Repo)
}

func (a *App) recordRecent(ctx context.Context, path string) error {
	a.recentMu.Lock()
	defer a.recentMu.Unlock()
	list, err := a.Recent(ctx)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(v string) bool { return strings.EqualFold(v, path) })
	list = append([]string{path}, list...)
	return a.Store.Put(ctx, recentQueriesKey, list[:min(len(list), recentQueryLimit)])
}

const (
	recentQueryLimit = 6
)
