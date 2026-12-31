package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketIconCacheKey = store.MarketArtworkKey
	marketIconEvent    = "market_icons"
	marketIconTimeout  = 90 * time.Second
)

type marketIconCache struct {
	Commit   string
	Data     []byte
	Index    []byte `json:",omitempty"`
	Complete bool
	Rejected bool `json:",omitempty"`
}

func verifyArtworkFile(file *github.MarketFile, data []byte) error {
	if file == nil {
		return nil
	}
	if file.Version != marketIndexVersion || !file.Valid() {
		return github.ErrCatalog
	}
	return file.Verify(data)
}

// A compatibility pack and the full partitioned pack have distinct digests.
// Only a small provisional cache may use the compatibility descriptor when
// the publisher also declares an index.
func (pack marketIconCache) verify(s store.CatalogSource, proof github.MarketProof) error {
	if proof.IconsIndex == nil && proof.Icons != nil {
		return verifyArtworkFile(proof.Icons, pack.Data)
	}
	if pack.Index != nil {
		if err := verifyArtworkFile(proof.IconsIndex, pack.Index); err != nil {
			return err
		}
		return catalog.VerifyIconPack(pack.Index, s.UUID, s.Hash, pack.Data)
	}
	if proof.IconsIndex != nil && (pack.Complete || len(pack.Data) > catalog.IconPartBytes || proof.Icons == nil) {
		return network.ErrMarketFile
	}
	return verifyArtworkFile(proof.Icons, pack.Data)
}

func readMarketArtwork(ctx context.Context, reader github.CatalogReader, commit, id, snapshot string, cached, index []byte) (marketIconCache, error) {
	ctx, cancel := context.WithTimeout(network.MarketRequest(ctx), marketIconTimeout)
	defer cancel()
	proof := reader.Proof
	if proof.Commit == commit && proof.IndexSHA != emptyString {
		ctx = network.WithMarketFile(ctx)
	}
	if index != nil && (proof.IconsIndex == nil && proof.Icons != nil || verifyArtworkFile(proof.IconsIndex, index) != nil) {
		index = nil
	}
	if index == nil {
		var err error
		index, err = reader.MarketIconIndex(ctx, commit)
		if err != nil {
			return marketIconCache{}, err
		}
	} else {
		network.RouteStep(ctx, network.MarketIndexReuse, time.Now(), nil)
	}
	if index == nil {
		data, err := reader.MarketIcons(ctx, commit)
		return marketIconCache{Commit: commit, Data: data, Complete: reader.Market == nil || proof.Icons != nil}, err
	}
	data, err := catalog.JoinIconParts(ctx, index, id, snapshot, cached, func(ctx context.Context, n int, digest string) ([]byte, error) {
		part := network.WithRoutePart(ctx, n)
		data, err := reader.MarketIconPart(part, commit, n, digest)
		network.RouteResult(part, network.MarketPartDone, err)
		return data, err
	})
	return marketIconCache{Commit: commit, Data: data, Index: index, Complete: true}, err
}

type marketRecord struct {
	info          catalog.MarketApp
	assetConflict bool
}

// Keep decoded artwork only for the matching on-disk cache generation.
type artworkSnapshot struct {
	commit, hash, uuid string
	revision           uint64
	provisional        bool
	icons              map[catalog.Repository]catalog.ProjectIcon
	apps               map[string]catalog.MarketApp
}

type artworkLoad struct {
	commit string
	cancel context.CancelFunc
	done   chan struct{}
}

func sameArtworkFile(a, b *github.MarketFile) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sameArtworkProof(a, b github.MarketProof) bool {
	return sameArtworkFile(a.Icons, b.Icons) && sameArtworkFile(a.IconsIndex, b.IconsIndex)
}

// The same commit may gain trusted descriptors while a legacy read is
// in flight. Check both under catalog.mu before publishing the result.
func (c *catalogSync) acceptsPack(commit string, proof github.MarketProof) bool {
	return c.iconProof.Commit != commit || sameArtworkProof(c.iconProof, proof)
}

