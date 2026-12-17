package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestSubscriptionPathAndQuota(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	r := github.Release{Owner: previewTestOwner, Repo: previewTestRepo, Tag: sampleV1A, ID: sampleID3, PublishedAt: f.now}
	base := f.s.Directory
	for _, layout := range []SubscriptionLayout{LayoutFlat, LayoutRepository, LayoutRepositoryRelease} {
		s := f.s
		s.Layout = layout
		dir, err := s.destination(emptyString, r)
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(base, dir)
		if err != nil || !filepath.IsLocal(rel) || layout == LayoutFlat && dir != base || layout == LayoutRepository && rel != filepath.Join(previewTestOwner, previewTestRepo) || layout == LayoutRepositoryRelease && filepath.Dir(rel) != filepath.Join(previewTestOwner, previewTestRepo) {
			t.Fatal(layout, dir, err)
		}
	}
	for _, tag := range []string{parentDir, sampleAB, sampleCOM1, sampleCON, sampleServer, pathAbsolute, sampleABSubscriptionPlan} {
		if !filepath.IsLocal(subPathPart(tag)) {
			t.Fatal(tag)
		}
	}
	if subPathPart(sampleAB) == subPathPart(sampleABSubscriptionPlan2) || subPathPart(sampleABC) == subPathPart(sampleAbc) {
		t.Fatal(msgPathCollision)
	}
	for i := range sampleCount10 {
		r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: fmt.Sprintf(fileV8ADApk, i), Size: sampleBytes512 << mibShift})
	}
	check := func(want SubscriptionReason) {
		t.Helper()
		p, e := f.s.previewPlan(f.ctx, f.a, r, base, jobRecurring)
		if e != nil || p.Reason != want {
			t.Fatal(p.Reason, e)
		}
	}
	check(SubscriptionNoReason)
	r.Assets[firstIndex].Size++
	check(SubscriptionLimitWait)
	r.Assets[firstIndex].Size--
	r.Assets = append(r.Assets, github.Asset{ID: sampleID11, Name: fileV8AExtraApk})
	check(SubscriptionLimitWait)
	if err := os.MkdirAll(base, directoryMode); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	link := filepath.Join(base, previewTestOwner)
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS != systemWindows {
			t.Fatal(err)
		}
		cmd := exec.Command(filePowershellExe, sampleNoProfile, sampleNonInteractive, sampleCommand, sampleSubscriptionPathAndQuotaErrorActionPreferenceStopNew)
		cmd.Env = append(os.Environ(), sampleGHDTESTLINK+link, sampleGHDTESTTARGET+target)
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatal(e, string(out))
		}
	}
	if _, err := f.s.destination(emptyString, r); err == nil {
		t.Fatal(msgAcceptedNonDirectoryOrLink)
	}
	if res := f.check(t, true, f.now); len(res.Tasks) != emptyCount || res.Reason != SubscriptionPathError {
		t.Fatal(res)
	}
}

func TestSubscriptionManualRace(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	r := downloader.Resource{Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, ReleaseID: sampleID3, AssetID: sampleID301, RepositoryID: sampleID42, Size: bitUnit << mibShift, URL: urlGithubComExampleClientReleasesDownload}
	var wg sync.WaitGroup
	var failure error
	wg.Go(func() {
		_, failure = f.a.Downloads.EnqueueBatch(f.ctx, f.dir, []downloader.Selection{{Resource: r, Name: fileAppArm64Dmg}})
	})
	f.check(t, true, f.now)
	wg.Wait()
	if failure != nil || len(f.a.Downloads.Tasks()) != wantCount3 {
		t.Fatal(f.a.Downloads.Tasks(), failure)
	}
	item, e := f.a.Store.SubscriptionAsset(f.ctx, sampleID42, sampleCount3, sampleCount301)
	if e != nil || item.TaskID == emptyString {
		t.Fatal(item, e)
	}
}

func TestManualAfterSubscriptionMetadataEdit(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	f.entries = []string{fileAppArm64Dmg}
	f.digest = beforeCollectionDigest
	if r := f.check(t, true, f.now); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	original := f.a.Downloads.Tasks()[firstIndex]
	edited := original.Resource
	edited.UpdatedAt = sample20261216T010101Z
	result, err := f.a.Downloads.EnqueueBatch(f.ctx, f.dir, []downloader.Selection{{Resource: edited, Name: fileAppArm64Dmg}})
	if err != nil || result.Skipped != singleItem || len(result.Added) != emptyCount {
		t.Fatal(result, err)
	}
	if tasks := f.a.Downloads.Tasks(); len(tasks) != singleItem || tasks[firstIndex] != original {
		t.Fatal(tasks)
	}
}

