package network

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	extensionTestID     = extensionPrefix + testUnknown
	extensionTestHost   = "ext.example.org"
	extensionOtherGroup = "second.example.org"
	extensionTestLimit  = 1024
)

func testExtension(number int) RelayChoice {
	suffix := strconv.Itoa(number)
	host := suffix + dot + extensionTestHost
	return RelayChoice{ID: extensionTestID + suffix, Enabled: true, Endpoint: RelayEndpoint{Host: host, Prefix: slash, Format: RelayURL}, Group: host, Sequence: singleItem, Revision: singleItem, ExpiresAt: time.Now().Add(time.Hour)}
}

func openTestRelay(t *testing.T, s *Service, policy AssetPolicy) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, id, err := s.DoAsset(req, policy)
	if err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return res, id
}

func TestExtensionScopeConsentAndProof(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	c := testExtension(firstIndex)
	c.MaxFileBytes = extensionTestLimit
	s.SetRelayChoices([]RelayChoice{c})
	var calls int
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.URL.String() != c.Endpoint.Base()+assetTestURL {
			t.Fatal(req.Method, req.URL)
		}
		return budgetResponse(req, http.StatusOK), nil
	})
	for _, policy := range []AssetPolicy{{Size: singleItem}, {OfficialOnly: true, SHA256: testSHA}, {SHA256: testSHA}, {Size: extensionTestLimit + singleItem, SHA256: testSHA}} {
		_, id := openTestRelay(t, s, policy)
		if id != sourceOfficial {
			t.Fatal(id)
		}
	}
	if len(s.MarketRoutes().order) != emptyCount || calls != emptyCount {
		t.Fatal(calls)
	}
	if err := s.ProbeRelayDraft(t.Context(), RelayEndpoint{Host: RelayHost, Format: RelayURL, Prefix: slash}); !errors.Is(err, ErrDuplicateRelay) {
		t.Fatal(err)
	}
	policy := AssetPolicy{SHA256: testSHA, Size: extensionTestLimit}
	res, id := openTestRelay(t, s, policy)
	if id != c.ID || calls != singleItem || !IsRelay(StoredRelayID(id)) || IsCustomRelay(StoredRelayID(id)) || RouteRelayID(StoredRelayID(id)) != id {
		t.Fatal(id, calls)
	}
	s.SetRelayChoices(nil)
	s.SetRelayChoices([]RelayChoice{c})
	FinishAsset(res, RelayVerified)
	if s.relayPreferred != emptyString {
		t.Fatal(s.relayPreferred)
	}
	custom := (RelayChoice{}).Edit(testTest, c.Endpoint, false)
	s.SetRelayChoices([]RelayChoice{c, custom})
	openTestRelay(t, s, policy)
	c.ExpiresAt = time.Now()
	s.SetRelayChoices([]RelayChoice{c})
	openTestRelay(t, s, policy)
	if calls != singleItem {
		t.Fatal(calls)
	}
}

func TestExtensionAttemptBudgetAndTerminalStatuses(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	var choices []RelayChoice
	for i := range sampleCount6 {
		choices = append(choices, testExtension(i))
	}
	custom := customChoice(t, mirrorPrefix)
	choices = append(choices, custom)
	var status, calls int
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host == custom.Endpoint.Host {
			return budgetResponse(req, http.StatusOK), nil
		}
		r := budgetResponse(req, status)
		if status == http.StatusFound {
			r.Header.Set(headerLocation, assetTestURL)
		}
		return r, nil
	})
	for _, code := range []int{http.StatusNotFound, http.StatusFound, http.StatusRequestEntityTooLarge, http.StatusForbidden} {
		status = code
		calls = emptyCount
		s.SetRelayChoices(choices)
		round := &RelayRound{}
		policy := AssetPolicy{SHA256: testSHA, Round: round}
		_, id := openTestRelay(t, s, policy)
		if code == http.StatusForbidden {
			if id != choices[firstIndex].ID || calls != singleItem {
				t.Fatal(code, id, calls)
			}
			continue
		}
		if id != custom.ID || calls != relayGroupLimit+singleItem || round.Attempts != relayGroupLimit {
			t.Fatal(code, id, calls, round)
		}
	}
	s, _ = relayFixture(t, http.StatusOK, nil)
	for i := range sampleCount6 {
		choices[i].Group = extensionOtherGroup
	}
	s.SetRelayChoices(choices)
	status = http.StatusNotFound
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, status), nil })
	round := &RelayRound{}
	policy := AssetPolicy{SHA256: testSHA, Round: round}
	openTestRelay(t, s, policy)
	if round.Attempts != relayAttemptLimit {
		t.Fatal(round)
	}
	openTestRelay(t, s, policy)
	if round.Attempts != relayAttemptLimit {
		t.Fatal(round)
	}
}

