package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

type subscriptionFixture struct {
	batchTime time.Time
	a         *App
	dir       string
	s         Subscription
	ctx       context.Context
	now       time.Time
	version   int
	status    int
	latest    int
	count     int
	repoID    int
	missing   bool
	starter   int
	draftID   int64
	digest    string
	changed   bool
	entries   []string
	assetSize int64
	calls     int
}

func (f *subscriptionFixture) Do(req *http.Request) (*http.Response, error) {
	f.calls++
	if req.URL.Host == githubHost {
		data := make([]byte, bitUnit<<mibShift)
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(data)), Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data)), Request: req}, nil
	}
	var wire any
	status := http.StatusOK
	release := func(v int) github.Release {
		return github.Release{ID: int64(v), Tag: fmt.Sprintf(previewTestTag, v), PublishedAt: f.now.Add(time.Duration(v-singleIncrement) * time.Hour)}
	}
	switch req.URL.Path {
	case pathReposExampleClient:
		wire = map[string]any{sampleId: f.repoID, sampleFullName: sampleExampleClient, samplePrivate: false}
	case guardLatestPath:
		if f.status != noHTTPStatus {
			status = f.status
		}
		wire = release(f.latest)
	case previewTestList:
		rows := []github.Release{}
		for v := f.version; v >= wantCount1; v-- {
			rows = append(rows, release(v))
		}
		wire = rows
	default:
		var v int
		if _, err := fmt.Sscanf(req.URL.Path, pathReposExampleClientReleasesD, &v); err != nil {
			return nil, err
		}
		if !strings.HasSuffix(req.URL.Path, previewTestAssets) {
			r := release(v)
			if r.ID == f.draftID {
				r.Draft = true
				r.PublishedAt = time.Time{}
			}
			wire = r
			break
		}
		assets := []any{}
		for i, name := range f.entries {
			if f.missing && strings.Contains(name, sampleV7A) {
				continue
			}
			assets = append(assets, map[string]any{sampleId: v*sampleCount100 + i + indexStep, sampleName: name, sampleSize: max(f.assetSize, bitUnit<<mibShift), sampleState: sampleUploaded, sampleUpdatedAt: sample20261215T000000Z, sampleBrowserDownloadUrl: fmt.Sprintf(urlGithubComExampleClientReleasesDownloadSubscriptionScan, v, name)})
		}
		if f.starter == v {
			assets[firstIndex].(map[string]any)[sampleState] = sampleStarter
		}
		if f.digest != emptyString {
			assets[firstIndex].(map[string]any)[assetDigestKey] = f.digest
		}
		if f.changed {
			assets[firstIndex].(map[string]any)[sampleUpdatedAt] = sample20261216T010101Z
		}
		wire = assets
	}
	data, err := json.Marshal(wire)
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data)), Request: req}, err
}

