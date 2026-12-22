package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	authorFacts      = "facts.json"
	authorTree       = "maintenance"
	authorSubmission = "example-app.json"
	authorChanged    = "second"
	authorIconURL    = "https://raw.githubusercontent.com/example-owner/example-app/main/logo.png"
	authorExportEnv  = "GHD_D3_OUTPUT"
)

func authorFixture(t *testing.T) (*App, AuthorDraft, string) {
	a, r, root := setupCatalog(t)
	t.Cleanup(func() { a.Close() })
	c, e := catalog.Read(bytes.NewReader(r.data))
	mustCatalog(t, e)
	d := NewDraft(catalog.Tree{Source: c.Source, Packages: c.Packages})
	d, e = a.SaveDraft(t.Context(), d)
	mustCatalog(t, e)
	a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, catalogAssets}
	return a, d, root
}
func TestAuthorRoundTrip(t *testing.T) {
	a, d, root := authorFixture(t)
	if path := os.Getenv(authorExportEnv); path != emptyString {
		root = path
	}
	ctx := t.Context()
	list, e := a.Store.Drafts(ctx)
	mustCatalog(t, e)
	if len(list) != singleItem || list[firstIndex].Name != d.Tree.Name {
		t.Fatal(list)
	}
	file := filepath.Join(root, string(Complete))
	tree := filepath.Join(root, authorTree)
	plan, e := a.PlanExport(ctx, d.Record, Complete, file, emptyString, emptyString, false)
	mustCatalog(t, e)
	mustCatalog(t, a.PublishDraft(ctx, plan))
	if _, e = a.SaveDraft(ctx, d); e == nil {
		t.Fatal(store.ErrCatalogStale)
	}
	d, e = a.DraftFromFile(ctx, file, d.Record.ID)
	mustCatalog(t, e)
	clone, e := a.DraftFromFile(ctx, file, unsetID)
	mustCatalog(t, e)
	if d.Tree.ID == clone.Tree.ID || clone.Record.Revision != unsetID {
		t.Fatal(clone.Record)
	}
	other, e := Open(ctx, t.TempDir(), true)
	mustCatalog(t, e)
	defer other.Close()
	preview, e := other.PreviewFile(ctx, file, unsetID)
	mustCatalog(t, e)
	mustCatalog(t, other.ConfirmCatalog(ctx, preview))
	v, e := other.CatalogView(ctx)
	mustCatalog(t, e)
	if !v.Binding.Local || v.Binding.Hash != plan.Digest || v.Items[firstIndex].Display.Status != catalog.Ready || v.Items[firstIndex].Package.Hash() != d.Tree.Packages[firstIndex].Hash() {
		t.Fatal(v)
	}
	p, e := a.PlanExport(ctx, d.Record, Directory, tree, emptyString, emptyString, false)
	mustCatalog(t, e)
	mustCatalog(t, a.PublishDraft(ctx, p))
	if !errors.Is(a.PublishDraft(ctx, p), os.ErrExist) {
		t.Fatal(tree)
	}
	pkg := d.Tree.Packages[firstIndex]
	post, e := a.PlanExport(ctx, d.Record, Submission, filepath.Join(root, authorSubmission), tree, pkg.ID, false)
	mustCatalog(t, e)
	mustCatalog(t, a.PublishDraft(ctx, post))
	expected, e := os.ReadFile(filepath.Join(tree, post.Relative))
	mustCatalog(t, e)
	if !bytes.Equal(expected, post.data) {
		t.Fatal(post.Relative)
	}
	if _, e = other.PreviewFile(ctx, post.Path, unsetID); e == nil {
		t.Fatal(catalog.ErrInvalid)
	}
	basePath := filepath.Join(tree, post.Relative)
	mustCatalog(t, os.WriteFile(basePath, bytes.ReplaceAll(expected, []byte(pkg.Name), []byte(authorChanged)), catalogLocalMode))
	if e = a.PublishDraft(ctx, post); !errors.Is(e, store.ErrCatalogStale) {
		t.Fatal(e)
	}
	mustCatalog(t, os.WriteFile(basePath, expected, catalogLocalMode))
	a.GitHub.HTTP = &interactiveHTTP{parent: badLocal}
	again, e := a.PlanExport(ctx, d.Record, Complete, file, emptyString, emptyString, false)
	mustCatalog(t, e)
	if again.Digest != plan.Digest || again.Revision != plan.Revision {
		t.Fatal(again.Digest)
	}
	if _, e = a.PlanExport(ctx, d.Record, Complete, file, emptyString, emptyString, true); e == nil {
		t.Fatal(github.ErrSubscriptionIdentity)
	}
	if os.Getenv(authorExportEnv) != emptyString {
		a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, catalogAssets}
		facts, e := d.Tree.CollectDraft(ctx, a.GitHub, a.catalogNow)
		mustCatalog(t, e)
		facts.Observations[firstIndex].Observed = v.Items[firstIndex].Display.Observed
		data, e := json.Marshal(facts)
		mustCatalog(t, e)
		mustCatalog(t, os.WriteFile(filepath.Join(root, authorFacts), data, catalogLocalMode))
	}
}
func TestAuthorRecovery(t *testing.T) {
	a, d, root := authorFixture(t)
	ctx := t.Context()
	path := filepath.Join(root, string(Complete))
	first := d.Tree.Name
	for i, name := range []string{first, authorChanged, first} {
		d.Tree.Name = name
		var e error
		d, e = a.SaveDraft(ctx, d)
		mustCatalog(t, e)
		plan, e := a.PlanExport(ctx, d.Record, Complete, path, emptyString, emptyString, false)
		mustCatalog(t, e)
		if int(plan.Revision) != i+singleItem {
			t.Fatal(plan.Revision)
		}
		if i == firstIndex {
			mustCatalog(t, os.WriteFile(path, []byte(badLocal), catalogLocalMode))
			if !errors.Is(a.PublishDraft(ctx, plan), catalog.ErrChanged) {
				t.Fatal(catalog.ErrChanged)
			}
			d, e = a.OpenDraft(ctx, d.Record.ID)
			mustCatalog(t, e)
			if len(d.Record.Pending) == emptyCount || d.Record.Revision != unsetID {
				t.Fatal(d.Record)
			}
			recovered, e := a.PlanExport(ctx, d.Record, Complete, path, emptyString, emptyString, false)
			mustCatalog(t, e)
			if recovered.Digest != plan.Digest || !recovered.Overwrite() {
				t.Fatal(recovered.Digest)
			}
			plan = recovered
		}
		mustCatalog(t, a.PublishDraft(ctx, plan))
		d, e = a.OpenDraft(ctx, d.Record.ID)
		mustCatalog(t, e)
		if len(d.Record.Pending) != emptyCount || d.Record.Digest != plan.Digest {
			t.Fatal(d.Record)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(catalog.Publish(canceled, path, nil, emptyString), context.Canceled) {
		t.Fatal(path)
	}
	mustCatalog(t, a.Store.DeleteDraft(ctx, d.Record))
}

const (
	editorRelease = "234567"
	editorTag     = "v1.2.3"
	changedTag    = "v2.1.0"
	oldTag        = "v2.0.0"
)

func TestAuthorIndependence(t *testing.T) {
	a, d, root := authorFixture(t)
	ctx := t.Context()
	old := d.Tree.Packages[firstIndex]
	clone := d.Subset(map[string]bool{old.ID: true})
	clone.Tree.Packages[firstIndex].Profiles[firstIndex].Rules[firstIndex].Include[firstIndex] = authorChanged
	if old.Hash() == clone.Tree.Packages[firstIndex].Hash() || clone.Tree.ID == d.Tree.ID {
		t.Fatal(old.ID)
	}
	samples, e := old.Samples(ctx, a.GitHub)
	mustCatalog(t, e)
	if len(samples.Releases) != singleItem || !samples.Partial {
		t.Fatal(samples)
	}
	asset := samples.Releases[firstIndex].Assets[firstIndex]
	suggested, e := samples.Suggest(firstIndex, map[int64]bool{asset.ID: true})
	mustCatalog(t, e)
	if len(suggested.Rules) == emptyCount {
		t.Fatal(suggested)
	}
	if _, e = samples.Suggest(firstIndex, nil); e == nil {
		t.Fatal(suggested)
	}
	d.Tree.Packages[firstIndex].Policy = catalog.Policy{Mode: catalog.Pinned, ID: editorRelease, Tag: editorTag, Locked: []catalog.Asset{{ID: catalogReplacement, Name: asset.Name, Size: asset.Size}}}
	facts := catalog.Facts{ID: d.Tree.ID, Observations: []catalog.Observation{{ID: old.ID, Repository: old.Repository, Policy: d.Tree.Packages[firstIndex].Policy, Status: catalog.Ready, Complete: true, Observed: a.catalogNow().Format(time.RFC3339), Release: &catalog.Release{ID: editorRelease, Tag: editorTag, Published: a.catalogNow().Format(time.RFC3339)}, Assets: []catalog.Asset{{ID: catalogAssetKey, Name: asset.Name, Size: asset.Size}}}}}
	if _, _, e = d.Tree.BuildDraft(facts, nil, a.catalogNow()); !errors.Is(e, catalog.ErrChanged) {
		t.Fatal(e)
	}
	d.Tree.Packages[firstIndex].Policy = old.Policy
	p, e := a.DraftPackage(ctx, strings.TrimPrefix(catalogTestRepo, slash))
	mustCatalog(t, e)
	if p.ID != old.ID {
		t.Fatal(p)
	}
	changed := d.Tree
	changed.Name = authorChanged
	plan, e := a.PlanExport(ctx, d.Record, Directory, filepath.Join(root, authorTree), emptyString, emptyString, false)
	mustCatalog(t, e)
	r := a.catalog.reader.(*catalogHTTP)
	original, e := a.PlanExport(ctx, d.Record, Complete, filepath.Join(root, string(Complete)), emptyString, emptyString, false)
	mustCatalog(t, e)
	r.data = original.data
	for _, p := range []ExportPlan{plan, original} {
		if _, e = a.CheckPublication(ctx, github.ProjectCatalog, p); e != nil {
			t.Fatal(e)
		}
	}
	mustCatalog(t, a.PublishDraft(ctx, plan))
	post, e := a.PlanExport(ctx, d.Record, Submission, filepath.Join(root, authorSubmission), plan.Path, old.ID, false)
	mustCatalog(t, e)
	if _, e = a.CheckPublication(ctx, github.ProjectCatalog, post); e != nil {
		t.Fatal(e)
	}
	r.data = bytes.ReplaceAll(original.data, []byte(d.Tree.ID), []byte(movedUUID))
	if _, e = a.CheckPublication(ctx, github.ProjectCatalog, post); e == nil {
		t.Fatal(movedUUID)
	}
	r.data = bytes.ReplaceAll(original.data, []byte(d.Tree.Name), []byte(changed.Name))
	if _, e = a.CheckPublication(ctx, github.ProjectCatalog, plan); e == nil {
		t.Fatal(changed.Name)
	}
}

func TestSubmissionIconRoundTrip(t *testing.T) {
	a, d, root := authorFixture(t)
	ctx := t.Context()
	current := d.Tree.Packages[firstIndex]
	target := filepath.Join(root, authorTree)
	tree := d.Tree
	tree.Packages = []catalog.Package{current}
	tree.Packages[firstIndex].IconURL = authorIconURL
	mustCatalog(t, tree.ExportDirectory(ctx, target))
	published, err := a.PlanExport(ctx, d.Record, Complete, filepath.Join(root, string(Complete)), emptyString, emptyString, false)
	mustCatalog(t, err)
	a.catalog.reader.(*catalogHTTP).data = published.data
	plan, err := a.PlanExport(ctx, d.Record, Submission, filepath.Join(root, authorSubmission), target, current.ID, false)
	mustCatalog(t, err)
	exported, err := catalog.ParsePackage(plan.data)
	mustCatalog(t, err)
	if exported.IconURL != authorIconURL || exported.PublishedHash() != current.Hash() {
		t.Fatal(exported)
	}
	_, err = a.CheckPublication(ctx, github.ProjectCatalog, plan)
	mustCatalog(t, err)
	d.Tree = tree
	d, err = a.SaveDraft(ctx, d)
	mustCatalog(t, err)
	dir, err := a.PlanExport(ctx, d.Record, Directory, target, emptyString, emptyString, false)
	mustCatalog(t, err)
	_, err = a.CheckPublication(ctx, github.ProjectCatalog, dir)
	mustCatalog(t, err)
	exported.Name = authorChanged
	plan.data, err = json.Marshal(exported)
	mustCatalog(t, err)
	if _, err = a.CheckPublication(ctx, github.ProjectCatalog, plan); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
}
func TestAuthorUpstreamRevision(t *testing.T) {
	a, d, root := authorFixture(t)
	ctx := t.Context()
	m := a.GitHub.HTTP.(*interactiveHTTP)
	for index, tag := range []string{oldTag, changedTag, changedTag} {
		m.release = strings.ReplaceAll(catalogRelease, editorTag, tag)
		m.files = strings.ReplaceAll(catalogAssets, editorTag, tag)
		plan, e := a.PlanExport(ctx, d.Record, Complete, filepath.Join(root, string(Complete)), emptyString, emptyString, true)
		mustCatalog(t, e)
		if int(plan.Revision) != min(index+singleItem, joined) {
			t.Fatal(plan.Revision)
		}
		mustCatalog(t, a.PublishDraft(ctx, plan))
		d, e = a.OpenDraft(ctx, d.Record.ID)
		mustCatalog(t, e)
	}
}

func TestAuthorSelectionAndVisibility(t *testing.T) {
	a, d, root := authorFixture(t)
	ctx := t.Context()
	raw := a.catalog.reader.(*catalogHTTP).data
	c := manyPackages(t, raw, joined)
	d.Tree.Packages = c.Packages
	d, e := a.SaveDraft(ctx, d)
	mustCatalog(t, e)
	path := filepath.Join(root, string(Complete))
	_, e = a.PlanExport(ctx, d.Record, Complete, path, emptyString, emptyString, false)
	var issues *catalog.DraftProblems
	if !errors.As(e, &issues) || len(issues.IDs) != joined {
		t.Fatal(e)
	}
	if _, e = os.Stat(path); !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
	clone := d.Subset(map[string]bool{c.Packages[firstIndex].ID: true})
	if len(clone.Tree.Packages) != singleItem || clone.Tree.ID == d.Tree.ID || clone.Record.ID != unsetID {
		t.Fatal(clone.Record)
	}
	old, e := a.OpenDraft(ctx, d.Record.ID)
	mustCatalog(t, e)
	if len(old.Tree.Packages) != joined {
		t.Fatal(old.Record)
	}
}
