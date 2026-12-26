package main

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/lifei6671/github-downloader/internal/app"
)

func TestMarketSnapshotRequiresValidInputAndExclusiveOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), desktopDir, app.MarketSeedFile)
	if _, err := marketSnapshot(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := writeSnapshot(path, []byte(sampleChangedFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := marketSnapshot(path); !errors.Is(err, zip.ErrFormat) {
		t.Fatal(err)
	}
	if err := writeSnapshot(path, nil); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != sampleChangedFile {
		t.Fatal(err, len(data))
	}
}
