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
	_, err = old.Exec(migrations[0] + testSQLMigrateV1AndReopenPragmaSettings)
	requireOK(t, err)
	requireOK(t, old.Close())
	for i := 0; i < 2; i++ {
		db, err := Open(path)
		requireOK(t, err)
		var version int
		requireOK(t, db.db.QueryRow(sqlReadSchemaVersion).Scan(&version))
		var enabled bool
		requireOK(t, db.Get(ctx, testAttachmentFallback, &enabled))
		tasks, err := db.Tasks(ctx)
		requireOK(t, err)
		if version != len(migrations) || !enabled || len(tasks) != 1 || string(tasks[0]) != fixtureMigrateV1AndReopen {
			t.Fatalf(msgVersionEnabledTasks, version, enabled, tasks)
		}
		requireOK(t, db.RecordDownload(ctx, testAB, 0, History{TaskID: testOld}))
		e := entries(t, db, 1)[0]
		if len(e.History) != 1 || !e.History[0].CompletedAt.IsZero() {
			t.Fatalf(msgInvalidLegacyHistory, e)
		}
		requireOK(t, db.Close())
	}
}

func TestMigrateV2PreservesHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFilename)
	old, err := sql.Open(sqliteDriver, path)
	requireOK(t, err)
	_, err = old.Exec(migrations[0] + migrations[1] + testSQLMigrateV2PreservesHistoryInsertLibraryEntries)
	requireOK(t, err)
	requireOK(t, old.Close())
	db := openLibrary(t, path)
	h := entries(t, db, 1)[0].History[0]
	if h.TaskID != testOld || h.Tag != testV1 || h.Prerelease || h.Size != 42 {
		t.Fatalf(msgMigratedHistory, h)
	}
}

func TestIncompatibleOrFailedMigrationDoesNotChangeSchema(t *testing.T) {
	for _, version := range []int{1, 99} {
		path := filepath.Join(t.TempDir(), databaseFilename)
		db, err := sql.Open(sqliteDriver, path)
		requireOK(t, err)
		_, err = db.Exec(migrations[0] + testSQLIncompatibleOrFailedMigrationDoesNotChangeSchemaCreateDownloadHistory)
		requireOK(t, err)
		if version == 99 {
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
		if got != version || count != 0 {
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
	newer := History{TaskID: testNew, Tag: testV2, Path: testYZip, CompletedAt: time.Now().UTC(), AssetID: 23, ReleaseID: 45, Verified: true, Size: 42, Source: sourceOfficial, DigestSource: sourceOfficialAPI, UpdatedAt: test20261211, SHA256: testAaa, FinalSHA256: testAaa}
	requireOK(t, db.RecordDownload(ctx, testExampleProject, 0, newer))
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, 0, older))
	entry := entries(t, db, 1)[0]
	if !reflect.DeepEqual(entry.History, []History{newer, older}) || !entry.Tracking {
		t.Fatal(entry)
	}
	requireOK(t, db.RemoveEntry(ctx, entry.ID))
	requireOK(t, db.Close())
	db = openLibrary(t, path)
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, 0, newer))
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, 0, History{TaskID: testDelayed, CompletedAt: newer.CompletedAt.Add(-time.Hour)}))
	entries(t, db, 0)
	readded := time.Now()
	requireOK(t, db.RecordDownload(ctx, testExampleProject2, 42, History{TaskID: testReturn, CompletedAt: time.Now().UTC().Add(time.Second)}))
	resumed := entries(t, db, 1)[0]
	if resumed.AddedAt.Before(readded) || !resumed.Tracking || resumed.RepositoryID != 42 || len(resumed.History) != 4 || resumed.History[0].TaskID != testReturn {
		t.Fatal(resumed)
	}
}