// Called with catalog.mu held after the matching list was committed.
// Report successful metadata writes even if another file failed.
func (a *App) acceptMarketIndexLocked(ctx context.Context, p CatalogPreview) (bool, error) {
	c := &a.catalog
	if p.discoveryErr != nil && p.publicationHead != emptyString {
		// The immutable files were authenticated and committed even though
		// discovery failed. Artwork must follow the newly installed commit.
		c.repairCommit = p.binding.Commit
	}
	if p.binding.RejectedArtwork != nil {
		c.artworkRevocations++
	}
	if c.indexCommit != p.binding.Commit {
		c.indexCommit, c.iconIndex, c.iconProof = p.binding.Commit, nil, github.MarketProof{}
	}
	changed := p.proof.Commit != emptyString && !sameArtworkProof(c.iconProof, p.proof)
	if run := c.artworkRun; run != nil && (run.commit != p.binding.Commit || changed) {
		a.stopArtworkLocked()
	}
	// A newly recovered descriptor also applies to the warm cache and to
	// downloads that consult it before the next view has loaded.
	if changed && c.artwork != nil && c.artwork.commit == p.binding.Commit {
		c.artwork = nil
	}
	if p.proof.Commit != emptyString {
		c.iconProof = p.proof
	}
	if changed {
		c.iconIndex = nil
	} else if p.iconIndex != nil {
		c.iconIndex = p.iconIndex
	}
	listings := a.saveMarketListings(ctx, p)
	stats := a.saveMarketIndexStats(ctx, p.statsUpdate)
	if p.binding.Schema == catalog.SchemaVersion && p.items != nil {
		if err := a.savePublishedMarketStats(ctx, p); err != nil {
			a.RecordEvent(marketStatsEvent, err)
		}
	}
	repaired := p.listings != nil && listings == nil || p.statsUpdate != nil && stats == nil
	if p.metadata != nil {
		return repaired, errors.Join(p.metadata.listings.finish(ctx, a, listings), p.metadata.stats.finish(ctx, a, stats))
	}
	return repaired, nil
}

// Maintenance can advance without ever opening the list. Commit a rejection
// with newly recovered descriptors under the same lock as artwork writers.
func (a *App) recheckArtworkLocked(ctx context.Context, s *store.CatalogSource, proof github.MarketProof) error {
	if s.MarketProof == nil || proof.Icons == nil && proof.IconsIndex == nil ||
		a.catalog.iconProof.Commit == s.Commit && sameArtworkProof(a.catalog.iconProof, proof) {
		return nil
	}
	var cache marketIconCache
	if err := a.Store.Get(ctx, marketIconCacheKey, &cache); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if cache.Commit != s.Commit || cache.Rejected {
		return nil
	}
	if err := cache.verify(*s, proof); err != nil {
		a.RecordEvent(marketIconEvent, err)
		s.RejectedArtwork, err = rejectedArtwork(s.Commit)
		return err
	}
	return nil
}

func (a *App) saveArtworkStats(ctx context.Context, s store.CatalogSource, saved *artworkSnapshot) {
	if s.Schema != catalog.LegacySchemaVersion || saved == nil || len(saved.apps) == emptyCount || a.independentMarketStats(ctx, s) {
		return
	}
	pack := catalog.IconPack{Apps: make([]catalog.MarketApp, emptyCount, len(saved.apps))}
	for _, info := range saved.apps {
		pack.Apps = append(pack.Apps, info)
	}
	if err := a.saveLegacyMarketStats(ctx, pack); err != nil {
		a.RecordEvent(marketStatsEvent, err)
	}
}

func (a *App) stopArtworkLocked() {
	if run := a.catalog.artworkRun; run != nil {
		run.cancel()
		a.catalog.artworkRun = nil
	}
}

func decodeArtwork(s store.CatalogSource, data []byte, revision uint64) (*artworkSnapshot, error) {
	if len(data) == emptyCount {
		return nil, nil
	}
	pack, err := catalog.ReadIcons(bytes.NewReader(data))
	if err != nil || pack.ID != s.UUID || pack.Snapshot != s.Hash {
		return nil, errors.Join(ErrCatalogRevision, err)
	}
	return indexArtwork(s, pack, revision), nil
}

