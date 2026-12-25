package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// RefreshState belongs to one provider-specific resource, e.g. the latest
// tag on the website, the latest REST release, or the REST repository.
type RefreshState struct {
	NextDueAt, LastAttemptAt, LastSuccessAt, CooldownUntil time.Time
	FailureCount                                           int
	LastError                                              string
}

func (s *Store) SaveRefresh(ctx context.Context, id int64, kind string, state RefreshState) error {
	_, err := s.db.ExecContext(ctx, sqlSaveRefreshInsertRefreshState,
		id, kind, timestamp(state.NextDueAt), timestamp(state.LastAttemptAt), timestamp(state.LastSuccessAt), timestamp(state.CooldownUntil), state.FailureCount, state.LastError)
	return err
}

const refreshQuery = `SELECT entry_id,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error FROM refresh_state`

func scanRefresh(row interface{ Scan(...any) error }) (int64, string, RefreshState, error) {
	var id int64
	var kind string
	var state RefreshState
	var next, attempt, success, cooldown int64
	err := row.Scan(&id, &kind, &next, &attempt, &success, &cooldown, &state.FailureCount, &state.LastError)
	state.NextDueAt = instant(next)
	state.LastAttemptAt = instant(attempt)
	state.LastSuccessAt = instant(success)
	state.CooldownUntil = instant(cooldown)
	return id, kind, state, err
}

func (s *Store) Refresh(ctx context.Context, id int64, kind string) (RefreshState, error) {
	_, _, state, err := scanRefresh(s.db.QueryRowContext(ctx, refreshQuery+sqlRefreshByEntryAndKind, id, kind))
	if errors.Is(err, sql.ErrNoRows) {
		return RefreshState{}, nil
	}
	return state, err
}

func (s *Store) RefreshStates(ctx context.Context) (states map[int64]map[string]RefreshState, returnErr error) {
	return s.RefreshStatesFor(ctx, unsetID)
}

const sqlRefreshPath = ` WHERE entry_id IN (SELECT e.id FROM active_library_entries e` + sqlCheckPath + `)`

func (s *Store) RefreshStatesFor(ctx context.Context, id int64) (states map[int64]map[string]RefreshState, returnErr error) {
	query := refreshQuery
	var args []any
	if id != unsetID {
		query += sqlRefreshPath
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, closeErr)
		}
	}()
	result := make(map[int64]map[string]RefreshState)
	for rows.Next() {
		id, kind, state, err := scanRefresh(rows)
		if err != nil {
			return nil, err
		}
		if result[id] == nil {
			result[id] = make(map[string]RefreshState)
		}
		result[id][kind] = state
	}
	return result, rows.Err()
}
