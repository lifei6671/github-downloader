package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	errExistingCatalog = "a software source is already subscribed"
	errCatalogRevision = "invalid catalog revision or digest"
	errCatalogWait     = "catalog refresh is cooling down"
	errCatalogPaused   = "catalog identity requires confirmation"
	marketPeriod       = 6 * time.Hour
	catalogPeriod      = 24 * time.Hour
	catalogJitter      = 3600
	catalogDelay       = 15 * time.Minute
	catalogTimeout     = time.Minute
)

var (
	ErrExistingCatalog = errors.New(errExistingCatalog)
	ErrCatalogRevision = errors.New(errCatalogRevision)
	ErrCatalogWait     = errors.New(errCatalogWait)
	ErrCatalogPaused   = errors.New(errCatalogPaused)
)

type CatalogPreview struct {
	metadata        *marketMetadataSync
	publicationHead string
	discoveryErr    error
	previousHead    string
	epoch           uint64
	replace         []store.CatalogSource
	ExistingID      int64
	Digest          string
	Local           bool
	Source          catalog.Source
	Revision        int32
	Packages        []catalog.Package
	Delta           catalog.Delta
	binding         store.CatalogSource
	items           []store.CatalogPackage
	displays        []catalog.Display
	statsUpdate     *marketStatsUpdate
	iconIndex       []byte
	repair          bool
	proof           github.MarketProof
	listings        map[string]int64
}

const previewIdentity = "%s   r%d   v%d/%d   #%d / #%d"

func (p CatalogPreview) Identity() string {
	return fmt.Sprintf(previewIdentity, p.binding.UUID, p.Revision, p.binding.Schema, p.binding.Match, p.binding.OwnerID, p.binding.RepoID)
}
func (p CatalogPreview) Repository() string { return p.binding.Name }

type CatalogItem struct {
	assetConflict    bool
	identityConflict bool
	cachedStatsAt    time.Time
	stats            MarketStats
	Market           catalog.MarketApp
	Package          catalog.Package
	Display          catalog.Display
	Verified         bool
}
type CatalogView struct {
	// A failed library batch can retain this view across a market opt-out.
	marketSession    uint64
	independentStats bool
	// Changes belongs to the same locked read as Binding and Items.
	Changes uint64
	// MarketUpdated marks a complete local view of an accepted refresh,
	// even when another file in the same sync failed.
	MarketUpdated bool `json:"-"`
	// A revoked pack must also be removed from already mounted views.
	ArtworkRevocations uint64
	// Closed after this revision's optional artwork transfer finishes or stops.
	ArtworkReady <-chan struct{} `json:"-"`
	Listed       map[string]int64
	Binding      store.CatalogSource
	Source       catalog.Source
	Items        []CatalogItem
	Icons        map[int64]catalog.ProjectIcon
	Repositories map[int64]RepositoryCache
}

type catalogSync struct {
	repairCancel       context.CancelFunc
	marketSession      uint64
	seedChecked        string
	marketRetry        time.Time
	repairCommit       string
	indexCommit        string
	iconIndex          []byte
	iconProof          github.MarketProof
	artworkRun         *artworkLoad
	artworkRevocations uint64
	artwork            *artworkSnapshot
	export             sync.Mutex
	maintenance        sync.Mutex
	changes            atomic.Uint64
	epoch              uint64
	mu                 sync.Mutex
	runs               map[int64]*catalogRun
	closed             bool
	wg                 sync.WaitGroup
	now                func() time.Time
	reader             github.HTTPDoer
	seed               fs.FS
}
type catalogRun struct {
	relays         relayBatch
	updatedCommit  string
	id, generation int64
	autoMarket     bool
	viewJoined     bool
	cancel         context.CancelFunc
	done           chan struct{}
	waiters        int
	err            error
}

func (a *App) catalogNow() time.Time {
	if a.catalog.now != nil {
		return a.catalog.now()
	}
	return time.Now().UTC()
}
func (a *App) catalogReader() github.CatalogReader {
	if a.catalog.reader != nil {
		return github.CatalogReader{HTTP: a.catalog.reader}
	}
	return github.CatalogReader{HTTP: a.Network, Raw: a.Network.RawCatalog}
}

