package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	schemaV6           = 6
	currentTableCount  = 14
	sqlNullableColumns = `SELECT m.name,p.name FROM sqlite_schema m,pragma_table_info(m.name) p
 WHERE m.type='table' AND m.name NOT LIKE 'sqlite_%' AND p."notnull"=0`
	sqlTableCount      = `SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'`
	sqlCheckReferences = `PRAGMA foreign_key_check`
	sqlFixtureV6       = `PRAGMA user_version=6;
 INSERT INTO settings VALUES('example','true');
 INSERT INTO tasks VALUES('old','{"ID":"old"}');
 INSERT INTO library_categories(id,name,sort_order) VALUES(1,'one',0),(99,'gone',1);
 DELETE FROM library_categories WHERE id=99;
 INSERT INTO library_entries(id,repo,repository_id,added_at,category_id) VALUES
 (1,'a/b',123,10,1),(2,'b/c',NULL,20,NULL),(3,'c/d',NULL,30,NULL),(99,'old',456,90,NULL);
 DELETE FROM library_entries WHERE id=99;
 INSERT INTO download_history(task_id,entry_id,completed_at,path,tag,size,source,verified,updated_at,sha256,digest_source,final_sha256) VALUES
 ('old',1,NULL,'old','v1',0,'',0,'','','',''),
 ('z',1,0,'z','v2',0,'',0,'','','',''),
 ('a',1,0,'a','v2',0,'',0,'','','','');
 INSERT INTO refresh_state(entry_id,kind,last_attempt_at,failure_count,last_error) VALUES(1,'repository',0,0,'');
 INSERT INTO release_subscriptions VALUES(1,123,1,1,'{}',1);
 INSERT INTO subscription_scan_jobs(job_id,repository_id,kind,revision,status,cursor_json,updated_at)
 VALUES('watch',123,'recurring',1,'scanning',X'7b7d',1),('batch',123,'historical',1,'waiting',NULL,2);
 INSERT INTO subscription_releases(repository_id,release_id,tag,prerelease,first_seen_at) VALUES(123,3,'v1',0,1);
 INSERT INTO subscription_assets(repository_id,release_id,asset_id,resource,state,updated_at) VALUES
 (123,3,1,'{}','discovered',1),(123,3,2,'{}','discovered',1);
 INSERT INTO subscription_job_assets(job_id,repository_id,release_id,asset_id,job_revision,rule_revision,matched_rule_ids,candidate_fingerprint,directory,directory_layout,state,updated_at)
 VALUES('watch',123,3,1,1,1,'[]','a','d','flat','approved',1);`
	sqlBadLegacyRow = `INSERT INTO settings VALUES(NULL,'invalid');
 CREATE TABLE subscription_jobs_by_repo(blocked INTEGER NOT NULL);`
	sqlRollbackKeys    = `SELECT count(*) FROM settings WHERE key IS NULL AND value='invalid'`
	sqlUnblockUpgrade  = `DROP TABLE subscription_jobs_by_repo`
	sqlLegacyRows      = `SELECT count(*) FROM library_entries WHERE repository_id IS NULL`
	sqlSetIntent       = `UPDATE subscription_assets SET intent_id='same' WHERE asset_id=?`
	sqlInvalidNull     = `UPDATE library_entries SET repository_id=NULL WHERE id=2`
	sqlWatchCount      = `SELECT count(*) FROM subscription_job_assets WHERE job_id='watch'`
	testTemporarySort  = "TEMP B-TREE"
	testDeadlineIndex  = "subscription_due"
	testLatestIndex    = "subscription_jobs_by_repo"
	msgNullableColumn  = "nullable column %s.%s"
	msgNullAccepted    = "accepted an explicit NULL"
	msgDuplicateIntent = "accepted duplicate nonempty intent"
	msgReusedID        = "reused a deleted ID"
	msgForeignKey      = "foreign key violation"
)

func legacyDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqliteDriver, path)
	requireOK(t, err)
	for _, m := range migrations[:schemaV6] {
		_, err = db.Exec(m)
		requireOK(t, err)
	}
	_, err = db.Exec(sqlFixtureV6)
	requireOK(t, err)
	return db
}

func assertNonNullSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	var tables int
	requireOK(t, db.QueryRow(sqlTableCount).Scan(&tables))
	if tables != currentTableCount {
		t.Fatal(tables)
	}
	var table, field string
	if err := db.QueryRow(sqlNullableColumns).Scan(&table, &field); !errors.Is(err, sql.ErrNoRows) {
		requireOK(t, err)
		t.Fatalf(msgNullableColumn, table, field)
	}
	if err := db.QueryRow(sqlCheckReferences).Scan(new(string), new(int64), new(string), new(int64)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(msgForeignKey, err)
	}
}

func TestNonNullMigrationAndFreshSchema(t *testing.T) {
	fresh := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	assertNonNullSchema(t, fresh.db)
	path := filepath.Join(t.TempDir(), sampleOldDb)
	requireOK(t, legacyDatabase(t, path).Close())
	s := openLibrary(t, path)
	assertNonNullSchema(t, s.db)
	ctx := t.Context()
	epoch := time.Unix(epochSeconds, epochSeconds).UTC()
	all := entries(t, s, sampleCount3)
	e := all[firstIndex]
	if !e.Subscribed || e.CategoryID != sampleID1 || len(e.History) != sampleCount3 || e.History[firstIndex].TaskID != testA || !e.History[firstIndex].CompletedAt.Equal(epoch) || !e.History[thirdIndex].CompletedAt.IsZero() || all[secondIndex].RepositoryID != unsetID {
		t.Fatal(all)
	}
	state, err := s.Refresh(ctx, e.ID, repositoryKey)
	requireOK(t, err)
	if !state.LastAttemptAt.Equal(epoch) || !state.LastSuccessAt.IsZero() {
		t.Fatal(state)
	}
	job, err := s.ScanJob(ctx, sampleWatch)
	requireOK(t, err)
	if !job.RetryAt.IsZero() || string(job.Cursor) != sampleEmptyObject || len(job.Scope) != emptyCount {
		t.Fatal(job)
	}
	due, err := s.DueHistoryJobs(ctx, epoch)
	requireOK(t, err)
	if len(due) != singleItem || due[firstIndex] != sampleBatch {
		t.Fatal(due)
	}
	if _, err = s.db.Exec(sqlInvalidNull); err == nil {
		t.Fatal(msgNullAccepted)
	}
	_, err = s.db.Exec(sqlSetIntent, sampleID1)
	requireOK(t, err)
	if _, err = s.db.Exec(sqlSetIntent, sampleID2); err == nil {
		t.Fatal(msgDuplicateIntent)
	}
	c, err := s.SaveCategory(ctx, Category{Name: sampleTwo})
	requireOK(t, err)
	id, err := s.AddRepository(ctx, sampleOC, sampleCount456, unsetID, nil)
	requireOK(t, err)
	if c.ID <= sampleCount99 || id <= sampleCount99 {
		t.Fatal(msgReusedID, c, id)
	}
	_, err = s.DeleteCategory(ctx, sampleID1)
	requireOK(t, err)
	if entries(t, s, sampleCount4)[firstIndex].CategoryID != unsetID {
		t.Fatal(e)
	}
	requireOK(t, s.RemoveEntry(ctx, e.ID))
	if _, err = s.ScanJob(ctx, sampleWatch); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = s.ScanJob(ctx, sampleBatch); err != nil {
		t.Fatal(err)
	}
	var n int
	requireOK(t, s.db.QueryRow(sqlWatchCount).Scan(&n))
	if n != emptyCount {
		t.Fatal(n)
	}
	assertNonNullSchema(t, s.db)
}

func TestNonNullMigrationRollsBack(t *testing.T) {
	db := legacyDatabase(t, filepath.Join(t.TempDir(), sampleOldDb))
	defer db.Close()
	_, err := db.Exec(sqlBadLegacyRow)
	requireOK(t, err)
	if err = initialize(db); err == nil || !strings.Contains(err.Error(), testLatestIndex) {
		t.Fatal(msgExpectedFailedMigration, err)
	}
	var version, n int
	requireOK(t, db.QueryRow(sqlReadSchemaVersion).Scan(&version))
	requireOK(t, db.QueryRow(sqlLegacyRows).Scan(&n))
	if version != schemaV6 || n != wantCount2 {
		t.Fatal(version, n)
	}
	requireOK(t, db.QueryRow(sqlRollbackKeys).Scan(&n))
	if n != oneRow {
		t.Fatal(n)
	}
	_, err = db.Exec(sqlUnblockUpgrade)
	requireOK(t, err)
	requireOK(t, initialize(db))
	assertNonNullSchema(t, db)
}

