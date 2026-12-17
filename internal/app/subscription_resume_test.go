package app

import (
	"bytes"
	"encoding/json"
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

func (f *subscriptionFixture) finishArchive(t *testing.T, now time.Time) SubscriptionResult {
	t.Helper()
	for range sampleCount10 {
		r := f.check(t, true, now)
		if r.Reason != SubscriptionScanning {
			return r
		}
		now = now.Add(time.Minute)
	}
	t.Fatal(msgArchiveNotFinished)
	return SubscriptionResult{}
}

const msgArchiveNotFinished = "archive did not finish within the request budget"

func TestSubscriptionArchiveWithdrawnBetweenChecks(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = sampleCount5
	f.entries = []string{fileAppArm64Dmg}
	now := f.now.Add(latestTestCheckDelay)
	if r := f.check(t, true, now); r.Remaining != singleItem || len(r.Tasks) != emptyCount {
		t.Fatal(r)
	}
	withdrawn := fmt.Sprintf(pathReposExampleClientReleasesD, sampleID1)
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		res, err := f.Do(req)
		if req.URL.Path == withdrawn || req.URL.Path == withdrawn+previewTestAssets {
			res.StatusCode = http.StatusNotFound
		}
		return res, err
	})
	f.finishArchive(t, now.Add(time.Minute))
	tasks := f.a.Downloads.Tasks()
	if len(tasks) != wantCount4 {
		t.Fatal(len(tasks))
	}
	for _, task := range tasks {
		if task.Resource.ReleaseID == sampleID1 {
			t.Fatal(task)
		}
	}
}

func TestSubscriptionArchiveRepublishedTag(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = sampleCount1
	f.entries = []string{fileAppArm64Dmg}
	if r := f.check(t, true, f.now); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	f.version = sampleCount2
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		res, err := f.Do(req)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		if req.URL.Path == previewTestList {
			var rows []github.Release
			if err = json.Unmarshal(data, &rows); err != nil {
				return nil, err
			}
			data, err = json.Marshal(rows[:singleItem])
		}
		oldTag, newTag := fmt.Sprintf(previewTestTag, sampleID1), fmt.Sprintf(previewTestTag, sampleID2)
		res.Body = io.NopCloser(strings.NewReader(strings.ReplaceAll(string(data), newTag, oldTag)))
		return res, err
	})
	now := f.now.Add(time.Hour)
	result := f.check(t, true, now)
	if len(result.Tasks) != emptyCount || len(result.Pending) != singleItem || result.Reason != SubscriptionRollback {
		t.Fatal(result)
	}
	if err := f.a.ApproveSubscription(f.ctx, f.s, result, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	if r := f.check(t, true, now); len(r.Tasks) != singleItem || len(r.Pending) != emptyCount {
		t.Fatal(r)
	}
}

func (f *subscriptionFixture) serveAssetPages(t *testing.T, count int, pages *[]int) {
	t.Helper()
	f.entries = []string{fileAppArm64Dmg}
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		res, err := f.Do(req)
		if err != nil || req.URL.Path != guardAssetPath {
			return res, err
		}
		pg, err := strconv.Atoi(req.URL.Query().Get(previewTestPage))
		if err != nil {
			t.Fatal(err)
		}
		*pages = append(*pages, pg)
		if pg > releaseFirstPage {
			var assets []github.Asset
			if err = json.NewDecoder(res.Body).Decode(&assets); err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			a := &assets[firstIndex]
			a.ID += int64(pg)
			a.Name = fmt.Sprintf(previewTestFile, pg)
			a.URL = fmt.Sprintf(urlGithubComExampleClientReleasesDownloadSubscriptionScan, f.version, a.Name)
			raw, err := json.Marshal(assets)
			if err != nil {
				t.Fatal(err)
			}
			res.Body = io.NopCloser(bytes.NewReader(raw))
		}
		if pg < count {
			res.Header.Set(previewTestLink, fmt.Sprintf(recoveryNextAssets, pg+pageStep))
		}
		return res, err
	})
}

