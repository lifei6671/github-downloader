package catalog

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	testAssetsPath   = "/releases/1/assets"
	testListPath     = "/releases"
	draftPayload     = `[{"draft":true,"tag_name":"unpublished"}]`
	testAssetsRepo   = "/repos/releases/assets"
	testReleasesRepo = "/repos/assets/releases"
)

func TestRepositoryCacheIgnoresReservedPathNames(t *testing.T) {
	p, _ := fakePoll(http.StatusOK)
	for _, path := range []string{testAssetsRepo, testReleasesRepo} {
		data, err := p.compact(path, []byte(marketParentData))
		if err != nil || !strings.Contains(string(data), marketTestTopic) {
			t.Fatal(path, string(data), err)
		}
		if _, err = p.compact(path+testAssetsPath, []byte(firstBody)); err != nil {
			t.Fatal(path, err)
		}
	}
}

func TestPageBoundaries(t *testing.T) {
	p, _ := fakePoll(http.StatusOK)
	for path, n := range map[string]int{testAssetsPath: network.SubscriptionAssetPageSize, testListPath: github.ReleasesPageSize} {
		b, e := json.Marshal(make([]struct{}, n))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = p.compact(path, b); e == nil {
			t.Fatal(path)
		}
	}
	if _, e := p.compact(testListPath, []byte(draftPayload)); e == nil {
		t.Fatal(ErrInvalid)
	}
	_, tree, _ := example(t)
	p, _ = fakePoll(http.StatusOK, parentBody, latestBody, firstBody)
	batch := Batch{SourceID: sampleID, Commit: commitSHA}
	v, state, e := tree.Rotate(t.Context(), p, Catalog{}, batch)
	if e != nil {
		t.Fatal(e)
	}
	old, _, e := tree.Build(v, Catalog{}, newTime)
	if e != nil {
		t.Fatal(e)
	}
	if e = state.Bind(old); e != nil {
		t.Fatal(e)
	}
	state.Entries[zero].Due = zero
	batch.Previous = state
	p, api := fakePoll(http.StatusNotModified, empty)
	p.Authenticated = true
	v, _, e = tree.Rotate(t.Context(), p, old, batch)
	if e != nil || api.condition || v.Rows[zero].Issue != Retry {
		t.Fatal(e, v)
	}
}
