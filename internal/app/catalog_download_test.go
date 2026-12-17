package app

import (
	"errors"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	catalogParent      = `{"id":123456,"private":false,"full_name":"example-owner/example-app"}`
	catalogRelease     = `{"id":234567,"tag_name":"v1.2.3","published_at":"2026-12-14T10:00:00Z"}`
	catalogAssets      = `[{"id":345678,"name":"windows-x64.zip","size":1,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.3/windows-x64.zip"}]`
	catalogAssetKey    = "345678"
	catalogReplacement = "345679"
	catalogParentKey   = "123456"
	catalogPrivate     = "true"
	catalogPublic      = "false"
	catalogLatestPath  = "/releases/latest"
	catalogAssetTail   = "/assets"
	catalogTestRepo    = "/example-owner/example-app"
	catalogFileTail    = "/windows-x64.zip"
)

type interactiveHTTP struct{ parent, release, files string }

func (i *interactiveHTTP) Do(req *http.Request) (*http.Response, error) {
	var data string
	switch {
	case strings.HasSuffix(req.URL.Path, catalogFileTail):
		return &http.Response{StatusCode: http.StatusOK, ContentLength: singleItem, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(sourceHashChar)), Request: req}, nil
	case strings.HasSuffix(req.URL.Path, catalogTestRepo):
		data = i.parent
	case strings.HasSuffix(req.URL.Path, catalogLatestPath):
		data = i.release
	case strings.HasSuffix(req.URL.Path, catalogAssetTail):
		data = i.files
	default:
		return nil, github.ErrSubscriptionPage
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(data))}, nil
}
func TestCatalogInteractive(t *testing.T) {
	a, _, root := setupCatalog(t)
	defer func() {
		if a != nil {
			a.Close()
		}
	}()
	ctx := t.Context()
	v, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := v.Items[firstIndex].Package
	c := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Profile: p.Profiles[firstIndex].ID}
	m := &interactiveHTTP{catalogParent, catalogRelease, catalogAssets}
	a.GitHub.HTTP = m
	a.Downloads.Shutdown()
	a.Downloads, err = downloader.New(ctx, a.Store, m)
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{strings.ReplaceAll(catalogParent, catalogPublic, catalogPrivate), strings.ReplaceAll(catalogParent, catalogParentKey, catalogReplacement)} {
		m.parent = wrong
		if err = a.AddCatalogApp(ctx, c, unsetID); !errors.Is(err, github.ErrSubscriptionIdentity) {
			t.Fatal(err)
		}
	}
	m.parent = catalogParent
	err = a.AddCatalogApp(ctx, c, unsetID)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.AddCatalogApp(ctx, c, unsetID); !errors.Is(err, library.ErrAlreadyAdded) {
		t.Fatal(err)
	}
	entries, err := a.Store.Library(ctx)
	if err != nil || len(entries) != singleItem {
		t.Fatal(err, entries)
	}
	if err = a.Store.RemoveEntry(ctx, entries[firstIndex].ID); err != nil {
		t.Fatal(err)
	}
	if err = a.AddCatalogApp(ctx, c, unsetID); err != nil {
		t.Fatal(err)
	}
	plan, err := a.PreviewCatalogDownload(ctx, c)
	if err != nil || len(plan.Files) != singleItem || plan.Result.Status != catalog.Matched || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(err, plan)
	}
	dir := t.TempDir()
	ids := []int64{plan.Files[firstIndex].Asset.ID}
	if _, err = a.EnqueueCatalog(ctx, plan, nil, dir); !errors.Is(err, ErrSelectAsset) {
		t.Fatal(err)
	}
	m.files = strings.ReplaceAll(catalogAssets, catalogAssetKey, catalogReplacement)
	if _, err = a.EnqueueCatalog(ctx, plan, ids, dir); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
	m.files = catalogAssets
	result, err := a.EnqueueCatalog(ctx, plan, ids, dir)
	if err != nil || len(result.Added) != singleItem {
		t.Fatal(err, result)
	}
	result, err = a.EnqueueCatalog(ctx, plan, ids, dir)
	if err != nil || len(result.Added) != emptyCount || result.Skipped != singleItem {
		t.Fatal(err, result)
	}
	if err = a.ChangeCatalog(ctx, v.Binding, true); err != nil {
		t.Fatal(err)
	}
	if _, err = a.EnqueueCatalog(ctx, plan, ids, dir); err == nil {
		t.Fatal(plan)
	}
	apps, err := a.Store.Library(ctx)
	if err != nil || len(apps) != singleItem || len(apps[firstIndex].History) != emptyCount || len(a.Downloads.Tasks()) != singleItem {
		t.Fatal(err, apps)
	}
	task := a.Downloads.Tasks()[firstIndex]
	if err = a.Downloads.RunQueued(ctx, task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err = a.FinishDownload(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if err = a.ClearCompleted(ctx); err != nil {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	a = nil
	b, err := Open(ctx, root, true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	apps, err = b.Store.Library(ctx)
	if err != nil || len(b.Downloads.Tasks()) != emptyCount || len(apps) != singleItem || len(apps[firstIndex].History) != singleItem || apps[firstIndex].History[firstIndex].CatalogOrigin != task.CatalogOrigin || task.CatalogOrigin == emptyString {
		t.Fatal(err, apps)
	}
}
