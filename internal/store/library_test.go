package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openLibrary(t *testing.T, path string) *Store {
	t.Helper()
	db, err := Open(path)
	requireOK(t, err)
	t.Cleanup(func() { requireOK(t, db.Close()) })
	return db
}

func entries(t *testing.T, db *Store, count int) []Entry {
	t.Helper()
	all, err := db.Library(t.Context())
	requireOK(t, err)
	if len(all) != count {
		t.Fatalf(msgGotEntriesWant, len(all), count, all)
	}
	return all
}

func TestMigrateV1AndReopen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	old, err := sql.Open(sqliteDriver, path)
	requireOK(t, err)
	_, err = old.Exec(migrations[firstIndex] + testSQLMigrateV1AndReopenPragmaSettings)
	requireOK(t, err)
	requireOK(t, old.Close())
	for i := firstIndex; i < wantCount2; i++ {
		db, err := Open(path)
		requireOK(t, err)
		var version int
		requireOK(t, db.db.QueryRow(sqlReadSchemaVersion).Scan(&version))
		var enabled bool
		requireOK(t, db.Get(ctx, testAttachmentFallback, &enabled))
		tasks, err := db.Tasks(ctx)
		requireOK(t, err)
		if version != len(migrations) || !enabled || len(tasks) != singleItem || string(tasks[firstIndex].Payload) != fixtureMigrateV1AndReopen {
			t.Fatalf(msgVersionEnabledTasks, version, enabled, tasks)
		}
		requireOK(t, db.RecordDownload(ctx, testAB, sampleCount0, History{TaskID: testOld}))
		e := entries(t, db, sampleCount1)[firstIndex]
		if len(e.History) != singleItem || !e.History[firstIndex].CompletedAt.IsZero() {
			t.Fatalf(msgInvalidLegacyHistory, e)
		}
		requireOK(t, db.Close())
	}
}

func TestMigrateV2PreservesHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFilename)
	old, err := sql.Open(sqliteDriver, path)
	requireOK(t, err)
	_, err = old.Exec(migrations[firstIndex] + migrations[secondIndex] + testSQLMigrateV2PreservesHistoryInsertLibraryEntries)
	requireOK(t, err)
	requireOK(t, old.Close())
	db := openLibrary(t, path)
	h := entries(t, db, sampleCount1)[firstIndex].History[firstIndex]
	if h.TaskID != testOld || h.Tag != testV1 || h.Prerelease || h.Size != sampleBytes42 {
		t.Fatalf(msgMigratedHistory, h)
	}
}

func TestIncompatibleOrFailedMigrationDoesNotChangeSchema(t *testing.T) {
	for _, version := range []int{sampleCount1, sampleCount99} {
		path := filepath.Join(t.TempDir(), databaseFilename)
		db, err := sql.Open(sqliteDriver, path)
		requireOK(t, err)
		_, err = db.Exec(migrations[firstIndex] + testSQLIncompatibleOrFailedMigrationDoesNotChangeSchemaCreateDownloadHistory)
		requireOK(t, err)
		if version == sampleRevision99 {
			_, err = db.Exec(testSQLIncompatibleOrFailedMigrationDoesNotChangeSchemaPragmaUserVersion99)
			requireOK(t, err)
		}
		requireOK(t, db.Close())
		if opened, err := Open(path); err == nil {
			if err := opened.Close(); err != nil {
				t.Error(err)
			}
			t.Fatal(msgUnexpectedUpgrade)
		}
		db, err = sql.Open(sqliteDriver, path)
		requireOK(t, err)
		var got, count int
		requireOK(t, db.QueryRow(sqlReadSchemaVersion).Scan(&got))
		requireOK(t, db.QueryRow(testSQLIncompatibleOrFailedMigrationDoesNotChangeSchemaSelectSqliteMaster).Scan(&count))
		if got != version || count != wantCount0 {
			t.Fatalf(msgUnsafeMigrationVersionCount, got, count)
		}
		requireOK(t, db.Close())
	}
}

func TestHistoryAndRemovalAcrossRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(path)
	requireOK(t, err)
	older := History{TaskID: testOld, Tag: testV1, Path: testXZip}
	newer := History{TaskID: testNew, Tag: testV2, Path: testYZip, CompletedAt: time.Now().UTC(), AssetID: sampleID23, ReleaseID: sampleID45, Verified: true, Size: sampleBytes42, Source: sourceOfficial, DigestSource: sourceOfficialAPI, UpdatedAt: test20261211, SHA256: testAaa, FinalSHA256: testAaa}
	requireOK(t, db.RecordDownload(ctx, testExampleProject, sampleCount0, newer))
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, sampleCount0, older))
	entry := entries(t, db, sampleCount1)[firstIndex]
	if !reflect.DeepEqual(entry.History, []History{newer, older}) || !entry.Tracking {
		t.Fatal(entry)
	}
	// Restoration of all prior downloads requires a known repository
	// identity before removal. A path alone is not enough.
	_, err = db.Identify(ctx, entry.ID, sampleID42, testExampleProject)
	requireOK(t, err)
	requireOK(t, db.RemoveEntry(ctx, entry.ID))
	requireOK(t, db.Close())
	db = openLibrary(t, path)
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, sampleCount0, newer))
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, sampleCount0, History{TaskID: testDelayed, CompletedAt: newer.CompletedAt.Add(-time.Hour)}))
	entries(t, db, sampleCount0)
	readded := time.Now()
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, sampleCount42, History{TaskID: testReturn, CompletedAt: time.Now().UTC().Add(time.Second)}))
	resumed := entries(t, db, sampleCount1)[firstIndex]
	if resumed.AddedAt.Before(readded) || !resumed.Tracking || resumed.RepositoryID != sampleID42 || len(resumed.History) != wantCount4 || resumed.History[firstIndex].TaskID != testReturn {
		t.Fatal(resumed)
	}
}

func TestVerifiedDownloadDoesNotClaimProvisionalHistory(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(path)
	requireOK(t, err)
	old := History{TaskID: testOld, Path: testXZip, Tag: testV1}
	current := History{TaskID: testNew, Path: testXZip, Tag: testV1, CompletedAt: time.Now()}
	requireOK(t, db.RecordDownload(ctx, testOR, unsetID, old))
	entry := entries(t, db, singleItem)[firstIndex]
	requireOK(t, db.SetPinned(ctx, entry.ID, true))
	requireOK(t, db.RecordDownload(ctx, testOR2, sampleID42, current))
	requireOK(t, db.Close())
	db = openLibrary(t, path)
	requireOK(t, db.RecordDownload(ctx, testOR, unsetID, old))
	requireOK(t, db.RecordDownload(ctx, testOR2, sampleID42, current))
	if _, err = db.Identify(ctx, entry.ID, sampleID42, testOR); !errors.Is(err, ErrUnconfirmedHistory) {
		t.Fatal(err)
	}
	all := entries(t, db, wantCount2)
	before, after := all[firstIndex], all[secondIndex]
	if before.RepositoryID != unsetID || !before.Pinned || after.RepositoryID != sampleID42 || after.Pinned || len(before.History) != singleItem || len(after.History) != singleItem || before.History[firstIndex].TaskID != testOld || after.History[firstIndex].TaskID != testNew {
		t.Fatal(all)
	}
}

func TestDelayedPathOnlyDownloadPredatesVerifiedEntry(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	now := time.Now()
	requireOK(t, db.RecordDownload(ctx, testOR, sampleID42, History{TaskID: testNew, CompletedAt: now}))
	requireOK(t, db.RecordDownload(ctx, testOR, unsetID, History{TaskID: testDelayed, CompletedAt: now.Add(-time.Hour)}))
	all := entries(t, db, wantCount2)
	if all[firstIndex].RepositoryID != sampleID42 || all[secondIndex].RepositoryID != unsetID || all[secondIndex].History[firstIndex].TaskID != testDelayed {
		t.Fatal(all)
	}
}

func TestRemovedRepositoryWaitsForIdentityBeforeMerging(t *testing.T) {
	for _, tc := range []struct {
		name         string
		repositoryID int64
		wantHistory  int
	}{{testSameRepository, sampleCount42, sampleCount4}, {testRecycledPath, sampleCount80, sampleCount1}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
			old := time.Now().Add(-time.Hour)
			requireOK(t, db.RecordDownload(ctx, testOR, sampleCount42, History{TaskID: testOld, CompletedAt: old}))
			original := entries(t, db, sampleCount1)[firstIndex]
			requireOK(t, db.RemoveEntry(ctx, original.ID))
			requireOK(t, db.RecordDownload(ctx, testOR2, sampleCount0, History{TaskID: testDelayed, CompletedAt: old}))
			entries(t, db, sampleCount0)
			requireOK(t, db.RecordDownload(ctx, testOR2, sampleCount0, History{TaskID: testNew, CompletedAt: time.Now().Add(time.Second)}))
			requireOK(t, db.RecordDownload(ctx, testOR, sampleCount0, History{TaskID: testLegacy}))
			pending := entries(t, db, sampleCount1)[firstIndex]
			if pending.ID == original.ID || pending.RepositoryID != unsetID || len(pending.History) != singleItem {
				t.Fatalf(msgUnconfirmedPathRestoredRemovedHistory, pending)
			}
			id, err := db.Identify(ctx, pending.ID, tc.repositoryID, testOR)
			requireOK(t, err)
			got := entries(t, db, sampleCount1)[firstIndex]
			if !got.AddedAt.Equal(pending.AddedAt) || got.ID != id || got.RepositoryID != tc.repositoryID || len(got.History) != tc.wantHistory || !got.Tracking {
				t.Fatalf(msgIncorrectHistoryAfterConfirmation, got)
			}
		})
	}
}

