package network

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"
)

const budgetKey = "network_request_budget"

// Only public hostnames and timestamps are persisted. Do not record request
// paths, IP addresses, repository identities, or headers.
type budgetSnapshot struct {
	API          window               `json:"api"`
	Web          window               `json:"web"`
	Icons        window               `json:"icons"`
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
	b.api, b.web, b.icons = snapshot.API, snapshot.Web, snapshot.Icons
	b.reserveUntil, b.cooldown = snapshot.ReserveUntil, snapshot.Cooldown
	b.changed = make(chan struct{}, 1)
	stop, done := make(chan struct{}), make(chan struct{})
	b.flush = sync.OnceFunc(func() { close(stop); <-done })
	save := func() {
		b.mu.Lock()
		state := budgetSnapshot{
			API: slices.Clone(b.api), Web: slices.Clone(b.web), Icons: slices.Clone(b.icons),
			ReserveUntil: b.reserveUntil, Cooldown: maps.Clone(b.cooldown),
		}
		b.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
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
