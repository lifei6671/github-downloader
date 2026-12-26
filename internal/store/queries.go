package store

// library.go
const (
	sqlDownloadEntryInsertLibraryEntries = `INSERT INTO library_entries(repo,repository_id,added_at) VALUES(?,?,?)`
	sqlDownloadEntryUpdateLibraryEntries = `UPDATE library_entries SET repository_id=?,repo=? WHERE id=?`
	sqlEntryByRepositoryID               = `SELECT id FROM library_entries WHERE repository_id=? AND repository_id>0`
	sqlHasEntrySelectLibraryEntries      = `SELECT EXISTS(SELECT 1 FROM active_library_entries WHERE id=?)`
	sqlIdentifySelectLibraryEntries      = `SELECT repository_id FROM active_library_entries WHERE id=?`
	sqlUnconfirmedHistory                = `SELECT EXISTS(
		SELECT 1 FROM library_entries p JOIN library_entries k ON k.id=?2
		WHERE p.id=?1 AND p.repository_id=0 AND p.repo=k.repo AND
		(k.removed_at=-9223372036854775808 OR p.added_at<=k.removed_at)
	)`

	// A removed repository still matters when a path is reused.
	sqlEntryFields = `SELECT e.id,e.repository_id,e.repo,e.tracking,e.pinned,e.category_id,e.added_at,
		EXISTS(SELECT 1 FROM library_entries other
		       WHERE other.repo=e.repo AND other.repository_id>0 AND other.id<>e.id),
		COALESCE(s.enabled,0)`
	sqlEntryTables = ` FROM active_library_entries e
	LEFT JOIN release_subscriptions s ON s.entry_id=e.id AND s.repository_id=e.repository_id`
	sqlEntryOrder     = ` ORDER BY e.id`
	sqlLibraryEntries = sqlEntryFields + sqlEntryTables + sqlEntryOrder
	// Only Last() is needed by maintenance. Preserve the history tie break.
	sqlCheckEntries = sqlEntryFields + `,h.completed_at,h.catalog_origin` + sqlEntryTables + `
 LEFT JOIN download_history h ON h.task_id=(
 SELECT task_id FROM download_history WHERE entry_id=e.id
 ORDER BY completed_at DESC,task_id LIMIT 1)`
	sqlCheckPath      = ` WHERE e.repo=(SELECT repo FROM active_library_entries WHERE id=?)`
	sqlLibraryHistory = `SELECT e.id,h.task_id,h.path,h.tag,h.source,h.asset_id,h.release_id,
		h.size,h.completed_at,h.verified,h.updated_at,h.sha256,h.digest_source,h.final_sha256,h.prerelease,h.catalog_origin,h.expected_sha256
	FROM active_library_entries e JOIN download_history h ON h.entry_id=e.id
	ORDER BY e.id,h.completed_at DESC,h.task_id`
	sqlLibraryPaths         = `SELECT h.path FROM active_library_entries e JOIN download_history h ON h.entry_id=e.id`
	sqlRepositoryIdentities = `SELECT repository_id,repo FROM active_library_entries ORDER BY id`
	sqlKnownRepository      = `SELECT EXISTS(
		SELECT 1 FROM active_library_entries WHERE repository_id=? AND repository_id>0 AND repo=?
	)`
	sqlKnownPath = `SELECT EXISTS(
		SELECT 1 FROM active_library_entries e WHERE e.repo=? AND e.repository_id>0
		AND NOT EXISTS(SELECT 1 FROM library_entries other
		               WHERE other.repo=e.repo AND other.repository_id>0 AND other.id<>e.id)
		AND NOT EXISTS(SELECT 1 FROM refresh_state f
		               WHERE f.entry_id=e.id AND f.kind='repository' AND f.last_error='identity_changed')
	)`

	sqlAddRepository = `UPDATE library_entries SET repo=?,category_id=?,
		added_at=CASE WHEN removed_at=-9223372036854775808 THEN added_at ELSE ? END,
		tracking=tracking OR removed_at<>-9223372036854775808,
		removed_at=-9223372036854775808
	WHERE id=?`
	sqlSharedRepositoryPath           = `SELECT EXISTS(SELECT 1 FROM library_entries WHERE repo=? AND id<>? AND repository_id>0)`
	sqlMergeEntryDeleteLibraryEntries = `DELETE FROM library_entries WHERE id=?`
	sqlMergeEntryInsertRefreshState   = `INSERT INTO refresh_state(
		entry_id,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error)
	SELECT ?,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error
	FROM refresh_state WHERE entry_id=?
	ON CONFLICT(entry_id,kind) DO UPDATE SET
		last_success_at=MAX(last_success_at,excluded.last_success_at),
		cooldown_until=MAX(cooldown_until,excluded.cooldown_until),
		next_due_at=CASE WHEN excluded.last_attempt_at>last_attempt_at THEN excluded.next_due_at ELSE next_due_at END,
		failure_count=CASE WHEN excluded.last_attempt_at>last_attempt_at THEN excluded.failure_count ELSE failure_count END,
		last_error=CASE WHEN excluded.last_attempt_at>last_attempt_at THEN excluded.last_error ELSE last_error END,
		last_attempt_at=MAX(last_attempt_at,excluded.last_attempt_at)`
	sqlMergeEntryUpdateDownloadHistory = `UPDATE download_history SET entry_id=? WHERE entry_id=?`
	sqlMergeEntryUpdateLibraryEntries  = `UPDATE library_entries AS dst SET
		added_at=CASE WHEN dst.removed_at<>-9223372036854775808 THEN src.added_at ELSE MIN(dst.added_at,src.added_at) END,
		pinned=dst.pinned OR src.pinned,
		category_id=CASE WHEN dst.category_id=0 THEN src.category_id ELSE dst.category_id END,
		tracking=(dst.tracking OR dst.removed_at<>-9223372036854775808) AND src.tracking,
		removed_at=CASE WHEN EXISTS(SELECT 1 FROM download_history WHERE entry_id=src.id AND completed_at>dst.removed_at)
		                THEN -9223372036854775808 ELSE dst.removed_at END
	FROM library_entries AS src WHERE src.id=? AND dst.id=?`
	sqlRecordDownloadInsertDownloadHistory = `INSERT INTO download_history(
		task_id,entry_id,completed_at,path,tag,release_id,asset_id,size,source,verified,
		updated_at,sha256,digest_source,final_sha256,prerelease,catalog_origin,expected_sha256)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	sqlRecordDownloadSelectDownloadHistory = `SELECT EXISTS(SELECT 1 FROM download_history WHERE task_id=?)`
	sqlRecordDownloadUpdateLibraryEntries  = `UPDATE library_entries SET removed_at=-9223372036854775808,tracking=1,added_at=?
	WHERE id=? AND removed_at<>-9223372036854775808 AND removed_at<?`
	sqlRemoveEntryUpdateLibraryEntries = `UPDATE library_entries SET removed_at=?,tracking=0 WHERE id=? AND removed_at=-9223372036854775808`
	sqlRemovedEntryByName              = `SELECT id FROM library_entries
	WHERE repo=? AND removed_at<>-9223372036854775808 AND removed_at>=? ORDER BY removed_at LIMIT 1`
	sqlSetPinnedUpdateLibraryEntries   = `UPDATE library_entries SET pinned=? WHERE id=? AND removed_at=-9223372036854775808`
	sqlSetTrackingUpdateLibraryEntries = `UPDATE library_entries SET tracking=? WHERE id=? AND removed_at=-9223372036854775808`
	sqlUnambiguousEntryByName          = `SELECT MIN(id) FROM library_entries e WHERE repo=? AND NOT EXISTS (
		SELECT 1 FROM refresh_state f WHERE f.entry_id=e.id AND f.kind='repository' AND f.last_error='identity_changed'
	) HAVING COUNT(*)=1 AND MAX(removed_at)=-9223372036854775808
	AND (?2=-9223372036854775808 OR MAX(added_at)<=?2)`
	sqlUnidentifiedEntryByName = `SELECT id FROM library_entries WHERE repo=? AND repository_id=0`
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
	sqlConfigureConnection = `PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=FULL;`
	sqlReadSchemaVersion   = "PRAGMA user_version"
	sqlSetSchemaVersion    = "PRAGMA user_version=%d"
)

// store.go
const (
	sqlClearIndexedTasksDeleteTasks = `DELETE FROM tasks WHERE id=?1 AND EXISTS (
		SELECT 1 FROM download_history h JOIN library_entries e ON e.id=h.entry_id
		WHERE h.task_id=?1 AND h.path=?2 AND h.path<>''
		  AND (?3=0 OR e.repository_id IN (0,?3))
		  AND (?4=0 OR h.release_id IN (0,?4))
		  AND (?5=0 OR h.asset_id IN (0,?5))
		  AND (?6=-9223372036854775808 OR h.completed_at IN (-9223372036854775808,?6))
		  AND (?7='' OR h.final_sha256 IN ('',?7))
	)`
	sqlGetSelectSettings          = "SELECT value FROM settings WHERE key=?"
	sqlMappingBytesSelectSettings = "SELECT COALESCE((SELECT length(CAST(value AS BLOB)) FROM settings WHERE key='hosts'),0)"
	sqlPutInsertSettings          = "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value"
	sqlSaveTaskInsertTasks        = "INSERT INTO tasks(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload"
	sqlTasksSelectTasks           = "SELECT id,payload FROM tasks WHERE typeof(id)='text' ORDER BY rowid"
)
