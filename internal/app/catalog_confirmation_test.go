package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	exampleReleaseNumber     = "234567"
	replacementReleaseNumber = "234568"
	otherHashChar            = "c"
	latestTag                = "v2.1"
	priorTag                 = "v2.0"
)

type changeDuringCheck struct {
	*interactiveHTTP
	mutate func()
}

func (m *changeDuringCheck) Do(req *http.Request) (*http.Response, error) {
	if m.mutate != nil {
		m.mutate()
		m.mutate = nil
	}
	return m.interactiveHTTP.Do(req)
}
func TestCatalogConfirmation(t *testing.T) {
	a, reader, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	v, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := v.Items[firstIndex].Package
	choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Profile: p.Profiles[firstIndex].ID}
	upstream := &changeDuringCheck{interactiveHTTP: &interactiveHTTP{catalogParent, catalogRelease, catalogAssets}}
	a.GitHub.HTTP = upstream
	plan, err := a.PreviewCatalogDownload(ctx, choice)
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{plan.Files[firstIndex].Asset.ID}
	dir := t.TempDir()
	upstream.release = strings.ReplaceAll(catalogRelease, exampleReleaseNumber, replacementReleaseNumber)
	if _, err = a.EnqueueCatalog(ctx, plan, ids, dir); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
	upstream.release = catalogRelease
	var c catalog.Catalog
	if err = json.Unmarshal(reader.data, &c); err != nil {
		t.Fatal(err)
	}
	update := func(hash string) {
		c.Revision++
		reader.sha = hash
		reader.data, err = json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err = a.RefreshCatalog(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	c.Display[firstIndex].Release.Tag = latestTag
	update(nextHashChar)
	upstream.mutate = func() { ids[firstIndex]++; plan.Files[firstIndex].Expected = changedText }
	result, err := a.EnqueueCatalog(ctx, plan, ids, dir)
	if err != nil || len(result.Added) != singleItem {
		t.Fatal(err, result)
	}
	task := result.Added[firstIndex]
	var origin CatalogOrigin
	if err = json.Unmarshal([]byte(task.CatalogOrigin), &origin); err != nil || origin.Revision != v.Binding.Revision || origin.Snapshot != v.Binding.Hash || task.ExpectedSHA256 != emptyString || task.Resource.AssetID != plan.Files[firstIndex].Asset.ID {
		t.Fatal(err, origin)
	}
	plan, err = a.PreviewCatalogDownload(ctx, choice)
	if err != nil {
		t.Fatal(err)
	}
	c.Packages[firstIndex].Description = changedText
	update(otherHashChar)
	if _, err = a.EnqueueCatalog(ctx, plan, []int64{task.Resource.AssetID}, dir); !errors.Is(err, store.ErrCatalogStale) {
		t.Fatal(err)
	}
	if len(a.Downloads.Tasks()) != singleItem {
		t.Fatal(result)
	}
}
func TestCatalogReleaseRollback(t *testing.T) {
	a, r, _ := setupCatalog(t)
	defer a.Close()
	ctx := t.Context()
	var c catalog.Catalog
	if err := json.Unmarshal(r.data, &c); err != nil {
		t.Fatal(err)
	}
	hash := c.Packages[firstIndex].Hash()
	for _, step := range []struct{ sha, tag string }{{nextHashChar, priorTag}, {otherHashChar, latestTag}, {sourceHashChar, priorTag}} {
		c.Revision++
		c.Display[firstIndex].Release.Tag = step.tag
		r.sha = step.sha
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		r.data = data
		if err = a.RefreshCatalog(ctx, true); err != nil {
			t.Fatal(err)
		}
		view, err := a.CatalogView(ctx)
		if err != nil || view.Binding.Revision != c.Revision || view.Items[firstIndex].Package.Hash() != hash || view.Items[firstIndex].Display.Release.Tag != step.tag || len(a.Downloads.Tasks()) != emptyCount {
			t.Fatal(err, step)
		}
	}
	r.sha = nextHashChar
	c.Match++
	r.data, _ = json.Marshal(c)
	if err := a.RefreshCatalog(ctx, true); !errors.Is(err, catalog.ErrVersion) {
		t.Fatal(err)
	}
	view, err := a.CatalogView(ctx)
	if err != nil || view.Binding.Reason != catalog.ErrVersion.Error() {
		t.Fatal(err)
	}
	if _, err = a.PreviewCatalogDownload(ctx, CatalogChoice{SourceID: view.Binding.ID, PackageID: c.Packages[firstIndex].ID, Hash: hash}); !errors.Is(err, catalog.ErrVersion) {
		t.Fatal(err)
	}
}
