package app

import (
	"bytes"
	"context"
	"errors"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
	"os"
	"path/filepath"
	"testing"
)

const (
	authorTree       = "maintenance"
	authorSubmission = "example-app.json"
	authorChanged    = "second"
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
	a.GitHub.HTTP = &interactiveHTTP{parent: badLocal}
	again, e := a.PlanExport(ctx, d.Record, Complete, file, emptyString, emptyString, false)
	mustCatalog(t, e)
	if again.Digest != plan.Digest || again.Revision != plan.Revision {
		t.Fatal(again.Digest)
	}
	if _, e = a.PlanExport(ctx, d.Record, Complete, file, emptyString, emptyString, true); e == nil {
		t.Fatal(github.ErrSubscriptionIdentity)
	}
	if root != filepath.Dir(file) {
		t.Fatal(root)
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
