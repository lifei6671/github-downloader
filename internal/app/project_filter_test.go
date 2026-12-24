package app

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const filterNoPublishedReleases = "[]"

func TestProjectReleasesUsesRemainingCacheAfterBudget(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	calls := emptyCount
	a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
		calls++
		if calls > singleItem {
			return nil, network.ErrBudget
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(filterNoPublishedReleases))}, nil
	})
	first := github.SearchResult{ID: sampleID1, Owner: testOrg, Repo: testProject}
	second := github.SearchResult{ID: sampleID2, Owner: testOrg, Repo: testTool}
	account := a.Account.Snapshot()
	if got, err := a.ProjectReleases(ctx, account, []github.SearchResult{second}, true); err != nil || got[second.ID] != github.NoReleases {
		t.Fatal(got, err)
	}
	got, err := a.ProjectReleases(ctx, account, []github.SearchResult{first, second}, true)
	if !errors.Is(err, network.ErrBudget) || got[first.ID] != github.PresenceUnknown || got[second.ID] != github.NoReleases || calls != singleItem+singleItem {
		t.Fatal(got, calls, err)
	}
}
