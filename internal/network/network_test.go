package network

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"testing/synctest"
	"time"
)

func TestParseHosts(t *testing.T) {
	entries, err := ParseHosts([]byte(fixtureParseHosts))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || len(entries[githubHost]) != 1 || entries[githubHost][0] != test8888 {
		t.Fatalf(msgBadEntries, entries)
	}
	for _, input := range []string{emptyObject, emptyArray, test8888ParseHosts, test10001GithubCom, test19818022GithubCom} {
		if _, err := ParseHosts([]byte(input)); err == nil {
			t.Fatalf(msgAccepted, input)
		}
	}
}

func TestURLBoundary(t *testing.T) {
	for _, input := range []string{urlGithubComA, urlGithubComEvilTestA, urlUserGithubComA, urlGithubCom444A, url127001A} {
		u, parseErr := url.Parse(input)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		if ValidateURL(u) == nil {
			t.Fatalf(msgAccepted, input)
		}
	}
}

func testCertificate(t *testing.T, hosts ...string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: testTest}, DNSNames: hosts, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: testCertificate2, Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: testRSAPrivateKEY, Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: testCertificate2, Bytes: der}))
	return cert, pool
}

func TestAssetRedirectDNSFallback(t *testing.T) {
	t.Run(testMissingCDNMapping, func(t *testing.T) { testAssetRedirect(t, PreferredIP, nil) })
	t.Run(testUnreachableCDNMapping, func(t *testing.T) { testAssetRedirect(t, PreferredIP, []string{test8844}) })
	t.Run("DNS entry with mapped CDN", func(t *testing.T) { testAssetRedirect(t, SystemDNS, []string{test8888}) })
}

// Report the selected address to httptrace while routing the socket to the test server.
type redirectTestConn struct {
	net.Conn
	peer net.Addr
}

func (c redirectTestConn) RemoteAddr() net.Addr { return c.peer }

func testAssetRedirect(t *testing.T, entryRoute AssetRoute, cdnIPs []string) {
	const cdn = "release-assets.githubusercontent.com"
	cert, pool := testCertificate(t, githubHost, cdn)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != r.TLS.ServerName {
			t.Errorf(msgHostDiffersFromSNI, r.Host, r.TLS.ServerName)
		}
		switch r.Host {
		case githubHost:
			http.Redirect(w, r, httpsPrefix+cdn+testFile, http.StatusFound)
		case cdn:
			if r.Header.Get(headerRange) == testBytes3 {
				w.Header().Set(headerContentRange, testBytes356)
				w.WriteHeader(http.StatusPartialContent)
				if _, err := w.Write([]byte(testDef)); err != nil {
					t.Error(err)
				}
				return
			}
			if _, err := w.Write([]byte(testAbcdef)); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf(msgUnexpectedHost, r.Host)
		}
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	entries := map[string][]string{cdn: cdnIPs}
	dnsHost := githubHost
	if entryRoute == PreferredIP {
		entries[githubHost] = []string{test8888}
		dnsHost = cdn
	}
	s := New(&Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: entries}}, false)
	defer s.Close()
	s.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	s.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != dnsHost {
			return nil, errors.New("host requires its mapping: " + host)
		}
		return []netip.Addr{netip.MustParseAddr(test1111)}, nil
	}
	s.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == test8844443 {
			return nil, errors.New(testUnreachableCDNMapping)
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		if err != nil {
			return nil, err
		}
		return redirectTestConn{conn, net.TCPAddrFromAddrPort(netip.MustParseAddrPort(address))}, nil
	}
	for _, order := range []AssetOrder{DefaultAssetOrder(), {PreferredIP, ThirdParty, SystemDNS}, {SystemDNS, PreferredIP, ThirdParty}} {
		for _, want := range []string{testAbcdef, testDef} {
			req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
			if requestErr != nil {
				t.Fatal(requestErr)
			}
			if want == testDef {
				req.Header.Set(headerRange, testBytes3)
			}
			res, source, err := s.DoAsset(req, AssetPolicy{Order: order, SHA256: testSHA})
			if err != nil {
				t.Errorf(msgTestAssetRedirect, order, err)
				continue
			}
			data, err := io.ReadAll(res.Body)
			if err := res.Body.Close(); err != nil {
				t.Error(err)
			}
			if err != nil || string(data) != want || source != sourceOfficial || AssetResponseRoute(res) != entryRoute {
				t.Errorf(msgDataSourceErr, order, data, source, err)
			}
			if entryRoute == SystemDNS {
				last := s.Observations()
				if got := last[len(last)-1]; got.Host != cdn || got.IP != test8888 || got.Route != sourceOfficialMapping {
					t.Fatalf("unexpected CDN observation: %+v", got)
				}
			}
		}
	}
}

