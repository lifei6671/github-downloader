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
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const (
	proxyTestHost          = "proxy.example.com"
	proxyTestPort          = "7890"
	proxyLAN               = "192.168.1.2"
	proxyTestIPv6          = "socks5://[::1]:1080"
	proxyTestBadUser       = "http://user@localhost:80"
	proxyTestBadPath       = "http://localhost:80/"
	proxyTestBadQuery      = "http://localhost:80?x"
	proxyTestBadPort       = "http://localhost:65536"
	proxyTestBadScheme     = "file://localhost:80"
	proxyReady             = "HTTP/1.1 200 Connection established\r\n\r\n"
	proxyAssetHeaders      = "HTTP/1.1 200 OK\r\nContent-Length: 6\r\n\r\n"
	proxyAuthChallenge     = "HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\n\r\n"
	proxyInvalidRedirect   = "https://127.0.0.1/"
	msgProxyLeak           = "unexpected direct request or credential disclosure"
	msgProxyRoute          = "unexpected proxy route"
	msgProxyConfig         = "unexpected proxy configuration"
	msgUnexpectedProxyAuth = "unexpected proxy authentication result"
	proxySOCKSVersion      = 5
	proxySOCKSDomain       = 3
	socksGreetingSize      = 3
	socksRequestSize       = 5
	socksTypeIndex         = 3
	socksLengthIndex       = 4
	socksPortSize          = 2
	socksRefused           = 2
)

func TestAssetReservesTimeForLastProxyAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		ep := ProxyEndpoint{ProxyHTTP, proxyTestHost, proxyTestPort}
		s.SetProxy(ep, ProxyLogin{}, false)
		s.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
			if host != ep.Host {
				t.Error(msgProxyLeak)
			}
			return []netip.Addr{
				netip.MustParseAddr(test8888), netip.MustParseAddr(test8844),
				netip.MustParseAddr(test9999), netip.MustParseAddr(test1111),
				netip.MustParseAddr(sample1001), netip.MustParseAddr(proxyLAN),
			}, nil
		}
		s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != net.JoinHostPort(sample1001, ep.Port) {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(dialSeconds * time.Second):
					return nil, context.DeadlineExceeded
				}
			}
			// The trailing private address must not take a share of the last dial.
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Second):
			}
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				req, err := http.ReadRequest(bufio.NewReader(server))
				if err != nil || req.Method != http.MethodConnect {
					t.Error(msgProxyRoute, err)
					return
				}
				req.Body.Close()
				_, _ = io.WriteString(server, proxyAuthChallenge)
			}()
			return client, nil
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, _, err = s.DoAsset(req, AssetPolicy{})
		if !errors.Is(err, ErrProxyAuth) || time.Since(start) >= assetRequestTimeout {
			t.Fatal(msgUnexpectedProxyAuth, time.Since(start), err)
		}
	})
}

func TestProxyChangeWhileQueued(t *testing.T) {
	for _, kind := range []string{sourceOfficial, sourceThirdParty, apiHost} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := isolatedDNS(t)
				s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
				s.SetFallbackEnabled(true)
				for range cap(s.budget.global) {
					s.budget.global <- struct{}{}
				}
				var calls []string
				s.dialSocket = func(_ context.Context, _, addr string) (net.Conn, error) {
					calls = append(calls, addr)
					return nil, errors.New(testOffline)
				}
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan error, signalBuffer)
				go func() {
					if kind == apiHost {
						_, _, err := s.NewAccountTransport().User(t.Context(), testListCredential)
						done <- err
						return
					}
					policy := AssetPolicy{Order: officialFirstOrder(), SHA256: testSHA}
					if kind == sourceThirdParty {
						policy.Order = AssetOrder{ThirdParty, SystemDNS, PreferredIP}
					}
					res, _, err := s.DoAsset(req, policy)
					if res != nil {
						res.Body.Close()
					}
					done <- err
				}()
				synctest.Wait()
				next := ProxyEndpoint{ProxyHTTP, proxyLoopback, httpsPort}
				s.SetProxy(next, ProxyLogin{}, false)
				<-s.budget.global
				err = <-done
				synctest.Wait()
				if err == nil || !slices.Equal(calls, []string{net.JoinHostPort(next.Host, next.Port)}) {
					t.Fatal(msgProxyRoute, calls, err)
				}
			})
		})
	}
}

