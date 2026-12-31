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
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const bindingFailed = "assigned network unavailable"

// ErrBinding means a socket must not connect until a new network is assigned.
var ErrBinding = errors.New(bindingFailed)

// ErrSyntheticDNS identifies a failed attempt through a possible system TUN route.
var ErrSyntheticDNS = errors.New(errMsgTUNFakeIPConnectionFailed)

// Observation contains safe diagnostics; signed URLs are never retained.
type Observation struct {
	RelayID    string        `json:"-"`
	At         time.Time     `json:"at"`
	Host       string        `json:"host"`
	IP         string        `json:"ip"`
	Route      string        `json:"route"`
	Status     int           `json:"status"`
	Duration   time.Duration `json:"duration"`
	FirstByte  time.Duration `json:"-"`
	Diagnostic bool          `json:"-"`
	Error      string        `json:"error,omitempty"`
}

// Service shares official connections and a short-lived failure cache.
type Service struct {
	// Enabled only by paired network tests. Shipping builds observe proposals.
	trialRanking   bool
	assetPools     map[poolKey]assetPool
	boundKey       string
	proxy          *proxyExit
	exitVersion    uint64
	opening        map[*routeOpen]struct{}
	dns            dnsCache
	local          localSelection
	budget         *requestBudget
	parent         *Service
	children       map[*Service]struct{}
	choices        []RelayChoice
	Hosts          *Hosts
	SystemDNS      bool
	client         *http.Client
	transport      *http.Transport
	accountReads   accountReadPool
	mu             sync.Mutex
	recent         []Observation
	latency        []Observation
	recentAPIProbe Check
	dialSocket     func(context.Context, string, string) (net.Conn, error)
	lookup         func(context.Context, string, string) ([]netip.Addr, error)
	relayClient    *http.Client
	relayTransport *http.Transport
	assetOrder     AssetOrder
	relayEnabled   bool
	relays         map[string]*relayState

	relayOrder     []string
	relayPreferred string
	draftCooldown  map[RelayEndpoint]time.Time
}

func New(hosts *Hosts, systemDNS bool) *Service {
	s := &Service{assetOrder: DefaultAssetOrder(), Hosts: hosts, SystemDNS: systemDNS}
	s.opening = make(map[*routeOpen]struct{})
	s.dns.entries = make(map[string]*dnsEntry)
	s.dns.slots = make(chan struct{}, maxDoHRequests)
	s.dns.expiry = systemExpiry
	s.budget = &requestBudget{groups: make(map[string]*relayGroup), wake: make(chan struct{}), isolation: make(map[string]relayConflict)}
	s.budget.usage.limits = declaredRelayLimits
	s.budget.global = make(chan struct{}, maxRequests)
	s.budget.doh = make(chan struct{}, maxDoHRequests)
	s.budget.byHost = make(map[string]chan struct{})
	for i := range s.budget.slots {
		s.budget.slots[i] = make(chan struct{}, signalBuffer)
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = s.dial
	t.DialTLSContext = s.dialTLS
	s.dialSocket = (&net.Dialer{Timeout: dialSeconds * time.Second, KeepAlive: keepAliveSeconds * time.Second}).DialContext
	s.lookup = net.DefaultResolver.LookupNetIP
	t.IdleConnTimeout = assetIdleTimeout
	t.DisableCompression = true
	t.ForceAttemptHTTP2 = true
	t.TLSHandshakeTimeout = handshakeSeconds * time.Second
	t.ResponseHeaderTimeout = responseHeaderSeconds * time.Second
	t.MaxConnsPerHost = maxHostRequests
	t.MaxIdleConns = idleConnections
	t.MaxResponseHeaderBytes = headerLimitKiB << kibShift
	s.transport = t
	s.client = &http.Client{Transport: t, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New(errMsgTooManyRedirects)
		}
		if via[len(via)-lastIndexOffset].URL.Hostname() == ArchiveHost {
			return errors.New(errMsgUnexpectedSourceArchiveRedirect)
		}
		if err := ValidateURL(req.URL); err != nil && !(len(via) == singleItem && archiveRedirect(via[firstIndex].URL, req.URL)) {
			return err
		}
		s.record(Observation{Host: via[len(via)-lastIndexOffset].URL.Hostname(), Route: sourceOfficialRedirect, Status: req.Response.StatusCode})
		return nil
	}}
	s.initRelay()
	return s
}

