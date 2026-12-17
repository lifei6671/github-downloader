package store

// Rebuild parent tables before children and remove the originals in reverse
// order, with foreign keys enabled throughout the migration transaction.
const sqlMigrateV7 = sqlRenameV6 + sqlTablesV7 + sqlCopyV6 + sqlIndexesV7

const sqlTablesV7 = `
CREATE TABLE settings (
 key TEXT PRIMARY KEY NOT NULL,
 value BLOB NOT NULL
);
CREATE TABLE tasks (
 id TEXT PRIMARY KEY NOT NULL,
 payload BLOB NOT NULL
);

CREATE TABLE library_categories (
 id INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
 name TEXT NOT NULL COLLATE NOCASE,
 sort_order INTEGER NOT NULL,
 icon TEXT NOT NULL DEFAULT 'folder',
 color TEXT NOT NULL DEFAULT ''
);
-- The reserved parent preserves FK checks for unassigned entries.
INSERT INTO library_categories(id,name,sort_order) VALUES(0,'',-1);
CREATE TABLE library_entries (
 id INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
 repository_id INTEGER NOT NULL DEFAULT 0 CHECK(repository_id>=0),
 repo TEXT NOT NULL COLLATE NOCASE,
 added_at INTEGER NOT NULL,
 removed_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 tracking INTEGER NOT NULL DEFAULT 1,
 pinned INTEGER NOT NULL DEFAULT 0,
 category_id INTEGER NOT NULL DEFAULT 0 REFERENCES library_categories(id) ON DELETE SET DEFAULT
);
CREATE TABLE download_history (
 task_id TEXT PRIMARY KEY NOT NULL,
 entry_id INTEGER NOT NULL REFERENCES library_entries(id),
 completed_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 path TEXT NOT NULL,
 tag TEXT NOT NULL,
 release_id INTEGER NOT NULL DEFAULT 0,
 asset_id INTEGER NOT NULL DEFAULT 0,
 size INTEGER NOT NULL,
 source TEXT NOT NULL,
 verified INTEGER NOT NULL,
 updated_at TEXT NOT NULL,
 sha256 TEXT NOT NULL,
 digest_source TEXT NOT NULL,
 final_sha256 TEXT NOT NULL,
 prerelease INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE refresh_state (
 entry_id INTEGER NOT NULL REFERENCES library_entries(id) ON DELETE CASCADE,
 kind TEXT NOT NULL,
 next_due_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 last_attempt_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 last_success_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 cooldown_until INTEGER NOT NULL DEFAULT -9223372036854775808,
 failure_count INTEGER NOT NULL,
 last_error TEXT NOT NULL,
 PRIMARY KEY(entry_id,kind)
);

CREATE TABLE release_subscriptions (
 entry_id INTEGER PRIMARY KEY NOT NULL REFERENCES library_entries(id) ON DELETE CASCADE,
 repository_id INTEGER UNIQUE NOT NULL CHECK(repository_id>0),
 enabled INTEGER NOT NULL DEFAULT 0,
 revision INTEGER NOT NULL CHECK(revision>0),
 config BLOB NOT NULL,
 updated_at INTEGER NOT NULL
);
CREATE TABLE subscription_scan_jobs (
 job_id TEXT PRIMARY KEY NOT NULL,
 repository_id INTEGER NOT NULL CHECK(repository_id>0),
 kind TEXT NOT NULL CHECK(kind IN ('recurring','historical')),
 revision INTEGER NOT NULL,
 status TEXT NOT NULL,
 scope_json BLOB NOT NULL DEFAULT X'',
 cursor_json BLOB NOT NULL DEFAULT X'',
 recovery_id TEXT NOT NULL DEFAULT '',
 approval_json BLOB NOT NULL DEFAULT X'',
 retry_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 reason TEXT NOT NULL DEFAULT '',
 updated_at INTEGER NOT NULL,
 UNIQUE(job_id,repository_id)
);
CREATE TABLE subscription_releases (
 repository_id INTEGER NOT NULL CHECK(repository_id>0),
 release_id INTEGER NOT NULL CHECK(release_id>0),
 tag TEXT NOT NULL,
 published_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 prerelease INTEGER NOT NULL,
 first_seen_at INTEGER NOT NULL,
 last_confirmed_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 asset_status TEXT NOT NULL DEFAULT 'unknown',
 snapshot BLOB NOT NULL DEFAULT X'',
 cursor_json BLOB NOT NULL DEFAULT X'',
 next_check_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 early_check_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 early_check_used INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(repository_id,release_id)
) WITHOUT ROWID;
CREATE TABLE subscription_assets (
 repository_id INTEGER NOT NULL,
 release_id INTEGER NOT NULL,
 asset_id INTEGER NOT NULL CHECK(asset_id>0),
 resource BLOB NOT NULL,
 accepted_fingerprint TEXT NOT NULL DEFAULT '',
 pending_fingerprint TEXT NOT NULL DEFAULT '',
 dispatch_epoch INTEGER NOT NULL DEFAULT 0,
 intent_id TEXT NOT NULL DEFAULT '',
 task_id TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL,
 reason TEXT NOT NULL DEFAULT '',
 retry_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 updated_at INTEGER NOT NULL,
 PRIMARY KEY(repository_id,release_id,asset_id),
 FOREIGN KEY(repository_id,release_id) REFERENCES subscription_releases(repository_id,release_id)
);
CREATE TABLE subscription_job_assets (
 job_id TEXT NOT NULL,
 repository_id INTEGER NOT NULL,
 release_id INTEGER NOT NULL,
 asset_id INTEGER NOT NULL,
 job_revision INTEGER NOT NULL,
 rule_revision INTEGER NOT NULL,
 matched_rule_ids BLOB NOT NULL,
 recovery_id TEXT NOT NULL DEFAULT '',
 candidate_fingerprint TEXT NOT NULL,
 approval_fingerprint TEXT NOT NULL DEFAULT '',
 confirmed_at INTEGER NOT NULL DEFAULT -9223372036854775808,
 directory TEXT NOT NULL,
 directory_layout TEXT NOT NULL,
 state TEXT NOT NULL,
 reason TEXT NOT NULL DEFAULT '',
 updated_at INTEGER NOT NULL,
 PRIMARY KEY(job_id,repository_id,release_id,asset_id),
 FOREIGN KEY(job_id,repository_id) REFERENCES subscription_scan_jobs(job_id,repository_id),
 FOREIGN KEY(repository_id,release_id,asset_id) REFERENCES subscription_assets(repository_id,release_id,asset_id)
);
`

