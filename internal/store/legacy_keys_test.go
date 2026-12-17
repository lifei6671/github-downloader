package store

import (
	"path/filepath"
	"testing"
)

const (
	sqlNullKeyFixture = `
 INSERT INTO settings(rowid,key,value) VALUES
 (10,'legacy-null:setting:11',X'FF'),(11,NULL,X'0001'),(12,NULL,X'0002'),(13,'',X'03');
 INSERT INTO tasks(rowid,id,payload) VALUES
 (10,'legacy-null:task:11','{"ID":"legacy-null:task:11"}'),
 (11,NULL,'{"ID":"old","State":"Queued"}'),
 (12,NULL,CAST('{"ID":"recovered","Generation":3}' AS BLOB)),
 (13,NULL,'{"ID":"duplicate","Generation":1}'),
 (14,NULL,'{"ID":"duplicate","Generation":2}'),
 (15,NULL,X'FF00'),(16,NULL,'{}'),
 (17,'legacy-null:history:12','{"ID":"legacy-null:history:12"}');
 INSERT INTO download_history(rowid,task_id,entry_id,completed_at,path,tag,size,source,verified,updated_at,sha256,digest_source,final_sha256)
 VALUES (10,'legacy-null:history:11',1,3,'existing','v1',1,'',0,'','','',''),
 (11,NULL,1,NULL,'first','v2',2,'',1,'','','',''),
 (12,NULL,2,0,'second','v3',3,'',0,'','','','');`

	sqlCheckLegacySettings = `SELECT count(*)=5
 AND count(*) FILTER(WHERE key='legacy-null:setting:11' AND value=X'FF')=1
 AND count(*) FILTER(WHERE key='legacy-null:setting:11:' AND value=X'0001')=1
 AND count(*) FILTER(WHERE key='legacy-null:setting:12' AND value=X'0002')=1
 AND count(*) FILTER(WHERE key='' AND value=X'03')=1 FROM settings`
	sqlCheckLegacyTasks = `SELECT count(*)=9
 AND count(*) FILTER(WHERE id='old' AND payload='{"ID":"old"}')=1
 AND count(*) FILTER(WHERE id='legacy-null:task:11:' AND payload='{"ID":"old","State":"Queued"}')=1
 AND count(*) FILTER(WHERE id='recovered' AND rowid=12 AND payload=CAST('{"ID":"recovered","Generation":3}' AS BLOB))=1
 AND count(*) FILTER(WHERE id='legacy-null:task:13' AND payload='{"ID":"duplicate","Generation":1}')=1
 AND count(*) FILTER(WHERE id='legacy-null:task:14' AND payload='{"ID":"duplicate","Generation":2}')=1
 AND count(*) FILTER(WHERE id='legacy-null:task:15' AND payload=X'FF00')=1
 AND count(*) FILTER(WHERE id='legacy-null:task:16' AND payload='{}')=1 FROM tasks`
	sqlCheckLegacyHistory = `SELECT count(*)=6
 AND count(*) FILTER(WHERE task_id='legacy-null:history:11' AND path='existing')=1
 AND count(*) FILTER(WHERE task_id='legacy-null:history:11:' AND entry_id=1 AND path='first' AND size=2 AND verified=1)=1
 AND count(*) FILTER(WHERE task_id='legacy-null:history:12:' AND entry_id=2 AND path='second' AND completed_at=0)=1
 FROM download_history`
	originalTaskSnapshot  = `{"ID":"old"}`
	recoveredTaskSnapshot = `{"ID":"recovered","Generation":3}`
	sqlOwnershipFixture   = `
 INSERT INTO tasks(id,payload) VALUES
 (NULL,'{"ID":"old-history","State":"Completed","Path":"same","CompletedAt":"1970-01-01T00:00:00Z","Resource":{"RepositoryID":123,"ReleaseID":3,"AssetID":4,"Size":8}}'),
 (NULL,'{"ID":"matched","State":"Completed","Path":"same","CompletedAt":"1970-01-01T00:00:00Z","Resource":{"RepositoryID":123,"ReleaseID":3,"AssetID":4,"Size":8}}'),
 ('previous','{"ID":"alias","Generation":2}'),(NULL,'{"ID":"alias","Generation":3}'),
 (CAST('blob' AS BLOB),'{"ID":"blob","Generation":2}'),(NULL,'{"ID":"blob","Generation":3}'),
 ('normal','{"ID":"normal","State":"Completed","Path":"good","CompletedAt":"1970-01-01T00:00:00Z","Resource":{"RepositoryID":123,"ReleaseID":3,"AssetID":5,"Size":8}}'),
 ('ambiguous','{"ID":"ambiguous","State":"Completed","Path":"ambiguous","CompletedAt":"1970-01-01T00:00:00Z","Resource":{"RepositoryID":123,"ReleaseID":3,"AssetID":6,"Size":8}}');
 INSERT INTO download_history(task_id,entry_id,completed_at,path,tag,release_id,asset_id,size,source,verified,updated_at,sha256,digest_source,final_sha256)
 VALUES ('old-history',1,0,'same','v1',3,99,8,'',0,'','','',''),
 (NULL,1,0,'same','v1',3,4,8,'',0,'','','',''),
 (NULL,1,0,'good','v1',3,5,8,'',0,'','','',''),
 (NULL,1,0,'ambiguous','v1',3,6,8,'',0,'','','',''),
 (NULL,1,0,'ambiguous','v1',3,6,8,'',0,'','','','');`
	sqlOwnershipTasks = `SELECT count(*)=9
 AND count(*) FILTER(WHERE id='old-history' OR id='alias')=0
 AND count(*) FILTER(WHERE id='blob' AND json_extract(CAST(payload AS TEXT),'$.Generation')=2)=1
 AND count(*) FILTER(WHERE id GLOB 'legacy-null:task:*')=3 FROM tasks`
	sqlOwnershipHistory = `SELECT count(*)=8
 AND count(*) FILTER(WHERE task_id='old-history' AND asset_id=99)=1
 AND count(*) FILTER(WHERE task_id='matched' AND asset_id=4)=1
 AND count(*) FILTER(WHERE task_id='normal' AND asset_id=5)=1
 AND count(*) FILTER(WHERE task_id GLOB 'legacy-null:history:*' AND asset_id=6)=2 FROM download_history`
	testMatchedID = "matched"
)

