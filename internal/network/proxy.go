package network

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type ProxyScheme string

const (
	msgProxyAddress     = "invalid proxy address"
	msgProxyCredentials = "proxy credentials unavailable"
	msgProxyInsecure    = "remote proxy authentication requires HTTPS"
	msgProxyConnect     = "proxy connection failed"
	msgProxyAuth        = "proxy authentication failed"
	msgProxyTunnel      = "proxy tunnel failed"
	msgProxyTargetTLS   = "target TLS handshake failed"
	msgProxyResponse    = "target HTTP request failed"
	msgProxyActive      = "direct lookup paused while using a proxy"
	msgExitChanged      = "network exit changed before connection"

	ProxyHTTP         ProxyScheme = "http"
	ProxyHTTPS        ProxyScheme = httpsScheme
	ProxySOCKS5       ProxyScheme = "socks5"
	ProxyDelimiter                = "://"
	proxyLocalhost                = "localhost"
	proxyLoopback                 = "127.0.0.1"
	domainPatternText             = `(?i)^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`
	proxyPortBits                 = 16
	socksFieldMax                 = 255
	proxyConnectOp                = "proxyconnect"
	socksAuthError                = "authentication"

	proxyRoute = "proxy"
)

var (
	domainPattern       = regexp.MustCompile(domainPatternText)
	ErrProxyAddress     = errors.New(msgProxyAddress)
	ErrProxyCredentials = errors.New(msgProxyCredentials)
	ErrProxyInsecure    = errors.New(msgProxyInsecure)
	ErrProxyConnect     = errors.New(msgProxyConnect)
	ErrProxyAuth        = errors.New(msgProxyAuth)
	ErrProxyTunnel      = errors.New(msgProxyTunnel)
	ErrProxyTargetTLS   = errors.New(msgProxyTargetTLS)
	ErrProxyResponse    = errors.New(msgProxyResponse)
	ErrProxyActive      = errors.New(msgProxyActive)
	errExitChanged      = errors.New(msgExitChanged)
)

type ProxyEndpoint struct {
	Scheme     ProxyScheme
	Host, Port string
}
type ProxyLogin struct{ Username, Password string }

func ParseProxy(raw string) (ProxyEndpoint, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Path != emptyString || u.RawQuery != emptyString || u.ForceQuery || strings.Contains(raw, fragmentMarker) {
		return ProxyEndpoint{}, ErrProxyAddress
	}
	ep := ProxyEndpoint{ProxyScheme(u.Scheme), strings.ToLower(u.Hostname()), u.Port()}
	return ep, ep.Validate(ProxyLogin{})
}

func (e ProxyEndpoint) Validate(login ProxyLogin) error {
	port, err := strconv.ParseUint(e.Port, decimalBase, proxyPortBits)
	if err != nil || port == emptyCount || (e.Scheme != ProxyHTTP && e.Scheme != ProxyHTTPS && e.Scheme != ProxySOCKS5) {
		return ErrProxyAddress
	}
	ip, err := netip.ParseAddr(e.Host)
	if err == nil {
		ip = ip.Unmap()
		if ip.Zone() != emptyString || !ip.IsLoopback() && !ip.IsPrivate() && !publicIP(ip) {
			return ErrProxyAddress
		}
	} else if !domainPattern.MatchString(e.Host) {
		return ErrProxyAddress
	}
	if login == (ProxyLogin{}) {
		return nil
	}
	if e.Scheme != ProxyHTTPS && !ip.IsLoopback() && e.Host != proxyLocalhost {
		return ErrProxyInsecure
	}
	if login.Username == emptyString || login.Password == emptyString || e.Scheme != ProxySOCKS5 && strings.Contains(login.Username, colon) ||
		e.Scheme == ProxySOCKS5 && (len(login.Username) > socksFieldMax || len(login.Password) > socksFieldMax) {
		return ErrProxyCredentials
	}
	return nil
}

// A single immutable exit owns separate official and relay pools. Account
// requests keep their HTTP/1-only, single-use transport policy.
type proxyExit struct {
	endpoint        ProxyEndpoint
	url             *url.URL
	official, relay *proxyTransport
}

func (s *Service) proxyExit() *proxyExit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proxy
}

func (s *Service) ProxyEnabled() bool { return s.proxyExit() != nil }

// ApplyProxyTo recreates the exit on the Android network's own dialer.
// Never share sockets or replace an unavailable authenticated exit with direct access.
func (s *Service) ApplyProxyTo(bound *Service) {
	p := s.proxyExit()
	if p == nil {
		if bound.ProxyEnabled() {
			bound.SetProxy(ProxyEndpoint{}, ProxyLogin{}, false)
		}
		return
	}
	var login ProxyLogin
	if p.url != nil && p.url.User != nil {
		login.Username = p.url.User.Username()
		login.Password, _ = p.url.User.Password()
	}
	bound.SetProxy(p.endpoint, login, p.url == nil)
}