func (a *App) marketArtwork(ctx context.Context, v *CatalogView, mode MarketLoad, async bool) {
	s := v.Binding
	if ctx.Err() != nil || !s.IsMarket() || s.Name != github.ProjectCatalog || !github.ValidCommit(s.Commit) {
		return
	}
	start := time.Now()
	a.catalog.mu.Lock()
	v.ArtworkRevocations = a.catalog.artworkRevocations
	v.independentStats = a.independentMarketStats(ctx, s)
	revision := a.Store.ArtworkRevision()
	previous := a.catalog.artwork
	if a.catalog.closed {
		a.catalog.mu.Unlock()
		return
	}
	if previous != nil && (previous.revision != revision || previous.uuid != s.UUID) {
		previous = nil
	}
	if previous.matches(s, revision) && !(mode == MarketRefresh && previous.provisional) {
		a.catalog.mu.Unlock()
		applyArtwork(v, previous)
		if mode == MarketRefresh {
			network.RouteStep(ctx, network.MarketIconCache, start, nil)
		}
		return
	}
	var index []byte
	if a.catalog.indexCommit == s.Commit {
		index = a.catalog.iconIndex
	}
	if async {
		defer a.catalog.mu.Unlock()
		applyCachedPresentation(v, previous)
		if active := a.catalog.artworkRun; active != nil {
			if active.commit == s.Commit {
				v.ArtworkReady = active.done
			}
			return
		}
		if v.Changes != a.CatalogChanges() || v.marketSession != a.catalog.marketSession || !a.Preferences().Recommendations {
			return
		}
		// The UI cancels its request as soon as the list is posted. The app
		// owns this work until refresh supersedes it, opt-out or shutdown.
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		run := &artworkLoad{commit: s.Commit, cancel: cancel, done: make(chan struct{})}
		v.ArtworkReady = run.done
		a.catalog.artworkRun = run
		a.catalog.wg.Go(func() {
			defer cancel()
			defer close(run.done)
			defer func() {
				a.catalog.mu.Lock()
				if a.catalog.artworkRun == run {
					a.catalog.artworkRun = nil
				}
				a.catalog.mu.Unlock()
			}()
			a.loadArtwork(work, s, mode, previous, revision, index, true)
		})
		return
	}
	a.catalog.mu.Unlock()
	saved := a.loadArtwork(ctx, s, mode, previous, revision, index, false)
	a.catalog.mu.Lock()
	v.ArtworkRevocations = a.catalog.artworkRevocations
	current := saved == a.catalog.artwork
	a.catalog.mu.Unlock()
	if !current {
		return
	}
	if revision := a.Store.ArtworkRevision(); saved.matches(s, revision) {
		applyArtwork(v, saved)
	} else if saved != nil && saved.revision == revision {
		applyCachedPresentation(v, saved)
	}
}

func (a *App) marketRepairAccepted(commit string) bool {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	return commit != emptyString && a.catalog.repairCommit == commit
}

func (a *App) artworkProof(ctx context.Context, s store.CatalogSource) (github.MarketProof, error) {
	proof, err := a.marketProof(ctx, s.Commit)
	if err != nil || proof.Commit == s.Commit {
		return proof, err
	}
	// Older clients committed the signed index before its derived descriptors.
	saved, err := a.marketRelease(ctx)
	if err != nil || saved.Head == emptyString {
		return github.MarketProof{}, err
	}
	return archivedMarketProof(s, saved)
}

// A rejected pack must never become a previous-commit presentation. Keep a
// marker so passive reads do not turn a known rejection into a cache miss.
func (a *App) discardArtwork(ctx context.Context, s store.CatalogSource, revision uint64, proof github.MarketProof) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	c := &a.catalog
	if c.closed || revision != a.Store.ArtworkRevision() || !c.acceptsPack(s.Commit, proof) ||
		c.indexCommit != emptyString && c.indexCommit != s.Commit {
		return store.ErrCatalogStale
	}
	marker, err := rejectedArtwork(s.Commit)
	if err != nil {
		return err
	}
	if err := a.Store.RejectMarketArtwork(ctx, marker); err != nil {
		return err
	}
	c.artwork = nil
	c.artworkRevocations++
	c.changes.Add(singleItem)
	return nil
}

func rejectedArtwork(commit string) ([]byte, error) {
	return json.Marshal(marketIconCache{Commit: commit, Rejected: true})
}

// Resume may precede the first asynchronous read. Only restore local
// evidence here. Admission rechecks the binding after the read completes.
func (a *App) restoreLocalArtwork(ctx context.Context, s store.CatalogSource) error {
	c := &a.catalog
	c.mu.Lock()
	err := a.restoreSeedIndexLocked(ctx, &s)
	revision := a.Store.ArtworkRevision()
	ready := c.artwork.matches(s, revision)
	c.mu.Unlock()
	if err == nil && !ready {
		a.loadArtwork(ctx, s, marketLocal, nil, revision, nil, false)
	}
	return err
}

