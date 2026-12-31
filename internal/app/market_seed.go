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
	MarketSeedFile   = "registry-snapshot.zip"
	seedSource       = "source.json"
	seedCatalog      = "catalog.json"
	seedCatalogIndex = string(network.CatalogRootIndex)
	seedStats        = string(network.CatalogStats)
	seedIconIndex    = string(network.CatalogIconIndex)
	seedIcons        = "icons.json"
	seedListings     = string(network.CatalogListings)
	seedRelays       = string(network.CatalogRelays)
)

// SetMarketSeed is called by the desktop before starting any workers.
// The relay proof is independent of the user's marketplace preference.
func (a *App) SetMarketSeed(files fs.FS) {
	a.catalog.seed = files
	if err := a.readBundledRelays(files); err != nil {
		a.suspendBundledRelays(context.Background(), err)
	}
}

// PrepareMarketSeed fetches a single immutable publication with the same
// public client and partition checks used by the desktop.
func PrepareMarketSeed(ctx context.Context, reader github.CatalogReader) ([]byte, error) {
	f, err := reader.Fetch(network.MarketRequest(ctx), github.ProjectCatalog, github.CatalogBinding{})
	if err != nil {
		return nil, err
	}
	if !officialSeed(f.CatalogBinding) {
		return nil, github.ErrCatalogIdentity
	}
	var header struct{ Revision int32 }
	if err := json.Unmarshal(f.Data, &header); err != nil {
		return nil, err
	}
	snapshot := catalog.Digest(f.Data)
	var relays []byte
	if f.SignedHead != emptyString {
		d, e := describeRelays(f.CatalogIndex)
		if e != nil || d.InvalidFile {
			return nil, github.ErrMarketHead
		}
		if d.File != nil {
			relays, e = readRelayFile(ctx, reader, f.Commit, *d.File)
			if e != nil {
				return nil, e
			}
		}
	}
	reader.Proof = publicationProof(f, snapshot)
	index, err := readStatsIndex(f.CatalogIndex, store.MarketCatalog, snapshot)
	if err != nil {
		return nil, err
	}
	var stats []byte
	if file := index.Extensions.Stats; file != nil && file.Version == marketStatsVersion {
		stats, err = reader.MarketStats(ctx, f.Commit, *file)
		if err != nil {
			return nil, err
		}
	}
	var listings []byte
	if header.Revision > listingBaselineRevision {
		listings, err = reader.MarketListings(ctx, f.Commit)
		if err != nil {
			return nil, err
		}
	}
	art, err := readMarketArtwork(ctx, reader, f.Commit, store.MarketCatalog, snapshot, nil, f.IconIndex)
	if err != nil {
		return nil, err
	}
	if len(art.Data) == emptyCount {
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
	}{
		{seedSource, meta}, {seedCatalog, f.Data}, {seedCatalogIndex, f.CatalogIndex},
		{seedRelays, relays},
		{seedStats, stats}, {seedIconIndex, art.Index}, {seedIcons, art.Data}, {seedListings, listings},
	} {
		if entry.data == nil {
			continue
		}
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
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	p, err := readMarketSeed(z, time.Time{})
	if err != nil {
		return err
	}
	if _, err = relaySeedFromZip(z, time.Now()); err != nil {
		return err
	}
	if p.statsUpdate != nil && p.statsUpdate.err != nil {
		return p.statsUpdate.err
	}
	art, err := readSeedArtwork(z, p.binding, p.proof)
	if err != nil {
		return err
	}
	pack, err := catalog.ReadIcons(bytes.NewReader(art.Data))
	if err != nil {
		return err
	}
	if pack.ID != p.binding.UUID || pack.Snapshot != p.binding.Hash {
		return catalog.ErrChanged
	}
	return validateSeedApps(catalog.Catalog{Packages: p.Packages, Display: p.displays}, pack)
}

// embed.FS and os.DirFS both support seeking. Open just the ZIP directory
// and the requested entries instead of copying the entire archive on startup.
func openMarketSeed(f fs.File) (*zip.Reader, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	r, ok := f.(io.ReaderAt)
	if !ok {
		return nil, errors.ErrUnsupported
	}
	return zip.NewReader(r, info.Size())
}

func readSeedFile(z *zip.Reader, name string, limit int64) ([]byte, error) {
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

func readSeedBinding(z *zip.Reader) (github.CatalogBinding, error) {
	meta, err := readSeedFile(z, seedSource, network.CatalogMetadataLimit)
	if err != nil {
		return github.CatalogBinding{}, err
	}
	var b github.CatalogBinding
	if json.Unmarshal(meta, &b) != nil || !officialSeed(b) {
		return github.CatalogBinding{}, github.ErrCatalogIdentity
	}
	return b, nil
}

func readMarketSeed(z *zip.Reader, now time.Time) (CatalogPreview, error) {
	b, err := readSeedBinding(z)
	if err != nil {
		return CatalogPreview{}, err
	}
	raw, err := readSeedFile(z, seedCatalog, catalog.MaxBytes)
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
	// Schedule the first remote check from import. Keep the original catalog
	// bytes, publication date and per-package observation timestamps intact.
	source := store.CatalogSource{RepoID: b.RepoID, OwnerID: b.OwnerID, Name: b.Name, Commit: b.Commit,
		Representation: b.Representation, ETag: b.ETag, Modified: b.Modified, Enabled: true, Success: now, Due: now.Add(marketPeriod)}
	p, err := parsedCatalogPreview(source, catalog.Catalog{}, raw, c)
	if err != nil {
		return CatalogPreview{}, err
	}
	index, err := p.bindSeedIndex(z, b)
	if err != nil {
		return CatalogPreview{}, err
	}
	if c.Schema == catalog.LegacySchemaVersion && index != nil {
		// Bad optional data must not prevent the embedded v1 list from
		// opening. ValidateMarketSeed still checks it strictly at build time.
		p.statsUpdate = readSeedStats(z, p, index)
	}
	listings, err := readSeedFile(z, seedListings, network.CatalogMetadataLimit)
	if err == nil && p.proof.Listings != nil {
		err = p.proof.Listings.Verify(listings)
	}
	if err == nil {
		p.listings, err = catalog.ReadListings(listings, p.binding.Hash, c)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return CatalogPreview{}, err
	}
	return p, nil
}

// A database upgraded from a legacy release can have the same list without
// the seed's root index. Bind that index to the accepted snapshot in both paths.
func (p *CatalogPreview) bindSeedIndex(z *zip.Reader, b github.CatalogBinding) ([]byte, error) {
	index, err := readSeedFile(z, seedCatalogIndex, network.CatalogMetadataLimit)
	if b.SignedHead != emptyString {
		if err != nil || github.CheckMarketArchive(b.SignedHead, b.Commit, index) != nil {
			return nil, github.ErrMarketHead
		}
		p.binding.MarketRelease = &store.MarketRelease{Head: b.SignedHead, Commit: b.Commit, Index: index}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.IndexSHA = catalog.Digest(index)
	if err := p.bindMarketProof(github.CatalogFile{CatalogBinding: b, CatalogIndex: index}); err != nil {
		return nil, err
	}
	if p.binding.UUID != store.MarketCatalog || p.proof.Commit != b.Commit {
		return nil, catalog.ErrChanged
	}
	return index, nil
}

func readSeedStats(z *zip.Reader, p CatalogPreview, raw []byte) *marketStatsUpdate {
	u := &marketStatsUpdate{binding: marketStatsBinding{Commit: p.binding.Commit, Independent: true}}
	index, err := readStatsIndex(raw, p.binding.UUID, p.binding.Hash)
	if err != nil {
		u.err = err
		return u
	}
	u.binding.Independent = false
	u.err = u.read(index, p.Packages, marketStatsBinding{}, func(file github.StatsFile) ([]byte, error) {
		data, err := readSeedFile(z, seedStats, network.CatalogMetadataLimit)
		if err != nil {
			return nil, err
		}
		return data, file.Verify(data)
	})
	return u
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

func (a *App) initialMarket(ctx context.Context, s store.CatalogSource, relays *relayBatch) (CatalogPreview, error) {
	remote := func() (CatalogPreview, error) {
		return a.readSourceFiles(ctx, s.Name, s, a.marketReader(), relays)
	}
	if saved, e := a.marketRelease(ctx); e != nil {
		return CatalogPreview{}, e
	} else if saved.Head != emptyString {
		return remote()
	}
	f, err := a.catalog.seed.Open(MarketSeedFile)
	if errors.Is(err, fs.ErrNotExist) {
		// Plain development builds have no seed.
		return remote()
	}
	if err != nil {
		return CatalogPreview{}, err
	}
	defer f.Close()
	z, err := openMarketSeed(f)
	if err != nil {
		return CatalogPreview{}, err
	}
	// A relay-only refresh may already have advanced the signed floor while
	// recommendations were disabled. Never try to install the older bundle.
	if latest := a.currentRelayState(); latest.root.Head != emptyString {
		b, err := readSeedBinding(z)
		if err != nil || latest.root.Head != b.SignedHead || latest.saved.Suspended || latest.corrupt {
			return remote()
		}
	}
	return readMarketSeed(z, a.catalogNow())
}

func readSeedArtwork(z *zip.Reader, s store.CatalogSource, proof github.MarketProof) (marketIconCache, error) {
	index, err := readSeedFile(z, seedIconIndex, catalog.IconPartBytes)
	if err != nil && (proof.IconsIndex != nil || !errors.Is(err, fs.ErrNotExist)) {
		return marketIconCache{}, err
	}
	data, err := readSeedFile(z, seedIcons, catalog.MaxIconsBytes)
	if err != nil {
		return marketIconCache{}, err
	}
	pack := marketIconCache{Commit: s.Commit, Index: index, Data: data, Complete: true}
	if err := pack.verify(s, proof); err != nil {
		return marketIconCache{}, err
	}
	return pack, nil
}

// Read the matching root before trusting any cached artwork on upgrade.
// The seed may add descriptors, but cannot replace an accepted publication.
func (a *App) restoreSeedIndexLocked(ctx context.Context, s *store.CatalogSource) error {
	c := &a.catalog
	if c.seed == nil || c.seedChecked == s.Commit || s.Name != github.ProjectCatalog {
		return nil
	}
	saved, err := a.marketRelease(ctx)
	if err != nil {
		return err
	}
	var prior github.MarketProof
	if saved.Head != emptyString {
		prior, err = archivedMarketProof(*s, saved)
	} else {
		prior, err = a.marketProof(ctx, s.Commit)
	}
	if err != nil {
		return err
	}
	stats := a.statsBinding(ctx)
	needStats := s.Schema == catalog.LegacySchemaVersion && (stats.Commit != s.Commit || stats.Snapshot != s.Hash || stats.Pending)
	if saved.Head != emptyString && !needStats {
		c.seedChecked = s.Commit
		return nil
	}
	f, err := c.seed.Open(MarketSeedFile)
	if errors.Is(err, fs.ErrNotExist) {
		c.seedChecked = s.Commit
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := openMarketSeed(f)
	if err != nil {
		// A damaged archive cannot invalidate a previously imported list.
		a.RecordEvent(marketIndexEvent, err)
		return nil
	}
	p, index, err := matchingSeedIndex(z, *s, prior)
	if err != nil {
		a.RecordEvent(marketIndexEvent, err)
		return nil
	}
	if index == nil {
		c.seedChecked = s.Commit
		return nil
	}
	if needStats {
		snapshot, err := readSnapshot(*s)
		if err != nil {
			return err
		}
		p.Packages = snapshot.Packages
		p.statsUpdate = readSeedStats(z, p, index)
	}
	if err := a.acceptSeedMetadataLocked(ctx, s, p, prior, saved); err != nil {
		return err
	}
	c.seedChecked = s.Commit
	return nil
}

// A verified web index is not a signed rollback floor. Bootstrap the floor
// with the authenticated seed, but never replace an installed signed head.
func (a *App) acceptSeedMetadataLocked(ctx context.Context, s *store.CatalogSource, p CatalogPreview, prior github.MarketProof, saved store.MarketRelease) error {
	if saved.Head == emptyString && (prior.Commit != s.Commit || p.binding.MarketRelease != nil) {
		if err := a.recheckArtworkLocked(ctx, &p.binding, p.proof); err != nil {
			return err
		}
		if err := a.Store.CheckCatalog(ctx, p.binding); err != nil {
			return err
		}
		s.Generation++
		a.acceptMarketIndexLocked(ctx, p)
	} else if p.statsUpdate != nil {
		a.saveMarketIndexStats(ctx, p.statsUpdate)
	} else {
		return nil
	}
	a.catalog.changes.Add(singleItem)
	return nil
}

// The list may have been committed on an earlier run that exited before
// artwork finished. Recover the matching publication without a network call.
func (a *App) bundledArtwork(s store.CatalogSource, proof github.MarketProof) (marketIconCache, error) {
	f, err := a.catalog.seed.Open(MarketSeedFile)
	if errors.Is(err, fs.ErrNotExist) {
		return marketIconCache{}, nil
	}
	if err != nil {
		return marketIconCache{}, err
	}
	defer f.Close()
	z, err := openMarketSeed(f)
	if err != nil {
		return marketIconCache{}, err
	}
	p, index, err := matchingSeedIndex(z, s, proof)
	if err != nil || p.binding.Commit != s.Commit {
		return marketIconCache{}, err
	}
	if index != nil {
		proof = p.proof
	}
	return readSeedArtwork(z, s, proof)
}

func matchingSeedIndex(z *zip.Reader, s store.CatalogSource, proof github.MarketProof) (CatalogPreview, []byte, error) {
	b, err := readSeedBinding(z)
	if err != nil || b.Commit != s.Commit {
		return CatalogPreview{}, nil, err
	}
	p := CatalogPreview{binding: s}
	index, err := p.bindSeedIndex(z, b)
	if err != nil {
		return CatalogPreview{}, nil, err
	}
	if index != nil {
		if proof.IndexSHA != emptyString && proof.IndexSHA != p.proof.IndexSHA ||
			(proof.IconsIndex != nil || proof.Icons != nil) && !sameArtworkProof(proof, p.proof) {
			return CatalogPreview{}, nil, network.ErrMarketFile
		}
	}
	return p, index, nil
}