// macOS temporary paths can start with /var, a symlink to /private/var.
// Resolve only the fixture root so links created inside it are still tested.
func subscriptionTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func subscriptionDraft(t *testing.T) *subscriptionFixture {
	t.Helper()
	f := &subscriptionFixture{dir: subscriptionTempDir(t), ctx: t.Context(), now: time.Now().UTC().Add(-time.Hour * testHours24), version: sampleRevision3, latest: sampleRevision3, repoID: sampleID42, entries: []string{fileAppArm64Dmg, fileAppAarch64Dmg, fileAppArm64DmgSha256, fileAppArm64V8AAPK, fileAppArmeabiV7AApk, fileAppV8ADebugApk}}
	a, err := Open(f.ctx, f.dir, true)
	f.batchTime = time.Now().UTC()
	if err != nil {
		t.Fatal(err)
	}
	f.a = a
	t.Cleanup(func() {
		if f.a == nil {
			return
		}
		if err := f.a.Close(); err != nil {
			t.Error(err)
		}
	})
	a.GitHub.HTTP = f
	a.Downloads, err = downloader.New(f.ctx, a.Store, f)
	if err != nil {
		t.Fatal(err)
	}
	id, err := a.Store.AddRepository(f.ctx, sampleExampleClient, sampleID42, sampleCount0, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.Subscription(f.ctx, id, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	s.Directory = filepath.Join(f.dir, sampleOut)
	f.s = s
	return f
}

func subscriptionSetup(t *testing.T, mode SubscriptionMode, start SubscriptionStart) *subscriptionFixture {
	t.Helper()
	f := subscriptionDraft(t)
	s := f.s
	s.Enabled = true
	s.Start = start
	s.Mode = mode
	var rules []assetmatch.Rule
	for _, k := range []string{sampleArm, sampleV8A, sampleV7A, sampleArm64} {
		ext := guardFormat
		if k == sampleArm {
			ext = sampleDmg
		}
		rules = append(rules, assetmatch.Rule{ID: k, Enabled: true, Extension: ext, Policy: assetmatch.All, Include: []string{k}, Exclude: []string{sampleDebug}})
	}
	var err error
	f.s, err = f.a.saveSubscription(f.ctx, s, rules, nil, f.now)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *subscriptionFixture) check(t *testing.T, manual bool, at time.Time) SubscriptionResult {
	t.Helper()
	var result SubscriptionResult
	err := f.a.CheckSubscriptions(f.ctx, f.s.EntryID, manual, SubscriptionRunner{Notify: func(r SubscriptionResult) { result = r }}, at)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSubscriptionEndToEnd(t *testing.T) {
	for _, mode := range []SubscriptionMode{ModeLatest, ModeAll} {
		t.Run(string(mode), func(t *testing.T) {
			f := subscriptionSetup(t, mode, StartFuture)
			now := f.now.Add(time.Hour * testHours5)
			result := f.check(t, true, now)
			n := sampleCount3
			if mode == ModeAll {
				n = sampleCount9
			}
			if len(result.Tasks) != n {
				t.Fatal(result, f.calls)
			}
			for _, id := range result.Tasks {
				if err := f.a.Downloads.PrepareQueued(f.ctx, id, nil)(); err != nil {
					t.Fatal(err)
				}
				if err := f.a.FinishDownload(f.ctx, id); err != nil {
					t.Fatal(err)
				}
			}
			for _, task := range f.a.Downloads.Tasks() {
				t.Log(task.Resource.Tag, filepath.Base(task.Path), task.State, task.Resource.Size)
				info, err := os.Stat(task.Path)
				if err != nil || info.Size() != bitUnit<<mibShift || task.Origin != sampleRecurring || task.SubscriptionIntentID == emptyString || mode == ModeLatest && task.Resource.ReleaseID != sampleID3 {
					t.Fatal(task, err)
				}
			}
			rows, err := f.a.Store.Library(f.ctx)
			if err != nil || len(rows) != singleItem || len(rows[firstIndex].History) != n {
				t.Fatal(rows, err)
			}
			if err = os.Remove(rows[firstIndex].History[firstIndex].Path); err != nil {
				t.Fatal(err)
			}
			if err = f.a.ClearCompleted(f.ctx); err != nil {
				t.Fatal(err)
			}
			if err = f.a.Close(); err != nil {
				t.Fatal(err)
			}
			f.a, err = Open(f.ctx, f.dir, true)
			if err != nil {
				t.Fatal(err)
			}
			f.a.GitHub.HTTP = f
			if result = f.check(t, true, now); len(result.Tasks) != emptyCount || len(f.a.Downloads.Tasks()) != emptyCount || result.Reason != SubscriptionHandled {
				t.Fatal(result)
			}
		})
	}
}

func TestSubscriptionActivation(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.latest = sampleRevision1
	f.status = http.StatusNotFound
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || r.Reason != sampleSubNoRelease {
		t.Fatal(r)
	}
	f.status = http.StatusInternalServerError
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || r.Reason != sampleSubUnavailable {
		t.Fatal(r)
	}
	f.status = noHTTPStatus
	f.latest = sampleRevision3
	if r := f.check(t, true, f.now); len(r.Tasks) != wantCount3 {
		t.Fatal(r)
	}
	f.latest = sampleRevision2
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || r.Reason != sampleSubRollback {
		t.Fatal(r)
	}
	f.repoID = sampleID43
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || r.Reason != sampleSubIdentity {
		t.Fatal(r)
	}
	f.repoID = sampleID42
	f.latest = sampleRevision3
	if _, err := f.a.Store.AddRepository(f.ctx, sampleExampleRenamed, sampleID42, sampleCount0, nil); err != nil {
		t.Fatal(err)
	}
	if cfg, e := f.a.Subscription(f.ctx, f.s.EntryID, sampleID42); e != nil || !cfg.Enabled {
		t.Fatal(cfg, e)
	}
	if err := f.a.Store.RemoveEntry(f.ctx, f.s.EntryID); err != nil {
		t.Fatal(err)
	}
	if r := f.check(t, true, f.now); r.EntryID != unsetID {
		t.Fatal(r)
	}
	if _, err := f.a.Store.AddRepository(f.ctx, sampleExampleClient, sampleID42, sampleCount0, nil); err != nil {
		t.Fatal(err)
	}
	if cfg, e := f.a.Subscription(f.ctx, f.s.EntryID, sampleID42); e != nil || cfg.Enabled || cfg.Revision <= f.s.Revision || !cfg.Activated.IsZero() {
		t.Fatal(cfg, e)
	}
}

func TestSubscriptionFirstRelease(t *testing.T) {
	for _, start := range []SubscriptionStart{StartCurrent, StartFuture} {
		f := subscriptionSetup(t, ModeLatest, start)
		f.now = f.now.Add(-testHours10 * time.Hour)
		r := f.check(t, true, f.now.Add(testHours24*time.Hour))
		if (len(r.Tasks) == wantCount3) != (start == StartCurrent) {
			t.Fatal(start, r)
		}
	}
}

func TestSubscriptionRecheck(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	f.missing = true
	if r := f.check(t, false, f.now); len(r.Tasks) != wantCount2 {
		t.Fatal(r)
	}
	f.missing = false
	if r := f.check(t, false, f.now.Add(testMinutes29*time.Minute)); r.EntryID != unsetID {
		t.Fatal(r)
	}
	if r := f.check(t, false, f.now.Add(testMinutes30*time.Minute)); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	if r := f.check(t, false, f.now.Add(time.Hour)); r.EntryID != unsetID {
		t.Fatal(r)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if err := f.a.Downloads.Cancel(f.ctx, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount {
		t.Fatal(r)
	}
}

func TestSubscriptionApprovalAndStaleConfig(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.s.MaxFiles = sampleCount2
	var err error
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || len(r.Pending) != wantCount3 || r.Reason != sampleSubLimitWait {
		t.Fatal(r)
	}
	if err = f.a.Store.RecordCandidate(f.ctx, store.Authorization{RepositoryID: sampleID42, Job: recurringID(sampleID42), Kind: sampleRecurring, Revision: sampleRevision1, ReleaseID: sampleID3, AssetID: sampleID1, Resource: []byte(sampleEmptyObject)}); !errors.Is(err, store.ErrStaleSubscription) {
		t.Fatal(err)
	}
	r := f.check(t, true, f.now)
	if err = f.a.ApproveSubscription(f.ctx, f.s, r, []int{sampleCount0}); err != nil {
		t.Fatal(err)
	}
	p := f.a.Preferences()
	p.Directory = subscriptionTempDir(t)
	if err = f.a.Save(f.ctx, p); err != nil {
		t.Fatal(err)
	}
	if r = f.check(t, true, f.now); len(r.Tasks) != singleItem || len(r.Pending) != wantCount2 {
		t.Fatal(r)
	}
	p.Directory = subscriptionTempDir(t)
	if err = f.a.Save(f.ctx, p); err != nil {
		t.Fatal(err)
	}
	if r = f.check(t, true, f.now); len(r.Tasks) != emptyCount || len(r.Pending) != wantCount2 {
		t.Fatal(r)
	}
	f.s.Directory = subscriptionTempDir(t)
	f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if r = f.check(t, true, f.now); len(r.Tasks) != emptyCount || len(r.Pending) != wantCount2 || !strings.HasPrefix(r.Pending[firstIndex].Directory, f.s.Directory) {
		t.Fatal(r)
	}
	if err = f.a.ApproveSubscription(f.ctx, f.s, r, []int{sampleCount0, sampleCount1}); err != nil {
		t.Fatal(err)
	}
	if r = f.check(t, true, f.now); len(r.Tasks) != wantCount2 || len(r.Pending) != emptyCount {
		t.Fatal(r)
	}
}

func TestSubscriptionPartialAdmission(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries[firstIndex] = fileInvalidArm64Dmg
	r := f.check(t, true, f.now)
	if len(r.Tasks) != wantCount2 || len(r.Failed) != singleItem || r.Failed[firstIndex] != wantCount301 {
		t.Fatal(r)
	}
	f.entries[firstIndex] = fileGoodArm64Dmg
	if r = f.check(t, true, f.now); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
}

func TestSubscriptionReplacement(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	r := f.check(t, true, f.now)
	for _, id := range r.Tasks {
		if err := f.a.Downloads.PrepareQueued(f.ctx, id, nil)(); err != nil {
			t.Fatal(err)
		}
		if err := f.a.FinishDownload(f.ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	var path string
	for _, task := range f.a.Downloads.Tasks() {
		if task.Resource.AssetID == sampleID301 {
			path = task.Path
		}
	}
	f.changed = true
	r = f.check(t, true, f.now)
	if len(r.Tasks) != emptyCount || len(r.Pending) != singleItem || r.Reason != sampleSubChanged {
		t.Fatal(r)
	}
	if err := f.a.ApproveSubscription(f.ctx, f.s, r, []int{sampleCount0}); err != nil {
		t.Fatal(err)
	}
	r = f.check(t, true, f.now)
	if len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if task.ID == r.Tasks[firstIndex] && task.Path == path {
			t.Fatal(path)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	f.s.Enabled = false
	if _, err := f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil); err != nil {
		t.Fatal(err)
	}
	if len(f.a.Downloads.Tasks()) != wantCount4 {
		t.Fatal(msgLostExistingTasks)
	}
}

func (f *subscriptionFixture) failAssets(release, status int) {
	path := fmt.Sprintf(pathReposExampleClientReleasesD, release) + previewTestAssets
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		res, err := f.Do(req)
		if err == nil && req.URL.Path == path {
			res.StatusCode = status
		}
		return res, err
	})
}

func TestSubscriptionArchiveRemovedRelease(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusGone} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := subscriptionSetup(t, ModeAll, StartFuture)
			f.entries = []string{fileAppArm64Dmg}
			f.failAssets(sampleRevision2, status)
			if r := f.check(t, true, f.now); len(r.Tasks) != wantCount2 {
				t.Fatal(r)
			}
			for _, task := range f.a.Downloads.Tasks() {
				if task.Resource.ReleaseID == sampleRevision2 {
					t.Fatal(task)
				}
			}
			f.version = sampleRevision4
			if r := f.check(t, true, f.now.Add(time.Hour)); len(r.Tasks) != singleItem {
				t.Fatal(r)
			}
		})
	}
}

func TestSubscriptionArchiveRemovedReleaseBudget(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = previewTestCount
	last := fmt.Sprintf(pathReposExampleClientReleasesD, f.version) + previewTestAssets
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		res, err := f.Do(req)
		if err == nil && strings.HasSuffix(req.URL.Path, previewTestAssets) && req.URL.Path != last {
			res.StatusCode = http.StatusGone
		}
		return res, err
	})
	if r := f.check(t, true, f.now); r.Reason != SubscriptionScanning || r.Remaining != singleItem {
		t.Fatal(r)
	}
	if r := f.check(t, true, f.now.Add(time.Minute)); len(r.Tasks) != wantCount3 {
		t.Fatal(r)
	}
}

