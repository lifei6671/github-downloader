package store

import (
	"database/sql"
	"encoding/json"
	"strconv"
	"time"
)

type legacyKeyPrefix string

const (
	legacySettingPrefix legacyKeyPrefix = "legacy-null:setting:"
	legacyTaskPrefix    legacyKeyPrefix = "legacy-null:task:"
	legacyHistoryPrefix legacyKeyPrefix = "legacy-null:history:"
	legacyKeySuffix                     = ":"
	legacyCompleted                     = "Completed"

	sqlMissingSettings = "SELECT rowid FROM settings WHERE key IS NULL"
	sqlMissingTasks    = "SELECT rowid FROM tasks WHERE id IS NULL"
	sqlMissingHistory  = "SELECT rowid FROM download_history WHERE task_id IS NULL"
	sqlRepairSetting   = `UPDATE settings SET key=?1 WHERE rowid=?2
		AND NOT EXISTS(SELECT 1 FROM settings WHERE key=?1)`
	sqlRepairTask = `UPDATE tasks SET id=?1 WHERE rowid=?2
		AND NOT EXISTS(SELECT 1 FROM tasks WHERE id=?1 OR id=CAST(?1 AS BLOB))`
	sqlRepairHistory = `UPDATE download_history SET task_id=?1 WHERE rowid=?2
		AND NOT EXISTS(SELECT 1 FROM download_history WHERE task_id=?1)
		AND NOT EXISTS(SELECT 1 FROM tasks WHERE id=?1)`

	sqlLegacyTasks   = `SELECT rowid,CASE WHEN typeof(id)='blob' THEN '' ELSE id END,payload FROM tasks`
	sqlLegacyHistory = `SELECT h.rowid,h.path,e.repository_id,h.release_id,h.asset_id,h.completed_at,h.size,h.final_sha256
		FROM download_history h JOIN library_entries e ON e.id=h.entry_id `
	sqlLegacyByID     = sqlLegacyHistory + `WHERE h.task_id=?`
	sqlLegacyUnlinked = sqlLegacyHistory + `WHERE h.task_id IS NULL`
	sqlLinkHistory    = `UPDATE download_history SET task_id=? WHERE rowid=? AND task_id IS NULL`
	// SQLite orders BLOBs after text. Start at the empty BLOB in the key index.
	sqlNormalizeBlobTask = `UPDATE tasks AS t SET id=CAST(t.id AS TEXT)
		WHERE t.id>=X'' AND typeof(t.id)='blob'
		AND NOT EXISTS(SELECT 1 FROM tasks WHERE id=CAST(t.id AS TEXT))`
	sqlNeedsLegacyLinks = "SELECT EXISTS(" + sqlMissingTasks + ") OR EXISTS(" + sqlMissingHistory + ")"
)

func snapshotID(payload []byte) string {
	var snapshot struct{ ID string }
	if json.Unmarshal(payload, &snapshot) != nil {
		return emptyString
	}
	return snapshot.ID
}

// Only a completed, fully identified file can establish a missing link.
// The downloader owns full decoding and checkpoint validation on startup.
type legacyFile struct {
	path                                  string
	repo, release, asset, completed, size int64
}

type legacyTask struct {
	rowid                        int64
	key                          sql.NullString
	ID, State, Path, FinalSHA256 string
	CompletedAt                  time.Time
	Resource                     struct{ RepositoryID, ReleaseID, AssetID, Size int64 }
}

func (t legacyTask) file() (legacyFile, bool) {
	r := t.Resource
	f := legacyFile{t.Path, r.RepositoryID, r.ReleaseID, r.AssetID, timestamp(t.CompletedAt), r.Size}
	return f, t.State == legacyCompleted && t.Path != emptyString && !t.CompletedAt.IsZero() &&
		r.RepositoryID > unsetID && r.ReleaseID > unsetID && r.AssetID > unsetID
}

func readLegacyTasks(tx *sql.Tx) ([]legacyTask, map[string]int, error) {
	rows, err := tx.Query(sqlLegacyTasks)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var tasks []legacyTask
	claims := make(map[string]int)
	for rows.Next() {
		var t legacyTask
		var payload []byte
		if err = rows.Scan(&t.rowid, &t.key, &payload); err != nil {
			return nil, nil, err
		}
		if err = json.Unmarshal(payload, &t); err != nil {
			claims[snapshotID(payload)]++
			continue
		}
		claims[t.ID]++
		if t.ID != emptyString && (!t.key.Valid || t.key.String == t.ID && t.State == legacyCompleted) {
			tasks = append(tasks, t)
		}
	}
	return tasks, claims, rows.Err()
}

