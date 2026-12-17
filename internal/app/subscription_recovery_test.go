package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	recoveryOversizedAsset int64 = 1 << 62
	recoveryNextAssets           = "<https://api.github.com/repos/example/client/releases/3/assets?page=%d&per_page=100>; rel=\"next\""
)

func TestSubscriptionArchiveAcrossQuotaWindows(t *testing.T) {
	for _, limit := range []bool{false, true} {
		f := subscriptionSetup(t, ModeAll, StartFuture)
		f.version = sampleCount8
		if limit {
			f.entries = append(f.entries, fileNewArmDmg)
		}
		now := f.now
		var r SubscriptionResult
		for range sampleCount10 {
			r = f.check(t, true, now)
			if limit && len(f.a.Downloads.Tasks()) != emptyCount {
				t.Fatal(r)
			}
			if r.Reason != SubscriptionScanning {
				break
			}
			now = now.Add(github.ReleasePreviewTTL + time.Minute)
		}
		if limit {
			if r.Reason != SubscriptionBatchLimit || len(r.Pending) != wantCount32 {
				t.Fatal(r.Reason, len(r.Pending))
			}
		} else if len(f.a.Downloads.Tasks()) != f.version*previewTestMatches {
			t.Fatal(r.Reason, len(f.a.Downloads.Tasks()))
		}
	}
}

func TestSubscriptionArchiveRetainsDispatchFailure(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = sampleCount5
	f.entries = []string{fileAppArm64Dmg}
	now := f.now.Add(latestTestCheckDelay)
	if r := f.check(t, true, now); r.Reason != SubscriptionScanning {
		t.Fatal(r)
	}
	// Only the first dispatch window sees a full queue.
	for i := range sampleCount50 {
		id := fmt.Sprint(i)
		if err := f.a.Store.SaveTask(f.ctx, id, downloader.Task{ID: id, Origin: sampleHistorical, State: downloader.StatePaused}); err != nil {
			t.Fatal(err)
		}
	}
	reload := func() {
		t.Helper()
		var err error
		f.a.Downloads, err = downloader.New(f.ctx, f.a.Store, f)
		if err != nil {
			t.Fatal(err)
		}
	}
	reload()
	blocked := now.Add(time.Minute)
	r := f.check(t, true, blocked)
	if r.Reason != SubscriptionScanning || len(r.Failed) != singleItem || r.Failed[firstIndex] != sampleID101 {
		t.Fatal(r)
	}
	for i := range f.version {
		id := fmt.Sprint(i)
		if err := f.a.Store.SaveTask(f.ctx, id, downloader.Task{ID: id, Origin: sampleHistorical, State: downloader.StateFailed}); err != nil {
			t.Fatal(err)
		}
	}
	reload()
	r = f.finishArchive(t, blocked.Add(time.Minute))
	job, err := f.a.Store.ScanJob(f.ctx, recurringID(f.s.RepositoryID))
	if err != nil || r.Reason != SubscriptionQueueFull || len(r.Failed) != singleItem || r.Failed[firstIndex] != sampleID101 ||
		job.RecoveryID == emptyString || !job.RetryAt.Equal(blocked.Add(scanBusyMinutes*time.Minute)) {
		t.Fatal(err, r, job.RecoveryID, job.RetryAt)
	}
	var added int
	for i := range sampleCount10 {
		next := f.check(t, false, job.RetryAt.Add(time.Duration(i)*time.Minute))
		if next.EntryID != f.s.EntryID || len(next.Failed) != emptyCount {
			t.Fatal(next)
		}
		added += len(next.Tasks)
		if next.Reason != SubscriptionScanning {
			break
		}
	}
	if added != singleItem {
		t.Fatal(added)
	}
}

func TestSubscriptionApprovalBeforeScanClaim(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.s.MaxFiles = singleItem
	var err error
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := f.check(t, true, f.now)
	job, err := f.a.Store.ScanJob(f.ctx, recurringID(f.s.RepositoryID))
	if err != nil || len(r.Pending) != previewTestMatches {
		t.Fatal(err, r)
	}
	// The approval commits after the worker reads the cursor and before
	// it marks this job as checking. Both writers have the same revision.
	if err = f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	job.Reason = string(SubscriptionChecking)
	if err = f.a.Store.ClaimScanJob(f.ctx, job, job.Cursor); !errors.Is(err, store.ErrStaleSubscription) {
		t.Fatal(err)
	}
	if next := f.check(t, true, f.now); len(next.Tasks) != singleItem || len(next.Pending) != previewTestMatches-singleItem {
		t.Fatal(next)
	}
}

