package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	msgLegacyRelayAuthority = "incorrect built-in update state"
	msgGroupOrderChanged    = "legacy mixed order lost"
	msgRelayFailure         = "failed save changed relay settings"
	msgMalformedGroup       = "uncertain relay settings enabled"
	testBrokenRelayValue    = "broken"
)

func TestRelayUpdatesFollowEnabledGroup(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	p := a.Preferences()
	if !p.BuiltinEnabled() || !a.RelayUpdateStatus().Authorized {
		t.Fatal(p, a.RelayUpdateStatus())
	}
	// Pre-existing enabled groups may have an explicit false Updates flag.
	legacy := struct {
		Enabled, Updates bool
		Projection       string
	}{Enabled: true, Projection: relayProjection(p.Relays)}
	mustCatalog(t, a.Store.Put(ctx, relayGroupKey, legacy))
	mustCatalog(t, a.loadPreferences(ctx))
	if !a.RelayUpdateStatus().Authorized {
		t.Fatal(a.RelayUpdateStatus())
	}
	p = a.Preferences()
	p.SetBuiltinEnabled(false)
	mustCatalog(t, a.Save(ctx, p))
	mustCatalog(t, a.loadPreferences(ctx))
	if a.RelayUpdateStatus().Authorized || a.Preferences().BuiltinEnabled() {
		t.Fatal(a.RelayUpdateStatus())
	}
	p.SetBuiltinEnabled(true)
	mustCatalog(t, a.Save(ctx, p))
	if !a.RelayUpdateStatus().Authorized {
		t.Fatal(a.RelayUpdateStatus())
	}
}

func TestRelayMigrationAndGroupOrder(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	legacy, err := store.Open(filepath.Join(dir, databaseFilename))
	mustCatalog(t, err)
	ep, err := network.ParseRelayEndpoint(testRelayURL, network.RelayURL)
	mustCatalog(t, err)
	custom := (network.RelayChoice{}).Edit(testRelayName, ep, true)
	old := network.DefaultRelays()
	old[secondIndex].Enabled = false
	old = slices.Insert(old, secondIndex, custom)
	mustCatalog(t, legacy.Put(ctx, preferencesKey, map[string]any{testRelaySettings: old}))
	mustCatalog(t, legacy.Close())

	open := func() *App {
		a, err := Open(ctx, dir, false)
		mustCatalog(t, err)
		return a
	}
	a := open()
	p := a.Preferences()
	if a.RelayUpdateStatus().Authorized || a.Network.FallbackEnabled() || !p.BuiltinEnabled() || !slices.Equal(p.Relays, old) {
		t.Fatal(msgLegacyRelayAuthority, p)
	}
	if rows := p.VisibleRelays(); len(rows) != secondIndex+singleItem || rows[firstIndex].ID != network.BuiltinRelayID || rows[secondIndex] != custom {
		t.Fatal(rows)
	}
	mustCatalog(t, a.SetFallback(ctx, true))
	if !a.RelayUpdateStatus().Authorized {
		t.Fatal(msgLegacyRelayAuthority)
	}
	p.MoveRelay(firstIndex, firstIndex)
	mustCatalog(t, a.Save(ctx, p))
	if !slices.Equal(p.Relays, old) {
		t.Fatal(msgGroupOrderChanged)
	}
	p.SetBuiltinEnabled(false)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(a.Save(cancelled, p), context.Canceled) || !a.Preferences().BuiltinEnabled() {
		t.Fatal(msgRelayFailure)
	}
	mustCatalog(t, a.Save(ctx, p))
	var saved storedPreferences
	mustCatalog(t, a.Store.Get(ctx, preferencesKey, &saved))
	mustCatalog(t, network.ValidateRelays(saved.Relays))
	if saved.BuiltinEnabled() || saved.Relays[secondIndex] != custom {
		t.Fatal(msgLegacyRelayAuthority, saved)
	}
	mustCatalog(t, a.Close())
	a = open()
	p = a.Preferences()
	if a.RelayUpdateStatus().Authorized || p.BuiltinEnabled() {
		t.Fatal(msgLegacyRelayAuthority, p)
	}
	p.SetBuiltinEnabled(true)
	if !slices.Equal(p.Relays, old) {
		t.Fatal(msgGroupOrderChanged, p.Relays)
	}
	p.MoveRelay(firstIndex, secondIndex)
	if p.Relays[firstIndex] != custom || !slices.Equal(p.Relays[secondIndex:], slices.Delete(slices.Clone(old), secondIndex, thirdIndex)) {
		t.Fatal(msgGroupOrderChanged, p.Relays)
	}
	mustCatalog(t, a.Save(ctx, p))
	// A supported old build rewrites only its own list. Its edits are
	// honoured and old exclusions persist while the group stays enabled.
	downgrade := slices.Clone(old)
	downgrade[firstIndex].Enabled = false
	downgrade[thirdIndex].Enabled = true
	mustCatalog(t, a.Store.Put(ctx, preferencesKey, map[string]any{testRelaySettings: downgrade}))
	mustCatalog(t, a.Close())
	a = open()
	defer a.Close()
	p = a.Preferences()
	if !p.BuiltinEnabled() || !a.RelayUpdateStatus().Authorized || p.Relays[firstIndex].Enabled || p.Relays[thirdIndex].Enabled || p.Relays[secondIndex] != custom {
		t.Fatal(msgLegacyRelayAuthority, p)
	}
}

