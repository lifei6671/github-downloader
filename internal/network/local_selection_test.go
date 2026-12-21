package network

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/net/dns/dnsmessage"
)

func TestLocalAnswersRespectOwnerTTLAndTUNBoundary(t *testing.T) {
	now := time.Now()
	q := dnsmessage.Question{Name: dnsmessage.MustNewName(testGithubCom), Class: dnsmessage.ClassINET, Type: dnsmessage.TypeA}
	name := dnsmessage.MustNewName(testAliasExample)
	h := dnsmessage.ResourceHeader{Name: name, Class: q.Class, Type: q.Type, TTL: sampleCount300}
	m := dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Questions: []dnsmessage.Question{q}, Answers: []dnsmessage.Resource{
		{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: dnsmessage.TypeCNAME, TTL: sampleCount27}, Body: &dnsmessage.CNAMEResource{CNAME: name}},
		{Header: h, Body: &dnsmessage.AResource{A: netip.MustParseAddr(test8888).As4()}},
		{Header: h, Body: &dnsmessage.AResource{A: netip.MustParseAddr(tunDNSAnswer).As4()}},
		{Header: h, Body: &dnsmessage.AResource{A: netip.MustParseAddr(privateDNSAnswer).As4()}},
		{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(testOtherExample), Class: q.Class, Type: q.Type, TTL: sampleCount1}, Body: &dnsmessage.AResource{A: netip.MustParseAddr(test1111).As4()}},
	}}
	got, err := answerCandidates(m, q, now, DoHAli)
	if err != nil || len(got) != singleItem || got[firstIndex].ip != test8888 || got[firstIndex].until.Sub(now) != testSeconds27*time.Second {
		t.Fatal(got, err)
	}
	got = mergeCandidates(got, localCandidate{testFfff8888, systemOther, now.Add(time.Hour)})
	got = mergeCandidates(got, localCandidate{test2606470047001111, systemOther, now.Add(time.Hour)})
	got = mergeCandidates(got, localCandidate{testFfff1981944, systemOther, now.Add(time.Hour)})
	if len(got) != wantCount2 || got[firstIndex].until.Sub(now) != testSeconds27*time.Second {
		t.Fatal(got)
	}
	m.Answers[firstIndex].Header.TTL = sampleCount0
	if _, err := answerCandidates(m, q, now, DoHAli); err == nil {
		t.Fatal(msgAcceptedExpiredAlias)
	}
	m.Answers[firstIndex].Header.TTL = sampleCount30
	m.Answers[firstIndex].Body = &dnsmessage.CNAMEResource{CNAME: q.Name}
	if _, err := answerCandidates(m, q, now, DoHAli); err == nil {
		t.Fatal(msgCycle)
	}
	m.Truncated = true
	if _, err := answerCandidates(m, q, now, DoHAli); err == nil {
		t.Fatal(msgTruncatedResponse)
	}
}

func TestLocalChoiceRequiresTwoWinsAndRespectsExpiry(t *testing.T) {
	now := time.Now()
	old := LocalChoice{IP: test8888, Until: now.Add(time.Minute), Samples: []time.Duration{time.Second, testMilliseconds100 * time.Millisecond, testMilliseconds90 * time.Millisecond}}
	r := trial{LocalResult: LocalResult{State: codeLocalVerified, Choice: LocalChoice{IP: test1111, Samples: []time.Duration{testMilliseconds80 * time.Millisecond}, Until: now.Add(time.Minute)}}}
	pick, win := pickChoice(old, r, emptyString, now)
	if pick.IP != old.IP || win != r.Choice.IP {
		t.Fatal(pick, win)
	}
	if p, _ := pickChoice(old, r, win, now); p.IP != r.Choice.IP {
		t.Fatal(p)
	}
	r.Choice.Samples[firstIndex] = testMilliseconds81 * time.Millisecond
	if p, _ := pickChoice(old, r, win, now); p.IP != old.IP {
		t.Fatal(p)
	}
	r.failed = true
	if p, _ := pickChoice(old, r, emptyString, now); p.IP != r.Choice.IP {
		t.Fatal(p)
	}
	if p, _ := pickChoice(old, r, emptyString, old.Until); p.IP != emptyString {
		t.Fatal(msgExpired, p)
	}
}

