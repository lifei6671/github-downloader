package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	fixtureExtensionID = "reviewed-alpha"
	fixtureFormerID    = "reviewed-former"
	fixtureRadix       = 10
	fixtureRelayHost   = "download.mirror.dev"
	fixtureRelayGroup  = "alpha"
	fixtureLoopback    = "127.0.0.1"
	fixtureLAN         = "router.lan"
	fixtureReserved    = "demo.example.org"
	fixtureRelayURL    = "https://download.mirror.dev"
	fixtureHeader      = `"version":1`
	fixtureRepeat      = `"version":1,"version":1`
	fixtureUnknown     = `"version":1,"script":true`
	fixtureListing     = `{"extensions":{"listings":{}}}`
	fixtureInvalid     = `{"extensions":{"relay_revocations":{"version":1,"revision":2,"disabled":["gh-proxy"]},"relays":null}}`
	fixtureBadDisable  = `{"extensions":{"relay_revocations":{"version":1,"revision":2,"disabled":["custom-test"]}}}`
	fixtureEmpty       = `{}`
)

func relayFixture(t *testing.T, revision int64, disabled []string, entries ...relayEntry) (github.Publication, []byte) {
	t.Helper()
	if disabled == nil {
		disabled = []string{}
	}
	if entries == nil {
		entries = []relayEntry{}
	}
	data, err := json.Marshal(relayManifest{Version: relayProtocol, Catalog: store.MarketCatalog, Revision: revision, Entries: entries, Disabled: disabled})
	mustCatalog(t, err)
	root, err := json.Marshal(map[string]any{relayExtensionsKey: map[string]any{
		relayRevokeKey: relayRevocations{Version: relayProtocol, Revision: revision, Disabled: disabled},
		relayFileKey:   github.MarketFile{Version: relayProtocol, Size: len(data), SHA256: catalog.Digest(data)},
	}})
	mustCatalog(t, err)
	n := strconv.FormatInt(revision, fixtureRadix)
	return github.Publication{MarketRelease: store.MarketRelease{Head: n, Commit: strings.Repeat(n, shaLength), Index: root}, Sequence: revision, Expires: time.Now().Add(time.Hour)}, data
}

func TestRelayManifestWireAndBoundaries(t *testing.T) {
	entry := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	p, data := relayFixture(t, relayProtocol, nil, entry)
	d, err := describeRelays(p.Index)
	mustCatalog(t, err)
	_, err = d.verify(data, nil)
	mustCatalog(t, err)
	history := map[string]relayEntry{fixtureFormerID: {ID: fixtureFormerID, Host: entry.Host, Group: entry.Group}}
	if _, err = d.verify(data, history); !errors.Is(err, network.ErrMarketFile) {
		t.Fatal(entry, err)
	}
	replacement, body := relayFixture(t, wantCount3, []string{fixtureFormerID}, entry)
	next, err := describeRelays(replacement.Index)
	mustCatalog(t, err)
	_, err = next.verify(body, history)
	mustCatalog(t, err)
	if _, err = d.verify(data, map[string]relayEntry{entry.ID: {Host: network.RelayHost, Group: entry.Group}}); err == nil {
		t.Fatal(entry)
	}
	for _, raw := range []string{
		strings.Replace(string(data), fixtureHeader, fixtureRepeat, singleItem),
		strings.Replace(string(data), fixtureHeader, fixtureUnknown, singleItem),
		strings.ReplaceAll(string(data), entry.Host, fixtureLoopback),
		strings.ReplaceAll(string(data), entry.Host, fixtureLAN),
		strings.ReplaceAll(string(data), entry.Host, fixtureReserved),
		strings.ReplaceAll(string(data), entry.Host, network.RelayHost),
		strings.ReplaceAll(string(data), entry.Host, githubHost),
		strings.ReplaceAll(string(data), entry.Host, fixtureRelayURL),
	} {
		d.File.SHA256, d.File.Size = catalog.Digest([]byte(raw)), len(raw)
		if _, err = d.verify([]byte(raw), nil); !errors.Is(err, network.ErrMarketFile) {
			t.Fatal(raw, err)
		}
	}
	raw, err := relaySeeds.ReadFile(relayBaselinePath)
	mustCatalog(t, err)
	d.File.SHA256, d.File.Size = catalog.Digest(raw), len(raw)
	m, err := d.verify(raw, nil)
	if err != nil || len(m.Entries) != emptyCount {
		t.Fatal(m, err)
	}
	if !sameMarketContent(p.Index, []byte(fixtureEmpty)) || sameMarketContent(p.Index, []byte(fixtureListing)) {
		t.Fatal(string(p.Index))
	}
	if _, err = describeRelays([]byte(fixtureBadDisable)); err == nil {
		t.Fatal(fixtureBadDisable)
	}
}

