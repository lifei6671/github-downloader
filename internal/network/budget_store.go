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
type relayBudgetSnapshot struct {
	Operators map[string]time.Time     `json:"operators,omitempty"`
	Isolation map[string]relayConflict `json:"relay_isolation,omitempty"`
}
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
	b := s.budget
	if b.changed != nil || s.parent != nil {
		return errors.New(errMsgRequestBudgetAlreadyInitialized)
	}
	db := s.Hosts.store
	if err := b.usage.restore(ctx, db); err != nil {
		return fmt.Errorf(errMsgRestoreRequestBudget, err)
	}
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
	var relay relayBudgetSnapshot
	if err := db.Get(ctx, relayBudgetKey, &relay); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf(errMsgRestoreRequestBudget, err)
	}
	if relay.Isolation != nil {
		b.isolation = relay.Isolation
	}
	for group, until := range relay.Operators {
		if until.After(now) {
			b.groupLocked(group).cooling = until
		}
	}
	for _, state := range s.relays {
		if until := b.cooldown[state.status.Host]; until.After(state.cooling) {
			state.cooling = until
		}
	}
	b.changed = make(chan struct{}, signalBuffer)
	stop, done := make(chan struct{}), make(chan struct{})
	b.flush = sync.OnceFunc(func() { close(stop); <-done })
	save := func() bool {
		b.mu.Lock()
		operators := make(map[string]time.Time)
		now := time.Now()
		for name, g := range b.groups {
			if g.cooling.After(now) {
				operators[name] = g.cooling
			}
		}
		// An expired manifest may no longer bind an alias on restart. Keep
		// its last applicable deadline without restoring any relay authority.
		cooldown := make(map[string]time.Time, len(b.cooldown))
		maps.Copy(cooldown, b.cooldown)
		for host, group := range b.operators {
			if until := operators[group]; until.After(cooldown[host]) {
				cooldown[host] = until
			}
		}
		relay := relayBudgetSnapshot{Operators: operators, Isolation: maps.Clone(b.isolation)}
		state := budgetSnapshot{
			Primary:      maps.Clone(b.primary),
			Search:       maps.Clone(b.search),
			Graph:        maps.Clone(b.graph),
			ReserveUntil: b.reserveUntil, Cooldown: cooldown,
		}
		b.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), budgetSaveSeconds*time.Second)
		defer cancel()
		if err := errors.Join(db.Put(ctx, relayBudgetKey, relay), db.Put(ctx, budgetKey, state)); err != nil {
			slog.Warn(textSaveRequestBudget, fieldError, err)
			return false
		}
		return true
	}
	go func() {
		defer close(done)
		var retry <-chan time.Time
		for {
			select {
			case <-b.changed:
			case <-retry:
			case <-stop:
				select {
				case <-b.changed:
					save()
				default:
					if retry != nil {
						save()
					}
				}
				return
			}
			if save() {
				retry = nil
			} else {
				retry = time.After(budgetSaveSeconds * time.Second)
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
	relayBudgetKey    = "network_relay_budget_v1"
)
