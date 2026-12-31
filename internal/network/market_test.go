package network

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

const (
	marketWebRetrySamples = 3
	marketMissingResponse = "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n"
	marketSlowDial        = 1700 * time.Millisecond
	marketTestCommit      = "0123456789abcdef0123456789abcdef01234567"
	marketTestData        = "verified public marketplace bytes"
	marketWrongData       = "<html>error</html>"
	marketTestPage        = httpsPrefix + githubHost + slash + ProjectCatalog + "/tree/catalog"
)

func marketResponse(req *http.Request, data string) *http.Response {
	res := budgetResponse(req, http.StatusOK)
	res.Body = io.NopCloser(strings.NewReader(data))
	return res
}

func marketDigest() string {
	sum := sha256.Sum256([]byte(marketTestData))
	return hex.EncodeToString(sum[:])
}

func TestMarketServiceUnavailableCooldown(t *testing.T) {
	for _, delay := range []string{emptyString, zeroText, test120} {
		err := &StatusError{Status: http.StatusServiceUnavailable, RetryAfter: delay}
		if MarketFallback(err) != (delay != test120) {
			t.Fatal(delay)
		}
	}
}

func TestMarketRawWithoutRelay(t *testing.T) {
	s := isolatedDNS(t)
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatal(msgUnapprovedFallbackStarted)
		return nil, ErrMarketFile
	})
	var paths []string
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString {
			t.Fatal(r.Header)
		}
		paths = append(paths, r.URL.String())
		return marketResponse(r, marketTestData), nil
	})
	m := s.MarketRoutes()
	if m == nil {
		t.Fatal(marketIndex)
	}
	if _, err := m.CatalogIndex(t.Context(), marketTestCommit); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Index(t.Context(), marketTestCommit); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); err != nil {
		t.Fatal(err)
	}
	base := marketRawBase + marketTestCommit + slash
	if !slices.Equal(paths, []string{base + marketCatalogIndex, base + marketIndex, base + marketCatalog, base + marketPartPrefix + strconv.Itoa(firstIndex) + marketPartSuffix}) {
		t.Fatal(paths)
	}
}

func TestMarketFilesSwitchAndVerify(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		sources := RelaySources()
		var calls []string
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != marketRawBase+marketTestCommit+slash+marketIndex {
				t.Fatal(r.URL)
			}
			return marketResponse(r, marketTestData), nil
		})
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if !strings.HasPrefix(r.URL.String(), httpsPrefix+r.URL.Host+slash+marketRawBase+marketTestCommit+slash) || r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString || r.Header.Get(headerIfRange) != emptyString {
				t.Fatal(r.URL, r.Header)
			}
			calls = append(calls, r.URL.Host)
			switch r.URL.Host {
			case sources[firstIndex].Host:
				<-r.Context().Done()
				return nil, r.Context().Err()
			case sources[secondIndex].Host:
				return marketResponse(r, marketWrongData), nil
			default:
				return marketResponse(r, marketTestData), nil
			}
		})
		m := s.MarketRoutes()
		if _, err := m.Index(t.Context(), marketTestCommit); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Catalog(t.Context(), marketTestCommit, emptyString); !errors.Is(err, ErrMarketFile) {
			t.Fatal(err)
		}
		if _, err := m.Catalog(t.Context(), parentDir, marketDigest()); !errors.Is(err, ErrMarketFile) {
			t.Fatal(err)
		}
		start := time.Now()
		ctx, events := captureRoutes(t, MarketList)
		b, err := m.Catalog(ctx, marketTestCommit, marketDigest())
		if err != nil || string(b) != marketTestData || time.Since(start) != marketAttempt {
			t.Fatal(calls, err, time.Since(start))
		}
		if len(*events) != sampleCount3 || (*events)[firstIndex].Fallback ||
			(*events)[secondIndex].Reason != string(registryTimeout) || (*events)[thirdIndex].Reason != routeDigest ||
			(*events)[thirdIndex].Source != sources[thirdIndex].ID || !(*events)[thirdIndex].Fallback {
			t.Fatal(*events)
		}
		if _, err = m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); err != nil {
			t.Fatal(err)
		}
		// A separate artwork fetch should also skip both unhealthy sites.
		if _, err = s.MarketRoutes().IconPart(t.Context(), marketTestCommit, secondIndex, marketDigest()); err != nil {
			t.Fatal(err)
		}
		want := []string{sources[firstIndex].Host, sources[secondIndex].Host, sources[thirdIndex].Host, sources[thirdIndex].Host, sources[thirdIndex].Host}
		if !slices.Equal(calls, want) || s.RelayOrder()[firstIndex] != RelayID {
			t.Fatal(calls, s.RelayOrder())
		}
	})
}

func TestMarketFallbackAndRevocation(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		var calls []string
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls = append(calls, r.URL.Host)
			return marketResponse(r, marketTestData), nil
		})
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls = append(calls, r.URL.Host)
			if revoke {
				s.SetFallbackEnabled(false)
			}
			res := budgetResponse(r, http.StatusTooManyRequests)
			res.Header.Set(headerRetryAfter, test120)
			return res, nil
		})
		m := s.MarketRoutes()
		b, err := m.Catalog(t.Context(), marketTestCommit, marketDigest())
		want := []string{RelayHost, pathGhproxyNet, iconHost}
		if revoke {
			want = []string{RelayHost, iconHost}
		}
		if err != nil || string(b) != marketTestData || !slices.Equal(calls, want) {
			t.Fatal(calls, err)
		}
	}
}

