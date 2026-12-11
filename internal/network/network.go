// Package network implements application-local GitHub HTTPS transport.
package network

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Observation contains safe diagnostics; signed URLs are never retained.
type Observation struct {
	At       time.Time     `json:"at"`
	Host     string        `json:"host"`
	IP       string        `json:"ip"`
	Route    string        `json:"route"`
	Status   int           `json:"status"`
	Duration time.Duration `json:"duration"`
	Error    string        `json:"error,omitempty"`
}

// Service shares official connections and a short-lived failure cache.
type Service struct {
	Hosts          *Hosts
	SystemDNS      bool
	client         *http.Client
	transport      *http.Transport
	mu             sync.Mutex
	failed         map[string]time.Time
	recent         []Observation
	dialSocket     func(context.Context, string, string) (net.Conn, error)
	lookup         func(context.Context, string, string) ([]netip.Addr, error)
	relayClient    *http.Client
	relayTransport *http.Transport
	relayEnabled   bool
	relays         map[string]*relayState
	relayPreferred string
	relayWake      chan struct{}
}

func New(hosts *Hosts, systemDNS bool) *Service {
	s := &Service{Hosts: hosts, SystemDNS: systemDNS, failed: map[string]time.Time{}}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = s.dial
	t.DialTLSContext = s.dialTLS
	s.dialSocket = (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	s.lookup = net.DefaultResolver.LookupNetIP
	t.DisableCompression = true
	t.ForceAttemptHTTP2 = true
	t.TLSHandshakeTimeout = 5 * time.Second
	t.ResponseHeaderTimeout = 10 * time.Second
	t.MaxConnsPerHost = 3
	t.MaxIdleConns = 8
	t.MaxResponseHeaderBytes = 64 << 10
	s.transport = t
	s.client = &http.Client{Transport: t, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if err := ValidateURL(req.URL); err != nil {
			return err
		}
		s.record(Observation{Host: via[len(via)-1].URL.Hostname(), Route: "official-redirect", Status: req.Response.StatusCode})
		return nil
	}}
	s.initRelay()
	return s
}

// ValidateURL accepts only supported official HTTPS endpoints.
func ValidateURL(u *url.URL) error {
	if u == nil || u.Scheme != "https" || u.User != nil || !officialHosts[strings.ToLower(u.Hostname())] || (u.Port() != "" && u.Port() != "443") {
		return errors.New("unsupported official HTTPS endpoint")
	}
	return nil
}

func (s *Service) Close() {
	s.transport.CloseIdleConnections()
	s.relayTransport.CloseIdleConnections()
}

func (s *Service) Observations() []Observation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Observation(nil), s.recent...)
}

func (s *Service) record(o Observation) {
	o.At = time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recent = append(s.recent, o)
	if len(s.recent) > 100 {
		s.recent = append([]Observation(nil), s.recent[len(s.recent)-100:]...)
	}
}

func (s *Service) candidates(host string) []string {
	s.mu.Lock()
	systemDNS := s.SystemDNS
	s.mu.Unlock()
	if systemDNS || s.Hosts == nil {
		return nil
	}
	candidates := s.Hosts.candidates(host)
	s.mu.Lock()
	defer s.mu.Unlock()
	var ips []string
	for _, ip := range candidates {
		if time.Now().After(s.failed[host+"/"+ip]) {
			ips = append(ips, ip)
		}
	}
	return ips
}

