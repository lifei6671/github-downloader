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
	if os.Getenv("GHD_LIVE_TEST") != "1" {
		t.Skip("set GHD_LIVE_TEST=1 for the authorized public-network acceptance test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	a, err := app.Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err = a.Hosts.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if raw := os.Getenv("GHD_LIVE_CANDIDATES"); raw != "" {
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
	r, err := a.GitHub.Fetch(ctx, github.Query{Owner: "jqlang", Repo: "jq", Tag: "jq-1.8.2"})
	if err != nil {
		t.Fatal(err)
	}
	var asset github.Asset
	for _, candidate := range r.Assets {
		if candidate.Name == "jq-1.8.2.tar.gz" {
			asset = candidate
		}
	}
	if asset.SHA256() == "" {
		t.Fatal("official digest is required for this acceptance sample")
	}
	task, err := a.Downloads.Enqueue(ctx, downloader.Resource{URL: asset.URL, Size: asset.Size, SHA256: asset.SHA256(), AssetID: asset.ID, UpdatedAt: asset.UpdatedAt}, filepath.Join(dir, asset.Name))
	if err != nil {
		t.Fatal(err)
	}
	interrupted, stop := context.WithCancel(ctx)
	err = a.Downloads.Run(interrupted, task.ID, func(progress downloader.Task) {
		if progress.Committed > 0 {
			stop()
		}
	})
	stop()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interrupted transfer, got %v", err)
	}
	paused := a.Downloads.Tasks()[0]
	if paused.State != "Paused" || paused.Committed <= 0 {
		t.Fatalf("no durable prefix: %+v", paused)
	}
	if err = a.Downloads.Run(ctx, task.ID, nil); err != nil {
		t.Fatal(err)
	}
	completed := a.Downloads.Tasks()[0]
	if completed.State != "Completed" || completed.FinalSHA256 != asset.SHA256() {
		t.Fatalf("incorrect completion: %+v", completed)
	}
	t.Logf("sample=%s asset_id=%d size=%d interrupted_at=%d sha256=%s", asset.Name, asset.ID, asset.Size, paused.Committed, completed.FinalSHA256)
	for _, o := range a.Network.Observations() {
		t.Logf("host=%s ip=%s route=%s status=%d elapsed=%s", o.Host, o.IP, o.Route, o.Status, o.Duration)
	}
}