func (a *App) marketReader() github.CatalogReader {
	reader := a.catalogReader()
	if a.catalog.reader != nil {
		// An injected reader owns both transports. Never escape to the live service.
		reader.Market, _ = a.catalog.reader.(github.MarketFiles)
		if raw, ok := a.catalog.reader.(interface {
			RawCatalog(context.Context, string, string, network.CatalogResource) (*http.Response, error)
		}); ok {
			reader.Raw = raw.RawCatalog
		}
	} else {
		reader.Market = a.Network.MarketRoutes()
	}
	return reader
}
func readSnapshot(s store.CatalogSource) (catalog.Catalog, error) {
	if catalog.Digest(s.Snapshot) != s.Hash {
		return catalog.Catalog{}, ErrCatalogRevision
	}
	c, e := catalog.Read(bytes.NewReader(s.Snapshot))
	if e != nil {
		return catalog.Catalog{}, e
	}
	if c.ID != s.UUID || c.Revision != s.Revision || c.Match != s.Match || c.Schema != s.Schema {
		return catalog.Catalog{}, ErrCatalogRevision
	}
	return c, nil
}
func indexSource(c catalog.Catalog) ([]store.CatalogPackage, error) {
	display := map[string]catalog.Display{}
	for _, d := range c.Display {
		display[d.ID] = d
	}
	items := make([]store.CatalogPackage, emptyCount, len(c.Packages))
	for _, p := range c.Packages {
		d := display[p.ID]
		definition, e := json.Marshal(p)
		if e != nil {
			return nil, e
		}
		result, e := json.Marshal(d)
		if e != nil {
			return nil, e
		}
		items = append(items, store.CatalogPackage{ID: p.ID, Definition: definition, Display: result, Hash: p.Hash(), DisplayHash: d.Hash()})
	}
	return items, nil
}
func (a *App) previewSource(ctx context.Context, name string, s store.CatalogSource) (CatalogPreview, error) {
	return a.readSource(ctx, name, s, a.catalogReader())
}

func (a *App) marketRelease(ctx context.Context) (store.MarketRelease, error) {
	var saved store.MarketRelease
	err := a.Store.Get(ctx, store.MarketReleaseKey, &saved)
	if errors.Is(err, sql.ErrNoRows) {
		return store.MarketRelease{}, nil
	}
	if err != nil {
		return saved, err
	}
	return saved, github.CheckMarketArchive(saved.Head, saved.Commit, saved.Index)
}

func archivedMarketProof(s store.CatalogSource, saved store.MarketRelease) (github.MarketProof, error) {
	if saved.Commit != s.Commit {
		return github.MarketProof{}, store.ErrCatalogStale
	}
	proof := publicationProof(github.CatalogFile{CatalogBinding: github.CatalogBinding{Commit: s.Commit, IndexSHA: catalog.Digest(saved.Index)}, CatalogIndex: saved.Index}, s.Hash)
	if proof.Commit != s.Commit {
		return github.MarketProof{}, github.ErrMarketHead
	}
	return proof, nil
}

func (a *App) repairMarket(ctx context.Context, reader github.CatalogReader, s store.CatalogSource, old catalog.Catalog, saved store.MarketRelease) (CatalogPreview, error) {
	p := CatalogPreview{binding: s}
	var err error
	if saved.Head != emptyString {
		p.proof, err = archivedMarketProof(s, saved)
	} else {
		p.proof, err = a.marketProof(ctx, s.Commit)
	}
	if err != nil {
		return CatalogPreview{}, err
	}
	if p.proof.Commit != s.Commit {
		return CatalogPreview{}, nil
	}
	p.repair = true
	reader.Proof = p.proof
	p.statsUpdate, err = a.fetchMarketStats(ctx, reader, s, old.Packages, saved.Index, true)
	if err != nil {
		return CatalogPreview{}, err
	}
	p.listings = a.fetchMarketListings(ctx, reader, s, old)
	return p, nil
}

// Reusing a list permits a transiently unavailable index, never a digest conflict.
func canDeferMarketIndex(ctx context.Context, err error) bool {
	return !errors.Is(err, network.ErrMarketFile) && network.RawFallback(ctx, err)
}

func (a *App) readSource(ctx context.Context, name string, s store.CatalogSource, reader github.CatalogReader) (CatalogPreview, error) {
	var relays relayBatch
	p, err := a.readSourceFiles(ctx, name, s, reader, &relays)
	if fileErr := relays.wait(); fileErr != nil {
		return p, errors.Join(err, fileErr)
	}
	return p, err
}

