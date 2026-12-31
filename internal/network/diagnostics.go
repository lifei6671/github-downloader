package network

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"
)

// ArchiveHost is available only to an explicit first-hop diagnostic.
const ArchiveHost = "codeload.github.com"

// DiagnosticHosts lists the official endpoints the desktop can check.
func DiagnosticHosts() []string {
	return []string{githubHost, apiHost, releaseAssetsHost, objectsHost}
}

// Check is one HTTPS endpoint observation, not an attachment integrity check.
type Check struct {
	Host                          string
	Status                        int
	Duration                      time.Duration
	At                            time.Time
	Error                         string
	SyntheticDNS                  bool
	Baseline                      *Check
	IP, Route, TLSVersion, Issuer string
	DNS, TCP, TLS, TTFB           time.Duration
	Reused                        bool
}

// Reachable describes only HTTPS connectivity. CDN roots have no document.
func (c Check) Reachable() bool {
	root := c.Host == releaseAssetsHost || c.Host == objectsHost || c.Host == ArchiveHost
	return c.Error == emptyString && (c.Status >= http.StatusOK && c.Status < http.StatusBadRequest || root && c.Status == http.StatusNotFound)
}

// Dial and trace hooks can complete after request cancellation. Publish a
// snapshot under the lock rather than exposing their live state.
type endpointProbe struct {
	pin         string
	direct      bool
	attempted   map[string]bool
	tlsConfig   *tls.Config
	stage       DialStage
	mu          sync.Mutex
	measurement Check
	written     time.Time
}

func (p *endpointProbe) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			p.mu.Lock()
			defer p.mu.Unlock()
			m := &p.measurement
			ip, _, err := net.SplitHostPort(info.Conn.RemoteAddr().String())
			if err != nil {
				m.Error = codeInvalidRemoteAddress
				return
			}
			m.IP = ip
			m.Reused = info.Reused
			if c, ok := info.Conn.(*tls.Conn); ok {
				state := c.ConnectionState()
				m.TLSVersion = tls.VersionName(state.Version)
				if len(state.PeerCertificates) > emptyCount {
					m.Issuer = state.PeerCertificates[firstIndex].Issuer.CommonName
				}
			}
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				p.mu.Lock()
				p.written = time.Now()
				p.mu.Unlock()
			}
		},
		GotFirstResponseByte: func() {
			p.mu.Lock()
			if !p.written.IsZero() {
				p.measurement.TTFB += time.Since(p.written)
			}
			p.mu.Unlock()
		},
	}
}

// CompareEndpoint uses independent connection pools and a single overall
// deadline. Do not double the rate-limit probe or retry a denied request
// through another route.
func (s *Service) CompareEndpoint(ctx context.Context, host string) Check {
	ctx, cancel := context.WithTimeout(ctx, diagnosticSeconds*time.Second)
	defer cancel()
	if host == apiHost && ctx.Err() == nil {
		s.mu.Lock()
		previous := s.recentAPIProbe
		s.mu.Unlock()
		if time.Since(previous.At) < time.Minute {
			return previous
		}
	}
	current := s.checkEndpoint(ctx, host, &endpointProbe{})
	if host == apiHost && ctx.Err() == nil {
		s.mu.Lock()
		s.recentAPIProbe = current
		s.mu.Unlock()
	}
	if ctx.Err() != nil || host == apiHost || !s.MappingEnabled() || (current.Route != sourceOfficialMapping && current.Route != sourceLocalPreference) {
		return current
	}
	switch current.Status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return current
	}
	baseline := s.checkEndpoint(ctx, host, &endpointProbe{direct: true})
	current.Baseline = &baseline
	return current
}

// CheckEndpoint uses the same transport and certificate rules as business traffic.
// The CDN root may return 404: that proves an HTTPS response, not a usable asset.
func (s *Service) CheckEndpoint(ctx context.Context, host string) Check {
	return s.checkEndpoint(ctx, host, nil)
}

func (s *Service) checkEndpoint(ctx context.Context, host string, probe *endpointProbe) Check {
	result := Check{Host: host, At: time.Now()}
	path := slash
	method := http.MethodHead
	switch host {
	case ArchiveHost:
		if probe == nil {
			probe = &endpointProbe{direct: true}
		}
	case githubHost, releaseAssetsHost, objectsHost:
	case apiHost:
		path = rateLimitPath
		// The documented API operation is GET /rate_limit, not HEAD.
		// https://docs.github.com/en/rest/rate-limit/rate-limit
		method = http.MethodGet
	default:
		result.Error = textUnsupportedDiagnosticHost
		return result
	}
	ctx, cancel := context.WithTimeout(ctx, diagnosticSeconds*time.Second)
	defer cancel()
	if probe != nil {
		ctx = httptrace.WithClientTrace(FirstHop(ctx), probe.trace())
	}
	req, err := http.NewRequestWithContext(ctx, method, httpsPrefix+host+path, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	start := time.Now()
	res, err := s.do(req, probe)
	if probe != nil {
		probe.mu.Lock()
		result = probe.measurement
		probe.mu.Unlock()
		result.Host = host
		if p := s.proxyExit(); p != nil {
			result.Route = string(p.endpoint.Scheme)
			result.IP = emptyString
		}
	}
	result.SyntheticDNS = result.SyntheticDNS || errors.Is(err, ErrSyntheticDNS)
	result.Duration = time.Since(start)
	result.At = time.Now()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Status = res.StatusCode
	if err := res.Body.Close(); err != nil {
		result.Error = fmt.Sprintf(diagnosticCloseErrorFormat, err)
	}
	return result
}

// MappingEnabled reports the current application-only routing preference.
func (s *Service) MappingEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.SystemDNS && s.proxy == nil
}

// SetMappingEnabled affects new connections; active downloads keep their connection.
func (s *Service) SetMappingEnabled(enabled bool) {
	s.mu.Lock()
	if s.SystemDNS == !enabled {
		s.mu.Unlock()
		return
	}
	s.SystemDNS = !enabled
	s.mu.Unlock()
	if !enabled {
		s.invalidateLocal()
	}
	s.RefreshRoutes()
}

// RefreshRoutes discards stale idle connections after local policy changes.
func (s *Service) RefreshRoutes() {
	s.mu.Lock()
	s.recentAPIProbe = Check{}
	reads := s.accountReads
	s.accountReads = accountReadPool{}
	pools := s.assetPools
	s.assetPools = nil
	s.mu.Unlock()
	for _, pool := range pools {
		pool.transport.CloseIdleConnections()
	}
	if reads.transport != nil {
		reads.transport.CloseIdleConnections()
	}
	s.transport.CloseIdleConnections()
}

const (
	diagnosticSeconds = 8
)
