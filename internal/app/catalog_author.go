package app

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

type AuthorDraft struct {
	Record store.Draft
	Tree   catalog.Tree
}

func NewDraft(tree catalog.Tree) AuthorDraft {
	// The protocol tree contains only JSON primitives. Drafts must own all
	// nested rules, groups and locks independently of a subscribed snapshot.
	raw, err := json.Marshal(tree)
	if err != nil {
		panic(err)
	}
	tree = catalog.Tree{}
	if err = json.Unmarshal(raw, &tree); err != nil {
		panic(err)
	}
	tree.ID = uuid.NewString()
	tree.Schema, tree.Match = catalog.SchemaVersion, catalog.MatchVersion
	return AuthorDraft{Tree: tree}
}
func (a *App) OpenDraft(ctx context.Context, id int64) (AuthorDraft, error) {
	d, e := a.Store.Draft(ctx, id)
	if e != nil {
		return AuthorDraft{}, e
	}
	r := AuthorDraft{Record: d}
	e = json.Unmarshal(d.Body, &r.Tree)
	if e == nil && r.Tree.ID != d.UUID {
		e = store.ErrCatalogStale
	}
	return r, e
}
func (a *App) DraftFromFile(ctx context.Context, path string, resume int64) (AuthorDraft, error) {
	p, e := a.PreviewFile(ctx, path, unsetID)
	if e != nil {
		return AuthorDraft{}, e
	}
	if resume == unsetID {
		return NewDraft(catalog.Tree{Source: p.Source, Packages: p.Packages}), nil
	}
	d, e := a.OpenDraft(ctx, resume)
	if e != nil {
		return d, e
	}
	if d.Record.UUID != p.Source.ID || d.Record.Revision != p.Revision || d.Record.Digest != p.Digest || !bytes.Equal(d.Record.Snapshot, p.binding.Snapshot) {
		return AuthorDraft{}, store.ErrCatalogStale
	}
	return d, nil
}
func (a *App) SaveDraft(ctx context.Context, d AuthorDraft) (AuthorDraft, error) {
	body, e := json.Marshal(d.Tree)
	if e != nil {
		return d, e
	}
	if len(body) > catalog.MaxBytes {
		return d, catalog.ErrInvalid
	}
	rec := d.Record
	rec.Body = body
	rec.UUID = d.Tree.ID
	rec, e = a.Store.SaveDraft(ctx, rec)
	if e == nil {
		d.Record = rec
	}
	return d, e
}
func (a *App) DraftPackage(ctx context.Context, input string) (catalog.Package, error) {
	name, e := github.CatalogName(strings.TrimSpace(input))
	if e != nil {
		return catalog.Package{}, e
	}
	owner, repo, _ := strings.Cut(name, slash)
	meta, e := a.GitHub.Repository(ctx, owner, repo)
	if e != nil {
		return catalog.Package{}, e
	}
	if _, _, e = a.GitHub.CatalogSource(ctx, owner, repo, meta.ID); e != nil {
		return catalog.Package{}, e
	}
	id := strconv.FormatInt(meta.ID, catalogBase)
	return catalog.Package{ID: catalog.Prefix + id, Repository: catalog.Repository{Owner: owner, Name: repo, ID: id}, Name: repo, Policy: catalog.Policy{Mode: catalog.Latest, Channel: catalog.Stable}}, nil
}
func (d AuthorDraft) Subset(ids map[string]bool) AuthorDraft {
	t := catalog.Tree{Source: d.Tree.Source, Packages: []catalog.Package{}}
	cats := map[string]bool{}
	for _, p := range d.Tree.Packages {
		if ids[p.ID] {
			t.Packages = append(t.Packages, p)
			cats[p.Category] = true
		}
	}
	t.Categories = slices.DeleteFunc(slices.Clone(t.Categories), func(c catalog.Category) bool { return !cats[c.ID] })
	return NewDraft(t)
}

type ExportKind string

const (
	Complete   ExportKind = "catalog.json"
	Directory  ExportKind = "catalog.source.json"
	Submission ExportKind = "packages"
)

type ExportPlan struct {
	Kind                         ExportKind
	Path, Relative, Digest       string
	Revision                     int32
	Count                        int
	Warning                      bool
	draft                        AuthorDraft
	data                         []byte
	previous                     string
	target, targetUUID, baseline string
}

