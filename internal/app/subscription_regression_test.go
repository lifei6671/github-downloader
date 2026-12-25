package app

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

func TestSubscriptionArchivePartialRelease(t *testing.T) {
	for _, duringRecheck := range []bool{false, true} {
		t.Run(strconv.FormatBool(duringRecheck), func(t *testing.T) {
			f := subscriptionSetup(t, ModeAll, StartFuture)
			now := f.now.Add(testHours5 * time.Hour)
			if duringRecheck {
				f.version = sampleCount5
				if r := f.check(t, true, now); r.Reason != SubscriptionScanning || r.Remaining != singleItem {
					t.Fatal(r)
				}
				now = now.Add(time.Minute)
			}
			f.starter = sampleID1
			f.finishArchive(t, now)
			tasks := f.a.Downloads.Tasks()
			if len(tasks) != (f.version-singleItem)*previewTestMatches {
				t.Fatal(len(tasks))
			}
			for _, task := range tasks {
				if task.Resource.ReleaseID == sampleID1 {
					t.Fatal(task)
				}
			}
			f.version++
			now = now.Add(testMinutes30 * time.Minute)
			if r := f.check(t, false, now); len(r.Tasks) != previewTestMatches || len(f.a.Downloads.Tasks()) != (f.version-singleItem)*previewTestMatches {
				t.Fatal(r)
			}
			f.starter = unsetID
			f.finishArchive(t, now.Add(time.Hour))
			if got := len(f.a.Downloads.Tasks()); got != f.version*previewTestMatches {
				t.Fatal(got)
			}
		})
	}
}

func TestSubscriptionPartialPreservesApprovalScope(t *testing.T) {
	for _, dispatchBeforeUpload := range []bool{false, true} {
		t.Run(strconv.FormatBool(dispatchBeforeUpload), func(t *testing.T) {
			f := subscriptionSetup(t, ModeAll, StartFuture)
			f.version = singleItem
			// The fixture marks the first (unmatched) file as uploading.
			f.entries = []string{fileAppArm64DmgSha256, fileAppArm64Dmg, fileNewArmDmg}
			f.s.MaxFiles = singleItem
			var err error
			f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
			if err != nil {
				t.Fatal(err)
			}
			now := f.now.Add(time.Hour)
			r := f.check(t, true, now)
			if len(r.Pending) != sampleCount2 || r.Reason != SubscriptionLimitWait {
				t.Fatal(r)
			}
			held := r.Pending[secondIndex].Asset.ID
			if err = f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
				t.Fatal(err)
			}
			if dispatchBeforeUpload {
				r = f.check(t, true, now)
				if len(r.Tasks) != singleItem || len(r.Unconfirmed()) != singleItem {
					t.Fatal(r)
				}
			}
			f.starter = sampleID1
			r = f.check(t, true, now)
			if len(r.Tasks) != emptyCount || len(r.Unconfirmed()) != singleItem {
				t.Fatal(r)
			}
			job, err := f.a.Store.ScanJob(f.ctx, recurringID(f.s.RepositoryID))
			if err != nil || !job.RetryAt.After(now) {
				t.Fatal(err, job.RetryAt)
			}
			f.starter = unsetID
			r = f.check(t, false, job.RetryAt)
			pending := r.Unconfirmed()
			if len(f.a.Downloads.Tasks()) != singleItem || len(pending) != singleItem ||
				r.Pending[pending[firstIndex]].Asset.ID != held {
				t.Fatal(r, len(f.a.Downloads.Tasks()))
			}
			if err = f.a.ApproveSubscription(f.ctx, f.s, r, pending); err != nil {
				t.Fatal(err)
			}
			if next := f.check(t, true, job.RetryAt); len(next.Tasks) != singleItem || len(next.Pending) != emptyCount {
				t.Fatal(next)
			}
		})
	}
}

func TestSubscriptionArchivePartialBatchLimit(t *testing.T) {
	f := subscriptionSetup(t, ModeAll, StartFuture)
	f.version = sampleCount5
	f.starter = sampleID1
	for i := range sampleCount5 {
		f.entries = append(f.entries, fmt.Sprintf(fileFileDArmDmg, i))
	}
	r := f.finishArchive(t, f.now.Add(testHours5*time.Hour))
	if r.Reason != SubscriptionBatchLimit || len(r.Pending) != wantCount32 || len(f.a.Downloads.Tasks()) != emptyCount {
		t.Fatal(r.Reason, len(r.Pending))
	}
}

