package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	MaxSubmission = 256 << 10
	tempPattern   = ".catalog-*"
	exportDirMode = 0700
)

func (t Tree) Validate() error {
	if e := validatePackages(t.Source, t.Packages); e != nil {
		return e
	}
	_, e := t.CheckSize()
	return e
}
func ParsePackage(raw []byte) (Package, error) {
	var p Package
	if len(raw) > MaxBytes {
		return p, ErrInvalid
	}
	e := decode(raw, &p)
	return p, e
}
func (p Package) SubmissionPath() string {
	return packagesDir + slash + p.Repository.path() + jsonSuffix
}
func (p Package) Submission(target Tree) ([]byte, error) {
	items := slices.Clone(target.Packages)
	found := false
	for i, old := range items {
		if old.ID == p.ID {
			if old.SubmissionPath() != p.SubmissionPath() {
				return nil, ErrChanged
			}
			items[i] = p
			found = true
		}
	}
	if !found {
		items = append(items, p)
	}
	target.Packages = items
	if e := target.Validate(); e != nil {
		return nil, e
	}
	b, e := wireBytes(p)
	if e != nil {
		return nil, e
	}
	if len(b) > MaxSubmission {
		return nil, fmt.Errorf(errBudget, MaxSubmission)
	}
	check, e := ParsePackage(b)
	if e != nil || check.Hash() != p.Hash() {
		return nil, ErrInvalid
	}
	return b, nil
}
func wireBytes(v any) ([]byte, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	return append(b, newline), nil
}

// CollectDraft never inherits repository visibility from a prior snapshot.
func (t Tree) CollectDraft(ctx context.Context, client *github.Client, now func() time.Time) (Facts, error) {
	if e := t.Validate(); e != nil {
		return Facts{}, e
	}
	fresh := &github.Client{HTTP: client.HTTP, Account: client.Account}
	return t.Collect(ctx, fresh, Catalog{}, now)
}
func (t Tree) BuildDraft(f Facts, prior []byte, now time.Time) (Catalog, []byte, error) {
	var old Catalog
	var e error
	if len(prior) > zero {
		old, e = Read(bytes.NewReader(prior))
		if e != nil {
			return Catalog{}, nil, e
		}
	}
	for _, o := range f.Observations {
		if o.Issue == Changed {
			return Catalog{}, nil, ErrChanged
		}
	}
	v, e := t.Resolve(f, old)
	if e != nil {
		return Catalog{}, nil, e
	}
	c, b, e := t.Build(v, old, now.UTC().Format(time.RFC3339))
	if e == nil && c.Revision == old.Revision {
		b = prior
	}
	return c, b, e
}
func readExisting(path string) ([]byte, error) {
	info, e := regular(path)
	if e != nil {
		return nil, e
	}
	if info.Size() > MaxBytes {
		return nil, ErrInvalid
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return limited(f, MaxBytes)
}
func ExistingDigest(path string) (string, error) {
	b, e := readExisting(path)
	if errors.Is(e, os.ErrNotExist) {
		return empty, nil
	}
	if e != nil {
		return empty, e
	}
	return Digest(b), nil
}

// Publish checks the expected destination again after flushing a same-directory temporary file.
func Publish(ctx context.Context, path string, data []byte, expected string) error {
	if !filepath.IsLocal(filepath.Base(path)) || len(data) > MaxBytes {
		return ErrInvalid
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), tempPattern)
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(data)
	if e == nil {
		e = tmp.Sync()
	}
	e = errors.Join(e, tmp.Close())
	if e != nil {
		return e
	}
	b, e := readExisting(tmp.Name())
	if e != nil {
		return e
	}
	if !bytes.Equal(b, data) {
		return ErrChanged
	}
	current, e := ExistingDigest(path)
	if e != nil {
		return e
	}
	if current != expected {
		return ErrChanged
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if current == empty {
		return os.Link(tmp.Name(), path)
	}
	return os.Rename(tmp.Name(), path)
}
func (t Tree) ExportDirectory(ctx context.Context, path string) error {
	if e := t.Validate(); e != nil {
		return e
	}
	if !filepath.IsLocal(filepath.Base(path)) {
		return ErrInvalid
	}
	if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
		return os.ErrExist
	}
	root, e := os.MkdirTemp(filepath.Dir(path), tempPattern)
	if e != nil {
		return e
	}
	defer os.RemoveAll(root)
	if e = os.Mkdir(filepath.Join(root, packagesDir), exportDirMode); e != nil {
		return e
	}
	b, e := wireBytes(t.Source)
	if e != nil {
		return e
	}
	if e = Publish(ctx, filepath.Join(root, sourceFile), b, empty); e != nil {
		return e
	}
	for _, p := range t.Packages {
		rel := filepath.FromSlash(p.SubmissionPath())
		if !filepath.IsLocal(rel) {
			return ErrInvalid
		}
		dest := filepath.Join(root, rel)
		if e = os.MkdirAll(filepath.Dir(dest), exportDirMode); e != nil {
			return e
		}
		b, e = wireBytes(p)
		if e != nil {
			return e
		}
		if e = Publish(ctx, dest, b, empty); e != nil {
			return e
		}
	}
	check, e := ReadTree(root)
	if e != nil {
		return e
	}
	t.Packages = append([]Package{}, t.Packages...)
	slices.SortFunc(t.Packages, func(a, b Package) int { return strings.Compare(a.ID, b.ID) })
	if hash(t) != hash(check) {
		return ErrChanged
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if _, e = os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
		return os.ErrExist
	}
	return os.Rename(root, path)
}
