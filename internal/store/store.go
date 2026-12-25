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
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

// Store serializes writes through one database connection.
type Store struct {
	db              *sql.DB
	lock            *os.File
	artworkRevision atomic.Uint64
}

// Open opens or creates the application's database.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), privateDirMode); err != nil {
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
	db.SetMaxOpenConns(maxOpenConnections)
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

// MarketArtworkKey may be replaced even at the same catalog commit.
const MarketArtworkKey = "market/icons"

func (s *Store) ArtworkRevision() uint64 { return s.artworkRevision.Load() }

// Put atomically stores a JSON value.
func (s *Store) Put(ctx context.Context, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, sqlPutInsertSettings, key, data)
	if err == nil && key == MarketArtworkKey {
		s.artworkRevision.Add(oneRow)
	}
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

// PublishedTask identifies the file a completed task actually published.
type PublishedTask struct {
	ID, Path, FinalSHA256            string
	RepositoryID, ReleaseID, AssetID int64
	CompletedAt                      time.Time
}

// ClearIndexedTasks removes only tasks with a matching published history.
// A download completed between the caller's reconciliation and this request
// must survive until the next reconciliation.
func (s *Store) ClearIndexedTasks(ctx context.Context, tasks []PublishedTask) (resultIDs []string, returnErr error) {
	if len(tasks) == emptyCount {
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
	for _, task := range tasks {
		res, err := stmt.ExecContext(ctx, task.ID, task.Path, task.RepositoryID, task.ReleaseID,
			task.AssetID, timestamp(task.CompletedAt), task.FinalSHA256)
		if err != nil {
			return nil, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n > firstIndex {
			removed = append(removed, task.ID)
		}
	}
	return removed, tx.Commit()
}

type TaskSnapshot struct {
	ID      string
	Payload []byte
}

// Tasks retains the storage key so recovery can verify the decoded task owner.
func (s *Store) Tasks(ctx context.Context) (snapshots []TaskSnapshot, returnErr error) {
	rows, err := s.db.QueryContext(ctx, sqlTasksSelectTasks)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	var result []TaskSnapshot
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		// The engine indexes snapshots by their embedded ID. An unresolved
		// legacy row must not shadow another task or resume its partial file.
		if strings.HasPrefix(id, string(legacyTaskPrefix)) && snapshotID(data) != id {
			continue
		}
		result = append(result, TaskSnapshot{ID: id, Payload: data})
	}
	return result, rows.Err()
}

// MappingBytes measures only the payload removed by the clear-mapping action.
func (s *Store) MappingBytes(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, sqlMappingBytesSelectSettings).Scan(&n)
	return n, err
}

const (
	maxOpenConnections = 1
)