// codeload is a terminal redirect for the same tagged source archive only.
// It remains unavailable to arbitrary direct requests and release attachments.
func archiveRedirect(from, to *url.URL) bool {
	repo, tag, format := SourceArchive(from)
	return repo != emptyString && to.Scheme == httpsScheme && to.Host == ArchiveHost && to.User == nil &&
		to.RawQuery == emptyString && to.Fragment == emptyString && to.Path == slash+repo+slash+format+tagRefPath+tag
}

// SourceArchive identifies the original tagged GitHub URL for redirect
// validation and download history. An empty repo means it is not an archive.
func SourceArchive(u *url.URL) (repo, tag, format string) {
	if u.Scheme != httpsScheme || u.Host != githubHost || u.User != nil || u.RawQuery != emptyString || u.Fragment != emptyString || strings.ContainsAny(u.Path, invalidPathChars) {
		return emptyString, emptyString, emptyString
	}
	parts := strings.SplitN(u.Path, slash, archivePathParts)
	if len(parts) != archivePathParts || parts[archiveIndex] != archiveSegment || parts[refsIndex] != refsSegment || parts[tagsIndex] != tagsSegment {
		return emptyString, emptyString, emptyString
	}
	for _, format := range []string{zipSegment, pathTarGz} {
		if tag, ok := strings.CutSuffix(parts[archiveTagIndex], dot+format); ok {
			repo := parts[secondIndex] + slash + parts[archiveRepoIndex]
			for _, part := range strings.Split(repo+slash+tag, slash) {
				if part == emptyString || part == dot || part == parentDir {
					return emptyString, emptyString, emptyString
				}
			}
			return repo, tag, format
		}
	}
	return emptyString, emptyString, emptyString
}

// ValidateURL accepts only supported official HTTPS endpoints.
func ValidateURL(u *url.URL) error {
	if u == nil || u.Scheme != httpsScheme || u.User != nil || !officialHosts[strings.ToLower(u.Hostname())] || (u.Port() != emptyString && u.Port() != httpsPort) {
		return errors.New(errMsgUnsupportedOfficialHttpsEndpoint)
	}
	return nil
}

func (s *Service) Close() {
	if s.boundKey != emptyString {
		s.Hosts.client.CloseIdleConnections()
	}
	s.dns.close()
	s.proxyExit().closeIdle()
	s.flushLocal()
	s.RefreshRoutes()
	s.relayTransport.CloseIdleConnections()
	if s.parent != nil {
		s.parent.mu.Lock()
		delete(s.parent.children, s)
		s.parent.mu.Unlock()
	} else if s.budget.flush != nil {
		s.budget.flush()
	}
}

func (s *Service) Observations() []Observation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Observation(nil), s.recent...)
}

// LatencyObservations keeps the overview independent of the 100-entry diagnostic log.
func (s *Service) LatencyObservations() []Observation {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLatencyLocked(time.Now())
	return slices.Clone(s.latency)
}

func (s *Service) expireLatencyLocked(now time.Time) {
	cutoff := now.Add(-observationWindowMinutes * time.Minute)
	for len(s.latency) > emptyCount && s.latency[firstIndex].At.Before(cutoff) {
		s.latency[firstIndex] = Observation{}
		s.latency = s.latency[secondIndex:]
	}
	if len(s.latency) == emptyCount {
		s.latency = nil
	}
}

func (s *Service) record(o Observation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordLocked(o)
}

func (s *Service) recordForExit(o Observation, version uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if version == s.exitVersion {
		s.recordLocked(o)
	}
}

func (s *Service) recordLocked(o Observation) {
	if !o.Diagnostic && o.IsOfficialRequest() && o.Status >= http.StatusOK && o.Status < http.StatusMultipleChoices && o.IP != emptyString {
		s.clearFailure(o.Host, o.IP)
	}
	o.At = time.Now()
	if o.IsOfficialRequest() {
		s.expireLatencyLocked(o.At)
		s.latency = append(s.latency, o)
	}
	s.recent = append(s.recent, o)
	if len(s.recent) > observationLimit {
		s.recent = append([]Observation(nil), s.recent[len(s.recent)-observationLimit:]...)
	}
}

