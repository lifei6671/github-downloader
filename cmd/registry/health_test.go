package main

import (
	"github.com/lifei6671/github-downloader/internal/catalog"
	"os"
	"path/filepath"
	"testing"
)

const (
	checkFixture = "../../internal/catalog/testdata/check.json"
	checkCatalog = "../../internal/catalog/testdata/catalog.json"
)

func TestCheckReplay(t *testing.T) {
	t.Setenv(rotationEnv, empty)
	t.Setenv(stateEnv, empty)
	in, err := readFile(checkFixture, catalog.ReadCheck)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(checkCatalog)
	if err != nil {
		t.Fatal(err)
	}
	in.Snapshot = catalog.Digest(data)
	dir := t.TempDir()
	request := filepath.Join(dir, rows)
	if err = saveJSON(request, in); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, output)
	args := []string{string(check), checkCatalog, request, out}
	result, err := run(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	report := result.(catalog.CheckReport)
	if report.Checked != one || report.Requests != first || report.Complete != one {
		t.Fatal(report)
	}
	state, err := readFile(filepath.Join(out, healthStateFile), catalog.ReadHealth)
	if err != nil || !state.Replay {
		t.Fatal(state, err)
	}
	for _, file := range []string{healthMarkdown, healthReportFile} {
		if stat, e := os.Stat(filepath.Join(out, file)); e != nil || stat.Size() == first {
			t.Fatal(file, e)
		}
	}
	if _, err = run(t.Context(), args); err == nil {
		t.Fatal(out)
	}
}
