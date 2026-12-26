package network

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type relayRetryChange string

const (
	revokeBeforeRetry relayRetryChange = "revoke before retry"
	revokeDuringRetry relayRetryChange = "revoke during retry"
	switchBeforeRetry relayRetryChange = "switch proxy before retry"
	allowRetry        relayRetryChange = "still authorized"
)

func TestRelayAuthorizationOnReusedConnectionRetry(t *testing.T) {
	cert, pool := testCertificate(t, mirrorHost)
	for _, change := range []relayRetryChange{allowRetry, revokeBeforeRetry, revokeDuringRetry, switchBeforeRetry} {
		t.Run(string(change), func(t *testing.T) {
			s := isolatedDNS(t)
			c := customChoice(t, mirrorPrefix)
			s.SetFallbackEnabled(true)
			s.SetRelayChoices(mirrorChoices(c))
			s.relayTransport.TLSClientConfig = &tls.Config{RootCAs: pool}
			s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr(test8888)}, nil
			}
			s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return budgetResponse(r, http.StatusOK), nil
			})
			var requests, dials, proxied atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if requests.Add(singleIncrement) == wantCount2 {
					switch change {
					case revokeBeforeRetry:
						s.SetRelayChoices(mirrorChoices())
					case switchBeforeRetry:
						s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
						s.proxyExit().relay.RegisterProtocol(httpsScheme, roundTripFunc(func(r *http.Request) (*http.Response, error) {
							proxied.Add(singleIncrement)
							return budgetResponse(r, http.StatusOK), nil
						}))
					}
					// Drop the reused HTTP/1 connection before sending any headers.
					panic(http.ErrAbortHandler)
				}
				w.WriteHeader(http.StatusOK)
			}))
			server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
			server.StartTLS()
			defer server.Close()
			s.dialSocket = func(ctx context.Context, n, _ string) (net.Conn, error) {
				if dials.Add(singleIncrement) == wantCount2 && change == revokeDuringRetry {
					s.SetRelayChoices(mirrorChoices())
				}
				return (&net.Dialer{}).DialContext(ctx, n, server.Listener.Addr().String())
			}
			policy := AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA}
			download := func() string {
				t.Helper()
				req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
				res, source, err := s.DoAsset(req, policy)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				if _, err := io.Copy(io.Discard, res.Body); err != nil {
					t.Fatal(err)
				}
				return source
			}
			if download() != c.ID {
				t.Fatal(mirrorMismatch)
			}
			source := download()
			switch change {
			case allowRetry:
				if source != c.ID || requests.Load() != wantCount3 || dials.Load() != wantCount2 {
					t.Fatal(mirrorMismatch, source, requests.Load(), dials.Load())
				}
			case switchBeforeRetry:
				if source != c.ID || requests.Load() != wantCount2 || proxied.Load() != wantCount1 {
					t.Fatal(msgProxyRoute, source, requests.Load(), proxied.Load())
				}
			default:
				if source != sourceOfficial || requests.Load() != wantCount2 {
					t.Fatal(mirrorLeaked, source, requests.Load())
				}
			}
		})
	}
}

func TestRevokeRelayDuringHTTPSProxyHandshake(t *testing.T) {
	testRevokeRelayDuringTLS(t, true)
}

func TestRevokeRelayDuringDirectHandshake(t *testing.T) {
	testRevokeRelayDuringTLS(t, false)
}

func testRevokeRelayDuringTLS(t *testing.T, viaProxy bool) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		cert, roots := testCertificate(t, proxyTestHost, mirrorHost)
		s.relayTransport.TLSClientConfig = &tls.Config{RootCAs: roots}
		s.SetFallbackEnabled(true)
		s.SetRelayChoices(mirrorChoices(customChoice(t, mirrorPrefix)))
		official := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return budgetResponse(r, http.StatusOK), nil
		})
		if viaProxy {
			s.SetProxy(ProxyEndpoint{ProxyHTTPS, proxyTestHost, proxyTestPort}, ProxyLogin{}, false)
			s.proxyExit().official.RegisterProtocol(httpsScheme, official)
		} else {
			s.client.Transport = official
		}
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test8888)}, nil
		}
		client, server := net.Pipe()
		s.dialSocket = func(context.Context, string, string) (net.Conn, error) { return client, nil }
		hello, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			defer server.Close()
			peer := tls.Server(server, &tls.Config{
				Certificates: []tls.Certificate{cert},
				GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
					close(hello)
					<-resume
					return nil, nil
				},
			})
			if err := peer.Handshake(); err != nil {
				return
			}
			t.Error(mirrorLeaked, peer.ConnectionState().ServerName)
			if req, err := http.ReadRequest(bufio.NewReader(peer)); err == nil {
				req.Body.Close()
				t.Error(mirrorLeaked, req.Method)
			}
		}()
		go func() {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
			res, source, err := s.DoAsset(req, AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA})
			if res != nil {
				res.Body.Close()
			}
			if err != nil || source != sourceOfficial {
				t.Error(source, err)
			}
		}()
		<-hello
		s.SetRelayChoices(mirrorChoices())
		synctest.Wait()
		// The peer must see the socket close before it sends its ServerHello.
		if err := server.SetReadDeadline(time.Time{}); !errors.Is(err, io.ErrClosedPipe) {
			t.Error(mirrorLeaked, err)
		}
		close(resume)
		<-done
	})
}

