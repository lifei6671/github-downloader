package network

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

type billingMode uint8

const (
	billConservatively billingMode = iota
	billAtStart
	billByTransfer
	relayUsageKey = "network_relay_usage_v1"
)

// Operator limits are part of the local service terms, never supplied by
// relays.json. An absent declaration imposes no additional limit.
type dailyLimit struct {
	Requests, Bytes int64
	Zone            *time.Location
	Mode            billingMode
	GlobalOnly      bool
}

// There are no confirmed daily limits for the current built-ins.
var declaredRelayLimits = map[string]dailyLimit{}

// Each reservation has a single identity even after a merge or split.
// The debit follows all affected scopes until the provider's reset.
type dailyCharge struct {
	Groups, Hosts        []string
	Reset                time.Time
	Requests, Used, Held int64
	Mode                 billingMode
}

type relayUsage struct {
	mu     sync.Mutex
	limits map[string]dailyLimit
	rows   []*dailyCharge
	db     *store.Store
}

func (u *relayUsage) restore(ctx context.Context, db *store.Store) error {
	u.db = db
	if len(u.limits) == emptyCount {
		return nil
	}
	err := db.Get(ctx, relayUsageKey, &u.rows)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	u.roll(time.Now())
	// The previous process cannot settle an outstanding reservation.
	for _, row := range u.rows {
		row.Used += row.Held
		row.Held = emptyCount
	}
	return u.save(ctx)
}

func (u *relayUsage) save(ctx context.Context) error {
	if u.db == nil {
		return nil
	}
	return u.db.Put(ctx, relayUsageKey, u.rows)
}

func (u *relayUsage) roll(now time.Time) {
	u.rows = slices.DeleteFunc(u.rows, func(row *dailyCharge) bool {
		if now.Before(row.Reset) {
			return false
		}
		if row.Held == emptyCount || row.Mode == billAtStart {
			return true
		}
		row.Requests, row.Used = emptyCount, emptyCount
		for !now.Before(row.Reset) {
			row.Reset = row.Reset.AddDate(emptyCount, emptyCount, singleItem)
		}
		return false
	})
}

func (u *relayUsage) bind(host, group string) {
	if len(u.limits) == emptyCount {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, row := range u.rows {
		hasHost, hasGroup := slices.Contains(row.Hosts, host), slices.Contains(row.Groups, group)
		if hasHost && !hasGroup {
			row.Groups = append(row.Groups, group)
		}
		if hasGroup && !hasHost {
			row.Hosts = append(row.Hosts, host)
		}
	}
}

// Read the same quota as the eventual reservation. Merely selecting
// candidates must not create reservations or perform database writes.
func (u *relayUsage) available(src RelaySource, size int64, now time.Time) bool {
	if len(u.limits) == emptyCount {
		return true
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.roll(now)
	_, _, err := u.checkLocked(src, size)
	return err == nil
}

func (u *relayUsage) checkLocked(src RelaySource, size int64) (dailyLimit, []string, error) {
	limit, ok := u.limits[src.Group]
	var bytes, requests int64
	groups := []string{src.Group}
	for _, row := range u.rows {
		if !slices.Contains(row.Groups, src.Group) && !slices.Contains(row.Hosts, src.Host) {
			continue
		}
		if !ok {
			// A renamed scope cannot escape an existing window.
			limit, ok = u.limits[row.Groups[firstIndex]]
		}
		// Keep a single debit visible from both sides of a split.
		for _, group := range row.Groups {
			if !slices.Contains(groups, group) {
				groups = append(groups, group)
			}
		}
		bytes += row.Used + row.Held
		requests += row.Requests
	}
	if !ok {
		return dailyLimit{}, nil, nil
	}
	if limit.GlobalOnly || limit.Zone == nil || limit.Requests > emptyCount && requests >= limit.Requests ||
		limit.Bytes > emptyCount && (size <= emptyCount || size > limit.Bytes-bytes) {
		return dailyLimit{}, nil, errNoAvailableRelay
	}
	return limit, groups, nil
}

func (b *requestBudget) reserveUsage(ctx context.Context, src RelaySource, size int64, now time.Time) (*usageBody, error) {
	u := &b.usage
	if len(u.limits) == emptyCount {
		return nil, nil
	}
	b.mu.Lock()
	var hosts []string
	for host, group := range b.operators {
		if group == src.Group {
			hosts = append(hosts, host)
		}
	}
	b.mu.Unlock()
	if !slices.Contains(hosts, src.Host) {
		hosts = append(hosts, src.Host)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.roll(now)
	limit, groups, err := u.checkLocked(src, size)
	if err != nil || len(groups) == emptyCount {
		return nil, err
	}
	if limit.Bytes == emptyCount {
		size = emptyCount
	}
	year, month, day := now.In(limit.Zone).Date()
	reset := time.Date(year, month, day+singleItem, emptyCount, emptyCount, emptyCount, emptyCount, limit.Zone)
	row := &dailyCharge{Groups: groups, Hosts: hosts, Reset: reset, Mode: limit.Mode, Requests: singleItem, Held: size}
	u.rows = append(u.rows, row)
	if err := u.save(ctx); err != nil {
		u.rows = u.rows[:len(u.rows)-singleItem]
		return nil, errors.Join(errNoAvailableRelay, err)
	}
	return &usageBody{usage: u, row: row, bounded: limit.Bytes > emptyCount}, nil
}

type usageBody struct {
	io.ReadCloser
	usage   *relayUsage
	row     *dailyCharge
	bounded bool
	length  int64
	sent    atomic.Bool
	once    sync.Once
	reading sync.Mutex
}

func (b *usageBody) trace(r *http.Request) *http.Request {
	return r.WithContext(httptrace.WithClientTrace(r.Context(), &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				b.sent.Store(true)
			}
		},
	}))
}

func (b *usageBody) Read(p []byte) (int, error) {
	if !b.bounded {
		return b.ReadCloser.Read(p)
	}
	b.reading.Lock()
	defer b.reading.Unlock()
	u := b.usage
	u.mu.Lock()
	left := b.row.Held
	u.mu.Unlock()
	if left == emptyCount {
		if b.length != emptyCount {
			return emptyCount, io.ErrUnexpectedEOF
		}
		return emptyCount, io.EOF
	}
	n, err := b.ReadCloser.Read(p[:min(int64(len(p)), left)])
	b.length -= int64(n)
	u.mu.Lock()
	now := time.Now()
	if !now.Before(b.row.Reset) {
		u.roll(now)
	}
	b.row.Held -= int64(n)
	b.row.Used += int64(n)
	u.mu.Unlock()
	return n, err
}

func (b *usageBody) Close() error {
	var err error
	b.once.Do(func() {
		if b.ReadCloser != nil {
			err = b.ReadCloser.Close()
		}
		b.reading.Lock()
		defer b.reading.Unlock()
		u := b.usage
		u.mu.Lock()
		defer u.mu.Unlock()
		u.roll(time.Now())
		if !b.sent.Load() {
			b.row.Requests = emptyCount
		}
		b.row.Held = emptyCount
		ctx, cancel := context.WithTimeout(context.Background(), budgetSaveSeconds*time.Second)
		defer cancel()
		err = errors.Join(err, u.save(ctx))
	})
	return err
}