func (a *App) readSourceFiles(ctx context.Context, name string, s store.CatalogSource, reader github.CatalogReader, relays *relayBatch) (CatalogPreview, error) {
	var old catalog.Catalog
	var prior github.CatalogBinding
	if s.ID != unsetID {
		var e error
		started := time.Now()
		old, e = readSnapshot(s)
		network.RouteStep(ctx, network.MarketLocal, started, e)
		prior = github.CatalogBinding{RepoID: s.RepoID, OwnerID: s.OwnerID, Name: s.Name, Commit: s.Commit, ETag: s.ETag, Modified: s.Modified, Representation: s.Representation}
		if e != nil {
			prior.Commit = emptyString
			prior.ETag = emptyString
			prior.Modified = emptyString
		} else if reader.Market != nil && github.ValidCommit(s.Commit) && s.IsMarket() {
			prior.SnapshotHash = s.Hash
		}
	}
	var checkpoint store.MarketRelease
	if reader.Market != nil || network.IsMarketRequest(ctx) {
		var err error
		checkpoint, err = a.marketRelease(ctx)
		if err != nil {
			return CatalogPreview{}, err
		}
		prior.SignedHead = checkpoint.Head
		if checkpoint.Head != emptyString && checkpoint.Commit == prior.Commit && prior.SnapshotHash != emptyString {
			proof, err := archivedMarketProof(s, checkpoint)
			if err != nil {
				return CatalogPreview{}, err
			}
			prior.IndexSHA = proof.IndexSHA
		}
	}
	step := time.Now()
	var f github.CatalogFile
	var publication github.Publication
	var e, discovery error
	if reader.Market != nil || network.IsMarketRequest(ctx) {
		if repo, err := github.CatalogName(name); err != nil || !strings.EqualFold(repo, github.ProjectCatalog) {
			return CatalogPreview{}, github.ErrCatalogIdentity
		}
		publication, f, discovery, e = a.readPublication(ctx, reader, prior, checkpoint, false)
	} else {
		f, e = reader.Fetch(ctx, name, prior)
	}
	if e != nil {
		network.RouteStep(ctx, network.MarketFetch, step, e)
		if errors.Is(e, github.ErrMarketDiscovery) && s.Enabled && prior.SnapshotHash != emptyString {
			repair, err := a.repairMarket(ctx, reader, s, old, checkpoint)
			return repair, errors.Join(e, err)
		}
		return CatalogPreview{}, e
	}
	for {
		if publication.Head != emptyString {
			relays.start(ctx, a, reader, publication)
			f, e = a.fetchPublicationFiles(ctx, reader, prior, checkpoint, publication, f.Data)
		}
		network.RouteStep(ctx, network.MarketFetch, step, e)
		var preview CatalogPreview
		if e == nil && publication.Head != emptyString && !a.latestPreview(CatalogPreview{publicationHead: publication.Head}) {
			// A standalone refresh can supersede this root while Catalog
			// is in flight. Reuse the verified list, not its old descriptors.
			e = github.ErrMarketMoved
		}
		if e == nil {
			preview, e = a.previewFiles(ctx, reader, s, old, prior, checkpoint, f, publication.Head, discovery)
		}
		if publication.Head == emptyString || ctx.Err() != nil {
			return preview, e
		}
		// A relay-only refresh can advance the root while any of the
		// catalog, stats or listings requests are in flight. Stay inside
		// this run and its original context, without rediscovering HEAD.
		latest := a.currentRelayState()
		if latest.root.Sequence <= publication.Sequence || latest.saved.Suspended || latest.corrupt {
			return preview, e
		}
		if publication.Snapshot != latest.root.Snapshot || catalog.Digest(f.Data) != latest.root.Snapshot {
			f.Data = nil
		}
		publication, step, e = latest.root, time.Now(), nil
	}
}