func TestMarketOfficialOrderAndAccessPolicy(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.SetAssetOrder(officialFirstOrder())
	status := http.StatusForbidden
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if status == noHTTPStatus {
			return nil, TLSTimeout
		}
		return budgetResponse(r, status), nil
	})
	calls := emptyCount
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return marketResponse(r, marketTestData), nil
	})
	m := s.MarketRoutes()
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err == nil || calls != emptyCount {
		t.Fatal(err, calls)
	}
	status = noHTTPStatus
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err != nil || calls != singleItem {
		t.Fatal(err, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Catalog(ctx, marketTestCommit, marketDigest()); !errors.Is(err, context.Canceled) || calls != singleItem {
		t.Fatal(err, calls)
	}
}

// A stalled TLS handshake must not starve the working address or trigger
// a second HTTP request. Exercise both discovery paths with real TLS on pipes.
func TestMarketConnectSharesBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cert, roots := testCertificate(t, githubHost, iconHost)
		for _, host := range []string{githubHost, iconHost} {
			s := isolatedDNS(t)
			s.SystemDNS = false
			s.Hosts = &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{host: {test8888, test8844}}}}
			s.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
			s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr(test8888), netip.MustParseAddr(test9999), netip.MustParseAddr(test1111)}, nil
			}
			var addresses []string
			s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
				addresses = append(addresses, addr)
				client, server := net.Pipe()
				if addr != test1111443 {
					t.Cleanup(func() { server.Close() })
					return client, nil
				}
				go func() {
					defer server.Close()
					conn := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}})
					r, err := http.ReadRequest(bufio.NewReader(conn))
					if err != nil {
						t.Error(err)
						return
					}
					r.Body.Close()
					if r.Host != host || r.Method != http.MethodGet {
						t.Error(r.Host, r.Method)
					}
					if _, err := io.WriteString(conn, proxyAssetHeaders+testAbcdef); err != nil {
						t.Error(err)
					}
				}()
				return client, nil
			}
			s.SetAPILog(func(e RouteEvent) { t.Error(e) })
			start := time.Now()
			limit := marketRawIdleTimeout
			var data []byte
			var err error
			if host == iconHost {
				data, err = s.MarketRoutes().Head(t.Context(), func([]byte) error { return nil })
			} else {
				limit = marketWebConnectTimeout
				req, e := http.NewRequestWithContext(MarketRequest(t.Context()), http.MethodGet, marketTestPage, nil)
				if e != nil {
					t.Fatal(e)
				}
				res, e := s.Do(req)
				if e != nil {
					t.Fatal(host, e, time.Since(start))
				}
				data, err = io.ReadAll(res.Body)
				res.Body.Close()
			}
			if err != nil || string(data) != testAbcdef || time.Since(start) >= limit {
				t.Fatal(host, err, time.Since(start))
			}
			want := []string{test8888443, test8844443, net.JoinHostPort(test9999, httpsPort), test1111443}
			if !slices.Equal(addresses, want) {
				t.Fatal(addresses)
			}
		}
	})
}

func TestMarketRemainingConnectTime(t *testing.T) {
	for _, queued := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			s := isolatedDNS(t)
			s.SystemDNS = false
			s.Hosts = &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{iconHost: {test8888, test8844}}}}
			s.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return nil, errors.New(testOffline) }
			ctx := t.Context()
			if queued {
				s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
					time.Sleep(marketPreferredTimeout)
					return s.transport.RoundTrip(r)
				})
			} else {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, marketRawIdleTimeout-marketPreferredTimeout)
				defer cancel()
			}
			var attempts []string
			s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
				attempts = append(attempts, addr)
				if addr == test8888443 {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return nil, errors.New(testOffline)
			}
			_, err := s.MarketRoutes().Head(ctx, func([]byte) error { return nil })
			synctest.Wait()
			if err == nil || !slices.Equal(attempts, []string{test8888443, test8844443}) || s.marketCooling(iconHost, test8888) {
				t.Fatal(queued, attempts, err)
			}
		})
	}
}

func TestMarketOneAddressAcrossRoutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cert, roots := testCertificate(t, iconHost)
		for _, order := range []AssetOrder{officialFirstOrder(), {SystemDNS, PreferredIP, ThirdParty}} {
			s := isolatedDNS(t)
			s.SystemDNS = false
			s.SetAssetOrder(order)
			s.Hosts = &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{iconHost: {test8888}}}}
			s.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
			s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr(test8888)}, nil
			}
			s.SetAPILog(func(e RouteEvent) { t.Error(e) })
			var calls int
			s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
				select {
				case <-time.After(marketSlowDial):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				client, server := net.Pipe()
				go func() {
					defer server.Close()
					conn := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}})
					req, err := http.ReadRequest(bufio.NewReader(conn))
					if err != nil {
						t.Error(err)
						return
					}
					req.Body.Close()
					calls++
					_, err = io.WriteString(conn, marketMissingResponse)
					if err != nil {
						t.Error(err)
					}
				}()
				return client, nil
			}
			_, err := s.MarketRoutes().Head(t.Context(), func([]byte) error { return nil })
			synctest.Wait()
			var status *StatusError
			if !errors.As(err, &status) || status.Status != http.StatusNotFound || calls != singleItem || s.marketCooling(iconHost, test8888) {
				t.Error(order, calls, err)
			}
			calls = emptyCount
			_, err = s.MarketRoutes().Metadata(t.Context(), marketTestCommit, CatalogRootIndex, marketDigest())
			synctest.Wait()
			if !errors.As(err, &status) || status.Status != http.StatusNotFound || calls != singleItem {
				t.Error(order, calls, err)
			}
		}
	})
}

func TestMarketPreferredTLSBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.SystemDNS = false
		s.Hosts = &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test1111)}, nil
		}
		var mapped int
		s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != net.JoinHostPort(test8888, httpsPort) {
				return nil, errors.New(testOffline)
			}
			mapped++
			client, server := net.Pipe()
			t.Cleanup(func() { server.Close() })
			return client, nil
		}
		ctx, events := captureRoutes(t, MarketWeb)
		ctx = MarketRequest(ctx)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		dial, hop := beginHop(ctx, req, nil, false)
		start := time.Now()
		_, err = s.dialTLS(dial, transportTCP, net.JoinHostPort(githubHost, httpsPort))
		hop.finish(ctx, nil, err)
		if err == nil || time.Since(start) != marketPreferredTimeout || !s.marketCooling(githubHost, test8888) ||
			len(*events) < sampleCount2 || (*events)[firstIndex].TLSMS != milliseconds(marketPreferredTimeout) ||
			(*events)[firstIndex].Failure != string(TLSTimeout) {
			t.Fatal(err, time.Since(start), *events)
		}
		_, _ = s.dialTLS(ctx, transportTCP, net.JoinHostPort(githubHost, httpsPort))
		if mapped != singleItem || !slices.Contains(s.candidates(githubHost), test8888) {
			t.Fatal(mapped)
		}
		time.Sleep(marketPreferredCooldown)
		if s.marketCooling(githubHost, test8888) {
			t.Fatal(test8888)
		}
	})
}

func TestMarketConcurrentPartRoutes(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return marketResponse(r, marketTestData), nil })
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return marketResponse(r, marketTestData), nil })
	m := s.MarketRoutes()
	var wg sync.WaitGroup
	for n := range maxHostRequests {
		wg.Go(func() {
			b, err := m.IconPart(t.Context(), marketTestCommit, n, marketDigest())
			if err != nil || string(b) != marketTestData {
				t.Error(n, err)
			}
		})
	}
	wg.Wait()
}

func TestMarketWebInterruptedBodyStillRetriesPage(t *testing.T) {
	s := isolatedDNS(t)
	req, err := http.NewRequestWithContext(MarketRequest(t.Context()), http.MethodGet, marketTestPage, nil)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		res := budgetResponse(r, http.StatusOK)
		res.Body = io.NopCloser(io.MultiReader(strings.NewReader(marketTestData), iotest.ErrReader(io.ErrUnexpectedEOF)))
		return res, nil
	})
	for range marketWebRetrySamples {
		res, err := s.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if !errors.Is(err, io.ErrUnexpectedEOF) || string(data) != marketTestData {
			t.Fatal(err, string(data))
		}
	}
	if calls != marketWebRetrySamples {
		t.Fatal(calls)
	}
}

func TestMarketForegroundWebDuringAPICooldown(t *testing.T) {
	s := isolatedDNS(t)
	now := time.Now()
	s.budget.observe(apiHost, budgetResponse(nil, http.StatusTooManyRequests), now)
	calls := emptyCount
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return marketResponse(r, marketTestData), nil
	})
	ctx := MarketRequest(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, marketTestPage, nil)
	if err != nil {
		t.Fatal(err)
	}
	bg, err := s.Do(req.WithContext(Background(ctx)))
	if err != nil {
		t.Fatal(err)
	}
	bg.Body.Close()
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil || calls != wantCount1+wantCount1 {
		t.Fatal(err, calls)
	}
	api, err := http.NewRequestWithContext(ctx, http.MethodGet, urlApiGithubComReposAB, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Do(api); !errors.Is(err, ErrMarketAPI) || calls != wantCount1+wantCount1 {
		t.Fatal(err, calls)
	}
	s.budget.observe(githubHost, budgetResponse(nil, http.StatusTooManyRequests), now)
	if _, err = s.Do(req); !errors.Is(err, ErrBudget) || calls != wantCount1+wantCount1 {
		t.Fatal(err, calls)
	}
}

func TestMarketWebDeadlineAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		ctx, _ := captureRoutes(t, MarketWeb)
		req, err := http.NewRequestWithContext(MarketRequest(ctx), http.MethodGet, marketTestPage, nil)
		if err != nil {
			t.Fatal(err)
		}
		var calls int
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		for range marketWebRetrySamples {
			start := time.Now()
			if _, err = s.Do(req); !errors.Is(err, context.DeadlineExceeded) || !MarketFallback(err) || time.Since(start) != marketWebConnectTimeout {
				t.Fatal(err, time.Since(start))
			}
		}
		if calls != marketWebRetrySamples {
			t.Fatal(calls)
		}
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return marketResponse(r, marketTestData), nil
		})
		check := func(r *http.Request) {
			t.Helper()
			res, err := s.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			if err = res.Body.Close(); err != nil {
				t.Fatal(err)
			}
		}
		check(req.WithContext(t.Context()))
		check(req)
	})
}

