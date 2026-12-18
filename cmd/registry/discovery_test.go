package main

import (
	"bytes"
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
