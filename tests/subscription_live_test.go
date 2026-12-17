package tests

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
)

// TestLiveSubscription uses only the temporary profile and a single public
// release. Never open the downloaded file.
func TestLiveSubscription(t *testing.T) {
	if os.Getenv(envLIVETEST) != oneText {
		t.Skip(msgSetGHDLIVETEST1ForTheAuthorizedPublicNetworkAccep)
	}
	ctx, cancel := context.WithTimeout(t.Context(), testMinutes2*time.Minute)
	defer cancel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err = a.Hosts.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	repo, err := a.GitHub.Repository(ctx, testJqlang, testJq)
	if err != nil {
		t.Fatal(err)
	}
	id, err := a.Store.AddRepository(ctx, repo.FullName, repo.ID, sampleCount0, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := a.Subscription(ctx, id, repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Enabled = true
	cfg.Start = sampleCurrent
	cfg.Directory = dir
	if _, err = a.SaveSubscription(ctx, cfg, []assetmatch.Rule{{ID: sampleLinux, Enabled: true, Include: []string{sampleJqLinuxAmd64}, Policy: assetmatch.Unique}}, nil); err != nil {
		t.Fatal(err)
	}
	var result app.SubscriptionResult
	run := func() {
		err := a.CheckSubscriptions(ctx, id, true, app.SubscriptionRunner{Notify: func(r app.SubscriptionResult) { result = r }}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
	}
	for range sampleCount3 {
		run()
		if result.Reason != sampleSubScanning {
			break
		}
	}
	if len(result.Tasks) != singleItem {
		t.Fatal(result.Reason, len(result.Tasks))
	}
	task := a.Downloads.Tasks()[firstIndex]
	if task.Resource.Size <= sampleBytes0 || task.Resource.Size > sampleBytes10<<mibShift || task.Resource.SHA256 == emptyString {
		t.Fatal(msgUnexpectedTestAsset)
	}
	if err = a.Downloads.PrepareQueued(ctx, task.ID, nil)(); err != nil {
		t.Fatal(err)
	}
	if err = a.FinishDownload(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if a.Downloads.Tasks()[firstIndex].FinalSHA256 != task.Resource.SHA256 {
		t.Fatal(msgDigestMismatch)
	}
	t.Log(task.Resource.Tag, task.Resource.AssetID, task.Resource.Size, task.Resource.SHA256)
	run()
	if len(result.Tasks) != emptyCount || len(a.Downloads.Tasks()) != singleItem {
		t.Fatal(result.Reason)
	}
}

const (
	msgDigestMismatch      = "digest mismatch"
	msgUnexpectedTestAsset = "unexpected test asset"
	sampleCurrent          = "current"
	sampleJqLinuxAmd64     = "jq-linux-amd64"
	sampleLinux            = "linux"
	sampleSubScanning      = "sub_scanning"
)