func TestRelayGroupCorruptionAndAllDisabled(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	p := a.Preferences()
	if !a.RelayUpdateStatus().Authorized || !p.BuiltinEnabled() {
		t.Fatal(msgLegacyRelayAuthority, p)
	}
	p.SetBuiltinEnabled(false)
	mustCatalog(t, a.Store.Put(ctx, preferencesKey, p))
	mustCatalog(t, a.loadPreferences(ctx))
	p = a.Preferences()
	if p.BuiltinEnabled() || a.RelayUpdateStatus().Authorized {
		t.Fatal(msgLegacyRelayAuthority)
	}
	p.SetBuiltinEnabled(true)
	if !slices.Equal(p.Relays, network.DefaultRelays()) {
		t.Fatal(msgLegacyRelayAuthority, p)
	}
	ep, err := network.ParseRelayEndpoint(testRelayURL, network.RelayURL)
	mustCatalog(t, err)
	custom := (network.RelayChoice{}).Edit(testRelayName, ep, true)
	p.Relays = append(p.Relays, custom)
	p.Language = languageEnglish
	mustCatalog(t, a.Save(ctx, p))
	mustCatalog(t, a.Store.Put(ctx, relayGroupKey, testBrokenRelayValue))
	for _, broken := range []bool{false, true} {
		if broken {
			mustCatalog(t, a.Store.Put(ctx, preferencesKey, map[string]any{testRelaySettings: []any{testBrokenRelayValue, custom}, wantLanguageLabel: languageEnglish}))
		}
		mustCatalog(t, a.loadPreferences(ctx))
		p = a.Preferences()
		statuses := a.Network.RelayStatuses()
		enabled := slices.DeleteFunc(statuses, func(s network.RelayStatus) bool { return !s.Enabled })
		if p.BuiltinEnabled() || a.RelayUpdateStatus().Authorized || p.Language != languageEnglish || !slices.Contains(p.Relays, custom) || len(enabled) != singleItem || enabled[firstIndex].ID != custom.ID {
			t.Fatal(msgMalformedGroup, p, a.Network.RelayOrder())
		}
	}
}

func TestMobileRelayModePreservesExclusions(t *testing.T) {
	p := Defaults()
	p.Relays[secondIndex].Enabled = false
	baseline := slices.Clone(p.Relays)
	mustCatalog(t, p.SetMobileChannel(PrefixChannel, mobilePrefix))
	if p.BuiltinEnabled() {
		t.Fatal(msgLegacyRelayAuthority)
	}
	mustCatalog(t, p.SetMobileChannel(DirectChannel, emptyString))
	mustCatalog(t, p.SetMobileChannel(BuiltinChannels, emptyString))
	if !p.BuiltinEnabled() || !slices.Equal(baseline, p.Relays[:len(baseline)]) || p.Relays[len(baseline)].Enabled {
		t.Fatal(msgLegacyRelayAuthority, p)
	}
}

func TestRelayRefreshReportsEffectiveState(t *testing.T) {
	for _, tc := range []struct {
		status RelayUpdateStatus
		err    error
		want   RelayUpdateResult
	}{
		{RelayUpdateStatus{}, nil, RelayInactive},
		{RelayUpdateStatus{Authorized: true}, nil, RelayNoPublication},
		{RelayUpdateStatus{Authorized: true, Pending: true}, relayFileFailure{network.ErrMarketFile}, RelayPending},
		{RelayUpdateStatus{Authorized: true, Pending: true}, network.ErrMarketFile, RelayRefreshFailed},
		{RelayUpdateStatus{Authorized: true, RevocationsOnly: true}, nil, RelayRevocationsOnly},
		{RelayUpdateStatus{Authorized: true, Latest: singleItem, Revision: singleItem}, nil, RelayUpdated},
		{RelayUpdateStatus{Authorized: true, Latest: singleItem, Unchanged: true}, nil, RelayUnchanged},
		{RelayUpdateStatus{Authorized: true, Expired: true}, nil, RelayExpired},
		{RelayUpdateStatus{Authorized: true}, network.ErrMarketFile, RelayRefreshFailed},
	} {
		if got := tc.status.Result(tc.err); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}