type stalledMarketBody struct{ contextBody }

func (b *stalledMarketBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return emptyCount, b.ctx.Err()
}

func TestMarketRawIdleDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		ctx, events := captureRoutes(t, MarketIndex)
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		check := func() {
			t.Helper()
			start := time.Now()
			_, err := s.MarketRoutes().Index(ctx, marketTestCommit)
			last := (*events)[len(*events)-lastIndexOffset]
			if !errors.Is(err, context.DeadlineExceeded) || !RawFallback(ctx, err) || time.Since(start) != marketRawIdleTimeout ||
				last.Stage != MarketRawDone || last.Failure != string(registryTimeout) {
				t.Fatal(err, time.Since(start), *events)
			}
		}
		check()
		if (*events)[firstIndex].Failure != string(registryTimeout) {
			t.Fatal(*events)
		}
		checkListings := func() {
			t.Helper()
			start := time.Now()
			res, err := s.RawCatalog(MarketRequest(ctx), ProjectCatalog, marketTestCommit, CatalogListings)
			if err == nil {
				_, err = ReadRawResponse(res, CatalogMetadataLimit)
			}
			if !errors.Is(err, context.DeadlineExceeded) || !RawFallback(ctx, err) || time.Since(start) != marketRawIdleTimeout {
				t.Fatal(err, time.Since(start))
			}
		}
		checkListings()
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			res := budgetResponse(r, http.StatusOK)
			res.Body = &stalledMarketBody{contextBody{r.Context()}}
			return res, nil
		})
		check()
		checkListings()
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return marketResponse(r, marketTestData), nil
		})
		res, err := s.RawCatalog(MarketRequest(ctx), ProjectCatalog, marketTestCommit, CatalogList)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(marketRawIdleTimeout + time.Second)
		if err = res.Request.Context().Err(); err != nil {
			t.Fatal(err)
		}
		if err = res.Body.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestMarketWaitsOnlyForBusyRelays(t *testing.T) {
	for _, free := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			s := isolatedDNS(t)
			s.SetRelayChoices(DefaultRelays()[:singleItem])
			s.SetFallbackEnabled(true)
			slot := s.relays[RelayID].slot
			slot <- struct{}{}
			if free {
				go func() {
					time.Sleep(time.Second)
					<-slot
					s.mu.Lock()
					s.wakeRelaysLocked()
					s.mu.Unlock()
				}()
			} else {
				defer func() { <-slot }()
			}
			var hosts []string
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hosts = append(hosts, r.URL.Host)
				return marketResponse(r, marketTestData), nil
			})
			s.client.Transport, s.relayClient.Transport = transport, transport
			ctx, events := captureRoutes(t, MarketIcons)
			start := time.Now()
			_, err := s.MarketRoutes().IconPart(ctx, marketTestCommit, firstIndex, marketDigest())
			want, delay, count := iconHost, marketRelayWait, sampleCount3
			if free {
				want, delay, count = RelayHost, time.Second, sampleCount2
			}
			if err != nil || !slices.Equal(hosts, []string{want}) || time.Since(start) != delay ||
				len(*events) != count || (*events)[firstIndex].Stage != MarketRelayWait || (*events)[firstIndex].DurationMS != milliseconds(delay) ||
				(*events)[secondIndex].Host != want || !free && (*events)[thirdIndex].Stage != MarketRawDone {
				t.Fatal(err, hosts, time.Since(start), *events)
			}
		})
	}
}

func TestMarketOfficialArtworkOnly(t *testing.T) {
	s := isolatedDNS(t)
	m := s.MarketRoutes()
	s.SetFallbackEnabled(true)
	var calls []string
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Host)
		if r.URL.Host != iconHost {
			t.Fatal(r.URL)
		}
		if strings.HasSuffix(r.URL.Path, marketIndex) {
			return marketResponse(r, marketTestData), nil
		}
		return marketResponse(r, marketWrongData), nil
	})
	if _, err := m.Index(t.Context(), marketTestCommit); err != nil {
		t.Fatal(err)
	}
	if _, err := m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); !errors.Is(err, ErrMarketFile) || len(calls) != sampleCount2 {
		t.Fatal(err, calls)
	}
}

func TestMarketWebSlowProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		req, err := http.NewRequestWithContext(MarketRequest(t.Context()), http.MethodGet, marketTestPage, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			time.Sleep(marketPreferredTimeout)
			res := marketResponse(r, marketTestData)
			res.Body = &slowMarketPage{ReadCloser: res.Body, ctx: r.Context()}
			return res, nil
		})
		res, err := s.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if b, e := io.ReadAll(res.Body); e != nil || string(b) != marketTestData {
			t.Fatal(e, string(b))
		}
	})
}

type slowMarketPage struct {
	io.ReadCloser
	ctx context.Context
}

func (b *slowMarketPage) Read(p []byte) (int, error) {
	select {
	case <-b.ctx.Done():
		return emptyCount, b.ctx.Err()
	case <-time.After(marketPreferredTimeout):
		return b.ReadCloser.Read(p)
	}
}