func TestLocalSelectionPublishesOnlyVerifiedPublicRoutes(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	h, err := NewHosts(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	host := apiHost
	h.snapshot = HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{host: {test8888, test1111}}}
	s := New(h, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test1981807)}, nil
	}
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		t.Error(msgMustReuseAPIObservation)
		return nil, errors.New(testUnexpectedDial)
	}
	s.record(Observation{Host: host, IP: test1111, Status: http.StatusOK, Duration: testMilliseconds40 * time.Millisecond})
	s.record(Observation{Host: host, IP: test8888, Status: http.StatusOK, Duration: time.Millisecond, Diagnostic: true})
	count := sampleCount0
	err = s.SelectLocal(t.Context(), DoHSelection{}, func(r LocalResult) {
		count++
		if r.Host == host && (len(r.Verified) != singleItem || r.Verified[firstIndex].IP != test1111) {
			t.Error(msgOnlyTheRealAPIObservationQualifies, r)
		}
		if !r.TUN {
			t.Error(r)
		}
	})
	if err != nil || count != wantCount5 {
		t.Fatal(err, count)
	}
	if err = h.Override(t.Context(), host, []string{test9999}); err != nil {
		t.Fatal(err)
	}
	if got := s.candidates(host); !slices.Equal(got, []string{test9999, test1111, test8888}) {
		t.Fatal(got)
	}
	var saved localCache
	if err = db.Get(t.Context(), localKey, &saved); err != nil || len(saved.Choices) != singleItem || saved.Choices[host].IP != test1111 || time.Until(saved.Choices[host].Until) > testMinutes30*time.Minute {
		t.Fatal(saved, err)
	}
	next := s.NextSelectionStart()
	if !next.After(time.Now()) || time.Until(next) > testSeconds30*time.Second {
		t.Fatal(next)
	}
	if err := s.SelectLocal(t.Context(), DoHSelection{}, nil); !errors.Is(err, ErrSelectionCooldown) || s.NextSelectionStart() != next || s.localIP(host) != test1111 {
		t.Fatal(err)
	}
	s.local.nextStart = time.Now().Add(-time.Second)
	ctx, cancel := context.WithCancel(t.Context())
	err = s.SelectLocal(ctx, DoHSelection{}, func(LocalResult) { cancel() })
	if !errors.Is(err, context.Canceled) || s.localIP(host) != test1111 {
		t.Fatal(err, s.LocalChoices())
	}
	s.local.fingerprint = testPreviousNetwork
	if err = s.CheckLocalNetwork(t.Context()); err != nil || s.localIP(host) != emptyString {
		t.Fatal(msgStaleNetwork, err)
	}
	if err = db.Get(t.Context(), localKey, &saved); err != nil || len(saved.Choices) != emptyCount || len(saved.Alternates) != emptyCount {
		t.Fatal(err, saved)
	}
	if h.Preferred(host) != test9999 {
		t.Fatal(msgManualSelectionRemoved)
	}
}

