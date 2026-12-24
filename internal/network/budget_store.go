package network

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"
)

const budgetKey = "network_request_budget"

// Quotas are keyed by numeric account ID (zero means anonymous).
// Never persist tokens, paths, IP addresses or raw response headers.
type budgetSnapshot struct {
	Primary      map[int64]Quota      `json:"core,omitempty"`
	Search       map[int64]Quota      `json:"search,omitempty"`
	Graph        map[int64]Quota      `json:"graphql,omitempty"`
	ReserveUntil time.Time            `json:"reserve_until"`
	Cooldown     map[string]time.Time `json:"cooldown"`
}

// RestoreBudget is called once at startup, before starting any network work.
// Writes are coalesced off the request path, and Close drains the last write.
func (s *Service) RestoreBudget(ctx context.Context) error {
	if s.Hosts == nil || s.Hosts.store == nil {
		return nil
	}
	b := &s.budget
	if b.changed != nil {
		return errors.New(errMsgRequestBudgetAlreadyInitialized)
	}
	db := s.Hosts.store
	var snapshot budgetSnapshot
	if err := db.Get(ctx, budgetKey, &snapshot); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf(errMsgRestoreRequestBudget, err)
	}
	b.reserveUntil, b.cooldown = snapshot.ReserveUntil, snapshot.Cooldown
	b.primary, b.search, b.graph = snapshot.Primary, snapshot.Search, snapshot.Graph
	now := time.Now()
	expired := func(_ int64, q Quota) bool { return !q.Reset.After(now) }
	maps.DeleteFunc(b.primary, expired)
	maps.DeleteFunc(b.search, expired)
	maps.DeleteFunc(b.graph, expired)
	maps.DeleteFunc(b.cooldown, func(_ string, until time.Time) bool { return !until.After(now) })
	b.changed = make(chan struct{}, signalBuffer)
	stop, done := make(chan struct{}), make(chan struct{})
	b.flush = sync.OnceFunc(func() { close(stop); <-done })
	save := func() {
		b.mu.Lock()
		state := budgetSnapshot{
			Primary:      maps.Clone(b.primary),
			Search:       maps.Clone(b.search),
			Graph:        maps.Clone(b.graph),
			ReserveUntil: b.reserveUntil, Cooldown: maps.Clone(b.cooldown),
		}
		b.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), budgetSaveSeconds*time.Second)
		defer cancel()
		if err := db.Put(ctx, budgetKey, state); err != nil {
			slog.Warn(textSaveRequestBudget, fieldError, err)
		}
	}
	go func() {
		defer close(done)
		for {
			select {
			case <-b.changed:
				save()
			case <-stop:
				select {
				case <-b.changed:
					save()
				default:
				}
				return
			}
		}
	}()
	return nil
}

func (b *requestBudget) markChanged() {
	select {
	case b.changed <- struct{}{}:
	default:
	}
}

const (
	budgetSaveSeconds = 5
)