func TestProxySwitchDuringCandidateDial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test8888), netip.MustParseAddr(test1111)}, nil
		}
		release := make(chan struct{})
		var calls []string
		s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
			calls = append(calls, addr)
			if addr == test8888443 {
				<-release
			}
			return nil, errors.New(testOffline)
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		done := make(chan error, signalBuffer)
		go func() {
			res, _, err := s.DoAsset(req, AssetPolicy{})
			if res != nil {
				res.Body.Close()
			}
			done <- err
		}()
		synctest.Wait()
		ep := ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}
		s.SetProxy(ep, ProxyLogin{}, false)
		close(release)
		err := <-done
		synctest.Wait()
		if !errors.Is(err, ErrProxyConnect) || !slices.Equal(calls, []string{test8888443, net.JoinHostPort(ep.Host, ep.Port)}) || s.localCooling(githubHost, test8888) {
			t.Fatal(msgProxyRoute, calls, err)
		}
	})
}

func TestRevokeRelayDuringDNS(t *testing.T) {
	cert, pool := testCertificate(t, mirrorHost)
	var requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(singleIncrement)
		w.WriteHeader(http.StatusOK)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	for _, revoke := range []func(*Service, RelayChoice){
		func(s *Service, c RelayChoice) { s.SetRelayChoices(mirrorChoices()) },
		func(s *Service, c RelayChoice) { c.Enabled = false; s.SetRelayChoices(mirrorChoices(c)) },
		func(s *Service, c RelayChoice) { s.SetFallbackEnabled(false) },
	} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		c := customChoice(t, mirrorPrefix)
		s.SetRelayChoices(mirrorChoices(c))
		s.relayTransport.TLSClientConfig = &tls.Config{RootCAs: pool}
		s.dialSocket = func(ctx context.Context, n, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, server.Listener.Addr().String())
		}
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return budgetResponse(r, http.StatusOK), nil })
		var revoked atomic.Bool
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			revoked.Store(true)
			revoke(s, c)
			return []netip.Addr{netip.MustParseAddr(test8888)}, nil
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		res, source, err := s.DoAsset(req, AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if !revoked.Load() || requests.Load() != emptyCount || source != sourceOfficial {
			t.Fatal(mirrorLeaked, requests.Load(), source)
		}
	}
}

func TestLateDNSWaitAfterRelayRevocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		q := &dnsQuery{done: make(chan struct{})}
		const dnsWait = testMilliseconds500 * time.Millisecond
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			// Keep the detached dial waiting until the official route is in use.
			go q.wait(context.WithoutCancel(r.Context()))
			synctest.Wait()
			time.Sleep(dnsWait)
			s.SetFallbackEnabled(false)
			return nil, r.Context().Err()
		})
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)
			close(q.done)
			synctest.Wait()
			a := r.Context().Value(setupKey{}).(*assetSetup)
			if left := time.Until(a.deadline); left != assetRequestTimeout-time.Second || a.dnsLeft != resolverTimeout-dnsWait {
				t.Fatal(left, a.dnsLeft)
			}
			return budgetResponse(r, http.StatusOK), nil
		})
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		res, source, err := s.DoAsset(req, AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA})
		if err != nil || source != sourceOfficial {
			t.Fatal(source, err)
		}
		res.Body.Close()
	})
}