func (p *proxyExit) closeIdle() {
	if p != nil {
		p.official.CloseIdleConnections()
		p.relay.CloseIdleConnections()
	}
}

// A missing login must block networking while leaving local settings usable.
func (s *Service) SetProxy(ep ProxyEndpoint, login ProxyLogin, unavailable bool) {
	var next *proxyExit
	if ep != (ProxyEndpoint{}) || unavailable {
		next = &proxyExit{endpoint: ep}
		if !unavailable && ep.Validate(login) == nil {
			next.url = &url.URL{Scheme: string(ep.Scheme), Host: net.JoinHostPort(ep.Host, ep.Port)}
			if login != (ProxyLogin{}) {
				next.url.User = url.UserPassword(login.Username, login.Password)
			}
		}
		next.official = next.transport(s, s.transport)
		next.relay = next.transport(s, s.relayTransport)
	}
	s.mu.Lock()
	old := s.proxy
	s.proxy = next
	s.exitVersion++
	// Publish the resolver policy before any interrupted request can retry.
	s.dns.mu.Lock()
	s.dns.proxy = next
	s.dns.mu.Unlock()
	s.invalidateLocal()
	for opening := range s.opening {
		if !opening.connected {
			opening.cancel(errExitChanged)
		}
	}
	s.resetRelayHealthLocked()
	s.recentAPIProbe = Check{}
	s.recent = nil
	s.latency = nil
	s.mu.Unlock()
	if s.Hosts != nil {
		s.Hosts.pauseRefresh(next != nil)
	}
	s.RefreshRoutes()
	s.relayTransport.CloseIdleConnections()
	old.closeIdle()
}

type routeContextKey struct{}

// Exit changes stop connection acquisition. A relay withdrawal also stops
// a connected request until its response headers have been accepted.
type routeOpen struct {
	relay     *relayState
	probe     bool
	cancel    context.CancelCauseFunc
	connected bool
}

func (s *Service) openRoute(req *http.Request, relay *relayState, probe bool, send func(*http.Request, *proxyExit, uint64) (*http.Response, error)) (*http.Response, error) {
	for attempt := firstIndex; ; attempt++ {
		s.mu.Lock()
		if relay != nil && !s.relayAllowedLocked(relay, probe) {
			s.mu.Unlock()
			return nil, errNoAvailableRelay
		}
		exit, version := s.proxy, s.exitVersion
		ctx, cancel := context.WithCancelCause(req.Context())
		opening := &routeOpen{relay: relay, probe: probe, cancel: cancel}
		s.opening[opening] = struct{}{}
		dial, hop := beginHop(ctx, req, relay, exit != nil)
		s.mu.Unlock()
		// Abort an implicit replay before net/http can dial or reuse another
		// connection. Re-enter send once so both round and operator debits
		// precede every attempt, even when the first write got no response.
		requested := false
		trace := &httptrace.ClientTrace{
			GetConn: func(string) {
				s.mu.Lock()
				defer s.mu.Unlock()
				switch {
				case relay != nil && !s.relayAllowedLocked(relay, probe):
					cancel(errNoAvailableRelay)
				case version != s.exitVersion:
					cancel(errExitChanged)
				case relay != nil && requested:
					cancel(errRelayReplay)
				default:
					requested = true
					opening.connected = false
				}
			},
			GotConn: func(info httptrace.GotConnInfo) {
				s.mu.Lock()
				opening.connected = true
				if relay != nil && !s.relayAllowedLocked(relay, probe) {
					cancel(errNoAvailableRelay)
				}
				s.mu.Unlock()
				hop.got(info)
				if exit == nil {
					handshakeReady(info.Conn)
				}
			},
		}
		dial = context.WithValue(dial, routeContextKey{}, ctx)
		res, err := send(req.WithContext(httptrace.WithClientTrace(dial, trace)), exit, version)
		// Check and detach under the same lock as revokeRelaysLocked.
		s.mu.Lock()
		if relay != nil && res != nil && !s.relayAllowedLocked(relay, probe) {
			cancel(errNoAvailableRelay)
		}
		delete(s.opening, opening)
		s.mu.Unlock()
		if setup, ok := ctx.Value(setupKey{}).(*assetSetup); ok {
			setup.finishDNS()
		}
		cause := context.Cause(ctx)
		if cause == errExitChanged || cause == errNoAvailableRelay || cause == errRelayReplay {
			hop.finish(ctx, res, cause)
			if res != nil {
				res.Body.Close()
			}
			cancel(nil)
			if (cause == errExitChanged || cause == errRelayReplay) && attempt == firstIndex && req.Context().Err() == nil && (req.Method == http.MethodGet || req.Method == http.MethodHead) {
				RouteFallback(ctx, cause)
				continue
			}
			return nil, cause
		}
		hop.finish(ctx, res, err)
		if err != nil || res.Body == nil {
			cancel(nil)
		} else {
			res.Body = &cancelBody{ReadCloser: res.Body, cancel: func() { cancel(nil) }}
		}
		return res, err
	}
}

