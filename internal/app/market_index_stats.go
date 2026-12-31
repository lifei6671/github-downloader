package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketIndexEvent    = "market_index"
	marketProofKey      = store.MarketProofKey
	marketStatsEvent    = "market_stats"
	marketStatsIndexKey = "market/stats-index"
	marketStatsVersion  = 1
	marketIndexVersion  = 1
)

// A successful check also records the absence of the extension. A failed
// transfer must still be retried when the next refresh sees the same commit.
type marketStatsBinding struct {
	Commit      string
	Snapshot    string
	File        github.StatsFile
	Independent bool
	Pending     bool
}

type marketStatsUpdate struct {
	binding marketStatsBinding
	values  map[string]MarketStats
	err     error
}

type marketStatsIndex struct {
	Version    int    `json:"version"`
	ID         string `json:"catalog_id"`
	Snapshot   string `json:"snapshot_hash"`
	Extensions struct {
		Stats *github.StatsFile `json:"stats"`
	} `json:"extensions"`
	Apps []publishedStats `json:"apps"`
}

type publishedStats struct {
	ID         string             `json:"package_id"`
	Repository catalog.Repository `json:"repository"`
	Checked    string             `json:"checked_at"`
	Stars      *int64             `json:"stars"`
	Language   *string            `json:"language"`
	Topics     []string           `json:"topics"`
	StarsAt    *time.Time         `json:"stars_at"`
	LanguageAt *time.Time         `json:"language_at"`
	TopicsAt   *time.Time         `json:"topics_at"`
}

func (row publishedStats) observation() (MarketStats, error) {
	fields := catalog.RepositoryStats{Stars: row.Stars, Checked: row.Checked, Topics: row.Topics}
	if row.Language != nil {
		fields.Language = *row.Language
	}
	if fields.Topics == nil {
		// The extension can omit unknown fields. Keep nil in the result so
		// omission cannot clear a previously observed (possibly empty) list.
		fields.Topics = []string{}
	}
	if !fields.Valid() {
		return MarketStats{}, catalog.ErrInvalid
	}
	checked, _ := time.Parse(time.RFC3339, row.Checked)
	s := MarketStats{ID: row.Repository.NumericID(), FullName: row.Repository.Owner + slash + row.Repository.Name,
		Stars: row.Stars, Language: fields.Language, Topics: row.Topics}
	for _, field := range []struct {
		present bool
		at      *time.Time
		dst     *time.Time
	}{
		{row.Stars != nil, row.StarsAt, &s.StarsAt},
		{row.Language != nil, row.LanguageAt, &s.LanguageAt},
		{row.Topics != nil, row.TopicsAt, &s.TopicsAt},
	} {
		if !field.present {
			continue
		}
		*field.dst = checked
		if field.at != nil {
			if field.at.IsZero() || field.at.After(checked) {
				return MarketStats{}, catalog.ErrInvalid
			}
			*field.dst = field.at.UTC()
		}
	}
	return s, nil
}

// The descriptor is optional. Validate it separately from the base list so
// unrecognized capabilities and bad stats cannot disable safe downloads.
func readStatsIndex(raw []byte, id, snapshot string) (marketStatsIndex, error) {
	var index marketStatsIndex
	if len(raw) == emptyCount {
		return index, nil
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return index, err
	}
	if index.Version != marketIndexVersion || index.ID != id || index.Snapshot != snapshot {
		return index, catalog.ErrChanged
	}
	return index, nil
}

func (u *marketStatsUpdate) read(index marketStatsIndex, packages []catalog.Package, previous marketStatsBinding, fetch func(github.StatsFile) ([]byte, error)) error {
	u.binding.Snapshot = index.Snapshot
	rows := index.Apps // Transitional v1 indexes carried a small projection.
	if file := index.Extensions.Stats; file != nil {
		u.binding.Independent = true
		if file.Version != marketStatsVersion {
			return nil
		}
		if !file.Valid() {
			return catalog.ErrInvalid
		}
		u.binding.File = *file
		if !previous.Pending && previous.Snapshot == index.Snapshot && previous.File == *file {
			return nil
		}
		raw, err := fetch(*file)
		if err != nil {
			return err
		}
		// Keep the extension schema separate even though its binding uses
		// the same field names as the index.
		var stats struct {
			Version  int              `json:"version"`
			ID       string           `json:"catalog_id"`
			Snapshot string           `json:"snapshot_hash"`
			Apps     []publishedStats `json:"apps"`
		}
		if err = json.Unmarshal(raw, &stats); err != nil {
			return err
		}
		if stats.Version != file.Version || stats.ID != index.ID || stats.Snapshot != index.Snapshot || stats.Apps == nil {
			return catalog.ErrChanged
		}
		rows = stats.Apps
	}
	if len(rows) == emptyCount {
		return nil
	}
	if len(rows) > len(packages) {
		return catalog.ErrInvalid
	}
	repositories := make(map[string]catalog.Repository, len(packages))
	for _, pkg := range packages {
		repositories[pkg.ID] = pkg.Repository
	}
	values := make(map[string]MarketStats, len(rows))
	for _, row := range rows {
		repo, ok := repositories[row.ID]
		if !ok || repo != row.Repository {
			return catalog.ErrInvalid
		}
		delete(repositories, row.ID)
		stats, err := row.observation()
		if err != nil {
			return err
		}
		values[row.ID] = stats
	}
	u.values = values
	return nil
}