func TestRelayBudgetReservesOfficialRouteAndStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		ext := testExtension(firstIndex)
		s.SetRelayChoices([]RelayChoice{ext})
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		})
		start := time.Now()
		_, id := openTestRelay(t, s, AssetPolicy{SHA256: testSHA})
		if id != sourceOfficial || time.Since(start) != assetRequestTimeout/connectionBudgetDivisor || !s.relays[ext.ID].available(time.Now()) {
			t.Fatal(id, time.Since(start))
		}
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			res := budgetResponse(req, http.StatusOK)
			res.Body = &contextBody{ctx: req.Context()}
			return res, nil
		})
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
		if err != nil || id != ext.ID {
			t.Fatal(id, err)
		}
		time.Sleep(assetRequestTimeout + time.Second)
		if _, err := res.Body.Read(make([]byte, singleItem)); err != io.EOF {
			t.Fatal(err)
		}
		res.Body.Close()
		FinishAsset(res, RelayVerified)
	})
}

func TestRelayColdDNSLeavesOfficialShare(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		ext := testExtension(firstIndex)
		s.SetFallbackEnabled(true)
		s.SetRelayChoices([]RelayChoice{ext})
		var lookups []string
		var lock sync.Mutex
		s.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
			lock.Lock()
			lookups = append(lookups, host)
			lock.Unlock()
			if host == ext.Endpoint.Host {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []netip.Addr{netip.MustParseAddr(test1111)}, nil
		}
		send := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			setup := r.Context().Value(setupKey{}).(*assetSetup)
			if _, err := s.queryDNS(r.URL.Host, setup).wait(r.Context()); err != nil {
				return nil, err
			}
			res := budgetResponse(r, http.StatusOK)
			if r.URL.Host == githubHost {
				res.StatusCode = http.StatusFound
				res.Header.Set(headerLocation, urlReleaseAssetsGithubusercontentComAsset)
			}
			return res, nil
		})
		s.client.Transport, s.relayClient.Transport = send, send
		start := time.Now()
		_, id := openTestRelay(t, s, AssetPolicy{SHA256: testSHA})
		lock.Lock()
		defer lock.Unlock()
		if id != sourceOfficial || time.Since(start) != resolverTimeout/connectionBudgetDivisor || !slices.Equal(lookups, []string{ext.Endpoint.Host, githubHost, releaseAssetsHost}) {
			t.Fatal(id, time.Since(start), lookups)
		}
	})
}

func TestRelayWithdrawalBeforeHeaders(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	choice := testExtension(firstIndex)
	s.SetRelayChoices([]RelayChoice{choice})
	var contacted bool
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		contacted = true
		pending := req.Context()
		trace := httptrace.ContextClientTrace(pending)
		trace.GetConn(req.URL.Host)
		trace.GotConn(httptrace.GotConnInfo{Reused: true})
		trace.WroteRequest(httptrace.WroteRequestInfo{})
		s.SetRelayChoices(nil)
		if !errors.Is(context.Cause(pending), errNoAvailableRelay) {
			t.Error(context.Cause(pending))
		}
		// Headers racing with cancellation must still be discarded.
		return budgetResponse(req, http.StatusOK), nil
	})
	_, id := openTestRelay(t, s, AssetPolicy{SHA256: testSHA})
	if !contacted || id != sourceOfficial {
		t.Fatal(id)
	}
}

func TestRelayPersistenceAcrossPoolsAndRestart(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	open := func() *Service {
		hosts, err := NewHosts(t.Context(), db)
		if err != nil {
			t.Fatal(err)
		}
		s := New(hosts, false)
		if err = s.RestoreBudget(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.SetFallbackEnabled(true)
		return s
	}
	s := open()
	// An extension and a user-defined endpoint share a host. Only the
	// signed definition tells us that the host belongs to the 429 group.
	alias := testExtension(firstIndex)
	alias.Group = RelayID
	custom := customChoice(t, alias.Endpoint.Base())
	s.SetRelayChoices(append(DefaultRelays(), alias, custom))
	sub := New(nil, true)
	sub.ShareBudget(s)
	sub.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != RelayHost {
			return budgetResponse(req, http.StatusOK), nil
		}
		r := budgetResponse(req, http.StatusTooManyRequests)
		r.Header.Set(headerRetryAfter, test120)
		return r, nil
	})
	openTestRelay(t, sub, AssetPolicy{SHA256: testSHA})
	if s.relays[relayGhProxyCdn].available(time.Now()) || s.relays[custom.ID].available(time.Now()) {
		t.Fatal(s.RelayStatuses())
	}
	res, id := openTestRelay(t, sub, AssetPolicy{SHA256: testSHA})
	if id != relayGhproxyNet {
		t.Fatal(id)
	}
	FinishAsset(res, RelayDigestMismatch)
	FinishAsset(res, RelayVerified)
	if s.relays[id].available(time.Now()) {
		t.Fatal(s.RelayStatuses())
	}
	sub.Close()
	s.Close()
	next := open()
	defer next.Close()
	// The signed definition expired while the app was closed.
	next.SetRelayChoices(append(DefaultRelays(), custom))
	if len(next.availableRelays(next.RelayOrder(), emptyString)) != emptyCount {
		t.Fatal(next.RelayStatuses())
	}
}

func TestMarketFileManualAndBackgroundShareLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		manual := WithMarketFile(t.Context())
		auto := Background(manual)
		claim := func(ctx context.Context) func() {
			release, err := s.budget.acquire(ctx, iconHost)
			if err != nil {
				t.Error(err)
				return func() {}
			}
			return release
		}
		for _, other := range []context.Context{manual, auto} {
			first, second := claim(manual), claim(other)
			admitted := make(chan func(), signalBuffer)
			go func() { admitted <- claim(manual) }()
			synctest.Wait()
			if len(admitted) != emptyCount {
				t.Fatal(len(admitted))
			}
			second()
			synctest.Wait()
			if len(admitted) != singleItem || len(s.budget.slots[firstIndex]) != emptyCount {
				t.Fatal(len(admitted), len(s.budget.slots[firstIndex]))
			}
			(<-admitted)()
			first()
		}
	})
}

func TestMarketFileSecondLaneAndForegroundReserve(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		ctx := WithMarketFile(Background(t.Context()))
		claim := func(ctx context.Context) func() {
			release, err := s.budget.acquire(ctx, iconHost)
			if err != nil {
				t.Fatal(err)
			}
			return release
		}
		first, second := claim(ctx), claim(ctx)
		admitted := make(chan func(), signalBuffer)
		go func() {
			release, err := s.budget.acquire(ctx, iconHost)
			if err != nil {
				t.Error(err)
				return
			}
			admitted <- release
		}()
		synctest.Wait()
		foreground := claim(t.Context())
		first()
		synctest.Wait()
		if len(admitted) != emptyCount {
			t.Fatal(len(admitted))
		}
		foreground()
		synctest.Wait()
		if len(admitted) != singleItem {
			t.Fatal(len(admitted))
		}
		(<-admitted)()
		second()
		if len(s.budget.global) != emptyCount || s.budget.marketActive != emptyCount {
			t.Fatal(s.budget.marketActive)
		}
	})
}
func TestRelayRotationDNSAttribution(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		officialFirst, cachedNext bool
	}{
		{name: string(SystemDNS), officialFirst: true, cachedNext: true},
		{name: pathGhproxyNet, cachedNext: true},
		{name: string(ThirdParty)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, _ := relayFixture(t, http.StatusOK, nil)
				cache := func(host string) {
					entry := s.dns.entry(host)
					entry.ips, entry.until = []netip.Addr{netip.MustParseAddr(test1111)}, time.Now().Add(time.Hour)
				}
				exhaust := func(req *http.Request) (*http.Response, error) {
					_, err := (&dnsQuery{done: make(chan struct{})}).wait(req.Context())
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatal(err)
					}
					return nil, err
				}
				if tc.officialFirst {
					s.SetAssetOrder(officialFirstOrder())
					s.client.Transport = roundTripFunc(exhaust)
					cache(RelayHost)
				}
				if tc.cachedNext {
					cache(pathGhproxyNet)
				}
				var hosts []string
				s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
					hosts = append(hosts, req.URL.Host)
					if req.URL.Host != RelayHost {
						return budgetResponse(req, http.StatusOK), nil
					}
					if tc.officialFirst {
						return nil, io.ErrUnexpectedEOF
					}
					return exhaust(req)
				})
				policy := AssetPolicy{SHA256: testSHA, RelayOrder: []string{RelayID, relayGhproxyNet}}
				for i := range relayStallThreshold {
					policy.TaskID = strconv.Itoa(i)
					hosts = nil
					_, id := openTestRelay(t, s, policy)
					if tc.cachedNext && (id != relayGhproxyNet || !slices.Equal(hosts, []string{RelayHost, pathGhproxyNet})) {
						t.Fatal(id, hosts)
					}
					if tc.officialFirst {
						time.Sleep(time.Minute + time.Second)
					}
				}
				h := &s.relays[RelayID].health
				if tc.officialFirst && h.connection.failures != relayStallThreshold {
					t.Fatal(h.connection, h.rotation)
				}
				hosts = nil
				policy.TaskID = strconv.Itoa(relayStallThreshold)
				openTestRelay(t, s, policy)
				if len(hosts) == emptyCount || (hosts[firstIndex] == RelayHost) != tc.cachedNext {
					t.Fatal(hosts, h.rotation)
				}
			})
		})
	}
}

func TestRelayRotationWithoutExtensions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		var hosts []string
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			hosts = append(hosts, req.URL.Host)
			if req.URL.Host == RelayHost {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			return budgetResponse(req, http.StatusOK), nil
		})
		for i := range relayStallThreshold {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, _, err := s.DoAsset(req, AssetPolicy{TaskID: strconv.Itoa(i), SHA256: testSHA})
			if res != nil {
				res.Body.Close()
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(hosts, err)
			}
		}
		_, id := openTestRelay(t, s, AssetPolicy{TaskID: strconv.Itoa(relayStallThreshold), SHA256: testSHA})
		if id != relayGhproxyNet || !slices.Equal(hosts, []string{RelayHost, RelayHost, pathGhproxyNet}) {
			t.Fatal(id, hosts)
		}
	})
}