func (a *App) previewFiles(ctx context.Context, reader github.CatalogReader, s store.CatalogSource, old catalog.Catalog, prior github.CatalogBinding, checkpoint store.MarketRelease, f github.CatalogFile, publicationHead string, discovery error) (CatalogPreview, error) {
	step := time.Now()
	previousSuccess := s.Success
	var e error
	now := a.catalogNow()
	previousCommit := s.Commit
	s.RepoID, s.OwnerID, s.Name, s.Commit = f.RepoID, f.OwnerID, f.Name, f.Commit
	s.ETag, s.Modified, s.Representation = f.ETag, f.Modified, f.Representation
	s.Success = now
	s.Retry = time.Time{}
	s.Reason = emptyString
	p := CatalogPreview{binding: s, Source: old.Source, Revision: old.Revision}
	next := old
	if f.Data != nil {
		next, e = catalog.Read(bytes.NewReader(f.Data))
		if e == nil {
			p, e = parsedCatalogPreview(s, old, f.Data, next)
		}
	} else if f.Commit != previousCommit || prior.Name != f.Name {
		// Persist a changed extension commit or canonical name even when the list is reused.
		p, e = parsedCatalogPreview(s, old, s.Snapshot, old)
	}
	network.RouteStep(ctx, network.MarketValidate, step, e)
	if e != nil {
		return CatalogPreview{}, e
	}
	if p.binding.IsMarket() {
		p.publicationHead, p.discoveryErr = publicationHead, discovery
		p.previousHead = prior.SignedHead
		reader.Proof = github.MarketProof{Commit: f.Commit, IndexSHA: f.IndexSHA}
		same := f.Commit == previousCommit
		if f.SignedHead != emptyString {
			if len(f.CatalogIndex) == emptyCount && f.Commit == checkpoint.Commit {
				f.CatalogIndex = checkpoint.Index
			}
			if e = github.CheckMarketArchive(f.SignedHead, f.Commit, f.CatalogIndex); e != nil {
				return CatalogPreview{}, e
			}
			if f.SignedHead != checkpoint.Head {
				p.binding.MarketRelease = &store.MarketRelease{Head: f.SignedHead, Commit: f.Commit, Index: f.CatalogIndex}
			}
		}
		if same && len(f.CatalogIndex) == emptyCount {
			saved, err := a.marketProof(ctx, f.Commit)
			if err != nil {
				return CatalogPreview{}, err
			}
			if saved.Commit == f.Commit && (f.IndexSHA == emptyString || saved.IndexSHA == f.IndexSHA) {
				reader.Proof = saved
			} else if reader.Market != nil {
				// Recover all descriptors together, including older publications
				// whose index is available only from the official Raw endpoint.
				work, cancel := marketMetadataContext(ctx)
				f.CatalogIndex, e = reader.MarketListIndex(work, f.Commit)
				cancel()
				if e != nil {
					if !canDeferMarketIndex(ctx, e) {
						return CatalogPreview{}, e
					}
					a.RecordEvent(marketIndexEvent, e)
				}
				same = false
			}
		}
		if len(f.CatalogIndex) != emptyCount {
			if e = p.bindMarketProof(f); e != nil {
				return CatalogPreview{}, e
			}
			if p.proof.Commit != f.Commit {
				if f.SignedHead != emptyString {
					return CatalogPreview{}, github.ErrMarketHead
				}
				return CatalogPreview{}, catalog.ErrChanged
			}
			reader.Proof = p.proof
		}
		var files sync.WaitGroup
		if f.SignedHead != emptyString {
			reader.MetadataCache = a.Store
			ctx = network.WithMarketFile(ctx)
			if a.currentRelayState().saved.Managed {
				p.metadata = a.prepareMarketMetadata(ctx, p, f.CatalogIndex)
			}
			files.Go(func() {
				if !a.latestPreview(CatalogPreview{publicationHead: publicationHead}) {
					return
				}
				if p.metadata != nil && p.metadata.listings.key != emptyString {
					if p.metadata.listings.err == nil {
						p.listings, p.metadata.listings.err = a.readMarketListings(ctx, reader, p.binding, next)
					}
				} else {
					p.listings = a.fetchMarketListings(ctx, reader, p.binding, next)
				}
			})
		}
		if publicationHead != emptyString && !a.latestPreview(CatalogPreview{publicationHead: publicationHead}) {
			e = github.ErrMarketMoved
		} else if p.metadata == nil || p.metadata.stats.err == nil {
			p.statsUpdate, e = a.fetchMarketStats(ctx, reader, p.binding, next.Packages, f.CatalogIndex, same)
			if p.metadata != nil && p.statsUpdate != nil {
				p.metadata.stats.err = p.statsUpdate.err
			}
		}
		files.Wait()
		if e != nil {
			return CatalogPreview{}, e
		}
		p.iconIndex = f.IconIndex
		if f.SignedHead == emptyString {
			p.listings = a.fetchMarketListings(ctx, reader, p.binding, next)
		}
		if discovery != nil {
			p.binding.Success = previousSuccess
			p.binding.Due = now.Add(catalogDelay)
			p.binding.Retry = catalogRetryAt(discovery)
			p.binding.Reason = github.ErrMarketDiscovery.Error()
		} else {
			p.binding.Due = now.Add(marketPeriod)
		}
		if p.metadata != nil {
			p.binding.Due = p.metadata.nextCheck(now, p.binding.Due)
		}
	} else {
		p.binding.Due = now.Add(catalogPeriod + time.Duration(s.RepoID%catalogJitter)*time.Second)
	}
	return p, nil
}
func parsedCatalogPreview(s store.CatalogSource, old catalog.Catalog, data []byte, next catalog.Catalog) (CatalogPreview, error) {
	digest := catalog.Digest(data)
	if s.ID != unsetID {
		if s.UUID != next.ID {
			return CatalogPreview{}, github.ErrCatalogIdentity
		}
		if s.Revision > next.Revision || s.Revision == next.Revision && digest != s.Hash {
			return CatalogPreview{}, ErrCatalogRevision
		}
	}
	diff, e := catalog.Diff(old, next)
	if e != nil {
		return CatalogPreview{}, e
	}
	items, e := indexSource(next)
	if e != nil {
		return CatalogPreview{}, e
	}
	s.UUID, s.Revision, s.Schema, s.Match = next.ID, next.Revision, next.Schema, next.Match
	s.Hash, s.Snapshot = digest, data
	return CatalogPreview{Local: s.Local, Digest: digest, Source: next.Source, Revision: next.Revision, Packages: next.Packages, Delta: diff, binding: s, items: items, displays: next.Display}, nil
}
func (a *App) beginPreview() uint64 {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	a.catalog.epoch++
	return a.catalog.epoch
}
func (a *App) PreviewCatalog(ctx context.Context, input string) (CatalogPreview, error) {
	epoch := a.beginPreview()
	reader := a.catalogReader()
	if name, err := github.CatalogName(input); err == nil && strings.EqualFold(name, github.ProjectCatalog) {
		// Rebinding must not sidestep a previously accepted signed publication.
		saved, e := a.marketRelease(ctx)
		if e != nil {
			return CatalogPreview{}, e
		}
		if saved.Head != emptyString || a.currentRelayState().root.Head != emptyString {
			reader = a.marketReader()
			ctx = network.MarketRequest(ctx)
		}
	}
	p, e := a.readSource(ctx, input, store.CatalogSource{Enabled: true}, reader)
	if e != nil {
		return p, e
	}
	p.epoch = epoch
	list, e := a.Store.CatalogSources(ctx)
	for _, s := range list {
		if !s.Local && s.RepoID == p.binding.RepoID {
			p.ExistingID = s.ID
		}
	}
	return p, e
}
func (a *App) PreviewFile(ctx context.Context, path string, target int64) (CatalogPreview, error) {
	epoch := a.beginPreview()
	info, e := os.Lstat(path)
	if e != nil {
		return CatalogPreview{}, e
	}
	if !info.Mode().IsRegular() || info.Size() > catalog.MaxBytes {
		return CatalogPreview{}, catalog.ErrInvalid
	}
	f, e := os.Open(path)
	if e != nil {
		return CatalogPreview{}, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, catalog.MaxBytes+singleItem))
	if e != nil {
		return CatalogPreview{}, e
	}
	s := store.CatalogSource{Local: true}
	var old catalog.Catalog
	if target != unsetID {
		s, e = a.Store.CatalogSource(ctx, target)
		if e != nil {
			return CatalogPreview{}, e
		}
		if !s.Local {
			return CatalogPreview{}, store.ErrCatalogStale
		}
		old, e = readSnapshot(s)
		if e != nil {
			return CatalogPreview{}, e
		}
	}
	next, e := catalog.Read(bytes.NewReader(data))
	if e != nil {
		return CatalogPreview{}, e
	}
	p, e := parsedCatalogPreview(s, old, data, next)
	if errors.Is(e, github.ErrCatalogIdentity) {
		p, e = parsedCatalogPreview(store.CatalogSource{Local: true}, catalog.Catalog{}, data, next)
	}
	if e != nil {
		return p, e
	}
	list, err := a.Store.CatalogSources(ctx)
	if err != nil {
		return CatalogPreview{}, err
	}
	for _, src := range list {
		if src.Local && src.Hash == p.Digest && src.ID != target {
			p.ExistingID = src.ID
			break
		}
	}
	p.binding.Name = p.Source.Name
	p.epoch = epoch
	return p, nil
}