func TestProxyToggleWhileQueued(t *testing.T) {
	for _, want := range []AssetRoute{SystemDNS, OfficialProxy} {
		t.Run(string(want), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := isolatedDNS(t)
				ep := ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}
				if want == SystemDNS {
					s.SetProxy(ep, ProxyLogin{}, false)
				}
				for range cap(s.budget.global) {
					s.budget.global <- struct{}{}
				}
				var used AssetRoute
				respond := func(route AssetRoute) roundTripFunc {
					return func(r *http.Request) (*http.Response, error) {
						used = route
						return budgetResponse(r, http.StatusOK), nil
					}
				}
				s.client.Transport = respond(SystemDNS)
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
				if err != nil {
					t.Fatal(err)
				}
				var res *http.Response
				go func() {
					res, _, err = s.DoAsset(req, AssetPolicy{Order: AssetOrder{SystemDNS, ThirdParty, PreferredIP}})
				}()
				synctest.Wait()
				if want == OfficialProxy {
					s.SetProxy(ep, ProxyLogin{}, false)
					s.proxyExit().official.RegisterProtocol(httpsScheme, respond(OfficialProxy))
				} else {
					s.SetProxy(ProxyEndpoint{}, ProxyLogin{}, false)
				}
				<-s.budget.global
				synctest.Wait()
				if err != nil || res == nil {
					t.Fatal(msgProxyRoute, err)
				}
				defer res.Body.Close()
				if used != want || AssetResponseRoute(res) != want {
					t.Fatal(msgProxyRoute, want, used, AssetResponseRoute(res))
				}
			})
		})
	}
}

func TestProxyResumeDisabledWhileQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test8888)}, nil
		}
		var calls []string
		s.dialSocket = func(_ context.Context, _, addr string) (net.Conn, error) {
			calls = append(calls, addr)
			return nil, errors.New(testOffline)
		}
		s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
		for range cap(s.budget.global) {
			s.budget.global <- struct{}{}
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(headerRange, testBytes3)
		done := make(chan error, signalBuffer)
		go func() {
			res, _, err := s.DoAsset(req, AssetPolicy{AfterBodyFailure: true, FailedSource: sourceOfficial, FailedRoute: OfficialProxy})
			if res != nil {
				res.Body.Close()
			}
			done <- err
		}()
		synctest.Wait()
		s.SetProxy(ProxyEndpoint{}, ProxyLogin{}, false)
		<-s.budget.global
		err = <-done
		synctest.Wait()
		if err == nil || !slices.Equal(calls, []string{test8888443}) {
			t.Fatal(msgProxyRoute, calls, err)
		}
	})
}

func TestProxyValidation(t *testing.T) {
	for _, raw := range []string{proxyTestBadUser, proxyTestBadPath, proxyTestBadQuery, proxyTestBadPort, proxyTestBadScheme} {
		if _, err := ParseProxy(raw); !errors.Is(err, ErrProxyAddress) {
			t.Fatal(msgProxyConfig)
		}
	}
	ep, err := ParseProxy(proxyTestIPv6)
	login := ProxyLogin{testAbcdef, testDef}
	if err != nil || ep.Scheme != ProxySOCKS5 || ep.Validate(login) != nil {
		t.Fatal(msgProxyConfig)
	}
	ep.Host = proxyLAN
	if ep.Validate(ProxyLogin{}) != nil || !errors.Is(ep.Validate(login), ErrProxyInsecure) {
		t.Fatal(msgUnexpectedProxyAuth)
	}
	ep.Scheme = ProxyHTTPS
	if ep.Validate(login) != nil {
		t.Fatal(msgUnexpectedProxyAuth)
	}
}

