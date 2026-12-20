package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/lifei6671/github-downloader/internal/catalog"
)

const (
	marketFixtureIcon     = `<svg width="64" height="64"><rect width="64" height="64"/></svg>`
	marketFixtureLanguage = "Go"
	marketFixtureStars    = 42
	marketFixtureOld      = "prior.json"
	marketFixtureNew      = "next.json"
	marketFixtureData     = "observations.json"
)

func TestMarketPublication(t *testing.T) {
	root := t.TempDir()
	prior := filepath.Join(root, marketFixtureOld)
	raw, err := os.ReadFile(checkCatalog)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err = json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	p, d := c.Packages[first], c.Display[first]
	icon := catalog.ProjectIcon{Repository: p.Repository, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(marketFixtureIcon))}
	pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(raw), Icons: []catalog.ProjectIcon{icon}}
	if err = saveJSON(prior, pack); err != nil {
		t.Fatal(err)
	}
	stars := int64(marketFixtureStars)
	file := d.Profiles[first].Assets[first]
	info := catalog.MarketApp{ID: p.ID, Repository: p.Repository, Stars: &stars, Language: marketFixtureLanguage, Checked: d.Observed, Release: d.Release, Assets: []catalog.Asset{{ID: file.ID, Name: file.Name, Size: file.Size}}}
	// The second publication has no due packages. Preserve its observation.
	for _, updates := range []map[string]catalog.MarketApp{{p.ID: info}, {}} {
		dir := t.TempDir()
		data, next := filepath.Join(dir, marketFixtureData), filepath.Join(dir, marketFixtureNew)
		t.Setenv(marketEnv, data)
		if err = saveJSON(data, updates); err != nil {
			t.Fatal(err)
		}
		if _, err = collectIcons(t.Context(), checkCatalog, prior, next); err != nil {
			t.Fatal(err)
		}
		got, err := readFile(next, catalog.ReadIcons)
		if err != nil || got.Snapshot != pack.Snapshot || len(got.Icons) != one || got.Icons[first] != icon || len(got.Apps) != one {
			t.Fatal(got, err)
		}
		app := got.Apps[first]
		if app.Stars == nil || *app.Stars != stars || app.Language != info.Language || app.Checked != info.Checked || len(app.Assets) != one || app.Assets[first] != info.Assets[first] {
			t.Fatal(app)
		}
		prior = next
	}
	data := filepath.Join(root, marketFixtureData)
	t.Setenv(marketEnv, data)
	if err = saveJSON(data, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = collectIcons(t.Context(), checkCatalog, prior, filepath.Join(root, marketFixtureNew)); err != catalog.ErrInvalid {
		t.Fatal(err)
	}
}
