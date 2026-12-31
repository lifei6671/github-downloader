package app

import (
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExistingStoreWithoutFallbackPreference(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	a, err := Open(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.Network.FallbackEnabled() {
		t.Fatal(fallbackSettingsKey)
	}
}

func TestDownloadOrderPreference(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	want := network.AssetOrder{network.ThirdParty, network.PreferredIP, network.SystemDNS}
	if a.Preferences().AssetOrder != want || a.Network.AssetOrder() != want || !a.Network.FallbackEnabled() {
		t.Error(a.Preferences().AssetOrder, a.Network.AssetOrder(), a.Network.FallbackEnabled())
	}
	if err = a.SetFallback(ctx, false); err != nil {
		t.Fatal(err)
	}
	// Store a pre-order preferences object.
	if err = a.Store.Put(ctx, preferencesKey, map[string]any{wantLanguageLabel: languageEnglish}); err != nil {
		t.Fatal(err)
	}
	if err = a.loadPreferences(ctx); err != nil || a.Preferences().AssetOrder != want || a.Preferences().Language != languageEnglish {
		t.Fatal(a.Preferences(), err)
	}
	p := a.Preferences()
	// An explicitly saved previous default is a user choice on upgrade.
	p.AssetOrder = network.AssetOrder{network.PreferredIP, network.SystemDNS, network.ThirdParty}
	if err = a.Save(ctx, p); err != nil {
		t.Fatal(err)
	}
	bad := p
	bad.AssetOrder[secondIndex] = network.ThirdParty
	if a.Save(ctx, bad) == nil {
		t.Fatal(msgAcceptedDuplicateRoute)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	if !reflect.DeepEqual(a.Preferences(), p) || a.Network.AssetOrder() != p.AssetOrder || a.Network.FallbackEnabled() {
		t.Fatal(a.Preferences(), a.Network.AssetOrder())
	}
}
