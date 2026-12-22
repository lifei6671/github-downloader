package catalog

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const (
	sourcePath      = "testdata/source"
	wrongCategory   = "not-defined"
	altRepo         = "other"
	upperOwner      = "EXAMPLE-OWNER"
	escape          = "../app"
	dirMode         = 0700
	definitionMode  = 0600
	upstreamIcon    = "https://github.com/example-owner/example-app/blob/main/logo.png"
	otherIcon       = "https://example.org/logo.png"
	replacementIcon = "https://github.com/example-owner/example-app/blob/main/new.png"
)

func TestSourceIconStaysOutOfPublishedCatalog(t *testing.T) {
	base, tree, facts := example(t)
	p := base.Packages[zero]
	p.IconURL = upstreamIcon
	tree.Packages = []Package{p}
	b, err := p.Submission(tree)
	if err != nil || !bytes.Contains(b, []byte(upstreamIcon)) {
		t.Fatal(err, string(b))
	}
	for _, old := range []Catalog{{}, base} {
		result, err := tree.Resolve(facts, old)
		if err != nil {
			t.Fatal(err)
		}
		next, data, err := tree.Build(result, old, newTime)
		if err != nil || bytes.Contains(data, []byte(iconField)) || next.Packages[zero].IconURL != empty || next.Revision != base.Revision {
			t.Fatal(err, string(data))
		}
	}
	base.Packages[zero] = p
	emptyIcon := bytes.ReplaceAll(marshal(t, p), []byte(upstreamIcon), nil)
	if _, err := ParsePackage(emptyIcon); err == nil {
		t.Fatal(iconField)
	}
	emptyPublishedIcon := bytes.ReplaceAll(marshal(t, base), []byte(upstreamIcon), nil)
	if _, err := Read(bytes.NewReader(emptyPublishedIcon)); err == nil {
		t.Fatal(iconField)
	}
	if _, err := Read(bytes.NewReader(marshal(t, base))); err == nil {
		t.Fatal(iconField)
	}
	tree.Packages[zero].IconURL = otherIcon
	if err := tree.Validate(); err == nil {
		t.Fatal(otherIcon)
	}
}

func TestSubmissionPreservesSourceIcon(t *testing.T) {
	_, target, _ := example(t)
	target.Packages[zero].IconURL = upstreamIcon
	before := target.Fingerprint()
	for _, change := range []struct{ input, want string }{{empty, upstreamIcon}, {replacementIcon, replacementIcon}} {
		p := target.Packages[zero]
		p.Description = altRepo
		p.IconURL = change.input
		data, err := p.Submission(target)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParsePackage(data)
		if err != nil || got.IconURL != change.want || got.PublishedHash() != p.PublishedHash() || before != target.Fingerprint() {
			t.Fatal(err, got)
		}
	}
}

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