func TestRelayRotationAdvancesAfterStalledSubstitute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		a, b, alias, c := testExtension(firstIndex), testExtension(secondIndex), testExtension(thirdIndex), testExtension(fourthIndex)
		alias.Group = b.Group
		s.SetRelayChoices([]RelayChoice{a, b, alias, c})
		var hosts []string
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			hosts = append(hosts, req.URL.Host)
			if req.URL.Host != c.Endpoint.Host {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			return budgetResponse(req, http.StatusOK), nil
		})
		for i := range sampleCount5 {
			openTestRelay(t, s, AssetPolicy{TaskID: strconv.Itoa(i), SHA256: testSHA})
		}
		if !slices.Equal(hosts, []string{a.Endpoint.Host, a.Endpoint.Host, b.Endpoint.Host, c.Endpoint.Host, a.Endpoint.Host}) {
			t.Fatal(hosts)
		}
	})
}

func TestRelayScoringIsObservationalAndBounded(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	a, b := testExtension(firstIndex), testExtension(secondIndex)
	c := customChoice(t, mirrorPrefix)
	c.Enabled = false
	s.SetRelayChoices([]RelayChoice{a, b})
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, http.StatusOK), nil })
	now := time.Now()
	for range sampleMinimum {
		for _, choice := range []RelayChoice{a, b} {
			sample := relaySample{at: now, class: remainingSmall, first: time.Second}
			if choice.ID == b.ID {
				sample.first = time.Millisecond
			}
			s.relays[choice.ID].health.observe(sample, RelayVerified, now)
		}
	}
	open := func() RelayRound {
		round := RelayRound{}
		openTestRelay(t, s, AssetPolicy{Size: singleItem, SHA256: testSHA, Round: &round})
		return round
	}
	if observed := open(); observed.Static != a.ID || observed.Proposed != b.ID || observed.FirstAttempt != a.ID || observed.FirstSend != a.ID {
		t.Fatal(observed)
	}
	s.trialRanking = true
	if trial := open(); trial.FirstAttempt != b.ID || trial.FirstSend != b.ID {
		t.Fatal(trial)
	}
	s.SetRelayChoices([]RelayChoice{a, c, b})
	if trial := open(); trial.FirstAttempt != a.ID || trial.Proposed != a.ID {
		t.Fatal(trial)
	}
	if sampleClass(largeRemaining, largeRemaining-singleItem) != remainingSmall {
		t.Fatal(largeRemaining)
	}
}

func TestRelayTrialRemainsExclusiveUntilVerified(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		c := testExtension(firstIndex)
		s.SetRelayChoices([]RelayChoice{c})
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, http.StatusOK), nil })
		policy := AssetPolicy{SHA256: testSHA}
		late, _ := openTestRelay(t, s, policy)
		for i := range failureThreshold {
			res, id := openTestRelay(t, s, policy)
			if id != c.ID {
				t.Fatal(i, id)
			}
			FinishAsset(res, RelayInterrupted)
			time.Sleep(time.Minute)
		}
		held, id := openTestRelay(t, s, policy)
		if id != c.ID || len(s.relays[c.ID].slot) != emptyCount {
			t.Fatal(id)
		}
		FinishAsset(late, RelayVerified)
		_, id = openTestRelay(t, s, policy)
		if id != sourceOfficial || s.relayPreferred != emptyString {
			t.Fatal(id, s.relayPreferred)
		}
		FinishAsset(held, RelayNeutral)
		again, id := openTestRelay(t, s, policy)
		if id != c.ID {
			t.Fatal(id)
		}
		FinishAsset(held, RelayVerified)
		if s.relayPreferred != emptyString {
			t.Fatal(s.relayPreferred)
		}
		FinishAsset(again, RelayVerified)
		if s.relayPreferred != c.ID || !s.relays[c.ID].health.probeable() {
			t.Fatal(s.relayPreferred)
		}
	})
}

func (g *relayGroup) reserve() bool {
	g.budget.mu.Lock()
	defer g.budget.mu.Unlock()
	return g.reserveLocked()
}