const (
	beforeCollectionHash   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	beforeCollectionDigest = "sha256:" + beforeCollectionHash
)

func TestSubscriptionBeforeCollection(t *testing.T) {
	for _, digest := range []string{emptyString, beforeCollectionDigest} {
		f := subscriptionSetup(t, ModeLatest, StartCurrent)
		f.entries = []string{fileAppArm64Dmg}
		f.digest = digest
		asset := github.Asset{ID: sampleID301, Name: fileAppArm64Dmg, Size: bitUnit << mibShift, URL: fmt.Sprintf(urlGithubComExampleClientReleasesDownloadSubscriptionScan, f.latest, fileAppArm64Dmg), Digest: digest, UpdatedAt: sample20261215T000000Z}
		release := github.Release{ID: sampleID3, Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, Provider: sourceOfficialAPI}
		unbound := ReleaseResource(unsetID, release, asset)
		f.loadPausedTask(t, unbound)
		r := f.check(t, true, f.now)
		tasks := f.a.Downloads.Tasks()
		if len(r.Tasks) != emptyCount || len(tasks) != singleItem || tasks[firstIndex].State != downloader.StatePaused || tasks[firstIndex].Resource != unbound {
			t.Fatal(r, len(tasks))
		}
		linked, err := f.a.Store.SubscriptionAsset(f.ctx, f.s.RepositoryID, release.ID, asset.ID)
		if err != nil || linked.TaskID != sampleManual {
			t.Fatal(linked, err)
		}
		bound := ReleaseResource(f.s.RepositoryID, release, asset)
		otherURL, otherSize, noRelease, noVersion := bound, bound, bound, bound
		otherURL.URL += fileTestApk
		otherSize.Size++
		noRelease.ReleaseID = unsetID
		if digest == emptyString {
			noVersion.UpdatedAt = emptyString
		} else {
			noVersion.SHA256 = emptyString
		}
		for _, other := range []downloader.Resource{otherURL, otherSize, noRelease, noVersion} {
			if id := f.a.Downloads.SubscriptionTaskID(other); id != emptyString {
				t.Fatal(id, other)
			}
		}
	}
}

func TestSubscriptionManualDigestConflict(t *testing.T) {
	for _, paused := range []bool{true, false} {
		f := subscriptionSetup(t, ModeLatest, StartCurrent)
		f.entries = []string{fileAppArm64Dmg}
		f.digest = beforeCollectionDigest
		asset := github.Asset{ID: sampleID301, Name: fileAppArm64Dmg, Size: bitUnit << mibShift,
			URL:       fmt.Sprintf(urlGithubComExampleClientReleasesDownloadSubscriptionScan, f.latest, fileAppArm64Dmg),
			UpdatedAt: sample20261215T000000Z}
		release := github.Release{ID: sampleID3, Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, Provider: sourceOfficialAPI}
		manual := ReleaseResource(f.s.RepositoryID, release, asset)
		if paused {
			f.loadPausedTask(t, manual)
		} else if _, err := f.a.Downloads.EnqueueIn(f.ctx, manual, f.dir, asset.Name); err != nil {
			t.Fatal(err)
		}
		original := f.a.Downloads.Tasks()[firstIndex]
		r := f.check(t, true, f.now)
		if r.Reason != SubscriptionChanged || len(r.Unconfirmed()) != singleItem || len(r.Tasks) != emptyCount || len(r.Failed) != emptyCount {
			t.Fatal(paused, r)
		}
		if tasks := f.a.Downloads.Tasks(); len(tasks) != singleItem || tasks[firstIndex] != original {
			t.Fatal(tasks)
		}
		if err := f.a.ApproveSubscription(f.ctx, f.s, r, r.Unconfirmed()); err != nil {
			t.Fatal(err)
		}
		r = f.check(t, true, f.now.Add(time.Minute))
		tasks := f.a.Downloads.Tasks()
		if len(r.Tasks) != singleItem || len(tasks) != wantCount2 || len(r.Pending) != emptyCount {
			t.Fatal(r, tasks)
		}
		for _, task := range tasks {
			if task.ID == original.ID && task != original || task.ID != original.ID && task.Resource.SHA256 != beforeCollectionHash {
				t.Fatal(task)
			}
		}
	}
}