func TestMarketNoAPITransport(t *testing.T) {
	s := isolatedDNS(t)
	var calls int
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { calls++; return marketResponse(r, marketTestData), nil })
	req, err := http.NewRequestWithContext(MarketRequest(t.Context()), http.MethodGet, urlApiGithubComReposAB, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := s.Do(req); err == nil || calls != emptyCount {
		if res != nil {
			res.Body.Close()
		}
		t.Error(calls, err)
	}
	res, err := s.Do(req.WithContext(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if calls != singleItem {
		t.Error(calls)
	}
}
func TestMarketNoAPIRelay(t *testing.T) {
	const hostVariant = "API.GitHub.com."
	for _, host := range []string{apiHost, hostVariant} {
		if _, err := ParseRelayEndpoint(httpsPrefix+host, RelayURL); !errors.Is(err, ErrRelayAddress) {
			t.Error(host, err)
		}
	}
	ep := RelayEndpoint{Host: apiHost, Prefix: slash, Format: RelayURL}
	custom := (RelayChoice{}).Edit(marketTestData, ep, true)
	choices := append([]RelayChoice{custom}, DefaultRelays()...)
	if !errors.Is(ValidateRelays(choices), ErrRelayAddress) {
		t.Error(ep)
	}
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.SetRelayChoices(choices)
	var api int
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() == apiHost {
			api++
		}
		return marketResponse(r, marketTestData), nil
	})
	m := s.MarketRoutes()
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); err != nil {
		t.Fatal(err)
	}
	if api != emptyCount {
		t.Fatal(api)
	}
}

func TestMarketRawAndRelayExhaustion(t *testing.T) {
	for _, icon := range []bool{false, true} {
		for _, failed := range []bool{false, true} {
			s := isolatedDNS(t)
			s.SetAssetOrder(officialFirstOrder())
			s.SetFallbackEnabled(true)
			s.SetRelayChoices(DefaultRelays()[:singleItem])
			var calls []string
			transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if !IsMarketRequest(req.Context()) {
					t.Fatal(req.URL.Host)
				}
				calls = append(calls, req.URL.Host)
				if req.URL.Host == iconHost || failed {
					return nil, TLSTimeout
				}
				return marketResponse(req, marketTestData), nil
			})
			s.client.Transport, s.relayClient.Transport = transport, transport
			m := s.MarketRoutes()
			var data []byte
			var err error
			if icon {
				data, err = m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest())
			} else {
				data, err = m.Catalog(t.Context(), marketTestCommit, marketDigest())
			}
			if !slices.Equal(calls, []string{iconHost, RelaySources()[firstIndex].Host}) || failed != (err != nil) || !failed && string(data) != marketTestData {
				t.Fatal(icon, failed, calls, err)
			}
		}
	}
}

func TestMarketRawHandshakeDoesNotConsumeHeaderWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			time.Sleep(marketPreferredTimeout)
			httptrace.ContextClientTrace(r.Context()).GotConn(httptrace.GotConnInfo{Conn: redirectTestConn{peer: &net.TCPAddr{IP: net.ParseIP(test1111)}}})
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-time.After(marketPreferredTimeout):
				return marketResponse(r, marketTestData), nil
			}
		})
		data, err := s.MarketRoutes().CatalogIndex(t.Context(), marketTestCommit)
		if err != nil || string(data) != marketTestData {
			t.Fatal(err)
		}
	})
}

func TestMarketRootDigestSurvivesLaterMiss(t *testing.T) {
	for _, invalid := range []string{marketWrongData, emptyString, strings.Repeat(slash, CatalogMetadataLimit+singleItem)} {
		checkInvalidMarketRoot(t, invalid)
	}
}

func checkInvalidMarketRoot(t *testing.T, invalid string) {
	t.Helper()
	for _, relay := range []bool{false, true} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(relay)
		if relay {
			s.SetRelayChoices(DefaultRelays()[:singleItem])
			s.SetAssetOrder(AssetOrder{ThirdParty, PreferredIP, SystemDNS})
		} else {
			s.SystemDNS = false
			s.Hosts = &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{iconHost: {test8888}}}}
			s.SetAssetOrder(officialFirstOrder())
		}
		for _, recoverable := range []bool{false, true} {
			calls := emptyCount
			send := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == singleItem {
					return marketResponse(r, invalid), nil
				}
				if recoverable {
					return marketResponse(r, marketTestData), nil
				}
				return budgetResponse(r, http.StatusNotFound), nil
			})
			s.client.Transport, s.relayClient.Transport = send, send
			data, err := s.MarketRoutes().Metadata(t.Context(), marketTestCommit, CatalogRootIndex, marketDigest())
			if calls != sampleCount2 {
				t.Fatal(relay, calls, err)
			}
			if recoverable {
				if err != nil || string(data) != marketTestData {
					t.Fatal(relay, err, data)
				}
			} else if !errors.Is(err, ErrMarketFile) || invalid == marketWrongData && !errors.Is(err, errMarketDigest) {
				t.Error(relay, len(invalid), err)
			}
		}
	}
}