func TestLocalNetworkRevokesAlternativesAfterRouteExpiry(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), testTestDb))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	h, err := NewHosts(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	h.snapshot = HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{apiHost: {test8888, test1111}}}
	s := New(h, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	s.record(Observation{Host: apiHost, IP: test8888, Status: http.StatusOK, Duration: time.Millisecond})
	s.record(Observation{Host: apiHost, IP: test1111, Status: http.StatusOK, Duration: testMilliseconds2 * time.Millisecond})
	if err := s.SelectLocal(t.Context(), DoHSelection{}, nil); err != nil {
		t.Fatal(err)
	}
	pick := s.LocalChoices()[apiHost]
	if pick.IP != test8888 {
		t.Fatal(pick)
	}
	account := s.NewAccountTransport()
	if got := account.accountRoutes(apiHost); !slices.Equal(got, []accountRoute{
		{test8888, DialLocalTCP, DialLocalTLS}, {test1111, DialLocalTCP, DialLocalTLS}, {},
	}) {
		t.Fatal(got)
	}
	restored := New(h, false)
	defer restored.Close()
	if err := restored.RestoreLocal(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !restored.LocalSelectionDue(time.Now()) || !slices.Equal(restored.NewAccountTransport().accountRoutes(apiHost), account.accountRoutes(apiHost)) ||
		!restored.LocalChoices()[apiHost].Until.Equal(pick.Until) {
		t.Fatal(restored.LocalChoices())
	}
	pick.Until = time.Now().Add(-time.Second)
	s.local.choices[apiHost] = pick
	if err := s.CheckLocalNetwork(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.LocalChoices(); got[apiHost].IP != test1111 || !s.local.refreshAt.IsZero() {
		t.Fatal(msgExpiryShouldPromoteAlternative, got)
	}
	s.local.fingerprint = testPreviousNetwork
	if err := s.CheckLocalNetwork(t.Context()); err != nil || s.LocalChoices() != nil {
		t.Fatal(msgNetworkChangeShouldRevokeAllAlternatives, err)
	}
	if got := account.accountRoutes(apiHost); !slices.Equal(got, []accountRoute{
		{}, {test8888, DialMappedTCP, DialMappedTLS}, {test1111, DialMappedTCP, DialMappedTLS},
	}) {
		t.Fatal(got)
	}
}

func TestLocalAPITLSAloneIsNotAUsableCandidate(t *testing.T) {
	cert, pool := testCertificate(t, apiHost)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error(msgUnexpectedAPIRequest)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	s := New(nil, false)
	defer s.Close()
	s.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	s.dialSocket = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	snap := HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{apiHost: {test8888}}}
	r := s.selectHost(t.Context(), apiHost, snap, nil, time.Time{}, LocalChoice{}, nil, false)
	if r.State != codeLocalPending || len(r.Verified) != emptyCount || r.Choice.IP != emptyString {
		t.Fatal(r)
	}
}

func TestArchiveOnlyForDiagnostics(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	req, requestErr := http.NewRequest(http.MethodGet, httpsPrefix+ArchiveHost+slash, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	if ValidateURL(req.URL) == nil {
		t.Fatal(msgArchiveOpenedForDownloads)
	}
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodHead || req.URL.Host != ArchiveHost {
			t.Error(req.URL)
		}
		return &http.Response{StatusCode: http.StatusFound, Body: http.NoBody}, nil
	})
	if c := s.CompareEndpoint(t.Context(), ArchiveHost); c.Status != http.StatusFound {
		t.Fatal(c)
	}
}

