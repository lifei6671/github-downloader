package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

const (
	sqlReadSettings     = `SELECT key,value FROM settings WHERE key IN (SELECT value FROM json_each(?))`
	sqlMissingDownloads = `SELECT value FROM json_each(?) AS ids
 WHERE NOT EXISTS (SELECT 1 FROM download_history h WHERE h.task_id=ids.value)`
)

// Settings contains only the requested keys. A nil value denotes a known
// miss. A key outside the batch has not been checked.
type Settings map[string][]byte

func (m Settings) Get(key string, dst any) error {
	raw := m[key]
	if raw == nil {
		return sql.ErrNoRows
	}
	return json.Unmarshal(raw, dst)
}

func (s *Store) ReadSettings(ctx context.Context, keys []string, values Settings) error {
	if len(keys) == emptyCount {
		return ctx.Err()
	}
	data, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, sqlReadSettings, string(data))
	if err != nil {
		return err
	}
	defer rows.Close()
	for _, key := range keys {
		values[key] = nil
	}
	for rows.Next() {
		var key string
		var raw []byte
		if err = rows.Scan(&key, &raw); err != nil {
			return err
		}
		values[key] = raw
	}
	return rows.Err()
}

// MissingDownloads skips previously indexed tasks. RecordDownload still
// checks the task ID inside the write transaction.
func (s *Store) MissingDownloads(ctx context.Context, ids []string) (map[string]bool, error) {
	if len(ids) == emptyCount {
		return nil, nil
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, sqlMissingDownloads, string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	missing := make(map[string]bool)
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		missing[id] = true
	}
	return missing, rows.Err()
}
