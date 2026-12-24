package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/library"
)

const (
	checkpointIdentityBase = 900000
	checkpointInputFile    = "catalog.json"
	checkpointSiteSuffix   = "/site/public/favicon.svg"
	iconFixtureSiteURL     = iconFixtureBase + "example-owner/example-app/HEAD" + checkpointSiteSuffix
	checkpointReadmeSuffix = "/README.md"
	checkpointRepoPath     = "/app/main/"
	checkpointInitialState = "initial-state.json"
	checkpointFirstState   = "first-state.json"
	checkpointSecondState  = "second-state.json"
	marketFixtureIcon      = `<svg width="64" height="64"><rect width="64" height="64"/></svg>`
	marketFixtureLanguage  = "Go"
	marketFixtureStars     = 42
	marketFixtureOld       = "prior.json"
	marketFixtureNew       = "next.json"
	marketFixtureData      = "observations.json"
	iconFixtureTree        = "source"
	iconFixturePath        = "123456.svg"
	iconFixtureBase        = "https://raw.githubusercontent.com/"
	iconFixtureMirror      = iconFixtureBase + artworkRepository + repoSeparator + artworkBranch + repoSeparator + artworkDir + repoSeparator + iconFixturePath
	iconFixtureURL         = iconFixtureBase + "brand/artwork/main/product.svg"
	iconFixtureOld         = `<svg width="32" height="32"><defs><linearGradient id="a"/></defs><rect fill="url('#a')"/></svg>`
	iconFixtureREADME      = "![Logo](logo.svg)"
	iconFixtureReadURL     = iconFixtureBase + "example-owner/example-app/HEAD/README.md"
	iconFixtureAutoURL     = iconFixtureBase + "example-owner/example-app/HEAD/logo.svg"
	iconFixtureWrong       = iconFixtureBase + artworkRepository + "/master/icons/999.svg"
	iconFixtureAnimated    = `<svg><animate attributeName="opacity" values="1;0"/></svg>`
	iconFixtureAnotherID   = "999"
)

type iconRequest func(*http.Request) (*http.Response, error)

func (f iconRequest) DoIcon(r *http.Request) (*http.Response, error) { return f(r) }

func TestIconRotationWithFallback(t *testing.T) {
	now := time.Now()
	for _, count := range []int{iconBatch, two * iconBatch, iconBatch + one} {
		packages := make([]catalog.Package, count)
		entries := make([]catalog.Progress, count)
		sources := make(map[catalog.Repository]library.IconSource)
		for i := range packages {
			key := strconv.Itoa(checkpointIdentityBase + i)
			packages[i].ID = catalog.Prefix + key
			packages[i].Repository.ID = key
			entries[i].ID = packages[i].ID
			sources[packages[i].Repository] = library.IconSource{Path: iconFixturePath}
		}
		for range (count + iconBatch/two - one) / (iconBatch / two) {
			attempts := first
			for _, task := range iconQueue(packages, sources, nil, entries, now) {
				if attempts >= iconBatch {
					break
				}
				task.record()
				attempts += two
			}
		}
		if rest := iconQueue(packages, sources, nil, entries, now); len(rest) != first {
			t.Fatal(count, len(rest))
		}
		if rest := iconQueue(packages, sources, nil, entries, now.Add(iconRotationPeriod)); len(rest) != count {
			t.Fatal(count, len(rest))
		}
		sources[packages[first].Repository] = library.IconSource{Path: iconFixtureWrong}
		if rest := iconQueue(packages, sources, nil, entries, now); len(rest) != one || rest[first].pkg.ID != packages[first].ID {
			t.Fatal(rest)
		}
	}
}

