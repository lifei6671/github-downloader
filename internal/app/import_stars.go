package app

import (
	"context"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

func (a *App) PreviewStars(ctx context.Context, user string, mine bool) (*library.StarPreview, error) {
	source, err := a.GitHub.StarSource(user, mine)
	if err != nil {
		return nil, err
	}
	return a.Library.PreviewStars(ctx, source)
}

// Wake desktop maintenance once, including when a later batch was canceled.
// The import context ends with the dialog and must not own release checks.
func (a *App) ImportStars(ctx context.Context, preview *library.StarPreview, ids []int64, category int64) (store.ImportResult, error) {
	result, err := a.Library.ImportStars(ctx, preview, ids, category)
	if result.Added > emptyCount {
		a.Wake()
	}
	return result, err
}
