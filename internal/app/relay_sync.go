package app

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type relayTransfers struct {
	mu       sync.Mutex
	progress sync.Mutex
	repair   atomic.Bool
	closed   bool
	running  map[string]*relayRead
	wg       sync.WaitGroup
}

// Owned by a catalog run. Superseding a root retires this waiter only.
// All attempts consume the same parent deadline and metadata allowance.
type relayBatch struct {
	deadline time.Time
	cancel   context.CancelFunc
	done     chan error
}

func (b *relayBatch) start(ctx context.Context, a *App, reader github.CatalogReader, p github.Publication) {
	if b.cancel != nil {
		b.cancel()
		<-b.done
	} else {
		b.deadline = time.Now().Add(marketMetadataTimeout)
	}
	work, cancel := context.WithDeadline(ctx, b.deadline)
	done := make(chan error, singleItem)
	b.cancel, b.done = cancel, done
	go func() {
		defer cancel()
		done <- a.syncRelayFile(work, reader, p, relayMaintenance)
	}()
}

func (b *relayBatch) wait() error {
	if b.done == nil {
		return nil
	}
	return <-b.done
}

func (a *App) latestPreview(p CatalogPreview) bool {
	r := a.currentRelayState()
	// A broken archive before the first signed publication can close the
	// relay switches without preventing an official-only legacy install.
	if p.publicationHead == emptyString && r.root.Head == emptyString && p.binding.MarketRelease == nil {
		return !r.corrupt && r.saved.BlockedThrough == emptyCount
	}
	if r.corrupt || r.saved.Suspended {
		return false
	}
	if p.publicationHead == emptyString {
		return p.binding.MarketRelease != nil && p.binding.MarketRelease.Head == r.root.Head
	}
	return r.root.Head == p.publicationHead && r.root.Expires.After(time.Now())
}

type relayRead struct {
	done   chan struct{}
	cancel context.CancelFunc
	users  int
	data   []byte
	err    error
}

func (s *relayTransfers) close() {
	s.mu.Lock()
	s.closed = true
	for _, r := range s.running {
		r.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func readRelayFile(ctx context.Context, reader github.CatalogReader, commit string, desc github.MarketFile) ([]byte, error) {
	if reader.Raw == nil || !github.ValidCommit(commit) || desc.Version != relayProtocol || !desc.Valid() || desc.Size > relayFileLimit {
		return nil, network.ErrMarketFile
	}
	res, err := reader.Raw(network.WithMarketFile(network.MarketRequest(ctx)), github.ProjectCatalog, commit, network.CatalogRelays)
	if err != nil {
		return nil, err
	}
	data, err := network.ReadRawResponse(res, int64(desc.Size))
	if err != nil {
		return nil, err
	}
	return data, desc.Verify(data)
}

// A canceled view must not abort another waiter's download. The shared
// request has its own ceiling and stops when its last waiter departs.
func (s *relayTransfers) read(ctx context.Context, reader github.CatalogReader, commit string, file github.MarketFile) ([]byte, error) {
	s.mu.Lock()
	if s.closed || ctx.Err() != nil {
		s.mu.Unlock()
		return nil, context.Canceled
	}
	if s.running == nil {
		s.running = make(map[string]*relayRead)
	}
	key := commit + slash + file.SHA256
	r := s.running[key]
	if r == nil {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), marketMetadataTimeout)
		r = &relayRead{done: make(chan struct{}), cancel: cancel}
		s.running[key] = r
		s.wg.Go(func() {
			defer cancel()
			r.data, r.err = readRelayFile(work, reader, commit, file)
			close(r.done)
		})
	}
	r.users++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		r.users--
		if r.users == emptyCount {
			delete(s.running, key)
			r.cancel()
		}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-r.done:
		return r.data, r.err
	}
}

func (a *App) currentRelayState() relayState {
	a.prefs.mu.RLock()
	defer a.prefs.mu.RUnlock()
	return a.relays
}