// Reading and decoding the persisted pack is part of the same optional work
// as downloading one. A cold cache must not hold up the initial list.
func (a *App) loadArtwork(ctx context.Context, s store.CatalogSource, mode MarketLoad, previous *artworkSnapshot, revision uint64, index []byte, async bool) *artworkSnapshot {
	start := time.Now()
	proof, err := a.artworkProof(ctx, s)
	if err != nil {
		a.RecordEvent(marketIndexEvent, err)
		return nil
	}
	var cache marketIconCache
	err = a.Store.Get(ctx, marketIconCacheKey, &cache)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(marketIconEvent, err)
	}
	if err == nil && cache.Commit == s.Commit && !cache.Rejected {
		provisional := (proof.IconsIndex != nil || proof.Icons == nil) && !cache.Complete && len(cache.Data) <= catalog.IconPartBytes
		var saved *artworkSnapshot
		err := cache.verify(s, proof)
		if err == nil {
			saved, err = decodeArtwork(s, cache.Data, revision)
		}
		if err != nil {
			a.RecordEvent(marketIconEvent, err)
			if discardErr := a.discardArtwork(ctx, s, revision, proof); discardErr != nil {
				if !errors.Is(discardErr, store.ErrCatalogStale) {
					a.RecordEvent(marketIconEvent, discardErr)
				}
				return nil
			}
			revision++
			previous = nil
			cache = marketIconCache{Commit: s.Commit, Rejected: true}
		} else if saved != nil {
			// A pre-upgrade cache may contain the truncated compatibility pack.
			// Only an explicit refresh should probe a missing partition index.
			saved.provisional = provisional
			previous = saved
			a.catalog.mu.Lock()
			if !a.catalog.acceptsPack(s.Commit, proof) {
				a.catalog.mu.Unlock()
				return nil
			}
			if !a.catalog.closed && ctx.Err() == nil && revision == a.Store.ArtworkRevision() {
				a.catalog.artwork = saved
				a.saveArtworkStats(ctx, s, saved)
				if async {
					a.catalog.changes.Add(singleItem)
				}
			}
			a.catalog.mu.Unlock()
		}
		if err == nil && !(mode == MarketRefresh && provisional) {
			if mode == MarketRefresh {
				network.RouteStep(ctx, network.MarketIconCache, start, nil)
			}
			return saved
		}
	}
	if !s.Enabled {
		return nil
	}
	// Keep the previous pack unbound so it cannot supply download records.
	if mode != marketLocal && previous == nil && err == nil && github.ValidCommit(cache.Commit) && len(cache.Data) != emptyCount {
		pack, readErr := catalog.ReadIcons(bytes.NewReader(cache.Data))
		if readErr != nil || pack.ID != s.UUID {
			a.RecordEvent(marketIconEvent, errors.Join(ErrCatalogRevision, readErr))
		} else {
			for j := range pack.Apps {
				pack.Apps[j].Release, pack.Apps[j].Assets = nil, nil
			}
			previous = indexArtwork(store.CatalogSource{UUID: pack.ID}, pack, revision)
			a.catalog.mu.Lock()
			if !a.catalog.closed && ctx.Err() == nil && revision == a.Store.ArtworkRevision() {
				a.catalog.artwork = previous
				a.saveArtworkStats(ctx, s, previous)
			}
			a.catalog.mu.Unlock()
		}
	}
	if !a.Preferences().Recommendations || s.Reason == github.ErrCatalogIdentity.Error() || s.Reason == catalog.ErrVersion.Error() {
		return previous
	}
	if a.catalog.seed != nil && mode != MarketRefresh && ctx.Err() == nil {
		pack, err := a.bundledArtwork(s, proof)
		if err != nil {
			a.RecordEvent(marketIconEvent, err)
			return previous
		}
		if pack.Data != nil {
			saved, err := a.saveArtwork(ctx, s, revision, pack, async, proof, marketLocal)
			if err != nil {
				if ctx.Err() == nil && !errors.Is(err, store.ErrCatalogStale) {
					a.RecordEvent(marketIconEvent, err)
				}
				return previous
			}
			return saved
		}
	}
	// A failed remote refresh or passive rejection only permits local repair.
	if mode == marketLocal || mode == MarketCached && cache.Rejected && cache.Commit == s.Commit ||
		s.Reason != emptyString && !a.marketRepairAccepted(s.Commit) {
		return previous
	}
	if mode != MarketRefresh {
		ctx = network.Background(ctx)
	}
	ctx = network.WithRouteLog(ctx, emptyString, a.recordRoute)
	if ctx.Err() != nil || revision != a.Store.ArtworkRevision() {
		return nil
	}
	reader := a.marketReader()
	reader.Proof = proof
	if a.currentRelayState().root.Head != emptyString && proof.IndexSHA != emptyString {
		reader.MetadataCache = a.Store
	}
	if previous.matches(s, revision) && previous.provisional && index == nil {
		index, err = reader.MarketIconIndex(ctx, s.Commit)
		if err != nil {
			a.RecordEvent(marketIconEvent, err)
			return previous
		}
		if index == nil {
			return previous
		}
	}
	saved := a.fetchArtwork(ctx, reader, s, revision, cache.Data, index, async)
	if saved == nil && revision == a.Store.ArtworkRevision() {
		// A lagging Raw edge may still be missing both artwork files.
		return previous
	}
	return saved
}