func TestSubscriptionArchiveRetainsRateLimitedRelease(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.failAssets(sampleRevision2, http.StatusTooManyRequests)
	if r := f.check(t, true, f.now); r.Reason != SubscriptionCooldown || len(r.Tasks) != emptyCount || r.Remaining != wantCount2 {
		t.Fatal(r)
	}
	f.a.GitHub.HTTP = f
	now := time.Now().Add(time.Hour)
	first := f.check(t, true, now)
	if first.Reason != SubscriptionScanning || first.Remaining != wantCount2 || len(first.Tasks) != wantCount3 {
		t.Fatal(first)
	}
	if r := f.check(t, true, now.Add(time.Minute)); len(r.Tasks) != wantCount6 || len(f.a.Downloads.Tasks()) != wantCount9 {
		t.Fatal(first, r)
	}
}

type scanAccount struct {
	github.Account
}

func (scanAccount) Snapshot() auth.Snapshot {
	return auth.Snapshot{Generation: sampleRevision2}
}

type scanInterruption string

const (
	scanRestart       scanInterruption = "restart"
	scanAccountChange scanInterruption = "account"
	scanExpiry        scanInterruption = "expired"
)

func TestSubscriptionArchiveRevalidatesInterruptedPlans(t *testing.T) {
	for _, cause := range []scanInterruption{scanRestart, scanAccountChange, scanExpiry} {
		t.Run(string(cause), func(t *testing.T) {
			f := subscriptionSetup(t, ModeAll, StartFuture)
			f.version = previewTestCount
			f.entries = []string{fileAppArm64Dmg}
			if r := f.check(t, true, f.now); r.Reason != SubscriptionScanning || r.Remaining != singleItem || len(r.Tasks) != emptyCount {
				t.Fatal(r)
			}
			now := f.now.Add(time.Minute)
			switch cause {
			case scanRestart:
				if err := f.a.Close(); err != nil {
					t.Fatal(err)
				}
				a, err := Open(f.ctx, f.dir, true)
				if err != nil {
					t.Fatal(err)
				}
				f.a = a
				f.a.GitHub.HTTP = f
			case scanAccountChange:
				f.a.GitHub.Account = scanAccount{}
			case scanExpiry:
				now = now.Add(github.ReleasePreviewTTL)
			}
			f.entries = []string{fileNewArmDmg}
			// The remaining discovery page leaves room to verify one release.
			// Each subsequent check can verify two releases within the request cap.
			var r SubscriptionResult
			for _, left := range []int{wantCount4, wantCount2, emptyCount} {
				r = f.check(t, true, now)
				if r.Remaining != left || (r.Reason == SubscriptionScanning) != (left > emptyCount) {
					t.Fatal(left, r)
				}
				if left > emptyCount && len(f.a.Downloads.Tasks()) != emptyCount {
					t.Fatal(f.a.Downloads.Tasks())
				}
				now = now.Add(time.Minute)
			}
			// Only the last release was first discovered under the new name.
			tasks := f.a.Downloads.Tasks()
			if len(tasks) != singleItem || tasks[firstIndex].Resource.ReleaseID != previewTestCount || len(r.Unconfirmed()) != wantCount4 {
				t.Fatal(tasks, r)
			}
			for _, item := range r.Pending {
				if item.Reason != SubscriptionChanged || item.Asset.Name != fileNewArmDmg {
					t.Fatal(item)
				}
			}
			if err := f.a.ApproveSubscription(f.ctx, f.s, r, r.Unconfirmed()); err != nil {
				t.Fatal(err)
			}
			if r = f.finishArchive(t, now); len(r.Pending) != emptyCount || len(f.a.Downloads.Tasks()) != previewTestCount {
				t.Fatal(r)
			}
			for _, task := range f.a.Downloads.Tasks() {
				if !strings.HasSuffix(task.Resource.URL, slash+fileNewArmDmg) {
					t.Fatal(task)
				}
			}
		})
	}
}