type legacyHistory struct {
	rowid int64
	file  legacyFile
	final string
}

func (h *legacyHistory) scan(row interface{ Scan(...any) error }) error {
	f := &h.file
	var repo, release, asset, completed sql.NullInt64
	err := row.Scan(&h.rowid, &f.path, &repo, &release, &asset, &completed, &f.size, &h.final)
	f.repo, f.release, f.asset = repo.Int64, release.Int64, asset.Int64
	f.completed = noTimestamp
	if completed.Valid {
		f.completed = completed.Int64
	}
	return err
}

func unlinkedHistory(tx *sql.Tx) (map[legacyFile]legacyHistory, error) {
	rows, err := tx.Query(sqlLegacyUnlinked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make(map[legacyFile]legacyHistory)
	for rows.Next() {
		var h legacyHistory
		if err = h.scan(rows); err != nil {
			return nil, err
		}
		if _, duplicate := history[h.file]; duplicate {
			// Multiple histories for the same file cannot be attributed safely.
			history[h.file] = legacyHistory{}
		} else {
			history[h.file] = h
		}
	}
	return history, rows.Err()
}

func (h legacyHistory) matches(t legacyTask) bool {
	file, ok := t.file()
	return ok && h.file == file && (h.final == emptyString || t.FinalSHA256 == emptyString || h.final == t.FinalSHA256)
}

func restoreLegacyLinks(tx *sql.Tx) (map[string]int, error) {
	tasks, claims, err := readLegacyTasks(tx)
	if err != nil {
		return nil, err
	}
	history, err := unlinkedHistory(tx)
	if err != nil {
		return nil, err
	}
	// Count both directions before writing. A second candidate invalidates
	// the match, regardless of the order in which SQLite returned the rows.
	owners := make(map[legacyFile]string)
	for _, t := range tasks {
		if !t.key.Valid && claims[t.ID] != oneRow {
			continue
		}
		f, complete := t.file()
		h, candidate := history[f]
		if t.key.Valid && (!complete || !candidate) {
			continue
		}
		var existing legacyHistory
		err = existing.scan(tx.QueryRow(sqlLegacyByID, t.ID))
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		indexed := err == nil
		if !t.key.Valid {
			if indexed && !existing.matches(t) {
				continue
			}
			ok, err := assignLegacyKey(tx, sqlRepairTask, t.ID, t.rowid)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if indexed || !candidate || !h.matches(t) {
			continue
		}
		if _, duplicate := owners[f]; duplicate {
			owners[f] = emptyString
		} else {
			owners[f] = t.ID
		}
	}
	for file, id := range owners {
		if id != emptyString {
			if _, err = tx.Exec(sqlLinkHistory, id, history[file].rowid); err != nil {
				return nil, err
			}
		}
	}
	return claims, nil
}

func missingRowIDs(tx *sql.Tx, query string) ([]int64, error) {
	rows, err := tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func assignLegacyKey(tx *sql.Tx, query, id string, rowid int64) (bool, error) {
	result, err := tx.Exec(query, id, rowid)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == oneRow, err
}

// Earlier SQLite rowid tables allowed multiple NULL text primary keys.
// Repair only those keys, inside the same transaction as the v7 rebuild.
func repairLegacyKeys(tx *sql.Tx) error {
	// A text key already in use owns its checkpoint. Keep any conflicting
	// BLOB key unchanged and out of the engine's string-keyed task list.
	if _, err := tx.Exec(sqlNormalizeBlobTask); err != nil {
		return err
	}
	var needed bool
	if err := tx.QueryRow(sqlNeedsLegacyLinks).Scan(&needed); err != nil {
		return err
	}
	var claims map[string]int
	if needed {
		var err error
		claims, err = restoreLegacyLinks(tx)
		if err != nil {
			return err
		}
	}
	for _, table := range []struct {
		selectRows, update string
		prefix             legacyKeyPrefix
	}{
		{sqlMissingSettings, sqlRepairSetting, legacySettingPrefix},
		{sqlMissingTasks, sqlRepairTask, legacyTaskPrefix},
		{sqlMissingHistory, sqlRepairHistory, legacyHistoryPrefix},
	} {
		ids, err := missingRowIDs(tx, table.selectRows)
		if err != nil {
			return err
		}
		for _, rowid := range ids {
			base := string(table.prefix) + strconv.FormatInt(rowid, decimalBase)
			for id := base; ; id += legacyKeySuffix {
				if table.prefix != legacySettingPrefix && claims[id] != emptyCount {
					continue
				}
				ok, err := assignLegacyKey(tx, table.update, id, rowid)
				if err != nil {
					return err
				}
				if ok {
					break
				}
			}
		}
	}
	return nil
}
