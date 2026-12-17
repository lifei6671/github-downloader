package app

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/store"
)

func (f *subscriptionFixture) history(t *testing.T, scope HistoryScope) HistoryBatch {
	t.Helper()
	b, err := f.a.CreateHistory(f.ctx, f.s, f.s.Rules(), scope)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *subscriptionFixture) update(t *testing.T, b HistoryBatch, action HistoryAction, ids ...int) HistoryBatch {
	t.Helper()
	if action == HistoryApprove && len(ids) == emptyCount {
		for i := range b.Items {
			ids = append(ids, i)
		}
	}
	b, err := f.a.UpdateHistory(f.ctx, b, action, ids)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *subscriptionFixture) runBatch(t *testing.T) HistoryBatch {
	t.Helper()
	f.batchTime = f.batchTime.Add(testMinutes2 * time.Minute)
	if err := f.a.RunHistoryJobs(f.ctx, SubscriptionRunner{}, f.batchTime); err != nil {
		t.Fatal(err)
	}
	b, err := f.a.History(f.ctx, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSubscriptionHistoryPreview(t *testing.T) {
	for _, kind := range []HistoryScopeKind{HistoryRecent, HistorySince, HistoryDates, HistoryEverything} {
		f := subscriptionSetup(t, ModeLatest, StartFuture)
		f.s.Enabled = false
		var err error
		f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
		if err != nil {
			t.Fatal(err)
		}
		b := f.history(t, HistoryScope{Kind: kind, Count: sampleCount2, ReleaseID: sampleID2, From: f.now, Until: f.now.Add(testHours2 * time.Hour)})
		n := sampleCount6
		if kind == HistoryEverything {
			n = sampleCount9
		}
		if b.Status != HistoryReady || len(b.Items) != n || b.Bytes != int64(n)<<mibShift || b.Index != n/sampleCount3 || len(f.a.Downloads.Tasks()) != emptyCount {
			t.Fatal(kind, b.Status, len(b.Items), b.Index)
		}
		if cfg, err := f.a.Subscription(f.ctx, f.s.EntryID, sampleID42); err != nil || cfg.Enabled || cfg.Revision != f.s.Revision {
			t.Fatal(cfg, err)
		}
	}
}

func TestSubscriptionHistoryWithdrawnDraft(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: sampleCount2})
	b = f.update(t, b, HistoryApprove)
	f.draftID = b.Releases[firstIndex].ID
	b = f.runBatch(t)
	if b.Status != HistoryFinished || len(b.Items) != sampleCount2 || len(f.a.Downloads.Tasks()) != singleItem {
		t.Fatal(b.Status, b.Reason, len(b.Items))
	}
	for _, item := range b.Items {
		want := HistoryItemQueued
		if item.Planned.Resource.ReleaseID == f.draftID {
			want = HistoryItemInaccessible
		}
		if item.State != want {
			t.Fatal(item)
		}
	}
}

func TestSubscriptionHistoryDefersPartialRelease(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: sampleCount3})
	f.update(t, b, HistoryApprove)
	f.starter = sampleID1
	for range sampleCount3 {
		b = f.runBatch(t)
		f.batchTime = f.batchTime.Add(historyRetryDelay)
	}
	if b.Status != HistoryWaiting || b.Reason != SubscriptionPartial || b.Items[firstIndex].State != HistoryItemApproved ||
		len(f.a.Downloads.Tasks()) != wantCount2 {
		t.Fatal(b.Status, b.Reason, b.Items)
	}
	f.starter = unsetID
	f.entries = append(f.entries, fileNewArmDmg)
	b = f.runBatch(t)
	if b.Status != HistoryFinished || b.Items[firstIndex].State != HistoryItemQueued || len(f.a.Downloads.Tasks()) != wantCount3 {
		t.Fatal(b.Status, b.Items)
	}
}

func TestSubscriptionHistoryFrozen(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.version = sampleRevision6
	b := f.history(t, HistoryScope{Kind: sampleEverything})
	if b.Status != HistoryPreview || b.Index != wantCount4 || len(b.Items) != wantCount12 {
		t.Fatal(b.Status, b.Index)
	}
	b = f.update(t, b, HistoryApprove)
	f.changed = true
	f.version++
	f.entries = append(f.entries, fileMoreArmDmg)
	for range sampleCount2 {
		b = f.runBatch(t)
	}
	if b.Status != HistoryFinished || len(f.a.Downloads.Tasks()) != wantCount8 {
		t.Fatal(b.Status, len(f.a.Downloads.Tasks()), b.Reason)
	}
	for _, item := range b.Items {
		if item.Planned.Resource.ReleaseID > sampleID4 || item.Planned.Asset.Name == fileMoreArmDmg || item.Planned.Asset.Name == fileAppArm64Dmg && item.State != HistoryItemChanged {
			t.Fatal(item)
		}
	}
}