func TestLatencyWindowSurvivesDiagnosticBursts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New(nil, true)
		defer s.Close()
		s.record(Observation{Route: sourceOfficialMapping, Status: 200, Duration: time.Second})
		time.Sleep(time.Minute)
		for range 101 {
			s.record(Observation{Route: sourceSystemDNS, Status: 200})
		}
		for range 100 {
			s.record(Observation{Route: connectionAttemptKey})
		}
		if len(s.Observations()) != 100 {
			t.Fatal("diagnostic history exceeded its limit")
		}
		time.Sleep(29 * time.Minute)
		items := s.LatencyObservations()
		if len(items) != 102 || items[0].Duration != time.Second {
			t.Fatalf("lost in-window samples: %d", len(items))
		}
		time.Sleep(time.Second)
		if got := len(s.LatencyObservations()); got != 101 {
			t.Fatalf("expired samples retained: %d", got)
		}
		time.Sleep(time.Minute)
		if got := len(s.LatencyObservations()); got != 0 {
			t.Fatalf("idle window still contains %d samples", got)
		}
	})
}

func TestOfficialHostAndTLSArePreserved(t *testing.T) {
	cert, pool := testCertificate(t, githubHost, RelayHost)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == RelayHost && r.TLS.ServerName == RelayHost {
			if _, err := w.Write([]byte(testRelay)); err != nil {
				t.Error(err)
			}
			return
		}
		if r.Host != githubHost || r.TLS.ServerName != githubHost {
			t.Errorf(msgIdentityChanged, r.Host, r.TLS.ServerName)
		}
		if _, err := w.Write([]byte(testOk)); err != nil {
			t.Error(err)
		}
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	s := New(nil, true)
	defer s.Close()
	s.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	s.transport.DialTLSContext = nil
	// Only this test redirects the socket to the fixture; TLS still verifies github.com.
	s.transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	req, requestErr := http.NewRequestWithContext(context.Background(), http.MethodGet, urlGithubComTest, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(res.Body)
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if err != nil || string(data) != testOk {
		t.Fatalf(msgOfficialHostAndTLSArePreserved, data, err)
	}
	if len(s.Observations()) != 1 || s.Observations()[0].Status != 200 {
		t.Fatal(s.Observations())
	}
	s.transport.CloseIdleConnections()
	s.transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if res, err := s.Do(req); err == nil {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		t.Fatal(msgAcceptedUntrustedCertificate)
	}
	t.Run(testTUNOfficialThenEnabledRelay, func(t *testing.T) {
		tun := New(nil, true)
		defer tun.Close()
		tun.SetFallbackEnabled(true)
		// Each simulated route change must force a fresh dial.
		tun.transport.DisableKeepAlives = true
		tun.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
		tun.relayTransport.TLSClientConfig = tun.transport.TLSClientConfig.Clone()
		tun.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
			ip := test19818010
			if host == RelayHost {
				ip = test19818011
			}
			return []netip.Addr{netip.MustParseAddr(ip)}, nil
		}
		tun.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}
		if check := tun.CompareEndpoint(t.Context(), githubHost); !check.SyntheticDNS || check.Status != 200 || check.Error != emptyString {
			t.Fatal(check)
		}
		asset, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		res, source, err := tun.DoAsset(asset, AssetPolicy{SHA256: testSHA})
		if err != nil || source != sourceOfficial {
			t.Fatal(source, err)
		}
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		tun.transport.CloseIdleConnections()
		tun.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != test19818011443 {
				return nil, errors.New(testOfficialUnreachable)
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}
		res, source, err = tun.DoAsset(asset, AssetPolicy{SHA256: testSHA})
		if err != nil || source != RelayID {
			t.Fatal(source, err)
		}
		data, err := io.ReadAll(res.Body)
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		if err != nil || string(data) != testRelay {
			t.Fatal(string(data), err)
		}
	})
	bad := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error(msgBadCandidateMustFailTLS) }))
	defer bad.Close()
	fallback := New(&Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888, test1111}}}}, false)
	defer fallback.Close()
	fallback.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	var attempts []string
	fallback.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
		attempts = append(attempts, address)
		target := server.Listener.Addr().String()
		if address == test8888443 {
			target = bad.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	fallback.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		t.Error(msgHealthySecondMappingShouldNotNeedDNS)
		return nil, nil
	}
	res, err = fallback.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if len(attempts) != 2 || attempts[1] != test1111443 {
		t.Fatalf(msgTLSFallbackSkipped, attempts)
	}
	// Comparison must not reuse the connection above or modify user's preferences.
	fallback.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test8844)}, nil
	}
	check := fallback.CompareEndpoint(context.Background(), githubHost)
	// A loopback stage may finish within a single clock tick.
	if check.Status != 200 || check.IP == emptyString || check.Route != sourceOfficialMapping || check.TLSVersion == emptyString || check.Issuer != testTest || check.Reused {
		t.Fatalf(msgIncompleteComparison, check)
	}
	if check.Baseline == nil || check.Baseline.Status != 200 || check.Baseline.Route != sourceSystemDNS || check.Baseline.Reused || !fallback.MappingEnabled() || len(attempts) != 4 || attempts[3] != test8844443 {
		t.Fatalf(msgComparisonFailedToIsolateSystemDNSAttempts, check.Baseline, attempts)
	}
	if _, _, err := fallback.sampleLocal(t.Context(), githubHost, test8888); err == nil {
		t.Fatal(msgAcceptedBadCertificateInLocalSelection)
	}
	if elapsed, status, err := fallback.sampleLocal(t.Context(), githubHost, test1111); err != nil || status != 200 || elapsed <= 0 {
		t.Fatal(elapsed, status, err)
	}
}