func TestProxyCONNECT(t *testing.T) {
	relay := RelaySources()[firstIndex]
	custom := customChoice(t, mirrorQuery)
	cert, roots := testCertificate(t, githubHost, releaseAssetsHost, apiHost, relay.Host, mirrorHost)
	var posts atomic.Int32
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.ServerName != r.Host || r.Header.Get(headerProxyAuthorization) != emptyString || r.Header.Get(headerAuthorization) != emptyString {
			t.Error(msgProxyLeak)
		}
		switch {
		case r.Method == http.MethodPost:
			posts.Add(singleItem)
		case r.Method == http.MethodHead:
		case r.URL.Path == slash:
			http.Redirect(w, r, proxyInvalidRedirect, http.StatusFound)
		case r.Host == githubHost:
			http.Redirect(w, r, httpsPrefix+releaseAssetsHost+testFile, http.StatusFound)
		case r.Header.Get(headerRange) == testBytes3:
			w.Header().Set(headerContentRange, testBytes356)
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, testDef)
		default:
			_, _ = io.WriteString(w, testAbcdef)
		}
	}))
	target.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	target.StartTLS()
	defer target.Close()
	login := ProxyLogin{testAbcdef, testDef}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || !slices.Contains([]string{githubHost + httpsPortSuffix, releaseAssetsHost + httpsPortSuffix, relay.Host + httpsPortSuffix, mirrorHost + httpsPortSuffix}, r.Host) || r.Header.Get(headerProxyAuthorization) == emptyString || r.Header.Get(headerAuthorization) != emptyString {
			t.Error(msgProxyRoute)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		up, err := net.Dial(transportTCP, target.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer up.Close()
		down, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer down.Close()
		if _, err := io.WriteString(down, proxyReady); err != nil {
			t.Error(err)
			return
		}
		go func() { _, _ = io.Copy(up, down); up.Close() }()
		_, _ = io.Copy(down, up)
	})
	plain := httptest.NewServer(handler)
	defer plain.Close()
	secure := httptest.NewTLSServer(handler)
	defer secure.Close()
	s := New(&Hosts{}, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		t.Error(msgProxyLeak)
		return nil, ErrProxyActive
	}
	s.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
	s.relayTransport.TLSClientConfig = s.transport.TLSClientConfig.Clone()
	account := s.NewAccountTransport()
	account.transport.TLSClientConfig.RootCAs = roots
	httpsEP, err := ParseProxy(secure.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.TestProxy(t.Context(), httpsEP, login); !errors.Is(err, ErrProxyConnect) {
		t.Fatal(err)
	}
	roots.AddCert(secure.Certificate())
	for _, raw := range []string{plain.URL, secure.URL} {
		ep, err := ParseProxy(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.TestProxy(t.Context(), ep, login); err != nil || s.ProxyEnabled() {
			t.Fatal(msgProxyConfig, err)
		}
		s.SetProxy(ep, login, false)
		s.MaintainDNS(time.Now())
		if s.MappingEnabled() || !errors.Is(s.Hosts.Refresh(t.Context()), ErrProxyActive) {
			t.Fatal(msgProxyLeak)
		}
		if _, _, err := account.Token(t.Context(), url.Values{}); err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, httpsPrefix+githubHost+slash, nil)
		if res, err := s.Do(req); err == nil {
			res.Body.Close()
			t.Fatal(msgProxyLeak)
		}
		s.SetFallbackEnabled(true)
		order := AssetOrder{ThirdParty, SystemDNS, PreferredIP}
		s.SetAssetOrder(order)
		for _, sample := range []struct{ source, digest, body string }{{sourceOfficial, emptyString, testAbcdef}, {sourceOfficial, emptyString, testDef}, {relay.ID, testSHA, testAbcdef}, {custom.ID, testSHA, testAbcdef}} {
			if sample.source == custom.ID {
				s.SetRelayChoices(mirrorChoices(custom))
			}
			ctx, events := captureRoutes(t, DownloadRequest)
			req, _ = http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
			policy := AssetPolicy{SHA256: sample.digest}
			if sample.body == testDef {
				// Closing the previous body must not tear down its pooled tunnel.
				trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
					if !info.Reused {
						t.Error(msgProxyRoute, ep.Scheme)
					}
				}}
				req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
				req.Header.Set(headerRange, testBytes3)
			}

			res, id, err := s.DoAsset(req, policy)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if len(*events) == emptyCount {
				t.Fatal(msgProxyRoute)
			}
			for _, event := range *events {
				if !event.Proxy || event.ProxyIP != proxyLoopback || event.IP != emptyString || event.Fallback || event.Source != sample.source {
					t.Fatal(event)
				}
			}
			if err != nil || id != sample.source || string(body) != sample.body || sample.source == sourceOfficial && AssetResponseRoute(res) != OfficialProxy {
				t.Fatal(msgProxyRoute, id, err)
			}
		}
		s.SetRelayChoices(DefaultRelays())
		s.SetProxy(ProxyEndpoint{}, ProxyLogin{}, false)
		if !s.MappingEnabled() || s.AssetOrder() != order {
			t.Fatal(msgProxyConfig)
		}
	}
	if posts.Load() != sampleCount2 {
		t.Fatal(msgProxyRoute)
	}
}