func TestDirectDialBudgetUsesTaskRelayOrder(t *testing.T) {
	for _, replace := range []bool{false, true} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		c := customChoice(t, mirrorPrefix)
		s.SetRelayChoices(mirrorChoices(c))
		policy := AssetPolicy{Order: officialFirstOrder(), RelayOrder: s.RelayOrder(), SHA256: testSHA}
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test8888)}, nil
		}
		if _, err := s.queryDNS(mirrorHost, nil).wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if replace {
			s.SetRelayChoices(mirrorChoices(c.Edit(testTest, customChoice(t, mirrorQuery).Endpoint, true)))
		}
		var attempts atomic.Int32
		s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
			attempts.Add(singleIncrement)
			_, sliced := ctx.Deadline()
			if addr != test8888443 || sliced == replace {
				t.Error(mirrorMismatch, addr, replace, sliced)
			}
			return nil, errors.New(testOffline)
		}
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return budgetResponse(r, http.StatusOK), nil
		})
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		res, source, err := s.DoAsset(req, policy)
		if res != nil {
			res.Body.Close()
		}
		if attempts.Load() != wantCount1 || replace && (err == nil || source != sourceOfficial) || !replace && (err != nil || source != c.ID) {
			t.Fatal(mirrorMismatch, replace, attempts.Load(), source, err)
		}
	}
}

func TestProxyResumeWithoutAvailableRelay(t *testing.T) {
	for _, replace := range []bool{false, true} {
		s := isolatedDNS(t)
		s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
		s.SetFallbackEnabled(true)
		c := customChoice(t, mirrorPrefix)
		s.SetRelayChoices(mirrorChoices(c))
		policy := AssetPolicy{Order: officialFirstOrder(), RelayOrder: s.RelayOrder(), SHA256: testSHA}
		var official int
		s.proxyExit().official.RegisterProtocol(httpsScheme, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			official++
			if official == wantCount2 && r.Header.Get(headerRange) != testBytes3 {
				t.Error(msgResumeOffsetLost)
			}
			return budgetResponse(r, http.StatusPartialContent), nil
		}))
		s.proxyExit().relay.RegisterProtocol(httpsScheme, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			t.Error(mirrorLeaked)
			return nil, errors.New(testOffline)
		}))
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		res, source, err := s.DoAsset(req, policy)
		if err != nil {
			t.Fatal(err)
		}
		policy.BodyFailed(res, source)
		res.Body.Close()
		if replace {
			s.SetRelayChoices(mirrorChoices(c.Edit(testTest, customChoice(t, mirrorQuery).Endpoint, true)))
		} else {
			s.relays[c.ID].cooling = time.Now().Add(time.Minute)
		}
		req.Header.Set(headerRange, testBytes3)
		res, source, err = s.DoAsset(req, policy)
		if res != nil {
			res.Body.Close()
		}
		if err != nil || official != wantCount2 || source != sourceOfficial {
			t.Error(msgProxyRoute, replace, official, source, err)
		}
	}
}

func TestRelayCompletionAfterExitSwitch(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == RelayHost {
			return budgetResponse(r, http.StatusNotFound), nil
		}
		return budgetResponse(r, http.StatusOK), nil
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	policy := AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA}
	res, source, err := s.DoAsset(req, policy)
	if err != nil || source != relayGhProxyCdn {
		t.Fatal(source, err)
	}
	defer res.Body.Close()
	s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
	before := s.RelayOrder()
	if _, err = io.ReadAll(res.Body); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.RelayOrder(), before) {
		t.Fatal(source, before, s.RelayOrder())
	}
}

func TestRelayCooldownAfterExitSwitch(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	c := customChoice(t, mirrorPrefix)
	s.SetRelayChoices(mirrorChoices(c))
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return nil, errors.New(testOffline) })
	ok := roundTripFunc(func(r *http.Request) (*http.Response, error) { return budgetResponse(r, http.StatusOK), nil })
	s.client.Transport = ok
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	policy := AssetPolicy{Order: AssetOrder{ThirdParty, SystemDNS, PreferredIP}, SHA256: testSHA}
	res, source, err := s.DoAsset(req, policy)
	if err != nil || source != sourceOfficial {
		t.Fatal(source, err)
	}
	res.Body.Close()
	if s.relays[c.ID].available(time.Now()) {
		t.Fatal(mirrorMismatch)
	}
	until := time.Now().Add(time.Hour)
	s.relays[RelayID].cooling = until
	s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
	s.proxyExit().relay.RegisterProtocol(httpsScheme, ok)
	s.proxyExit().official.RegisterProtocol(httpsScheme, ok)
	res, source, err = s.DoAsset(req, policy)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if source != c.ID || !s.relays[RelayID].cooling.Equal(until) {
		t.Fatal(source, s.RelayStatuses())
	}
	// A stream opened through a proxy can fail after direct access resumes.
	policy.BodyFailed(res, source)
	s.SetProxy(ProxyEndpoint{}, ProxyLogin{}, false)
	res, source, err = s.DoAsset(req, policy)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if source != sourceOfficial || !s.relays[c.ID].available(time.Now()) {
		t.Fatal(source, s.RelayStatuses())
	}
}
