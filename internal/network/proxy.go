package network

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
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
	s.relayPreferred = emptyString
	s.recent = nil
	s.latency = nil
	s.mu.Unlock()
	if s.Hosts != nil {
		s.Hosts.pauseRefresh(next != nil)
	}
	s.dns.mu.Lock()
	s.dns.proxy = next
	s.dns.mu.Unlock()
	s.invalidateLocal()
	s.RefreshRoutes()
	s.relayTransport.CloseIdleConnections()
	old.closeIdle()
}

type proxyTransport struct {
	*http.Transport
	exit *proxyExit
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
		conn, err := s.dialProxy(ctx, network, p.endpoint)
		// net/http may detach a pooled dial after cancellation. Bound stalled
		// SOCKS handshakes and CONNECT replies until the target takes over.
		if err == nil {
			conn.SetDeadline(time.Now().Add(requestSeconds * time.Second))
		}
		return conn, err
	}
	return &proxyTransport{t, p}
}

func (s *Service) dialProxy(ctx context.Context, network string, ep ProxyEndpoint) (net.Conn, error) {
	if ip, err := netip.ParseAddr(ep.Host); err == nil || ep.Host == proxyLocalhost {
		if ep.Host == proxyLocalhost {
			ip = netip.MustParseAddr(proxyLoopback)
		}
		return s.dialSocket(ctx, network, net.JoinHostPort(ip.String(), ep.Port))
	}
	ips := s.dns.cached(ep.Host)
	if len(ips) == emptyCount {
		setup, _ := ctx.Value(setupKey{}).(*assetSetup)
		ips, _ = s.queryDNS(ep.Host, setup).wait(ctx)
	}
	for _, ip := range ips {
		if publicIP(ip.Unmap()) {
			if conn, err := s.dialSocket(ctx, network, net.JoinHostPort(ip.String(), ep.Port)); err == nil {
				return conn, nil
			}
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
	var connected, targetTLS atomic.Bool
	var firstTLS atomic.Bool
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() {
			if t.exit.endpoint.Scheme != ProxyHTTPS || firstTLS.Swap(true) {
				targetTLS.Store(true)
			}
		},
		GotConn: func(info httptrace.GotConnInfo) {
			if !info.Reused {
				info.Conn.SetDeadline(time.Time{})
			}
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
		return nil, ErrProxyTargetTLS
	case errors.As(err, &op) && op.Op == proxyConnectOp:
		return nil, ErrProxyConnect
	case errors.Is(err, ErrProxyAuth) || t.exit.endpoint.Scheme == ProxySOCKS5 && strings.Contains(err.Error(), socksAuthError):
		return nil, ErrProxyAuth
	default:
		return nil, ErrProxyTunnel
	}
}

func (p *AccountTransport) outbound(req *http.Request) (*http.Response, error) {
	if exit := p.service.proxyExit(); exit != nil {
		return exit.transport(p.service, p.transport).RoundTrip(req)
	}
	return p.transport.RoundTrip(req)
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
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, httpsPrefix+githubHost+slash, nil)
	if err != nil {
		return err
	}
	res, err := (budgetTransport{&s.budget, test.proxy.official}).RoundTrip(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusBadRequest {
		return ErrProxyResponse
	}
	return nil
}
