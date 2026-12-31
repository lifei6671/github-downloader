package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	relayCheckpointKey   = "relay.checkpoint.v1"
	relayUpdateEvent     = "relay_update"
	relayCheckpointRetry = 3 * time.Second
	// P1-D requires verification of network binding on Android devices.
	mobileRelayExpansion = false
)

// This key is not a cache. Even an expired proof or an empty snapshot
// establishes a floor. The installed marketplace has a separate checkpoint.
type relayCheckpoint struct {
	Latest, Complete              store.MarketRelease
	Body                          []byte
	Managed, Activated, Suspended bool
	BundleFloor                   int64
	BlockedThrough                int64
	History                       map[string]relayEntry
}

// Protected by prefs.mu so settings edits and publication updates always
// project the same user choices and revocations in a single SQLite write.
type relayState struct {
	saved              relayCheckpoint
	root, active       github.Publication
	target             relayDescriptor
	manifest           relayManifest
	corrupt, unchanged bool
}

type RelayUpdateStatus struct {
	Revision, Latest                                         uint64
	Pending, RevocationsOnly, Authorized, Expired, Unchanged bool
}

func (a *App) relayUpdatesEnabledLocked() bool {
	return a.Network.FallbackEnabled() && a.prefs.value.BuiltinEnabled()
}

func (a *App) RelayUpdateStatus() RelayUpdateStatus {
	a.prefs.mu.RLock()
	defer a.prefs.mu.RUnlock()
	r := &a.relays
	expired := r.saved.Activated && !r.live(time.Now())
	return RelayUpdateStatus{
		Revision: uint64(r.manifest.Revision), Latest: uint64(r.target.Revision),
		Pending:         r.target.InvalidFile || r.target.File != nil && r.root.Head != r.active.Head,
		RevocationsOnly: r.target.Revision > emptyCount && r.target.File == nil && !r.target.InvalidFile,
		Authorized:      a.relayUpdatesEnabledLocked(),
		Expired:         expired, Unchanged: r.unchanged,
	}
}

func (r *relayState) live(now time.Time) bool {
	return !r.corrupt && !r.saved.Suspended && r.active.Expires.After(now) && r.manifest.Revision >= r.saved.BundleFloor
}

func (a *App) projectRelaysLocked(p Preferences) []network.RelayChoice {
	choices := slices.Clone(p.Relays)
	for i, c := range choices {
		if network.IsCustomRelay(c.ID) {
			continue
		}
		if _, revoked := slices.BinarySearch(a.relays.target.Disabled, c.ID); revoked || a.relays.corrupt || a.relays.saved.Suspended {
			choices[i].Enabled = false
		}
	}
	return choices
}

func (a *App) effectiveRelaysLocked(p Preferences) []network.RelayChoice {
	choices := slices.Clone(p.Relays)
	r := &a.relays
	if r.live(time.Now()) {
		enabled := (!a.mobile || mobileRelayExpansion) && p.BuiltinEnabled()
		// Locate the last original slot before filtering. A revoked slot
		// must not move an extension in front of an interleaved custom site.
		insert := len(choices)
		for insert > emptyCount && network.IsCustomRelay(choices[insert-singleItem].ID) {
			insert--
		}
		extra := make([]network.RelayChoice, emptyCount, len(r.manifest.Entries))
		for _, entry := range r.manifest.Entries {
			extra = append(extra, network.RelayChoice{
				ID: entry.ID, Enabled: enabled, Endpoint: entry.endpoint(), Group: entry.Group,
				MaxFileBytes: entry.MaxFileBytes, ExpiresAt: r.active.Expires,
				Sequence: r.active.Sequence, Revision: r.manifest.Revision,
				CorrectionFor: strings.Join(entry.Correction, relayComma),
			})
		}
		choices = slices.Insert(choices, insert, extra...)
	}
	// Unlike a user-disabled choice, a revoked identity must also disappear
	// from frozen route lookups, retries, and probe candidates.
	return slices.DeleteFunc(choices, func(c network.RelayChoice) bool {
		_, revoked := slices.BinarySearch(r.target.Disabled, c.ID)
		return !network.IsCustomRelay(c.ID) && (revoked || r.corrupt || r.saved.Suspended)
	})
}

func (a *App) applyRelaysLocked(p Preferences) {
	a.Network.SetRelayChoices(a.effectiveRelaysLocked(p))
}

func (a *App) restoreRelays(ctx context.Context) error {
	var saved relayCheckpoint
	err := a.Store.Get(ctx, relayCheckpointKey, &saved)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	r := &a.relays
	r.corrupt = true
	if err != nil {
		return err
	}
	if saved.Suspended && saved.Latest.Head == emptyString && !saved.Managed && !saved.Activated {
		r.saved = saved
		r.corrupt = false
		return nil
	}
	r.root, err = github.VerifyPublication(saved.Latest, time.Time{})
	if err != nil {
		return err
	}
	r.target, err = describeRelays(r.root.Index)
	if err != nil || saved.Managed != (r.target.Revision > emptyCount) || saved.BundleFloor > r.target.Revision {
		return github.ErrMarketHead
	}
	r.saved = saved
	r.corrupt = false
	if !saved.Activated {
		return nil
	}
	// A corrupt body cannot remove the independently authenticated revocations.
	active, err := github.VerifyPublication(saved.Complete, time.Time{})
	if err != nil || active.Sequence > r.root.Sequence || active.Sequence == r.root.Sequence && active.Head != r.root.Head {
		return github.ErrMarketHead
	}
	desc, err := describeRelays(active.Index)
	if err != nil || !r.target.supersedes(desc) {
		return github.ErrMarketHead
	}
	m, err := desc.verify(saved.Body, saved.History)
	if err != nil {
		return err
	}
	r.active, r.manifest = active, m
	return nil
}

