package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	MaxSubmission = 256 << 10
	gitDir        = ".git"
	workflowDir   = "/.github/workflows/"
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
			// A draft copied from a published catalog cannot see the source icon.
			if p.IconURL == empty {
				p.IconURL = old.IconURL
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

type DraftProblems struct {
	IDs   []string
	Cause error
}

func (d *DraftProblems) Error() string { return d.Cause.Error() }
func (d *DraftProblems) Unwrap() error { return d.Cause }

// CollectDraft never inherits repository visibility from a prior snapshot.
func (t Tree) CollectDraft(ctx context.Context, client *github.Client, now func() time.Time) (Facts, error) {
	if e := t.Validate(); e != nil {
		issues := &DraftProblems{Cause: e}
		for _, p := range t.Packages {
			if p.validate(t.Source) != nil {
				issues.IDs = append(issues.IDs, p.ID)
			}
		}
		return Facts{}, issues
	}
	fresh := &github.Client{HTTP: client.HTTP, Account: client.Account}
	all := Facts{ID: t.ID, Observations: []Observation{}}
	issues := &DraftProblems{}
	for _, p := range t.Packages {
		single := Tree{Source: t.Source, Packages: []Package{p}}
		f, err := single.Collect(ctx, fresh, Catalog{}, now)
		if err != nil {
			var status *network.StatusError
			if ctx.Err() != nil || !network.RetryAt(err).IsZero() || errors.As(err, &status) && status.Status == http.StatusTooManyRequests {
				return Facts{}, err
			}
			if issues.Cause == nil {
				issues.Cause = err
			}
			issues.IDs = append(issues.IDs, p.ID)
			continue
		}
		all.Observations = append(all.Observations, f.Observations...)
	}
	if issues.Cause != nil {
		return Facts{}, issues
	}
	return all, nil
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
	for _, row := range v.Rows {
		if row.Issue == Changed {
			return Catalog{}, nil, ErrChanged
		}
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
func validDestination(path string) bool {
	if !filepath.IsLocal(filepath.Base(path)) || filepath.Base(path) == current {
		return false
	}
	absolute, e := filepath.Abs(path)
	if e != nil {
		return false
	}
	clean := strings.ToLower(filepath.ToSlash(absolute)) + slash
	if strings.Contains(clean, slash+gitDir+slash) || strings.Contains(clean, workflowDir) {
		return false
	}
	parent := filepath.Dir(absolute)
	info, e := os.Lstat(parent)
	if e != nil || !info.IsDir() {
		return false
	}
	resolved, e := filepath.EvalSymlinks(parent)
	if e != nil {
		return false
	}
	canonical := strings.ToLower(filepath.ToSlash(resolved)) + slash
	return !strings.Contains(canonical, slash+gitDir+slash) && !strings.Contains(canonical, workflowDir)
}
func ExistingDigest(path string) (string, error) {
	if !validDestination(path) {
		return empty, ErrInvalid
	}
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
	if !validDestination(path) || len(data) > MaxBytes {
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
	if !validDestination(path) {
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
	if t.Fingerprint() != check.Fingerprint() {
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

func (t Tree) Fingerprint() string {
	t.Packages = append([]Package{}, t.Packages...)
	slices.SortFunc(t.Packages, func(a, b Package) int { return strings.Compare(a.ID, b.ID) })
	return hash(t)
}

// PublishedFingerprint compares a source tree to a v1 snapshot without
// changing the full fingerprint used to detect concurrent source edits.
func (t Tree) PublishedFingerprint() string {
	t.Packages = t.publishedPackages()
	return hash(t)
}