// Serve two GETs on a single HTTP/1 tunnel, optionally dropping the second
// before its headers so net/http has to reconnect inside RoundTrip.
func proxyTestTunnel(t *testing.T, cert tls.Certificate, drop bool) net.Conn {
	t.Helper()
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		connect, err := http.ReadRequest(bufio.NewReader(server))
		if err != nil || connect.Method != http.MethodConnect {
			t.Error(msgProxyRoute, err)
			return
		}
		connect.Body.Close()
		if _, err = io.WriteString(server, proxyReady); err != nil {
			t.Error(err)
			return
		}
		target := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}})
		reader := bufio.NewReader(target)
		for i := range sampleCount2 {
			req, err := http.ReadRequest(reader)
			if err != nil {
				t.Error(msgProxyRoute, err)
				return
			}
			req.Body.Close()
			if drop && i == secondIndex {
				return
			}
			if _, err = io.WriteString(target, proxyAssetHeaders); err != nil {
				t.Error(err)
				return
			}
			if _, err = io.WriteString(target, testAbcdef); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	return client
}

func readProxyAsset(t *testing.T, res *http.Response) {
	t.Helper()
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || string(body) != testAbcdef {
		t.Fatal(msgProxyRoute, err)
	}
}

func TestProxySwitchCancelsSurplusDial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		cert, roots := testCertificate(t, githubHost)
		s.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
		s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyTestHost, proxyTestPort}, ProxyLogin{}, false)
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test8888), netip.MustParseAddr(test1111)}, nil
		}
		var attempts atomic.Int32
		started, stopped := make(chan struct{}), make(chan struct{})
		s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
			switch attempts.Add(singleIncrement) {
			case wantCount1:
				return proxyTestTunnel(t, cert, false), nil
			case wantCount2:
				close(started)
				<-ctx.Done()
				close(stopped)
				return nil, ctx.Err()
			default:
				t.Error(msgProxyRoute, addr)
				return nil, errors.New(testOffline)
			}
		}
		open := func() *http.Response {
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
			res, _, err := s.DoAsset(req, AssetPolicy{})
			if err != nil {
				t.Error(err)
			}
			return res
		}
		first := open()
		if first == nil {
			t.Fatal(msgProxyRoute)
		}
		next := make(chan *http.Response, signalBuffer)
		go func() { next <- open() }()
		<-started
		readProxyAsset(t, first)
		second := <-next
		if second == nil {
			t.Fatal(msgProxyRoute)
		}
		// The second request got the first tunnel while its own dial was pending.
		s.SetProxy(ProxyEndpoint{}, ProxyLogin{}, false)
		synctest.Wait()
		select {
		case <-stopped:
		default:
			t.Error(msgProxyRoute, proxyTestHost)
		}
		readProxyAsset(t, second)
	})
}

func TestProxyAuthAfterReusedTunnelRetry(t *testing.T) {
	testProxyFailureAfterReusedTunnelRetry(t, ErrProxyAuth)
}

func TestProxyConnectFailureAfterReusedTunnelRetry(t *testing.T) {
	testProxyFailureAfterReusedTunnelRetry(t, ErrProxyConnect)
}

