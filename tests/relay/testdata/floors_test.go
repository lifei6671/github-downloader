package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	oldBinary       = "RELAY_OLD_SETTINGS"
	oldDirectory    = "RELAY_TEST_DIR="
	oldSettingsTest = "-test.run=^TestOlderRelaySettings$"
)

func runOlderRelaySettings(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Getenv(oldBinary), oldSettingsTest)
	cmd.Env = append(os.Environ(), oldDirectory+dir)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
}

func TestSignedRelayDowngrade(t *testing.T) {
	if os.Getenv(oldBinary) == emptyString {
		t.Skip(oldBinary)
	}
	t.Run(testRelayName, func(t *testing.T) {
		checkLegacyCustomEdit(t, runOlderRelaySettings)
	})
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	entry := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	seed := signedSeed(t, github.DisposableSigner(), singleItem, []string{network.RelayID}, entry)
	mustCatalog(t, a.importRelaySeed(ctx, seed))
	mustCatalog(t, a.Close())
	runOlderRelaySettings(t, dir)
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	p := a.Preferences()
	if !a.RelayUpdateStatus().Authorized || p.Relays[secondIndex].Enabled || !a.currentRelayState().saved.Activated || slices.Contains(a.Network.RelayOrder(), network.RelayID) || !slices.Contains(a.Network.RelayOrder(), entry.ID) {
		t.Fatal(p.Relays, a.Network.RelayOrder())
	}
}

func signedSeed(t *testing.T, sign func(string, int64, []byte) string, seq int64, disabled []string, entries ...relayEntry) relaySeed {
	t.Helper()
	p, data := relayFixture(t, seq, disabled, entries...)
	root, err := uniqueFields(p.Index)
	mustCatalog(t, err)
	raw, err := json.Marshal(map[string]any{testSignedSnapshot: catalog.Digest(data), testSignedVersion: marketIndexVersion, testSignedCatalog: store.MarketCatalog, relayExtensionsKey: root[relayExtensionsKey]})
	mustCatalog(t, err)
	return relaySeed{Root: store.MarketRelease{Commit: p.Commit, Head: sign(p.Commit, seq, raw), Index: raw}, Body: data}
}

func TestSignedRelayReleaseArchive(t *testing.T) {
	sign := github.DisposableSigner()
	newer := signedSeed(t, sign, wantCount3, []string{network.RelayID})
	seedZip := func(s relaySeed) []byte {
		t.Helper()
		p, e := s.verify(time.Now())
		mustCatalog(t, e)
		binding, e := json.Marshal(p.File().CatalogBinding)
		mustCatalog(t, e)
		var buf bytes.Buffer
		out := zip.NewWriter(&buf)
		for name, data := range map[string][]byte{seedSource: binding, seedCatalogIndex: p.Index, seedRelays: s.Body} {
			w, e := out.Create(name)
			mustCatalog(t, e)
			_, e = w.Write(data)
			mustCatalog(t, e)
		}
		mustCatalog(t, out.Close())
		return buf.Bytes()
	}
	const (
		archiveConfirmed = "confirmed"
		archiveSigned    = "signed"
		archivePending   = "pending"
	)
	record := map[string]any{archiveConfirmed: map[string]string{archiveSigned: newer.Root.Head}}
	raw, err := json.Marshal(record)
	mustCatalog(t, err)
	data := seedZip(newer)
	mustCatalog(t, ConfirmReleaseSeed(data, raw))
	cli, err := PrepareRelaySeed(data)
	mustCatalog(t, err)
	var decoded relaySeed
	mustCatalog(t, json.Unmarshal(cli, &decoded))
	if decoded.Root.Head != newer.Root.Head || !bytes.Equal(decoded.Body, newer.Body) {
		t.Fatal(decoded.Root.Commit)
	}
	for _, bad := range [][]byte{seedZip(signedSeed(t, sign, singleItem, nil)), replaceSeedEntry(t, data, seedRelays, nil), replaceSeedEntry(t, data, seedRelays, []byte(fixtureEmpty))} {
		if ConfirmReleaseSeed(bad, raw) == nil {
			t.Fatal(len(bad))
		}
	}
	if ConfirmReleaseSeed(data, nil) == nil {
		t.Fatal(newer.Root.Commit)
	}
	record[archivePending] = record[archiveConfirmed]
	raw, err = json.Marshal(record)
	mustCatalog(t, err)
	if ConfirmReleaseSeed(data, raw) == nil {
		t.Fatal(newer.Root.Commit)
	}
}

