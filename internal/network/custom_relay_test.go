package network

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"

	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	retrySecondsTest  = "120"
	mirrorHost        = "mirror.example.org"
	mirrorBase        = httpsPrefix + mirrorHost
	mirrorPrefix      = mirrorBase + "/gh/"
	mirrorPath        = mirrorPrefix + pathToken
	mirrorQuery       = mirrorBase + "/fetch?target={url}"
	mirrorQuerySlash  = mirrorBase + "/fetch/?target={url}"
	mirrorFetchPath   = "/fetch/"
	mirrorCanonical   = "https://MIRROR.example.org:443/gh"
	mirrorAsset       = "https://github.com/a/b/releases/download/v1/中文%20file%2B1.zip"
	mirrorTargetKey   = "target"
	mirrorBadScheme   = "http://mirror.example.org/"
	mirrorBadUser     = "https://abc@mirror.example.org/"
	mirrorBadPort     = mirrorBase + ":444/"
	mirrorBadHost     = "https://{url}.example.org/"
	mirrorExtra       = mirrorQuery + "&key=x"
	mirrorTraversal   = mirrorBase + "/%2e%2e/file"
	mirrorBadPath     = mirrorPath + "/more"
	mirrorBadQuery    = mirrorBase + "/?q=a{url}"
	mirrorBadFragment = mirrorBase + "/#a"
	mirrorBadIP       = "https://127.0.0.1/"
	mirrorMismatch    = "unexpected relay target or source"
	mirrorLeaked      = "unauthorized relay request"
	mirrorLocation    = "Location"
)

func customChoice(t *testing.T, raw string) RelayChoice {
	t.Helper()
	ep, err := ParseRelayEndpoint(raw, RelayURL)
	if err != nil {
		t.Fatal(err)
	}
	return (RelayChoice{}).Edit(testTest, ep, true)
}

func mirrorChoices(items ...RelayChoice) []RelayChoice {
	builtin := DefaultRelays()
	for i := range builtin {
		builtin[i].Enabled = false
	}
	return append(builtin, items...)
}

func TestCustomRelayStoredEndpoint(t *testing.T) {
	s := isolatedDNS(t)
	c := customChoice(t, mirrorQuerySlash)
	if err := ValidateRelays(mirrorChoices(c, customChoice(t, mirrorQuery))); err != nil {
		t.Fatal(err)
	}
	for _, field := range []func(*RelayEndpoint){
		func(ep *RelayEndpoint) { ep.Host = proxyLoopback },
		func(ep *RelayEndpoint) { ep.Prefix = slash + parentDir + slash },
		func(ep *RelayEndpoint) { ep.Query = emptyString },
		func(ep *RelayEndpoint) { ep.Format = RelayPath },
	} {
		bad := c
		field(&bad.Endpoint)
		if !errors.Is(ValidateRelays(mirrorChoices(bad)), ErrRelayAddress) || !errors.Is(s.ProbeRelayDraft(t.Context(), bad.Endpoint), ErrRelayAddress) {
			t.Fatal(mirrorMismatch, bad)
		}
	}
}

func TestCustomRelayTemplate(t *testing.T) {
	for _, raw := range []string{mirrorBadScheme, mirrorBadUser, mirrorBadPort, mirrorBadHost, mirrorExtra, mirrorTraversal, mirrorBadPath, mirrorBadQuery, mirrorBadFragment, mirrorBadIP} {
		if _, err := ParseRelayEndpoint(raw, RelayURL); !errors.Is(err, ErrRelayAddress) {
			t.Fatal(raw)
		}
	}
	c := customChoice(t, mirrorCanonical)
	alias := customChoice(t, mirrorPrefix+urlToken)
	if c.Endpoint != alias.Endpoint || !errors.Is(ValidateRelays(mirrorChoices(c, alias)), ErrDuplicateRelay) {
		t.Fatal(mirrorMismatch)
	}
	if !errors.Is(ValidateRelays(mirrorChoices(customChoice(t, httpsPrefix+RelayHost))), ErrDuplicateRelay) {
		t.Fatal(mirrorMismatch)
	}
	renamed := c.Edit(testAbcdef, c.Endpoint, true)
	changed := renamed.Edit(testAbcdef, customChoice(t, mirrorPath).Endpoint, false)
	if renamed.ID != c.ID || changed.ID == c.ID || alias.ID == c.ID || !IsRelay(c.ID) || IsRelay(sourceOfficial) || IsRelay(emptyString) {
		t.Fatal(mirrorMismatch)
	}
}