func TestMarketMetadataStopsAtRelayLimit(t *testing.T) {
	for _, code := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusForbidden} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		s.SetRelayChoices(DefaultRelays()[:sampleCount2])
		s.SetAssetOrder(AssetOrder{ThirdParty, PreferredIP, SystemDNS})
		var hosts []string
		send := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			hosts = append(hosts, req.URL.Host)
			if req.URL.Host != RelayHost {
				return marketResponse(req, marketTestData), nil
			}
			res := budgetResponse(req, code)
			if code != http.StatusForbidden {
				res.Header.Set(headerRetryAfter, test120)
			}
			return res, nil
		})
		s.client.Transport, s.relayClient.Transport = send, send
		_, err := s.MarketRoutes().Metadata(t.Context(), marketTestCommit, CatalogRootIndex, marketDigest())
		var status *StatusError
		if !errors.As(err, &status) || status.Status != code || status.RelayID != RelayID || !slices.Equal(hosts, []string{RelayHost}) ||
			code != http.StatusForbidden && status.RetryAfter != test120 {
			t.Error(code, hosts, err)
		}
	}
}

func TestMarketRootDigestSurvivesRelayDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, cancelRequest := range []bool{false, true} {
			s := isolatedDNS(t)
			s.SetFallbackEnabled(true)
			s.SetRelayChoices(DefaultRelays()[:sampleCount2])
			s.SetAssetOrder(AssetOrder{ThirdParty, PreferredIP, SystemDNS})
			ctx, cancel := context.WithTimeout(t.Context(), marketAttempt)
			var hosts []string
			send := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hosts = append(hosts, r.URL.Host)
				switch r.URL.Host {
				case iconHost:
					return budgetResponse(r, http.StatusNotFound), nil
				case RelayHost:
					return marketResponse(r, marketWrongData), nil
				default:
					if cancelRequest {
						cancel()
					}
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
			})
			s.client.Transport, s.relayClient.Transport = send, send
			_, err := s.MarketRoutes().Metadata(ctx, marketTestCommit, CatalogRootIndex, marketDigest())
			parentErr := ctx.Err()
			cancel()
			want := []string{RelayHost, RelaySources()[secondIndex].Host}
			if cancelRequest {
				if !errors.Is(err, context.Canceled) || !slices.Equal(hosts, want) {
					t.Fatal(hosts, err)
				}
			} else if parentErr != nil || !slices.Equal(hosts, append(want, iconHost)) ||
				!errors.Is(err, ErrMarketFile) || !errors.Is(err, errMarketDigest) {
				t.Error(hosts, parentErr, err)
			}
		}
	})
}

func TestMarketRootDigestSurvivesMetadataDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, invalid := range []string{marketWrongData, emptyString} {
			for _, order := range []AssetOrder{officialFirstOrder(), DefaultAssetOrder()} {
				s := isolatedDNS(t)
				s.SetFallbackEnabled(true)
				s.SetRelayChoices(DefaultRelays()[:sampleCount2])
				s.SetAssetOrder(order)
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				calls := emptyCount
				send := roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					if calls == singleItem {
						return marketResponse(r, invalid), nil
					}
					<-r.Context().Done()
					return nil, r.Context().Err()
				})
				s.client.Transport, s.relayClient.Transport = send, send
				_, err := s.MarketRoutes().Metadata(ctx, marketTestCommit, CatalogRootIndex, marketDigest())
				cancel()
				if !errors.Is(err, ErrMarketFile) || !errors.Is(err, context.DeadlineExceeded) {
					t.Error(order, calls, len(invalid), err)
				}
			}
		}
	})
}

func TestMarketVerifiedMetadataAndRawMiss(t *testing.T) {
	for _, kind := range []CatalogResource{CatalogRootIndex, CatalogIconIndex, CatalogStats, CatalogListings, CatalogLegacyIcons} {
		t.Run(string(kind), func(t *testing.T) {
			s := isolatedDNS(t)
			s.SetRelayChoices(DefaultRelays()[:sampleCount2])
			s.SetFallbackEnabled(true)
			s.SetAssetOrder(officialFirstOrder())
			var hosts []string
			raw := marketRawBase + marketTestCommit + slash + string(kind)
			send := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if !IsMarketRequest(r.Context()) || r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString || !strings.HasSuffix(r.URL.String(), raw) {
					t.Fatal(r.URL)
				}
				hosts = append(hosts, r.URL.Host)
				switch r.URL.Host {
				case iconHost:
					return budgetResponse(r, http.StatusNotFound), nil
				case RelayHost:
					return marketResponse(r, marketWrongData), nil
				case RelaySources()[secondIndex].Host:
					return marketResponse(r, marketTestData), nil
				default:
					t.Fatal(r.URL)
					return nil, ErrMarketAPI
				}
			})
			s.client.Transport, s.relayClient.Transport = send, send
			m := s.MarketRoutes()
			for _, bad := range []CatalogResource{kind, CatalogResource(parentDir)} {
				digest := emptyString
				if bad != kind {
					digest = marketDigest()
				}
				if _, err := m.Metadata(t.Context(), marketTestCommit, bad, digest); !errors.Is(err, ErrMarketFile) || len(hosts) != emptyCount {
					t.Fatal(err, hosts)
				}
			}
			data, err := m.Metadata(t.Context(), marketTestCommit, kind, marketDigest())
			if err != nil || string(data) != marketTestData || !slices.Equal(hosts, []string{iconHost, RelayHost, RelaySources()[secondIndex].Host}) {
				t.Fatal(err, hosts)
			}
		})
	}
}

