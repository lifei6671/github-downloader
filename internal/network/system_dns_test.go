package network

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func isolatedDNS(t *testing.T) *Service {
	t.Helper()
	s := New(nil, true)
	s.dns.expiry = func(string) map[netip.Addr]time.Time { return nil }
	t.Cleanup(s.Close)
	return s
}

func TestDNSRefreshDoesNotBlockCachedDial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		var calls atomic.Int32
		slow, fast := netip.MustParseAddr(test8888), netip.MustParseAddr(test1111)
		s.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
			if !officialHosts[host] {
				t.Error(host)
			}
			if host == githubHost && calls.Add(singleIncrement) > wantCount1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []netip.Addr{slow, fast}, nil
		}
		s.MaintainDNS(time.Now())
		synctest.Wait()
		s.record(Observation{Host: githubHost, IP: slow.String(), Status: http.StatusOK, FirstByte: time.Second, Route: sourceSystemDNS})
		s.record(Observation{Host: githubHost, IP: fast.String(), Status: http.StatusOK, FirstByte: time.Millisecond, Route: sourceSystemDNS})
		time.Sleep(unknownTTLWindow - resolverTimeout)
		s.MaintainDNS(time.Now())
		synctest.Wait()
		if calls.Load() != wantCount2 {
			t.Fatal(calls.Load())
		}
		var attempts []string
		s.dialSocket = func(_ context.Context, _, address string) (net.Conn, error) {
			attempts = append(attempts, address)
			if address == test1111443 {
				return nil, errors.New(testOffline)
			}
			c, peer := net.Pipe()
			return c, peer.Close()
		}
		start := time.Now()
		c, err := s.dial(t.Context(), transportTCP, testGithubCom443)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(attempts, []string{test1111443, test8888443}) || time.Since(start) != noDelay || calls.Load() != wantCount2 {
			t.Fatal(attempts, time.Since(start), calls.Load())
		}
		time.Sleep(resolverTimeout)
		if got := s.dns.cached(githubHost); len(got) != emptyCount {
			t.Fatal(got)
		}
	})
}

func TestDNSColdWaitSharedAndCancelledIndependently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		var calls atomic.Int32
		answer := netip.MustParseAddr(test1111)
		s.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
			calls.Add(singleIncrement)
			time.Sleep(time.Second)
			return []netip.Addr{answer}, nil
		}
		first := s.queryDNS(githubHost, nil)
		second := s.queryDNS(githubHost, nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := first.wait(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		got, err := second.wait(t.Context())
		if err != nil || !slices.Equal(got, []netip.Addr{answer}) || calls.Load() != wantCount1 {
			t.Fatal(got, err, calls.Load())
		}
		// A late result cannot repopulate the cache after a network change.
		old := s.queryDNS(githubHost, nil)
		synctest.Wait()
		s.dns.clear(emptyString)
		if _, err = old.wait(t.Context()); !errors.Is(err, context.Canceled) || len(s.dns.cached(githubHost)) != emptyCount {
			t.Fatal(err, s.dns.cached(githubHost))
		}
	})
}

func TestDNSCacheKeepsOnlyLivePublicAnswers(t *testing.T) {
	now := time.Now()
	valid, zero := netip.MustParseAddr(test8888), netip.MustParseAddr(test8844)
	end := now.Add(time.Second)
	got, until := cacheableAnswers([]netip.Addr{netip.MustParseAddr(test127001), netip.MustParseAddr(test1981801), zero, valid, valid}, map[netip.Addr]time.Time{zero: now, valid: end}, now)
	if !slices.Equal(got, []netip.Addr{valid}) || !until.Equal(end) {
		t.Fatal(got, until)
	}
}

