package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
)

func TestPublishedCatalogProtocol(t *testing.T) {
	v, err := run(t.Context(), []string{string(version)})
	if err != nil || v.(identity).Schema != catalog.SchemaVersion || v.(identity).Match != catalog.MatchVersion {
		t.Fatal(v, err)
	}
	// Experimental local sources must never silently change the public format.
	tree, err := catalog.ReadTree(root)
	if err != nil {
		t.Fatal(err)
	}
	tree.Schema = catalog.SchemaVersion + one
	if _, err = resolveTree(t.Context(), tree, catalog.Catalog{}, []string{rotate, rows}); err != catalog.ErrVersion {
		t.Fatal(err)
	}
}

const (
	root           = "../../internal/catalog/testdata/source"
	fixed          = "../../internal/catalog/testdata/facts.json"
	bad            = "../../internal/catalog/testdata/invalid.json"
	when           = "2026-12-15T12:00:00Z"
	rows           = "rows.json"
	output         = "catalog.json"
	statsFile      = "stats.json"
	rotationCommit = "1234567890abcdef1234567890abcdef12345678"
)

func TestRotateExportsStagedRepositoryStats(t *testing.T) {
	tree, err := catalog.ReadTree(root)
	if err != nil {
		t.Fatal(err)
	}
	facts, err := readFile(fixed, catalog.ReadFacts)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pkg := tree.Packages[first]
	old := catalog.Catalog{Source: tree.Source, Revision: one, Updated: when, Display: []catalog.Display{}, Packages: []catalog.Package{}}
	now := time.Now()
	// Complete a staged batch without visiting GitHub. No package has to
	// be polled and all unstaged requests are under cooldown.
	parent := catalog.MarketStats{Stars: new(int64), Language: empty, Topics: new([]string{}), Checked: when}
	stage := catalog.Progress{ID: pkg.ID, Definition: pkg.PublishedHash(), Due: now.Add(time.Hour).Unix(), Fact: &facts.Observations[first], Staged: &parent}
	prior := catalog.Rotation{CatalogID: tree.ID, SourceID: iconFixtureAnotherID, Schema: tree.Schema, Match: tree.Match, Checked: now.Unix(),
		Cooldown: stage.Due, Entries: []catalog.Progress{stage}}
	if err := prior.Bind(old); err != nil {
		t.Fatal(err)
	}
	t.Setenv(stateEnv, filepath.Join(dir, checkpointInitialState))
	if err := saveJSON(os.Getenv(stateEnv), prior); err != nil {
		t.Fatal(err)
	}
	t.Setenv(sourceEnv, prior.SourceID)
	t.Setenv(commitEnv, rotationCommit)
	t.Setenv(clockEnv, when)
	t.Setenv(freshEnv, filepath.Join(dir, checkpointFirstState))
	t.Setenv(marketEnv, filepath.Join(dir, marketFixtureData))
	t.Setenv(statsEnv, filepath.Join(dir, statsFile))
	result, err := resolveTree(t.Context(), tree, old, []string{rotate, filepath.Join(dir, rows)})
	if err != nil || result.(summary).Requests != first {
		t.Fatal(result, err)
	}
	data, err := os.ReadFile(os.Getenv(statsEnv))
	if err != nil {
		t.Fatal(err)
	}
	var stats map[string]catalog.MarketStats
	if err = json.Unmarshal(data, &stats); err != nil {
		t.Fatal(err)
	}
	got := stats[pkg.ID]
	if got.Checked != when || got.Stars == nil || *got.Stars != first || got.Language != empty || got.Topics == nil || len(*got.Topics) != first {
		t.Fatal(got)
	}
	if _, err = os.Stat(os.Getenv(marketEnv)); err != nil {
		t.Fatal(err)
	}
}

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	v := filepath.Join(dir, rows)
	file := filepath.Join(dir, output)
	for _, args := range [][]string{{string(version)}, {string(validate), root}, {string(resolve), root, initial, fixed, v}, {string(build), root, initial, v, when, file}, {string(validate), file}, {string(diff), file, file}} {
		if _, e := run(t.Context(), args); e != nil {
			t.Fatal(args, e)
		}
	}
	for _, args := range [][]string{nil, {string(version), initial}, {string(validate), bad}, {string(build), root, initial, v, when, file}, {string(resolve), root, initial, bad, v}} {
		if _, e := run(t.Context(), args); e == nil {
			t.Fatal(args)
		}
	}
	if _, e := os.Stat(file); e != nil {
		t.Fatal(e)
	}
}

func TestDiscoverySharedBudget(t *testing.T) {
	t.Setenv(requestLimitEnv, dash)
	args := []string{string(resolve), root, initial, changes, filepath.Join(t.TempDir(), rows)}
	if _, err := run(t.Context(), args); err != errArgs {
		t.Fatal(err)
	}
}