func TestSubscriptionFinalAdmission(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	ctx := context.Background()
	c := store.Authorization{RepositoryID: sampleID42, Job: recurringID(sampleID42), Kind: sampleRecurring, Revision: f.s.Revision, RuleRevision: sampleRevision1, ReleaseID: sampleID1, AssetID: sampleID1, State: store.AuthorizationEligible, Fingerprint: sampleCandidate, Resource: []byte(sampleEmptyObject)}
	if err := f.a.Store.RecordCandidate(ctx, c); err != nil {
		t.Fatal(err)
	}
	f.s.Enabled = false
	if _, err := f.a.SaveSubscription(ctx, f.s, f.s.Rules(), nil); err != nil {
		t.Fatal(err)
	}
	if err := f.a.Store.CommitDispatch(ctx, c, sampleIntent, sampleTask, store.DispatchLinked, map[string]any{}); !errors.Is(err, store.ErrStaleSubscription) {
		t.Fatal(err)
	}
	if tasks, e := f.a.Store.Tasks(ctx); e != nil || len(tasks) != emptyCount {
		t.Fatal(tasks, e)
	}
}

const replacementDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func TestSubscriptionCandidateContent(t *testing.T) {
	for _, resized := range []bool{false, true} {
		f := subscriptionSetup(t, ModeLatest, StartFuture)
		f.entries = []string{fileAppArm64Dmg}
		previous := github.Asset{ID: sampleID301, Name: fileAppArm64Dmg, Size: bitUnit << mibShift, Digest: beforeCollectionDigest, UpdatedAt: sample20261215T000000Z}
		data, err := json.Marshal(previous)
		if err != nil {
			t.Fatal(err)
		}
		c := store.Authorization{Job: recurringID(f.s.RepositoryID), Kind: sampleRecurring, RepositoryID: f.s.RepositoryID,
			ReleaseID: sampleID3, Tag: guardTag, AssetID: previous.ID, Resource: data, State: store.AuthorizationEligible,
			Revision: f.s.Revision, RuleRevision: sampleRevision1, Fingerprint: sampleCandidate}
		if err = f.a.Store.RecordCandidate(f.ctx, c); err != nil {
			t.Fatal(err)
		}
		if resized {
			f.digest, f.assetSize = previous.Digest, previous.Size+singleIncrement
		} else {
			f.digest = replacementDigest
		}
		r := f.check(t, true, f.now)
		if r.Reason != SubscriptionChanged || len(r.Pending) != singleItem || len(f.a.Downloads.Tasks()) != emptyCount {
			t.Fatal(resized, r)
		}
	}
}