func testProxyFailureAfterReusedTunnelRetry(t *testing.T, want error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		cert, roots := testCertificate(t, githubHost)
		s.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
		s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
		s.SetFallbackEnabled(true)
		var attempts atomic.Int32
		s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
			if attempts.Add(singleIncrement) == wantCount1 {
				return proxyTestTunnel(t, cert, true), nil
			}
			if want == ErrProxyConnect {
				return nil, errors.New(testOffline)
			}
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				req, err := http.ReadRequest(bufio.NewReader(server))
				if err != nil || req.Method != http.MethodConnect {
					t.Error(msgProxyRoute, err)
					return
				}
				req.Body.Close()
				_, _ = io.WriteString(server, proxyAuthChallenge)
			}()
			return client, nil
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		policy := AssetPolicy{Order: officialFirstOrder(), SHA256: testSHA}
		first, _, err := s.DoAsset(req, policy)
		if err != nil {
			t.Fatal(err)
		}
		readProxyAsset(t, first)
		res, source, err := s.DoAsset(req, policy)
		if res != nil {
			res.Body.Close()
		}
		if !errors.Is(err, want) || source != sourceOfficial || attempts.Load() != wantCount2 {
			t.Fatal(msgProxyRoute, want, err, source, attempts.Load())
		}
	})
}

func TestProxyRejectionStopsFallback(t *testing.T) {
	var calls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(singleItem)
		http.Error(w, testAbcdef, http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	ep, _ := ParseProxy(proxy.URL)
	ep.Host = proxyTestHost
	s := New(nil, false)
	defer s.Close()
	s.lookup = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != proxyTestHost {
			t.Error(msgProxyLeak)
		}
		return []netip.Addr{netip.MustParseAddr(test8888)}, nil
	}
	s.dialSocket = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != net.JoinHostPort(test8888, ep.Port) {
			t.Error(msgProxyLeak)
		}
		return (&net.Dialer{}).DialContext(ctx, network, proxy.Listener.Addr().String())
	}
	s.SetProxy(ep, ProxyLogin{}, false)
	s.MaintainDNS(time.Now())
	s.SetFallbackEnabled(true)
	for _, order := range []AssetOrder{{PreferredIP, SystemDNS, ThirdParty}, {PreferredIP, ThirdParty, SystemDNS}, {SystemDNS, PreferredIP, ThirdParty}, {SystemDNS, ThirdParty, PreferredIP}, {ThirdParty, SystemDNS, PreferredIP}, {ThirdParty, PreferredIP, SystemDNS}} {
		calls.Store(emptyCount)
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		_, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, Order: order})
		if !errors.Is(err, ErrProxyAuth) || strings.Contains(err.Error(), testAbcdef) || calls.Load() != singleItem {
			t.Fatal(msgUnexpectedProxyAuth, err)
		}
	}
	for _, status := range s.RelayStatuses() {
		if !status.CoolingUntil.IsZero() {
			t.Fatal(msgProxyRoute)
		}
	}
}

func TestSOCKSProxySendsDomain(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			hello := make([]byte, socksGreetingSize)
			if _, err := io.ReadFull(server, hello); err != nil || hello[firstIndex] != proxySOCKSVersion {
				t.Error(msgProxyRoute)
				return
			}
			_, _ = server.Write([]byte{proxySOCKSVersion, emptyCount})
			h := make([]byte, socksRequestSize)
			if _, err := io.ReadFull(server, h); err != nil || h[socksTypeIndex] != proxySOCKSDomain {
				t.Error(msgProxyRoute)
				return
			}
			n := int(h[socksLengthIndex])
			dst := make([]byte, n+socksPortSize)
			if _, err := io.ReadFull(server, dst); err != nil || string(dst[:n]) != githubHost {
				t.Error(msgProxyLeak)
				return
			}
			_, _ = server.Write([]byte{proxySOCKSVersion, socksRefused, emptyCount, singleItem})
		}()
		return client, nil
	}
	if err := s.TestProxy(t.Context(), ProxyEndpoint{ProxySOCKS5, proxyLoopback, proxyTestPort}, ProxyLogin{}); !errors.Is(err, ErrProxyTunnel) {
		t.Fatal(err)
	}
}
