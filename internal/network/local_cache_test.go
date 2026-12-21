package network

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

func cacheHosts(t *testing.T) *Hosts {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	h, err := NewHosts(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func cachedChoice(ip string, now time.Time) LocalChoice {
	return LocalChoice{IP: ip, Source: textHelloGitHub, Level: textHttps, Checked: now,
		Until: now.Add(time.Minute), Samples: []time.Duration{time.Millisecond}}
}

func TestSessionDNSChoiceIsRankedButNotRestored(t *testing.T) {
	h := cacheHosts(t)
	h.snapshot = HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}
	s := New(h, false)
	defer s.Close()
	s.dns.expiry = func(string) map[netip.Addr]time.Time { return nil }
	s.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != githubHost {
			return nil, nil
		}
		return []netip.Addr{netip.MustParseAddr(test8844), netip.MustParseAddr(test1111)}, nil
	}
	s.dialSocket = func(_ context.Context, _, address string) (net.Conn, error) {
		t.Error(address)
		return nil, errors.New(testOffline)
	}
	s.MaintainDNS(time.Now())
	s.dns.workers.Wait()
	_, until := s.dns.snapshot(githubHost)
	for ip, duration := range map[string]time.Duration{test1111: time.Millisecond, test8844: testMilliseconds20 * time.Millisecond, test8888: testMilliseconds40 * time.Millisecond} {
		s.record(Observation{Host: githubHost, IP: ip, Status: http.StatusOK, Duration: duration})
	}
	// Rechecking the same temporary winner must not turn it into a durable one.
	for range wantCount2 {
		s.local.nextStart = time.Time{}
		if err := s.SelectLocal(t.Context(), DoHSelection{}, nil); err != nil {
			t.Fatal(err)
		}
		c := s.LocalChoices()[githubHost]
		if c.IP != test1111 || !c.sessionOnly || !c.Until.Equal(until) || !slices.Equal(s.candidates(githubHost), []string{test1111, test8844, test8888}) {
			t.Fatal(c, s.candidates(githubHost))
		}
	}
	if err := h.Override(t.Context(), githubHost, []string{test9999}); err != nil {
		t.Fatal(err)
	}
	if got := s.candidates(githubHost); got[firstIndex] != test9999 {
		t.Fatal(got)
	}
	checkCache := func() {
		t.Helper()
		var got localCache
		if err := h.store.Get(t.Context(), localKey, &got); err != nil {
			t.Fatal(err)
		}
		backups := got.Alternates[githubHost]
		if len(got.Choices) != emptyCount || len(backups) != singleItem || backups[firstIndex].IP != test8888 || len(got.Failures) != emptyCount {
			t.Fatal(got)
		}
	}
	checkCache()
	s.rejectAddress(githubHost, test1111, true)
	s.flushLocal()
	checkCache()
	restarted := New(h, false)
	defer restarted.Close()
	if err := restarted.RestoreLocal(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := restarted.localCandidates(githubHost); !slices.Equal(got, []string{test8888}) {
		t.Fatal(got)
	}
}

func TestLocalRestartFailoverAndClear(t *testing.T) {
	h := cacheHosts(t)
	now := time.Now()
	key, _ := localNetwork()
	first, backup := cachedChoice(test1111, now), cachedChoice(test8888, now)
	cache := localCache{Fingerprint: key, SavedAt: now, Choices: map[string]LocalChoice{githubHost: first},
		Alternates: map[string][]LocalChoice{githubHost: {backup}}}
	if err := h.store.Put(t.Context(), localKey, cache); err != nil {
		t.Fatal(err)
	}
	h.snapshot = HostsSnapshot{ConfirmedAt: now, Entries: map[string][]string{githubHost: {test1111}}}
	s := New(h, false)
	if err := s.RestoreLocal(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.local.refreshAt = now.Add(time.Minute)
	var attempts []string
	s.dialSocket = func(_ context.Context, _, address string) (net.Conn, error) {
		attempts = append(attempts, address)
		if address == test1111443 {
			return nil, errors.New(testOfficialUnreachable)
		}
		client, peer := net.Pipe()
		return client, peer.Close()
	}
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		t.Fatal(attempts)
		return nil, nil
	}
	conn, err := s.connect(t.Context(), transportTCP, githubHost+httpsPortSuffix, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(attempts, []string{test1111443, test8888443}) || s.localIP(githubHost) != backup.IP || !s.LocalSelectionDue(time.Now()) {
		t.Fatal(attempts, s.LocalChoices())
	}
	s.Close()
	restarted := New(h, false)
	defer restarted.Close()
	if err := restarted.RestoreLocal(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := restarted.candidates(githubHost); !slices.Equal(got, []string{backup.IP}) || !restarted.LocalChoices()[githubHost].Until.Equal(backup.Until) {
		t.Fatal(got, restarted.LocalChoices())
	}
	if got := restarted.NewAccountTransport().accountRoutes(githubHost); !slices.Equal(got, []accountRoute{{backup.IP, DialLocalTCP, DialLocalTLS}, {}}) {
		t.Fatal(got)
	}
	restarted.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	restarted.dialSocket = func(_ context.Context, _, address string) (net.Conn, error) {
		t.Fatal(address)
		return nil, errors.New(testOfficialUnreachable)
	}
	result := restarted.selectHost(t.Context(), githubHost, h.Snapshot(), nil, time.Time{}, LocalChoice{}, nil, false)
	if len(result.Checks) != singleItem || result.Checks[firstIndex].Reason != reasonCooldown {
		t.Fatal(result)
	}
	if err := restarted.ClearLocal(t.Context(), emptyString); err != nil || restarted.LocalSelectionDue(time.Now()) {
		t.Fatal(err, restarted.LocalChoices())
	}
	cleared := New(h, false)
	defer cleared.Close()
	if err := cleared.RestoreLocal(t.Context()); err != nil || cleared.LocalChoices() != nil {
		t.Fatal(err, cleared.LocalChoices())
	}
}

func TestLocalRestoreValidatesCache(t *testing.T) {
	h := cacheHosts(t)
	now := time.Now()
	key, _ := localNetwork()
	expired := cachedChoice(test1111, now.Add(-time.Minute))
	valid := cachedChoice(test8888, now)
	cache := localCache{Fingerprint: key, SavedAt: now, Choices: map[string]LocalChoice{githubHost: expired, apiHost: valid},
		Alternates: map[string][]LocalChoice{githubHost: {cachedChoice(test127001, now), cachedChoice(test1981807, now), valid, valid}}}
	check := func(disabled bool, want string) {
		t.Helper()
		if err := h.store.Put(t.Context(), localKey, cache); err != nil {
			t.Fatal(err)
		}
		s := New(h, disabled)
		defer s.Close()
		if err := s.RestoreLocal(t.Context()); err != nil || s.localIP(githubHost) != want || s.localIP(apiHost) != emptyString ||
			len(s.local.alternates[githubHost]) != emptyCount || s.LocalSelectionDue(time.Now()) == disabled {
			t.Fatal(err, s.LocalChoices())
		}
	}
	check(false, valid.IP)
	check(true, emptyString)
	cache.Fingerprint = testPreviousNetwork
	check(false, emptyString)
	cache.Fingerprint = key
	cache.SavedAt = now.Add(time.Minute)
	check(false, emptyString)
}

func TestLocalRenewalRequiresFreshSource(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	now := time.Now()
	old := cachedChoice(test1111, now)
	obs := []Observation{{At: now, Host: githubHost, IP: old.IP, Status: http.StatusOK, Duration: time.Millisecond}}
	pick := func(snapshot HostsSnapshot) LocalChoice {
		return s.selectHost(t.Context(), githubHost, snapshot, obs, time.Time{}, old, nil, false).Choice
	}
	if got := pick(HostsSnapshot{}); !got.Until.Equal(old.Until) {
		t.Fatal(got)
	}
	if got := pick(HostsSnapshot{ConfirmedAt: now, Entries: map[string][]string{githubHost: {old.IP}}}); !got.Until.After(old.Until) {
		t.Fatal(got)
	}
}
