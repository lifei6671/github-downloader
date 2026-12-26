package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	artworkDB    = "artwork.db"
	artworkCount = 300
	artworkOwner = "demo"
	artworkName  = "repo%d"
)

func artworkFixture(t testing.TB) (*App, CatalogView) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), artworkDB))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	a := &App{Store: db}
	source := store.CatalogSource{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: github.ProjectCatalog, Commit: strings.Repeat(sourceHashChar, shaLength), Hash: catalog.Digest(nil), UUID: store.MarketCatalog}
	view := CatalogView{Binding: source}
	pack := catalog.IconPack{ID: source.UUID, Snapshot: source.Hash}
	for i := range artworkCount {
		id := fmt.Sprint(i + singleItem)
		repo := catalog.Repository{ID: id, Owner: artworkOwner, Name: fmt.Sprintf(artworkName, i)}
		pack.Icons = append(pack.Icons, catalog.ProjectIcon{Repository: repo, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))})
		view.Items = append(view.Items, CatalogItem{Package: catalog.Package{ID: id, Repository: repo}})
	}
	data, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Put(t.Context(), marketIconCacheKey, marketIconCache{source.Commit, data}); err != nil {
		t.Fatal(err)
	}
	a.marketArtwork(t.Context(), &view, MarketCached)
	if len(view.Icons) != artworkCount {
		t.Fatal(len(view.Icons))
	}
	return a, view
}
func TestMarketArtworkSnapshotReplacement(t *testing.T) {
	a, view := artworkFixture(t)
	cached := a.catalog.artwork
	if cached == nil {
		t.Fatal(view.Binding.Commit)
	}
	clear(view.Icons)
	a.marketArtwork(t.Context(), &view, MarketCached)
	if a.catalog.artwork != cached || len(view.Icons) != artworkCount {
		t.Fatal(len(view.Icons))
	}
	// The same commit can have its local sidecar replaced.
	pack := catalog.IconPack{ID: view.Binding.UUID, Snapshot: view.Binding.Hash, Icons: []catalog.ProjectIcon{}}
	data, err := json.Marshal(pack)
	mustCatalog(t, err)
	mustCatalog(t, a.Store.Put(t.Context(), marketIconCacheKey, marketIconCache{view.Binding.Commit, data}))
	view.Icons = nil
	a.marketArtwork(t.Context(), &view, MarketCached)
	if a.catalog.artwork == cached || len(view.Icons) != emptyCount {
		t.Fatal(len(view.Icons))
	}
}

func BenchmarkMarketArtworkCached(b *testing.B) {
	a, view := artworkFixture(b)
	b.ReportAllocs()
	for b.Loop() {
		view.Icons = nil
		a.marketArtwork(b.Context(), &view, MarketCached)
		if len(view.Icons) != artworkCount {
			b.Fatal(len(view.Icons))
		}
	}
}
