package network

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"time"
)

// The old v1 records have no network identity and cannot be restored safely.
const (
	localKey             = "network.local_preference.v2"
	textSaveLocal        = "save local IP preferences"
	localFailureCooldown = 30 * time.Second
	maxFailureCooldown   = 5 * time.Minute
	longFailureCooldown  = 2 * time.Minute
	localRetryDelay      = 5 * time.Minute
)

type localCache struct {
	Fingerprint string
	SavedAt     time.Time
	Choices     map[string]LocalChoice
	Alternates  map[string][]LocalChoice
	Failures    map[string]time.Time
}

type ipFailure struct {
	until    time.Time
	delay    time.Duration
	verified bool
}

// Caller holds local.mu. Publish the complete generation as one SQLite value.
func (s *Service) saveLocal(ctx context.Context, choices map[string]LocalChoice, alternates map[string][]LocalChoice) error {
	l := &s.local
	now := time.Now()
	// Only persist a revoked verified preference. Raw system answers and
	// repeated-failure state belong to this process and network.
	failures := make(map[string]time.Time)
	for key, f := range l.failures {
		if f.verified && now.Before(f.until) {
			failures[key] = f.until
		}
	}
	cache := localCache{Fingerprint: l.fingerprint, SavedAt: now, Failures: failures,
		Choices: maps.Clone(choices), Alternates: maps.Clone(alternates)}
	maps.DeleteFunc(cache.Choices, func(_ string, c LocalChoice) bool { return c.sessionOnly })
	for host, backups := range alternates {
		cache.Alternates[host] = slices.DeleteFunc(slices.Clone(backups), func(c LocalChoice) bool { return c.sessionOnly })
	}
	err := s.Hosts.store.Put(ctx, localKey, cache)
	l.dirty = err != nil
	return err
}

func (s *Service) flushLocal() {
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.dirty || s.Hosts == nil || s.Hosts.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), budgetSaveSeconds*time.Second)
	defer cancel()
	if err := s.saveLocal(ctx, l.choices, l.alternates); err != nil {
		slog.Warn(textSaveLocal, fieldError, err)
	}
}

func validLocalChoice(host string, c LocalChoice, saved, now time.Time) bool {
	ip, err := netip.ParseAddr(c.IP)
	if err != nil || ip.Zone() != emptyString || ip.Unmap().String() != c.IP || !publicIP(ip) ||
		c.Checked.IsZero() || c.Checked.After(saved) || !now.Before(c.Until) || c.Until.After(saved.Add(probeLifetimeMinutes*time.Minute)) ||
		len(c.Samples) == emptyCount || len(c.Samples) > probeSamples || c.Median() <= noLatency {
		return false
	}
	switch c.Level {
	case codeLocalBusiness:
		return true
	case codeLocalCdn:
		return host == releaseAssetsHost || host == objectsHost
	case textHttps:
		return host != apiHost
	default:
		return false
	}
}

// RestoreLocal runs before desktop requests start. Never perform DNS or
// probes here. A restored set is immediately due for background verification.
func (s *Service) RestoreLocal(ctx context.Context) error {
	if !s.MappingEnabled() {
		return nil
	}
	var cache localCache
	err := s.Hosts.store.Get(ctx, localKey, &cache)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	key, _ := localNetwork()
	now := time.Now()
	if key == emptyString || key != cache.Fingerprint || now.Before(cache.SavedAt) ||
		now.Sub(cache.SavedAt) >= probeLifetimeMinutes*time.Minute {
		return nil
	}
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fingerprint, l.last = key, now.Round(stripMonotonic)
	l.choices = make(map[string]LocalChoice)
	l.alternates = make(map[string][]LocalChoice)
	for id, until := range cache.Failures {
		if now.Before(until) && !until.After(now.Add(maxFailureCooldown)) {
			if l.failures == nil {
				l.failures = make(map[string]ipFailure)
			}
			l.failures[id] = ipFailure{until: until, verified: true}
		}
	}
	for _, host := range CandidateHosts() {
		for _, c := range append([]LocalChoice{cache.Choices[host]}, cache.Alternates[host]...) {
			if !validLocalChoice(host, c, cache.SavedAt, now) || now.Before(l.failures[host+slash+c.IP].until) {
				continue
			}
			if l.choices[host].IP == emptyString {
				l.choices[host] = c
			} else if c.IP != l.choices[host].IP && !slices.ContainsFunc(l.alternates[host], func(a LocalChoice) bool { return a.IP == c.IP }) {
				l.alternates[host] = append(l.alternates[host], c)
			}
			if c.Until.After(l.verifiedUntil) {
				l.verifiedUntil = c.Until
			}
			if len(l.alternates[host]) >= maxProbeAttempts-singleItem {
				break
			}
		}
	}
	return nil
}

