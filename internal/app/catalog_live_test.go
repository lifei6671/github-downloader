package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	liveSourceEnv       = "GHD_CATALOG_LIVE"
	fixtureSourceEnv    = "GHD_CATALOG_FIXTURE"
	sourceRepoPath      = "/repos/lifei6671/github-downloader-registry"
	liveUpstream        = "/repos/jqlang/jq"
	sourceCookie        = "Cookie"
	sourceAuthorization = "Authorization"
	liveAsset           = "jq-linux-amd64"
	livePackage         = "github:5101141"
	liveFileTimeout     = 3 * time.Minute
	logCatalog          = "source=%s owner=%d id=%d commit=%s revision=%d sha256=%s packages=%d source_requests=%d upstream_requests=%d tasks=%d"
	logCatalogDownload  = "release=%d tag=%s id=%d file=%s bytes=%d offset=%d sha256=%s state=%s requests=%d"
	logCatalogRoute     = "host=%s status=%d route=%s"
	logCatalogOffline   = "offline restart requests=%d items=%d tasks=%d"
	logCatalogSamples   = "package_hash=%s display_hash=%s observed=%s"
)

type liveCatalogGate struct {
	next     github.HTTPDoer
	requests int
	permit   string
}

func (g *liveCatalogGate) Do(r *http.Request) (*http.Response, error) {
	g.requests++
	if g.permit == emptyString || !(r.URL.Path == g.permit || strings.HasPrefix(r.URL.Path, g.permit+slash)) || r.Header.Get(sourceAuthorization) != emptyString || r.Header.Get(sourceCookie) != emptyString {
		return nil, github.ErrCatalog
	}
	return g.next.Do(r)
}
func acceptanceSource(t *testing.T) (*App, string, CatalogView) {
	t.Helper()
	fixture := os.Getenv(fixtureSourceEnv)
	if os.Getenv(liveSourceEnv) == emptyString && fixture == emptyString {
		t.Skip(liveSourceEnv)
	}
	dir := t.TempDir()
	ctx := t.Context()
	a, err := Open(ctx, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	source := &liveCatalogGate{next: a.Network, permit: sourceRepoPath}
	if fixture != emptyString {
		data, e := os.ReadFile(fixture)
		if e != nil {
			t.Fatal(e)
		}
		source.next = &catalogHTTP{data: data, parent: sampleParent, sha: sourceHashChar}
	}
	deny := &liveCatalogGate{}
	a.GitHub.HTTP = deny
	a.catalog.reader = source
	preview, err := a.PreviewCatalog(ctx, github.ProjectCatalog)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.ConfirmCatalog(ctx, preview); err != nil {
		t.Fatal(err)
	}
	view, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.Store.CatalogSource(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var expected catalog.Catalog
	if err = json.Unmarshal(s.Snapshot, &expected); err != nil {
		t.Fatal(err)
	}
	if len(view.Items) != len(expected.Packages) || source.requests != sourceRequests || deny.requests != emptyCount || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(source.requests, deny.requests)
	}
	for n, i := range view.Items {
		if !reflect.DeepEqual(i.Package, expected.Packages[n]) || !reflect.DeepEqual(i.Display, expected.Display[n]) || i.Verified {
			t.Fatal(i.Package.ID)
		}
		if i.Package.ID == livePackage {
			t.Logf(logCatalogSamples, i.Package.Hash(), i.Display.Hash(), i.Display.Observed)
		}
	}
	t.Logf(logCatalog, s.Name, s.OwnerID, s.RepoID, s.Commit, s.Revision, s.Hash, len(view.Items), source.requests, deny.requests, len(a.Downloads.Tasks()))
	return a, dir, view
}
func TestPublishedCatalogOffline(t *testing.T) {
	a, dir, view := acceptanceSource(t)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := Open(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	deny := &liveCatalogGate{}
	b.GitHub.HTTP = deny
	b.catalog.reader = deny
	if err = b.RebuildCatalog(t.Context()); err != nil {
		t.Fatal(err)
	}
	next, err := b.CatalogView(t.Context())
	if err != nil || !reflect.DeepEqual(next.Items, view.Items) {
		t.Fatal(err)
	}
	for _, item := range next.Items {
		if !item.Matches(item.Package.Name, item.Package.Category, catalog.AnyOS) {
			t.Fatal(item.Package.ID)
		}
		for _, p := range item.Package.Profiles {
			if !item.Matches(emptyString, emptyString, p.OS) {
				t.Fatal(p.ID)
			}
		}
	}
	if deny.requests != emptyCount || len(b.Downloads.Tasks()) > emptyCount || len(b.Network.Observations()) > emptyCount {
		t.Fatal(deny.requests)
	}
	t.Logf(logCatalogOffline, deny.requests, len(next.Items), len(b.Downloads.Tasks()))
}
func TestPublishedCatalogTransfer(t *testing.T) {
	if os.Getenv(liveSourceEnv) == emptyString {
		t.Skip(liveSourceEnv)
	}
	ctx, cancel := context.WithTimeout(t.Context(), liveFileTimeout)
	defer cancel()
	a, _, view := acceptanceSource(t)
	defer a.Close()
	upstream := &liveCatalogGate{next: a.Network, permit: liveUpstream}
	a.GitHub.HTTP = upstream
	var choice CatalogChoice
	for _, item := range view.Items {
		p := item.Package
		if p.ID != livePackage {
			continue
		}
		for _, f := range p.Profiles {
			if f.OS == catalog.Linux && f.Arch == catalog.X64 {
				choice = CatalogChoice{SourceID: view.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Profile: f.ID}
			}
		}
	}
	if choice.Profile == emptyString {
		t.Fatal(livePackage)
	}
	p, err := a.PreviewCatalogDownload(ctx, choice)
	if err != nil {
		t.Fatal(err)
	}
	var asset github.Asset
	for _, f := range p.Files {
		if f.Asset.Name == liveAsset && len(f.Rules) > emptyCount {
			asset = f.Asset
		}
	}
	if asset.ID == unsetID || asset.SHA256() == emptyString || len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(liveAsset, p.Result)
	}
	result, err := a.EnqueueCatalog(ctx, p, []int64{asset.ID}, t.TempDir())
	if err != nil || len(result.Added) != singleItem {
		t.Fatal(err)
	}
	if err = a.ChangeCatalog(ctx, view.Binding, true); err != nil {
		t.Fatal(err)
	}
	id := result.Added[firstIndex].ID
	interrupted, stop := context.WithCancel(ctx)
	err = a.Downloads.Run(interrupted, id, func(progress downloader.Task) {
		if progress.Committed > emptyCount {
			stop()
		}
	})
	stop()
	paused := a.Downloads.Tasks()[firstIndex]
	if !errors.Is(err, context.Canceled) || paused.Committed <= emptyCount || paused.Committed >= asset.Size {
		t.Fatal(err, paused.Committed)
	}
	if err = a.Downloads.Run(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	completed := a.Downloads.Tasks()[firstIndex]
	data, err := os.ReadFile(completed.Path)
	if err != nil || catalog.Digest(data) != asset.SHA256() || !completed.Verified() || completed.Generation != paused.Generation {
		t.Fatal(err, completed.State)
	}
	if err = a.FinishDownload(ctx, id); err != nil {
		t.Fatal(err)
	}
	apps, err := a.Store.Library(ctx)
	if err != nil || len(apps) != singleItem || len(apps[firstIndex].History) != singleItem {
		t.Fatal(err)
	}
	h := apps[firstIndex].History[firstIndex]
	if !h.Verified || h.CatalogOrigin != completed.CatalogOrigin || h.FinalSHA256 != asset.SHA256() || h.AssetID != asset.ID || apps[firstIndex].Subscribed {
		t.Fatal(h.AssetID)
	}
	t.Logf(logCatalogDownload, p.ReleaseID, p.Tag, asset.ID, asset.Name, len(data), paused.Committed, h.FinalSHA256, completed.State, upstream.requests)
	partial := false
	for _, o := range a.Network.Observations() {
		t.Logf(logCatalogRoute, o.Host, o.Status, o.Route)
		if o.Status == http.StatusPartialContent {
			partial = true
		}
	}
	if !partial {
		t.Fatal(http.StatusPartialContent)
	}
}