func TestRemovedRepositoryWaitsForIdentityBeforeMerging(t *testing.T) {
	for _, tc := range []struct {
		name         string
		repositoryID int64
		wantHistory  int
	}{{testSameRepository, 42, 4}, {testRecycledPath, 80, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
			old := time.Now().Add(-time.Hour)
			requireOK(t, db.RecordDownload(ctx, testOR, 42, History{TaskID: testOld, CompletedAt: old}))
			original := entries(t, db, 1)[0]
			requireOK(t, db.RemoveEntry(ctx, original.ID))
			requireOK(t, db.RecordDownload(ctx, testOR2, 0, History{TaskID: testDelayed, CompletedAt: old}))
			entries(t, db, 0)
			requireOK(t, db.RecordDownload(ctx, testOR2, 0, History{TaskID: testNew, CompletedAt: time.Now().Add(time.Second)}))
			requireOK(t, db.RecordDownload(ctx, testOR, 0, History{TaskID: testLegacy}))
			pending := entries(t, db, 1)[0]
			if pending.ID == original.ID || pending.RepositoryID != 0 || len(pending.History) != 1 {
				t.Fatalf(msgUnconfirmedPathRestoredRemovedHistory, pending)
			}
			id, err := db.Identify(ctx, pending.ID, tc.repositoryID, testOR)
			requireOK(t, err)
			got := entries(t, db, 1)[0]
			if !got.AddedAt.Equal(pending.AddedAt) || got.ID != id || got.RepositoryID != tc.repositoryID || len(got.History) != tc.wantHistory || !got.Tracking {
				t.Fatalf(msgIncorrectHistoryAfterConfirmation, got)
			}
		})
	}
}

func TestIdentifyMergesHistoryAndPreservesTrackingAndRateLimit(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	requireOK(t, db.RecordDownload(ctx, testBeforeRepo, 41, History{TaskID: testA}))
	requireOK(t, db.RecordDownload(ctx, testAfterRepo, 0, History{TaskID: testB}))
	all := entries(t, db, 2)
	known, pending := all[0].ID, all[1].ID
	requireOK(t, db.SetTracking(ctx, known, false))
	requireOK(t, db.SetPinned(ctx, pending, true))
	now := time.Now().UTC()
	old := RefreshState{LastAttemptAt: now.Add(-time.Hour), LastSuccessAt: now.Add(-2 * time.Hour), CooldownUntil: now.Add(time.Hour)}
	newer := RefreshState{LastAttemptAt: now, FailureCount: 1, LastError: testMetadataFailed, NextDueAt: now.Add(time.Minute)}
	requireOK(t, db.SaveRefresh(ctx, known, testMetadata, old))
	requireOK(t, db.SaveRefresh(ctx, pending, testMetadata, newer))
	requireOK(t, db.SaveRefresh(ctx, pending, latestRef, newer))
	target, err := db.Identify(ctx, pending, 41, testAfterRepo2)
	requireOK(t, err)
	e := entries(t, db, 1)[0]
	if target != known || e.ID != known || e.Repo != testAfterRepo2 || e.Tracking || !e.Pinned || len(e.History) != 2 {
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
	requireOK(t, db.RecordDownload(ctx, testBeforeRepo, 41, History{TaskID: testA}))
	if entries(t, db, 1)[0].Repo != testAfterRepo2 {
		t.Fatal(msgOldTaskUndidRename)
	}
}

func TestReusedPathAndCanceledHistory(t *testing.T) {
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	ctx := t.Context()
	requireOK(t, db.RecordDownload(ctx, testAliceTool, 1, History{TaskID: oneText}))
	first := entries(t, db, 1)[0]
	if _, err := db.Identify(ctx, first.ID, 2, testAliceTool); err == nil {
		t.Fatal(msgSilentIdentityChange)
	}
	requireOK(t, db.RecordDownload(ctx, testAliceTOOL, 2, History{TaskID: test2}))
	requireOK(t, db.RecordDownload(ctx, testAliceTool, 0, History{TaskID: test3}))
	all := entries(t, db, 3)
	if all[0].RepositoryID != 1 || all[1].RepositoryID != 2 || all[2].RepositoryID != 0 {
		t.Fatal(all)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := db.RecordDownload(canceled, testTestTest, 3, History{TaskID: test4}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	entries(t, db, 3)
}
