package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	catalogLocalFile = "copy.json"
	catalogLocalMode = 0600
	catalogOtherRepo = `"id":33`
	catalogFirstRepo = `"id":30`
	badLocal         = "{}"
)

func mustCatalog(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func TestCatalogLocal(t *testing.T) {
	a, r, root := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	remote, e := a.Store.CatalogSource(ctx)
	mustCatalog(t, e)
	path := filepath.Join(root, catalogLocalFile)
	mustCatalog(t, os.WriteFile(path, r.data, catalogLocalMode))
	p, e := a.PreviewFile(ctx, path, unsetID)
	mustCatalog(t, e)
	mustCatalog(t, os.WriteFile(path, []byte(badLocal), catalogLocalMode))
	mustCatalog(t, a.ConfirmCatalog(ctx, p))
	if _, e = a.PreviewFile(ctx, path, unsetID); e == nil {
		t.Fatal(catalog.ErrInvalid)
	}
	list, e := a.Store.CatalogSources(ctx)
	mustCatalog(t, e)
	local := list[len(list)-singleItem]
	if !local.Local || local.RepoID != unsetID || local.Commit != emptyString || !local.Success.IsZero() || local.Hash != remote.Hash {
		t.Fatal(local)
	}
	mustCatalog(t, a.RebuildCatalog(ctx, local.ID))
	alternatives, e := a.CompareCatalog(ctx, p.Packages[firstIndex].ID)
	mustCatalog(t, e)
	if len(alternatives) != joined || alternatives[firstIndex].Source.Local {
		t.Fatal(alternatives)
	}

	v, e := a.CatalogView(ctx, local.ID)
	mustCatalog(t, e)
	if v.Items[firstIndex].Verified || r.calls.Load() != sourceRequests {
		t.Fatal(v)
	}
	if e = a.RefreshCatalog(ctx, true, local.ID); !errors.Is(e, ErrCatalogPaused) {
		t.Fatal(e)
	}
	mustCatalog(t, os.WriteFile(path, append(r.data, byteSpace), catalogLocalMode))
	if _, e = a.PreviewFile(ctx, path, local.ID); !errors.Is(e, ErrCatalogRevision) {
		t.Fatal(e)
	}
	r.parent = strings.ReplaceAll(sampleParent, catalogFirstRepo, catalogOtherRepo)
	p, e = a.PreviewBinding(ctx, local.ID, github.ProjectCatalog)
	mustCatalog(t, e)
	mustCatalog(t, a.ConfirmCatalog(ctx, p))
	list, e = a.Store.CatalogSources(ctx)
	mustCatalog(t, e)
	if len(list) != joined || list[firstIndex].Generation != remote.Generation || list[len(list)-singleItem].Local {
		t.Fatal(list)
	}
}

const byteSpace = ' '

func TestCatalogMulti(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	remote, e := a.Store.CatalogSource(ctx)
	mustCatalog(t, e)
	r.parent = strings.ReplaceAll(sampleParent, catalogFirstRepo, catalogOtherRepo)
	p, e := a.PreviewCatalog(ctx, github.ProjectCatalog)
	mustCatalog(t, e)
	q, e := a.PreviewCatalog(ctx, github.ProjectCatalog)
	mustCatalog(t, e)
	if !errors.Is(a.ConfirmCatalog(ctx, p), store.ErrCatalogStale) {
		t.Fatal(p)
	}
	mustCatalog(t, a.ConfirmCatalog(ctx, q))
	for n := joined; n < store.MaxCatalogSources; n++ {
		c := remote
		c.ID = unsetID
		c.RepoID += int64(n * store.MaxCatalogSources)
		mustCatalog(t, a.Store.ReplaceCatalog(ctx, c, q.items))
	}
	remote.RepoID++
	remote.ID = unsetID
	if !errors.Is(a.Store.ReplaceCatalog(ctx, remote, nil), store.ErrCatalogLimit) {
		t.Fatal(remote)
	}
	list, e := a.Store.CatalogSources(ctx)
	mustCatalog(t, e)
	now := list[joined-singleItem].Due.Add(time.Hour)
	a.catalog.now = func() time.Time { return now }
	a.prefs.value.Library.Auto = true
	r.parent = sampleParent
	mustCatalog(t, a.RefreshCatalog(ctx, false))
	next, e := a.Store.NextCatalog(ctx, now, unsetID)
	mustCatalog(t, e)
	if next.ID == list[firstIndex].ID {
		t.Fatal(next)
	}
	r.entered = make(chan struct{}, singleItem)
	r.release = make(chan struct{})
	done := make(chan error, singleItem)
	go func() { done <- a.RefreshCatalog(context.Background(), true, list[firstIndex].ID) }()
	<-r.entered
	mustCatalog(t, a.ChangeCatalog(ctx, next, true))
	close(r.release)
	mustCatalog(t, <-done)
}

const sampleRepoStart = 500000

func manyPackages(t *testing.T, data []byte, n int) catalog.Catalog {
	c, e := catalog.Read(bytes.NewReader(data))
	mustCatalog(t, e)
	p, d := c.Packages[firstIndex], c.Display[firstIndex]
	c.Packages = nil
	c.Display = nil
	for i := range n {
		id := strconv.Itoa(sampleRepoStart + i)
		p.Repository.ID = id
		p.Repository.Name = id
		p.ID = catalog.Prefix + id
		d.ID = p.ID
		c.Packages = append(c.Packages, p)
		c.Display = append(c.Display, d)
	}
	return c
}

const (
	pressureLog   = "sources=%d packages=%d index=%s first=%s switch=%s peak_alloc_bytes=%d"
	sourceBudget  = 60
	sourceReserve = 15
)

func TestCatalogPressure(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	s, e := a.Store.CatalogSource(ctx)
	mustCatalog(t, e)
	c := manyPackages(t, r.data, catalog.MaxPackages)
	c.Revision++
	s.Revision = c.Revision
	body, e := json.Marshal(c)
	mustCatalog(t, e)
	s.Snapshot = body
	s.Hash = catalog.Digest(body)
	rows, e := indexSource(c)
	mustCatalog(t, e)
	var peak uint64
	measure := func() { var m runtime.MemStats; runtime.ReadMemStats(&m); peak = max(peak, m.Alloc) }
	start := time.Now()
	for n := range store.MaxCatalogSources {
		if n > firstIndex {
			s.ID = unsetID
			s.RepoID++
		}
		mustCatalog(t, a.Store.ReplaceCatalog(ctx, s, rows))
		measure()
	}
	index := time.Since(start)
	list, e := a.Store.CatalogSources(ctx)
	mustCatalog(t, e)
	if len(list) != store.MaxCatalogSources {
		t.Fatal(len(list))
	}
	var first, slowest time.Duration
	for n, source := range list {
		start = time.Now()
		view, e := a.CatalogView(ctx, source.ID)
		mustCatalog(t, e)
		elapsed := time.Since(start)
		measure()
		if n == firstIndex {
			first = elapsed
		} else {
			slowest = max(slowest, elapsed)
		}
		if len(view.Items) != catalog.MaxPackages {
			t.Fatal(len(view.Items))
		}
	}
	if r.calls.Load() != sourceRequests {
		t.Fatal(r.calls.Load())
	}
	t.Logf(pressureLog, len(list), len(rows), index, first, slowest, peak)
}

type catalogQuota struct {
	parent    *catalogHTTP
	remaining int
}

func (q *catalogQuota) Do(req *http.Request) (*http.Response, error) {
	if q.remaining == sourceReserve {
		return nil, network.ErrBackgroundBudget
	}
	q.remaining--
	return q.parent.Do(req)
}

const (
	quotaPrefix = `"id":`
	quotaLog    = "first=%d reserved=%d second=%d final=%d"
)

func TestCatalogQuotaWindows(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	base, e := a.Store.CatalogSource(ctx)
	mustCatalog(t, e)
	source := base
	for n := singleItem; n < store.MaxCatalogSources; n++ {
		source.ID = unsetID
		source.RepoID++
		mustCatalog(t, a.Store.ReplaceCatalog(ctx, source, nil))
	}
	now := base.Due.Add(time.Hour)
	a.catalog.now = func() time.Time { return now }
	a.prefs.value.Library.Auto = true
	q := &catalogQuota{remaining: sourceBudget, parent: r}
	a.catalog.reader = q
	r.sha = nextHashChar
	run := func() int {
		completed := emptyCount
		for range store.MaxCatalogSources {
			next, e := a.Store.NextCatalog(ctx, now, unsetID)
			if errors.Is(e, sql.ErrNoRows) {
				break
			}
			mustCatalog(t, e)
			r.parent = strings.ReplaceAll(sampleParent, catalogFirstRepo, quotaPrefix+strconv.FormatInt(next.RepoID, catalogBase))
			e = a.RefreshCatalog(ctx, false)
			if errors.Is(e, network.ErrBackgroundBudget) {
				break
			}
			mustCatalog(t, e)
			completed++
		}
		return completed
	}
	first := run()
	if q.remaining != sourceReserve || first != (sourceBudget-sourceReserve)/sourceRequests {
		t.Fatal(first, q.remaining)
	}
	q.remaining = sourceBudget
	now = now.Add(time.Hour)
	second := run()
	if first+second != store.MaxCatalogSources || q.remaining < sourceReserve {
		t.Fatal(first, second)
	}
	list, e := a.Store.CatalogSources(ctx)
	mustCatalog(t, e)
	for _, s := range list {
		if s.Commit != strings.Repeat(nextHashChar, shaLength) || !s.Due.After(now) {
			t.Fatal(s.ID)
		}
	}
	t.Logf(quotaLog, first, sourceReserve, second, q.remaining)
}

func TestMultiSourceIsolation(t *testing.T) {
	a, r, root := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	first, e := a.CatalogView(ctx)
	mustCatalog(t, e)
	c, e := catalog.Read(bytes.NewReader(r.data))
	mustCatalog(t, e)
	p := &c.Packages[firstIndex]
	p.Policy = catalog.Policy{Mode: catalog.Pinned, ID: editorRelease, Tag: oldTag}
	c.Display[firstIndex].Release.Tag = oldTag
	p.Profiles[firstIndex].Rules[firstIndex].Include = []string{authorChanged}
	body, e := json.Marshal(c)
	mustCatalog(t, e)
	file := filepath.Join(root, catalogLocalFile)
	mustCatalog(t, os.WriteFile(file, body, catalogLocalMode))
	preview, e := a.PreviewFile(ctx, file, unsetID)
	mustCatalog(t, e)
	mustCatalog(t, a.ConfirmCatalog(ctx, preview))
	rows, e := a.CompareCatalog(ctx, p.ID)
	mustCatalog(t, e)
	if len(rows) != joined || rows[firstIndex].Item.Package.Policy.Mode != catalog.Latest || rows[joined-singleItem].Item.Display.Release.Tag != oldTag || rows[firstIndex].Item.Package.Hash() == p.Hash() {
		t.Fatal(rows)
	}
	a.GitHub.HTTP = &interactiveHTTP{catalogParent, catalogRelease, catalogAssets}
	firstPick := first.Items[firstIndex].Package
	choice := CatalogChoice{SourceID: first.Binding.ID, PackageID: firstPick.ID, Hash: firstPick.Hash()}
	beforeVerify := a.CatalogChanges()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if e = a.AddCatalogApp(canceled, choice, unsetID); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	mustCatalog(t, a.AddCatalogApp(ctx, choice, unsetID))
	if beforeVerify == a.CatalogChanges() {
		t.Fatal(beforeVerify)
	}
	local := rows[joined-singleItem].Source
	other := CatalogChoice{SourceID: local.ID, PackageID: p.ID, Hash: p.Hash()}
	if e = a.AddCatalogApp(ctx, other, unsetID); !errors.Is(e, library.ErrAlreadyAdded) {
		t.Fatal(e)
	}
	if _, e = a.PreviewMarketDownload(ctx, other); !errors.Is(e, store.ErrCatalogStale) {
		t.Fatal(e)
	}
	mustCatalog(t, a.ChangeCatalog(ctx, first.Binding, true))
	kept, e := a.CatalogView(ctx, local.ID)
	mustCatalog(t, e)
	if !kept.Items[firstIndex].Verified || kept.Items[firstIndex].Package.Hash() != p.Hash() {
		t.Fatal(kept)
	}
}
