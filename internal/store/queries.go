package store

// library.go
const (
	sqlDownloadEntryInsertLibraryEntries = `INSERT INTO library_entries(repo,repository_id,added_at) VALUES(?,NULLIF(?,0),?)`
	sqlDownloadEntryUpdateLibraryEntries = `UPDATE library_entries SET repository_id=?,repo=? WHERE id=?`
	sqlEntryByRepositoryID               = `SELECT id FROM library_entries WHERE repository_id=?`
	sqlHasEntrySelectLibraryEntries      = `SELECT EXISTS(SELECT 1 FROM library_entries WHERE id=? AND removed_at IS NULL)`
	sqlIdentifySelectLibraryEntries      = `SELECT COALESCE(repository_id,0) FROM library_entries WHERE id=? AND removed_at IS NULL`
	sqlLibrarySelectLibraryEntries       = `SELECT e.id,COALESCE(e.repository_id,0),e.repo,e.tracking,e.pinned,COALESCE(e.category_id,0),e.added_at,
 EXISTS(SELECT 1 FROM library_entries other WHERE other.repo=e.repo AND other.id<>e.id AND other.repository_id IS NOT NULL),
 h.task_id,COALESCE(h.path,''),COALESCE(h.tag,''),COALESCE(h.source,''),COALESCE(h.asset_id,0),COALESCE(h.release_id,0),
 COALESCE(h.size,0),h.completed_at,COALESCE(h.verified,0),COALESCE(h.updated_at,''),COALESCE(h.sha256,''),
 COALESCE(h.digest_source,''),COALESCE(h.final_sha256,''),COALESCE(h.prerelease,0)
 FROM library_entries e LEFT JOIN download_history h ON h.entry_id=e.id
 WHERE e.removed_at IS NULL ORDER BY e.id,h.completed_at DESC,h.task_id`
	sqlAddRepository = `UPDATE library_entries SET repo=?,category_id=NULLIF(?,0),
 added_at=CASE WHEN removed_at IS NULL THEN added_at ELSE ? END,
 tracking=CASE WHEN removed_at IS NULL THEN tracking ELSE 1 END,removed_at=NULL WHERE id=?`
	sqlSharedRepositoryPath           = `SELECT EXISTS(SELECT 1 FROM library_entries WHERE repo=? AND id<>? AND repository_id IS NOT NULL)`
	sqlMergeEntryDeleteLibraryEntries = `DELETE FROM library_entries WHERE id=?`
	sqlMergeEntryInsertRefreshState   = `INSERT INTO refresh_state(entry_id,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error)
 SELECT ?,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error FROM refresh_state WHERE entry_id=?
 ON CONFLICT(entry_id,kind) DO UPDATE SET
 last_success_at=NULLIF(MAX(IFNULL(last_success_at,0),IFNULL(excluded.last_success_at,0)),0),
 cooldown_until=NULLIF(MAX(IFNULL(cooldown_until,0),IFNULL(excluded.cooldown_until,0)),0),
 next_due_at=CASE WHEN excluded.last_attempt_at>IFNULL(last_attempt_at,0) THEN excluded.next_due_at ELSE next_due_at END,
 failure_count=CASE WHEN excluded.last_attempt_at>IFNULL(last_attempt_at,0) THEN excluded.failure_count ELSE failure_count END,
 last_error=CASE WHEN excluded.last_attempt_at>IFNULL(last_attempt_at,0) THEN excluded.last_error ELSE last_error END,
 last_attempt_at=NULLIF(MAX(IFNULL(last_attempt_at,0),IFNULL(excluded.last_attempt_at,0)),0)`
	sqlMergeEntryUpdateDownloadHistory = `UPDATE download_history SET entry_id=? WHERE entry_id=?`
	sqlMergeEntryUpdateLibraryEntries  = `UPDATE library_entries AS dst SET
 added_at=CASE WHEN dst.removed_at IS NOT NULL THEN src.added_at ELSE MIN(dst.added_at,src.added_at) END,
 pinned=dst.pinned OR src.pinned,
 category_id=COALESCE(dst.category_id,src.category_id),
 tracking=(dst.tracking OR dst.removed_at IS NOT NULL) AND src.tracking,
 removed_at=CASE WHEN dst.removed_at < (SELECT MAX(completed_at) FROM download_history WHERE entry_id=src.id) THEN NULL ELSE dst.removed_at END
 FROM library_entries AS src WHERE src.id=? AND dst.id=?`
	sqlRecordDownloadInsertDownloadHistory = `INSERT INTO download_history(task_id,entry_id,completed_at,path,tag,release_id,asset_id,size,source,verified,updated_at,sha256,digest_source,final_sha256,prerelease)
 VALUES(?,?,?,?,?,NULLIF(?,0),NULLIF(?,0),?,?,?,?,?,?,?,?)`
	sqlRecordDownloadSelectDownloadHistory = `SELECT EXISTS (SELECT 1 FROM download_history WHERE task_id=?)`
	sqlRecordDownloadUpdateLibraryEntries  = `UPDATE library_entries SET removed_at=NULL,tracking=1,added_at=? WHERE id=? AND removed_at<?`
	sqlRemoveEntryUpdateLibraryEntries     = `UPDATE library_entries SET removed_at=?,tracking=0 WHERE id=? AND removed_at IS NULL`
	sqlRemovedEntryByName                  = `SELECT id FROM library_entries
 WHERE repo=? AND removed_at>=COALESCE(?,0) ORDER BY removed_at LIMIT 1`
	sqlSetPinnedUpdateLibraryEntries   = `UPDATE library_entries SET pinned=? WHERE id=? AND removed_at IS NULL`
	sqlSetTrackingUpdateLibraryEntries = `UPDATE library_entries SET tracking=? WHERE id=? AND removed_at IS NULL`
	sqlUnambiguousEntryByName          = `SELECT MIN(id) FROM library_entries e WHERE repo=? AND NOT EXISTS (
 SELECT 1 FROM refresh_state f WHERE f.entry_id=e.id AND f.kind='repository' AND f.last_error='identity_changed'
 ) HAVING COUNT(*)=1 AND MAX(removed_at) IS NULL`
	sqlUnidentifiedEntryByName = `SELECT id FROM library_entries WHERE repo=? AND repository_id IS NULL`
)