// Exercise DNS, TLS and the exact request URI received by a real HTTP server.
func TestCustomRelayRequests(t *testing.T) {
	cert, pool := testCertificate(t, mirrorHost)
	seen := make(chan *http.Request, signalBuffer)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, testDef)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	defer srv.Close()
	s := New(nil, false)
	defer s.Close()
	s.SetFallbackEnabled(true)
	s.relayTransport.TLSClientConfig = &tls.Config{RootCAs: pool}
	s.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != mirrorHost {
			t.Error(mirrorMismatch, host)
		}
		return []netip.Addr{netip.MustParseAddr(proxyLoopback), netip.MustParseAddr(test1981801), netip.MustParseAddr(test8888)}, nil
	}
	s.dialSocket = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != net.JoinHostPort(test8888, httpsPort) {
			t.Error(mirrorLeaked, addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	for _, raw := range []string{mirrorCanonical, mirrorPath, mirrorQuery, mirrorQuerySlash} {
		c := customChoice(t, raw)
		s.SetRelayChoices(mirrorChoices(c))
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, mirrorAsset, nil)
		req.Header.Set(headerRange, testBytes3)
		req.Header.Set(headerIfRange, quotedV1)
		req.Header.Set(testXTest, testPrivate)
		policy := AssetPolicy{Order: AssetOrder{ThirdParty, PreferredIP, SystemDNS}, SHA256: testSHA, ValidatorSource: sourceOfficial}
		if raw == mirrorPath {
			policy.ValidatorSource = c.ID
		}
		res, id, err := s.DoAsset(req, policy)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || string(body) != testDef || id != c.ID {
			t.Fatal(mirrorMismatch, id, err)
		}
		r := <-seen
		if r.Host != mirrorHost || r.TLS.ServerName != mirrorHost || r.Header.Get(testXTest) != emptyString || r.Header.Get(headerRange) != testBytes3 || (r.Header.Get(headerIfRange) == quotedV1) != (policy.ValidatorSource == id) {
			t.Fatal(mirrorLeaked)
		}
		switch raw {
		case mirrorQuery, mirrorQuerySlash:
			if raw == mirrorQuerySlash && r.URL.Path != mirrorFetchPath {
				t.Fatal(r.RequestURI)
			}
			if r.URL.Query().Get(mirrorTargetKey) != req.URL.String() {
				t.Fatal(r.RequestURI)
			}
		case mirrorPath:
			if httpsPrefix+r.Host+r.RequestURI != mirrorPrefix+strings.TrimPrefix(req.URL.EscapedPath(), slash) {
				t.Fatal(r.RequestURI)
			}
		default:
			if httpsPrefix+r.Host+r.RequestURI != mirrorPrefix+req.URL.String() {
				t.Fatal(r.RequestURI)
			}
		}
	}
	if _, err := s.dial(t.Context(), transportTCP, mirrorHost+httpsPortSuffix); err == nil {
		t.Fatal(mirrorLeaked)
	}
}