// Decode display-file descriptors independently from the stats extension.
// No publisher field can select a host, path, commit or arbitrary resource.
func publicationProof(f github.CatalogFile, snapshot string) github.MarketProof {
	var root struct {
		ID         string          `json:"catalog_id"`
		Snapshot   string          `json:"snapshot_hash"`
		Version    int             `json:"version"`
		Extensions json.RawMessage `json:"extensions"`
	}
	if json.Unmarshal(f.CatalogIndex, &root) != nil || root.ID != store.MarketCatalog || root.Version != marketIndexVersion || root.Snapshot != snapshot {
		return github.MarketProof{}
	}
	proof := github.MarketProof{Commit: f.Commit, IndexSHA: f.IndexSHA}
	var ext struct {
		IconsIndex json.RawMessage `json:"icons_index"`
		Icons      json.RawMessage `json:"icons"`
		Listings   json.RawMessage `json:"listings"`
	}
	if json.Unmarshal(root.Extensions, &ext) == nil {
		proof.IconsIndex = marketDescriptor(ext.IconsIndex)
		proof.Icons = marketDescriptor(ext.Icons)
		proof.Listings = marketDescriptor(ext.Listings)
	}
	return proof
}

// Only an absent descriptor permits the legacy Raw path. Keep malformed
// descriptors present so the reader rejects that file before any request.
func marketDescriptor(raw json.RawMessage) *github.MarketFile {
	if raw == nil {
		return nil
	}
	var file github.MarketFile
	if json.Unmarshal(raw, &file) != nil {
		return &github.MarketFile{}
	}
	return &file
}

func (p *CatalogPreview) bindMarketProof(f github.CatalogFile) error {
	p.proof = publicationProof(f, p.binding.Hash)
	if p.proof.Commit == emptyString {
		return nil
	}
	var err error
	p.binding.MarketProof, err = json.Marshal(p.proof)
	return err
}

func (a *App) marketProof(ctx context.Context, commit string) (github.MarketProof, error) {
	var proof github.MarketProof
	if err := a.Store.Get(ctx, marketProofKey, &proof); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return github.MarketProof{}, err
		}
	} else if proof.Commit == commit {
		return proof, nil
	}
	return github.MarketProof{}, nil
}

func (a *App) statsBinding(ctx context.Context) marketStatsBinding {
	var saved marketStatsBinding
	if err := a.Store.Get(ctx, marketStatsIndexKey, &saved); err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(marketStatsEvent, err)
	}
	return saved
}

// Only root index failures can invalidate a refresh. Optional stats failures
// stay on the update so the validated list can be used and stats retried.
func (a *App) fetchMarketStats(parent context.Context, reader github.CatalogReader, s store.CatalogSource, packages []catalog.Package, raw []byte, sameCommit bool) (*marketStatsUpdate, error) {
	if reader.Market == nil || s.Schema != catalog.LegacySchemaVersion {
		return nil, nil
	}
	prior := a.statsBinding(parent)
	if sameCommit && prior.Commit == s.Commit && prior.Snapshot == s.Hash && !prior.Pending {
		return nil, nil
	}
	ctx, cancel := marketMetadataContext(parent)
	defer cancel()
	update := &marketStatsUpdate{binding: marketStatsBinding{Commit: s.Commit}}
	var index marketStatsIndex
	if sameCommit && prior.Commit == s.Commit && prior.Snapshot == s.Hash && prior.File.Valid() {
		// An immutable commit may reuse its validated descriptor even when
		// the previous stats transfer failed or was interrupted.
		index.ID, index.Snapshot, index.Extensions.Stats = s.UUID, s.Hash, &prior.File
	} else {
		if sameCommit && len(raw) == emptyCount {
			// An older installation may have never requested the index.
			if update.err = ctx.Err(); update.err == nil {
				raw, update.err = reader.MarketListIndex(ctx, s.Commit)
			}
			if update.err != nil {
				if !canDeferMarketIndex(parent, update.err) {
					return nil, update.err
				}
				update.binding.Independent = prior.Independent
				return update, nil
			}
		}
		if len(raw) == emptyCount {
			// A missing index may be a lagging Raw edge. The list is usable,
			// but this commit still needs extension discovery next time.
			update.binding.Pending = true
			update.binding.Independent = prior.Independent
			return update, nil
		}
		index, update.err = readStatsIndex(raw, s.UUID, s.Hash)
		if errors.Is(update.err, catalog.ErrChanged) {
			return nil, update.err
		}
		if update.err != nil {
			update.binding.Independent = true
			return update, nil
		}
	}
	update.err = update.read(index, packages, prior, func(file github.StatsFile) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return reader.MarketStats(ctx, s.Commit, file)
	})
	return update, nil
}

// Called under catalog.mu after accepting the matching catalog. Persist the
// marker last so a crash cannot label a missing update as complete.
func (a *App) saveMarketIndexStats(ctx context.Context, update *marketStatsUpdate) error {
	if update == nil {
		return nil
	}
	b := update.binding
	err := update.err
	if err == nil {
		err = a.savePublishedStats(ctx, update.values)
	}
	if err != nil {
		b.Pending = true
		a.RecordEvent(marketStatsEvent, err)
	}
	if write := a.Store.Put(ctx, marketStatsIndexKey, b); write != nil {
		a.RecordEvent(marketStatsEvent, write)
		return errors.Join(err, write)
	}
	return err
}

func (a *App) independentMarketStats(ctx context.Context, s store.CatalogSource) bool {
	b := a.statsBinding(ctx)
	return b.Commit == s.Commit && b.Independent
}
