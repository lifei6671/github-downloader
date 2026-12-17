package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubscriptionMigration(t *testing.T) {
	for _, fail := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), sampleOldDb)
		old, e := sql.Open(sqliteDriver, path)
		requireOK(t, e)
		for _, m := range migrations[:sampleCount5] {
			_, e = old.Exec(m)
			requireOK(t, e)
		}
		_, e = old.Exec(sampleSubscriptionMigrationPRAGMAUserVersion)
		requireOK(t, e)
		if fail {
			_, e = old.Exec(sqlTestCREATETABLESubscriptionAssetsId)
			requireOK(t, e)
			if initialize(old) == nil {
				t.Fatal(msgExpectedFailedMigration)
			}
			var v, n int
			requireOK(t, old.QueryRow(sqlReadSchemaVersion).Scan(&v))
			requireOK(t, old.QueryRow(sqlTestSELECTCountFROMSqliteMaster).Scan(&n))
			if v != wantCount5 || n != firstIndex {
				t.Fatal(v, n)
			}
			requireOK(t, old.Close())
			continue
		}
		requireOK(t, old.Close())
		s := openLibrary(t, path)
		ctx := t.Context()
		var enabled bool
		requireOK(t, s.Get(ctx, sampleExample, &enabled))
		rows, e := s.Tasks(ctx)
		requireOK(t, e)
		var task struct{ ID, Origin string }
		requireOK(t, json.Unmarshal(rows[firstIndex].Payload, &task))
		var n int
		requireOK(t, s.db.QueryRow(sqlTestSELECTCountFROMReleaseSubscriptions).Scan(&n))
		if !enabled || n != firstIndex || task.ID != testOld || task.Origin != emptyString || len(entries(t, s, sampleCount1)[firstIndex].History) != singleItem {
			t.Fatal(enabled, n, task)
		}
		if e = s.db.QueryRow(sqlHistoryAsset, sampleCount123, sampleCount1, sampleCount2).Scan(new(string)); e != sql.ErrNoRows {
			t.Fatal(e)
		}
		for query, index := range map[string]string{sqlHistoryAsset: sampleHistoryAsset, sqlTestSELECTTaskIdFROMDownload: sampleHistoryRecent} {
			plans, e := s.db.Query(sampleEXPLAINQUERYPLAN+query, sampleCount123, sampleCount1, sampleCount2)
			requireOK(t, e)
			var found bool
			for plans.Next() {
				var a, b, c int
				var text string
				requireOK(t, plans.Scan(&a, &b, &c, &text))
				if strings.Contains(text, index) {
					found = true
				}
			}
			requireOK(t, plans.Err())
			requireOK(t, plans.Close())
			if !found {
				t.Fatal(index)
			}
		}
	}
}

const (
	msgExpectedFailedMigration                   = "expected failed migration"
	sampleEXPLAINQUERYPLAN                       = "EXPLAIN QUERY PLAN "
	sampleExample                                = "example"
	sampleHistoryAsset                           = "history_asset"
	sampleHistoryRecent                          = "history_recent"
	sampleOldDb                                  = "old.db"
	sampleSubscriptionMigrationPRAGMAUserVersion = `PRAGMA user_version=5;
 INSERT INTO settings VALUES('example','true');
 INSERT INTO tasks VALUES('old','{"ID":"old"}');
 INSERT INTO library_entries(id,repository_id,repo,added_at) VALUES(1,123,'a/b',1);
 INSERT INTO download_history(task_id,entry_id,path,tag,size,source,verified,updated_at,sha256,digest_source,final_sha256) VALUES('old',1,'file','v1',1,'official',0,'','','','');`
	sqlTestCREATETABLESubscriptionAssetsId     = "CREATE TABLE subscription_assets(id INT)"
	sqlTestSELECTCountFROMReleaseSubscriptions = "SELECT count(*) FROM release_subscriptions"
	sqlTestSELECTCountFROMSqliteMaster         = "SELECT count(*) FROM sqlite_master WHERE name IN ('release_subscriptions','history_asset')"
	sqlTestSELECTTaskIdFROMDownload            = "SELECT task_id FROM download_history WHERE entry_id=?1 AND ?2>0 AND ?3>0 ORDER BY completed_at DESC"
)
