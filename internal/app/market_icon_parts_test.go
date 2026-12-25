package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	sampleFirstPart   = "/contents/icons-0.part"
	sampleSecondPart  = "/contents/icons-1.part"
	samplePartCount   = 2
	sampleIndexFormat = 1
	samplePadding     = " "
)

type marketPartsReader struct {
	*catalogHTTP
	files    map[string][]byte
	requests int
}

func (r *marketPartsReader) Do(req *http.Request) (*http.Response, error) {
	for path, body := range r.files {
		if !strings.HasSuffix(req.URL.Path, path) {
			continue
		}
		if req.URL.RawQuery != marketRefQuery+strings.Repeat(r.sha, shaLength) ||
			req.Header.Get(marketAccept) != github.CatalogMedia || req.Method != http.MethodGet {
			return nil, github.ErrCatalog
		}
		r.requests++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
	}
	return r.catalogHTTP.Do(req)
}

func TestMarketIconPartsAtomicCache(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := &marketPartsReader{catalogHTTP: marketReader(t)}
	a.catalog.reader = r
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	repo := c.Packages[firstIndex].Repository
	icon := catalog.ProjectIcon{Repository: repo, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))}
	pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(r.data), Icons: []catalog.ProjectIcon{icon}}
	raw, err := json.Marshal(pack)
	mustCatalog(t, err)
	padding := bytes.Repeat([]byte(samplePadding), catalog.IconPartBytes)
	bundle := append(bytes.Clone(padding), raw...)
	indexFor := func(last []byte) []byte {
		t.Helper()
		data := append(bytes.Clone(padding), last...)
		index, err := json.Marshal(struct {
			Version int      `json:"version"`
			ID      string   `json:"catalog_id"`
			Hash    string   `json:"snapshot_hash"`
			Size    int      `json:"size"`
			SHA     string   `json:"sha256"`
			Parts   []string `json:"parts"`
		}{sampleIndexFormat, c.ID, pack.Snapshot, len(data), catalog.Digest(data), []string{catalog.Digest(padding), catalog.Digest(last)}})
		mustCatalog(t, err)
		return index
	}
	index := indexFor(raw)
	r.files = map[string][]byte{sampleIconIndex: index, sampleFirstPart: padding, sampleSecondPart: raw}
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if r.requests != singleItem+samplePartCount || view.Icons[repo.NumericID()] != icon {
		t.Fatal(r.requests, view.Icons)
	}
	before := r.requests
	cached, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if r.requests != before || cached.Icons[repo.NumericID()] != icon {
		t.Fatal(r.requests)
	}
	// An icons-only publication still works online, but is incomplete for
	// offline distribution. The next commit adds the missing release data.
	if data, err := PrepareMarketSeed(ctx, github.CatalogReader{HTTP: r}); err != catalog.ErrInvalid || data != nil {
		t.Fatal(err, len(data))
	}
	before = r.requests
	r.sha = nextHashChar
	p, d := c.Packages[firstIndex], c.Display[firstIndex]
	pack.Apps = []catalog.MarketApp{{ID: p.ID, Repository: repo, Checked: d.Observed, Release: d.Release}}
	updated, err := json.Marshal(pack)
	mustCatalog(t, err)
	r.files[sampleIconIndex] = indexFor(updated)
	// The second part still serves the old bytes. Do not downgrade to legacy.
	r.icons = updated
	failed, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	var stored marketIconCache
	mustCatalog(t, a.Store.Get(ctx, marketIconCacheKey, &stored))
	if len(failed.Icons) != emptyCount || len(failed.Items) != singleItem || stored.Commit != view.Binding.Commit ||
		!bytes.Equal(stored.Data, bundle) || r.requests != before+samplePartCount {
		t.Fatal(failed.Icons, stored.Commit, r.requests)
	}
	if data, err := PrepareMarketSeed(ctx, github.CatalogReader{HTTP: r}); err == nil || data != nil {
		t.Fatal(err, len(data))
	}
	before = r.requests
	r.files[sampleSecondPart] = updated
	retry, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if retry.Icons[repo.NumericID()] != icon || r.requests != before+samplePartCount {
		t.Fatal(r.requests)
	}
	data, err := PrepareMarketSeed(ctx, github.CatalogReader{HTTP: r})
	mustCatalog(t, err)
	preview, err := readMarketSeed(data, a.catalogNow())
	mustCatalog(t, err)
	mustCatalog(t, json.Unmarshal(preview.seedArtwork.data, &stored))
	if !bytes.Equal(stored.Data, append(padding, updated...)) {
		t.Fatal(len(stored.Data))
	}
}