func TestMarketMetadataFailureLeavesOtherRoutesAvailable(t *testing.T) {
	s := isolatedDNS(t)
	s.SetRelayChoices(DefaultRelays()[:singleItem])
	s.SetFallbackEnabled(true)
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, TLSTimeout
	})
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, string(CatalogStats)) {
			return budgetResponse(r, http.StatusNotFound), nil
		}
		return marketResponse(r, marketTestData), nil
	})
	m := s.MarketRoutes()
	if _, err := m.Metadata(t.Context(), marketTestCommit, CatalogStats, marketDigest()); err == nil {
		t.Fatal(CatalogStats)
	}
	if _, err := m.Metadata(t.Context(), marketTestCommit, CatalogListings, marketDigest()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarketRoutes().IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); err != nil {
		t.Fatal(err)
	}
}

func TestMarketOfficialWaitSurvivesIdleDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, delay := range []string{test120, time.Now().Add(testSeconds120 * time.Second).UTC().Format(http.TimeFormat)} {
			s := isolatedDNS(t)
			s.SetFallbackEnabled(true)
			s.SetAssetOrder(officialFirstOrder())
			var hosts []string
			send := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				hosts = append(hosts, req.URL.Host)
				if len(hosts) > singleItem {
					return marketResponse(req, marketTestData), nil
				}
				res := budgetResponse(req, http.StatusBadGateway)
				res.Header.Set(headerRetryAfter, delay)
				return res, nil
			})
			s.client.Transport, s.relayClient.Transport = send, send
			started := time.Now()
			_, err := s.MarketRoutes().Metadata(t.Context(), marketTestCommit, CatalogRootIndex, marketDigest())
			var status *StatusError
			if !errors.As(err, &status) || status.Status != http.StatusBadGateway || status.RetryAfter != delay ||
				!slices.Equal(hosts, []string{iconHost}) || time.Since(started) >= marketRawIdleTimeout {
				t.Error(delay, hosts, err, time.Since(started))
			}
		}
	})
}

func TestMarketWaitWithExhaustedHeader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, code := range []int{http.StatusBadGateway, http.StatusNotFound} {
			s := isolatedDNS(t)
			s.SetAssetOrder(officialFirstOrder())
			calls := emptyCount
			s.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				res := budgetResponse(req, code)
				res.Header.Set(headerRetryAfter, test120)
				res.Header.Set(headerXRateLimitRemaining, zeroText)
				return res, nil
			})
			until := time.Now().Add(testSeconds120 * time.Second)
			for _, file := range []CatalogResource{CatalogRootIndex, CatalogStats} {
				_, err := s.MarketRoutes().Metadata(t.Context(), marketTestCommit, file, marketDigest())
				if !RetryAt(err).Equal(until) || calls != singleItem {
					t.Error(code, file, calls, err, RetryAt(err))
				}
			}
		}
	})
}

func TestMarketBulkZeroRetryAfter(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.SetRelayChoices(DefaultRelays()[:singleItem])
	s.SetAssetOrder(DefaultAssetOrder())
	var hosts []string
	send := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		if len(hosts) == singleItem {
			res := budgetResponse(req, http.StatusServiceUnavailable)
			res.Header.Set(headerRetryAfter, zeroText)
			return res, nil
		}
		return marketResponse(req, marketTestData), nil
	})
	s.client.Transport, s.relayClient.Transport = send, send
	if _, err := s.MarketRoutes().Catalog(t.Context(), marketTestCommit, marketDigest()); err != nil {
		t.Fatal(err)
	}
	_, err := s.MarketRoutes().IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest())
	if err != nil || !slices.Equal(hosts, []string{RelayHost, iconHost, RelayHost}) {
		t.Fatal(hosts, err)
	}
}

func TestMarketRelayWaitAcrossFiles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, code := range []int{http.StatusBadGateway, http.StatusNotFound, http.StatusServiceUnavailable} {
			s := isolatedDNS(t)
			s.SetFallbackEnabled(true)
			s.SetRelayChoices(DefaultRelays()[:singleItem])
			s.SetAssetOrder(DefaultAssetOrder())
			var hosts []string
			send := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				hosts = append(hosts, req.URL.Host)
				if len(hosts) > singleItem {
					return marketResponse(req, marketTestData), nil
				}
				res := budgetResponse(req, code)
				delay := test120
				if code == http.StatusServiceUnavailable {
					delay = zeroText
				}
				res.Header.Set(headerRetryAfter, delay)
				return res, nil
			})
			s.client.Transport, s.relayClient.Transport = send, send
			read := func(kind CatalogResource) error {
				_, err := s.MarketRoutes().Metadata(t.Context(), marketTestCommit, kind, marketDigest())
				return err
			}
			err := read(CatalogRootIndex)
			if (err == nil) != (code == http.StatusServiceUnavailable) {
				t.Fatal(code, hosts, err)
			}
			if err := read(CatalogStats); err != nil {
				t.Fatal(code, err)
			}
			if code != http.StatusServiceUnavailable {
				time.Sleep(testSeconds120 * time.Second)
				if err := read(CatalogListings); err != nil {
					t.Fatal(code, err)
				}
			}
			if !slices.Equal(hosts, []string{RelayHost, iconHost, RelayHost}) {
				t.Error(code, hosts)
			}
		}
	})
}

