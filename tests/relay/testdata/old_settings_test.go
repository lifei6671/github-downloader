// Only compiled into the v0.7.1 test binary by downgrade.py.
package app

import (
	"os"
	"slices"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
)

func TestOlderRelaySettings(t *testing.T) {
	const oldSettingsDir = "RELAY_TEST_DIR"
	ctx := t.Context()
	dir := os.Getenv(oldSettingsDir)
	if dir == emptyString {
		t.Fatal(oldSettingsDir)
	}
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	p := a.Preferences()
	for i, c := range p.Relays {
		if network.IsCustomRelay(c.ID) {
			p.Relays[i].Enabled = false
			slices.Reverse(p.Relays)
			mustCatalog(t, a.Save(ctx, p))
			return
		}
	}
	if p.Relays[firstIndex].ID != network.RelayID || p.Relays[firstIndex].Enabled || !p.Relays[secondIndex].Enabled {
		t.Fatal(p.Relays)
	}
	p.Relays[secondIndex].Enabled = false
	mustCatalog(t, a.Save(ctx, p))
}