func TestSubscriptionHistoryBatchSpace(t *testing.T) {
	for _, count := range []int{singleItem, sampleCount2} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			checkHistoryBatchSpace(t, count)
		})
	}
}

func checkHistoryBatchSpace(t *testing.T, count int) {
	t.Helper()
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	volume, err := downloader.DiskUsage(f.dir)
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	// Each file fits alone. No worker starts and no file data is written.
	f.assetSize = int64(volume.Available / sampleCount3 * sampleCount2)
	f.entries = []string{fileAppArm64Dmg}
	if count == singleItem {
		f.entries = append(f.entries, fileNewArmDmg)
	}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: count})
	f.update(t, b, HistoryApprove)
	b = f.runBatch(t)
	if b.Status != HistoryWaiting || b.Reason != SubscriptionPathError || len(f.a.Downloads.Tasks()) != singleItem ||
		b.Items[firstIndex].State != HistoryItemQueued || b.Items[secondIndex].State != HistoryItemApproved {
		t.Fatal(b.Status, b.Reason, b.Items)
	}
	if err = f.a.Downloads.Cancel(f.ctx, b.Items[firstIndex].TaskID); err != nil {
		t.Fatal(err)
	}
	f.batchTime = f.batchTime.Add(historyRetryDelay)
	if b = f.runBatch(t); b.Status != HistoryFinished || b.Items[secondIndex].State != HistoryItemQueued {
		t.Fatal(b.Status, b.Items)
	}
}

func TestSubscriptionChangeHistoryToCurrent(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.now = f.now.Add(-testHours10 * time.Hour)
	f.entries = nil
	f.s.Start, f.s.InitialReleaseID = StartHistory, sampleID1
	save := func() {
		var err error
		f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	save()
	f.check(t, true, f.now)
	f.s.Start = StartCurrent
	save()
	f.check(t, true, f.now)
	f.version = sampleRevision4
	f.s.MaxFiles++
	save()
	f.entries = []string{fileAppArm64Dmg}
	r := f.check(t, true, f.now)
	if len(r.Tasks) != singleItem || f.a.Downloads.Tasks()[firstIndex].Resource.ReleaseID != sampleID3 {
		t.Fatal(r, f.a.Downloads.Tasks())
	}
}

func TestSubscriptionHistoryRechecksAfterPause(t *testing.T) {
	for _, removed := range []bool{true, false} {
		f := subscriptionSetup(t, ModeLatest, StartFuture)
		f.entries = []string{fileAppArm64Dmg}
		b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
		b = f.update(t, b, HistoryApprove)
		paused := false
		f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			res, err := f.Do(req)
			if err != nil {
				return nil, err
			}
			if paused && removed && req.URL.Path == fmt.Sprintf(pathReposExampleClientReleasesD, f.version) {
				res.StatusCode = http.StatusNotFound
			}
			if strings.HasSuffix(req.URL.Path, previewTestAssets) {
				if req.URL.Query().Get(previewTestPage) == previewTestFirstPage {
					res.Header.Set(previewTestLink, previewTestAssetNext)
				} else if !paused {
					res.StatusCode = http.StatusTooManyRequests
				} else {
					res.Body.Close()
					res.Body = io.NopCloser(strings.NewReader(previewTestEmpty))
				}
			}
			return res, nil
		})
		if b = f.runBatch(t); b.Status != HistoryWaiting || b.Asset == nil || len(b.Asset.Assets) != singleItem {
			t.Fatal(b.Status, b.Reason)
		}
		b = f.update(t, b, HistoryPause)
		paused, f.changed = true, true
		f.update(t, b, HistoryResume)
		b = f.runBatch(t)
		want := HistoryItemChanged
		if removed {
			want = HistoryItemInaccessible
		}
		if b.Status != HistoryFinished || b.Items[firstIndex].State != want || len(f.a.Downloads.Tasks()) != emptyCount {
			t.Fatal(b.Status, b.Items)
		}
	}
}