func TestIdentifyMergesHistoryAndPreservesTrackingAndRateLimit(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	requireOK(t, db.RecordDownload(ctx, testBeforeRepo, sampleCount41, History{TaskID: testA}))
	requireOK(t, db.RecordDownload(ctx, testAfterRepo, sampleCount0, History{TaskID: testB}))
	all := entries(t, db, sampleCount2)
	known, pending := all[firstIndex].ID, all[secondIndex].ID
	requireOK(t, db.SetTracking(ctx, known, false))
	requireOK(t, db.SetPinned(ctx, pending, true))
	now := time.Now().UTC()
	old := RefreshState{LastAttemptAt: now.Add(-time.Hour), LastSuccessAt: now.Add(-testHours2 * time.Hour), CooldownUntil: now.Add(time.Hour)}
	newer := RefreshState{LastAttemptAt: now, FailureCount: sampleCount1, LastError: testMetadataFailed, NextDueAt: now.Add(time.Minute)}
	requireOK(t, db.SaveRefresh(ctx, known, testMetadata, old))
	requireOK(t, db.SaveRefresh(ctx, pending, testMetadata, newer))
	requireOK(t, db.SaveRefresh(ctx, pending, latestRef, newer))
	target, err := db.Identify(ctx, pending, sampleCount41, testAfterRepo2)
	requireOK(t, err)
	e := entries(t, db, sampleCount1)[firstIndex]
	if target != known || e.ID != known || e.Repo != testAfterRepo2 || e.Tracking || !e.Pinned || len(e.History) != wantCount2 {
		t.Fatal(e)
	}
	combined := newer
	combined.LastSuccessAt = old.LastSuccessAt
	combined.CooldownUntil = old.CooldownUntil
	states, err := db.RefreshStates(ctx)
	requireOK(t, err)
	if !reflect.DeepEqual(states, map[int64]map[string]RefreshState{known: {testMetadata: combined, latestRef: newer}}) {
		t.Fatal(states)
	}
	state, err := db.Refresh(ctx, known, testMetadata)
	requireOK(t, err)
	if state != combined {
		t.Fatal(state)
	}
	missing, err := db.Refresh(ctx, pending, latestRef)
	requireOK(t, err)
	if missing != (RefreshState{}) {
		t.Fatal(missing)
	}
	requireOK(t, db.RecordDownload(ctx, testBeforeRepo, sampleCount41, History{TaskID: testA}))
	if entries(t, db, sampleCount1)[firstIndex].Repo != testAfterRepo2 {
		t.Fatal(msgOldTaskUndidRename)
	}
}

func TestReusedPathAndCanceledHistory(t *testing.T) {
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	ctx := t.Context()
	requireOK(t, db.RecordDownload(ctx, testAliceTool, sampleCount1, History{TaskID: oneText}))
	first := entries(t, db, sampleCount1)[firstIndex]
	if _, err := db.Identify(ctx, first.ID, sampleCount2, testAliceTool); err == nil {
		t.Fatal(msgSilentIdentityChange)
	}
	requireOK(t, db.RecordDownload(ctx, testAliceTOOL, sampleCount2, History{TaskID: test2}))
	requireOK(t, db.RecordDownload(ctx, testAliceTool, sampleCount0, History{TaskID: test3}))
	all := entries(t, db, sampleCount3)
	if all[firstIndex].RepositoryID != sampleID1 || all[secondIndex].RepositoryID != sampleID2 || all[thirdIndex].RepositoryID != unsetID {
		t.Fatal(all)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := db.RecordDownload(canceled, testTestTest, sampleCount3, History{TaskID: test4}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	entries(t, db, sampleCount3)
}

const (
	sampleRevision99 = 99
)