func TestCustomRelayNoRedirectAndIsolatedProbe(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	c := customChoice(t, mirrorQuery)
	c.Enabled = false
	s.SetRelayChoices(mirrorChoices(c))
	calls := emptyCount
	s.relayClient.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Get(mirrorTargetKey) != probeURL || r.Header.Get(headerRange) != probeRange {
			t.Error(mirrorLeaked)
		}
		resp := &http.Response{Request: r, StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(testDef))}
		switch calls {
		case sampleCount2:
			resp.StatusCode = http.StatusPartialContent
			resp.Header.Set(headerContentRange, probeContentRange)
		case sampleCount3:
			resp.StatusCode = http.StatusFound
			resp.Header.Set(mirrorLocation, mirrorPrefix)
		}
		return resp, nil
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	res, _, err := s.DoAsset(req, AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if calls != emptyCount {
		t.Fatal(mirrorLeaked)
	}
	if !errors.Is(s.ProbeRelayDraft(t.Context(), c.Endpoint), ErrRelayRange) {
		t.Fatal(mirrorMismatch)
	}
	if err := s.ProbeRelay(t.Context(), c.ID); err == nil {
		t.Fatal(mirrorMismatch)
	}
	if err := s.ProbeRelay(t.Context(), c.ID); err == nil || calls != sampleCount3 || s.hasEnabledRelay() {
		t.Fatal(mirrorLeaked, calls)
	}
}

func TestCustomRelayProbeReportsRateLimit(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	c := customChoice(t, mirrorQuery)
	s.SetRelayChoices(mirrorChoices(c))
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{Request: req, StatusCode: http.StatusTooManyRequests, Header: http.Header{headerRetryAfter: {retrySecondsTest}}, Body: http.NoBody}, nil
	})
	var status *StatusError
	err := s.ProbeRelay(t.Context(), c.ID)
	if !errors.As(err, &status) || status.Status != http.StatusTooManyRequests || status.RetryAfter != retrySecondsTest {
		t.Fatal(mirrorMismatch, err)
	}
}

func TestCustomRelayRevokedWhileQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, calls := relayFixture(t, http.StatusOK, nil)
		c := customChoice(t, mirrorPrefix)
		s.SetRelayChoices(mirrorChoices(c))
		for range cap(s.budget.global) {
			s.budget.global <- struct{}{}
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		done := make(chan error, signalBuffer)
		go func() {
			res, _, err := s.DoAsset(req, AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA})
			if res != nil {
				res.Body.Close()
			}
			done <- err
		}()
		synctest.Wait()
		// Global saturation must not consume a waiting operator slot.
		if len(s.relays[c.ID].slot) != emptyCount {
			t.Fatal(mirrorMismatch)
		}
		s.SetRelayChoices(mirrorChoices(customChoice(t, mirrorPrefix)))
		for range cap(s.budget.global) {
			<-s.budget.global
		}
		if err := <-done; err != nil || *calls != emptyCount {
			t.Fatal(mirrorLeaked, err)
		}
	})
}

func TestCustomRelayOrderCooldownAndRemoval(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	first, second := customChoice(t, mirrorPrefix), customChoice(t, mirrorQuery)
	s.SetRelayChoices(mirrorChoices(first, second))
	order := s.RelayOrder()
	s.SetRelayChoices(mirrorChoices(second, first))
	if slices.Equal(order, s.RelayOrder()) {
		t.Fatal(mirrorMismatch)
	}
	var calls int
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != mirrorPrefix+assetTestURL {
			t.Error(mirrorMismatch)
		}
		return &http.Response{Request: req, StatusCode: http.StatusTooManyRequests, Header: http.Header{headerRetryAfter: {retrySecondsTest}}, Body: http.NoBody}, nil
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	policy := AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, RelayOrder: order, SHA256: testSHA}
	res, _, err := s.DoAsset(req, policy)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	s.SetRelayChoices(mirrorChoices(second.Edit(testAbcdef, second.Endpoint, true)))
	if calls != singleItem || !s.relays[second.ID].cooling.After(time.Now()) {
		t.Fatal(mirrorMismatch)
	}
	policy.AfterBodyFailure = true
	policy.FailedSource = first.ID
	res, id, err := s.DoAsset(req, policy)
	if err != nil || id != sourceOfficial || calls != singleItem {
		t.Fatal(mirrorLeaked, id, err)
	}
	res.Body.Close()
}