func TestSignedRelayFloors(t *testing.T) {
	ctx := t.Context()
	sign := github.DisposableSigner()
	entry := relayEntry{ID: fixtureExtensionID, Host: fixtureRelayHost, Group: fixtureRelayGroup}
	first := signedSeed(t, sign, singleItem, nil, entry)
	bundle := signedSeed(t, sign, singleItem+singleItem, nil)
	newer := signedSeed(t, sign, wantCount3, []string{network.RelayID})
	p, err := newer.verify(time.Time{})
	mustCatalog(t, err)
	open := func(t *testing.T, dir string) *App {
		a, e := Open(ctx, dir, false)
		mustCatalog(t, e)
		t.Cleanup(func() { a.Close() })
		return a
	}
	const (
		cancelRoot = "canceled-during-root"
		canceled   = "canceled"
		conflict   = "conflict"
		installed  = "installed"
	)
	t.Run(cancelRoot, func(t *testing.T) {
		dir := t.TempDir()
		a := open(t, dir)
		mustCatalog(t, a.importRelaySeed(ctx, first))
		work, cancel := context.WithCancel(ctx)
		defer cancel()
		server := &signedRelayServer{marketPartsReader: &marketPartsReader{catalogHTTP: marketReader(t)}, root: newer.Root.Index, head: newer.Root.Head, body: newer.Body, onRoot: cancel}
		a.catalog.reader = server
		if err := a.RefreshRelays(work); !errors.Is(err, context.Canceled) || server.files != emptyCount || slices.Contains(a.Network.RelayOrder(), network.RelayID) {
			t.Fatal(err, server.files, a.Network.RelayOrder())
		}
		mustCatalog(t, a.Close())
		a = open(t, dir)
		if a.currentRelayState().root.Head != newer.Root.Head || slices.Contains(a.Network.RelayOrder(), network.RelayID) {
			t.Fatal(a.Network.RelayOrder())
		}
	})
	t.Run(canceled, func(t *testing.T) {
		dir := t.TempDir()
		a := open(t, dir)
		mustCatalog(t, a.importRelaySeed(ctx, first))
		stopped, cancel := context.WithCancel(ctx)
		cancel()
		if err := a.acceptRelayRoot(stopped, p, false); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		_ = a.importRelaySeed(ctx, first)
		if slices.Contains(a.Network.RelayOrder(), network.RelayID) {
			t.Fatal(a.Network.RelayOrder())
		}
		mustCatalog(t, a.Close())
		a = open(t, dir)
		if slices.Contains(a.Network.RelayOrder(), network.RelayID) || a.currentRelayState().root.Sequence != p.Sequence {
			t.Fatal(a.Network.RelayOrder())
		}
	})
	t.Run(conflict, func(t *testing.T) {
		dir := t.TempDir()
		a := open(t, dir)
		mustCatalog(t, a.importRelaySeed(ctx, newer))
		bad := signedSeed(t, sign, p.Sequence+singleItem, nil)
		if err := a.importRelaySeed(ctx, bad); err == nil {
			t.Fatal(bad.Root.Commit)
		}
		mustCatalog(t, a.Close())
		a = open(t, dir)
		if err := a.acceptRelayRoot(ctx, p, false); err == nil || len(a.Network.RelayOrder()) != emptyCount {
			t.Fatal(err, a.Network.RelayOrder())
		}
		fixed := signedSeed(t, sign, p.Sequence+singleItem+singleItem, []string{network.RelayID})
		mustCatalog(t, a.importRelaySeed(ctx, fixed))
		if len(a.Network.RelayOrder()) == emptyCount {
			t.Fatal(fixed.Root.Commit)
		}
	})
	t.Run(installed, func(t *testing.T) {
		dir := t.TempDir()
		a := open(t, dir)
		mustCatalog(t, a.importRelaySeed(ctx, first))
		mustCatalog(t, a.Store.Put(ctx, store.MarketReleaseKey, newer.Root))
		mustCatalog(t, a.Close())
		a = open(t, dir)
		if slices.Contains(a.Network.RelayOrder(), network.RelayID) {
			t.Fatal(a.Network.RelayOrder())
		}
		mustCatalog(t, a.importRelaySeed(ctx, bundle))
		if slices.Contains(a.Network.RelayOrder(), entry.ID) || a.currentRelayState().root.Sequence != p.Sequence {
			t.Fatal(a.Network.RelayOrder())
		}
		mustCatalog(t, a.Close())
		a = open(t, dir)
		if slices.Contains(a.Network.RelayOrder(), entry.ID) {
			t.Fatal(a.Network.RelayOrder())
		}
	})
}