func (s *Service) dial(ctx context.Context, network, address string) (net.Conn, error) {
	return s.connect(ctx, network, address, false)
}
func (s *Service) dialTLS(ctx context.Context, network, address string) (net.Conn, error) {
	return s.connect(ctx, network, address, true)
}
func (s *Service) connect(ctx context.Context, network, address string, secure bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if (!officialHosts[strings.ToLower(host)] && !relayHost(host)) || port != "443" {
		return nil, errors.New("unsupported dial target")
	}
	try := func(ip string) (net.Conn, error) {
		parsed, err := netip.ParseAddr(ip)
		if err != nil || !publicIP(parsed) {
			return nil, errors.New("non-public destination")
		}
		c, err := s.dialSocket(ctx, network, net.JoinHostPort(ip, port))
		if err == nil && secure {
			config := s.transport.TLSClientConfig
			if config == nil {
				config = &tls.Config{MinVersion: tls.VersionTLS12}
			} else {
				config = config.Clone()
			}
			config.ServerName = host
			conn := tls.Client(c, config)
			handshakeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = conn.HandshakeContext(handshakeCtx)
			cancel()
			if err != nil {
				c.Close()
			} else {
				c = conn
			}
		}
		if err != nil {
			s.mu.Lock()
			s.failed[host+"/"+ip] = time.Now().Add(time.Minute)
			s.mu.Unlock()
			s.record(Observation{Host: host, IP: ip, Route: "connection-attempt", Error: "connect_or_tls_failed"})
		}
		return c, err
	}
	for _, ip := range s.candidates(host) {
		if c, err := try(ip); err == nil {
			return c, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	ips, err := s.lookup(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("DNS %s: %w", host, err)
	}
	var last error = errors.New("no public DNS candidates")
	for _, ip := range ips {
		c, err := try(ip.Unmap().String())
		if err == nil {
			return c, nil
		}
		last = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, last
}

type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error { err := b.ReadCloser.Close(); b.cancel(); return err }

// Do limits connection establishment without imposing a total body lifetime.
// The caller owns Body.Close and supplies a context for the complete operation.
func (s *Service) Do(req *http.Request) (*http.Response, error) {
	if err := ValidateURL(req.URL); err != nil {
		return nil, err
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return nil, errors.New("only GET and HEAD are supported")
	}
	ctx, cancel := context.WithCancel(req.Context())
	timer := time.AfterFunc(12*time.Second, cancel)
	defer timer.Stop()
	for attempt := 0; attempt < 2; attempt++ {
		start := time.Now()
		o := Observation{Host: req.URL.Hostname(), Route: "system-dns"}
		var observationMu sync.Mutex
		trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
			observationMu.Lock()
			defer observationMu.Unlock()
			host, _, _ := net.SplitHostPort(info.Conn.RemoteAddr().String())
			o.IP = host
			if conn, ok := info.Conn.(*tls.Conn); ok {
				o.Host = conn.ConnectionState().ServerName
			}
			o.Route = "system-dns"
			for _, ip := range s.candidates(o.Host) {
				if ip == host {
					o.Route = "official-mapping"
				}
			}
		}}
		copy := req.Clone(httptrace.WithClientTrace(ctx, trace))
		copy.Header.Set("User-Agent", "GitHub-Downloader")
		copy.Header.Set("Accept-Encoding", "identity")
		res, err := s.client.Do(copy)
		observationMu.Lock()
		o.Duration = time.Since(start)
		if err != nil {
			cancel()
			o.Error = "request_failed"
			s.record(o)
			observationMu.Unlock()
			return nil, fmt.Errorf("official request %s failed: %w", o.Host, safeError(err))
		}
		o.Status = res.StatusCode
		s.record(o)
		observationMu.Unlock()
		if attempt == 0 && (&StatusError{Status: res.StatusCode}).Retryable() {
			delay := 250 * time.Millisecond
			if value := res.Header.Get("Retry-After"); value != "" {
				if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
					delay = time.Duration(seconds) * time.Second
				} else if date, err := http.ParseTime(value); err == nil {
					delay = time.Until(date)
					if delay < 0 {
						delay = 0
					}
				}
			}
			res.Body.Close()
			wait := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				wait.Stop()
				cancel()
				return nil, ctx.Err()
			case <-wait.C:
				continue
			}
		}
		res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
		return res, nil
	}
	cancel()
	return nil, errors.New("official attempts exhausted")
}

func safeError(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

// StatusError separates access policies and retryable upstream errors.
type StatusError struct {
	Status     int
	RetryAfter string
}

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP %d", e.Status) }
func (e *StatusError) Retryable() bool {
	return e.Status == 500 || e.Status == 502 || e.Status == 503 || e.Status == 504
}

func CheckStatus(res *http.Response) error {
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &StatusError{Status: res.StatusCode, RetryAfter: res.Header.Get("Retry-After")}
	}
	return nil
}