// The signature and immutable root are exercised by TestRelayRootStopsBeforeCatalogAndPinsRenewal.
// Replay the app's post-verification boundary with no network access.
func TestRelayCheckpointReplacementAndLegacyProjection(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	entry := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	first, data := relayFixture(t, relayProtocol, nil, entry)
	mustCatalog(t, a.acceptRelayRoot(ctx, first, false))
	if !a.RelayUpdateStatus().Pending || slices.Contains(a.Network.RelayOrder(), entry.ID) {
		t.Fatal(a.RelayUpdateStatus())
	}
	reads := emptyCount
	reader := github.CatalogReader{Raw: func(ctx context.Context, repo, commit string, kind network.CatalogResource) (*http.Response, error) {
		reads++
		if !network.IsMarketRequest(ctx) || repo != github.ProjectCatalog || commit != first.Commit || kind != network.CatalogRelays {
			return nil, github.ErrCatalog
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data))}, nil
	}}
	mustCatalog(t, a.completeRelays(ctx, reader, first))
	if !slices.Contains(a.Network.RelayOrder(), entry.ID) || a.RelayUpdateStatus().Pending {
		t.Fatal(a.Network.RelayOrder())
	}
	renewal := first
	renewal.Sequence++
	renewal.Head = nextHashChar
	mustCatalog(t, a.acceptRelayRoot(ctx, renewal, false))
	mustCatalog(t, a.completeRelays(ctx, reader, renewal))
	if reads != singleItem || a.currentRelayState().active.Head != renewal.Head {
		t.Fatal(reads)
	}
	prefs := a.Preferences()
	custom := (network.RelayChoice{}).Edit(testRelayName, entry.endpoint(), false)
	prefs.Relays = append(prefs.Relays, custom)
	mustCatalog(t, a.Save(ctx, prefs))
	if slices.Contains(a.Network.RelayOrder(), entry.ID) {
		t.Fatal(a.Network.RelayOrder())
	}
	prefs.SetBuiltinEnabled(false)
	mustCatalog(t, a.Save(ctx, prefs))
	if !slices.ContainsFunc(a.Network.RelayStatuses(), func(s network.RelayStatus) bool {
		return s.ID == custom.ID && s.Group == entry.Group && !s.Enabled
	}) {
		t.Fatal(a.Network.RelayStatuses())
	}
	prefs.SetBuiltinEnabled(true)
	prefs.Relays = prefs.Relays[:len(prefs.Relays)-singleItem]
	mustCatalog(t, a.Save(ctx, prefs))
	next, empty := relayFixture(t, wantCount3, []string{network.RelayID})
	mustCatalog(t, a.acceptRelayRoot(ctx, next, false))
	mustCatalog(t, a.Save(ctx, prefs))
	if slices.Contains(a.Network.RelayOrder(), network.RelayID) || !slices.Contains(a.Network.RelayOrder(), entry.ID) {
		t.Fatal(a.Network.RelayOrder())
	}
	var projected storedPreferences
	mustCatalog(t, a.Store.Get(ctx, preferencesKey, &projected))
	if projected.Relays[firstIndex].Enabled || network.ValidateRelays(projected.Relays) != nil {
		t.Fatal(projected.Relays)
	}
	if err = a.activateRelays(ctx, first, data, false); !errors.Is(err, github.ErrMarketMoved) {
		t.Fatal(err)
	}
	if err = a.activateRelays(ctx, next, data, false); !errors.Is(err, network.ErrMarketFile) {
		t.Fatal(err)
	}
	mustCatalog(t, a.activateRelays(ctx, next, empty, false))
	if slices.Contains(a.Network.RelayOrder(), entry.ID) || !a.currentRelayState().saved.Activated {
		t.Fatal(a.Network.RelayOrder())
	}
	if err = a.acceptRelayRoot(ctx, first, false); !errors.Is(err, github.ErrMarketMoved) {
		t.Fatal(err)
	}
}

