package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lifei6671/github-downloader/internal/store"
)

type CatalogAlternative struct {
	Source    store.CatalogSource
	Publisher string
	Item      CatalogItem
}

func (a *App) CompareCatalog(ctx context.Context, key string) ([]CatalogAlternative, error) {
	list, e := a.Store.CatalogSources(ctx)
	if e != nil {
		return nil, e
	}
	var result []CatalogAlternative
	for _, s := range list {
		row, e := a.Store.CatalogItem(ctx, s.ID, key)
		if errors.Is(e, sql.ErrNoRows) {
			continue
		}
		if e != nil {
			return nil, e
		}
		item, e := decodeCatalogItem(row)
		if e != nil {
			return nil, e
		}
		full, e := a.Store.CatalogSource(ctx, s.ID)
		if e != nil {
			return nil, e
		}
		c, e := readSnapshot(full)
		if e != nil {
			return nil, e
		}
		if s.Generation != full.Generation {
			return nil, store.ErrCatalogStale
		}
		result = append(result, CatalogAlternative{s, c.Publisher, item})
	}
	return result, nil
}
