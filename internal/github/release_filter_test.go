package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	filterTestOwner     = "Owner"
	filterTestOther     = "Other"
	filterGraphPreview  = `{"data":{"r0":{"databaseId":1,"nameWithOwner":"Owner/sample","visibility":"PUBLIC","releases":{"nodes":[{"isDraft":false,"releaseAssets":{"totalCount":0}}],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}},"r1":{"databaseId":2,"nameWithOwner":"Other/sample","visibility":"PUBLIC","releases":{"nodes":[{"isDraft":false,"releaseAssets":{"totalCount":1}}],"pageInfo":{"hasNextPage":true,"endCursor":"another"}}}}}`
	filterGraphEndpoint = "https://api.github.com/graphql"
	filterGraphFirst    = `{"data":{"r0":{"databaseId":1,"nameWithOwner":"Owner/sample","visibility":"PUBLIC","releases":{"nodes":[{"isDraft":false,"releaseAssets":{"totalCount":0}}],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}},"r1":{"databaseId":2,"nameWithOwner":"Other/sample","visibility":"PUBLIC","releases":{"nodes":[{"isDraft":true,"releaseAssets":{"totalCount":1}}],"pageInfo":{"hasNextPage":false}}}}}`
	filterGraphOlder    = `{"data":{"r0":{"databaseId":1,"nameWithOwner":"Owner/sample","visibility":"PUBLIC","releases":{"nodes":[{"isDraft":false,"releaseAssets":{"totalCount":1}}],"pageInfo":{"hasNextPage":false}}}}}`
	filterGraphMissing  = `{"errors":[{"type":"NOT_FOUND"}],"data":{"r0":null,"r1":{"databaseId":1,"nameWithOwner":"Other/sample","visibility":"PUBLIC","releases":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`
)

type filterAccount struct {
	mockAccount
	replies []string
	changed bool
}

func (a *filterAccount) Get(ctx context.Context, generation uint64, endpoint string) (*http.Response, error) {
	if endpoint != filterGraphEndpoint || len(a.replies) == emptyCount || !network.IsBackground(ctx) || generation != a.generation.Load() {
		return nil, network.ErrAccountEndpoint
	}
	body := a.replies[firstIndex]
	a.replies = a.replies[pageStep:]
	if a.changed {
		a.generation.Add(singleIncrement)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestSearchReleasePresenceProgress(t *testing.T) {
	a := &filterAccount{replies: []string{filterGraphPreview, filterGraphOlder}}
	c := Client{Account: a}
	rows := []SearchResult{{ID: sampleID1, Owner: filterTestOwner, Repo: searchFixtureTerm}, {ID: sampleID2, Owner: filterTestOther, Repo: searchFixtureTerm}}
	var seen []int64
	got, err := c.SearchReleaseProgress(t.Context(), rows, true, a.Snapshot(), func(hits []SearchResult) {
		if len(hits) != singleItem || len(a.replies)+len(seen) != singleItem {
			t.Fatal(hits, seen)
		}
		seen = append(seen, hits[firstIndex].ID)
	})
	if err != nil || len(seen) != wantCount2 || seen[firstIndex] != sampleID2 || seen[pageStep] != sampleID1 || got.Facts[sampleID1] != ReleaseWithAssets || got.Facts[sampleID2] != ReleaseWithAssets || len(got.Stale) != emptyCount {
		t.Fatal(err, got, seen)
	}
}

func TestSearchReleasePresence(t *testing.T) {
	a := &filterAccount{}
	c := Client{Account: a}
	rows := []SearchResult{{ID: sampleID1, Owner: filterTestOwner, Repo: searchFixtureTerm}, {ID: sampleID2, Owner: filterTestOther, Repo: searchFixtureTerm}}
	a.replies = []string{filterGraphFirst}
	results, err := c.SearchReleasePresence(t.Context(), rows, false, a.Snapshot())
	if err != nil || results[sampleID1] != HasRelease || results[sampleID2] != NoReleases || results[sampleID1].Known(true) {
		t.Fatal(results, err)
	}
	a.replies = []string{filterGraphFirst, filterGraphOlder}
	results, err = c.SearchReleasePresence(t.Context(), rows, true, a.Snapshot())
	if err != nil || results[sampleID1] != ReleaseWithAssets || results[sampleID2] != NoReleases || len(a.replies) != emptyCount {
		t.Fatal(results, err)
	}
	a.replies = []string{filterGraphMissing}
	results, err = c.SearchReleasePresence(t.Context(), rows, true, a.Snapshot())
	if !errors.Is(err, ErrReleaseFilterIncomplete) || results[sampleID1].Known(true) || results[sampleID2].Known(true) {
		t.Fatal(results, err)
	}
	a.replies = []string{filterGraphOlder}
	a.changed = true
	if results, err = c.SearchReleasePresence(t.Context(), rows, true, a.Snapshot()); !errors.Is(err, auth.ErrChanged) || results != nil {
		t.Fatal(results, err)
	}
}