func TestSubscriptionHistoryRechecksEarlierPages(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
	f.update(t, b, HistoryApprove)
	firstReads := emptyCount
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		res, err := f.Do(req)
		if err != nil || req.URL.Path != guardAssetPath {
			return res, err
		}
		page, err := strconv.Atoi(req.URL.Query().Get(previewTestPage))
		if err != nil {
			t.Fatal(err)
		}
		if page == releaseFirstPage {
			firstReads++
		} else {
			var assets []github.Asset
			if err = json.NewDecoder(res.Body).Decode(&assets); err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			a := &assets[firstIndex]
			a.ID += int64(page)
			a.Name = fmt.Sprintf(previewTestFile, page)
			a.URL = fmt.Sprintf(urlGithubComExampleClientReleasesDownloadSubscriptionScan, f.version, a.Name)
			data, err := json.Marshal(assets)
			if err != nil {
				t.Fatal(err)
			}
			res.Body = io.NopCloser(bytes.NewReader(data))
		}
		if page < historyRequestBudget {
			res.Header.Set(previewTestLink, fmt.Sprintf(recoveryNextAssets, page+pageStep))
		}
		return res, nil
	})
	if b = f.runBatch(t); b.Status != HistoryWaiting || b.Asset == nil || b.Asset.Next != historyRequestBudget {
		t.Fatal(b.Status, b.Reason, b.Asset)
	}
	f.changed = true
	for range historyRequestBudget {
		b = f.runBatch(t)
		if b.Status == HistoryFinished {
			break
		}
	}
	if b.Status != HistoryFinished || firstReads != wantCount2 || b.Items[firstIndex].State != HistoryItemChanged || len(f.a.Downloads.Tasks()) != emptyCount {
		t.Fatal(b.Status, firstReads, b.Items)
	}
}

func TestSubscriptionHistoryDiskFullRetainsApproval(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	f.assetSize = recoveryOversizedAsset
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
	f.update(t, b, HistoryApprove)
	b = f.runBatch(t)
	if b.Status != HistoryWaiting || b.Reason != SubscriptionPathError || b.Index != firstIndex || b.Items[firstIndex].State != HistoryItemApproved || len(f.a.Downloads.Tasks()) != emptyCount {
		t.Fatal(b.Status, b.Reason, b.Index, b.Items)
	}
	f.changed = true
	f.batchTime = f.batchTime.Add(historyRetryDelay)
	if b = f.runBatch(t); b.Items[firstIndex].State != HistoryItemChanged {
		t.Fatal(b.Status, b.Items)
	}
}

func TestSubscriptionLinkUsesCommittedState(t *testing.T) {
	states := map[store.DispatchState]string{store.DispatchCanceled: downloader.StateCanceled, store.DispatchCompleted: downloader.StateCompleted, store.DispatchFailed: downloader.StateFailed}
	for state, taskState := range states {
		f := subscriptionSetup(t, ModeLatest, StartFuture)
		c := store.Authorization{RepositoryID: sampleID42, Job: recurringID(sampleID42), Kind: sampleRecurring, Revision: f.s.Revision, RuleRevision: sampleRevision1, ReleaseID: sampleID1, AssetID: sampleID1, State: store.AuthorizationEligible, Fingerprint: sampleCandidate, Resource: []byte(sampleEmptyObject)}
		if err := f.a.Store.RecordCandidate(f.ctx, c); err != nil {
			t.Fatal(err)
		}
		task := downloader.Task{ID: sampleManual, State: taskState}
		if err := f.a.Store.SaveTerminalTask(f.ctx, task.ID, task, state); err != nil {
			t.Fatal(err)
		}
		// The caller observed a running task before the terminal write.
		if err := f.a.Store.CommitDispatch(f.ctx, c, sampleIntent, task.ID, store.DispatchLinked, nil); err != nil {
			t.Fatal(err)
		}
		got, err := f.a.Store.SubscriptionAsset(f.ctx, c.RepositoryID, c.ReleaseID, c.AssetID)
		if err != nil || got.State != state {
			t.Fatal(err, got)
		}
	}
}