type proxyTransport struct {
	*http.Transport
	exit *proxyExit
}

// net/http can cancel a surplus dial after handing a pooled connection
// to the same request. Both transport and route cancellation must work.
func routeDialContext(transport, request context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(transport)
	stop := context.AfterFunc(request, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// The transport may assign a completed dial to another waiter. Keep the
// cancellation hook on the socket until GotConn hands it off.
type handshakeConn struct {
	net.Conn
	ready func()
}

func guardHandshake(request context.Context, conn net.Conn) (net.Conn, error) {
	if err := request.Err(); err != nil {
		conn.Close()
		return nil, err
	}
	stop := context.AfterFunc(request, func() { conn.Close() })
	return &handshakeConn{conn, sync.OnceFunc(func() {
		stop()
		conn.SetDeadline(time.Time{})
	})}, nil
}

func handshakeReady(conn net.Conn) {
	// Target TLS wraps the tunnel, which may itself use TLS.
	for {
		switch c := conn.(type) {
		case *tls.Conn:
			conn = c.NetConn()
		case *handshakeConn:
			c.ready()
			return
		default:
			return
		}
	}
}

func (p *proxyExit) transport(s *Service, base *http.Transport) *proxyTransport {
	t := base.Clone()
	t.DialTLSContext = nil
	t.TLSHandshakeTimeout = handshakeSeconds * time.Second
	t.Proxy = http.ProxyURL(p.url)
	t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, r *http.Response) error {
		switch r.StatusCode {
		case http.StatusOK:
			return nil
		case http.StatusProxyAuthRequired:
			return ErrProxyAuth
		default:
			return ErrProxyTunnel
		}
	}
	t.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		request, ok := ctx.Value(routeContextKey{}).(context.Context)
		if ok {
			if err := request.Err(); err != nil {
				return nil, err
			}
			var finish context.CancelFunc
			ctx, finish = routeDialContext(ctx, request)
			defer finish()
		} else {
			request = ctx
		}
		conn, err := s.dialProxy(ctx, network, p.endpoint)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			conn.Close()
			return nil, err
		}
		// net/http detaches proxy negotiation from request cancellation.
		// Closing the socket interrupts CONNECT, SOCKS and both TLS handshakes.
		conn.SetDeadline(time.Now().Add(requestSeconds * time.Second))
		return guardHandshake(request, conn)
	}
	return &proxyTransport{t, p}
}

func (s *Service) dialProxy(ctx context.Context, network string, ep ProxyEndpoint) (net.Conn, error) {
	if ip, err := netip.ParseAddr(ep.Host); err == nil || ep.Host == proxyLocalhost {
		if ep.Host == proxyLocalhost {
			ip = netip.MustParseAddr(proxyLoopback)
		}
		startDial := time.Now()
		conn, err := s.dialSocket(ctx, network, net.JoinHostPort(ip.String(), ep.Port))
		recordDial(ctx, ip.String(), OfficialProxy, false, err, time.Since(startDial), noDelay)
		return conn, err
	}
	setup, _ := ctx.Value(setupKey{}).(*assetSetup)
	ips := s.dns.cached(ep.Host)
	if len(ips) == emptyCount {
		ips, _ = s.queryDNS(ep.Host, setup).wait(ctx)
	}
	for i, ip := range ips {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !publicIP(ip) {
			continue
		}
		more := setup != nil && slices.ContainsFunc(ips[i+indexStep:], publicIP)
		attempt, finish := setup.dialContext(ctx, more)
		startDial := time.Now()
		conn, err := s.dialSocket(attempt, network, net.JoinHostPort(ip.String(), ep.Port))
		recordDial(ctx, ip.String(), OfficialProxy, false, err, time.Since(startDial), noDelay)
		finish()
		if err == nil {
			return conn, nil
		}
	}
	return nil, ErrProxyConnect
}