func TestIconCheckpointPrioritizesMissingAcrossRuns(t *testing.T) {
	root := t.TempDir()
	c, e := readFile(checkCatalog, catalog.Read)
	if e != nil {
		t.Fatal(e)
	}
	p, d := c.Packages[first], c.Display[first]
	c.Packages = nil
	c.Display = nil
	var state catalog.Rotation
	state.CatalogID = c.ID
	for i := range iconBatch + three {
		key := strconv.Itoa(checkpointIdentityBase + i)
		p.Repository.Name, p.Repository.ID = key, key
		p.ID = catalog.Prefix + key
		d.ID = p.ID
		c.Packages = append(c.Packages, p)
		c.Display = append(c.Display, d)
		state.Entries = append(state.Entries, catalog.Progress{ID: p.ID})
	}
	input := filepath.Join(root, checkpointInputFile)
	if e = saveJSON(input, c); e != nil {
		t.Fatal(e)
	}
	if e = state.Bind(c); e != nil {
		t.Fatal(e)
	}
	start := filepath.Join(root, checkpointInitialState)
	if e = saveJSON(start, state); e != nil {
		t.Fatal(e)
	}
	src := filepath.Join(root, iconFixtureTree)
	tree := catalog.Tree{Source: c.Source, Packages: c.Packages}
	for i := one; i < len(tree.Packages); i++ {
		tree.Packages[i].IconURL = iconFixtureBase + tree.Packages[i].Repository.Name + checkpointRepoPath + iconFixturePath
	}
	if e = tree.ExportDirectory(t.Context(), src); e != nil {
		t.Fatal(e)
	}
	old := filepath.Join(root, marketFixtureOld)
	prior := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(nil), Icons: []catalog.ProjectIcon{{Repository: c.Packages[one].Repository, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(iconFixtureOld))}}}
	if e = saveJSON(old, prior); e != nil {
		t.Fatal(e)
	}
	t.Setenv(iconSourceEnv, src)
	t.Setenv(marketEnv, empty)
	t.Setenv(stateEnv, start)
	checkpoint := filepath.Join(root, checkpointFirstState)
	t.Setenv(freshEnv, checkpoint)
	calls := []string{}
	transport := iconRequest(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.String())
		status, body := http.StatusOK, marketFixtureIcon
		if strings.HasSuffix(r.URL.String(), checkpointReadmeSuffix) || strings.HasSuffix(r.URL.String(), checkpointSiteSuffix) {
			status, body = http.StatusNotFound, empty
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	next := filepath.Join(root, marketFixtureNew)
	if _, e = collectWithTransport(t.Context(), input, old, next, transport); e != nil {
		t.Fatal(e)
	}
	if len(calls) != iconBatch || calls[first] != tree.Packages[two].IconURL {
		t.Fatal(calls)
	}
	calls = nil
	t.Setenv(stateEnv, checkpoint)
	t.Setenv(freshEnv, filepath.Join(root, checkpointSecondState))
	output := filepath.Join(root, marketFixtureData)
	if _, e = collectWithTransport(t.Context(), input, next, output, transport); e != nil {
		t.Fatal(e)
	}
	if len(calls) != four || calls[first] != tree.Packages[iconBatch+two].IconURL || !strings.HasSuffix(calls[one], checkpointSiteSuffix) ||
		!strings.HasSuffix(calls[two], checkpointReadmeSuffix) || calls[three] != tree.Packages[one].IconURL {
		t.Fatal(calls)
	}
	got, e := readFile(output, catalog.ReadIcons)
	if e != nil || len(got.Icons) != iconBatch+two {
		t.Fatal(e, len(got.Icons))
	}
}