func TestRelaySameEndpointGroupingCarriesReservations(t *testing.T) {
	s := isolatedDNS(t)
	c := customChoice(t, mirrorBase)
	other := testExtension(firstIndex)
	ext := testExtension(secondIndex)
	ext.Endpoint = c.Endpoint
	ext.Group = other.Group
	s.SetRelayChoices([]RelayChoice{c, other})
	old := s.relays[c.ID].relayGroup
	active := s.relays[other.ID].relayGroup
	if !old.reserve() || !active.reserve() {
		t.Fatal(mirrorMismatch)
	}
	s.SetRelayChoices([]RelayChoice{c, other, ext})
	if s.relays[c.ID].relayGroup != active || s.relays[ext.ID] != nil {
		t.Fatal(s.RelayOrder())
	}
	active.release()
	if active.reserve() {
		t.Fatal(mirrorMismatch)
	}
	until := time.Now().Add(time.Hour)
	old.deferHost(c.Endpoint.Host, until)
	old.release()
	if !active.until().Equal(until) || !active.reserve() {
		t.Fatal(active.until())
	}
	active.release()
}
func TestOfficialPoolReuseRequiresMatchingLiveCandidates(t *testing.T) {
	cert, roots := testCertificate(t, githubHost)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != githubHost || r.TLS.ServerName != githubHost {
			t.Error(r.Host, r.TLS.ServerName)
		}
		_, _ = io.WriteString(w, testAsset)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	defer srv.Close()
	hosts := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
	s := New(hosts, false)
	defer s.Close()
	s.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
	var dials atomic.Int32
	s.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(singleIncrement)
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	read := func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, id, err := s.DoAsset(req, AssetPolicy{Order: officialFirstOrder()})
		if err != nil || id != sourceOfficial {
			t.Fatal(id, err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || string(data) != testAsset {
			t.Fatal(err, string(data))
		}
	}
	read()
	read()
	if dials.Load() != singleItem {
		t.Fatal(dials.Load())
	}
	hosts.mu.Lock()
	hosts.snapshot.Entries[githubHost] = []string{test1111}
	hosts.mu.Unlock()
	read()
	if dials.Load() != sampleCount2 {
		t.Fatal(dials.Load())
	}
}

func TestLimitedProbeNeverBypassesAuthorization(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	ext := testExtension(firstIndex)
	c := customChoice(t, mirrorPrefix)
	c.Enabled = false
	ext.MaxFileBytes = singleItem
	s.SetRelayChoices([]RelayChoice{ext, c})
	calls := emptyCount
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { calls++; return budgetResponse(r, http.StatusOK), nil })
	for _, id := range []string{BuiltinRelayID, c.ID, ext.ID, RelayID} {
		if s.ProbeEnabledRelay(t.Context(), id) == nil || calls != emptyCount {
			t.Fatal(id, calls)
		}
	}
	if s.ProbeRelay(t.Context(), c.ID) == nil || calls != singleItem {
		t.Fatal(calls)
	}
}

func TestRelayReplayConsumesAttemptAndDailyRequest(t *testing.T) {
	cert, roots := testCertificate(t, RelayHost)
	for _, tc := range []struct {
		remaining      int
		requests, sent int64
	}{
		{singleItem, sampleCount3, sampleCount2},
		{sampleCount2, sampleCount2, sampleCount2},
		{sampleCount2, sampleCount3, sampleCount3},
	} {
		var requests atomic.Int64
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if requests.Add(singleIncrement) == sampleCount2 {
				// The second GET reached the application on a pooled socket.
				// Close before responding to make net/http replay that GET.
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				return
			}
			_, _ = io.WriteString(w, testAsset)
		}))
		server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
		server.StartTLS()
		t.Cleanup(server.Close)
		s, _ := relayFixture(t, http.StatusOK, nil)
		s.SetRelayChoices(DefaultRelays()[:singleItem])
		s.budget.usage.limits = map[string]dailyLimit{RelayID: {Requests: tc.requests, Zone: time.UTC}}
		s.relayClient.Transport = s.relayTransport
		s.relayTransport.TLSClientConfig = &tls.Config{RootCAs: roots}
		s.relayTransport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}
		read := func(round *RelayRound) string {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, id, err := s.DoAsset(req, AssetPolicy{Round: round, SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if _, err = io.Copy(io.Discard, res.Body); err != nil {
				t.Fatal(err)
			}
			FinishAsset(res, RelayNeutral)
			return id
		}
		if id := read(&RelayRound{}); id != RelayID {
			t.Fatal(id)
		}
		round := &RelayRound{Attempts: relayAttemptLimit - tc.remaining}
		got := read(round)
		var used int64
		for _, row := range s.budget.usage.rows {
			used += row.Requests
		}
		if requests.Load() != tc.sent || used != tc.sent || round.Attempts != relayAttemptLimit-tc.remaining+int(tc.sent)-singleItem || (got == RelayID) != (tc.sent == sampleCount3) {
			t.Fatal(tc, got, round, requests.Load(), used)
		}
	}
}

func TestHiddenExtensionOnlyContributesOperatorFacts(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	c := customChoice(t, mirrorPrefix)
	hidden := testExtension(firstIndex)
	hidden.Enabled = false
	hidden.Endpoint.Host = c.Endpoint.Host
	hidden.Group = RelayID
	s.SetRelayChoices([]RelayChoice{hidden, c, DefaultRelays()[firstIndex]})
	if len(s.RelayStatuses()) != sampleCount2 || slices.Contains(s.RelayOrder(), hidden.ID) || s.relays[hidden.ID] != nil || s.relays[c.ID].relayGroup != s.relays[RelayID].relayGroup {
		t.Fatal(s.RelayStatuses())
	}
	s.relays[c.ID].deferHost(c.Endpoint.Host, time.Now().Add(time.Hour))
	if s.relays[RelayID].available(time.Now()) || s.ProbeRelay(t.Context(), hidden.ID) == nil {
		t.Fatal(s.RelayStatuses())
	}
}