// PreviewBinding requires a fresh, independently fetched remote identity.
// The old source is retired atomically only after explicit confirmation.
func (a *App) PreviewBinding(ctx context.Context, id int64, input string) (CatalogPreview, error) {
	s, e := a.Store.CatalogSource(ctx, id)
	if e != nil {
		return CatalogPreview{}, e
	}
	p, e := a.PreviewCatalog(ctx, input)
	if e != nil {
		return p, e
	}
	if p.ExistingID != unsetID && p.ExistingID != id {
		return p, ErrExistingCatalog
	}
	if !s.Local && s.RepoID != p.binding.RepoID || s.Local && s.UUID != p.Source.ID {
		return p, github.ErrCatalogIdentity
	}
	if s.UUID == p.Source.ID {
		if s.Revision > p.Revision || s.Revision == p.Revision && s.Hash != p.Digest {
			return p, ErrCatalogRevision
		}
		old, e := readSnapshot(s)
		if e != nil {
			return p, e
		}
		next, e := readSnapshot(p.binding)
		if e != nil {
			return p, e
		}
		p.Delta, e = catalog.Diff(old, next)
		if e != nil {
			return p, e
		}
	}
	p.replace = []store.CatalogSource{s}
	return p, nil
}
func (a *App) ConfirmCatalog(ctx context.Context, p CatalogPreview) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	c := p.binding
	if a.catalog.closed || c.UUID == emptyString || p.items == nil {
		return store.ErrCatalogStale
	}
	list, e := a.Store.CatalogSources(ctx)
	if e != nil {
		return e
	}
	for _, s := range list {
		if s.ID == c.ID || len(p.replace) > emptyCount && s.ID == p.replace[firstIndex].ID {
			continue
		}
		if !c.Local && !s.Local && s.RepoID == c.RepoID || c.Local && s.Local && c.Hash == s.Hash {
			return ErrExistingCatalog
		}
	}
	if p.epoch != a.catalog.epoch {
		return store.ErrCatalogStale
	}
	if c.IsMarket() {
		if !a.latestPreview(p) {
			return store.ErrCatalogStale
		}
		saved, err := a.marketRelease(ctx)
		if err != nil {
			return err
		}
		if saved.Head != p.previousHead {
			return store.ErrCatalogStale
		}
		if err := a.recheckArtworkLocked(ctx, &c, p.proof); err != nil {
			return err
		}
	}
	if e = a.Store.ReplaceCatalog(ctx, c, p.items, p.replace...); e != nil {
		return e
	}
	if c.IsMarket() {
		p.binding = c
		a.acceptMarketIndexLocked(ctx, p)
	} else {
		a.saveMarketListings(ctx, p)
	}
	for _, old := range p.replace {
		a.stopSource(old.ID)
	}
	a.catalog.epoch++
	a.catalog.changes.Add(singleItem)
	return nil
}
func (a *App) stopSource(id int64) {
	if r := a.catalog.runs[id]; r != nil {
		r.cancel()
		delete(a.catalog.runs, id)
	}
}
func (a *App) RebuildCatalog(ctx context.Context, ids ...int64) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	s, e := a.Store.CatalogSource(ctx, ids...)
	if e != nil {
		return e
	}
	c, e := readSnapshot(s)
	if e != nil {
		return e
	}
	items, e := indexSource(c)
	if e != nil {
		return e
	}
	return a.Store.ReplaceCatalog(ctx, s, items)
}
func decodeCatalogItem(p store.CatalogPackage) (CatalogItem, error) {
	var item CatalogItem
	if e := json.Unmarshal(p.Definition, &item.Package); e != nil {
		return item, e
	}
	if e := json.Unmarshal(p.Display, &item.Display); e != nil {
		return item, e
	}
	if item.Package.ID != p.ID || item.Display.ID != p.ID {
		return CatalogItem{}, ErrCatalogRevision
	}
	item.Verified = p.VerifiedRepo > unsetID
	item.identityConflict = p.VerifiedRepo == store.CatalogIdentityConflict
	item.useDisplayStats()
	return item, nil
}
func (a *App) CatalogView(ctx context.Context, ids ...int64) (CatalogView, error) {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	s, e := a.Store.CatalogSource(ctx, ids...)
	if e != nil {
		return CatalogView{}, e
	}
	if s.IsMarket() && a.Preferences().Recommendations {
		if e = a.restoreSeedIndexLocked(ctx, &s); e != nil {
			return CatalogView{}, e
		}
	}
	view := CatalogView{Binding: s, Changes: a.CatalogChanges(), marketSession: a.catalog.marketSession}
	if catalog.Digest(s.Snapshot) != s.Hash {
		return CatalogView{}, ErrCatalogRevision
	}
	var header struct {
		catalog.Source
		Revision int32  `json:"revision"`
		Updated  string `json:"updated_at"`
	}
	if e = json.Unmarshal(s.Snapshot, &header); e != nil {
		return CatalogView{}, e
	}
	if !header.Source.Supported() {
		return CatalogView{}, catalog.ErrVersion
	}
	if header.ID != s.UUID || header.Schema != s.Schema || header.Match != s.Match || header.Revision != s.Revision {
		return CatalogView{}, ErrCatalogRevision
	}
	view.Source = header.Source
	view.Binding.Snapshot = nil
	rows, e := a.Store.CatalogPage(ctx, s.ID, emptyString, catalog.MaxPackages)
	if e != nil {
		return CatalogView{}, e
	}
	for _, r := range rows {
		item, e := decodeCatalogItem(r)
		if e != nil {
			return CatalogView{}, e
		}
		view.Items = append(view.Items, item)
	}
	if view.OfficialMarket() {
		a.marketListings(ctx, &view, header.Updated)
	}
	return view, nil
}
func (i CatalogItem) Matches(search, category string, platform catalog.Platform) bool {
	p := i.Package
	if category != emptyString && category != p.Category {
		return false
	}
	if platform != catalog.AnyOS && platform != emptyString {
		found := false
		for _, f := range p.Profiles {
			if f.OS == platform || f.OS == catalog.AnyOS {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	for _, text := range append([]string{p.Name, p.Description, p.Repository.Owner + slash + p.Repository.Name}, p.Tags...) {
		if strings.Contains(strings.ToLower(text), needle) {
			return true
		}
	}
	return false
}
func (a *App) ChangeCatalog(ctx context.Context, source store.CatalogSource, remove bool) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	s, e := a.Store.CatalogSource(ctx, source.ID)
	if e != nil {
		return e
	}
	if s.ID != source.ID || s.Generation != source.Generation {
		return store.ErrCatalogStale
	}
	a.stopSource(s.ID)
	if remove {
		a.catalog.epoch++
		e = a.Store.RemoveCatalog(ctx, s)
	} else {
		if s.Local {
			return ErrCatalogPaused
		}
		s.Enabled = !s.Enabled
		if s.Enabled && s.Reason == github.ErrCatalogIdentity.Error() {
			return ErrCatalogPaused
		}
		e = a.Store.CheckCatalog(ctx, s)
	}
	if e == nil {
		a.catalog.changes.Add(singleItem)
	}
	return e
}
func (a *App) closeCatalog() {
	a.catalog.mu.Lock()
	a.catalog.closed = true
	if a.catalog.repairCancel != nil {
		a.catalog.repairCancel()
	}
	a.stopArtworkLocked()
	for id := range a.catalog.runs {
		a.stopSource(id)
	}
	a.catalog.mu.Unlock()
	a.catalog.wg.Wait()
}

// A relay deadline belongs to its operator. It must not suspend future
// official checks, including the first check after a route change.
func catalogRetryAt(err error) time.Time {
	var status *network.StatusError
	if errors.As(err, &status) && status.RelayID != emptyString {
		return time.Time{}
	}
	return network.RetryAt(err)
}

func catalogRefreshDue(s store.CatalogSource, now time.Time) bool {
	return s.Enabled && catalogRefreshReady(s, now)
}

// A paused market can resume before its next periodic check. Failed checks
// retain their retry deadlines across both maintenance and re-enabling.
func catalogRefreshReady(s store.CatalogSource, now time.Time) bool {
	if now.Before(s.Retry) {
		return false
	}
	if s.IsMarket() && s.Reason == emptyString {
		// Older builds stored a daily deadline.
		return !s.Enabled || !now.Before(s.Success.Add(marketPeriod)) || s.Due.After(s.Success) && !now.Before(s.Due)
	}
	return !now.Before(s.Due)
}

func (p Preferences) autoRefreshCatalog(s store.CatalogSource) bool {
	if s.RepoID == store.MarketRepository {
		return s.IsMarket() && p.Recommendations
	}
	return p.Library.Auto
}

func (a *App) RefreshCatalog(ctx context.Context, manual bool, ids ...int64) error {
	_, err := a.refreshCatalog(ctx, manual, ids...)
	return err
}

// The accepted market commit belongs to this run, independent of errors
// from other files and changes announced by concurrent catalog operations.
func (a *App) refreshCatalog(ctx context.Context, manual bool, ids ...int64) (string, error) {
	if !manual {
		if !a.catalog.maintenance.TryLock() {
			return emptyString, nil
		}
		defer a.catalog.maintenance.Unlock()
	}
	var s store.CatalogSource
	var e error
	if manual || len(ids) != emptyCount {
		s, e = a.Store.CatalogSource(ctx, ids...)
	} else {
		var exclude int64
		if !a.Preferences().Recommendations {
			exclude = store.MarketRepository
		}
		s, e = a.Store.NextCatalog(ctx, a.catalogNow(), exclude)
	}
	if s.Local {
		return emptyString, ErrCatalogPaused
	}
	if !manual && errors.Is(e, sql.ErrNoRows) {
		return emptyString, nil
	}
	if e != nil {
		return emptyString, e
	}
	now := a.catalogNow()
	if !manual && !catalogRefreshDue(s, now) {
		return emptyString, nil
	}
	if now.Before(s.Retry) {
		// Older builds persisted anonymous REST exhaustion as a source-wide
		// wait. Only accept a matching, still-enforced API deadline.
		legacyAPIWait := manual && s.IsMarket() && strings.EqualFold(s.Name, github.ProjectCatalog) &&
			s.Reason == network.ErrBudget.Error() && s.Retry.Equal(a.Network.CoreAPIRetryAt(unsetID))
		if !legacyAPIWait {
			return emptyString, ErrCatalogWait
		}
		network.RouteResult(ctx, network.MarketAPILimited, network.ErrBudget)
	}
	if s.Reason == github.ErrCatalogIdentity.Error() && !(manual && s.IsMarket() && strings.EqualFold(s.Name, github.ProjectCatalog) && a.Preferences().Recommendations) {
		return emptyString, ErrCatalogPaused
	}
	a.catalog.mu.Lock()
	if a.catalog.closed {
		a.catalog.mu.Unlock()
		return emptyString, context.Canceled
	}
	if !manual && !a.Preferences().autoRefreshCatalog(s) {
		a.catalog.mu.Unlock()
		return emptyString, nil
	}
	if s.IsMarket() && a.Preferences().Recommendations {
		if err := a.restoreSeedIndexLocked(ctx, &s); err != nil {
			a.catalog.mu.Unlock()
			return emptyString, err
		}
	}
	run := a.startCatalogLocked(ctx, s, manual)
	return a.waitCatalog(ctx, run)
}

// Releases catalog.mu before waiting. Only the last departing waiter cancels
// the work. The first market sync shares the same lifetime under unsetID.
func (a *App) startCatalogLocked(ctx context.Context, s store.CatalogSource, manual bool) *catalogRun {
	if a.catalog.runs == nil {
		a.catalog.runs = make(map[int64]*catalogRun)
	}
	r := a.catalog.runs[s.ID]
	if r == nil || r.id != s.ID || r.generation != s.Generation {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), catalogTimeout)
		if !manual {
			work = network.Background(work)
		}
		autoMarket := !manual && s.RepoID == store.MarketRepository
		r = &catalogRun{autoMarket: autoMarket, id: s.ID, generation: s.Generation, cancel: cancel, done: make(chan struct{})}
		a.catalog.runs[s.ID] = r
		a.catalog.wg.Go(func() { a.syncCatalog(work, s, r, manual) })
	}
	r.waiters++
	a.catalog.mu.Unlock()
	return r
}

