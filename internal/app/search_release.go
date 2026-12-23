package app

import (
	"context"

	"github.com/lifei6671/github-downloader/internal/github"
)

// SearchSelection binds successive UI actions to the same verified repository.
type SearchSelection = github.SearchSelection

// SelectRepository starts a side-effect free search preview.
func (a *App) SelectRepository(ctx context.Context, owner, repo string, id int64) (*SearchSelection, error) {
	return a.GitHub.SelectRepository(ctx, owner, repo, id)
}

// AcceptSearchRelease runs after the UI has accepted the selection, in
// acceptance order. Returning to the results does not undo this record.
func (a *App) AcceptSearchRelease(ctx context.Context, choice *SearchSelection, r github.Release) error {
	if err := choice.Publish(ctx, r); err != nil {
		return err
	}
	defer a.Library.Notify()
	return a.recordRecent(ctx, choice.Owner+slash+choice.Repo)
}