// AwaitMarketArtwork observes an existing transfer only. It never starts a
// second request or mutates a list owned by a mounted dialog.
func (a *App) AwaitMarketArtwork(ctx context.Context, view *CatalogView) *CatalogView {
	if view == nil || view.ArtworkReady == nil {
		return nil
	}
	select {
	case <-ctx.Done():
		return nil
	case <-view.ArtworkReady:
	}
	a.catalog.mu.Lock()
	saved := a.catalog.artwork
	revision := a.Store.ArtworkRevision()
	revocations := a.catalog.artworkRevocations
	revoked := revocations != view.ArtworkRevocations && (a.catalog.indexCommit == emptyString || a.catalog.indexCommit == view.Binding.Commit)
	valid := !a.catalog.closed && a.catalog.marketSession == view.marketSession &&
		(revoked || saved != nil && saved.uuid == view.Binding.UUID && saved.revision == revision)
	a.catalog.mu.Unlock()
	if !valid || ctx.Err() != nil || !a.Preferences().Recommendations {
		return nil
	}
	next := *view
	next.ArtworkReady = nil
	next.Items = slices.Clone(view.Items)
	if revoked {
		next.ArtworkRevocations = revocations
		next.Icons = nil
		for j := range next.Items {
			i := &next.Items[j]
			i.Market, i.stats, i.cachedStatsAt = catalog.MarketApp{}, MarketStats{}, time.Time{}
			i.useDisplayStats()
		}
	}
	if saved.matches(view.Binding, revision) {
		applyArtwork(&next, saved)
	} else if !revoked {
		if saved.commit != emptyString || view.Icons != nil {
			return nil
		}
		applyCachedPresentation(&next, saved)
	}
	if err := a.loadMarketStats(ctx, next.Items); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		a.RecordEvent(marketStatsEvent, err)
	}
	return &next
}

// Only repository presentation can cross revisions, never a release or its assets.
func applyCachedPresentation(v *CatalogView, previous *artworkSnapshot) {
	if previous == nil {
		return
	}
	v.Icons = make(map[int64]catalog.ProjectIcon)
	for j := range v.Items {
		item := &v.Items[j]
		repo := item.Package.Repository
		if icon, ok := previous.icons[repo]; ok {
			v.Icons[repo.NumericID()] = icon
		}
		info, ok := previous.apps[item.Package.ID]
		if v.independentStats || item.Display.Stats != nil || !ok || (info.Stars == nil && info.Language == emptyString) {
			continue
		}
		// A warm cache may still contain the full previous release. Validate
		// only its repository fields against the current package identity.
		info.Release, info.Assets = nil, nil
		if !info.Matches(item.Package, catalog.Display{}) {
			continue
		}
		item.cachedStatsAt, _ = time.Parse(time.RFC3339, info.Checked)
		item.Market.Language = info.Language
		if info.Stars != nil {
			item.Market.Stars = new(*info.Stars)
		}
	}
}

func (a *App) fetchArtwork(ctx context.Context, reader github.CatalogReader, s store.CatalogSource, revision uint64, cached, index []byte, async bool) *artworkSnapshot {
	start := time.Now()
	pack, err := readMarketArtwork(ctx, reader, s.Commit, s.UUID, s.Hash, cached, index)
	network.RouteStep(ctx, network.MarketIconRead, start, err)
	defer func() {
		network.RouteResult(ctx, network.MarketIconsDone, err)
		if err != nil && ctx.Err() == nil && !errors.Is(err, store.ErrCatalogStale) {
			a.RecordEvent(marketIconEvent, err)
		}
	}()
	if err != nil {
		return nil
	}
	saved, err := a.saveArtwork(ctx, s, revision, pack, async, reader.Proof, MarketRefresh)
	return saved
}