func TestSessionChoiceFollowsDNSWithoutExtendingVerification(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		current := netip.MustParseAddr(test1111)
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{current}, nil
		}
		refresh := func() {
			t.Helper()
			if _, err := s.queryDNS(githubHost, nil).wait(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		refresh()
		now := time.Now()
		until := now.Add(unknownTTLWindow)
		s.local.choices = map[string]LocalChoice{githubHost: {IP: test1111, Checked: now, Until: until, sessionOnly: true}}
		time.Sleep(unknownTTLWindow - resolverTimeout)
		refresh()
		c := s.LocalChoices()[githubHost]
		if !c.Until.Equal(time.Now().Add(unknownTTLWindow)) || !c.Checked.Equal(now) {
			t.Fatal(c)
		}
		current = netip.MustParseAddr(test8888)
		refresh()
		if got := s.localCandidates(githubHost); len(got) != emptyCount {
			t.Fatal(got)
		}
		current = netip.MustParseAddr(test1111)
		refresh()
		if got := s.localCandidates(githubHost); len(got) != emptyCount {
			t.Fatal(got)
		}
	})
}

func TestSystemChoiceRequiresVerificationAndPreservesKnownExpiry(t *testing.T) {
	s := isolatedDNS(t)
	now := time.Now()
	known, zero, unknown := netip.MustParseAddr(test1111), netip.MustParseAddr(test8888), netip.MustParseAddr(test8844)
	end := now.Add(time.Minute)
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{known, zero, unknown}, nil
	}
	s.dns.expiry = func(string) map[netip.Addr]time.Time { return map[netip.Addr]time.Time{known: end, zero: now} }
	var obs []Observation
	for _, ip := range []netip.Addr{known, zero, unknown} {
		obs = append(obs, Observation{Host: githubHost, IP: ip.String(), At: now, Status: http.StatusOK, Duration: time.Millisecond})
	}
	r := s.selectHost(t.Context(), githubHost, HostsSnapshot{}, obs, time.Time{}, LocalChoice{}, nil, false)
	if len(r.Verified) != wantCount2 || r.Verified[firstIndex].IP != test1111 || r.Verified[firstIndex].sessionOnly || !r.Verified[firstIndex].Until.Equal(end) || r.Verified[secondIndex].IP != test8844 || !r.Verified[secondIndex].sessionOnly {
		t.Fatal(r)
	}
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New(testOffline) }
	r = s.selectHost(t.Context(), githubHost, HostsSnapshot{}, nil, time.Time{}, LocalChoice{}, nil, false)
	if len(r.Verified) != emptyCount || r.Choice.IP != emptyString {
		t.Fatal(r)
	}
}

func TestNoDNSPrefetchForRelays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, calls := relayFixture(t, http.StatusOK, nil)
		s.dns.expiry = func(string) map[netip.Addr]time.Time { return nil }
		var lookups atomic.Int32
		s.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
			if !officialHosts[host] {
				if host != RelayHost {
					t.Error(host)
				}
				lookups.Add(singleIncrement)
			}
			return []netip.Addr{netip.MustParseAddr(test1111)}, nil
		}
		choices := DefaultRelays()
		for i := range choices {
			choices[i].Enabled = i == firstIndex
		}
		s.SetRelayChoices(choices)
		s.MaintainDNS(time.Now())
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, policy := range []AssetPolicy{{Order: officialFirstOrder(), SHA256: testSHA}, {}, {SHA256: testSHA}} {
			res, _, err := s.DoAsset(req, policy)
			if err != nil {
				t.Fatal(err)
			}
			if err := res.Body.Close(); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if lookups.Load() != emptyCount {
				t.Fatal(lookups.Load(), *calls)
			}
		}
		if *calls != wantCount1 {
			t.Fatal(*calls)
		}
	})
}

func TestSystemDNSNetworkChangeWithMappingOff(t *testing.T) {
	s := isolatedDNS(t)
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test8888)}, nil
	}
	if _, err := s.queryDNS(githubHost, nil).wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.local.fingerprint = testPreviousNetwork
	s.rejectAddress(githubHost, test1111, true)
	if err := s.CheckLocalNetwork(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.localCooling(githubHost, test1111) || len(s.dns.cached(githubHost)) != emptyCount {
		t.Fatal(s.local.failures, s.dns.cached(githubHost))
	}
}

func TestAssetDNSSeparateCumulativeBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
			time.Sleep(time.Second + testMilliseconds500*time.Millisecond)
			return []netip.Addr{netip.MustParseAddr(test1111)}, nil
		}
		s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
			ctx := req.Context()
			a := ctx.Value(setupKey{}).(*assetSetup)
			if _, err := s.queryDNS(githubHost, a).wait(ctx); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			if _, err := s.queryDNS(releaseAssetsHost, a).wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
			if left := time.Until(a.deadline); left != assetRequestTimeout-time.Second || a.dnsLeft != noDelay {
				t.Fatal(left, a.dnsLeft)
			}
			time.Sleep(assetRequestTimeout - time.Second - time.Millisecond)
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		res, _, err := s.DoAsset(req, AssetPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		if err := res.Body.Close(); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed != assetRequestTimeout+resolverTimeout-time.Millisecond {
			t.Fatal(elapsed)
		}
	})
}

func TestAssetRefreshTriesOnlyNewIP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		var calls atomic.Int32
		s.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
			ips := []netip.Addr{netip.MustParseAddr(test8888)}
			if calls.Add(singleIncrement) > wantCount1 {
				ips = append(ips, netip.MustParseAddr(test1111))
			}
			return ips, nil
		}
		if _, err := s.queryDNS(githubHost, nil).wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		var attempts []string
		s.dialSocket = func(ctx context.Context, _, address string) (net.Conn, error) {
			attempts = append(attempts, address)
			return nil, errors.New(testOffline)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = s.DoAsset(req, AssetPolicy{}); err == nil || !slices.Equal(attempts, []string{test8888443, test1111443}) || calls.Load() != wantCount2 {
			t.Fatal(err, attempts, calls.Load())
		}
	})
}

func TestAddressBackoffAndSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		for _, delay := range []time.Duration{localFailureCooldown, time.Minute, longFailureCooldown, maxFailureCooldown, maxFailureCooldown} {
			s.rejectAddress(githubHost, test1111, true)
			time.Sleep(delay - time.Millisecond)
			if !s.localCooling(githubHost, test1111) || s.localCooling(apiHost, test1111) {
				t.Fatal(delay)
			}
			time.Sleep(time.Millisecond)
			if s.localCooling(githubHost, test1111) {
				t.Fatal(delay)
			}
		}
		s.record(Observation{Host: githubHost, IP: test1111, Status: http.StatusOK, Route: sourceSystemDNS})
		s.rejectAddress(githubHost, test1111, true)
		time.Sleep(localFailureCooldown)
		if s.localCooling(githubHost, test1111) {
			t.Fatal(s.local.failures)
		}
	})
}

func TestAssetDoesNotRepeatIPAcrossRoutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hosts := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
		s := New(hosts, false)
		defer s.Close()
		s.dns.expiry = func(string) map[netip.Addr]time.Time { return nil }
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test8888), netip.MustParseAddr(test1111)}, nil
		}
		s.MaintainDNS(time.Now())
		synctest.Wait()
		var attempts []string
		s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
			attempts = append(attempts, addr)
			if addr == test8888443 {
				// Let the candidate's share expire before the TLS handshake limit.
				time.Sleep(time.Second * sampleCount2)
				client, server := net.Pipe()
				go func() { defer server.Close(); <-ctx.Done() }()
				return client, nil
			}
			return nil, errors.New(testOffline)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, _, err := s.DoAsset(req, AssetPolicy{})
		if res != nil {
			res.Body.Close()
		}
		synctest.Wait()
		if err == nil || !slices.Equal(attempts, []string{test8888443, test1111443}) || s.localCooling(githubHost, test8888) {
			t.Fatal(attempts, err)
		}
	})
}

func TestAssetDialSharesTimeWithBackup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.lookup = func(ctx context.Context, _, _ string) ([]netip.Addr, error) {
			time.Sleep(time.Second)
			return []netip.Addr{netip.MustParseAddr(test8888), netip.MustParseAddr(test1111)}, nil
		}
		var attempts []string
		s.dialSocket = func(ctx context.Context, _, address string) (net.Conn, error) {
			attempts = append(attempts, address)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, _, err = s.DoAsset(req, AssetPolicy{})
		synctest.Wait()
		if !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(attempts, []string{test8888443, test1111443}) {
			t.Fatal(err, attempts)
		}
		if elapsed := time.Since(start); elapsed != assetRequestTimeout+time.Second || s.localCooling(githubHost, test8888) || s.localCooling(githubHost, test1111) {
			t.Fatal(elapsed, s.local.failures)
		}
	})
}