func TestSubscriptionRollbackLateAsset(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	if r := f.check(t, true, f.now); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	f.latest = sampleRevision2
	f.entries = nil
	if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || len(r.Pending) != emptyCount {
		t.Fatal(r)
	}
	f.entries = []string{fileAppArm64Dmg}
	r := f.check(t, true, f.now)
	if r.Reason != SubscriptionRollback || len(r.Pending) != singleItem || len(r.Tasks) != emptyCount {
		t.Fatal(r)
	}
	if err := f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
		t.Fatal(err)
	}
	if r = f.check(t, true, f.now); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
	f.entries = append(f.entries, fileNewArmDmg)
	if r = f.check(t, true, f.now); len(r.Tasks) != singleItem {
		t.Fatal(r)
	}
}

func TestSubscriptionMixedLatestRefreshAfterFailure(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.s.Channel = ChannelAll
	var err error
	f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.failAssets(f.version, http.StatusServiceUnavailable)
	if r := f.check(t, true, f.now); r.Reason != SubscriptionUnavailable || len(r.Tasks) != emptyCount {
		t.Fatal(r)
	}
	f.version = sampleRevision4
	f.a.GitHub.HTTP = f
	if r := f.check(t, true, f.now.Add(time.Minute)); len(r.Tasks) != wantCount3 {
		t.Fatal(r)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if task.Resource.ReleaseID != sampleID4 {
			t.Fatal(task)
		}
	}
}

