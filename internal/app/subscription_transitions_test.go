package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

func interruptAfterReleasePage(t *testing.T, mode SubscriptionMode) *subscriptionFixture {
	t.Helper()
	f := subscriptionSetup(t, mode, StartFuture)
	f.s.Channel = ChannelAll
	var err error
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	src, err := f.a.GitHub.SubscriptionSource(f.ctx, previewTestOwner, previewTestRepo, f.s.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	c := scanCursor{Preview: true, StartMode: f.s.Start}
	c.ScopeKey = f.s.scanScope(f.a.Preferences())
	c.resume(src, f.a.scanSession, f.s.Mode)
	job := store.ScanJob{ID: recurringID(f.s.RepositoryID), RepositoryID: f.s.RepositoryID, Revision: f.s.Revision, Kind: string(jobRecurring), Status: scanStatusScanning}
	budget := scanRequestBudget
	// Interrupt after the page commit but before discovery sets Selected.
	_, err = c.discover(f.ctx, src, f.s, &budget, func(rows []github.Release) error {
		job.Cursor, err = json.Marshal(c)
		if err != nil {
			return err
		}
		if err = f.a.saveReleasePage(f.ctx, job, rows); err != nil {
			return err
		}
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) || len(c.Selected) != emptyCount || len(c.Page.Rows) != f.version {
		t.Fatal(err, c)
	}
	return f
}

func TestSubscriptionArchivePageCheckpoint(t *testing.T) {
	f := interruptAfterReleasePage(t, ModeAll)
	// A maintainer can still list the assets of a release returned to draft.
	f.draftID = int64(f.version)
	f.version--
	f.finishArchive(t, f.now.Add(latestTestCheckDelay))
	tasks := f.a.Downloads.Tasks()
	if len(tasks) != f.version*previewTestMatches {
		t.Fatal(len(tasks))
	}
	for _, task := range tasks {
		if task.Resource.ReleaseID == f.draftID {
			t.Fatal(task.Resource)
		}
	}
}

func TestSubscriptionMixedCheckpoint(t *testing.T) {
	f := interruptAfterReleasePage(t, ModeLatest)
	f.version++
	r := f.check(t, true, f.now.Add(testHours4*time.Hour))
	if len(r.Tasks) != previewTestMatches {
		t.Fatal(r)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if task.Resource.ReleaseID != int64(f.version) {
			t.Fatal(task.Resource.ReleaseID)
		}
	}
}

func TestSubscriptionPauseBetweenRepositories(t *testing.T) {
	f := subscriptionSchedulerFixture(t, sampleCount2)
	f.entries = nil
	otherCalls, checks := emptyCount, emptyCount
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if strings.HasPrefix(req.URL.Path, pathReposExampleClient) {
			return f.Do(req)
		}
		otherCalls++
		return schedulerRepositoryResponse(req)
	})
	runner := SubscriptionRunner{Notify: func(r SubscriptionResult) {
		checks++
		p := f.a.Preferences()
		p.PauseSubscriptions = true
		if err := f.a.Save(f.ctx, p); err != nil {
			t.Fatal(err)
		}
	}}
	if err := f.a.CheckSubscriptions(f.ctx, unsetID, true, runner, f.now); err != nil {
		t.Fatal(err)
	}
	_, err := f.a.Store.ScanJob(f.ctx, recurringID(f.s.RepositoryID+singleIncrement))
	if checks != singleItem || otherCalls != emptyCount || !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(checks, otherCalls, err)
	}
}