func (a *App) publicationFloor(installed store.MarketRelease) (github.Publication, error) {
	a.prefs.mu.RLock()
	latest, corrupt := a.relays.root, a.relays.corrupt
	a.prefs.mu.RUnlock()
	if corrupt {
		return github.Publication{}, github.ErrMarketHead
	}
	if installed.Head == emptyString || installed.Head == latest.Head {
		return latest, nil
	}
	old, err := github.VerifyPublication(installed, time.Time{})
	if err != nil {
		return github.Publication{}, err
	}
	if old.Sequence > latest.Sequence && followsPublication(old, latest) {
		return old, nil
	}
	if !followsPublication(latest, old) {
		return github.Publication{}, github.ErrMarketHead
	}
	return latest, nil
}

func followsPublication(next, old github.Publication) bool {
	return next.Sequence >= old.Sequence && (next.Sequence != old.Sequence || next.Head == old.Head) &&
		next.Published >= old.Published && (next.Commit != old.Commit || bytes.Equal(next.Index, old.Index))
}

func (a *App) saveRelayStateLocked(ctx context.Context, next relayState) error {
	p := a.prefs.value
	old := a.relays
	// Restrict before doing any I/O. No newly granted route becomes visible
	// until its whole proof is durable.
	a.relays = next
	projected := a.projectRelaysLocked(p.Preferences)
	values := a.relayPreferenceValuesLocked(p, projected)
	values[relayCheckpointKey] = next.saved
	restricting := next.active.Head == old.active.Head && !old.saved.Suspended
	if restricting {
		a.applyRelaysLocked(p.Preferences)
	}
	if err := a.Store.SavePreferences(ctx, values, false); err != nil {
		if next.active.Head != old.active.Head {
			// The root was already committed. Do not adopt a failed grant.
			a.relays = old
			return err
		}
		// Preserve the newer withdrawal even if the caller canceled the
		// transfer. A later retry may only resume from this floor or higher.
		a.relays.saved.Suspended = true
		a.applyRelaysLocked(p.Preferences)
		projected = a.projectRelaysLocked(p.Preferences)
		values = a.relayPreferenceValuesLocked(p, projected)
		values[relayCheckpointKey] = a.relays.saved
		retry, cancel := context.WithTimeout(context.WithoutCancel(ctx), relayCheckpointRetry)
		defer cancel()
		return errors.Join(err, a.Store.SavePreferences(retry, values, false))
	}
	if !restricting {
		a.applyRelaysLocked(p.Preferences)
	}
	return nil
}

func (a *App) blockRelayRootLocked(ctx context.Context, sequence int64) error {
	r := a.relays
	r.saved.Suspended = true
	r.saved.BlockedThrough = max(r.saved.BlockedThrough, sequence, r.root.Sequence)
	return errors.Join(github.ErrMarketHead, a.saveRelayStateLocked(ctx, r))
}

// Called before scheduling any immutable body, even if relays is malformed.
func (a *App) acceptRelayRoot(ctx context.Context, p github.Publication, bundled bool) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	a.prefs.mu.Lock()
	defer a.prefs.mu.Unlock()
	r := a.relays
	if r.corrupt || p.Sequence < r.root.Sequence {
		return github.ErrMarketMoved
	}
	if p.Sequence <= r.saved.BlockedThrough {
		return github.ErrMarketHead
	}
	d, err := describeRelays(p.Index)
	if !followsPublication(p, r.root) || err != nil || !d.supersedes(r.target) {
		return a.blockRelayRootLocked(ctx, p.Sequence)
	}
	r.unchanged = r.root.Head == p.Head && r.active.Head == p.Head || d.Revision == emptyCount
	r.root, r.target = p, d
	r.saved.Latest = p.MarketRelease
	r.saved.Managed = d.Revision > emptyCount
	r.saved.Suspended = false
	if bundled {
		r.saved.BundleFloor = max(r.saved.BundleFloor, d.Revision)
	}
	if a.relays.root.Head == p.Head && !a.relays.saved.Suspended && r.saved.BundleFloor == a.relays.saved.BundleFloor {
		a.relays.unchanged = r.unchanged
		return nil
	}
	return a.saveRelayStateLocked(ctx, r)
}

func (a *App) activateRelays(ctx context.Context, p github.Publication, data []byte, bundled bool) error {
	a.prefs.mu.Lock()
	defer a.prefs.mu.Unlock()
	r := a.relays
	if r.root.Head != p.Head || r.saved.Suspended || r.corrupt || !p.Expires.After(time.Now()) {
		return github.ErrMarketMoved
	}
	if !bundled && !a.relayUpdatesEnabledLocked() {
		return nil
	}
	m, err := r.target.verify(data, r.saved.History)
	if err != nil {
		return err
	}
	r.active, r.manifest = p, m
	r.saved.Complete, r.saved.Body, r.saved.Activated = p.MarketRelease, data, true
	history := maps.Clone(r.saved.History)
	if history == nil {
		history = make(map[string]relayEntry)
	}
	for _, e := range m.Entries {
		history[e.ID] = e
	}
	r.saved.History = history
	return a.saveRelayStateLocked(ctx, r)
}