// Both the bundled and online packs are tied to the exact accepted snapshot.
func (a *App) saveArtwork(ctx context.Context, s store.CatalogSource, revision uint64, pack marketIconCache, async bool, proof github.MarketProof, mode MarketLoad) (*artworkSnapshot, error) {
	if len(pack.Data) == emptyCount && !pack.Complete {
		return nil, nil
	}
	start := time.Now()
	saved, err := decodeArtwork(s, pack.Data, revision+singleItem)
	network.RouteStep(ctx, network.MarketIconVerify, start, err)
	if err != nil {
		return nil, err
	}
	start = time.Now()
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if a.catalog.closed || !a.Preferences().Recommendations || revision != a.Store.ArtworkRevision() || !a.catalog.acceptsPack(s.Commit, proof) {
		return nil, store.ErrCatalogStale
	}
	current, err := a.Store.CatalogSource(ctx, s.ID)
	if err != nil {
		return nil, err
	}
	if current.Commit != s.Commit || current.Hash != s.Hash || !current.Enabled ||
		current.Reason == github.ErrCatalogIdentity.Error() || current.Reason == catalog.ErrVersion.Error() ||
		mode != marketLocal && current.Reason != emptyString && a.catalog.repairCommit != s.Commit {
		return nil, store.ErrCatalogStale
	}
	if saved != nil {
		saved.provisional = !pack.Complete
	}
	err = a.Store.Put(ctx, marketIconCacheKey, pack)
	network.RouteStep(ctx, network.MarketIconSave, start, err)
	if err != nil {
		return nil, err
	}
	a.catalog.artwork = saved
	a.saveArtworkStats(ctx, s, saved)
	if async {
		a.catalog.changes.Add(singleItem)
	}
	return saved, nil
}

func indexProjectIcons(pack catalog.IconPack) map[catalog.Repository]catalog.ProjectIcon {
	icons := make(map[catalog.Repository]catalog.ProjectIcon, len(pack.Icons))
	for _, i := range pack.Icons {
		icons[i.Repository] = i
	}
	return icons
}

func indexArtwork(s store.CatalogSource, pack catalog.IconPack, revision uint64) *artworkSnapshot {
	saved := &artworkSnapshot{commit: s.Commit, hash: s.Hash, uuid: s.UUID, revision: revision,
		icons: indexProjectIcons(pack), apps: make(map[string]catalog.MarketApp, len(pack.Apps))}
	for _, info := range pack.Apps {
		saved.apps[info.ID] = info
	}
	return saved
}

func (saved *artworkSnapshot) matches(s store.CatalogSource, revision uint64) bool {
	return saved != nil && saved.revision == revision && saved.commit == s.Commit && saved.hash == s.Hash && saved.uuid == s.UUID
}

func (saved *artworkSnapshot) record(p catalog.Package, d catalog.Display) marketRecord {
	info, ok := saved.apps[p.ID]
	if !ok {
		return marketRecord{}
	}
	if err := info.Validate(p, d); err != nil {
		return marketRecord{assetConflict: err == catalog.ErrChanged}
	}
	return marketRecord{info: info}
}

// Return independently mutable views. Download validation reads the same
// immutable artwork snapshot even while a dialog keeps its original view.
func applyArtwork(v *CatalogView, saved *artworkSnapshot) {
	v.Icons = make(map[int64]catalog.ProjectIcon, len(saved.icons))
	for j := range v.Items {
		item := &v.Items[j]
		repo := item.Package.Repository
		if icon, ok := saved.icons[repo]; ok {
			v.Icons[repo.NumericID()] = icon
		}
		record := saved.record(item.Package, item.Display)
		item.assetConflict = record.assetConflict
		if info := record.info; info.ID != emptyString {
			if v.independentStats {
				info.Stars, info.Language = nil, emptyString
			}
			item.stats, item.cachedStatsAt = MarketStats{}, time.Time{}
			item.Market = info
			item.Market.Assets = slices.Clone(info.Assets)
			if info.Release != nil {
				release := *info.Release
				item.Market.Release = &release
			}
			if info.Stars != nil {
				item.Market.Stars = new(*info.Stars)
			}
			item.useDisplayStats()
		}
	}
}