func TestSubscriptionHistoryStandalone(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	p := f.a.Preferences()
	p.PauseSubscriptions = true
	p.Library.Auto = false
	if err := f.a.Save(f.ctx, p); err != nil {
		t.Fatal(err)
	}
	f.version = sampleRevision6
	b := f.history(t, HistoryScope{Kind: sampleEverything})
	b, err := f.a.PreviewHistory(f.ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.Status != HistoryReady || len(b.Items) != wantCount18 {
		t.Fatal(b.Status, len(b.Items))
	}
	b = f.update(t, b, HistoryApprove)
	b = f.runBatch(t)
	if len(f.a.Downloads.Tasks()) != wantCount6 {
		t.Fatal(b.Status, b.Reason, len(f.a.Downloads.Tasks()))
	}
	b = f.update(t, b, HistoryPause)
	if err = f.a.Close(); err != nil {
		t.Fatal(err)
	}
	f.a, err = Open(f.ctx, f.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	f.a.GitHub.HTTP = f
	if b = f.runBatch(t); b.Status != HistoryPaused || len(f.a.Downloads.Tasks()) != wantCount6 {
		t.Fatal(b.Status)
	}
	b = f.update(t, b, HistoryResume)
	b = f.runBatch(t)
	if len(f.a.Downloads.Tasks()) != wantCount12 {
		t.Fatal(b.Status, b.Reason, len(f.a.Downloads.Tasks()))
	}
	b = f.update(t, b, HistoryStop)
	b = f.runBatch(t)
	if len(f.a.Downloads.Tasks()) != wantCount12 || b.Status != HistoryStopped {
		t.Fatal(b.Status)
	}
	for i, item := range b.Items {
		if (item.TaskID != emptyString) != (i < wantCount12) {
			t.Fatal(i, item)
		}
	}
	if cfg, err := f.a.Subscription(f.ctx, f.s.EntryID, sampleID42); err != nil || cfg.Revision != f.s.Revision || !cfg.Enabled {
		t.Fatal(cfg, err)
	}
}

func TestSubscriptionHistoryOverlap(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		f := subscriptionSetup(t, ModeLatest, StartFuture)
		if conflict {
			f.s.Directory = filepath.Join(f.dir, sampleOther)
		}
		b := f.history(t, HistoryScope{Kind: sampleRecent, Count: sampleCount1})
		b = f.update(t, b, HistoryApprove)
		r := f.check(t, true, f.now)
		if conflict {
			if len(r.Tasks) != emptyCount || len(r.Pending) != wantCount3 || r.Reason != SubscriptionDestinationConflict {
				t.Fatal(r)
			}
			b = f.runBatch(t)
			if b.Status != HistoryConflict {
				t.Fatal(b.Status)
			}
			f.update(t, b, HistoryStop)
			if err := f.a.ApproveSubscription(f.ctx, f.s, r, []int{sampleCount0, sampleCount1, sampleCount2}); err != nil {
				t.Fatal(err)
			}
			r = f.check(t, true, f.now)
		} else {
			b = f.runBatch(t)
			for _, i := range b.Items {
				if !slices.Contains(r.Tasks, i.TaskID) || i.State != HistoryItemLinked {
					t.Fatal(i)
				}
			}
		}
		if len(r.Tasks) != wantCount3 || len(f.a.Downloads.Tasks()) != wantCount3 {
			t.Fatal(r)
		}
		for _, id := range r.Tasks {
			if err := f.a.Downloads.Cancel(f.ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if r = f.check(t, true, f.now); len(r.Tasks) != emptyCount {
			t.Fatal(r)
		}
		b = f.history(t, HistoryScope{Kind: sampleRecent, Count: sampleCount1})
		if len(b.Items) != wantCount3 || b.Items[firstIndex].Planned.Reason != SubscriptionRedownload {
			t.Fatal(b.Status, len(b.Items))
		}
		f.update(t, b, HistoryApprove, sampleCount0)
		b = f.runBatch(t)
		if b.Items[firstIndex].State != HistoryItemQueued || len(f.a.Downloads.Tasks()) != wantCount4 {
			t.Fatal(b.Items[firstIndex], len(f.a.Downloads.Tasks()))
		}
	}
}

func TestSubscriptionHistoryQueue(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	for i := range sampleCount49 {
		id := string(rune(sampleA + i))
		if err := f.a.Store.SaveTask(f.ctx, id, downloader.Task{ID: id, Origin: string(jobHistorical), State: downloader.StatePaused, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	f.a.Downloads, err = downloader.New(f.ctx, f.a.Store, f)
	if err != nil {
		t.Fatal(err)
	}
	b := f.history(t, HistoryScope{Kind: sampleRecent, Count: sampleCount1})
	b = f.update(t, b, HistoryApprove)
	if b = f.runBatch(t); b.Reason != SubscriptionQueueFull || len(f.a.Downloads.Tasks()) != wantCount50 {
		t.Fatal(b.Reason)
	}
	if err = f.a.Downloads.Cancel(f.ctx, b.Items[firstIndex].TaskID); err != nil {
		t.Fatal(err)
	}
	if b = f.runBatch(t); b.Reason != SubscriptionQueueFull || len(f.a.Downloads.Tasks()) != wantCount51 {
		t.Fatal(b.Reason)
	}
	f.update(t, b, HistoryStop)
	if _, err = f.a.UpdateHistory(f.ctx, b, HistoryPause, nil); !errors.Is(err, store.ErrStaleSubscription) {
		t.Fatal(err)
	}
}

func TestSubscriptionHistoryResults(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = append(f.entries, fileInvalidArmDmg, fileSkipArmDmg)
	b := f.history(t, HistoryScope{Kind: sampleRecent, Count: sampleCount1})
	var ids []int
	for i, item := range b.Items {
		if item.Planned.Asset.Name != fileSkipArmDmg {
			ids = append(ids, i)
		}
	}
	b = f.update(t, b, HistoryApprove, ids...)
	f.missing = true
	b = f.runBatch(t)
	for _, task := range f.a.Downloads.Tasks() {
		if err := f.a.Downloads.PrepareQueued(f.ctx, task.ID, nil)(); err != nil {
			t.Fatal(err)
		}
		if err := f.a.FinishDownload(f.ctx, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	b, err := f.a.History(f.ctx, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[HistoryItemState]int{}
	for _, item := range b.Items {
		counts[item.State]++
	}
	if len(b.Items) != wantCount5 || counts[HistoryItemCompleted] != wantCount2 || counts[HistoryItemFailed] != wantCount1 || counts[HistoryItemSkipped] != wantCount1 || counts[HistoryItemInaccessible] != wantCount1 {
		t.Fatal(counts)
	}
	t.Log(counts)
	b = f.history(t, HistoryScope{Kind: sampleRecent, Count: sampleCount1})
	if b.Handled != wantCount2 {
		t.Fatal(b.Handled)
	}
	f.update(t, b, HistoryApprove)
	f.repoID++
	if b = f.runBatch(t); b.Reason != SubscriptionInaccessible || len(f.a.Downloads.Tasks()) != wantCount2 {
		t.Fatal(b.Reason)
	}
}

func TestSubscriptionHistoryRevokeBoth(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	b := f.history(t, HistoryScope{Kind: sampleRecent, Count: sampleCount1})
	b = f.update(t, b, HistoryApprove)
	f.s.Enabled = false
	if _, err := f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil); err != nil {
		t.Fatal(err)
	}
	f.update(t, b, HistoryStop)
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount {
		t.Fatal(r)
	}
	f.runBatch(t)
	if len(f.a.Downloads.Tasks()) != emptyCount {
		t.Fatal(msgRevokedPlansCreatedTasks)
	}
}

const (
	fileInvalidArmDmg           = "invalid:arm.dmg"
	fileMoreArmDmg              = "more-arm.dmg"
	fileSkipArmDmg              = "skip-arm.dmg"
	msgRevokedPlansCreatedTasks = "revoked plans created tasks"
	sampleA                     = 'A'
	sampleEverything            = "everything"
	sampleOther                 = "other"
	sampleRecent                = "recent"
	sampleRevision6             = 6
)