// IsOfficialRequest excludes redirect hops, individual dials and DNS comparison probes.
func (o Observation) IsOfficialRequest() bool {
	return o.Route == proxyRoute || o.Route == sourceLocalPreference || o.Route == sourceOfficialMapping || o.Route == sourceSystemDNS
}

func (s *Service) candidates(host string) []string {
	s.mu.Lock()
	systemDNS := s.SystemDNS || s.proxy != nil
	s.mu.Unlock()
	if systemDNS || s.Hosts == nil {
		return nil
	}
	candidates := s.Hosts.candidates(host, s.localCandidates(host)...)
	return slices.DeleteFunc(candidates, func(ip string) bool { return s.localCooling(host, ip) })
}

func (s *Service) dial(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := s.connect(ctx, network, address, false)
	if err != nil {
		return nil, err
	}
	// The direct relay transport performs its own TLS after DialContext returns.
	if request, ok := ctx.Value(routeContextKey{}).(context.Context); ok {
		return guardHandshake(request, conn)
	}
	return conn, nil
}
func (s *Service) dialTLS(ctx context.Context, network, address string) (net.Conn, error) {
	return s.connect(ctx, network, address, true)
}
func (s *Service) connect(ctx context.Context, network, address string, secure bool) (net.Conn, error) {
	return s.connectProbe(ctx, network, address, secure, nil)
}