func TestReleaseRejectsUnsignedRelaySeed(t *testing.T) {
	files, r := seedFixture(t)
	if data, err := PrepareMarketSeed(t.Context(), fixtureReader(r).RequireSignature()); !errors.Is(err, github.ErrMarketHead) || data != nil || r.calls.Load() != emptyCount {
		t.Fatal(err, len(data), r.calls.Load())
	}
	if data, err := PrepareRelaySeed(files[MarketSeedFile].Data); !errors.Is(err, github.ErrMarketHead) || data != nil {
		t.Fatal(err, len(data))
	}
}

func TestRelayReauthorizeOfflineRenewal(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	entry := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	first, data := relayFixture(t, singleItem, nil, entry)
	mustCatalog(t, a.acceptRelayRoot(ctx, first, false))
	mustCatalog(t, a.activateRelays(ctx, first, data, false))
	offline := new(offlineMarket)
	a.catalog.reader = offline
	p := a.Preferences()
	p.Recommendations = false
	p.SetBuiltinEnabled(false)
	mustCatalog(t, a.Save(ctx, p))
	renewed := first
	renewed.Sequence++
	renewed.Head = nextHashChar
	mustCatalog(t, a.acceptRelayRoot(ctx, renewed, false))
	a.prefs.mu.Lock()
	a.relays.active.Expires = time.Now().Add(-time.Minute)
	a.prefs.mu.Unlock()
	p.SetBuiltinEnabled(true)
	mustCatalog(t, a.Save(ctx, p))
	if offline.calls.Load() != emptyCount || a.currentRelayState().active.Head != renewed.Head || !slices.Contains(a.Network.RelayOrder(), entry.ID) {
		t.Fatal(offline.calls.Load(), a.RelayUpdateStatus())
	}
}

func TestRelayRootAppliesRevocationBeforeBadDescriptor(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	p, _ := relayFixture(t, relayProtocol, nil)
	p.Index = []byte(fixtureInvalid)
	mustCatalog(t, a.acceptRelayRoot(ctx, p, false))
	if err = a.completeRelays(ctx, github.CatalogReader{}, p); !errors.Is(err, network.ErrMarketFile) || slices.Contains(a.Network.RelayOrder(), network.RelayID) {
		t.Fatal(err, a.Network.RelayOrder())
	}
	var saved relayCheckpoint
	mustCatalog(t, a.Store.Get(ctx, relayCheckpointKey, &saved))
	if !saved.Managed || saved.Activated || saved.Latest.Head != p.Head {
		t.Fatal(saved)
	}
}

func TestRelayWithdrawalKeepsLegacySlotAndMobileGate(t *testing.T) {
	ctx := t.Context()
	ep, err := network.ParseRelayEndpoint(testRelayURL, network.RelayURL)
	mustCatalog(t, err)
	custom := (network.RelayChoice{}).Edit(testRelayName, ep, true)
	entry := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	desktop, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer desktop.Close()
	mobile, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer mobile.Close()
	for _, a := range []*App{desktop, mobile} {
		p := a.Preferences()
		p.SetBuiltinEnabled(true)
		last := len(p.Relays) - singleItem
		withdrawn := p.Relays[last].ID
		p.Relays = slices.Insert(p.Relays, last, custom)
		mustCatalog(t, a.Save(ctx, p))
		root, data := relayFixture(t, relayProtocol, []string{withdrawn}, entry)
		mustCatalog(t, a.acceptRelayRoot(ctx, root, true))
		mustCatalog(t, a.activateRelays(ctx, root, data, true))
		order := a.Network.RelayOrder()
		if slices.Contains(order, withdrawn) || !slices.Contains(order, custom.ID) {
			t.Fatal(order)
		}
		if a.mobile && !mobileRelayExpansion {
			if slices.Contains(order, entry.ID) {
				t.Fatal(order)
			}
		} else if slices.Index(order, entry.ID) <= slices.Index(order, custom.ID) {
			t.Fatal(order)
		}
		a.suspendBundledRelays(ctx, github.ErrMarketHead)
		if order = a.Network.RelayOrder(); !slices.Equal(order, []string{custom.ID}) {
			t.Fatal(order)
		}
	}
}