func TestOfficialTimeOnlyReservedForEligibleRelay(t *testing.T) {
	s := isolatedDNS(t)
	c := testExtension(firstIndex)
	c.MaxFileBytes = extensionTestLimit
	s.SetFallbackEnabled(true)
	s.SetRelayChoices([]RelayChoice{c})
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test1111)}, nil
	}
	if _, err := s.queryDNS(c.Endpoint.Host, nil).wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	path := assetPath{remaining: []AssetRoute{ThirdParty}, relayOrder: s.RelayOrder()}
	for _, req := range []relayRequirements{
		{}, {size: extensionTestLimit + singleItem},
		{size: singleItem, round: RelayRound{Attempts: relayAttemptLimit}},
		{size: singleItem, round: RelayRound{QueueWait: relayQueueBudget}},
	} {
		path.relayNeeds = req
		if s.readyRelay(path) {
			t.Fatal(req)
		}
	}
	path.relayNeeds = relayRequirements{size: singleItem}
	s.relays[c.ID].health.byteRange.until = time.Now().Add(time.Minute)
	if !s.readyRelay(path) {
		t.Fatal(path)
	}
	path.relayNeeds.resume = true
	if s.readyRelay(path) {
		t.Fatal(path)
	}
}

func TestLateSuccessDoesNotLiftStatusCooldown(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	c := testExtension(firstIndex)
	s.SetRelayChoices([]RelayChoice{c})
	code := http.StatusOK
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, code), nil })
	policy := AssetPolicy{SHA256: testSHA}
	late, _ := openTestRelay(t, s, policy)
	code = http.StatusBadGateway
	openTestRelay(t, s, policy)
	FinishAsset(late, RelayVerified)
	if s.relays[c.ID].available(time.Now()) || s.relayPreferred != emptyString {
		t.Fatal(s.RelayStatuses(), s.relayPreferred)
	}
}

func TestRelaySubstituteRemovedBeforeTurn(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	a, b, c := testExtension(firstIndex), testExtension(secondIndex), testExtension(thirdIndex)
	s.SetRelayChoices([]RelayChoice{a, b, c})
	s.relays[a.ID].health.rotation.stalls = relayStallThreshold
	s.SetRelayChoices([]RelayChoice{a, c})
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, http.StatusOK), nil })
	round := RelayRound{}
	_, id := openTestRelay(t, s, AssetPolicy{Round: &round, SHA256: testSHA})
	if id != c.ID || round.Exclusion != excludeRotation || round.FirstSend != c.ID {
		t.Fatal(id, round)
	}
}

func TestCustomProbesRespectEndpointCooldown(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	c := customChoice(t, mirrorPrefix)
	s.SetRelayChoices([]RelayChoice{c})
	var calls int
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return budgetResponse(req, http.StatusBadGateway), nil
	})
	if s.ProbeRelay(t.Context(), c.ID) == nil || s.ProbeRelay(t.Context(), c.ID) == nil || s.ProbeRelayDraft(t.Context(), c.Endpoint) == nil || calls != singleItem {
		t.Fatal(calls)
	}
	draft := customChoice(t, mirrorQuery)
	if s.ProbeRelayDraft(t.Context(), draft.Endpoint) == nil || s.ProbeRelayDraft(t.Context(), draft.Endpoint) == nil || calls != sampleCount2 {
		t.Fatal(calls)
	}
}

func TestRecoveredOriginIsolatesOriginalDefinition(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	c := testExtension(firstIndex)
	s.SetRelayChoices([]RelayChoice{c})
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, http.StatusOK), nil })
	res, _ := openTestRelay(t, s, AssetPolicy{SHA256: testSHA})
	origin := AssetOrigin(res)
	FinishAsset(res, RelayNeutral)
	replacement := testExtension(secondIndex)
	replacement.Endpoint, replacement.Group = c.Endpoint, c.Group
	replacement.Sequence++
	replacement.Revision++
	s.SetRelayChoices([]RelayChoice{replacement})
	prefix := StoredRelayID(c.ID)
	s.RejectRelayPrefix(prefix, RelayOrigin{})
	s.RejectRelayPrefix(replacement.ID, origin)
	if !s.relays[replacement.ID].available(time.Now()) {
		t.Fatal(replacement)
	}
	s.RejectRelayPrefix(prefix, origin)
	conflict, blocked := s.relays[replacement.ID].conflict()
	if !blocked || conflict.ID != c.ID || conflict.Revision != c.Revision || conflict.Sequence != c.Sequence || s.relays[replacement.ID].available(time.Now()) {
		t.Fatal(conflict, blocked)
	}
	s.SetRelayChoices(DefaultRelays())
	s.RejectRelayPrefix(RelayID, RelayOrigin{})
	if s.relays[RelayID].available(time.Now()) {
		t.Fatal(s.RelayStatuses())
	}
}