func TestLibraryAndJobQueryPlans(t *testing.T) {
	s := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	for _, test := range []struct {
		query, index string
		args         []any
	}{
		{sqlLibraryHistory, sampleHistoryRecent, nil},
		{sqlDueHistoryJobs, testDeadlineIndex, []any{sampleCount123}},
		{sqlLatestHistoryJob, testLatestIndex, []any{sampleCount123}},
	} {
		rows, err := s.db.Query(sampleEXPLAINQUERYPLAN+test.query, test.args...)
		requireOK(t, err)
		var plan []string
		for rows.Next() {
			var a, b, c int
			var detail string
			requireOK(t, rows.Scan(&a, &b, &c, &detail))
			plan = append(plan, detail)
		}
		requireOK(t, rows.Err())
		requireOK(t, rows.Close())
		text := strings.Join(plan, emptyString)
		if !strings.Contains(text, test.index) || strings.Contains(text, testTemporarySort) {
			t.Fatal(test.index, plan)
		}
	}
}

const (
	testLegacyNames = `UPDATE subscription_assets SET accepted_fingerprint='ok',task_id='old',resource='{"name":"App.zip"}' WHERE asset_id=1;
	UPDATE download_history SET release_id=3,asset_id=2,path='D:\dir\Tool_100%!.zip' WHERE task_id='a';
	UPDATE download_history SET release_id=3,asset_id=3,path='/dir/linux.tar.gz' WHERE task_id='z';
	UPDATE download_history SET release_id=3,path='/dir/unknown.zip' WHERE task_id='old';`
	testPriorExact         = "App.zip"
	testPriorDifferentCase = "app.zip"
	testPriorWindows       = "tool_100%!.ZIP"
	testPriorUnix          = "linux.tar.gz"
	testPriorUnknown       = "unknown.zip"
	testPriorOther         = "toolA100x!.zip"
)

func TestReleaseNamesRetainReplacementSemantics(t *testing.T) {
	path := filepath.Join(t.TempDir(), sampleOldDb)
	db := legacyDatabase(t, path)
	_, err := db.Exec(testLegacyNames)
	requireOK(t, err)
	requireOK(t, db.Close())
	s := openLibrary(t, path)
	names, err := s.ReleaseNames(t.Context(), sampleCount123, sampleID3)
	requireOK(t, err)
	if names.ContainsOther(testPriorExact, sampleID1) {
		t.Fatal(testPriorExact)
	}
	for _, name := range []string{testPriorExact, testPriorWindows, testPriorUnix} {
		if !names.ContainsOther(name, sampleID8) {
			t.Fatal(name)
		}
	}
	for _, name := range []string{testPriorDifferentCase, testPriorUnknown, testPriorOther} {
		if names.ContainsOther(name, sampleID8) {
			t.Fatal(name)
		}
	}
}

func TestScanJobNonNullDefaultsAndStaleSaves(t *testing.T) {
	s := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	ctx := t.Context()
	job := ScanJob{ID: sampleBatch, Kind: sampleHistorical, RepositoryID: sampleID12, Revision: sampleRevision1, Status: sampleWaiting}
	requireOK(t, s.CreateScanJob(ctx, job))
	if !errors.Is(s.CreateScanJob(ctx, job), ErrStaleSubscription) {
		t.Fatal(job)
	}
	saved, err := s.ScanJob(ctx, job.ID)
	requireOK(t, err)
	if !saved.RetryAt.IsZero() || len(saved.Cursor) != emptyCount || len(saved.Scope) != emptyCount {
		t.Fatal(saved)
	}
	job.Revision = sampleRevision2
	job.RetryAt = time.Unix(epochSeconds, epochSeconds).UTC()
	requireOK(t, s.SaveScanJob(ctx, job))
	if !errors.Is(s.SaveScanJob(ctx, saved), ErrStaleSubscription) {
		t.Fatal(saved)
	}
	latest, err := s.LatestHistoryJob(ctx, job.RepositoryID)
	requireOK(t, err)
	if latest.Revision != job.Revision || !latest.RetryAt.Equal(job.RetryAt) {
		t.Fatal(latest)
	}
	requireOK(t, s.StopSubscriptionJob(ctx, job.ID, job.Revision))
	if !errors.Is(s.SaveScanJob(ctx, job), ErrStaleSubscription) {
		t.Fatal(job)
	}
}

const sampleWaiting = "waiting"
