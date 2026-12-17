package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	sourceFile  = "catalog.source.json"
	packagesDir = "packages"
	jsonSuffix  = ".json"
	errPath     = "unexpected package path or file type"
)

func regular(path string) (os.FileInfo, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(errPath)
	}
	return info, nil
}
func readDefinition(path string, out any) error {
	info, err := regular(path)
	if err != nil {
		return err
	}
	if info.Size() > MaxBytes {
		return ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := limited(f, MaxBytes)
	if err != nil {
		return err
	}
	return decode(b, out)
}
func (t Tree) CheckSize() (int, error) {
	b, e := json.Marshal(t.Source)
	if e != nil {
		return zero, e
	}
	size := len(b)
	for _, p := range t.Packages {
		b, e = json.Marshal(p)
		if e != nil {
			return zero, e
		}
		size += len(b)
	}
	if size > MaxBytes {
		return size, fmt.Errorf(errBudget, MaxBytes)
	}
	return size, nil
}
func ReadTree(root string) (Tree, error) {
	t := Tree{Packages: []Package{}}
	if err := readDefinition(filepath.Join(root, sourceFile), &t.Source); err != nil {
		return Tree{}, fmt.Errorf(fieldError, sourceFile, err)
	}
	if err := t.Source.validate(); err != nil {
		return Tree{}, fmt.Errorf(fieldError, sourceFile, err)
	}
	base := filepath.Join(root, packagesDir)
	total := zero
	seen := map[string]string{}
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(base, path)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if path == base || owner.MatchString(rel) && rel == strings.ToLower(rel) {
				return nil
			}
			return fmt.Errorf(fieldError, rel, errors.New(errPath))
		}
		if !d.Type().IsRegular() || strings.Count(rel, slash) != one || !strings.HasSuffix(rel, jsonSuffix) || len(t.Packages) >= MaxPackages {
			return fmt.Errorf(fieldError, rel, errors.New(errPath))
		}
		var p Package
		if e = readDefinition(path, &p); e != nil {
			return fmt.Errorf(fieldError, rel, e)
		}
		if e = p.validate(t.Source); e != nil {
			return fmt.Errorf(fieldError, rel, e)
		}
		if rel != p.Repository.path()+jsonSuffix {
			return fmt.Errorf(fieldError, rel, errors.New(errPath))
		}
		if prev, ok := seen[p.ID]; ok {
			return fmt.Errorf(fieldError, rel, fmt.Errorf(fieldError, prev, errors.New(errDuplicate)))
		}
		seen[p.ID] = rel
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		total += len(data)
		if total > MaxBytes {
			return fmt.Errorf(errBudget, MaxBytes)
		}
		t.Packages = append(t.Packages, p)
		return nil
	})
	if err != nil {
		return Tree{}, err
	}
	slices.SortFunc(t.Packages, func(a, b Package) int { return strings.Compare(a.ID, b.ID) })
	if _, err = t.CheckSize(); err != nil {
		return Tree{}, err
	}
	return t, nil
}