func (f *subscriptionFixture) setQueueSlots(t *testing.T, count int, state string) {
	t.Helper()
	for i := range count {
		id := fmt.Sprint(i)
		if err := f.a.Store.SaveTask(f.ctx, id, downloader.Task{ID: id, Origin: sampleHistorical, State: state, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	f.a.Downloads, err = downloader.New(f.ctx, f.a.Store, f)
	if err != nil {
		t.Fatal(err)
	}
}

func retryAfterFullQueue(t *testing.T, names ...string) *subscriptionFixture {
	t.Helper()
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = names
	f.setQueueSlots(t, sampleCount50, downloader.StatePaused)
	result := f.check(t, true, f.now)
	if result.Reason != SubscriptionQueueFull || len(result.Tasks) != emptyCount || len(f.a.Downloads.Tasks()) != wantCount50 {
		t.Fatal(result)
	}
	// Release two queue slots before retrying the saved candidates.
	f.setQueueSlots(t, sampleCount2, downloader.StateFailed)
	return f
}

func TestSubscriptionQueueCap(t *testing.T) {
	f := retryAfterFullQueue(t, fileAppArm64Dmg, fileNewArmDmg)
	f.changed = true
	result := f.check(t, true, f.now.Add(time.Hour))
	if len(result.Tasks) != singleItem || len(result.Pending) != singleItem ||
		result.Pending[firstIndex].Asset.ID != sampleID301 || result.Pending[firstIndex].Reason != SubscriptionChanged {
		t.Fatal(result)
	}
	if err := f.a.ApproveSubscription(f.ctx, f.s, result, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	if result = f.check(t, true, f.now.Add(testHours2*time.Hour)); len(result.Tasks) != singleItem || len(result.Pending) != emptyCount {
		t.Fatal(result)
	}
}

func TestSubscriptionQueueReplacementID(t *testing.T) {
	f := retryAfterFullQueue(t, fileAppArm64Dmg)
	// The fixture assigns IDs by position. The replacement has a new ID
	// but the same name, size and timestamp as the blocked candidate.
	f.entries = []string{fileAppArm64DmgSha256, fileAppArm64Dmg}
	result := f.check(t, true, f.now.Add(time.Hour))
	if len(result.Tasks) != emptyCount || len(result.Pending) != singleItem ||
		result.Pending[firstIndex].Asset.ID == sampleID301 || result.Pending[firstIndex].Reason != SubscriptionChanged {
		t.Fatal(result)
	}
	if err := f.a.ApproveSubscription(f.ctx, f.s, result, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	if next := f.check(t, true, f.now.Add(testHours2*time.Hour)); len(next.Tasks) != singleItem || len(next.Pending) != emptyCount {
		t.Fatal(next)
	}
}

func TestSubscriptionPendingReplacementAfterPartialApproval(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg, fileNewArmDmg}
	f.s.MaxFiles = singleItem
	var err error
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := f.check(t, true, f.now)
	if len(r.Pending) != wantCount2 || r.Reason != SubscriptionLimitWait {
		t.Fatal(r)
	}
	if err = f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	r = f.check(t, true, f.now.Add(time.Hour))
	if len(r.Tasks) != singleItem || len(r.Pending) != singleItem || r.Pending[firstIndex].Asset.Name != fileNewArmDmg {
		t.Fatal(r)
	}
	oldID := r.Pending[firstIndex].Asset.ID
	// The fixture assigns IDs by position. Replace only the unapproved file.
	f.entries = []string{fileAppArm64Dmg, fileAppArm64DmgSha256, fileNewArmDmg}
	r = f.check(t, true, f.now.Add(testHours2*time.Hour))
	if len(r.Tasks) != emptyCount || len(r.Unconfirmed()) != singleItem || r.Pending[firstIndex].Asset.ID == oldID ||
		r.Pending[firstIndex].Reason != SubscriptionChanged {
		t.Fatal(r)
	}
	if err = f.a.ApproveSubscription(f.ctx, f.s, r, r.Unconfirmed()); err != nil {
		t.Fatal(err)
	}
	if next := f.check(t, true, f.now.Add(testHours3*time.Hour)); len(next.Tasks) != singleItem || len(next.Pending) != emptyCount {
		t.Fatal(next)
	}
}

func TestSubscriptionSupersededDirectory(t *testing.T) {
	f := retryAfterFullQueue(t, fileAppArm64Dmg)
	f.latest, f.version = sampleRevision4, sampleRevision4
	if r := f.check(t, true, f.now.Add(testHours4*time.Hour)); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	// Only the old release still needs a download. Its former subscription
	// destination must not compete with this explicit historical approval.
	f.s.Directory = filepath.Join(f.dir, sampleOther)
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: sampleCount2})
	if len(b.Items) != singleItem || b.Items[firstIndex].Planned.Resource.ReleaseID != sampleID3 {
		t.Fatal(b.Items)
	}
	f.update(t, b, HistoryApprove)
	b = f.runBatch(t)
	if b.Status != HistoryFinished || b.Items[firstIndex].State != HistoryItemQueued {
		t.Fatal(b.Status, b.Reason, b.Items)
	}
}

func TestSubscriptionOutOfRangeHeadReleasesDirectory(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	// Release one predates activation, while release three is in scope.
	f.now = f.now.Add(-time.Hour)
	at := f.now.Add(testHours4 * time.Hour)
	f.s.Directory = filepath.Join(f.dir, sampleOther)
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
	f.update(t, b, HistoryApprove)
	if r := f.check(t, true, at); r.Reason != SubscriptionDestinationConflict || len(r.Pending) != singleItem {
		t.Fatal(r)
	}
	f.latest = sampleID1
	if r := f.check(t, true, at.Add(time.Minute)); r.Reason != SubscriptionNoRelease || len(r.Tasks)+len(r.Pending) != emptyCount {
		t.Fatal(r)
	}
	b = f.runBatch(t)
	if b.Status != HistoryFinished || b.Items[firstIndex].State != HistoryItemQueued {
		t.Fatal(b.Status, b.Reason, b.Items)
	}
}

func pendingDirectoryConflict(t *testing.T) (*subscriptionFixture, HistoryBatch, SubscriptionResult) {
	t.Helper()
	f := retryAfterFullQueue(t, fileAppArm64Dmg)
	f.s.Directory = filepath.Join(f.dir, sampleOther)
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: singleItem})
	f.update(t, b, HistoryApprove)
	b = f.runBatch(t)
	if b.Status != HistoryConflict {
		t.Fatal(b.Status)
	}
	r := f.check(t, true, f.now.Add(time.Hour))
	if len(r.Tasks) != emptyCount || len(r.Pending) != singleItem || r.Pending[firstIndex].Reason != SubscriptionDestinationConflict {
		t.Fatal(r)
	}
	return f, b, r
}

