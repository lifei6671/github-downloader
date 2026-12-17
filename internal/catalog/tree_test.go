package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

const (
	sourcePath     = "testdata/source"
	wrongCategory  = "not-defined"
	altRepo        = "other"
	upperOwner     = "EXAMPLE-OWNER"
	escape         = "../app"
	dirMode        = 0700
	definitionMode = 0600
)

func TestTree(t *testing.T) {
	tree, e := ReadTree(sourcePath)
	if e != nil {
		t.Fatal(e)
	}
	original := tree.Packages[zero]
	for i, mutate := range []func(*Package){
		func(p *Package) { p.Category = wrongCategory },
		func(p *Package) { p.Repository.Name = escape },
		func(p *Package) { p.Repository.Name = altRepo },
		func(p *Package) { p.Repository.Owner = upperOwner },
	} {
		dir := t.TempDir()
		write := func(name string, v any) {
			if e := os.MkdirAll(filepath.Dir(name), dirMode); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(name, marshal(t, v), definitionMode); e != nil {
				t.Fatal(e)
			}
		}
		write(filepath.Join(dir, sourceFile), tree.Source)
		path := filepath.Join(dir, packagesDir, original.Repository.path()+jsonSuffix)
		write(path, original)
		p := original
		mutate(&p)
		if p.Repository.Name == altRepo {
			path = filepath.Join(dir, packagesDir, p.Repository.path()+jsonSuffix)
		}
		if p.Repository.Owner == upperOwner {
			// On a case-insensitive file system use a fresh path to retain the spelling.
			path = filepath.Join(dir, packagesDir, upperOwner+altRepo, original.Repository.Name+jsonSuffix)
		}
		write(path, p)
		if _, e := ReadTree(dir); e == nil {
			t.Fatal(i)
		}
	}
}
