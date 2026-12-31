package network

import (
	"cmp"
	"context"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	resolverTimeout  = resolverSeconds * time.Second
	unknownTTLWindow = selectionCooldownSeconds * time.Second
	dnsRecentWindow  = observationMinutes * time.Minute
)

// Only the small set of admitted service hosts can reach this cache.
// Raw answers are never persisted or treated as verified preferences.
type dnsCache struct {
	proxy   *proxyExit
	mu      sync.Mutex
	entries map[string]*dnsEntry
	slots   chan struct{}
	workers sync.WaitGroup
	closed  bool
	active  bool
	expiry  func(string) map[netip.Addr]time.Time
}

type dnsEntry struct {
	ips                  []netip.Addr
	until, refresh, used time.Time
	query                *dnsQuery
}

type dnsQuery struct {
	done   chan struct{}
	cancel context.CancelFunc
	entry  *dnsEntry
	ips    []netip.Addr
	err    error
}

// MaintainDNS runs at startup and on the desktop worker tick. Never schedule
// a relay here: only a qualified download or an explicit test may use it.
func (s *Service) MaintainDNS(now time.Time) {
	d := &s.dns
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = true
	if p := d.proxy; p != nil {
		host := p.endpoint.Host
		if _, err := netip.ParseAddr(host); p.url != nil && err != nil && host != proxyLocalhost {
			e := d.entry(host)
			if !now.Before(e.refresh) {
				s.startDNSLocked(host, e)
			}
		}
		return
	}
	for host, e := range d.entries {
		if officialHosts[host] || e.query != nil {
			continue
		}
		if now.Sub(e.used) >= dnsRecentWindow {
			delete(d.entries, host)
		} else if (host == ArchiveHost || host == iconHost || host == avatarHost) && !now.Before(e.refresh) {
			s.startDNSLocked(host, e)
		}
	}
	for host := range officialHosts {
		e := d.entry(host)
		if !now.Before(e.refresh) {
			s.startDNSLocked(host, e)
		}
	}
}

func (d *dnsCache) maintained() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.active
}

func (d *dnsCache) entry(host string) *dnsEntry {
	e := d.entries[host]
	if e == nil {
		e = &dnsEntry{}
		d.entries[host] = e
	}
	return e
}

func (d *dnsCache) clear(host string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for h, e := range d.entries {
		if host != emptyString && host != h {
			continue
		}
		if e.query != nil {
			e.query.cancel()
		}
		delete(d.entries, h)
	}
}

func (d *dnsCache) close() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.clear(emptyString)
	d.workers.Wait()
}

// A query belongs to the service. Cancelling a waiter cannot cancel a
// concurrent download's lookup. Removing an entry revokes publication.
func (s *Service) startDNSLocked(host string, e *dnsEntry) *dnsQuery {
	d := &s.dns
	if e.query != nil {
		return e.query
	}
	if d.closed || d.proxy != nil && host != d.proxy.endpoint.Host {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), resolverTimeout)
	q := &dnsQuery{done: make(chan struct{}), cancel: cancel, entry: e}
	e.query = q
	d.workers.Go(func() {
		defer cancel()
		defer close(q.done)
		select {
		case d.slots <- struct{}{}:
			q.ips, q.err = s.lookup(ctx, lookupNetworkIP, host)
			<-d.slots
		case <-ctx.Done():
			q.err = ctx.Err()
		}
		var ttl map[netip.Addr]time.Time
		if q.err == nil {
			ttl = d.expiry(host)
		}
		d.mu.Lock()
		if ctx.Err() != nil {
			q.err = ctx.Err()
		}
		e.query = nil
		now := time.Now()
		e.refresh = now.Add(unknownTTLWindow)
		if q.err != nil {
			d.mu.Unlock()
			return
		}
		e.ips, e.until = cacheableAnswers(q.ips, ttl, now)
		if len(e.ips) > emptyCount {
			e.refresh = e.until.Add(-resolverTimeout)
			if !now.Before(e.refresh) {
				e.refresh = e.until
			}
		}
		d.mu.Unlock()
		s.refreshSessionChoices(host)
	})
	return q
}

// Use the shortest lease in the batch. Unknown TTLs are reusable only in
// memory. A zero TTL or a TUN answer is only for the current lookup.
func cacheableAnswers(ips []netip.Addr, ttl map[netip.Addr]time.Time, now time.Time) ([]netip.Addr, time.Time) {
	var result []netip.Addr
	var until time.Time
	for _, ip := range ips {
		ip = ip.Unmap()
		if !publicIP(ip) || slices.Contains(result, ip) {
			continue
		}
		end, ok := ttl[ip]
		if !ok {
			end = now.Add(unknownTTLWindow)
		}
		if !now.Before(end) {
			continue
		}
		if until.IsZero() || end.Before(until) {
			until = end
		}
		result = appendSystemIP(result, ip)
	}
	return result, until
}

