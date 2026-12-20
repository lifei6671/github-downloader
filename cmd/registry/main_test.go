package main

import (
	"os"
	"path/filepath"
	"testing"
)

const (
	root   = "../../internal/catalog/testdata/source"
	fixed  = "../../internal/catalog/testdata/facts.json"
	bad    = "../../internal/catalog/testdata/invalid.json"
	when   = "2026-12-15T12:00:00Z"
	rows   = "rows.json"
	output = "catalog.json"
)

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
