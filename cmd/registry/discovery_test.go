package main

import (
	"bytes"
	"context"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"os"
	"path/filepath"
	"testing"
)

const (
	discoveryInputFile   = "../../internal/catalog/testdata/discovery.json"
	discoveryTestPackage = "packages/example-owner/editor.json"
	discoveryFirstRun    = "first"
	discoveryNextRun     = "next"
)

func TestDiscoverReplay(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, discoveryFirstRun), filepath.Join(dir, discoveryNextRun)
	input := discoveryInputFile
	var body []byte
	for _, dest := range []string{a, b} {
		args := []string{string(discover), root, input, dest}
		if _, e := run(t.Context(), args); e != nil {
			t.Fatal(e)
		}
		if _, e := run(t.Context(), args); e == nil {
			t.Fatal(dest)
		}
		incoming, e := os.ReadFile(filepath.Join(dest, discoveryTestPackage))
		if e != nil || body != nil && !bytes.Equal(incoming, body) {
			t.Fatal(dest, e)
		}
		body = incoming
		input = filepath.Join(dest, discoveryReplay)
	}
}

func TestDiscoveryWriteFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, discoveryFirstRun)
	// Two files targeting the same path force the second exclusive write to fail.
	row := catalog.DiscoveryRow{Path: discoveryTestPackage, Body: []byte(discoveryNextRun)}
	report := catalog.DiscoveryReport{Rows: []catalog.DiscoveryRow{row, row}}
	if _, err := writeDiscovery(t.Context(), path, report, catalog.DiscoveryInput{}); err == nil {
		t.Fatal(path)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	report.Rows = report.Rows[:one]
	if _, err := writeDiscovery(ctx, path, report, catalog.DiscoveryInput{}); err == nil {
		t.Fatal(path)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != first {
		t.Fatal(entries, err)
	}
}
