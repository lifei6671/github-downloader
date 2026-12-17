package tests

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

// TestOfficialDownloadResume is opt-in; normal tests and CI never require the Internet.
func TestOfficialDownloadResume(t *testing.T) {
	if os.Getenv(envLIVETEST) != oneText {
		t.Skip(msgSetGHDLIVETEST1ForTheAuthorizedPublicNetworkAccep)
	}
	ctx, cancel := context.WithTimeout(context.Background(), testMinutes2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	a, err := app.Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err = a.Hosts.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if raw := os.Getenv(envLIVECandidates); raw != emptyString {
		var candidates map[string][]string
		if err := json.Unmarshal([]byte(raw), &candidates); err != nil {
			t.Fatal(err)
		}
		for host, ips := range candidates {
			if err := a.Hosts.Override(ctx, host, ips); err != nil {
				t.Fatal(err)
			}
		}
	}
	r, err := a.GitHub.Fetch(ctx, github.Query{Owner: testJqlang, Repo: testJq, Tag: testJq182})
	if err != nil {
		t.Fatal(err)
	}
	var asset github.Asset
	for _, candidate := range r.Assets {
		if candidate.Name == testJq182TarGz {
			asset = candidate
		}
	}
	if asset.SHA256() == emptyString {
		t.Fatal(msgOfficialDigestIsRequiredForThisAcceptanceSample)
	}
	task, err := a.Downloads.Enqueue(ctx, downloader.Resource{URL: asset.URL, Size: asset.Size, SHA256: asset.SHA256(), AssetID: asset.ID, UpdatedAt: asset.UpdatedAt, DigestSource: r.Provider, Owner: r.Owner, Repo: r.Repo, ReleaseID: r.ID, Tag: r.Tag}, filepath.Join(dir, asset.Name))
	if err != nil {
		t.Fatal(err)
	}
	interrupted, stop := context.WithCancel(ctx)
	err = a.Downloads.Run(interrupted, task.ID, func(progress downloader.Task) {
		if progress.Committed > sampleBytes0 {
			stop()
		}
	})
	stop()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf(msgExpectedInterruptedTransferGot, err)
	}
	paused := a.Downloads.Tasks()[firstIndex]
	if paused.State != downloader.StatePaused || paused.Committed <= sampleBytes0 {
		t.Fatalf(msgNoDurablePrefix, paused)
	}
	if err = a.Downloads.Run(ctx, task.ID, nil); err != nil {
		t.Fatal(err)
	}
	completed := a.Downloads.Tasks()[firstIndex]
	if completed.State != downloader.StateCompleted || completed.FinalSHA256 != asset.SHA256() {
		t.Fatalf(msgIncorrectCompletion, completed)
	}
	if err = a.FinishDownload(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	cards, err := a.Library.Cards(ctx, a.Preferences().Library)
	if err != nil || len(cards) != singleItem || !cards[firstIndex].Last().Verified || cards[firstIndex].Last().Tag != r.Tag {
		t.Fatalf(msgHistoryAfterResume, cards, err)
	}
	t.Logf(msgSampleAssetIdSizeInterruptedAtSha256, asset.Name, asset.ID, asset.Size, paused.Committed, completed.FinalSHA256)
	for _, o := range a.Network.Observations() {
		t.Logf(msgHostIpRouteStatusElapsed, o.Host, o.IP, o.Route, o.Status, o.Duration)
	}
}