func TestRecollectInvalidCachedArtwork(t *testing.T) {
	c, err := readFile(checkCatalog, catalog.Read)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Setenv(iconSourceEnv, empty)
	t.Setenv(marketEnv, empty)
	previous, next := filepath.Join(root, marketFixtureOld), filepath.Join(root, marketFixtureNew)
	bad := catalog.ProjectIcon{Repository: c.Packages[first].Repository, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(iconFixtureAnimated))}
	good := bad
	good.Repository.ID = iconFixtureAnotherID
	good.Data = base64.StdEncoding.EncodeToString([]byte(iconFixtureOld))
	pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(nil), Icons: []catalog.ProjectIcon{bad, good}}
	if err := saveJSON(previous, pack); err != nil {
		t.Fatal(err)
	}
	if _, err := readFile(previous, catalog.ReadIcons); err == nil {
		t.Fatal(previous)
	}
	cache, err := readFile(previous, catalog.ReadIconCache)
	if err != nil || len(cache.Icons) != one || cache.Icons[first] != good {
		t.Fatal(err, cache)
	}
	transport := iconRequest(func(r *http.Request) (*http.Response, error) {
		body := marketFixtureIcon
		if r.URL.String() == iconFixtureSiteURL {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		}
		if r.URL.String() == iconFixtureReadURL {
			body = iconFixtureREADME
		} else if r.URL.String() != iconFixtureAutoURL {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if _, err := collectWithTransport(t.Context(), checkCatalog, previous, next, transport); err != nil {
		t.Fatal(err)
	}
	fresh, err := readFile(next, catalog.ReadIcons)
	if err != nil || len(fresh.Icons) != one || fresh.Icons[first].Data != base64.StdEncoding.EncodeToString([]byte(marketFixtureIcon)) {
		t.Fatal(err, fresh)
	}
	pack.Icons = []catalog.ProjectIcon{bad, bad}
	data, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.ReadIconCache(bytes.NewReader(data)); err == nil {
		t.Fatal(bad.Repository)
	}
}

func TestIconPublicationSources(t *testing.T) {
	c, err := readFile(checkCatalog, catalog.Read)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		url    string
		cached bool
		status int
		calls  int
		want   string
	}{
		{iconFixtureMirror, true, http.StatusOK, first, marketFixtureIcon},
		{iconFixtureURL, true, http.StatusOK, one, marketFixtureIcon},
		{iconFixtureURL, true, http.StatusNotFound, one, iconFixtureOld},
		{iconFixtureURL, false, http.StatusNotFound, four, marketFixtureIcon},
		{empty, false, http.StatusOK, three, marketFixtureIcon},
	} {
		root := t.TempDir()
		source := filepath.Join(root, iconFixtureTree)
		p := c.Packages[first]
		p.IconURL = tc.url
		tree := catalog.Tree{Source: c.Source, Packages: []catalog.Package{p}}
		if err := tree.ExportDirectory(t.Context(), source); err != nil {
			t.Fatal(err)
		}
		t.Setenv(iconSourceEnv, source)
		if tc.url == iconFixtureMirror {
			if _, err := inspect(source); err == nil {
				t.Fatal(iconFixtureMirror)
			}
			if err := os.Mkdir(filepath.Join(source, artworkDir), os.ModePerm); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source, artworkDir, iconFixturePath), []byte(marketFixtureIcon), fileMode); err != nil {
				t.Fatal(err)
			}
			if _, err := inspect(source); err != nil {
				t.Fatal(err)
			}
			p.IconURL = iconFixtureWrong
			if _, err := configuredIcons(source, []catalog.Package{p}, nil); err == nil {
				t.Fatal(iconFixtureWrong)
			}
		}
		prior := initial
		if tc.cached {
			prior = filepath.Join(root, marketFixtureOld)
			icon := catalog.ProjectIcon{Repository: p.Repository, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(iconFixtureOld))}
			if err := saveJSON(prior, catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(nil), Icons: []catalog.ProjectIcon{icon}}); err != nil {
				t.Fatal(err)
			}
		}
		calls := first
		transport := iconRequest(func(r *http.Request) (*http.Response, error) {
			calls++
			body, status := marketFixtureIcon, http.StatusOK
			switch r.URL.String() {
			case iconFixtureURL:
				status = tc.status
			case iconFixtureSiteURL:
				status = http.StatusNotFound
			case iconFixtureReadURL:
				body = iconFixtureREADME
			case iconFixtureAutoURL:
			default:
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		next := filepath.Join(root, marketFixtureNew)
		if _, err := collectWithTransport(t.Context(), checkCatalog, prior, next, transport); err != nil {
			t.Fatal(tc, err)
		}
		got, err := readFile(next, catalog.ReadIcons)
		if err != nil || len(got.Icons) != one || calls != tc.calls {
			t.Fatal(tc, err, calls)
		}
		data, err := got.Icons[first].Bytes()
		if err != nil || !bytes.Equal(data, []byte(tc.want)) {
			t.Fatal(tc, err, string(data))
		}
	}
}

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

func TestCompleteIconPackPreservesArtworkAndReleaseLists(t *testing.T) {
	const (
		fixtureCount   = 100
		iconWhitespace = 9 << 10
		identityStart  = 900000
		filler         = " "
	)
	dir := t.TempDir()
	t.Setenv(iconSourceEnv, empty)
	t.Setenv(marketEnv, empty)
	c, err := readFile(checkCatalog, catalog.Read)
	if err != nil {
		t.Fatal(err)
	}
	p, d := c.Packages[first], c.Display[first]
	c.Packages = nil
	c.Display = nil
	image := base64.StdEncoding.EncodeToString([]byte(marketFixtureIcon + strings.Repeat(filler, iconWhitespace)))
	icons := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(nil)}
	for i := range fixtureCount {
		key := strconv.Itoa(identityStart + i)
		p.Repository.ID = key
		p.Repository.Name = key
		p.ID = catalog.Prefix + key
		d.ID = p.ID
		c.Packages = append(c.Packages, p)
		c.Display = append(c.Display, d)
		icons.Icons = append(icons.Icons, catalog.ProjectIcon{Repository: p.Repository, SVG: true, Data: image})
		file := d.Profiles[first].Assets[first]
		icons.Apps = append(icons.Apps, catalog.MarketApp{ID: p.ID, Repository: p.Repository, Language: marketFixtureLanguage, Checked: d.Observed, Release: d.Release, Assets: []catalog.Asset{{ID: file.ID, Name: file.Name, Size: file.Size}}})
	}
	input, prior, next := filepath.Join(dir, marketFixtureData), filepath.Join(dir, marketFixtureOld), filepath.Join(dir, marketFixtureNew)
	if err = saveJSON(input, c); err != nil {
		t.Fatal(err)
	}
	if err = saveJSON(prior, icons); err != nil {
		t.Fatal(err)
	}
	offline := iconRequest(func(*http.Request) (*http.Response, error) { t.Fatal(checkCatalog); return nil, catalog.ErrInvalid })
	if _, err = collectWithTransport(t.Context(), input, prior, next, offline); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(next)
	if err != nil || len(b) <= catalog.IconPartBytes {
		t.Fatal(len(b), err)
	}
	got, err := catalog.ReadIcons(bytes.NewReader(b))
	if err != nil || len(got.Icons) != fixtureCount || len(got.Apps) != fixtureCount {
		t.Fatal(err, len(got.Icons), len(got.Apps))
	}
	for i, app := range got.Apps {
		if got.Icons[i] != icons.Icons[i] || len(app.Assets) != one || app.Assets[first] != icons.Apps[i].Assets[first] {
			t.Fatal(i)
		}
	}
}