func TestFalseSuccessPageCoolsWholeAndResumedResponses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		c := testExtension(firstIndex)
		s.SetRelayChoices([]RelayChoice{c})
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, http.StatusOK), nil })
		for _, task := range []string{testAsset, testAsset, testUnknown} {
			res, id := openTestRelay(t, s, AssetPolicy{TaskID: task, SHA256: testSHA})
			if id != c.ID {
				t.Fatal(task, id)
			}
			FinishAsset(res, RelayErrorPage)
		}
		state := s.relays[c.ID]
		if state.health.allowed(false, time.Now()) || state.health.allowed(true, time.Now()) || state.isolated() {
			t.Fatal(state.health)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(headerRange, probeRange)
		round := RelayRound{}
		res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, Round: &round})
		if res != nil {
			res.Body.Close()
		}
		if id != sourceOfficial || round.Attempts != emptyCount || !errors.Is(err, ErrNoRange) {
			t.Fatal(id, round, err)
		}
		time.Sleep(time.Minute)
		res, id = openTestRelay(t, s, AssetPolicy{SHA256: testSHA})
		if id != c.ID || state.health.trial == nil {
			t.Fatal(id)
		}
		FinishAsset(res, RelayVerified)
		if !state.health.probeable() {
			t.Fatal(state.health)
		}
	})
}

func TestDraftProbeRegroupHoldsAliasUntilBodyClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		child, calls := relayFixture(t, http.StatusOK, nil)
		child.ShareBudget(s)
		ep := customChoice(t, mirrorPrefix).Endpoint
		reader, writer := io.Pipe()
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			res := budgetResponse(req, http.StatusPartialContent)
			res.Header.Set(headerContentRange, probeContentRange)
			res.Body = reader
			return res, nil
		})
		done := make(chan error, signalBuffer)
		go func() { done <- s.ProbeRelayDraft(t.Context(), ep) }()
		synctest.Wait()
		hidden := testExtension(firstIndex)
		hidden.Enabled, hidden.Endpoint.Host, hidden.Group = false, ep.Host, RelayID
		s.SetRelayChoices([]RelayChoice{DefaultRelays()[firstIndex], hidden})
		_, id := openTestRelay(t, child, AssetPolicy{SHA256: testSHA})
		if id != sourceOfficial || *calls != emptyCount {
			t.Error(id, *calls)
		}
		writer.Close()
		if err := <-done; err == nil {
			t.Fatal(mirrorMismatch)
		}
		_, id = openTestRelay(t, child, AssetPolicy{SHA256: testSHA})
		if id != RelayID || *calls != singleItem {
			t.Fatal(id, *calls)
		}
	})
}

func TestQueuedDraftCannotIgnoreNewOperatorCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		ep := customChoice(t, mirrorPrefix).Endpoint
		s.budget.mu.Lock()
		old := s.budget.groupLocked(ep.Host)
		s.budget.mu.Unlock()
		if !old.reserve() {
			t.Fatal(mirrorMismatch)
		}
		var calls int
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			return budgetResponse(req, http.StatusOK), nil
		})
		done := make(chan error, signalBuffer)
		go func() { done <- s.ProbeRelayDraft(t.Context(), ep) }()
		synctest.Wait()
		s.relays[RelayID].deferHost(RelayHost, time.Now().Add(time.Hour))
		hidden := testExtension(firstIndex)
		hidden.Enabled, hidden.Endpoint.Host, hidden.Group = false, ep.Host, RelayID
		before := time.Now()
		s.SetRelayChoices([]RelayChoice{DefaultRelays()[firstIndex], hidden})
		if err := <-done; !errors.Is(err, errNoAvailableRelay) || calls != emptyCount || time.Since(before) != noDelay {
			t.Fatal(err, calls)
		}
		old.release()
		if err := s.ProbeRelayDraft(t.Context(), ep); err == nil || calls != emptyCount {
			t.Fatal(err, calls)
		}
	})
}

func TestRangeAndLengthFailuresStayScopedToCapability(t *testing.T) {
	for _, tc := range []struct {
		outcome RelayOutcome
		resume  bool
	}{
		{RelayBadRange, true},
		{RelayBadLength, false},
		{RelayBadLength, true},
	} {
		s, _ := relayFixture(t, http.StatusOK, nil)
		state := s.relays[RelayID]
		for _, task := range []string{testAsset, testUnknown} {
			stage := &relayStage{resume: tc.resume, policy: AssetPolicy{TaskID: task}}
			attempt, err := s.startAttempt(stage, state.status.RelaySource, state, s.exitVersion)
			if err != nil {
				t.Fatal(err)
			}
			attempt.finish(tc.outcome)
		}
		if state.health.allowed(tc.resume, time.Now()) || !state.health.allowed(!tc.resume, time.Now()) {
			t.Fatal(tc, state.health)
		}
	}
}

