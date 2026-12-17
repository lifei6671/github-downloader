package downloader

import (
	"context"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

// One bucket covers all task bodies, including retries and resumed transfers.
// Swapping a bucket wakes old reservations immediately, even at very low rates.
type bandwidth struct {
	current atomic.Pointer[downloadRate]
}

type downloadRate struct {
	limiter *rate.Limiter
	changed chan struct{}
}

func (e *Engine) SetBytesPerSecond(n int64) {
	b := &e.bandwidth
	if old := b.current.Load(); old != nil && old.limiter.Limit() == rate.Limit(n) {
		return
	}
	var next *downloadRate
	if n > firstIndex {
		// Keep the read-ahead per stream small at low speeds.
		chunk := int(min(max(minChunkBytes, n/chunksPerSecond), transferBufferKiB<<kibShift))
		next = &downloadRate{limiter: rate.NewLimiter(rate.Limit(n), chunk), changed: make(chan struct{})}
		next.limiter.AllowN(time.Now(), chunk)
	}
	if old := b.current.Swap(next); old != nil {
		close(old.changed)
	}
}

func (r *downloadRate) wait(ctx context.Context, n int) error {
	now := time.Now()
	res := r.limiter.ReserveN(now, n)
	delay := res.DelayFrom(now)
	if delay <= noDelay {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		res.Cancel()
		return ctx.Err()
	case <-r.changed:
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

const (
	chunksPerSecond = 32
	minChunkBytes   = 1
	noDelay         = 0
)
