package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/store"
)

// TestPublishedRepair uses two immutable snapshots from the isolated test source.
// It downloads only the inert Editor ZIP and never opens the archive.
func TestPublishedRepair(t *testing.T) {
	const (
		beforeEnv  = "GHD_REPAIR_BEFORE"
		afterEnv   = "GHD_REPAIR_AFTER"
		repository = "/repos/lifei6671/github-downloader-registry-d5-test"
		packageID  = "github:1501858042"
		archive    = "editor-2.1-windows-amd64.zip"
		repairLog  = "revision %d -> %d, verified %s, retained subscription %d and task %s"
	)
	if os.Getenv(liveSourceEnv) == emptyString || os.Getenv(beforeEnv) == emptyString || os.Getenv(afterEnv) == emptyString {
		t.Skip(beforeEnv)
	}
	ctx, cancel := context.WithTimeout(t.Context(), liveFileTimeout)
	defer cancel()
	root := t.TempDir()
	a, e := Open(ctx, root, true)
	mustCatalog(t, e)
	defer func() {
		if a != nil {
			a.Close()
		}
	}()
	deny := &liveCatalogGate{}
	a.catalog.reader = deny
	a.GitHub.HTTP = deny
	load := func(name string, id int64) CatalogView {
		path := os.Getenv(name)
		raw, err := os.ReadFile(path)
		mustCatalog(t, err)
		var c catalog.Catalog
		mustCatalog(t, json.Unmarshal(raw, &c))
		preview, err := a.PreviewFile(ctx, path, id)
		mustCatalog(t, err)
		mustCatalog(t, a.ConfirmCatalog(ctx, preview))
		view, err := a.CatalogView(ctx)
		mustCatalog(t, err)
		if len(view.Items) != singleItem || !reflect.DeepEqual(view.Items[firstIndex].Display, c.Display[firstIndex]) ||
			!reflect.DeepEqual(view.Items[firstIndex].Package, c.Packages[firstIndex]) || deny.requests != emptyCount {
			t.Fatal(view, deny.requests)
		}
		return view
	}
	before := load(beforeEnv, unsetID)
	p := before.Items[firstIndex].Package
	if p.ID != packageID || len(p.Profiles) != singleItem || before.Items[firstIndex].Display.Release == nil || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(p.ID)
	}
	choice := CatalogChoice{SourceID: before.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Profile: p.Profiles[firstIndex].ID}
	a.GitHub.HTTP = &liveCatalogGate{next: a.Network, permit: repository}
	// Complete a historical transfer first so the revision must preserve both
	// an existing history row and a distinct pending download.
	history := choice
	history.History, e = strconv.ParseInt(before.Items[firstIndex].Display.Release.ID, catalogBase, catalogBits)
	mustCatalog(t, e)
	previous, e := a.PreviewCatalogDownload(ctx, history)
	mustCatalog(t, e)
	if len(previous.Files) != singleItem || previous.Result.Status != catalog.Matched {
		t.Fatal(previous.Result)
	}
	batch, e := a.EnqueueCatalog(ctx, previous, []int64{previous.Files[firstIndex].Asset.ID}, t.TempDir())
	mustCatalog(t, e)
	if len(batch.Added) != singleItem {
		t.Fatal(batch)
	}
	done := batch.Added[firstIndex]
	mustCatalog(t, a.Downloads.Run(ctx, done.ID, nil))
	mustCatalog(t, a.FinishDownload(ctx, done.ID))
	mustCatalog(t, a.ClearCompleted(ctx))
	plan, e := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, e)
	if plan.Result.Status != catalog.Ambiguous {
		t.Fatal(plan.Result)
	}
	var ids []int64
	for _, file := range plan.Files {
		if file.Asset.Name == archive && file.Asset.SHA256() != emptyString {
			ids = append(ids, file.Asset.ID)
		}
	}
	result, e := a.EnqueueCatalog(ctx, plan, ids, t.TempDir())
	mustCatalog(t, e)
	if len(result.Added) != singleItem {
		t.Fatal(result)
	}
	task := result.Added[firstIndex]

	entries, e := a.Store.Library(ctx)
	mustCatalog(t, e)
	if len(entries) != singleItem || len(entries[firstIndex].History) != singleItem || !entries[firstIndex].History[firstIndex].Verified {
		t.Fatal(entries)
	}
	entry := entries[firstIndex]
	cfg, e := a.Subscription(ctx, entry.ID, entry.RepositoryID)
	mustCatalog(t, e)
	_, e = a.SaveSubscription(ctx, cfg, p.Profiles[firstIndex].Rules, nil)
	mustCatalog(t, e)
	saved, e := a.Store.Subscription(ctx, entry.ID, entry.RepositoryID)
	mustCatalog(t, e)
	if saved.Enabled || saved.Revision == initialRevision {
		t.Fatal(saved)
	}
	a.GitHub.HTTP = deny
	after := load(afterEnv, before.Binding.ID)
	item := after.Items[firstIndex]
	if after.Binding.Revision <= before.Binding.Revision || item.Package.Hash() == p.Hash() || item.Display.Profiles[firstIndex].Status != catalog.Matched ||
		!item.Matches(item.Package.Name, item.Package.Category, catalog.Windows) {
		t.Fatal(item)
	}
	if _, e = a.EnqueueCatalog(ctx, plan, ids, t.TempDir()); !errors.Is(e, store.ErrCatalogStale) || deny.requests != emptyCount {
		t.Fatal(e, deny.requests)
	}
	queued := a.Downloads.Tasks()
	if len(queued) != singleItem || queued[firstIndex].ID != task.ID || queued[firstIndex].CatalogOrigin != task.CatalogOrigin {
		t.Fatal(queued)
	}
	retained, e := a.Store.Library(ctx)
	mustCatalog(t, e)
	if len(retained) != singleItem || !reflect.DeepEqual(retained[firstIndex].History, entry.History) {
		t.Fatal(retained)
	}
	mustCatalog(t, a.Downloads.Run(ctx, task.ID, nil))
	mustCatalog(t, a.FinishDownload(ctx, task.ID))
	mustCatalog(t, a.Close())
	a = nil
	b, e := Open(ctx, root, true)
	mustCatalog(t, e)
	defer b.Close()
	b.catalog.reader = deny
	b.GitHub.HTTP = deny
	offline, e := b.CatalogView(ctx)
	mustCatalog(t, e)
	got, e := b.Store.Subscription(ctx, entry.ID, entry.RepositoryID)
	mustCatalog(t, e)
	entries, e = b.Store.Library(ctx)
	mustCatalog(t, e)
	if !reflect.DeepEqual(saved, got) || got.Enabled || !reflect.DeepEqual(offline.Items, after.Items) || deny.requests != emptyCount || len(entries) != singleItem || len(entries[firstIndex].History) != singleItem+singleItem {
		t.Fatal(got, entries, deny.requests)
	}
	h := entries[firstIndex].History[firstIndex]
	if h.AssetID != ids[firstIndex] {
		h = entries[firstIndex].History[singleItem]
	}
	if !h.Verified || h.AssetID != ids[firstIndex] || h.CatalogOrigin != task.CatalogOrigin {
		t.Fatal(h)
	}
	t.Logf(repairLog, before.Binding.Revision, after.Binding.Revision, h.FinalSHA256, got.Revision, task.ID)
}
