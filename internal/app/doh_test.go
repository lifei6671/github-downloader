package app

import (
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
)

func TestLegacyDoHSelection(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	for name, want := range map[string]network.DoHSelection{
		emptyString: {true}, network.DoHCloudflare: {false, true}, network.DoHGoogle: {false, false, true},
	} {
		old := map[string]any{sampleUseAliDoH: true}
		if name != emptyString {
			old[sampleDoHProvider] = name
		}
		if err := a.Store.Put(ctx, preferencesKey, old); err != nil {
			t.Fatal(err)
		}
		if err := a.loadPreferences(ctx); err != nil {
			t.Fatal(err)
		}
		if p := a.Preferences(); p.DoHProviders != want {
			t.Fatal(name, p.DoHProviders)
		}
	}
	for _, on := range []bool{false, true} {
		old := map[string]any{sampleUseAliDoH: on, sampleDoHProviders: network.DoHSelection{true, false, true}}
		if err := a.Store.Put(ctx, preferencesKey, old); err != nil {
			t.Fatal(err)
		}
		if err := a.loadPreferences(ctx); err != nil {
			t.Fatal(err)
		}
		if got := a.Preferences().DoHProviders; got != (network.DoHSelection{on, false, on}) {
			t.Fatal(got)
		}
	}
}

const (
	sampleDoHProvider  = "DoHProvider"
	sampleDoHProviders = "DoHProviders"
	sampleUseAliDoH    = "UseAliDoH"
)