// A TUN address is meaningful only as a system resolver answer for this host.
// Never admit it through a mapping, override, URL or public IP validation.
func (s *Service) allowTUN(host string) bool {
	if officialHosts[strings.ToLower(host)] || host == iconHost || host == avatarHost {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, source := range RelaySources() {
		if source.Host == host {
			return s.relayEnabled && s.relays[source.ID] != nil && !s.relays[source.ID].disabled
		}
	}
	return false
}

var errNoUsableDNSCandidates = errors.New(errMsgNoUsableDNSCandidates)

func (s *Service) connectProbe(ctx context.Context, network, address string, secure bool, probe *endpointProbe) (net.Conn, error) {
	if s.ProxyEnabled() {
		return nil, ErrProxyActive
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	custom := ctx.Value(customRelayHostKey{}) == host
	archive := secure && host == ArchiveHost
	if (!custom && !archive && !officialHosts[strings.ToLower(host)] && !relayHost(host) && host != iconHost && !(secure && host == avatarHost)) || port != httpsPort {
		return nil, errors.New(errMsgUnsupportedDialTarget)
	}
	setup, _ := ctx.Value(setupKey{}).(*assetSetup)
	// net/http detaches pooled dials from request cancellation. A revoked
	// request must not keep trying addresses in the background.
	request, _ := ctx.Value(routeContextKey{}).(context.Context)
	if request != nil {
		if err := request.Err(); err != nil {
			return nil, err
		}
		var finish context.CancelFunc
		ctx, finish = routeDialContext(ctx, request)
		defer finish()
	}
	marketDial := secure && probe == nil && setup == nil && IsMarketRequest(ctx)
	var marketDeadline time.Time
	if phase, ok := ctx.Value(marketPhaseKey{}).(*marketPhase); marketDial && ok {
		marketDeadline = *phase.deadline.Load()
	}
	path, _ := ctx.Value(assetRouteKey{}).(assetPath)
	var refresh *dnsQuery
	try := func(ip, route string, more bool) (net.Conn, error) {
		if request != nil && request.Err() != nil {
			return nil, request.Err()
		}
		if s.ProxyEnabled() {
			return nil, ErrProxyActive
		}
		parsed, err := netip.ParseAddr(ip)
		tun := !custom && route == sourceSystemDNS && benchmarkRange.Contains(parsed.Unmap()) && (archive || s.allowTUN(host))
		if err != nil || (!publicIP(parsed) && !tun) {
			return nil, errors.New(errMsgNonPublicDestination)
		}
		if probe != nil && probe.attempted != nil {
			probe.attempted[parsed.Unmap().String()] = true
		}
		if probe != nil && probe.tlsConfig != nil {
			probe.stage = DialTCP
		}
		attempt, finish := setup.dialContext(ctx, more)
		defer finish()
		fast := marketDial && route != sourceSystemDNS
		// TCP and TLS share the connection phase. Leave time for another
		// address without starting parallel requests or resetting the timer.
		shareBudget := more && !marketDeadline.IsZero()
		limit := marketPreferredTimeout
		if fast || shareBudget {
			if shareBudget {
				limit = min(limit, time.Until(marketDeadline)/connectionBudgetDivisor)
			}
			var stop context.CancelFunc
			attempt, stop = context.WithTimeout(attempt, limit)
			defer stop()
		}
		if path.marketDials != nil {
			path.marketDials.Store(ip, path.route)
		}
		start := time.Now()
		c, err := s.dialSocket(attempt, network, net.JoinHostPort(ip, port))
		tcpTime := time.Since(start)
		var tlsTime time.Duration
		tcpFailed := err != nil
		channel := PreferredIP
		if route == sourceSystemDNS {
			channel = SystemDNS
		}
		if probe != nil {
			probe.mu.Lock()
			probe.measurement.Route = route
			probe.measurement.SyntheticDNS = tun
			probe.measurement.TCP += tcpTime
			probe.mu.Unlock()
		}
		if err == nil && secure {
			config := s.transport.TLSClientConfig
			if probe != nil && probe.tlsConfig != nil {
				config = probe.tlsConfig
				probe.stage = DialTLS
			}
			if config == nil {
				config = &tls.Config{MinVersion: tls.VersionTLS12}
			} else {
				config = config.Clone()
			}
			config.ServerName = host
			if probe == nil {
				c = &selectedConn{c, channel}
			}
			conn := tls.Client(c, config)
			handshakeCtx, cancel := context.WithTimeout(attempt, handshakeSeconds*time.Second)
			start = time.Now()
			err = conn.HandshakeContext(handshakeCtx)
			tlsTime = time.Since(start)
			if probe != nil {
				probe.mu.Lock()
				probe.measurement.TLS += tlsTime
				probe.mu.Unlock()
			}
			cancel()
			if err != nil {
				err = fmt.Errorf(wrappedErrorFormat, handshakeFailure(err), errors.Join(err, c.Close()))
				c = nil
			} else {
				c = conn
			}
		}
		if request != nil && request.Err() != nil {
			if c != nil {
				c.Close()
			}
			return nil, request.Err()
		}
		recordDial(ctx, ip, channel, tun, err, tcpTime, tlsTime)
		if fast && limit == marketPreferredTimeout && err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			s.coolMarketIP(host, ip)
		}
		if err != nil && setup != nil && !custom && !relayHost(host) {
			setup.mu.Lock()
			setup.failedDials[host+slash+ip] = true
			setup.mu.Unlock()
		}
		if err != nil && probe == nil && attempt.Err() == nil {
			if !tun && !custom && !relayHost(host) {
				retryable := tcpFailed || errors.Is(err, context.DeadlineExceeded)
				s.rejectAddress(host, ip, retryable)
				if retryable && secure && refresh == nil {
					refresh = s.queryDNS(host, setup)
				}
			}
			id, _ := ctx.Value(relayIdentityKey{}).(string)
			s.record(Observation{RelayID: id, Host: host, IP: ip, Route: connectionAttemptKey, Error: codeConnectOrTlsFailed})
		}
		if tun && err != nil {
			return nil, fmt.Errorf(wrappedErrorFormat, ErrSyntheticDNS, err)
		}
		return c, err
	}
	if probe != nil && probe.pin != emptyString {
		return try(probe.pin, sourceLocalPreference, false)
	}
	var candidates []string
	entryRoute := path.routeFor(host)
	if !custom && entryRoute != SystemDNS && (probe == nil || !probe.direct) {
		candidates = slices.DeleteFunc(s.candidates(host), func(ip string) bool {
			return setup.dialFailed(host, ip) || !path.marketAddressAvailable(ip) || marketDial && s.marketCooling(host, ip)
		})
	}
	untried := func(addr netip.Addr) bool {
		ip := addr.String()
		return path.marketAddressAvailable(ip) && !slices.Contains(candidates, ip) && !setup.dialFailed(host, ip) && (probe == nil || !probe.attempted[ip])
	}
	var mappedTLS error
	for i, ip := range candidates {
		route := sourceOfficialMapping
		if probe != nil && s.localIP(host) == ip && s.Hosts.Preferred(host) == emptyString {
			route = sourceLocalPreference
		}
		more := i+indexStep < len(candidates)
		if !more && marketDial && entryRoute != PreferredIP {
			// Do not split the sole preferred address's full allowance for
			// duplicate DNS answers or start an extra lookup on the fast path.
			ips := s.dns.cached(host)
			more = slices.ContainsFunc(s.systemCandidates(host, ips), untried) ||
				len(ips) == emptyCount && i != firstIndex
		}
		if !more && setup != nil && (entryRoute != PreferredIP || slices.Contains(path.remaining, SystemDNS)) {
			more = slices.ContainsFunc(s.systemCandidates(host, s.dns.cached(host)), untried)
		}
		if c, err := try(ip, route, more || s.readyRelay(path)); err == nil {
			return c, nil
		} else if TLSReason(err) != emptyString {
			mappedTLS = err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	// Route order applies to the entry host. A redirected CDN can exhaust
	// its own mappings and still be reachable via its own DNS answers.
	if entryRoute == PreferredIP {
		if mappedTLS != nil {
			return nil, mappedTLS
		}
		return nil, fmt.Errorf(errMsgNoAvailablePreferredIPFor, host)
	}
	// Diagnostics measure the live resolver. Ordinary requests use the
	// current snapshot immediately, even during a background refresh.
	start := time.Now()
	var ips []netip.Addr
	live := probe != nil && (probe.tlsConfig == nil || !s.dns.maintained())
	fromCache := false
	if live {
		ips, err = s.lookup(ctx, lookupNetworkIP, host)
	} else {
		ips = s.dns.cached(host)
		fromCache = len(ips) > emptyCount
		if !fromCache {
			if refresh == nil {
				refresh = s.queryDNS(host, setup)
			}
			ips, err = refresh.wait(ctx)
		}
	}
	if probe != nil {
		probe.mu.Lock()
		probe.measurement.DNS += time.Since(start)
		probe.measurement.Route = sourceSystemDNS
		probe.mu.Unlock()
	}
	if err != nil {
		return nil, fmt.Errorf(errMsgDNS, host, err)
	}
	last := errNoUsableDNSCandidates
	for {
		remaining := slices.DeleteFunc(s.systemCandidates(host, ips), func(ip netip.Addr) bool { return !untried(ip) })
		// Explicit retry can probe one fresh system answer after a transient
		// dial failure. Host limits and certificate quarantine still apply.
		if len(remaining) == emptyCount && last == errNoUsableDNSCandidates && !fromCache && setup != nil && setup.manualRetry && !custom && !relayHost(host) && probe == nil {
			for _, ip := range ips {
				ip = ip.Unmap()
				if publicIP(ip) && untried(ip) && s.claimRetryAddress(host, ip.String()) {
					remaining = append(remaining, ip)
					break
				}
			}
		}
		for i, ip := range remaining {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			more := i+indexStep < len(remaining)
			if !more && setup != nil && slices.Contains(path.remaining, PreferredIP) {
				more = slices.ContainsFunc(s.candidates(path.entryHost), func(next string) bool {
					return (host != path.entryHost || next != ip.String()) && !setup.dialFailed(path.entryHost, next)
				})
			}
			candidates = append(candidates, ip.String())
			c, err := try(ip.String(), sourceSystemDNS, more || s.readyRelay(path))
			if err == nil {
				return c, nil
			}
			last = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		if !fromCache || ctx.Err() != nil || probe != nil || custom || relayHost(host) {
			break
		}
		fromCache = false
		if refresh == nil {
			refresh = s.queryDNS(host, setup)
		}
		ips, err = refresh.wait(ctx)
		if err != nil {
			break
		}
	}
	if last == errNoUsableDNSCandidates {
		if mappedTLS != nil {
			return nil, mappedTLS
		}
		return nil, rejectedDNSAnswers(ips, untried)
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
	if req.URL != nil && req.URL.Host == iconHost && readmeAttempt(req.Context()) {
		return s.readmeRaw(req)
	}
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	if IsMarketRequest(req.Context()) && req.URL.Host == githubHost {
		return s.doMarketRead(req, marketWebConnectTimeout, marketWebHeaderTimeout, marketWebIdleTimeout)
	}
	if req.URL.Path == searchPath || strings.EqualFold(req.URL.Hostname(), apiHost) && strings.HasPrefix(req.URL.Path, searchRoot) {
		if req.Method != http.MethodGet || req.Body != nil || !allowedSearchURL(req.Context(), req.URL) || req.Context().Value(registryValidators{}) != nil {
			return nil, ErrAccountEndpoint
		}
		req = req.WithContext(context.WithValue(FirstHop(req.Context()), searchRequest{}, true))
	}
	return s.do(req, nil)
}

func validateRequest(req *http.Request) error {
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return errors.New(errMsgOnlyGETAndHEADAreSupported)
	}
	return ValidateURL(req.URL)
}

func (s *Service) do(req *http.Request, probe *endpointProbe) (*http.Response, error) {
	client := *s.client
	path, _ := req.Context().Value(assetRouteKey{}).(assetPath)
	// Keep a pooled connection from another path from defeating a new order.
	direct := client.Transport
	if (probe != nil || path.marketDials != nil) && direct == s.transport {
		isolated := s.transport.Clone()
		isolated.DialTLSContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if path.route != emptyString {
				ctx = context.WithValue(ctx, assetRouteKey{}, path)
			}
			return s.connectProbe(ctx, network, address, true, probe)
		}
		defer isolated.CloseIdleConnections()
		direct = isolated
	}
	if IsFirstHop(req.Context()) {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	checkRedirect := client.CheckRedirect
	ctx, cancel := context.WithCancel(req.Context())
	setup, _ := req.Context().Value(setupKey{}).(*assetSetup)
	if setup == nil {
		timer := time.AfterFunc(requestSeconds*time.Second, cancel)
		defer timer.Stop()
	}
	for attempt := firstIndex; attempt < requestAttempts; attempt++ {
		start := time.Now()
		o := Observation{Diagnostic: probe != nil, Host: req.URL.Hostname(), Route: sourceSystemDNS}
		var version uint64
		var observationMu sync.Mutex
		// Credit each accepted redirect before the next hop replaces the IP.
		// Only the final response contributes a latency sample.
		if probe == nil && checkRedirect != nil {
			client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
				if err := checkRedirect(r, via); err != nil {
					return err
				}
				observationMu.Lock()
				host, ip := o.Host, o.IP
				observationMu.Unlock()
				if ip != emptyString {
					s.clearFailure(host, ip)
				}
				return nil
			}
		}
		// Select the exit after acquiring a slot, including on redirects and retries.
		client.Transport = budgetTransport{s.budget, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return s.openRoute(r, nil, false, func(r *http.Request, exit *proxyExit, current uint64) (*http.Response, error) {
				version = current
				observationMu.Lock()
				o.Host, o.IP, o.Route = r.URL.Hostname(), emptyString, sourceSystemDNS
				if exit != nil {
					o.Route = proxyRoute
				}
				observationMu.Unlock()
				if exit != nil {
					return exit.official.RoundTrip(r)
				}
				if path.route != emptyString && direct == s.transport {
					selected, release := s.assetTransport(r, path)
					defer release()
					return selected.RoundTrip(r)
				}
				return direct.RoundTrip(r)
			})
		})}
		var written time.Time
		trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
			observationMu.Lock()
			defer observationMu.Unlock()
			if o.Route == proxyRoute {
				return
			}
			host, _, splitErr := net.SplitHostPort(info.Conn.RemoteAddr().String())
			if splitErr != nil {
				o.Error = codeInvalidRemoteAddress
				return
			}
			o.IP = host
			if conn, ok := info.Conn.(*tls.Conn); ok {
				o.Host = conn.ConnectionState().ServerName
			}
			o.Route = sourceSystemDNS
			if path.routeFor(o.Host) == SystemDNS {
				return
			}
			for _, ip := range s.candidates(o.Host) {
				if ip == host {
					o.Route = sourceOfficialMapping
					if s.localIP(o.Host) == ip && s.Hosts.Preferred(o.Host) == emptyString {
						o.Route = sourceLocalPreference
					}
				}
			}
		}, WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				observationMu.Lock()
				written = time.Now()
				o.FirstByte = noLatency
				observationMu.Unlock()
			}
		}, GotFirstResponseByte: func() {
			observationMu.Lock()
			defer observationMu.Unlock()
			if !written.IsZero() {
				o.FirstByte = time.Since(written)
			}
		}}
		copy := req.Clone(httptrace.WithClientTrace(ctx, trace))
		copy.Host = copy.URL.Host
		for name := range copy.Header {
			if strings.EqualFold(name, headerAuthorization) || strings.EqualFold(name, headerCookie) || strings.EqualFold(name, headerProxyAuthorization) {
				delete(copy.Header, name)
			}
		}
		copy.Header.Set(headerUserAgent, userAgent)
		copy.Header.Set(headerAcceptEncoding, identityEncoding)
		res, err := client.Do(copy)
		observationMu.Lock()
		o.Duration = time.Since(start)
		if setup != nil {
			setup.viaProxy = o.Route == proxyRoute
		}
		if o.Route != proxyRoute && probe != nil && probe.direct {
			o.Route = diagnosticBaselineKey
		}
		if err != nil {
			cancel()
			if errors.Is(err, ErrBudget) {
				observationMu.Unlock()
				return nil, safeError(err)
			}
			o.Error = codeRequestFailed
			s.recordForExit(o, version)
			observationMu.Unlock()
			return nil, fmt.Errorf(errMsgOfficialRequestFailed, o.Host, safeError(err))
		}
		o.Status = res.StatusCode
		s.recordForExit(o, version)
		observationMu.Unlock()
		// Surface a service cooldown before a metadata deadline can turn it into a transport error.
		now := time.Now()
		cooling := res.StatusCode == http.StatusServiceUnavailable && !limitUntil(res, now).IsZero() ||
			IsMarketRequest(ctx) && retryAfterTime(res.Header.Get(headerRetryAfter), now).After(now)
		if attempt == firstIndex && ctx.Value(registryValidators{}) == nil && !readmeAttempt(ctx) && !cooling && (&StatusError{Status: res.StatusCode}).Retryable() && (setup == nil || !setup.retried && res.Header.Get(headerRetryAfter) == emptyString) {
			if setup != nil {
				setup.retried = true
			}
			delay := retryDelayMillis * time.Millisecond
			if value := res.Header.Get(headerRetryAfter); value != emptyString {
				if seconds, err := strconv.Atoi(value); err == nil && seconds >= noDelay {
					delay = time.Duration(seconds) * time.Second
				} else if date, err := http.ParseTime(value); err == nil {
					delay = time.Until(date)
					if delay < noDelay {
						delay = noDelay
					}
				}
			}
			if closeErr := res.Body.Close(); closeErr != nil {
				cancel()
				return nil, errors.Join(CheckStatus(res), closeErr)
			}
			wait := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				wait.Stop()
				cancel()
				return nil, ctx.Err()
			case <-wait.C:
				if l := logFor(ctx); l != nil {
					l.retry = fmt.Sprintf(routeHTTP, res.StatusCode)
				}
				continue
			}
		}
		res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
		return res, nil
	}
	cancel()
	return nil, errors.New(errMsgOfficialAttemptsExhausted)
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
	RelayID    string
}