func TestAssetCachedBackupWhileRefreshing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		var calls atomic.Int32
		s.lookup = func(ctx context.Context, _, _ string) ([]netip.Addr, error) {
			if calls.Add(singleIncrement) == wantCount1 {
				return []netip.Addr{netip.MustParseAddr(test8888), netip.MustParseAddr(test1111)}, nil
			}
			time.Sleep(time.Second)
			return []netip.Addr{netip.MustParseAddr(test8844)}, nil
		}
		if _, err := s.queryDNS(githubHost, nil).wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		var attempts []string
		s.dialSocket = func(ctx context.Context, _, address string) (net.Conn, error) {
			attempts = append(attempts, address)
			if address == test1111443 {
				if time.Since(start) != noDelay {
					t.Error(time.Since(start))
				}
				time.Sleep(time.Second)
			}
			return nil, errors.New(testOffline)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = s.DoAsset(req, AssetPolicy{}); err == nil || !slices.Equal(attempts, []string{test8888443, test1111443, test8844443}) || calls.Load() != wantCount2 || time.Since(start) != time.Second {
			t.Fatal(err, attempts, calls.Load(), time.Since(start))
		}
	})
}

func TestAssignedNetworksDoNotShareInflightDNS(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := isolatedDNS(t), isolatedDNS(t)
		first.boundKey, second.boundKey = test1111, test8888
		for _, svc := range []*Service{first, second} {
			svc.Hosts = &Hosts{client: &http.Client{}}
		}
		var calls atomic.Int32
		first.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			time.Sleep(time.Second)
			return []netip.Addr{netip.MustParseAddr(test1111)}, nil
		}
		second.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			calls.Add(singleIncrement)
			time.Sleep(time.Second)
			return []netip.Addr{netip.MustParseAddr(test8888)}, nil
		}
		old := first.queryDNS(githubHost, nil)
		a, b := second.queryDNS(githubHost, nil), second.queryDNS(githubHost, nil)
		synctest.Wait()
		first.dns.clear(emptyString)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := a.wait(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err := old.wait(t.Context()); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		got, err := b.wait(t.Context())
		if err != nil || calls.Load() != wantCount1 || !slices.Equal(got, []netip.Addr{netip.MustParseAddr(test8888)}) || len(first.dns.cached(githubHost)) != emptyCount || !slices.Equal(second.dns.cached(githubHost), got) {
			t.Fatal(got, err, calls.Load())
		}
	})
}

func TestBoundAuxiliaryClients(t *testing.T) {
	const plainTCP = "tcp"
	s := isolatedDNS(t)
	s.boundKey = test1111
	s.Hosts = &Hosts{client: &http.Client{Transport: &http.Transport{}}}
	s.bindMappingClient()
	ip := netip.MustParseAddr(test8888)
	s.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != mappingHost {
			t.Fatal(host)
		}
		return []netip.Addr{ip}, nil
	}
	provider := providers[DoHAli]
	for _, tc := range []struct {
		client        *http.Client
		address, want string
	}{
		{s.Hosts.client, net.JoinHostPort(mappingHost, httpsPort), net.JoinHostPort(test8888, httpsPort)},
		{s.dohClient(provider), net.JoinHostPort(provider.host, httpsPort), provider.endpoint},
	} {
		var got string
		s.dialSocket = func(_ context.Context, _, addr string) (net.Conn, error) { got = addr; return nil, context.Canceled }
		_, err := tc.client.Transport.(*http.Transport).DialContext(t.Context(), plainTCP, tc.address)
		if !errors.Is(err, context.Canceled) || got != tc.want {
			t.Fatal(got, err)
		}
	}
}
