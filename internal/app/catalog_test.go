package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	sampleSourcePath = "../catalog/testdata/catalog.json"
	sampleParent     = `{"id":30,"owner":{"id":31},"full_name":"lifei6671/github-downloader-registry","private":false}`
	sampleRef        = `{"ref":"refs/heads/catalog","object":{"type":"commit","sha":"`
	sampleEnd        = `"}}`
	sourceHashChar   = "a"
	nextHashChar     = "b"
	shaLength        = 64
	sampleRefTail    = "/git/ref/heads/catalog"
	sampleFileTail   = "/contents/catalog.json"
	sourceSearch     = "EXAMPLE"
	changedText      = "new name"
	movedUUID        = "96893f84-8b64-4537-aec9-70cef06f4ec2"
	sampleETag       = "etag"
	etagHeader       = "ETag"
	sampleOwnerKey   = `"id":31`
	movedOwner       = `"id":32`
	sourceRequests   = 4
)

type catalogHTTP struct {
	data, icons      []byte
	parent, sha      string
	calls            atomic.Int64
	entered, release chan struct{}
}

func (c *catalogHTTP) Do(r *http.Request) (*http.Response, error) {
	c.calls.Add(singleItem)
	status := http.StatusOK
	body := c.parent
	if c.entered != nil {
		select {
		case c.entered <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-c.release:
		}
	}
	switch {
	case strings.HasSuffix(r.URL.Path, sampleRefTail):
		body = sampleRef + strings.Repeat(c.sha, shaLength) + sampleEnd
	case strings.HasSuffix(r.URL.Path, sampleIconIndex):
		status = http.StatusNotFound
	case strings.HasSuffix(r.URL.Path, sampleIconsTail):
		if r.URL.RawQuery != marketRefQuery+strings.Repeat(c.sha, shaLength) || r.Header.Get(marketAccept) != github.CatalogMedia {
			return nil, github.ErrCatalog
		}
		if c.icons == nil {
			status = http.StatusNotFound
		}
		body = string(c.icons)
	case strings.HasSuffix(r.URL.Path, sampleFileTail):
		body = string(c.data)
	case !strings.HasSuffix(r.URL.Path, github.ProjectCatalog):
		return nil, github.ErrCatalog
	}
	h := make(http.Header)
	h.Set(etagHeader, sampleETag)
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func setupCatalog(t *testing.T) (*App, *catalogHTTP, string) {
	t.Helper()
	dir := t.TempDir()
	a, e := Open(t.Context(), dir, true)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(sampleSourcePath)
	if e != nil {
		t.Fatal(e)
	}
	http := &catalogHTTP{data: raw, parent: sampleParent, sha: sourceHashChar}
	a.catalog.reader = http
	p, e := a.PreviewCatalog(t.Context(), github.ProjectCatalog)
	if e != nil || http.calls.Load() != sourceRequests {
		t.Fatal(e, http.calls.Load())
	}
	if _, e = a.Store.CatalogSource(t.Context()); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal(e)
	}
	if e = a.ConfirmCatalog(t.Context(), p); e != nil {
		t.Fatal(e)
	}
	if e = a.ConfirmCatalog(t.Context(), p); !errors.Is(e, ErrExistingCatalog) {
		t.Fatal(e)
	}
	return a, http, dir
}
func TestCatalogOffline(t *testing.T) {
	a, reader, dir := setupCatalog(t)
	ctx := t.Context()
	if e := a.Hosts.ClearCache(ctx); e != nil {
		t.Fatal(e)
	}
	if e := a.Close(); e != nil {
		t.Fatal(e)
	}
	a, e := Open(ctx, dir, true)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	a.catalog.reader = reader
	if e = a.RebuildCatalog(ctx); e != nil {
		t.Fatal(e)
	}
	view, e := a.CatalogView(ctx)
	if e != nil || len(view.Items) != singleItem || !view.Items[firstIndex].Matches(sourceSearch, view.Source.Categories[firstIndex].ID, catalog.Windows) || view.Items[firstIndex].Verified {
		t.Fatal(e, view)
	}
	row, e := a.Store.CatalogItem(ctx, view.Binding.ID, view.Items[firstIndex].Package.ID)
	if e != nil || row.DisplayHash != view.Items[firstIndex].Display.Hash() || reader.calls.Load() != sourceRequests || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(e, row)
	}
}
func TestCatalogRevisions(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	v, e := a.CatalogView(ctx)
	if e != nil {
		t.Fatal(e)
	}
	now := v.Binding.Due.Add(time.Second)
	a.catalog.now = func() time.Time { return now }
	var c catalog.Catalog
	if e = json.Unmarshal(r.data, &c); e != nil {
		t.Fatal(e)
	}
	r.sha = nextHashChar
	c.Name = changedText
	r.data, e = json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.RefreshCatalog(ctx, true); !errors.Is(e, ErrCatalogRevision) {
		t.Fatal(e)
	}
	before, e := a.Store.CatalogSource(ctx)
	if e != nil || before.Hash != v.Binding.Hash || !before.Success.Equal(v.Binding.Success) {
		t.Fatal(e, before)
	}
	c.Revision++
	c.Packages = []catalog.Package{}
	c.Display = []catalog.Display{}
	r.data, e = json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.RefreshCatalog(ctx, true); e != nil {
		t.Fatal(e)
	}
	v, e = a.CatalogView(ctx)
	if e != nil || len(v.Items) != emptyCount || v.Source.Name != changedText {
		t.Fatal(e, v)
	}
	r.sha = sourceHashChar
	c.Revision--
	r.data, _ = json.Marshal(c)
	if e = a.RefreshCatalog(ctx, true); !errors.Is(e, ErrCatalogRevision) {
		t.Fatal(e)
	}
	c.ID = movedUUID
	r.data, _ = json.Marshal(c)
	if e = a.RefreshCatalog(ctx, true); !errors.Is(e, github.ErrCatalogIdentity) {
		t.Fatal(e)
	}
	if e = a.RefreshCatalog(ctx, true); !errors.Is(e, ErrCatalogPaused) {
		t.Fatal(e)
	}
}
func TestCatalogSchedule(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	c, e := a.Store.CatalogSource(ctx)
	if e != nil {
		t.Fatal(e)
	}
	a.catalog.now = func() time.Time { return c.Due.Add(-time.Second) }
	a.prefs.value.Library.Auto = true
	if e = a.RefreshCatalog(ctx, false); e != nil || r.calls.Load() != sourceRequests {
		t.Fatal(e)
	}
	a.catalog.now = func() time.Time { return c.Due.Add(time.Second) }
	a.prefs.value.Library.Auto = false
	if e = a.RefreshCatalog(ctx, false); e != nil || r.calls.Load() != sourceRequests {
		t.Fatal(e)
	}
	a.prefs.value.Library.Auto = true
	r.entered = make(chan struct{}, singleItem)
	r.release = make(chan struct{})
	done := make(chan error, singleItem)
	go func() { done <- a.RefreshCatalog(ctx, false) }()
	<-r.entered
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if e = a.RefreshCatalog(cancelCtx, true); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if e = a.ChangeCatalog(ctx, c, false); e != nil {
		t.Fatal(e)
	}
	close(r.release)
	if e = <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if e = a.RefreshCatalog(ctx, true); e != nil {
		t.Fatal(e)
	}
	c, e = a.Store.CatalogSource(ctx)
	if e != nil || c.Enabled {
		t.Fatal(c, e)
	}
	if e = a.ChangeCatalog(ctx, c, true); e != nil {
		t.Fatal(e)
	}
	if e = a.Store.CheckCatalog(ctx, c); !errors.Is(e, store.ErrCatalogStale) {
		t.Fatal(e)
	}
}
func TestCatalogOwnerChange(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	r.parent = strings.Replace(r.parent, sampleOwnerKey, movedOwner, singleItem)
	if e := a.RefreshCatalog(t.Context(), true); !errors.Is(e, github.ErrCatalogIdentity) {
		t.Fatal(e)
	}
}