func TestSubscriptionDoesNotLinkLegacyURL(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	r := downloader.Resource{Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, Size: bitUnit << mibShift, URL: urlGithubComExampleClientReleasesDownload}
	f.loadPausedTask(t, r)
	if result := f.check(t, true, f.now); len(result.Tasks) != wantCount3 {
		t.Fatal(result)
	}
}

func (f *subscriptionFixture) loadPausedTask(t *testing.T, r downloader.Resource) {
	t.Helper()
	if err := f.a.Store.SaveTask(f.ctx, sampleManual, downloader.Task{ID: sampleManual, Resource: r, State: downloader.StatePaused, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var err error
	f.a.Downloads, err = downloader.New(f.ctx, f.a.Store, f)
	if err != nil {
		t.Fatal(err)
	}
}

func TestSubscriptionLinkPaused(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	r := downloader.Resource{Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, ReleaseID: sampleID3, AssetID: sampleID301, RepositoryID: sampleID42, Size: bitUnit << mibShift, URL: urlGithubComExampleClientReleasesDownload}
	f.loadPausedTask(t, r)
	result := f.check(t, true, f.now)
	if len(result.Tasks) != wantCount2 {
		t.Fatal(result)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if task.ID == sampleManual && task.State != downloader.StatePaused {
			t.Fatal(task)
		}
	}
}

func TestSubscriptionExistingQueueStatus(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	f.entries = []string{fileAppArm64Dmg}
	f.loadPausedTask(t, downloader.Resource{Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, ReleaseID: sampleID3, AssetID: sampleID301, RepositoryID: sampleID42, Size: bitUnit << mibShift, URL: urlGithubComExampleClientReleasesDownload})
	for range sampleCount2 {
		if r := f.check(t, true, f.now); len(r.Tasks) != emptyCount || r.Reason != SubscriptionInQueue {
			t.Fatal(r)
		}
	}
	f.entries = []string{fileAppArm64DmgSha256}
	if r := f.check(t, true, f.now); r.Reason != SubscriptionNoMatches {
		t.Fatal(r)
	}
}

const (
	fileAppAarch64Dmg                                         = "App-aarch64.dmg"
	fileAppArm64DmgSha256                                     = "App-arm64.dmg.sha256"
	fileAppArm64V8AAPK                                        = "App-arm64-v8a.APK"
	fileAppArmeabiV7AApk                                      = "App-armeabi-v7a.apk"
	fileAppV8ADebugApk                                        = "App-v8a-debug.apk"
	fileGoodArm64Dmg                                          = "good-arm64.dmg"
	fileInvalidArm64Dmg                                       = "invalid:arm64.dmg"
	msgLostExistingTasks                                      = "lost existing tasks"
	pathReposExampleClientReleasesD                           = "/repos/example/client/releases/%d"
	sample20261215T000000Z                                    = "2026-12-15T00:00:00Z"
	sample20261216T010101Z                                    = "2026-12-16T01:01:01Z"
	sampleArm                                                 = "arm"
	sampleBrowserDownloadUrl                                  = "browser_download_url"
	sampleDebug                                               = "debug"
	sampleExampleClient                                       = "example/client"
	sampleExampleRenamed                                      = "example/renamed"
	sampleFullName                                            = "full_name"
	sampleId                                                  = "id"
	sampleManual                                              = "manual"
	sampleName                                                = "name"
	sampleOut                                                 = "out"
	samplePrivate                                             = "private"
	sampleRevision2                                           = 2
	sampleSize                                                = "size"
	sampleState                                               = "state"
	sampleSubChanged                                          = "sub_changed"
	sampleSubIdentity                                         = "sub_identity"
	sampleSubLimitWait                                        = "sub_limit_wait"
	sampleSubRollback                                         = "sub_rollback"
	sampleSubUnavailable                                      = "sub_unavailable"
	sampleUpdatedAt                                           = "updated_at"
	sampleUploaded                                            = "uploaded"
	sampleStarter                                             = "starter"
	assetDigestKey                                            = "digest"
	sampleV7A                                                 = "v7a"
	sampleV8A                                                 = "v8a"
	singleIncrement                                           = 1
	urlGithubComExampleClientReleasesDownloadSubscriptionScan = "https://github.com/example/client/releases/download/v1.%d/%s"
)