func TestSubscriptionPausedDigestMatch(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartCurrent)
	f.entries = []string{fileAppArm64Dmg}
	f.digest, f.changed = beforeCollectionDigest, true
	asset := github.Asset{ID: sampleID301, Name: fileAppArm64Dmg, Size: bitUnit << mibShift,
		URL:    fmt.Sprintf(urlGithubComExampleClientReleasesDownloadSubscriptionScan, f.latest, fileAppArm64Dmg),
		Digest: f.digest, UpdatedAt: sample20261215T000000Z}
	release := github.Release{ID: sampleID3, Owner: previewTestOwner, Repo: previewTestRepo, Tag: guardTag, Provider: sourceOfficialAPI}
	original := ReleaseResource(f.s.RepositoryID, release, asset)
	f.loadPausedTask(t, original)
	r := f.check(t, true, f.now)
	tasks := f.a.Downloads.Tasks()
	if len(r.Tasks) != emptyCount || len(tasks) != singleItem || tasks[firstIndex].State != downloader.StatePaused || tasks[firstIndex].Resource != original {
		t.Fatal(r, len(tasks))
	}
	linked, err := f.a.Store.SubscriptionAsset(f.ctx, f.s.RepositoryID, release.ID, asset.ID)
	if err != nil || linked.TaskID != sampleManual {
		t.Fatal(linked, err)
	}
	asset.UpdatedAt = sample20261216T010101Z
	for _, digest := range []string{emptyString, replacementDigest} {
		asset.Digest = digest
		if id := f.a.Downloads.SubscriptionTaskID(ReleaseResource(f.s.RepositoryID, release, asset)); id != emptyString {
			t.Fatal(digest, id)
		}
	}
}

func TestSubscriptionDraftOverride(t *testing.T) {
	f := subscriptionDraft(t)
	f.entries = []string{fileAppArm64Dmg}
	f.s.Start = StartCurrent
	rules := []assetmatch.Rule{{ID: testR, Extension: guardFormat, Enabled: true, Policy: assetmatch.All}}
	var err error
	f.s, err = f.a.saveSubscription(f.ctx, f.s, rules, []int64{sampleID3}, f.now)
	if err != nil || f.s.Overrides[sampleID3] != f.s.Revision {
		t.Fatal(f.s, err)
	}
	f.s.Enabled = true
	rules[firstIndex].Extension = sampleDmg
	f.s, err = f.a.saveSubscription(f.ctx, f.s, rules, nil, f.now.Add(testHours3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	r := f.check(t, true, f.now.Add(testHours4*time.Hour))
	if len(r.Tasks) != singleItem || len(f.s.Overrides) != emptyCount {
		t.Fatal(r, f.s.Overrides)
	}
}

func TestSubscriptionMidScanApproval(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(strconv.FormatBool(changed), func(t *testing.T) {
			f := subscriptionSetup(t, ModeAll, StartFuture)
			f.version = sampleCount5
			f.entries = []string{fileAppArm64Dmg, fileNewArmDmg}
			f.s.MaxFiles = singleItem
			var err error
			f.s, err = f.a.SaveSubscription(f.ctx, f.s, f.s.Rules(), nil)
			if err != nil {
				t.Fatal(err)
			}
			now := f.now.Add(testHours5 * time.Hour)
			if r := f.finishArchive(t, now); len(r.Pending) != sampleCount10 {
				t.Fatal(r.Reason, len(r.Pending))
			}
			now = now.Add(time.Hour)
			f.check(t, true, now)
			r := f.check(t, true, now.Add(time.Minute))
			if r.Reason != SubscriptionScanning || r.Remaining != wantCount4 || len(r.Pending) != sampleCount10 || r.Pending[firstIndex].Asset.ID != sampleID101 {
				t.Fatal(r.Reason, r.Remaining, len(r.Pending))
			}
			if err := f.a.ApproveSubscription(f.ctx, f.s, r, []int{firstIndex}); err != nil {
				t.Fatal(err)
			}
			f.finishArchive(t, now.Add(testMinutes2*time.Minute))
			f.changed = changed
			for i := range sampleCount6 {
				next := f.check(t, false, now.Add(time.Duration(i+sampleCount4)*time.Minute))
				if next.Reason != SubscriptionScanning {
					break
				}
			}
			tasks := f.a.Downloads.Tasks()
			if changed {
				status, err := f.a.SubscriptionStatus(f.ctx, f.s.RepositoryID)
				if err != nil || len(tasks) != emptyCount || len(status.Pending) != sampleCount10 || status.Pending[firstIndex].Asset.UpdatedAt != sample20261216T010101Z {
					t.Fatal(err, len(tasks), status.Reason)
				}
			} else if len(tasks) != singleItem || tasks[firstIndex].Resource.AssetID != sampleID101 {
				t.Fatal(tasks)
			}
		})
	}
}