// Keep one slot for the other address family, as in mergeCandidates.
func appendSystemIP(ips []netip.Addr, ip netip.Addr) []netip.Addr {
	if len(ips) < maxCandidates {
		return append(ips, ip)
	}
	if !slices.ContainsFunc(ips, func(a netip.Addr) bool { return a.Is6() == ip.Is6() }) {
		ips[len(ips)-lastIndexOffset] = ip
	}
	return ips
}

func (d *dnsCache) cached(host string) []netip.Addr {
	ips, _ := d.snapshot(host)
	return ips
}

// Return the original lease alongside the immutable answers. Reading the
// cache must not give an address another full window.
func (d *dnsCache) snapshot(host string) ([]netip.Addr, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if e := d.entries[host]; e != nil {
		e.used = time.Now()
		if e.used.Before(e.until) {
			return e.ips, e.until
		}
	}
	return nil, time.Time{}
}

// A cold lookup also consumes this host's one refresh for this asset open.
func (s *Service) queryDNS(host string, a *assetSetup) *dnsQuery {
	if a != nil {
		a.mu.Lock()
		defer a.mu.Unlock()
	}
	if a != nil && a.dnsLeft <= noDelay {
		return nil
	}
	d := &s.dns
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.entry(host)
	e.used = time.Now()
	if a != nil {
		if q := a.queries[host]; q != nil && q.entry == e {
			return q
		}
	}
	q := s.startDNSLocked(host, e)
	if a != nil {
		a.queries[host] = q
	}
	return q
}

func (q *dnsQuery) wait(ctx context.Context) ([]netip.Addr, error) {
	if q == nil {
		return nil, context.Canceled
	}
	select {
	case <-q.done:
		return q.ips, q.err
	default:
	}
	if a, _ := ctx.Value(setupKey{}).(*assetSetup); a != nil {
		a.mu.Lock()
		// Do not start a late wait after the route has been revoked.
		if request, ok := ctx.Value(routeContextKey{}).(context.Context); ok && request.Err() != nil {
			a.mu.Unlock()
			return nil, request.Err()
		}
		if ctx.Err() != nil {
			a.mu.Unlock()
			return nil, ctx.Err()
		}
		left := a.dnsLeft
		if left <= noDelay {
			a.mu.Unlock()
			return nil, context.DeadlineExceeded
		}
		resume := a.pauseLocked()
		start := time.Now()
		finish := sync.OnceFunc(func() {
			a.dnsLeft -= time.Since(start)
			a.resumeDNS = nil
			resume()
		})
		a.resumeDNS = finish
		a.mu.Unlock()
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, left)
		defer func() {
			cancel()
			a.mu.Lock()
			finish()
			a.mu.Unlock()
		}()
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-q.done:
		return q.ips, q.err
	}
}

// Sort only system answers, preserving resolver order when no business
// samples distinguish them. Never move an IP across routing groups.
func (s *Service) systemCandidates(host string, ips []netip.Addr) []netip.Addr {
	var result []netip.Addr
	for _, ip := range ips {
		ip = ip.Unmap()
		if publicIP(ip) && !s.localCooling(host, ip.String()) && !slices.Contains(result, ip) {
			result = appendSystemIP(result, ip)
		}
	}
	if len(result) > singleItem {
		recent := s.recentLatency(host)
		slices.SortStableFunc(result, func(x, y netip.Addr) int {
			a, b := recent[x.String()], recent[y.String()]
			if a == noLatency && b != noLatency {
				return sortAfter
			}
			if b == noLatency && a != noLatency {
				return sortBefore
			}
			return cmp.Compare(a, b)
		})
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if len(result) < maxCandidates && benchmarkRange.Contains(ip) && !slices.Contains(result, ip) {
			result = append(result, ip)
		}
	}
	return result
}

func (s *Service) recentLatency(host string) map[string]time.Duration {
	s.local.mu.Lock()
	since := s.local.since
	s.local.mu.Unlock()
	if cutoff := time.Now().Add(-dnsRecentWindow); since.Before(cutoff) {
		since = cutoff
	}
	recent := map[string]time.Duration{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.recent {
		if o.Host != host || o.Diagnostic || o.At.Before(since) || o.FirstByte <= noLatency {
			continue
		}
		if o.Status >= http.StatusOK && o.Status < http.StatusMultipleChoices {
			recent[o.IP] = o.FirstByte
		}
	}
	return recent
}
