package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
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

type verifiedItem struct {
	entry  store.StarEntry
	choice CatalogChoice
	src    *github.SubscriptionSource
}
type CatalogImport struct {
	Category                                  int64
	New, Existing, Restore, Conflicts, Failed []string
	entries                                   []verifiedItem
	restore                                   map[int64]bool
}

func (a *App) PreviewImport(ctx context.Context, id int64, selection map[string]string, category int64) (CatalogImport, error) {
	p := CatalogImport{Category: category, restore: map[int64]bool{}}
	v, e := a.CatalogView(ctx, id)
	if e != nil {
		return p, e
	}
	if v.Binding.Reason == catalog.ErrVersion.Error() {
		return p, catalog.ErrVersion
	}
	if v.Binding.Reason == github.ErrCatalogIdentity.Error() {
		return p, ErrCatalogPaused
	}
	ids, paths, e := a.Store.RepositoryIdentities(ctx)
	if e != nil {
		return p, e
	}
	total := emptyCount
	for _, i := range v.Items {
		pkg := i.Package
		hash, ok := selection[pkg.ID]
		if !ok {
			continue
		}
		if hash != pkg.Hash() {
			return p, store.ErrCatalogStale
		}
		total++
		r := pkg.Repository
		rid, e := strconv.ParseInt(r.ID, catalogBase, catalogBits)
		if e != nil {
			return p, e
		}
		src, meta, e := a.GitHub.CatalogSource(ctx, r.Owner, r.Name, rid)
		var status *network.StatusError
		if errors.As(e, &status) && status.Status == http.StatusMovedPermanently {
			src, meta, e = a.GitHub.MovedCatalogSource(ctx, rid)
		}
		if !network.RetryAt(e).IsZero() || errors.As(e, &status) && status.Status == http.StatusTooManyRequests {
			return p, e
		}
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		if e != nil {
			p.Failed = append(p.Failed, pkg.ID)
			continue
		}
		row := store.CatalogPackage{ID: pkg.ID, Hash: hash}
		if e = a.Store.VerifyCatalogItem(ctx, id, row, rid); e != nil {
			return p, e
		}
		if !i.Verified {
			a.catalog.changes.Add(singleItem)
		}
		if ids[rid] {
			p.Existing = append(p.Existing, meta.FullName)
			continue
		}
		if other := paths[strings.ToLower(meta.FullName)]; other != unsetID && other != rid {
			p.Conflicts = append(p.Conflicts, meta.FullName)
			continue
		}
		removed, e := a.Store.WasRemoved(ctx, rid)
		if e != nil {
			return p, e
		}
		if removed {
			p.Restore = append(p.Restore, meta.FullName)
			p.restore[rid] = true
		} else {
			p.New = append(p.New, meta.FullName)
		}
		entry := store.StarEntry{ID: rid, Repo: meta.FullName, Metadata: meta, Fetched: a.catalogNow()}
		p.entries = append(p.entries, verifiedItem{entry, CatalogChoice{SourceID: id, PackageID: pkg.ID, Hash: hash}, src})
	}
	if total != len(selection) {
		return p, store.ErrCatalogStale
	}
	return p, nil
}
func (a *App) CommitImport(ctx context.Context, p CatalogImport) (store.ImportResult, error) {
	result := store.ImportResult{Skipped: len(p.Existing), Failed: len(p.Failed), Conflicts: len(p.Conflicts), Canceled: len(p.entries)}
	for len(p.entries) > emptyCount {
		n := min(len(p.entries), store.MaxImportBatch)
		batch := p.entries[:n]
		a.catalog.mu.Lock()
		r, e := a.commitCatalogBatch(ctx, batch, p)
		a.catalog.mu.Unlock()
		if e != nil {
			return result, e
		}
		result.Added += r.Added
		result.Skipped += r.Skipped
		result.Conflicts += r.Conflicts
		result.Canceled -= n
		if r.Added > emptyCount {
			a.catalog.changes.Add(singleItem)
			a.Library.Notify()
			a.Wake()
		}
		p.entries = p.entries[n:]
	}
	return result, nil
}
func (a *App) commitCatalogBatch(ctx context.Context, batch []verifiedItem, p CatalogImport) (store.ImportResult, error) {
	var none store.ImportResult
	if a.catalog.closed {
		return none, store.ErrCatalogStale
	}
	id := batch[firstIndex].choice.SourceID
	s, e := a.Store.CatalogSource(ctx, id)
	if e != nil {
		return none, e
	}
	if s.Reason == catalog.ErrVersion.Error() {
		return none, catalog.ErrVersion
	}
	if s.Reason == github.ErrCatalogIdentity.Error() {
		return none, ErrCatalogPaused
	}
	if _, e = readSnapshot(s); e != nil {
		return none, e
	}
	entries := make([]store.StarEntry, emptyCount, len(batch))
	for _, v := range batch {
		row, e := a.Store.CatalogItem(ctx, id, v.choice.PackageID)
		if e != nil {
			return none, e
		}
		if row.Hash != v.choice.Hash || row.VerifiedRepo != v.entry.ID {
			return none, store.ErrCatalogStale
		}
		entries = append(entries, v.entry)
	}
	return a.Store.ImportSelected(ctx, entries, p.Category, func() bool {
		for _, v := range batch {
			if !v.src.Valid() {
				return false
			}
		}
		return ctx.Err() == nil
	}, p.restore)
}