func TestMarketInvalidOfficialHeadAndRelayLimit(t *testing.T) {
	for _, invalid := range []string{emptyString, strings.Repeat(zeroText, marketHeadLimit+singleItem)} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		s.SetRelayChoices(DefaultRelays()[:singleItem])
		s.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return marketResponse(req, invalid), nil
		})
		s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
			res := budgetResponse(req, http.StatusTooManyRequests)
			res.Header.Set(headerRetryAfter, test120)
			return res, nil
		})
		_, err := s.MarketRoutes().Head(t.Context(), func([]byte) error {
			t.Fatal(len(invalid))
			return ErrMarketFile
		})
		var status *StatusError
		if !errors.Is(err, ErrMarketFile) || !errors.As(err, &status) || status.Status != http.StatusTooManyRequests ||
			status.RelayID != RelayID || status.RetryAfter != test120 || RetryAt(err).IsZero() {
			t.Error(len(invalid), err)
		}
	}
}

func TestMarketHeadPreservesRelayFailure(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s := isolatedDNS(t)
			s.SetFallbackEnabled(true)
			s.SetRelayChoices(DefaultRelays()[:sampleCount2])
			s.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return budgetResponse(req, http.StatusNotFound), nil
			})
			calls := emptyCount
			s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls > singleItem {
					return budgetResponse(req, http.StatusNotFound), nil
				}
				if status == http.StatusOK {
					return marketResponse(req, strings.Repeat(zeroText, marketHeadLimit+singleItem)), nil
				}
				res := budgetResponse(req, status)
				res.Header.Set(headerRetryAfter, test120)
				return res, nil
			})
			_, err := s.MarketRoutes().Head(t.Context(), func([]byte) error {
				t.Fatal(status)
				return ErrMarketFile
			})
			if status == http.StatusOK {
				if !errors.Is(err, ErrMarketFile) || calls != sampleCount2 {
					t.Fatal(err, calls)
				}
				return
			}
			var limit *StatusError
			if !errors.As(err, &limit) || limit.Status != status || limit.RetryAfter != test120 || calls != singleItem || RawFallback(t.Context(), err) {
				t.Fatal(err, calls)
			}
			if limit.RelayID != DefaultRelays()[firstIndex].ID || RetryAt(err).IsZero() {
				t.Fatal(limit.RelayID, RetryAt(err))
			}
		})
	}
}

func TestMarketHeadUsesOnlyAuthorizedRoutes(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.SetRelayChoices(DefaultRelays()[:sampleCount2])
	raw, relays := emptyCount, emptyCount
	var denied bool
	s.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		raw++
		if req.URL.String() != marketRawBase+marketHeadRef+slash+marketHeadName || !IsMarketRequest(req.Context()) {
			t.Fatal(req.URL)
		}
		if denied {
			return budgetResponse(req, http.StatusForbidden), nil
		}
		return nil, io.ErrUnexpectedEOF
	})
	s.relayClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		relays++
		if req.URL.String() != httpsPrefix+req.URL.Host+slash+marketRawBase+marketHeadRef+slash+marketHeadName ||
			req.Header.Get(headerAuthorization) != emptyString || req.Header.Get(headerCookie) != emptyString || !IsMarketRequest(req.Context()) {
			t.Fatal(req.URL)
		}
		if relays == singleItem {
			return marketResponse(req, marketWrongData), nil
		}
		return marketResponse(req, marketTestData), nil
	})
	check := func(data []byte) error {
		if string(data) != marketTestData {
			return ErrMarketFile
		}
		return nil
	}
	data, err := s.MarketRoutes().Head(t.Context(), check)
	if err != nil || string(data) != marketTestData || raw != singleItem || relays != sampleCount2 {
		t.Fatal(err, raw, relays)
	}
	denied = true
	if _, err = s.MarketRoutes().Head(t.Context(), check); err == nil || relays != sampleCount2 {
		t.Fatal(err, relays)
	}
	denied = false
	s.SetFallbackEnabled(false)
	if _, err = s.MarketRoutes().Head(t.Context(), check); err == nil || relays != sampleCount2 {
		t.Fatal(err, relays)
	}
}

// Slow transfers can still be making continuous progress.
type progressingMarketBody struct {
	ctx  context.Context
	data string
}

func (b *progressingMarketBody) Read(p []byte) (int, error) {
	if len(b.data) == emptyCount {
		return emptyCount, io.EOF
	}
	select {
	case <-b.ctx.Done():
		return emptyCount, b.ctx.Err()
	case <-time.After(time.Second):
		n := copy(p, b.data[:singleItem])
		b.data = b.data[n:]
		return n, nil
	}
}

func TestMarketRawCatalogProgressBeyondMetadataDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(false)
		body := marketTestData[:int(marketRawTimeout/time.Second)+singleItem]
		sum := sha256.Sum256([]byte(body))
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			res := budgetResponse(r, http.StatusOK)
			res.Body = io.NopCloser(&progressingMarketBody{ctx: r.Context(), data: body})
			return res, nil
		})
		m := s.MarketRoutes()
		digest := hex.EncodeToString(sum[:])
		check := func(got []byte, err error) {
			t.Helper()
			if err != nil || string(got) != body {
				t.Fatal(err, string(got))
			}
		}
		check(m.Catalog(t.Context(), marketTestCommit, digest))
		check(m.IconPart(t.Context(), marketTestCommit, firstIndex, digest))
	})
}