func TestSubscriptionDirectoryApprovalAcrossRetries(t *testing.T) {
	for _, changed := range []bool{false, true} {
		f, _, r := pendingDirectoryConflict(t)
		dir := r.Pending[firstIndex].Directory
		if err := f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
			t.Fatal(err)
		}
		f.setQueueSlots(t, sampleCount2, downloader.StatePaused)
		at := f.now.Add(testHours2 * time.Hour)
		for range sampleCount2 {
			r = f.check(t, false, at)
			at = at.Add(scanBusyMinutes * time.Minute)
			job, err := f.a.Store.ScanJob(f.ctx, recurringID(f.s.RepositoryID))
			if err != nil || r.Reason != SubscriptionQueueFull || !job.RetryAt.Equal(at) || len(r.Unconfirmed()) != emptyCount {
				t.Fatal(err, job.RetryAt, r)
			}
		}
		f.changed = changed
		f.setQueueSlots(t, singleItem, downloader.StateFailed)
		r = f.check(t, false, at)
		if changed {
			if len(r.Tasks) != emptyCount || len(r.Unconfirmed()) != singleItem {
				t.Fatal(r)
			}
			continue
		}
		if len(r.Tasks) != singleItem || len(r.Pending) != emptyCount {
			t.Fatal(r)
		}
		found := false
		for _, task := range f.a.Downloads.Tasks() {
			if task.ID == r.Tasks[firstIndex] {
				found = filepath.Dir(task.Path) == dir
			}
		}
		if !found {
			t.Fatal(dir, r.Tasks)
		}
	}
}

func TestSubscriptionQueueHistoryConflict(t *testing.T) {
	f, b, _ := pendingDirectoryConflict(t)
	f.update(t, b, HistoryChoose)
	b = f.runBatch(t)
	item := b.Items[firstIndex]
	if b.Status != HistoryFinished || item.State != HistoryItemQueued {
		t.Fatal(b.Status, item)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if task.ID == item.TaskID {
			if filepath.Dir(task.Path) != item.Planned.Directory {
				t.Fatal(task.Path, item.Planned.Directory)
			}
			return
		}
	}
	t.Fatal(item.TaskID)
}

const (
	filePowershellExe             = "powershell.exe"
	fileV8ADApk                   = "v8a_%d.apk"
	fileV8AExtraApk               = "v8a-extra.apk"
	msgAcceptedNonDirectoryOrLink = "accepted non-directory or link"
	msgPathCollision              = "path collision"
	pathAbsolute                  = "/absolute"
	sampleAB                      = "a/b"
	sampleABC                     = "ABC"
	sampleABSubscriptionPlan      = "a*b"
	sampleABSubscriptionPlan2     = "a_b"
	sampleAbc                     = "abc"
	sampleCOM1                    = "COM1"
	sampleCON                     = "CON."
	sampleCandidate               = "candidate"
	sampleCommand                 = "-Command"
	sampleGHDTESTLINK             = "GHD_TEST_LINK="
	sampleGHDTESTTARGET           = "GHD_TEST_TARGET="
	sampleHistorical              = "historical"
	sampleIntent                  = "intent"

	sampleNoProfile                                            = "-NoProfile"
	sampleNonInteractive                                       = "-NonInteractive"
	sampleServer                                               = "\\server"
	sampleSubscriptionPathAndQuotaErrorActionPreferenceStopNew = "$ErrorActionPreference='Stop'; New-Item -ItemType Junction -Path $env:GHD_TEST_LINK -Target $env:GHD_TEST_TARGET"
	sampleTask                                                 = "task"
	sampleV1A                                                  = "v1/../a"
)