func TestSubscriptionArchiveSplitRecheck(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartCurrent)
	now := f.now
	f.now = now.Add(-testHours10 * time.Hour)
	var pages []int
	f.serveAssetPages(t, sampleCount5, &pages)
	var result SubscriptionResult
	for i := range sampleCount10 {
		before := len(pages)
		result = f.check(t, true, now.Add(time.Duration(i)*time.Minute))
		if len(pages)-before > scanRequestBudget {
			t.Fatal(pages)
		}
		if result.Reason != SubscriptionScanning {
			break
		}
		// The second traversal is the pre-dispatch check. Its first page
		// changes before this traversal can finish.
		if len(pages) > sampleCount5 {
			f.changed = true
		}
	}
	if !f.changed || len(f.a.Downloads.Tasks()) != emptyCount || len(result.Unconfirmed()) != singleItem ||
		result.Pending[firstIndex].Reason != SubscriptionChanged || result.Pending[firstIndex].Asset.UpdatedAt != sample20261216T010101Z {
		t.Fatal(pages, result)
	}
	if err := f.a.ApproveSubscription(f.ctx, f.s, result, result.Unconfirmed()); err != nil {
		t.Fatal(err)
	}
	f.finishArchive(t, now.Add(time.Hour))
	tasks := f.a.Downloads.Tasks()
	if len(tasks) != singleItem || tasks[firstIndex].Resource.UpdatedAt != sample20261216T010101Z {
		t.Fatal(pages, tasks)
	}
}

func TestSubscriptionArchiveDispatchDrift(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = sampleCount5
	f.entries = []string{fileAppArm64Dmg, fileNewArmDmg}
	f.digest = beforeCollectionDigest
	now := f.now.Add(latestTestCheckDelay)
	if r := f.check(t, true, now); r.Remaining != singleItem {
		t.Fatal(r)
	}
	if r := f.check(t, true, now.Add(time.Minute)); len(r.Tasks) != wantCount2 || r.Remaining != wantCount4 {
		t.Fatal(r)
	}
	f.digest = replacementDigest
	f.entries = append(f.entries, fileMoreArmDmg)
	r := f.finishArchive(t, now.Add(time.Hour))
	// Each remaining release keeps one unchanged file and holds the
	// replacement and the newly discovered file for separate approval.
	if len(f.a.Downloads.Tasks()) != sampleCount6 || len(r.Unconfirmed()) != wantCount8 {
		t.Fatal(len(f.a.Downloads.Tasks()), len(r.Pending), r.Reason)
	}
	for _, item := range r.Pending {
		if item.Asset.Name == fileNewArmDmg || item.Reason != SubscriptionChanged {
			t.Fatal(item)
		}
	}
	if err := f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	f.finishArchive(t, now.Add(testHours2*time.Hour))
	approved := r.Pending[firstIndex]
	state, err := f.a.Store.SubscriptionAsset(f.ctx, f.s.RepositoryID, approved.Resource.ReleaseID, approved.Asset.ID)
	if err != nil || state.TaskID == emptyString {
		t.Fatal(state, err)
	}
}

func TestSubscriptionLatestAcrossQuotaWindows(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	var pages []int
	f.serveAssetPages(t, sampleCount4, &pages)
	for i := range sampleCount4 {
		before := len(pages)
		r := f.check(t, true, f.now.Add(time.Duration(i)*time.Hour))
		if len(pages)-before > scanRequestBudget-singleItem {
			t.Fatal(pages)
		}
		if r.Reason != SubscriptionScanning {
			break
		}
		f.changed = true
	}
	tasks := f.a.Downloads.Tasks()
	if len(tasks) != singleItem || tasks[firstIndex].Resource.UpdatedAt != sample20261216T010101Z {
		t.Fatal(pages, tasks)
	}
}

func TestSubscriptionArchiveNewReleaseOutsideFrozenBatch(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(strconv.FormatBool(legacy), func(t *testing.T) {
			checkFrozenArchive(t, legacy)
		})
	}
}

