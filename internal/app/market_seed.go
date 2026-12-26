package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	MarketSeedFile = "registry-snapshot.zip"
	seedSource     = "source.json"
	seedCatalog    = "catalog.json"
	seedIcons      = "icons.json"
)

type bundledArtwork struct {
	data    []byte
	decoded *artworkSnapshot
}

// SetMarketSeed is called by the desktop before starting any workers.
// Opening the database or disabling recommendations never reads the archive.
func (a *App) SetMarketSeed(files fs.FS) { a.catalog.seed = files }

// PrepareMarketSeed fetches a single immutable publication with the same
// public client and partition checks used by the desktop.
func PrepareMarketSeed(ctx context.Context, reader github.CatalogReader) ([]byte, error) {
	f, err := reader.Fetch(ctx, github.ProjectCatalog, github.CatalogBinding{})
	if err != nil {
		return nil, err
	}
	if !officialSeed(f.CatalogBinding) {
		return nil, github.ErrCatalogIdentity
	}
	art, err := readMarketArtwork(ctx, reader, f.Commit, store.MarketCatalog, catalog.Digest(f.Data), nil)
	if err != nil {
		return nil, err
	}
	if len(art) == emptyCount {
		return nil, catalog.ErrInvalid
	}
	meta, err := json.Marshal(f.CatalogBinding)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, entry := range []struct {
		name string
		data []byte
	}{{seedSource, meta}, {seedCatalog, f.Data}, {seedIcons, art}} {
		w, err := archive.Create(entry.name)
		if err != nil {
			return nil, err
		}
		if _, err = w.Write(entry.data); err != nil {
			return nil, err
		}
	}
	if err = archive.Close(); err != nil {
		return nil, err
	}
	data := buf.Bytes()
	if err = ValidateMarketSeed(data); err != nil {
		return nil, err
	}
	return data, nil
}

func officialSeed(b github.CatalogBinding) bool {
	return b.RepoID == store.MarketRepository && b.OwnerID == store.MarketOwner &&
		b.Name == github.ProjectCatalog && b.Representation == github.CatalogMedia && github.ValidCommit(b.Commit)
}

// ValidateMarketSeed checks the exact bytes passed between build jobs.
func ValidateMarketSeed(data []byte) error {
	_, err := readMarketSeed(data, time.Time{})
	return err
}

func readMarketSeed(data []byte, now time.Time) (CatalogPreview, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return CatalogPreview{}, err
	}
	read := func(name string, limit int64) ([]byte, error) {
		f, err := z.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, limit+singleItem))
		if err != nil {
			return nil, err
		}
		if int64(len(b)) > limit {
			return nil, catalog.ErrInvalid
		}
		return b, nil
	}
	meta, err := read(seedSource, network.CatalogMetadataLimit)
	if err != nil {
		return CatalogPreview{}, err
	}
	var b github.CatalogBinding
	if json.Unmarshal(meta, &b) != nil || !officialSeed(b) {
		return CatalogPreview{}, github.ErrCatalogIdentity
	}
	raw, err := read(seedCatalog, catalog.MaxBytes)
	if err != nil {
		return CatalogPreview{}, err
	}
	c, err := catalog.Read(bytes.NewReader(raw))
	if err != nil {
		return CatalogPreview{}, err
	}
	if c.ID != store.MarketCatalog {
		return CatalogPreview{}, github.ErrCatalogIdentity
	}
	art, err := read(seedIcons, catalog.MaxIconsBytes)
	if err != nil {
		return CatalogPreview{}, err
	}
	pack, err := catalog.ReadIcons(bytes.NewReader(art))
	if err != nil {
		return CatalogPreview{}, err
	}
	if pack.ID != c.ID || pack.Snapshot != catalog.Digest(raw) {
		return CatalogPreview{}, catalog.ErrChanged
	}
	if err = validateSeedApps(c, pack); err != nil {
		return CatalogPreview{}, err
	}
	// Schedule the first remote check from import. Keep the original catalog
	// bytes, publication date and per-package observation timestamps intact.
	source := store.CatalogSource{RepoID: b.RepoID, OwnerID: b.OwnerID, Name: b.Name, Commit: b.Commit,
		Representation: b.Representation, ETag: b.ETag, Modified: b.Modified, Enabled: true, Success: now, Due: now.Add(marketPeriod)}
	p, err := parsedCatalogPreview(source, catalog.Catalog{}, raw, c)
	if err != nil {
		return CatalogPreview{}, err
	}
	cache, err := json.Marshal(marketIconCache{Commit: b.Commit, Data: art})
	if err != nil {
		return CatalogPreview{}, err
	}
	p.seedArtwork = &bundledArtwork{data: cache, decoded: indexArtwork(p.binding, pack, emptyCount)}
	return p, nil
}

func validateSeedApps(c catalog.Catalog, pack catalog.IconPack) error {
	// A release must work offline. Individual packages can still lack artwork
	// or release information, but neither collection may be missing entirely.
	if len(pack.Icons) == emptyCount || len(pack.Apps) == emptyCount {
		return catalog.ErrInvalid
	}
	repos := make(map[catalog.Repository]bool, len(c.Packages))
	packages := make(map[string]catalog.Package, len(c.Packages))
	displays := make(map[string]catalog.Display, len(c.Display))
	for _, p := range c.Packages {
		packages[p.ID] = p
		repos[p.Repository] = true
	}
	for _, d := range c.Display {
		displays[d.ID] = d
	}
	for _, icon := range pack.Icons {
		if !repos[icon.Repository] {
			return catalog.ErrInvalid
		}
	}
	for _, info := range pack.Apps {
		p, ok := packages[info.ID]
		if !ok {
			return catalog.ErrInvalid
		}
		if err := info.Validate(p, displays[info.ID]); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) initialMarket(ctx context.Context, s store.CatalogSource) (CatalogPreview, error) {
	data, err := fs.ReadFile(a.catalog.seed, MarketSeedFile)
	if errors.Is(err, fs.ErrNotExist) {
		// Plain development builds have no seed.
		return a.readSource(ctx, s.Name, s, a.marketReader())
	}
	if err != nil {
		return CatalogPreview{}, err
	}
	return readMarketSeed(data, a.catalogNow())
}