func TestRelayTooLargeSurvivesInterruptedStreamOnlyForThisTask(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	a, b, c := testExtension(firstIndex), testExtension(secondIndex), testExtension(thirdIndex)
	s.SetRelayChoices([]RelayChoice{a, b, c})
	var calls []string
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Host)
		if len(calls) == singleItem {
			return budgetResponse(req, http.StatusRequestEntityTooLarge), nil
		}
		return budgetResponse(req, http.StatusOK), nil
	})
	var saved, round RelayRound
	policy := AssetPolicy{Round: &round, SHA256: testSHA, Size: extensionTestLimit, SaveRound: func(next RelayRound) error {
		saved = next
		return nil
	}}
	res, id := openTestRelay(t, s, policy)
	if id != b.ID {
		t.Fatal(id, calls)
	}
	policy.BodyFailed(res, id)
	round = saved
	_, id = openTestRelay(t, s, policy)
	if id != c.ID || round.Attempts != sampleCount3 || !slices.Equal(calls, []string{a.Endpoint.Host, b.Endpoint.Host, c.Endpoint.Host}) {
		t.Fatal(id, calls, round)
	}
	_, id = openTestRelay(t, s, AssetPolicy{Round: &RelayRound{}, SHA256: testSHA, Size: singleItem})
	if id != a.ID {
		t.Fatal(id, calls)
	}
}

func TestRelayTooLargeSaveFailureStopsFallback(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	a, b := testExtension(firstIndex), testExtension(secondIndex)
	s.SetRelayChoices([]RelayChoice{a, b})
	var calls int
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return budgetResponse(req, http.StatusRequestEntityTooLarge), nil
	})
	policy := AssetPolicy{Round: &RelayRound{}, SHA256: testSHA, SaveRound: func(next RelayRound) error {
		if next.TooLarge != emptyString {
			return io.ErrClosedPipe
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, id, err := s.DoAsset(req, policy)
	if !errors.Is(err, io.ErrClosedPipe) || res != nil || id != a.ID || calls != singleItem {
		t.Fatal(res, id, err, calls)
	}
}

func TestRelayQueueBudgetSurvivesInterruptedStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := relayFixture(t, http.StatusOK, nil)
		a, b := testExtension(firstIndex), testExtension(secondIndex)
		s.SetRelayChoices([]RelayChoice{a, b})
		first, second := s.relays[a.ID].relayGroup, s.relays[b.ID].relayGroup
		if !first.reserve() || !second.reserve() {
			t.Fatal(s.RelayStatuses())
		}
		defer second.release()
		time.AfterFunc(relayQueueBudget/connectionBudgetDivisor, first.release)
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) { return budgetResponse(req, http.StatusOK), nil })
		start := time.Now()
		round := &RelayRound{}
		policy := AssetPolicy{Round: round, SHA256: testSHA}
		res, id := openTestRelay(t, s, policy)
		if id != a.ID || round.QueueWait != relayQueueBudget/connectionBudgetDivisor || round.Exclusion != excludeBusy {
			t.Fatal(id, round)
		}
		policy.BodyFailed(res, id)
		_, id = openTestRelay(t, s, policy)
		if id != sourceOfficial || round.QueueWait != relayQueueBudget || time.Since(start) != relayQueueBudget {
			t.Fatal(id, round, time.Since(start))
		}
	})
}

func TestRelaySamplesRetainSeparateBuckets(t *testing.T) {
	var h relayHealth
	now := time.Now()
	for _, resume := range []bool{true, false} {
		for _, class := range []remainingSize{remainingLarge, remainingSmall, remainingUnknown} {
			for i := range sampleLimit {
				h.observe(relaySample{at: now.Add(-time.Duration(i) * time.Second), class: class, resume: resume}, RelayVerified, now)
			}
			h.observe(relaySample{at: now.Add(-time.Minute), class: class, resume: resume}, RelayInterrupted, now)
		}
	}
	for _, resume := range []bool{true, false} {
		for _, class := range []remainingSize{remainingLarge, remainingSmall, remainingUnknown} {
			score, ok := h.score(RelaySource{}, class, resume, now)
			if !ok || score.reliability != reliabilityBands {
				t.Fatal(class, resume, score)
			}
		}
	}
}

func TestRelayProposalAttemptAndSendAreDistinct(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	a, b := testExtension(firstIndex), testExtension(secondIndex)
	s.SetRelayChoices([]RelayChoice{a, b})
	s.trialRanking = true
	now := time.Now()
	for range sampleMinimum {
		s.relays[a.ID].health.observe(relaySample{at: now, class: remainingSmall, first: time.Second}, RelayVerified, now)
		s.relays[b.ID].health.observe(relaySample{at: now, class: remainingSmall, first: time.Millisecond}, RelayVerified, now)
	}
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == b.Endpoint.Host {
			return nil, errNoUsableDNSCandidates
		}
		return budgetResponse(req, http.StatusOK), nil
	})
	round := &RelayRound{}
	policy := AssetPolicy{Round: round, Size: singleItem, SHA256: testSHA}
	if !s.relays[b.ID].reserve() {
		t.Fatal(s.RelayStatuses())
	}
	openTestRelay(t, s, policy)
	s.relays[b.ID].release()
	if !round.Comparable || round.Static != a.ID || round.Proposed != b.ID || round.FirstAttempt != a.ID || round.FirstSend != a.ID || round.Exclusion != excludeBusy {
		t.Fatal(round)
	}
	*round = RelayRound{}
	openTestRelay(t, s, policy)
	if !round.Comparable || round.Static != a.ID || round.Proposed != b.ID || round.FirstAttempt != b.ID || round.FirstSend != a.ID || round.Exclusion != emptyString {
		t.Fatal(round)
	}
}
