package network

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"time"
)

// The old v1 records have no network identity and cannot be restored safely.
const (
	localKey             = "network.local_preference.v2"
	textSaveLocal        = "save local IP preferences"
	localFailureCooldown = time.Minute
	localRetryDelay      = 5 * time.Minute
)

type localCache struct {
	Fingerprint string
	SavedAt     time.Time
	Choices     map[string]LocalChoice
	Alternates  map[string][]LocalChoice
	Failures    map[string]time.Time
}

// Caller holds local.mu. Publish the complete generation as one SQLite value.
func (s *Service) saveLocal(ctx context.Context, choices map[string]LocalChoice, alternates map[string][]LocalChoice) error {
	l := &s.local
	now := time.Now()
	for key, until := range l.failures {
		if !now.Before(until) {
			delete(l.failures, key)
		}
	}
	err := s.Hosts.store.Put(ctx, localKey, localCache{
		Fingerprint: l.fingerprint, SavedAt: now, Choices: choices, Alternates: alternates, Failures: l.failures,
	})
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
		if now.Before(until) && !until.After(now.Add(localFailureCooldown)) {
			if l.failures == nil {
				l.failures = make(map[string]time.Time)
			}
			l.failures[id] = until
		}
	}
	for _, host := range CandidateHosts() {
		for _, c := range append([]LocalChoice{cache.Choices[host]}, cache.Alternates[host]...) {
			if !validLocalChoice(host, c, cache.SavedAt, now) || now.Before(l.failures[host+slash+c.IP]) {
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
	return time.Now().Before(s.local.failures[host+slash+ip])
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

// A failed cached route is removed before the next request. The desktop
// worker persists the change outside the connection's latency budget.
func (s *Service) rejectLocal(host, ip string) bool {
	l := &s.local
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.choices[host].IP == ip {
		l.promote(host, now)
	} else {
		backups := l.alternates[host]
		kept := slices.DeleteFunc(backups, func(c LocalChoice) bool { return c.IP == ip })
		if len(backups) == len(kept) {
			return false
		}
		l.alternates[host] = kept
	}
	if l.failures == nil {
		l.failures = make(map[string]time.Time)
	}
	l.failures[host+slash+ip] = now.Add(localFailureCooldown)
	l.refreshAt = time.Time{}
	l.dirty = true
	return true
}
