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
	epoch       uint64
	replace     []store.CatalogSource
	ExistingID  int64
	Digest      string
	Local       bool
	Source      catalog.Source
	Revision    int32
	Packages    []catalog.Package
	Delta       catalog.Delta
	binding     store.CatalogSource
	items       []store.CatalogPackage
	seedArtwork *bundledArtwork
}

const previewIdentity = "%s   r%d   v%d/%d   #%d / #%d"

func (p CatalogPreview) Identity() string {
	return fmt.Sprintf(previewIdentity, p.binding.UUID, p.Revision, p.binding.Schema, p.binding.Match, p.binding.OwnerID, p.binding.RepoID)
}
func (p CatalogPreview) Repository() string { return p.binding.Name }

type CatalogItem struct {
	assetConflict    bool
	identityConflict bool
	Market           catalog.MarketApp
	Package          catalog.Package
	Display          catalog.Display
	Verified         bool
}
type CatalogView struct {
	// Changes belongs to the same locked read as Binding and Items.
	Changes      uint64
	Listed       map[string]int32
	Binding      store.CatalogSource
	Source       catalog.Source
	Items        []CatalogItem
	Icons        map[int64]catalog.ProjectIcon
	Repositories map[int64]RepositoryCache
}

type catalogSync struct {
	marketRetry  time.Time
	marketCommit string
	artwork      *artworkSnapshot
	market       map[string]marketRecord
	export       sync.Mutex
	maintenance  sync.Mutex
	changes      atomic.Uint64
	epoch        uint64
	mu           sync.Mutex
	runs         map[int64]*catalogRun
	closed       bool
	wg           sync.WaitGroup
	now          func() time.Time
	reader       github.HTTPDoer
	seed         fs.FS
}
type catalogRun struct {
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
	return github.CatalogReader{HTTP: a.Network}
}