func TestLocalDoHAddressFamilies(t *testing.T) {
	for _, name := range DoHProviders() {
		for _, ipv6 := range []bool{false, true} {
			s := New(nil, false)
			s.lookup = func(_ context.Context, family, _ string) ([]netip.Addr, error) {
				if (family == lookupNetworkIP) != ipv6 {
					t.Fatal(family)
				}
				return nil, nil
			}
			now := time.Now()
			v6 := netip.MustParseAddr(test2606470047001111)
			var mu sync.Mutex
			var types []dnsmessage.Type
			client := &http.Client{Transport: diagnosticTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != providers[name].host || req.URL.Path != dohPath || req.Method != http.MethodPost {
					t.Error(req.URL)
					return nil, errAnswer
				}
				data, err := io.ReadAll(req.Body)
				req.Body.Close()
				var m dnsmessage.Message
				if err != nil || m.Unpack(data) != nil {
					t.Error(msgInvalidQuery)
					return nil, errAnswer
				}
				q := m.Questions[firstIndex]
				mu.Lock()
				types = append(types, q.Type)
				mu.Unlock()
				m.Response = true
				var body dnsmessage.ResourceBody = &dnsmessage.AResource{A: netip.MustParseAddr(test8888).As4()}
				if q.Type == dnsmessage.TypeAAAA {
					body = &dnsmessage.AAAAResource{AAAA: v6.As16()}
				}
				m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type, TTL: sampleCount60}, Body: body}}
				reply, err := m.Pack()
				if err != nil {
					return nil, err
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{headerContentType: {dnsMediaType}}, Body: io.NopCloser(bytes.NewReader(reply))}, nil
			})}
			obs := []Observation{{Host: githubHost, IP: test8888, At: now, Status: http.StatusOK, Duration: testMilliseconds40 * time.Millisecond}, {Host: githubHost, IP: v6.String(), At: now, Status: http.StatusOK, Duration: testMilliseconds10 * time.Millisecond}}
			results := s.queryFamilies(t.Context(), githubHost, []*dohResolver{{providers[name], client}}, ipv6)
			r := s.selectHost(t.Context(), githubHost, HostsSnapshot{}, obs, time.Time{}, LocalChoice{}, results, ipv6)
			s.Close()
			want, queries := test8888, []dnsmessage.Type{dnsmessage.TypeA}
			if ipv6 {
				want = v6.String()
				queries = append(queries, dnsmessage.TypeAAAA)
			}
			slices.Sort(types)
			if !slices.Equal(types, queries) || r.Choice.Source != name || r.Choice.IP != want || r.State != codeLocalVerified {
				t.Fatal(name, types, r)
			}
		}
	}
}

func TestLocalDoHSlowIPv4DoesNotBlockIPv6(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	p := providers[DoHCloudflare]
	client := p.newClient()
	if client.Timeout != testSeconds5*time.Second {
		t.Fatal(client.Timeout)
	}
	v6 := netip.MustParseAddr(test2606470047001111)
	started := make(chan struct{})
	client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		data, err := io.ReadAll(req.Body)
		var m dnsmessage.Message
		if err != nil || m.Unpack(data) != nil {
			return nil, errAnswer
		}
		q := m.Questions[firstIndex]
		if q.Type == dnsmessage.TypeA {
			select {
			case <-started:
			case <-req.Context().Done():
				t.Error(msgAAAAWasBlockedByTheAQuery)
			}
			return nil, context.DeadlineExceeded
		}
		close(started)
		m.Response = true
		m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type, TTL: sampleCount60}, Body: &dnsmessage.AAAAResource{AAAA: v6.As16()}}}
		reply, err := m.Pack()
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{headerContentType: {dnsMediaType}}, Body: io.NopCloser(bytes.NewReader(reply))}, nil
	})
	obs := []Observation{{Host: iconHost, IP: v6.String(), At: time.Now(), Status: http.StatusOK, Duration: time.Millisecond}}
	results := s.queryFamilies(t.Context(), iconHost, []*dohResolver{{p, client}}, true)
	r := s.selectHost(t.Context(), iconHost, HostsSnapshot{}, obs, time.Time{}, LocalChoice{}, results, true)
	if len(r.Lookups) != wantCount2 || r.Lookups[firstIndex].Reason != reasonTimeout || r.Lookups[secondIndex].Answers != wantCount1 || r.Choice.IP != v6.String() || !r.DoHFailed {
		t.Fatal(r)
	}
}

func TestLocalDoHLeavesRoomForForegroundRequests(t *testing.T) {
	for _, background := range []bool{false, true} {
		testDoHForegroundBudget(t, background)
	}
}