func TestLegacyOwnershipAndHistoryReconciliation(t *testing.T) {
	path := filepath.Join(t.TempDir(), sampleOldDb)
	db := legacyDatabase(t, path)
	_, err := db.Exec(sqlOwnershipFixture)
	requireOK(t, err)
	requireOK(t, db.Close())
	s := openLibrary(t, path)
	requireOK(t, s.RecordDownload(t.Context(), testAB, sampleCount123, History{TaskID: testMatchedID}))
	for _, query := range []string{sqlOwnershipTasks, sqlOwnershipHistory} {
		var ok bool
		requireOK(t, s.db.QueryRow(query).Scan(&ok))
		if !ok {
			t.Error(query)
		}
	}
	assertNonNullSchema(t, s.db)
}

func TestLegacyNullKeysPreserveRowsAndTaskOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), sampleOldDb)
	db := legacyDatabase(t, path)
	_, err := db.Exec(sqlNullKeyFixture)
	requireOK(t, err)
	requireOK(t, db.Close())
	for range wantCount2 {
		s, err := Open(path)
		requireOK(t, err)
		assertNonNullSchema(t, s.db)
		for _, query := range []string{sqlCheckLegacySettings, sqlCheckLegacyTasks, sqlCheckLegacyHistory} {
			var ok bool
			requireOK(t, s.db.QueryRow(query).Scan(&ok))
			if !ok {
				t.Fatal(query)
			}
		}
		tasks, err := s.Tasks(t.Context())
		requireOK(t, err)
		if len(tasks) != wantCount4 || string(tasks[firstIndex].Payload) != originalTaskSnapshot || string(tasks[thirdIndex].Payload) != recoveredTaskSnapshot {
			t.Fatal(tasks)
		}
		all := entries(t, s, sampleCount3)
		if len(all[firstIndex].History) != wantCount5 || len(all[secondIndex].History) != oneRow {
			t.Fatal(all)
		}
		requireOK(t, s.Close())
	}
}