// IsProxyFailure identifies failures before the target TLS handshake.
func IsProxyFailure(err error) bool {
	return errors.Is(err, ErrProxyConnect) || errors.Is(err, ErrProxyTunnel) || errors.Is(err, ErrProxyAuth) || errors.Is(err, ErrProxyCredentials)
}

// net/http handles CONNECT, SOCKS domain addressing and both TLS sessions.
// Do not propagate proxy response text, addresses or credentials.
func (t *proxyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.exit.url == nil {
		return nil, ErrProxyCredentials
	}
	var connected, targetTLS, firstTLS atomic.Bool
	trace := &httptrace.ClientTrace{
		// A reused tunnel can fail and trigger a fresh CONNECT in this RoundTrip.
		GetConn: func(string) {
			connected.Store(false)
			targetTLS.Store(false)
			firstTLS.Store(false)
		},
		TLSHandshakeStart: func() {
			if t.exit.endpoint.Scheme != ProxyHTTPS || firstTLS.Swap(true) {
				targetTLS.Store(true)
			}
		},
		GotConn: func(info httptrace.GotConnInfo) {
			handshakeReady(info.Conn)
			connected.Store(true)
		},
	}
	res, err := t.Transport.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err == nil {
		return res, nil
	}
	if req.Context().Err() == context.Canceled {
		return nil, req.Context().Err()
	}
	var op *net.OpError
	switch {
	case connected.Load():
		return nil, ErrProxyResponse
	case targetTLS.Load():
		return nil, fmt.Errorf(wrappedErrorFormat, ErrProxyTargetTLS, handshakeFailure(err))
	case errors.As(err, &op) && op.Op == proxyConnectOp:
		return nil, ErrProxyConnect
	case errors.Is(err, ErrProxyAuth) || t.exit.endpoint.Scheme == ProxySOCKS5 && strings.Contains(err.Error(), socksAuthError):
		return nil, ErrProxyAuth
	default:
		return nil, ErrProxyTunnel
	}
}

type accountReadPool struct {
	owner     *AccountTransport
	id        int64
	exit      *proxyExit
	transport interface {
		http.RoundTripper
		CloseIdleConnections()
	}
}

// Only one verified principal and exit can own the reusable API pool.
// Detach the entire pool so a late response cannot repopulate its successor.
func (p *AccountTransport) readTransport(id int64, exit *proxyExit) http.RoundTripper {
	s := p.service
	s.mu.Lock()
	old := s.accountReads
	if old.owner == p && old.id == id && old.exit == exit {
		s.mu.Unlock()
		return old.transport
	}
	t := p.transport.Clone()
	t.DisableKeepAlives = false
	t.IdleConnTimeout = s.transport.IdleConnTimeout
	t.MaxConnsPerHost = maxHostRequests
	next := accountReadPool{owner: p, id: id, exit: exit, transport: t}
	if exit != nil {
		next.transport = exit.transport(s, t)
	}
	s.accountReads = next
	s.mu.Unlock()
	if old.transport != nil {
		old.transport.CloseIdleConnections()
	}
	return next.transport
}

func (p *AccountTransport) outbound(req *http.Request) (*http.Response, error) {
	return p.service.openRoute(req, nil, false, func(r *http.Request, exit *proxyExit, _ uint64) (*http.Response, error) {
		// Token exchange, refresh and pre-login identity probes stay single-use.
		id := principal(r.Context())
		if !p.registryOnly && id > unsetID && r.URL.Host == apiHost && (r.Method == http.MethodGet || r.Context().Value(graphRequest{}) != nil) {
			return p.readTransport(id, exit).RoundTrip(r)
		}
		if exit != nil {
			return exit.transport(p.service, p.transport).RoundTrip(r)
		}
		return p.transport.RoundTrip(r)
	})
}

// TestProxy uses an isolated resolver and pool. No redirects, credentials
// for GitHub, retries, or changes to the running service.
func (s *Service) TestProxy(ctx context.Context, ep ProxyEndpoint, login ProxyLogin) error {
	if err := ep.Validate(login); err != nil {
		return err
	}
	test := New(nil, true)
	defer test.Close()
	test.lookup = s.lookup
	test.dialSocket = s.dialSocket
	test.transport.TLSClientConfig = s.transport.TLSClientConfig.Clone()
	test.SetProxy(ep, login, false)
	ctx, cancel := context.WithTimeout(ctx, diagnosticSeconds*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, routeContextKey{}, ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, httpsPrefix+githubHost+slash, nil)
	if err != nil {
		return err
	}
	res, err := (budgetTransport{s.budget, test.proxy.official}).RoundTrip(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusBadRequest {
		return ErrProxyResponse
	}
	return nil
}