func testDoHForegroundBudget(t *testing.T, background bool) {
	synctest.Test(t, func(t *testing.T) {
		s := New(nil, false)
		defer s.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if background {
			ctx = Background(ctx)
		}
		var blocked atomic.Int32
		client := &http.Client{Transport: diagnosticTransport(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			blocked.Add(singleIncrement)
			defer blocked.Add(-singleIncrement)
			<-req.Context().Done()
			return nil, req.Context().Err()
		})}
		var resolvers []*dohResolver
		for _, name := range DoHProviders() {
			resolvers = append(resolvers, &dohResolver{providers[name], client})
		}
		var wg sync.WaitGroup
		for _, host := range []string{githubHost, apiHost} {
			wg.Go(func() { s.queryFamilies(ctx, host, resolvers, true) })
		}
		synctest.Wait()
		if n := blocked.Load(); n < wantCount2 || n > maxDoHRequests {
			t.Fatalf(msgUnexpectedNumberOfConcurrentDoHRequestsD, n)
		}
		s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
			return budgetResponse(req, http.StatusOK), nil
		})
		start := time.Now()
		// Keep both responses open to require two foreground slots at once.
		for _, target := range []string{urlApiGithubComReposORReleasesLatest, assetTestURL} {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := s.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := res.Body.Close(); err != nil {
					t.Error(err)
				}
			}()
			if elapsed := time.Since(start); elapsed != wantCount0 {
				t.Fatalf(msgForegroundRequestToSWaitedVFor, req.URL.Host, elapsed)
			}
		}
		cancel()
		wg.Wait()
		if elapsed := time.Since(start); elapsed != wantCount0 {
			t.Fatalf(msgCancelingQueuedDoHRequestsTookV, elapsed)
		}
		if len(s.budget.doh) != emptyCount {
			t.Fatal(msgCanceledQueriesRetainedDoHSlots)
		}

		// One dual-stack batch has more questions than available slots.
		// Waiting in the queue must not restart the five-second deadline.
		results := s.queryFamilies(t.Context(), githubHost, resolvers, true)
		if len(results) != wantCount6 || time.Since(start) != dohTimeout {
			t.Fatalf(msgGotDResultsAfterV, len(results), time.Since(start))
		}
		for _, r := range results {
			if r.lookup.Reason != reasonTimeout {
				t.Fatal(r.lookup)
			}
		}
	})
}

func TestLocalMultipleResolvers(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	called := make(chan string, sampleCount3)
	client := &http.Client{Transport: diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		called <- req.URL.Host
		defer req.Body.Close()
		if req.URL.Host == providers[DoHAli].host {
			return nil, context.DeadlineExceeded
		}
		data, err := io.ReadAll(req.Body)
		var m dnsmessage.Message
		if err != nil || m.Unpack(data) != nil {
			return nil, errAnswer
		}
		q := m.Questions[firstIndex]
		m.Response = true
		ttl := uint32(sampleCount150)
		if req.URL.Host == providers[DoHGoogle].host {
			ttl = sampleCount45
		}
		m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type, TTL: ttl}, Body: &dnsmessage.AResource{A: netip.MustParseAddr(test8888).As4()}}}
		reply, err := m.Pack()
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{headerContentType: {dnsMediaType}}, Body: io.NopCloser(bytes.NewReader(reply))}, nil
	})}
	var resolvers []*dohResolver
	for _, name := range DoHProviders() {
		resolvers = append(resolvers, &dohResolver{providers[name], client})
	}
	now := time.Now()
	obs := []Observation{{Host: githubHost, IP: test8888, At: now, Status: http.StatusOK, Duration: time.Millisecond}}
	results := s.queryFamilies(t.Context(), githubHost, resolvers, false)
	r := s.selectHost(t.Context(), githubHost, HostsSnapshot{}, obs, time.Time{}, LocalChoice{}, results, false)
	if len(called) != wantCount3 || !r.DoHFailed || r.State != codeLocalVerified || r.Choice.IP != test8888 || r.Choice.Source != DoHGoogle || time.Until(r.Choice.Until) > testSeconds45*time.Second {
		t.Fatal(r)
	}
	if len(r.Verified) != singleItem || !slices.Equal(r.Verified[firstIndex].Sources, []string{DoHCloudflare, DoHGoogle}) {
		t.Fatal(msgIdenticalIPsMustRetainBothProviders, r.Verified)
	}
	if len(r.Lookups) != wantCount3 || r.Lookups[firstIndex].Reason != reasonTimeout || r.Lookups[secondIndex].Answers != wantCount1 || r.Lookups[thirdIndex].Provider != DoHGoogle {
		t.Fatal(r.Lookups)
	}
}

