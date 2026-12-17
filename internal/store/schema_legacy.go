package store

// Original migrations for existing databases only. Fresh databases start at v7.
const sqlCreateSettings = `CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value BLOB NOT NULL);
	CREATE TABLE IF NOT EXISTS tasks (id TEXT PRIMARY KEY, payload BLOB NOT NULL);`

const sqlCreateLibraryEntries = `CREATE TABLE library_entries (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		repository_id INTEGER UNIQUE CHECK(repository_id > 0),
		repo TEXT NOT NULL COLLATE NOCASE,
		added_at INTEGER NOT NULL,
		removed_at INTEGER,
		tracking INTEGER NOT NULL DEFAULT 1,
		pinned INTEGER NOT NULL DEFAULT 0
	);
	CREATE UNIQUE INDEX provisional_path ON library_entries(repo) WHERE repository_id IS NULL;
	CREATE INDEX repository_path ON library_entries(repo);
	CREATE TABLE download_history (
		task_id TEXT PRIMARY KEY,
		entry_id INTEGER NOT NULL REFERENCES library_entries(id),
		completed_at INTEGER,
		path TEXT NOT NULL,
		tag TEXT NOT NULL,
		release_id INTEGER,
		asset_id INTEGER,
		size INTEGER NOT NULL,
		source TEXT NOT NULL,
		verified INTEGER NOT NULL,
		updated_at TEXT NOT NULL,
		sha256 TEXT NOT NULL,
		digest_source TEXT NOT NULL,
		final_sha256 TEXT NOT NULL
	);
	CREATE INDEX history_recent ON download_history(entry_id, completed_at DESC);
	CREATE TABLE refresh_state (
		entry_id INTEGER NOT NULL REFERENCES library_entries(id) ON DELETE CASCADE,
		kind TEXT NOT NULL,
		next_due_at INTEGER,
		last_attempt_at INTEGER,
		last_success_at INTEGER,
		cooldown_until INTEGER,
		failure_count INTEGER NOT NULL,
		last_error TEXT NOT NULL,
		PRIMARY KEY(entry_id, kind)
	);
	CREATE INDEX refresh_due ON refresh_state(next_due_at);`

const sqlAlterDownloadHistory = `ALTER TABLE download_history ADD COLUMN prerelease INTEGER NOT NULL DEFAULT 0;`

const sqlCreateCategories = `CREATE TABLE library_categories (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL COLLATE NOCASE UNIQUE,
 sort_order INTEGER NOT NULL
);
ALTER TABLE library_entries ADD COLUMN category_id INTEGER REFERENCES library_categories(id) ON DELETE SET NULL;`

const sqlCategoryAppearance = `ALTER TABLE library_categories ADD COLUMN icon TEXT NOT NULL DEFAULT 'folder';
ALTER TABLE library_categories ADD COLUMN color TEXT;`

const sqlSubscriptions = `
CREATE INDEX history_asset ON download_history(entry_id,release_id,asset_id,completed_at DESC);
CREATE TABLE release_subscriptions (
 entry_id INTEGER PRIMARY KEY REFERENCES library_entries(id) ON DELETE CASCADE,
 repository_id INTEGER UNIQUE NOT NULL CHECK(repository_id>0),
 enabled INTEGER NOT NULL DEFAULT 0,
 revision INTEGER NOT NULL CHECK(revision>0),
 config BLOB NOT NULL,
 updated_at INTEGER NOT NULL
);
CREATE TRIGGER stop_subscription AFTER UPDATE OF removed_at ON library_entries
WHEN NEW.removed_at IS NOT NULL BEGIN
 UPDATE release_subscriptions SET enabled=0,revision=revision+1,config='{}' WHERE entry_id=NEW.id;
 DELETE FROM subscription_job_assets WHERE job_id IN (SELECT job_id FROM subscription_scan_jobs WHERE repository_id=NEW.repository_id AND kind='recurring');
 DELETE FROM subscription_scan_jobs WHERE repository_id=NEW.repository_id AND kind='recurring';
END;
CREATE TABLE subscription_scan_jobs (
 job_id TEXT PRIMARY KEY NOT NULL, repository_id INTEGER NOT NULL CHECK(repository_id>0),
 kind TEXT NOT NULL CHECK(kind IN ('recurring','historical')),
 revision INTEGER NOT NULL, status TEXT NOT NULL,
 scope_json BLOB, cursor_json BLOB, recovery_id TEXT, approval_json BLOB,
 retry_at INTEGER, reason TEXT, updated_at INTEGER NOT NULL,
 UNIQUE(job_id, repository_id)
);
CREATE UNIQUE INDEX subscription_active_job ON subscription_scan_jobs(repository_id,kind)
 WHERE status NOT IN ('finished','stopped');
CREATE INDEX subscription_due ON subscription_scan_jobs(status,retry_at);
CREATE TABLE subscription_releases (
 repository_id INTEGER NOT NULL CHECK(repository_id>0),release_id INTEGER NOT NULL CHECK(release_id>0),
 tag TEXT NOT NULL,published_at INTEGER,prerelease INTEGER NOT NULL,
 first_seen_at INTEGER NOT NULL,last_confirmed_at INTEGER,asset_status TEXT NOT NULL DEFAULT 'unknown',
 snapshot BLOB, cursor_json BLOB, next_check_at INTEGER,early_check_at INTEGER,early_check_used INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(repository_id,release_id)
);
CREATE INDEX subscription_check ON subscription_releases(next_check_at);
CREATE TABLE subscription_assets (
 repository_id INTEGER NOT NULL,release_id INTEGER NOT NULL,asset_id INTEGER NOT NULL CHECK(asset_id>0),
 resource BLOB NOT NULL, accepted_fingerprint TEXT, pending_fingerprint TEXT,
 dispatch_epoch INTEGER NOT NULL DEFAULT 0, intent_id TEXT UNIQUE, task_id TEXT,
 state TEXT NOT NULL,reason TEXT,retry_at INTEGER,updated_at INTEGER NOT NULL,
 PRIMARY KEY(repository_id,release_id,asset_id),
 FOREIGN KEY(repository_id,release_id) REFERENCES subscription_releases(repository_id,release_id)
);
CREATE INDEX subscription_task ON subscription_assets(task_id);
CREATE INDEX subscription_retry ON subscription_assets(state,retry_at);
CREATE TABLE subscription_job_assets (
 job_id TEXT NOT NULL,repository_id INTEGER NOT NULL,release_id INTEGER NOT NULL,asset_id INTEGER NOT NULL,
 job_revision INTEGER NOT NULL,rule_revision INTEGER NOT NULL,matched_rule_ids BLOB NOT NULL,
 recovery_id TEXT, candidate_fingerprint TEXT NOT NULL,approval_fingerprint TEXT,confirmed_at INTEGER,
 directory TEXT NOT NULL,directory_layout TEXT NOT NULL,state TEXT NOT NULL,reason TEXT,updated_at INTEGER NOT NULL,
 PRIMARY KEY(job_id,repository_id,release_id,asset_id),
 FOREIGN KEY(job_id,repository_id) REFERENCES subscription_scan_jobs(job_id,repository_id),
 FOREIGN KEY(repository_id,release_id,asset_id) REFERENCES subscription_assets(repository_id,release_id,asset_id)
);
CREATE INDEX subscription_by_job ON subscription_job_assets(job_id,state);
CREATE INDEX subscription_recovery ON subscription_job_assets(recovery_id);
CREATE INDEX subscription_authority ON subscription_job_assets(repository_id,release_id,asset_id);
`
