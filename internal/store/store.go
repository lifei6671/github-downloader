// Package store owns the local SQLite database and its schema migrations.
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
	lock, err := lockData(path + extLock)
	if err != nil {
		return nil, fmt.Errorf(errMsgDataDirectoryIsAlreadyOpenOrUnavailableUseDataDir, err)
	}
	db, err := sql.Open(sqliteDriver, path)
	if err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	db.SetMaxOpenConns(1)
	if err = initialize(db); err != nil {
		return nil, errors.Join(fmt.Errorf(errMsgInitializeDatabase, err), db.Close(), lock.Close())
	}
	return &Store{db: db, lock: lock}, nil
}

// A committed transaction (or one canceled by its context) is already done.
func rollback(tx *sql.Tx, result *error) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		*result = errors.Join(*result, fmt.Errorf(errMsgRollBackTransaction, err))
	}
}

// Close releases the database.
func (s *Store) Close() error { return errors.Join(s.db.Close(), s.lock.Close()) }

// Get reads a JSON value; an absent key returns sql.ErrNoRows.
func (s *Store) Get(ctx context.Context, key string, value any) error {
	var data []byte
	if err := s.db.QueryRowContext(ctx, sqlGetSelectSettings, key).Scan(&data); err != nil {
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
	_, err = s.db.ExecContext(ctx, sqlPutInsertSettings, key, data)
	return err
}

// SaveTask persists a task and its single prefix checkpoint in one row.
func (s *Store) SaveTask(ctx context.Context, id string, task any) error {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, sqlSaveTaskInsertTasks, id, data)
	return err
}

// ClearIndexedTasks removes only tasks with a durable published history.
// A download completed between the caller's reconciliation and this request
// must survive until the next reconciliation.
func (s *Store) ClearIndexedTasks(ctx context.Context, ids []string) (resultIDs []string, returnErr error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &returnErr)
	stmt, err := tx.PrepareContext(ctx, sqlClearIndexedTasksDeleteTasks)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := stmt.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	var removed []string
	for _, id := range ids {
		res, err := stmt.ExecContext(ctx, id)
		if err != nil {
			return nil, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n > 0 {
			removed = append(removed, id)
		}
	}
	return removed, tx.Commit()
}

// Tasks returns the complete durable task snapshots.
func (s *Store) Tasks(ctx context.Context) (snapshots [][]byte, returnErr error) {
	rows, err := s.db.QueryContext(ctx, sqlTasksSelectTasks)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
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

// MappingBytes measures only the payload removed by the clear-mapping action.
func (s *Store) MappingBytes(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, sqlMappingBytesSelectSettings).Scan(&n)
	return n, err
}