func TestLocalSelectionRespectsHostCooldown(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	now := time.Now()
	s.budget.cooldown = map[string]time.Time{iconHost: now.Add(time.Minute), apiHost: now.Add(time.Minute)}
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		t.Error(testUnexpectedDial)
		return nil, context.Canceled
	}
	for _, host := range []string{iconHost, apiHost} {
		snap := HostsSnapshot{ConfirmedAt: now, Entries: map[string][]string{host: {test8888}}}
		r := s.selectHost(t.Context(), host, snap, nil, time.Time{}, LocalChoice{}, nil, false)
		if r.State != codeLocalLimited || r.Reason != reasonCooldown {
			t.Fatal(r)
		}
	}
}

func TestLocalDualStackPreservesBusinessOrder(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) { return nil, context.DeadlineExceeded }
	now := time.Now()
	ips := []string{test8888, test1111, test9999, test2606470047001111}
	snap := HostsSnapshot{ConfirmedAt: now, Entries: map[string][]string{githubHost: ips}}
	var obs []Observation
	for i, ms := range []time.Duration{sampleCount100, sampleCount5, sampleCount150} {
		obs = append(obs, Observation{Host: githubHost, IP: ips[i], At: now, Status: http.StatusOK, Duration: ms * time.Millisecond})
	}
	r := s.selectHost(t.Context(), githubHost, snap, obs, time.Time{}, LocalChoice{}, nil, true)
	if r.Choice.IP != test1111 || !slices.Contains(r.Checks, LocalCheck{FamilyIPv6, reasonTimeout, sampleCount0, sampleCount1}) ||
		!slices.Contains(r.Checks, LocalCheck{FamilyIPv4, reasonUntested, sampleCount0, sampleCount1}) {
		t.Fatalf(msgExpectedTheFirstTwoIPv4ObservationsAnd, r.LocalResult)
	}
}

func TestLocalDualStackProbeAndLimits(t *testing.T) {
	cert, pool := testCertificate(t, githubHost)
	for _, code := range []int{http.StatusOK, http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusNotFound} {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
		}))
		server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
		server.StartTLS()
		s := New(nil, false)
		s.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, nil }
		v6 := test2606470047001111
		ips := []string{test8888, test1111, test9999, test8844, sample1001, sample99910, sample8887, sample8886, v6}
		if code != http.StatusOK {
			ips = []string{v6, test8888}
		}
		var attempts []string
		s.dialSocket = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, _ := net.SplitHostPort(addr)
			attempts = append(attempts, host)
			if host == v6 {
				return nil, context.DeadlineExceeded
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}
		snap := HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: ips}}
		r := s.selectHost(t.Context(), githubHost, snap, nil, time.Time{}, LocalChoice{}, nil, true)
		if !slices.Contains(r.Checks, LocalCheck{FamilyIPv6, reasonTimeout, sampleCount0, sampleCount1}) {
			t.Fatal(r.Checks)
		}
		if code == http.StatusOK {
			attemptsBefore := len(attempts)
			obs := []Observation{{Host: githubHost, IP: test8888, At: time.Now(), Status: http.StatusOK, Duration: time.Millisecond}}
			dual := s.selectHost(t.Context(), githubHost, snap, obs, time.Time{}, LocalChoice{}, nil, true)
			if !slices.Equal(attempts[attemptsBefore:], []string{v6}) || dual.Choice.IP != test8888 || !slices.Contains(dual.Checks, LocalCheck{FamilyIPv4, reasonUntested, sampleCount0, sampleCount6}) {
				t.Fatal(attempts, dual)
			}
			attempts = attempts[:attemptsBefore]
		} else if code == http.StatusForbidden && !slices.Contains(r.Checks, LocalCheck{FamilyIPv4, reasonForbidden, http.StatusForbidden, sampleCount1}) {
			t.Fatal(r.Checks)
		}
		server.Close()
		s.Close()
		if code == http.StatusOK {
			if len(r.Verified) != wantCount2 || r.Verified[firstIndex].Median() > r.Verified[secondIndex].Median() {
				t.Fatal(r.Verified)
			}
			for _, p := range r.Verified {
				if p.IP == v6 || !slices.Contains(attempts, p.IP) {
					t.Fatal(msgFailedOrUntestedAddress, p)
				}
			}
			if r.State != codeLocalVerified || r.Reason != emptyString || r.Choice.IP == v6 || len(attempts) != wantCount3 || attempts[secondIndex] != v6 {
				t.Fatal(attempts, r)
			}
		} else if len(r.Verified) != emptyCount || r.Status != code || r.Reason != map[int]LocalReason{http.StatusForbidden: reasonForbidden, http.StatusTooManyRequests: reasonRate, http.StatusServiceUnavailable: reasonUnavailable, http.StatusNotFound: reasonHTTP}[code] || len(attempts) != wantCount2 {
			t.Fatal(attempts, r)
		}
	}
}