func (s *Service) LocalSelectionDue(now time.Time) bool {
	if !s.MappingEnabled() {
		return false
	}
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.active == nil && !now.Before(l.nextStart) && !now.Before(l.refreshAt)
}

func (l *localSelection) promote(host string, now time.Time) {
	delete(l.choices, host)
	delete(l.trials, host)
	kept := slices.DeleteFunc(l.alternates[host], func(c LocalChoice) bool { return !now.Before(c.Until) })
	if len(kept) > emptyCount {
		l.choices[host] = kept[firstIndex]
		l.alternates[host] = kept[singleItem:]
	} else {
		delete(l.alternates, host)
	}
}

func (s *Service) localCooling(host, ip string) bool {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	return time.Now().Before(s.local.failures[host+slash+ip].until)
}

// Reuse a successful verification only while fresh DNS answers still
// contain the address. A DNS refresh alone never renews the HTTPS check.
func (s *Service) refreshSessionChoices(host string) {
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.choices[host]
	if !ok {
		return
	}
	s.dns.mu.Lock()
	entry := s.dns.entries[host]
	if entry == nil {
		s.dns.mu.Unlock()
		return
	}
	ips, until := entry.ips, entry.until
	s.dns.mu.Unlock()
	now := time.Now()
	update := func(c *LocalChoice) {
		if !c.sessionOnly || !now.Before(c.Until) {
			return
		}
		if !slices.Contains(ips, netip.MustParseAddr(c.IP)) {
			c.Until = now
			return
		}
		c.Until = until
		if limit := c.Checked.Add(probeLifetimeMinutes * time.Minute); limit.Before(until) {
			c.Until = limit
		}
	}
	update(&p)
	l.choices[host] = p
	for i := range l.alternates[host] {
		update(&l.alternates[host][i])
	}
}

func (s *Service) localCandidates(host string) []string {
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	var ips []string
	if c := l.choices[host]; c.IP != emptyString && now.Before(c.Until) {
		ips = append(ips, c.IP)
	}
	for _, c := range l.alternates[host] {
		if c.IP != emptyString && now.Before(c.Until) {
			ips = append(ips, c.IP)
		}
	}
	return ips
}

// Keep the existing TLS quarantine separate from TCP and handshake timeouts.
// Only the desktop worker writes promoted preferences to disk.
func (s *Service) rejectAddress(host, ip string, retryable bool) {
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	id := host + slash + ip
	f := l.failures[id]
	if now.Before(f.until) {
		return
	}
	delay := time.Minute
	if retryable {
		switch f.delay {
		case noDelay:
			delay = localFailureCooldown
		case localFailureCooldown:
			delay = time.Minute
		case time.Minute:
			delay = longFailureCooldown
		default:
			delay = maxFailureCooldown
		}
		f.delay = delay
	}
	if l.failures == nil {
		l.failures = make(map[string]ipFailure)
	}
	f.until = now.Add(delay)
	if l.choices[host].IP == ip {
		f.verified = !l.choices[host].sessionOnly
		l.promote(host, now)
	} else {
		backups := l.alternates[host]
		i := slices.IndexFunc(backups, func(c LocalChoice) bool { return c.IP == ip })
		if i < firstIndex {
			l.failures[id] = f
			return
		}
		f.verified = !backups[i].sessionOnly
		l.alternates[host] = slices.Delete(backups, i, i+singleItem)
	}
	l.failures[id] = f
	l.refreshAt = time.Time{}
	l.dirty = true
}

func (s *Service) clearFailure(host, ip string) {
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	id := host + slash + ip
	if l.failures[id].verified {
		l.dirty = true
	}
	delete(l.failures, id)
}