func (a *App) waitCatalog(ctx context.Context, r *catalogRun) (string, error) {
	select {
	case <-r.done:
		return r.updatedCommit, r.err
	case <-ctx.Done():
		a.catalog.mu.Lock()
		r.waiters--
		if r.waiters == emptyCount {
			if a.catalog.runs[r.id] == r {
				delete(a.catalog.runs, r.id)
			}
			r.cancel()
		}
		a.catalog.mu.Unlock()
		return emptyString, ctx.Err()
	}
}

func (a *App) CatalogChanges() uint64 { return a.catalog.changes.Load() }
func (a *App) syncCatalog(ctx context.Context, s store.CatalogSource, r *catalogRun, manual bool) {
	market := s.IsMarket() || s.ID == unsetID && strings.EqualFold(s.Name, github.ProjectCatalog)
	if market {
		ctx = network.WithRouteLog(network.MarketRequest(ctx), emptyString, a.recordRoute)
	}
	marketRefresh := manual && s.IsMarket() && strings.EqualFold(s.Name, github.ProjectCatalog)
	reverify := marketRefresh && s.Reason == github.ErrCatalogIdentity.Error()
	prior := s
	if reverify {
		// Force a complete read and verify the pinned identity and revision again.
		prior.Commit, prior.ETag, prior.Modified = emptyString, emptyString, emptyString
	}
	var p CatalogPreview
	var e error
	if s.ID == unsetID && !manual && a.catalog.seed != nil {
		p, e = a.initialMarket(ctx, s, &r.relays)
	} else if market {
		p, e = a.readSourceFiles(ctx, s.Name, prior, a.marketReader(), &r.relays)
	} else {
		p, e = a.previewSource(ctx, s.Name, prior)
	}
	if e == nil && marketRefresh {
		if !p.binding.IsMarket() || p.binding.Name != github.ProjectCatalog {
			e = github.ErrCatalogIdentity
		} else {
			p.binding.Enabled = true
		}
	}
	defer close(r.done)
	if market {
		start := time.Now()
		defer func() {
			network.RouteStep(ctx, network.MarketSave, start, r.err)
			stage := network.MarketDone
			if r.err == nil && p.items == nil {
				stage = network.MarketCache
			}
			network.RouteResult(ctx, stage, r.err)
		}()
	}
	defer r.cancel()
	// The marketplace transaction and its change notification are independent
	// of the relay file. Only callers waiting for the entire sync join it.
	defer func() {
		if err := r.relays.wait(); err != nil {
			r.err = errors.Join(r.err, err)
		}
		a.catalog.mu.Lock()
		if a.catalog.runs[s.ID] == r {
			delete(a.catalog.runs, s.ID)
		}
		a.catalog.mu.Unlock()
	}()
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if a.catalog.runs[s.ID] != r || a.catalog.closed {
		r.err = context.Canceled
		return
	}
	if market && e == nil && !a.latestPreview(p) {
		e = github.ErrMarketMoved
	}
	if p.discoveryErr != nil {
		defer func() { r.err = errors.Join(r.err, p.discoveryErr) }()
	}
	if s.ID == unsetID {
		r.viewJoined = r.waiters > singleItem
		r.err = a.finishInitialMarket(ctx, p, e)
		return
	}
	if errors.Is(ctx.Err(), context.Canceled) || !manual && !a.Preferences().autoRefreshCatalog(s) {
		r.err = context.Canceled
		return
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		e = context.DeadlineExceeded
		// The last waiter didn't cancel. Persist the timeout on the live binding.
		write, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		ctx = write
	}
	if market {
		a.catalog.repairCommit = emptyString
	}
	if e != nil {
		if errors.Is(e, catalog.ErrVersion) || s.Reason == catalog.ErrVersion.Error() {
			s.Reason = catalog.ErrVersion.Error()
		} else if reason := network.TLSReason(e); reason != emptyString {
			s.Reason = string(reason)
		} else {
			s.Reason = e.Error()
		}
		s.Due = a.catalogNow().Add(catalogDelay)
		s.Retry = catalogRetryAt(e)
		if errors.Is(e, network.ErrBackgroundBudget) {
			if s.Retry.After(s.Due) {
				s.Due = s.Retry
			}
			s.Retry = time.Time{}
		}
		if reverify || errors.Is(e, github.ErrCatalogIdentity) {
			s.Enabled = false
			s.Reason = github.ErrCatalogIdentity.Error()
		}
		writeErr := a.Store.CheckCatalog(ctx, s)
		r.err = errors.Join(e, writeErr)
		if writeErr == nil && p.repair && s.Enabled && errors.Is(e, github.ErrMarketDiscovery) {
			a.catalog.repairCommit = s.Commit
			a.acceptMarketIndexLocked(ctx, p)
		}
		a.catalog.changes.Add(singleItem)
		return
	}
	if market && p.publicationHead != emptyString && s.Enabled && p.items == nil && s.Commit == p.binding.Commit && p.binding.MarketRelease == nil {
		r.err = a.Store.TouchMarket(ctx, p.binding)
		if r.err == nil {
			// Signed listings can be replayed from the verified byte cache on
			// every check. Skip an identical projection, but repair a missing one.
			if p.listings != nil {
				var saved map[string]int64
				if err := a.Store.Get(ctx, marketListingDatesKey, &saved); err == nil && maps.Equal(saved, p.listings) {
					p.listings = nil
				}
			}
			var repaired bool
			repaired, r.err = a.acceptMarketIndexLocked(ctx, p)
			// A repaired sidecar or a changed discovery error affects the
			// mounted list without invalidating existing download selections.
			if repaired || s.Reason != p.binding.Reason {
				r.updatedCommit = p.binding.Commit
				a.catalog.changes.Add(singleItem)
			}
		}
		return
	}
	if market && s.Commit == p.binding.Commit {
		if r.err = a.recheckArtworkLocked(ctx, &p.binding, p.proof); r.err != nil {
			return
		}
	}
	if p.items == nil {
		r.err = a.Store.CheckCatalog(ctx, p.binding)
	} else {
		r.err = a.Store.ReplaceCatalog(ctx, p.binding, p.items)
	}
	if market && r.err == nil {
		r.updatedCommit = p.binding.Commit
		_, r.err = a.acceptMarketIndexLocked(ctx, p)
	}
	a.catalog.changes.Add(singleItem)
}
