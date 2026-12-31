package app

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	testRelayURL        = "https://mirror.example.org/get/?src={url}"
	testRelayName       = "Mirror"
	testRelaySettings   = "Relays"
	testRelayOrder      = "AssetOrder"
	msgRelayPreferences = "relay preferences changed unexpectedly"
)

func TestCustomRelayPreferences(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	a, err := Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	old := network.DefaultRelays()
	old[firstIndex], old[thirdIndex] = old[thirdIndex], old[firstIndex]
	old[secondIndex].Enabled = false
	order := network.AssetOrder{network.ThirdParty, network.SystemDNS, network.PreferredIP}
	if err = a.Store.Put(ctx, preferencesKey, map[string]any{testRelaySettings: old, testRelayOrder: order}); err != nil {
		t.Fatal(err)
	}
	if err = a.loadPreferences(ctx); err != nil {
		t.Fatal(err)
	}
	p := a.Preferences()
	if !reflect.DeepEqual(old, p.Relays) || order != p.AssetOrder {
		t.Fatal(msgRelayPreferences)
	}
	ep, err := network.ParseRelayEndpoint(testRelayURL, network.RelayURL)
	if err != nil {
		t.Fatal(err)
	}
	custom := (network.RelayChoice{}).Edit(testRelayName, ep, false)
	p.Relays = append([]network.RelayChoice{custom}, p.Relays...)
	p.PauseSubscriptions = true
	p.DoHProviders[firstIndex] = true
	p.Directory = dir
	if err = a.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.PauseSubscriptions = false
	if err = a.Save(ctx, p); err != nil || a.Network.RelayStatuses()[firstIndex].RelaySource.Endpoint != ep {
		t.Fatal(msgRelayPreferences, err)
	}
	p.Relays[firstIndex].Enabled = true
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err = a.Save(canceled, p); !errors.Is(err, context.Canceled) || a.Network.RelayStatuses()[firstIndex].Enabled || a.Preferences().Relays[firstIndex].Enabled {
		t.Fatal(msgRelayPreferences, err)
	}
	p.Relays[firstIndex].Enabled = false
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if !reflect.DeepEqual(a.Preferences(), p) || a.Network.RelayStatuses()[firstIndex].ID != custom.ID {
		t.Fatal(msgRelayPreferences)
	}
}

func TestMarketDiscardLegacyAPIRelay(t *testing.T) {
	const apiHost = "api.github.com"
	const root = "/"
	ctx := t.Context()
	dir := t.TempDir()
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	ep, err := network.ParseRelayEndpoint(testRelayURL, network.RelayURL)
	mustCatalog(t, err)
	want := append([]network.RelayChoice{(network.RelayChoice{}).Edit(testRelayName, ep, true)}, network.DefaultRelays()...)
	want[secondIndex].Enabled = false
	bad := (network.RelayChoice{}).Edit(testRelayName, network.RelayEndpoint{Host: apiHost, Prefix: root, Format: network.RelayURL}, true)
	relays := append([]network.RelayChoice{bad}, want...)
	mustCatalog(t, a.Store.Put(ctx, preferencesKey, map[string]any{testRelaySettings: relays}))
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	if p := a.Preferences(); !reflect.DeepEqual(p.Relays, want) {
		t.Fatal(p.Relays)
	}
}