const sqlIndexesV7 = `
CREATE UNIQUE INDEX category_name ON library_categories(name) WHERE id>0;
CREATE INDEX category_order ON library_categories(sort_order,id) WHERE id>0;
CREATE UNIQUE INDEX known_repository ON library_entries(repository_id) WHERE repository_id>0;
CREATE UNIQUE INDEX provisional_path ON library_entries(repo) WHERE repository_id=0;
CREATE INDEX repository_path ON library_entries(repo,repository_id);
CREATE INDEX entry_category ON library_entries(category_id);
CREATE INDEX history_recent ON download_history(entry_id,completed_at DESC,task_id);
CREATE INDEX history_asset ON download_history(entry_id,release_id,asset_id,completed_at DESC);

CREATE VIEW active_library_entries AS
 SELECT * FROM library_entries WHERE removed_at=-9223372036854775808;
` + sqlSubscriptionIndexesV7

const sqlRenameV6 = `
DROP TRIGGER stop_subscription;
ALTER TABLE settings RENAME TO old_settings;
ALTER TABLE tasks RENAME TO old_tasks;
ALTER TABLE library_categories RENAME TO old_library_categories;
ALTER TABLE library_entries RENAME TO old_library_entries;
ALTER TABLE download_history RENAME TO old_download_history;
ALTER TABLE refresh_state RENAME TO old_refresh_state;
ALTER TABLE release_subscriptions RENAME TO old_release_subscriptions;
ALTER TABLE subscription_scan_jobs RENAME TO old_subscription_scan_jobs;
ALTER TABLE subscription_releases RENAME TO old_subscription_releases;
ALTER TABLE subscription_assets RENAME TO old_subscription_assets;
ALTER TABLE subscription_job_assets RENAME TO old_subscription_job_assets;
`