func checkFrozenArchive(t *testing.T, legacy bool) {
	t.Helper()
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = sampleCount4
	for i := range sampleCount5 {
		f.entries = append(f.entries, fmt.Sprintf(fileFileDArmDmg, i))
	}
	now := f.now.Add(testHours3*time.Hour + time.Minute)
	r := f.check(t, true, now)
	if len(r.Pending) != wantCount32 || r.Reason != SubscriptionBatchLimit {
		t.Fatal(r.Reason, len(r.Pending))
	}
	if legacy {
		job, err := f.a.Store.ScanJob(f.ctx, recurringID(f.s.RepositoryID))
		if err != nil {
			t.Fatal(err)
		}
		var cursor scanCursor
		if err = json.Unmarshal(job.Cursor, &cursor); err != nil {
			t.Fatal(err)
		}
		cursor.FrozenThrough = time.Time{}
		job.Cursor, err = json.Marshal(cursor)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.a.Store.SaveScanJob(f.ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	f.version = sampleCount5
	r = f.finishArchive(t, now.Add(time.Hour))
	tasks := f.a.Downloads.Tasks()
	if len(r.Pending) != wantCount32 || len(tasks) != wantCount8 {
		t.Fatal(len(tasks), len(r.Pending), r.Reason)
	}
	for _, task := range tasks {
		if task.Resource.ReleaseID != int64(f.version) {
			t.Fatal(task)
		}
	}
}

func TestSubscriptionCanceledBetweenPlanAndDispatch(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	f.entries = []string{fileAppArm64Dmg}
	src, err := f.a.GitHub.SubscriptionSource(f.ctx, previewTestOwner, previewTestRepo, f.s.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	r, err := src.Release(f.ctx, latestReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	scan := src.NewAssetScan(r, releaseListPageSize)
	if more, err := src.ReadAssets(f.ctx, &scan); err != nil || more {
		t.Fatal(more, err)
	}
	r.Assets = scan.Assets
	asset := r.Assets[firstIndex]
	task, err := f.a.Downloads.EnqueueIn(f.ctx, ReleaseResource(f.s.RepositoryID, r, asset), f.dir, asset.Name)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.s.previewPlan(f.ctx, f.a, r, f.dir, jobRecurring)
	if err != nil || len(plan.Items) != singleItem || plan.newFiles() != emptyCount || plan.Bytes != emptyBytes {
		t.Fatal(plan, err)
	}
	if err := f.a.Downloads.Cancel(f.ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	job := store.ScanJob{ID: recurringID(f.s.RepositoryID), RepositoryID: f.s.RepositoryID, Kind: string(jobRecurring), Revision: f.s.Revision}
	got, added, err := f.a.dispatch(f.ctx, job, f.s, f.a.Preferences(), true, src, plan.Items[firstIndex], false)
	if err != nil || added || got.ID != task.ID || got.State != downloader.StateCanceled {
		t.Fatal(got, added, err)
	}
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || len(f.a.Downloads.Tasks()) != singleItem {
		t.Fatal(r)
	}
}

func TestSubscriptionManualTaskOutsideLimits(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	f.s.MaxFiles = sampleCount2
	f.s.MaxBytes = sampleCount2 << mibShift
	var err error
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := downloader.Resource{Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, ReleaseID: sampleID3, AssetID: sampleID301, RepositoryID: sampleID42, Size: bitUnit << mibShift, URL: urlGithubComExampleClientReleasesDownload}
	f.loadPausedTask(t, r)
	result := f.check(t, true, f.now)
	if len(result.Tasks) != wantCount2 || len(result.Pending) != emptyCount {
		t.Fatal(len(result.Tasks), len(result.Pending), result.Reason)
	}
	linked, err := f.a.Store.SubscriptionAsset(f.ctx, r.RepositoryID, r.ReleaseID, r.AssetID)
	if err != nil || linked.TaskID != sampleManual {
		t.Fatal(linked, err)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if task.ID == sampleManual && task.State != downloader.StatePaused {
			t.Fatal(task)
		}
	}
}