// refresh.go
const (
	sqlRefreshByEntryAndKind         = " WHERE entry_id=? AND kind=?"
	sqlSaveRefreshInsertRefreshState = `INSERT INTO refresh_state(entry_id,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error)
 VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(entry_id,kind) DO UPDATE SET next_due_at=excluded.next_due_at,last_attempt_at=excluded.last_attempt_at,
 last_success_at=excluded.last_success_at,cooldown_until=excluded.cooldown_until,failure_count=excluded.failure_count,last_error=excluded.last_error`
)

// schema.go
const (
	sqlAlterDownloadHistory = `ALTER TABLE download_history ADD COLUMN prerelease INTEGER NOT NULL DEFAULT 0;`
	sqlConfigureConnection  = `PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=FULL;`
	sqlCreateLibraryEntries = `CREATE TABLE library_entries (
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
	sqlCreateSettings = `CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value BLOB NOT NULL);
	CREATE TABLE IF NOT EXISTS tasks (id TEXT PRIMARY KEY, payload BLOB NOT NULL);`
	sqlReadSchemaVersion = "PRAGMA user_version"
	sqlSetSchemaVersion  = "PRAGMA user_version=%d"
)

// store.go
const (
	sqlClearIndexedTasksDeleteTasks = `DELETE FROM tasks WHERE id=? AND EXISTS (SELECT 1 FROM download_history WHERE task_id=tasks.id)`
	sqlGetSelectSettings            = "SELECT value FROM settings WHERE key=?"
	sqlMappingBytesSelectSettings   = "SELECT coalesce(sum(length(CAST(value AS BLOB))),0) FROM settings WHERE key='hosts'"
	sqlPutInsertSettings            = "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value"
	sqlSaveTaskInsertTasks          = "INSERT INTO tasks(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload"
	sqlTasksSelectTasks             = "SELECT payload FROM tasks ORDER BY rowid"
)
