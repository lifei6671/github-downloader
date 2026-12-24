package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	projectLiveEnv    = "GHD_PROJECT_SEARCH_LIVE"
	projectLiveTerm   = "jq"
	projectLiveRepoID = 5101141
	projectLiveLog    = "repository=%d tag=%s file=%s bytes=%d verified=%t"
)

func TestProjectReleaseFilterPublic(t *testing.T) {
	if os.Getenv(projectLiveEnv) == emptyString {
		t.Skip(projectLiveEnv)
	}
	ctx, cancel := context.WithTimeout(t.Context(), liveFileTimeout)
	defer cancel()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	page, err := a.SearchProjects(ctx, projectLiveTerm, singleItem)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.ID == projectLiveRepoID {
			result, err := a.ProjectReleases(ctx, a.Account.Snapshot(), []github.SearchResult{item}, true)
			if err != nil || result[item.ID] != github.ReleaseWithAssets {
				t.Fatal(item.ID, result, err)
			}
			return
		}
	}
	t.Fatal(len(page.Items), page.Partial)
}

// Exercise the public service separately from deterministic test fixtures.
// Only the known project and asset are eligible, regardless of search ranking.
func TestProjectSearchPublicDownload(t *testing.T) {
	if os.Getenv(projectLiveEnv) == emptyString {
		t.Skip(projectLiveEnv)
	}
	ctx, cancel := context.WithTimeout(t.Context(), liveFileTimeout)
	defer cancel()
	a, err := Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	page, err := a.SearchProjects(ctx, projectLiveTerm, singleItem)
	if err != nil {
		t.Fatal(err)
	}
	var target github.SearchResult
	for _, r := range page.Items {
		if r.ID == projectLiveRepoID {
			target = r
			break
		}
	}
	if target.ID == unsetID {
		t.Fatal(len(page.Items), page.Partial)
	}
	choice, err := a.SelectRepository(ctx, target.Owner, target.Repo, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	r, err := choice.Release(ctx, emptyString, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.AcceptSearchRelease(ctx, choice, r); err != nil {
		t.Fatal(err)
	}
	for _, asset := range r.Assets {
		if asset.Name != liveAsset {
			continue
		}
		path := filepath.Join(t.TempDir(), asset.Name)
		task, err := a.Downloads.Enqueue(ctx, ReleaseResource(r.RepositoryID, r, asset), path)
		if err != nil {
			t.Fatal(err)
		}
		if err = a.Downloads.RunQueued(ctx, task.ID, nil); err != nil {
			t.Fatal(err)
		}
		if err = a.FinishDownload(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
		file, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		cards, err := a.Library.Cards(ctx, a.Preferences().Library)
		if err != nil || len(cards) != singleItem || cards[firstIndex].RepositoryID != projectLiveRepoID || file.Size() != asset.Size {
			t.Fatal(file.Size(), err)
		}
		history := cards[firstIndex].Last()
		if asset.SHA256() != emptyString && (!history.Verified || history.FinalSHA256 != asset.SHA256()) {
			t.Fatal(history.Verified)
		}
		t.Logf(projectLiveLog, r.RepositoryID, r.Tag, asset.Name, file.Size(), history.Verified)
		return
	}
	t.Fatal(liveAsset)
}