func TestLocalDoHLimitStopsNextQuery(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	count := sampleCount0
	client := &http.Client{Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		count++
		if r.URL.String() != urlDnsAlidnsComDnsQuery || r.Method != http.MethodPost || r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{headerRetryAfter: {test120}}, Body: http.NoBody}, nil
	})}
	d := &dohResolver{providers[DoHAli], client}
	if _, err := s.lookupDoH(t.Context(), d, githubHost, dnsmessage.TypeA); err == nil {
		t.Fatal(msg429Ignored)
	}
	if _, err := s.lookupDoH(t.Context(), d, githubHost, dnsmessage.TypeAAAA); !errors.Is(err, ErrBudget) || count != wantCount1 {
		t.Fatal(count, err)
	}
}

const (
	msgAAAAWasBlockedByTheAQuery                = "AAAA was blocked by the A query"
	msgCanceledQueriesRetainedDoHSlots          = "canceled queries retained DoH slots"
	msgCancelingQueuedDoHRequestsTookV          = "canceling queued DoH requests took %v"
	msgExpectedTheFirstTwoIPv4ObservationsAnd   = "expected the first two IPv4 observations and one IPv6 probe, got %+v"
	msgExpiryShouldPromoteAlternative           = "expiry should promote a verified alternative"
	msgFailedOrUntestedAddress                  = "failed or untested address"
	msgForegroundRequestToSWaitedVFor           = "foreground request to %s waited %v for DoH"
	msgGotDResultsAfterV                        = "got %d results after %v"
	msgIdenticalIPsMustRetainBothProviders      = "identical IPs must retain both providers"
	msgInvalidQuery                             = "invalid query"
	msgNetworkChangeShouldRevokeAllAlternatives = "network change should revoke all alternatives"
	msgOnlyTheRealAPIObservationQualifies       = "only the real API observation qualifies"
	msgUnexpectedAPIRequest                     = "unexpected API request"
	msgUnexpectedNumberOfConcurrentDoHRequestsD = "unexpected number of concurrent DoH requests: %d"
	sample1001                                  = "1.0.0.1"
	sample8886                                  = "8.8.8.6"
	sample8887                                  = "8.8.8.7"
	sample99910                                 = "9.9.9.10"
	singleIncrement                             = 1
	urlDnsAlidnsComDnsQuery                     = "https://dns.alidns.com/dns-query"
)

const (
	privateDNSAnswer = "10.0.0.5"
	tunDNSAnswer     = "198.18.0.5"
)