func (a *App) completeRelays(ctx context.Context, reader github.CatalogReader, p github.Publication) error {
	return a.syncRelayFile(ctx, reader, p, relayStandalone)
}

func (a *App) syncRelayFile(ctx context.Context, reader github.CatalogReader, p github.Publication, kind relayAttemptKind) (err error) {
	r := a.currentRelayState()
	if r.root.Head != p.Head || r.saved.Suspended || r.corrupt || !p.Expires.After(time.Now()) {
		return github.ErrMarketMoved
	}
	if !r.target.InvalidFile && (r.target.File == nil || r.active.Head == p.Head || !a.RelayUpdateStatus().Authorized) {
		return nil
	}
	if err = a.relayRetryAllowed(ctx, p, kind); err != nil {
		return err
	}
	defer func() {
		if write := a.recordRelayAttempt(ctx, p, err, kind); write != nil {
			err = errors.Join(err, write)
		}
	}()
	if r.target.InvalidFile {
		kind = relayInvalidDefinition
		return network.ErrMarketFile
	}
	file := *r.target.File
	data := r.saved.Body
	if file.Verify(data) != nil {
		data, err = a.relayFiles.read(ctx, reader, p.Commit, file)
		if err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = a.activateRelays(ctx, p, data, false)
	// Both paths above verified the signed size and digest. Downloading
	// those exact bytes again cannot repair an invalid definition.
	if errors.Is(err, network.ErrMarketFile) {
		kind = relayInvalidDefinition
	}
	return err
}

func (a *App) scheduleRelayRepair(ctx context.Context) {
	status := a.RelayUpdateStatus()
	if !status.Authorized || !status.Pending && !status.Expired {
		return
	}
	// An accepted renewal can extend the local proof without any network
	// operation. This also works for CLI sessions without maintenance.
	r := a.currentRelayState()
	if !r.corrupt && !r.saved.Suspended && r.root.Expires.After(time.Now()) &&
		r.target.File != nil && r.target.File.Verify(r.saved.Body) == nil {
		if err := a.activateRelays(ctx, r.root, r.saved.Body, false); err == nil {
			return
		} else if !errors.Is(err, github.ErrMarketMoved) {
			a.RecordEvent(relayUpdateEvent, err)
		}
	}
	if a.Preferences().Recommendations {
		a.relayFiles.repair.Store(true)
		a.Wake()
	}
}

func (a *App) repairRelays(ctx context.Context) error {
	a.catalog.mu.Lock()
	if a.catalog.closed || a.catalog.repairCancel != nil || !a.Preferences().Recommendations || !a.RelayUpdateStatus().Authorized {
		a.catalog.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(network.Background(ctx))
	a.catalog.repairCancel = cancel
	a.catalog.wg.Add(singleItem)
	a.catalog.mu.Unlock()
	defer func() {
		cancel()
		a.catalog.mu.Lock()
		a.catalog.repairCancel = nil
		a.catalog.mu.Unlock()
		a.catalog.wg.Done()
	}()
	root := a.currentRelayState().root
	var err error
	if !root.Expires.After(time.Now()) {
		err = a.refreshRelays(ctx, relayMaintenance)
	} else {
		err = a.syncRelayFile(ctx, a.marketReader(), root, relayMaintenance)
	}
	if err != nil && !errors.Is(err, ErrCatalogWait) && !errors.Is(err, context.Canceled) {
		a.RecordEvent(relayUpdateEvent, err)
	}
	return err
}

// RefreshRelays deliberately bypasses marketplace installation and scheduling.
func (a *App) RefreshRelays(ctx context.Context) error {
	return a.refreshRelays(ctx, relayStandalone)
}

func (a *App) refreshRelays(ctx context.Context, kind relayAttemptKind) error {
	ctx, cancel := context.WithTimeout(network.MarketRequest(ctx), catalogTimeout)
	defer cancel()
	installed, err := a.marketRelease(ctx)
	if err != nil {
		return err
	}
	reader := a.marketReader()
	p, _, discovery, err := a.readPublication(ctx, reader, github.CatalogBinding{}, installed, true)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err = a.syncRelayFile(ctx, reader, p, kind)
	if discovery != nil {
		return errors.Join(discovery, err)
	}
	if err != nil && !errors.Is(err, github.ErrMarketMoved) {
		return relayFileFailure{err}
	}
	return err
}

// Keep a discovery error distinct from the result of repairing a pinned
// file. A repair never advances the expiration or fetches a mutable ref.
func (a *App) readPublication(ctx context.Context, reader github.CatalogReader, prior github.CatalogBinding, installed store.MarketRelease, only bool) (github.Publication, github.CatalogFile, error, error) {
	floor, err := a.publicationFloor(installed)
	if err != nil {
		return github.Publication{}, github.CatalogFile{}, nil, err
	}
	progress, err := a.relayProgress(ctx)
	if err != nil {
		return github.Publication{}, github.CatalogFile{}, nil, err
	}
	if a.catalogNow().Before(progress.Discovery.RetryAfter) {
		return github.Publication{}, github.CatalogFile{}, nil, ErrCatalogWait
	}
	p, f, err := reader.ReadPublication(ctx, prior, floor.MarketRelease, only)
	// Cancellation stops new transfers. A fully verified root has already
	// crossed the withdrawal boundary and must still reach the checkpoint.
	if ctx.Err() != nil && (err != nil || p.Head == emptyString) {
		return github.Publication{}, github.CatalogFile{}, nil, ctx.Err()
	}
	var discovery error
	if errors.Is(err, github.ErrMarketDiscovery) && floor.Expires.After(time.Now()) && !a.currentRelayState().saved.Suspended {
		discovery, err, p = err, nil, floor
	}
	if err != nil || p.Head == emptyString {
		if only || floor.Head != emptyString {
			err = errors.Join(err, a.recordRelayAttempt(ctx, p, err, relayDiscovery))
		}
		return p, f, nil, err
	}
	err = a.acceptRelayRoot(ctx, p, false)
	if ctx.Err() != nil {
		return github.Publication{}, github.CatalogFile{}, nil, errors.Join(ctx.Err(), err)
	}
	if errors.Is(err, github.ErrMarketMoved) {
		latest := a.currentRelayState()
		if latest.root.Sequence > p.Sequence && latest.root.Expires.After(time.Now()) && !latest.saved.Suspended && !latest.corrupt {
			return latest.root, f, discovery, nil
		}
	}
	if write := a.recordRelayAttempt(ctx, p, errors.Join(discovery, err), relayDiscovery); write != nil {
		err = errors.Join(err, write)
	}
	return p, f, discovery, err
}

func (a *App) fetchPublicationFiles(ctx context.Context, reader github.CatalogReader, prior github.CatalogBinding, installed store.MarketRelease, p github.Publication, verified []byte) (github.CatalogFile, error) {
	if err := ctx.Err(); err != nil {
		return github.CatalogFile{}, err
	}
	if !p.Expires.After(time.Now()) {
		return github.CatalogFile{}, github.ErrMarketHead
	}
	f := p.File()
	var err error
	if prior.SnapshotHash != p.Snapshot && verified != nil {
		f.Data = verified
	} else if prior.SnapshotHash != p.Snapshot {
		f.Data, err = reader.Market.Catalog(network.WithMarketFile(network.MarketRequest(ctx)), p.Commit, p.Snapshot)
	} else if prior.Commit == installed.Commit && installed.Head != emptyString && installed.Head != p.Head && sameMarketContent(installed.Index, p.Index) {
		// Only a relay update. Keep the original commit and proof for open plans.
		previous, e := github.VerifyPublication(installed, time.Time{})
		if e != nil {
			err = e
		} else {
			f = previous.File()
		}
	}
	return f, err
}
