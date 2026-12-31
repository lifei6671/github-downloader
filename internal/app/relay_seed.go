package app

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	RelaySeedPath     = "relay_seed/signed.json"
	relayBaselinePath = "relay_seed/baseline.json"
)

//go:embed relay_seed/*.json
var relaySeeds embed.FS

type relaySeed struct {
	Root store.MarketRelease
	Body []byte
}

func (s relaySeed) verify(now time.Time) (github.Publication, error) {
	p, err := github.VerifyPublication(s.Root, now)
	if err != nil {
		return github.Publication{}, err
	}
	d, err := describeRelays(p.Index)
	if err != nil || d.InvalidFile || (d.File == nil) != (s.Body == nil) {
		return github.Publication{}, github.ErrMarketHead
	}
	if d.File != nil {
		if _, err = d.verify(s.Body, nil); err != nil {
			return github.Publication{}, err
		}
	}
	return p, nil
}

func relaySeedFromZip(z *zip.Reader, now time.Time) (relaySeed, error) {
	var s relaySeed
	b, err := readSeedBinding(z)
	if err != nil {
		return s, err
	}
	data, err := readSeedFile(z, seedRelays, relayFileLimit)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return s, err
	}
	if b.SignedHead == emptyString {
		if data != nil {
			return s, github.ErrMarketHead
		}
		return s, nil
	}
	index, err := readSeedFile(z, seedCatalogIndex, network.CatalogMetadataLimit)
	if err != nil {
		return s, err
	}
	s = relaySeed{Root: store.MarketRelease{Head: b.SignedHead, Commit: b.Commit, Index: index}, Body: data}
	_, err = s.verify(now)
	return s, err
}

// The CLI embeds only the proof, never the full application and icon packs.
func PrepareRelaySeed(data []byte) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	seed, err := relaySeedFromZip(z, time.Now())
	if err != nil {
		return nil, err
	}
	if seed.Root.Head == emptyString {
		return nil, github.ErrMarketHead
	}
	return json.Marshal(seed)
}

// The protected log, read independently of Raw, fixes the exact signed
// publication. Its signature binds the commit, sequence and entire index.
func ConfirmReleaseSeed(data, record []byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	seed, err := relaySeedFromZip(z, time.Now())
	if err != nil {
		return err
	}
	return seed.confirm(record)
}

func (s relaySeed) confirm(record []byte) error {
	var log struct {
		Confirmed struct{ Signed string }
		Pending   json.RawMessage
	}
	if json.Unmarshal(record, &log) != nil || len(log.Pending) != emptyCount || s.Root.Head == emptyString || log.Confirmed.Signed != s.Root.Head {
		return github.ErrMarketHead
	}
	d, err := describeRelays(s.Root.Index)
	if err != nil || d.Revision <= emptyCount {
		return github.ErrMarketHead
	}
	return nil
}

func (a *App) readBundledRelays(files fs.FS) error {
	f, err := files.Open(MarketSeedFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := openMarketSeed(f)
	if err != nil {
		return err
	}
	seed, err := relaySeedFromZip(z, time.Time{})
	if err != nil || seed.Root.Head == emptyString {
		return err
	}
	return a.importRelaySeed(context.Background(), seed)
}

func (a *App) restoreCLISeed(ctx context.Context) error {
	data, err := relaySeeds.ReadFile(RelaySeedPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var seed relaySeed
	if json.Unmarshal(data, &seed) != nil {
		return github.ErrMarketHead
	}
	return a.importRelaySeed(ctx, seed)
}

// An older program can install a newer signed catalog without knowing
// anything about the relay checkpoint. Merge it before opening any routes.
func (a *App) restoreInstalledRelays(ctx context.Context) error {
	installed, err := a.marketRelease(ctx)
	if err != nil || installed.Head == emptyString {
		return err
	}
	p, err := github.VerifyPublication(installed, time.Time{})
	if err != nil {
		return err
	}
	return a.mergeArchivedRoot(ctx, p, false)
}

func (a *App) mergeArchivedRoot(ctx context.Context, p github.Publication, bundled bool) error {
	if p.Published > time.Now().Add(relaySeedSkew).Unix() {
		return github.ErrMarketHead
	}
	a.prefs.mu.Lock()
	r := a.relays
	if p.Sequence >= r.root.Sequence {
		a.prefs.mu.Unlock()
		return a.acceptRelayRoot(ctx, p, bundled)
	}
	defer a.prefs.mu.Unlock()
	d, err := describeRelays(p.Index)
	if r.corrupt || err != nil || !followsPublication(r.root, p) || !r.target.supersedes(d) {
		return github.ErrMarketHead
	}
	if bundled && d.Revision > r.saved.BundleFloor {
		r.saved.BundleFloor = d.Revision
		return a.saveRelayStateLocked(ctx, r)
	}
	return nil
}

func (a *App) importRelaySeed(ctx context.Context, s relaySeed) error {
	p, err := s.verify(time.Time{})
	if err != nil {
		return err
	}
	if err = a.mergeArchivedRoot(ctx, p, true); err != nil {
		return err
	}
	r := a.currentRelayState()
	if s.Body == nil || !p.Expires.After(time.Now()) || r.active.Head == p.Head || r.root.Sequence > p.Sequence {
		return nil
	}
	return a.activateRelays(ctx, p, s.Body, true)
}

// A conflicting bundle may contain a withdrawal we cannot authenticate.
// Preserve the last trusted floor and close legacy switches until a verified
// publication can resolve the conflict.
func (a *App) suspendBundledRelays(ctx context.Context, cause error) {
	a.prefs.mu.Lock()
	r := a.relays
	if !r.corrupt && !r.saved.Suspended {
		cause = errors.Join(cause, a.blockRelayRootLocked(ctx, r.root.Sequence))
	}
	a.prefs.mu.Unlock()
	a.RecordEvent(relayUpdateEvent, cause)
}

const relaySeedSkew = 5 * time.Minute
