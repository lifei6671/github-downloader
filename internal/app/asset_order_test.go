package app

import (
	"github.com/lifei6671/github-downloader/internal/network"
	"reflect"
	"testing"
)

func TestDownloadOrderPreference(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	legacy := Defaults()
	// Store a pre-order preferences object.
	if err = a.Store.Put(ctx, preferencesKey, map[string]any{wantLanguageLabel: languageEnglish}); err != nil {
		t.Fatal(err)
	}
	if err = a.load(ctx); err != nil || a.Preferences().AssetOrder != legacy.AssetOrder || a.Preferences().Language != languageEnglish {
		t.Fatal(a.Preferences(), err)
	}
	p := a.Preferences()
	p.AssetOrder = network.AssetOrder{network.ThirdParty, network.SystemDNS, network.PreferredIP}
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