func (a *App) marketReader() github.CatalogReader {
	reader := a.catalogReader()
	reader.Market = a.Network.MarketRoutes()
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

func (a *App) readSource(ctx context.Context, name string, s store.CatalogSource, reader github.CatalogReader) (CatalogPreview, error) {
	var old catalog.Catalog
	var prior github.CatalogBinding
	if s.ID != unsetID {
		var e error
		old, e = readSnapshot(s)
		prior = github.CatalogBinding{RepoID: s.RepoID, OwnerID: s.OwnerID, Name: s.Name, Commit: s.Commit, ETag: s.ETag, Modified: s.Modified, Representation: s.Representation}
		if e != nil {
			prior.Commit = emptyString
			prior.ETag = emptyString
			prior.Modified = emptyString
		}
	}
	f, e := reader.Fetch(ctx, name, prior)
	if e != nil {
		return CatalogPreview{}, e
	}
	now := a.catalogNow()
	s.RepoID, s.OwnerID, s.Name, s.Commit = f.RepoID, f.OwnerID, f.Name, f.Commit
	s.ETag, s.Modified, s.Representation = f.ETag, f.Modified, f.Representation
	s.Success = now
	s.Retry = time.Time{}
	s.Reason = emptyString
	p := CatalogPreview{binding: s, Source: old.Source, Revision: old.Revision}
	if f.Data != nil {
		p, e = catalogPreview(s, old, f.Data)
		if e != nil {
			return CatalogPreview{}, e
		}
	}
	if p.binding.IsMarket() {
		p.binding.Due = now.Add(marketPeriod)
	} else {
		p.binding.Due = now.Add(catalogPeriod + time.Duration(s.RepoID%catalogJitter)*time.Second)
	}
	return p, nil
}
func catalogPreview(s store.CatalogSource, old catalog.Catalog, data []byte) (CatalogPreview, error) {
	next, e := catalog.Read(bytes.NewReader(data))
	if e != nil {
		return CatalogPreview{}, e
	}
	return parsedCatalogPreview(s, old, data, next)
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
	return CatalogPreview{Local: s.Local, Digest: digest, Source: next.Source, Revision: next.Revision, Packages: next.Packages, Delta: diff, binding: s, items: items}, nil
}
func (a *App) beginPreview() uint64 {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	a.catalog.epoch++
	return a.catalog.epoch
}
func (a *App) PreviewCatalog(ctx context.Context, input string) (CatalogPreview, error) {
	epoch := a.beginPreview()
	p, e := a.previewSource(ctx, input, store.CatalogSource{Enabled: true})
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
	p, e := catalogPreview(s, old, data)
	if errors.Is(e, github.ErrCatalogIdentity) {
		p, e = catalogPreview(store.CatalogSource{Local: true}, catalog.Catalog{}, data)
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
	if e = a.Store.ReplaceCatalog(ctx, c, p.items, p.replace...); e != nil {
		return e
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
	return item, nil
}
func (a *App) CatalogView(ctx context.Context, ids ...int64) (CatalogView, error) {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	s, e := a.Store.CatalogSource(ctx, ids...)
	if e != nil {
		return CatalogView{}, e
	}
	view := CatalogView{Binding: s, Changes: a.CatalogChanges()}
	if catalog.Digest(s.Snapshot) != s.Hash {
		return CatalogView{}, ErrCatalogRevision
	}
	var header struct {
		catalog.Source
		Revision int32 `json:"revision"`
	}
	if e = json.Unmarshal(s.Snapshot, &header); e != nil {
		return CatalogView{}, e
	}
	if header.Schema != catalog.SchemaVersion || header.Match != catalog.MatchVersion || !catalog.SupportsMinimum(header.Minimum) {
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
		a.marketListings(ctx, &view)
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
	for id := range a.catalog.runs {
		a.stopSource(id)
	}
	a.catalog.mu.Unlock()
	a.catalog.wg.Wait()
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
		return !s.Enabled || !now.Before(s.Success.Add(marketPeriod))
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
	if !manual {
		if !a.catalog.maintenance.TryLock() {
			return nil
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
		return ErrCatalogPaused
	}
	if !manual && errors.Is(e, sql.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	now := a.catalogNow()
	if !manual && !catalogRefreshDue(s, now) {
		return nil
	}
	if now.Before(s.Retry) {
		return ErrCatalogWait
	}
	if s.Reason == github.ErrCatalogIdentity.Error() && !(manual && s.IsMarket() && s.Name == github.ProjectCatalog && a.Preferences().Recommendations) {
		return ErrCatalogPaused
	}
	a.catalog.mu.Lock()
	if a.catalog.closed {
		a.catalog.mu.Unlock()
		return context.Canceled
	}
	if !manual && !a.Preferences().autoRefreshCatalog(s) {
		a.catalog.mu.Unlock()
		return nil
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

func (a *App) waitCatalog(ctx context.Context, r *catalogRun) error {
	select {
	case <-r.done:
		return r.err
	case <-ctx.Done():
		a.catalog.mu.Lock()
		r.waiters--
		if r.waiters == emptyCount && a.catalog.runs[r.id] == r {
			delete(a.catalog.runs, r.id)
			r.cancel()
		}
		a.catalog.mu.Unlock()
		return ctx.Err()
	}
}

func (a *App) CatalogChanges() uint64 { return a.catalog.changes.Load() }
func (a *App) syncCatalog(ctx context.Context, s store.CatalogSource, r *catalogRun, manual bool) {
	market := s.Name == github.ProjectCatalog && (s.ID == unsetID || s.IsMarket())
	if market {
		ctx = network.WithRouteLog(ctx, emptyString, a.recordRoute)
	}
	marketRefresh := manual && s.IsMarket() && s.Name == github.ProjectCatalog
	reverify := marketRefresh && s.Reason == github.ErrCatalogIdentity.Error()
	prior := s
	if reverify {
		// Force a complete read and verify the pinned identity and revision again.
		prior.Commit, prior.ETag, prior.Modified = emptyString, emptyString, emptyString
	}
	var p CatalogPreview
	var e error
	if s.ID == unsetID && !manual && a.catalog.seed != nil {
		p, e = a.initialMarket(ctx, s)
	} else if market {
		p, e = a.readSource(ctx, s.Name, prior, a.marketReader())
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
		defer func() {
			stage := network.MarketDone
			if r.err == nil && p.items == nil {
				stage = network.MarketCache
			}
			network.RouteResult(ctx, stage, r.err)
		}()
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	defer r.cancel()
	if a.catalog.runs[s.ID] != r || a.catalog.closed {
		r.err = context.Canceled
		return
	}
	delete(a.catalog.runs, s.ID)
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
	if e != nil {
		if errors.Is(e, catalog.ErrVersion) || s.Reason == catalog.ErrVersion.Error() {
			s.Reason = catalog.ErrVersion.Error()
		} else if reason := network.TLSReason(e); reason != emptyString {
			s.Reason = string(reason)
		} else {
			s.Reason = e.Error()
		}
		s.Due = a.catalogNow().Add(catalogDelay)
		s.Retry = network.RetryAt(e)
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
		r.err = errors.Join(e, a.Store.CheckCatalog(ctx, s))
		a.catalog.changes.Add(singleItem)
		return
	}
	if p.items == nil {
		r.err = a.Store.CheckCatalog(ctx, p.binding)
		a.catalog.changes.Add(singleItem)
		return
	}
	r.err = a.Store.ReplaceCatalog(ctx, p.binding, p.items)
	a.catalog.changes.Add(singleItem)
}