const sqlCopyV6 = `
INSERT INTO settings(key,value)
 SELECT key,value
 FROM old_settings;
INSERT INTO tasks(rowid,id,payload)
 SELECT rowid,id,payload
 FROM old_tasks;
INSERT INTO library_categories(id,name,sort_order,icon,color)
 SELECT id,name,sort_order,icon,COALESCE(color,'')
 FROM old_library_categories;
INSERT INTO library_entries(id,repository_id,repo,added_at,removed_at,tracking,pinned,category_id)
 SELECT id,COALESCE(repository_id,0),repo,added_at,COALESCE(removed_at,-9223372036854775808),tracking,
 pinned,COALESCE(category_id,0)
 FROM old_library_entries;
INSERT INTO download_history(task_id,entry_id,completed_at,path,tag,release_id,asset_id,size,source,verified,updated_at,
 sha256,digest_source,final_sha256,prerelease)
 SELECT task_id,entry_id,COALESCE(completed_at,-9223372036854775808),path,tag,COALESCE(release_id,0),
 COALESCE(asset_id,0),size,source,verified,updated_at,sha256,digest_source,final_sha256,
 prerelease
 FROM old_download_history;
INSERT INTO refresh_state(entry_id,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,
 last_error)
 SELECT entry_id,kind,COALESCE(next_due_at,-9223372036854775808),
 COALESCE(last_attempt_at,-9223372036854775808),COALESCE(last_success_at,-9223372036854775808),
 COALESCE(cooldown_until,-9223372036854775808),failure_count,last_error
 FROM old_refresh_state;
INSERT INTO release_subscriptions(entry_id,repository_id,enabled,revision,config,updated_at)
 SELECT entry_id,repository_id,enabled,revision,config,updated_at
 FROM old_release_subscriptions;
INSERT INTO subscription_scan_jobs(rowid,job_id,repository_id,kind,revision,status,scope_json,cursor_json,recovery_id,
 approval_json,retry_at,reason,updated_at)
 SELECT rowid,job_id,repository_id,kind,revision,status,COALESCE(scope_json,X''),
 COALESCE(cursor_json,X''),COALESCE(recovery_id,''),COALESCE(approval_json,X''),
 COALESCE(retry_at,-9223372036854775808),COALESCE(reason,''),updated_at
 FROM old_subscription_scan_jobs;
INSERT INTO subscription_releases(repository_id,release_id,tag,published_at,prerelease,first_seen_at,last_confirmed_at,
 asset_status,snapshot,cursor_json,next_check_at,early_check_at,early_check_used)
 SELECT repository_id,release_id,tag,COALESCE(published_at,-9223372036854775808),prerelease,
 first_seen_at,COALESCE(last_confirmed_at,-9223372036854775808),asset_status,
 COALESCE(snapshot,X''),COALESCE(cursor_json,X''),COALESCE(next_check_at,-9223372036854775808),
 COALESCE(early_check_at,-9223372036854775808),early_check_used
 FROM old_subscription_releases;
INSERT INTO subscription_assets(repository_id,release_id,asset_id,resource,accepted_fingerprint,pending_fingerprint,
 dispatch_epoch,intent_id,task_id,state,reason,retry_at,updated_at)
 SELECT repository_id,release_id,asset_id,resource,COALESCE(accepted_fingerprint,''),
 COALESCE(pending_fingerprint,''),dispatch_epoch,COALESCE(intent_id,''),COALESCE(task_id,''),
 state,COALESCE(reason,''),COALESCE(retry_at,-9223372036854775808),updated_at
 FROM old_subscription_assets;
INSERT INTO subscription_job_assets(job_id,repository_id,release_id,asset_id,job_revision,rule_revision,matched_rule_ids,
 recovery_id,candidate_fingerprint,approval_fingerprint,confirmed_at,directory,directory_layout,
 state,reason,updated_at)
 SELECT job_id,repository_id,release_id,asset_id,job_revision,rule_revision,matched_rule_ids,
 COALESCE(recovery_id,''),candidate_fingerprint,COALESCE(approval_fingerprint,''),
 COALESCE(confirmed_at,-9223372036854775808),directory,directory_layout,state,
 COALESCE(reason,''),updated_at
 FROM old_subscription_job_assets;
-- Deleted high IDs must never be reused. Keep the original AUTOINCREMENT counters.
DELETE FROM sqlite_sequence WHERE name IN ('library_entries','library_categories');
UPDATE sqlite_sequence SET name='library_entries' WHERE name='old_library_entries';
UPDATE sqlite_sequence SET name='library_categories' WHERE name='old_library_categories';
DROP TABLE old_subscription_job_assets;
DROP TABLE old_subscription_assets;
DROP TABLE old_subscription_releases;
DROP TABLE old_subscription_scan_jobs;
DROP TABLE old_release_subscriptions;
DROP TABLE old_refresh_state;
DROP TABLE old_download_history;
DROP TABLE old_library_entries;
DROP TABLE old_library_categories;
DROP TABLE old_tasks;
DROP TABLE old_settings;
`