func TestSubscriptionRetryLink(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
	f.update(t, b, HistoryApprove)
	b = f.runBatch(t)
	id := b.Items[firstIndex].TaskID
	var duringRetry store.AssetState
	retry := false
	engine, err := downloader.New(f.ctx, f.a.Store, fakeAPI(func(req *http.Request) (*http.Response, error) {
		if !retry {
			return nil, os.ErrPermission
		}
		var readErr error
		duringRetry, readErr = f.a.Store.SubscriptionAsset(f.ctx, f.s.RepositoryID, sampleID3, sampleID301)
		if readErr != nil {
			return nil, readErr
		}
		go f.a.Downloads.Stop(id)
		<-req.Context().Done()
		return nil, req.Context().Err()
	}))
	if err != nil {
		t.Fatal(err)
	}
	f.a.Downloads = engine
	if err = engine.RunQueued(f.ctx, id, nil); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if b, err = f.a.History(f.ctx, f.s.RepositoryID); err != nil || b.Items[firstIndex].State != HistoryItemFailed {
		t.Fatal(err, b.Items)
	}
	retry = true
	if err = engine.RunQueued(f.ctx, id, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = f.a.Close(); err != nil {
		t.Fatal(err)
	}
	f.a, err = Open(f.ctx, f.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err = f.a.History(f.ctx, f.s.RepositoryID)
	tasks := f.a.Downloads.Tasks()
	if err != nil || duringRetry.State != store.DispatchLinked || duringRetry.TaskID != id ||
		len(tasks) != singleItem || tasks[firstIndex].State != downloader.StatePaused || tasks[firstIndex].ResumeOnStartup ||
		b.Items[firstIndex].State != HistoryItemQueued || b.Items[firstIndex].TaskID != id {
		t.Fatal(err, duringRetry.State, b.Items, tasks)
	}
}

func TestHistoryRespectsManualCancellation(t *testing.T) {
	for _, beforePreview := range []bool{true, false} {
		f := subscriptionSetup(t, ModeLatest, StartCurrent)
		f.entries = []string{fileAppArm64Dmg}
		scope := HistoryScope{Kind: HistoryRecent, Count: singleItem}
		var b HistoryBatch
		if !beforePreview {
			b = f.history(t, scope)
		}
		r, err := f.a.RuleRelease(f.ctx, f.s, github.Release{ID: sampleID3, Tag: guardTag, Owner: previewTestOwner, Repo: previewTestRepo})
		if err != nil {
			t.Fatal(err)
		}
		asset := r.Assets[firstIndex]
		item := downloader.Selection{Resource: ReleaseResource(f.s.RepositoryID, r, asset), Name: asset.Name}
		result, err := f.a.Downloads.EnqueueBatch(f.ctx, f.dir, []downloader.Selection{item})
		if err != nil || len(result.Added) != singleItem {
			t.Fatal(err, result)
		}
		id := result.Added[firstIndex].ID
		if beforePreview {
			b = f.history(t, scope)
		}
		f.update(t, b, HistoryApprove)
		if err = f.a.Downloads.Cancel(f.ctx, id); err != nil {
			t.Fatal(err)
		}
		b = f.runBatch(t)
		if b.Status != HistoryFinished || b.Items[firstIndex].State != HistoryItemCanceled ||
			b.Items[firstIndex].TaskID != id || len(f.a.Downloads.Tasks()) != singleItem {
			t.Fatal(beforePreview, b.Status, b.Items, f.a.Downloads.Tasks())
		}
	}
}

func TestSubscriptionCanceledReplacement(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	r := f.check(t, true, f.now)
	if err := f.a.Downloads.Cancel(f.ctx, r.Tasks[firstIndex]); err != nil {
		t.Fatal(err)
	}
	f.changed = true
	if err := f.a.GitHub.InvalidateReleasePreview(f.ctx, previewTestOwner, previewTestRepo); err != nil {
		t.Fatal(err)
	}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
	if len(b.Items) != singleItem || b.Items[firstIndex].Planned.Reason == SubscriptionNoReason ||
		b.Items[firstIndex].Planned.Asset.UpdatedAt != sample20261216T010101Z {
		t.Fatal(b.Items)
	}
	f.update(t, b, HistoryApprove)
	b = f.runBatch(t)
	if b.Items[firstIndex].State != HistoryItemQueued || b.Items[firstIndex].TaskID == r.Tasks[firstIndex] ||
		len(f.a.Downloads.Tasks()) != sampleCount2 {
		t.Fatal(b.Items)
	}
}

func TestSubscriptionRedownloadNewCancellation(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	r := f.check(t, true, f.now)
	if err := f.a.Downloads.Cancel(f.ctx, r.Tasks[firstIndex]); err != nil {
		t.Fatal(err)
	}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
	f.update(t, b, HistoryApprove)
	// Another approval replaces the canceled task before this batch runs.
	f.changed = true
	r = f.check(t, true, f.now)
	if err := f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	r = f.check(t, true, f.now)
	if len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	if err := f.a.Downloads.Cancel(f.ctx, r.Tasks[firstIndex]); err != nil {
		t.Fatal(err)
	}
	f.changed = false
	b = f.runBatch(t)
	if b.Items[firstIndex].State != HistoryItemCanceled || b.Items[firstIndex].TaskID != r.Tasks[firstIndex] ||
		len(f.a.Downloads.Tasks()) != sampleCount2 {
		t.Fatal(b.Items)
	}
}
