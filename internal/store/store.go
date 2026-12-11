// Package store owns the local SQLite database and its initial schema.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store serializes writes through one database connection.
type Store struct {
	db   *sql.DB
	lock *os.File
}

// Open opens or creates the application's database.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	lock, err := lockData(path + ".lock")
	if err != nil {
		return nil, fmt.Errorf("data directory is already open or unavailable; use --data-dir for another instance: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		lock.Close()
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=FULL;
	CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value BLOB NOT NULL);
	CREATE TABLE IF NOT EXISTS tasks (id TEXT PRIMARY KEY, payload BLOB NOT NULL);
	PRAGMA user_version=1;`)
	if err != nil {
		db.Close()
		lock.Close()
		return nil, fmt.Errorf("initialize database: %w", err)
	}
	return &Store{db: db, lock: lock}, nil
}

// Close releases the database.
func (s *Store) Close() error { return errors.Join(s.db.Close(), s.lock.Close()) }

// Get reads a JSON value; an absent key returns sql.ErrNoRows.
func (s *Store) Get(ctx context.Context, key string, value any) error {
	var data []byte
	if err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&data); err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

// Put atomically stores a JSON value.
func (s *Store) Put(ctx context.Context, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, data)
	return err
}

// SaveTask persists a task and its single prefix checkpoint in one row.
func (s *Store) SaveTask(ctx context.Context, id string, task any) error {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO tasks(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", id, data)
	return err
}

// Tasks returns the complete durable task snapshots.
func (s *Store) Tasks(ctx context.Context) ([][]byte, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM tasks ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result [][]byte
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		result = append(result, data)
	}
	return result, rows.Err()
}