func (p ExportPlan) Overwrite() bool { return p.previous != emptyString }
func (p ExportPlan) Content() string { return string(p.data) }
func (a *App) PlanExport(ctx context.Context, record store.Draft, kind ExportKind, path, target, pkg string, refresh bool) (ExportPlan, error) {
	d, e := a.OpenDraft(ctx, record.ID)
	if e != nil {
		return ExportPlan{}, e
	}
	if record.Version != d.Record.Version {
		return ExportPlan{}, store.ErrCatalogStale
	}
	r := d.Record
	p := ExportPlan{Kind: kind, Path: path, draft: d, Count: len(d.Tree.Packages)}
	if kind != Directory {
		p.previous, e = catalog.ExistingDigest(path)
		if e != nil {
			return p, e
		}
	}
	if len(r.Pending) > emptyCount {
		if kind != Complete {
			return p, store.ErrCatalogStale
		}
		p.data = r.Pending
	} else {
		t := d.Tree
		if kind == Submission {
			base, e := catalog.ReadTree(target)
			if e != nil {
				return p, e
			}
			n := slices.IndexFunc(t.Packages, func(item catalog.Package) bool { return item.ID == pkg })
			if n < emptyCount {
				return p, catalog.ErrInvalid
			}
			p.target = target
			p.targetUUID = base.ID
			p.baseline = base.Fingerprint()
			item := t.Packages[n]
			p.Relative = item.SubmissionPath()
			p.Count = singleItem
			p.data, e = item.Submission(base)
			if e != nil {
				return p, e
			}
			t = catalog.Tree{Source: base.Source, Packages: []catalog.Package{item}}
		}
		if kind == Complete && !refresh && len(r.Snapshot) > emptyCount {
			prior, e := catalog.Read(bytes.NewReader(r.Snapshot))
			if e != nil || r.Digest != catalog.Digest(r.Snapshot) {
				return p, ErrCatalogRevision
			}
			if (catalog.Tree{Source: prior.Source, Packages: prior.Packages}).Fingerprint() == t.PublishedFingerprint() {
				p.data = r.Snapshot
			}
		}
		if len(p.data) == emptyCount || kind == Submission {
			facts, e := t.CollectDraft(ctx, a.GitHub, a.catalogNow)
			if e != nil {
				return p, e
			}
			prior := r.Snapshot
			if kind != Complete {
				prior = nil
			}
			c, b, e := t.BuildDraft(facts, prior, a.catalogNow())
			if e != nil {
				return p, e
			}
			p.Warning = c.Report(b).Warning
			switch kind {
			case Complete:
				p.data = b
			case Directory:
				p.data, e = json.Marshal(t)
			case Submission:
			default:
				return p, catalog.ErrInvalid
			}
			if e != nil {
				return p, e
			}
		}
	}
	if kind == Complete {
		c, e := catalog.Read(bytes.NewReader(p.data))
		if e != nil {
			return p, e
		}
		if c.ID != r.UUID || c.Revision < r.Revision {
			return p, ErrCatalogRevision
		}
		p.Revision = c.Revision
		p.Warning = c.Report(p.data).Warning
	}
	p.Digest = catalog.Digest(p.data)
	return p, nil
}
func (a *App) PublishDraft(ctx context.Context, p ExportPlan) error {
	r := p.draft.Record
	a.catalog.export.Lock()
	defer a.catalog.export.Unlock()
	current, e := a.Store.Draft(ctx, r.ID)
	if e != nil {
		return e
	}
	if current.Version != r.Version || p.Digest != catalog.Digest(p.data) {
		return store.ErrCatalogStale
	}
	if p.Kind == Directory {
		return p.draft.Tree.ExportDirectory(ctx, p.Path)
	}
	if p.Kind == Submission {
		base, err := catalog.ReadTree(p.target)
		if err != nil {
			return err
		}
		if base.Fingerprint() != p.baseline {
			return store.ErrCatalogStale
		}
		return catalog.Publish(ctx, p.Path, p.data, p.previous)
	}
	if p.Kind != Complete {
		return catalog.ErrInvalid
	}
	if len(r.Pending) == emptyCount {
		if e = a.Store.StageDraft(ctx, r, p.data); e != nil {
			return e
		}
		r.Version++
	}
	existing, e := catalog.ExistingDigest(p.Path)
	if e != nil {
		return e
	}
	if existing != p.Digest {
		if e = catalog.Publish(ctx, p.Path, p.data, p.previous); e != nil {
			return e
		}
	}
	return a.Store.CompleteDraft(ctx, r, p.Digest, p.Revision)
}
func (a *App) CheckPublication(ctx context.Context, repo string, p ExportPlan) (CatalogPreview, error) {
	fetched, e := a.previewSource(ctx, repo, store.CatalogSource{Enabled: true})
	if e != nil {
		return fetched, e
	}
	if p.Kind == Complete {
		if fetched.Source.ID != p.draft.Tree.ID || fetched.Revision != p.Revision || fetched.Digest != p.Digest {
			return fetched, ErrCatalogRevision
		}
	} else {
		wanted := p.draft.Tree.Packages
		if p.Kind == Submission {
			if fetched.Source.ID != p.targetUUID {
				return fetched, ErrCatalogRevision
			}
			item, e := catalog.ParsePackage(p.data)
			if e != nil {
				return fetched, e
			}
			wanted = []catalog.Package{item}
		} else if (catalog.Tree{Source: fetched.Source, Packages: fetched.Packages}).Fingerprint() != p.draft.Tree.PublishedFingerprint() {
			return fetched, ErrCatalogRevision
		}
		got := map[string]string{}
		for _, item := range fetched.Packages {
			got[item.ID] = item.Hash()
		}
		for _, item := range wanted {
			if got[item.ID] != item.PublishedHash() {
				return fetched, catalog.ErrChanged
			}
		}
	}
	return fetched, nil
}
