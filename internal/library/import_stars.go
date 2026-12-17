package library

import (
	"context"
	"errors"
	"strings"
	"sync"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

// StarRow contains display data only. Import uses the private validated copy.
type StarRow struct {
	ID                                 int64
	Name, Description, Language        string
	Stars                              *int64
	Archived, Fork, Existing, Conflict bool
}
type StarPreview struct {
	library *Library
	source  *github.StarSource
	mu      sync.Mutex
	byID    map[int64]github.Star
	known   map[int64]bool
	paths   map[string]int64
	page    int
	done    bool
}

func (l *Library) PreviewStars(ctx context.Context, source *github.StarSource) (*StarPreview, error) {
	ids, paths, err := l.db.RepositoryIdentities(ctx)
	if err != nil {
		return nil, err
	}
	return &StarPreview{source: source, library: l, known: ids, paths: paths, byID: map[int64]github.Star{}}, nil
}

func (p *StarPreview) Valid() bool { return p.source.Valid() }

// Next returns only the new rows, preserving earlier pages on cancellation
// or limits. Retry the failed page and deduplicate before presenting it.
func (p *StarPreview) Next(ctx context.Context) ([]StarRow, bool, error) {
	if !p.mu.TryLock() {
		return nil, false, auth.ErrActive
	}
	defer p.mu.Unlock()
	if !p.Valid() {
		clear(p.byID)
		return nil, false, auth.ErrChanged
	}
	if p.done {
		return nil, false, nil
	}
	items, more, err := p.source.Page(ctx, p.page+pageStep)
	if !p.Valid() {
		clear(p.byID)
		return nil, false, auth.ErrChanged
	}
	if ctx.Err() != nil {
		return nil, true, ctx.Err()
	}
	rows := make([]StarRow, emptyCount, len(items))
	for _, r := range items {
		if _, ok := p.byID[r.ID]; ok {
			continue
		}
		if len(p.byID) >= maxStarPreview {
			err = github.ErrStarLimit
			break
		}
		key := strings.ToLower(r.FullName)
		id := p.paths[key]
		conflict := !p.known[r.ID] && id != unsetID && id != r.ID
		p.byID[r.ID] = r
		if id == unsetID {
			p.paths[key] = r.ID
		}
		row := StarRow{ID: r.ID, Name: r.FullName, Description: r.Description, Language: r.Language, Archived: r.Archived, Fork: r.Fork, Existing: p.known[r.ID], Conflict: conflict}
		if r.Stars != nil {
			row.Stars = new(*r.Stars)
		}
		rows = append(rows, row)
	}
	if err == nil {
		p.page++
		p.done = !more
	} else if errors.Is(err, github.ErrStarLimit) {
		p.done = true
	}
	return rows, !p.done, err
}

var ErrSelection = errors.New(errMsgUnknownSelection)

func (l *Library) ImportStars(ctx context.Context, p *StarPreview, ids []int64, category int64) (result store.ImportResult, err error) {
	if p == nil || p.library != l {
		return result, ErrSelection
	}
	if !p.mu.TryLock() {
		return result, auth.ErrActive
	}
	defer p.mu.Unlock()
	if !p.Valid() {
		clear(p.byID)
		return result, auth.ErrChanged
	}
	ctx, stop := p.source.Bind(ctx)
	defer stop()
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if _, ok := p.byID[id]; !ok || seen[id] {
			return result, ErrSelection
		}
		seen[id] = true
	}
	defer func() {
		if result.Added > emptyCount {
			l.Notify()
		}
	}()
	for len(ids) > emptyCount {
		n := min(len(ids), importBatchSize)
		batch := make([]store.StarEntry, emptyCount, n)
		for _, id := range ids[:n] {
			r := p.byID[id]
			batch = append(batch, store.StarEntry{ID: id, Repo: r.FullName, Metadata: r.Repository, Fetched: r.FetchedAt})
		}
		counts, e := l.db.ImportBatch(ctx, batch, category, p.Valid)
		if e != nil {
			if ctx.Err() != nil || !p.Valid() {
				result.Canceled = len(ids)
			} else {
				result.Failed = n
				result.Canceled = len(ids) - n
			}
			return result, e
		}
		result.Added += counts.Added
		result.Skipped += counts.Skipped
		result.Conflicts += counts.Conflicts
		ids = ids[n:]
	}
	return result, nil
}

const (
	errMsgUnknownSelection = "selection is not in this Star preview"
	importBatchSize        = 100
	maxStarPreview         = 10000
	pageStep               = 1
)