func (e *StatusError) Error() string { return fmt.Sprintf(httpStatusFormat, e.Status) }
func (e *StatusError) Retryable() bool {
	return e.Status == http.StatusInternalServerError || e.Status == http.StatusBadGateway || e.Status == http.StatusServiceUnavailable || e.Status == http.StatusGatewayTimeout
}

func CheckStatus(res *http.Response) error {
	return checkStatus(res, apiResource(res.Header.Get(headerXRateLimitResource)))
}

// CheckSearchStatus retains the search reset window even if GitHub omits
// X-RateLimit-Resource on a failed repository search.
func CheckSearchStatus(res *http.Response) error {
	return checkStatus(res, searchResource)
}

func checkStatus(res *http.Response, resource apiResource) error {
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		status := &StatusError{Status: res.StatusCode, RetryAfter: res.Header.Get(headerRetryAfter)}
		if until := resourceLimitUntil(res, time.Now(), resource); !until.IsZero() {
			return errors.Join(status, &budgetError{until})
		}
		return status
	}
	return nil
}

const (
	archiveIndex             = 3
	archivePathParts         = 7
	archiveRepoIndex         = 2
	archiveTagIndex          = 6
	dialSeconds              = 3
	idleConnections          = 8
	keepAliveSeconds         = 30
	maxRedirects             = 5
	noDelay                  = 0
	observationLimit         = 100
	observationWindowMinutes = 30
	refsIndex                = 4
	requestAttempts          = 2

	retryDelayMillis = 250
	tagsIndex        = 5
)