func TestSystemTUNRouteIsRestrictedAndPublicFirst(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	addresses := []netip.Addr{netip.MustParseAddr(test19818022), netip.MustParseAddr(test1981912)}
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return addresses, nil }
	var calls []string
	offline := errors.New(testTestOffline)
	s.dialSocket = func(_ context.Context, _, addr string) (net.Conn, error) {
		calls = append(calls, addr)
		return nil, offline
	}
	check := s.CompareEndpoint(t.Context(), githubHost)
	if !check.SyntheticDNS || check.Error == emptyString || len(calls) != 2 {
		t.Fatal(check, calls)
	}
	addresses = append(addresses, netip.MustParseAddr(test127001), netip.MustParseAddr(test19216801), netip.MustParseAddr(test8844))
	calls = nil
	if _, err := s.dial(t.Context(), transportTCP, testGithubCom443); !errors.Is(err, ErrSyntheticDNS) || !errors.Is(err, offline) || len(calls) != 3 || calls[0] != test8844443 {
		t.Fatal(err, calls)
	}
	addresses = addresses[:1]
	calls = nil
	for _, target := range []string{testGithubCom80, test19818022443, testExampleOrg443, RelayHost + httpsPortSuffix} {
		if _, err := s.dial(t.Context(), transportTCP, target); err == nil {
			t.Fatal(msgUnexpectedSuccessfulDial)
		}
	}
	s.SetFallbackEnabled(true)
	choices := DefaultRelays()
	choices[0].Enabled = false
	s.SetRelayChoices(choices)
	if _, err := s.dial(t.Context(), transportTCP, RelayHost+httpsPortSuffix); err == nil {
		t.Fatal(msgUnexpectedSuccessfulDial)
	}
	if len(calls) != 0 {
		t.Fatal(msgUnauthorizedTUNDial, calls)
	}
	s.SetRelayChoices(DefaultRelays())
	if _, err := s.dial(t.Context(), transportTCP, RelayHost+httpsPortSuffix); !errors.Is(err, offline) {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0] != test19818022443 {
		t.Fatal(calls)
	}
}
