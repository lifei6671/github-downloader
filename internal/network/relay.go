package network

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const RelayHost = "gh-proxy.org"
const RelayID = "gh-proxy"
const RelayPolicyURL = "https://gh-proxy.com/terms/"

// RelaySource is a resolved public Release endpoint.
type RelaySource struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Host      string        `json:"host"`
	Group     string        `json:"group"`
	PolicyURL string        `json:"policy_url"`
	Endpoint  RelayEndpoint `json:"-"`
}

func RelaySources() []RelaySource {
	return []RelaySource{
		{RelayID, textGHProxy, RelayHost, RelayID, RelayPolicyURL, RelayEndpoint{}},
		{relayGhProxyCdn, textGHProxyCDN, hostCdnGhProxyOrg, RelayID, RelayPolicyURL, RelayEndpoint{}},
		{relayGhProxyEdgeone, textGHProxyEdgeOne, hostEdgeoneGhProxyOrg, RelayID, RelayPolicyURL, RelayEndpoint{}},
		{relayGhproxyNet, pathGHProxyNet, pathGhproxyNet, relayGhproxyNet, urlGhproxyNet, RelayEndpoint{}},
	}
}

func RelayName(id string) string {
	for _, source := range RelaySources() {
		if source.ID == id {
			return source.Name
		}
	}
	return emptyString
}
func relayHost(host string) bool {
	for _, source := range RelaySources() {
		if source.Host == host {
			return true
		}
	}
	return false
}

type RelayStatus struct {
	Enabled bool `json:"enabled"`
	RelaySource
	Status        int       `json:"status"`
	Error         string    `json:"error,omitempty"`
	CheckedAt     time.Time `json:"checked_at"`
	RangeReadable bool      `json:"range_readable"`
	CoolingUntil  time.Time `json:"cooling_until"`
}

type relayGroup struct {
	slot    chan struct{}
	cooling time.Time
}
type relayState struct {
	*relayGroup
	disabled    bool
	status      RelayStatus
	marketUntil time.Time
}

func DefaultRelays() []RelayChoice {
	result := make([]RelayChoice, emptyCount, len(RelaySources()))
	for _, src := range RelaySources() {
		result = append(result, RelayChoice{ID: src.ID, Enabled: true})
	}
	return result
}

func (s *Service) groupLocked(id string) *relayGroup {
	group := s.relayGroups[id]
	if group == nil {
		group = &relayGroup{slot: make(chan struct{}, signalBuffer)}
		s.relayGroups[id] = group
	}
	return group
}

func (s *Service) SetRelayChoices(choices []RelayChoice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]*relayState, len(choices))
	s.relayOrder = make([]string, emptyCount, len(choices))
	for _, choice := range choices {
		source := choice.Source()
		state := s.relays[source.ID]
		if state == nil {
			state = &relayState{relayGroup: s.groupLocked(source.Group)}
		}
		state.disabled = !choice.Enabled
		state.status.RelaySource = source
		next[source.ID] = state
		s.relayOrder = append(s.relayOrder, source.ID)
	}
	s.relays = next
	s.revokeRelaysLocked()
	s.wakeRelaysLocked()
}

func (s *Service) relayAllowedLocked(state *relayState, probe bool) bool {
	if id := state.status.ID; id != emptyString && s.relays[id] != state {
		return false
	}
	if probe {
		return !time.Now().Before(state.cooling)
	}
	return s.relayEnabled && state.available(time.Now())
}

func (s *Service) revokeRelaysLocked() {
	for opening := range s.opening {
		if opening.relay != nil && !s.relayAllowedLocked(opening.relay, opening.probe) {
			opening.cancel(errNoAvailableRelay)
		}
	}
}

func (s *Service) RelayStatuses() []RelayStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]RelayStatus, emptyCount, len(s.relays))
	for _, id := range s.relayOrder {
		state := s.relays[id]
		item := state.status
		item.Enabled = !state.disabled
		if state.cooling.After(item.CoolingUntil) {
			item.CoolingUntil = state.cooling
		}
		result = append(result, item)
	}
	return result
}

func (s *Service) initRelay() {
	s.relayGroups = make(map[string]*relayGroup)
	s.relayWake = make(chan struct{})
	s.SetRelayChoices(DefaultRelays())
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = s.dial
	t.DialTLSContext = nil
	t.DisableCompression = true
	t.TLSHandshakeTimeout = handshakeSeconds * time.Second
	t.ResponseHeaderTimeout = responseHeaderSeconds * time.Second
	t.MaxConnsPerHost = relayIdlePerHost
	t.MaxIdleConns = relayIdleConnections
	t.MaxResponseHeaderBytes = headerLimitKiB << kibShift
	s.relayTransport = t
	s.relayClient = &http.Client{Transport: t, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= relayRedirectLimit || validateRelayURL(req.URL) != nil || req.URL.Host != via[firstIndex].URL.Host || req.URL.EscapedPath() != via[firstIndex].URL.EscapedPath() {
			return errors.New(errMsgRelayRedirectRefused)
		}
		return nil
	}}
}

func validateRelayURL(u *url.URL) error {
	if u == nil || u.Scheme != httpsScheme || !relayHost(u.Host) || u.User != nil || u.RawQuery != emptyString || u.Fragment != emptyString {
		return errors.New(errMsgUnsupportedRelayEndpoint)
	}
	inner, err := url.Parse(strings.TrimPrefix(u.EscapedPath(), slash))
	if err != nil || inner.Host != githubHost {
		return errors.New(errMsgInvalidRelayAssetPath)
	}
	return validateOriginalAsset(inner)
}
func validateOriginalAsset(u *url.URL) error {
	if ValidateURL(u) != nil || u.Host != githubHost || u.ForceQuery || strings.ContainsAny(u.Path, invalidPathChars) || u.RawQuery != emptyString || u.Fragment != emptyString {
		return errors.New(errMsgExpectedOriginalPublicAssetURL)
	}
	p := strings.Split(strings.Trim(u.Path, slash), slash)
	if slices.Contains(p, parentDir) || slices.Contains(p, dot) || len(p) < minDownloadParts || p[firstIndex] == emptyString || p[secondIndex] == emptyString || p[releasesIndex] != releasesSegment || p[downloadIndex] != downloadSegment || p[len(p)-lastIndexOffset] == emptyString {
		return errors.New(errMsgNotAReleaseAssetPath)
	}
	return nil
}
func (s *Service) FallbackEnabled() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.relayEnabled }
func (s *Service) SetFallbackEnabled(enabled bool) {
	s.mu.Lock()
	s.relayEnabled = enabled
	if !enabled {
		s.revokeRelaysLocked()
	}
	s.wakeRelaysLocked()
	s.mu.Unlock()
	if !enabled {
		s.relayTransport.CloseIdleConnections()
	}
}

type AssetPolicy struct {
	Order            AssetOrder
	RelayOrder       []string
	ValidatorSource  string
	OfficialOnly     bool
	FailedRoute      AssetRoute
	SHA256           string
	AfterBodyFailure bool
	FailedSource     string
	failedExit       uint64
	// OnSwitch runs synchronously before a subsequent route is tried.
	OnSwitch func()
}

func (state *relayState) available(now time.Time) bool {
	return state != nil && !state.disabled && !now.Before(state.status.CoolingUntil) && !now.Before(state.cooling)
}

// Only reserve connection time for sources this task can actually try.
func (s *Service) availableRelays(order []string, failedSource string) []RelaySource {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.relayEnabled {
		return nil
	}
	now := time.Now()
	var sources []RelaySource
	for _, id := range order {
		if state := s.relays[id]; id != failedSource && state.available(now) {
			sources = append(sources, state.status.RelaySource)
		}
	}
	return sources
}

// RelayOrder snapshots only IDs. Each attempt must still be authorized.
func (s *Service) RelayOrder() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	order := slices.Clone(s.relayOrder)
	builtins := RelaySources()
	if len(order) != len(builtins) {
		return order
	}
	for i, src := range builtins {
		if src.ID != order[i] {
			return order
		}
	}
	if i := slices.Index(order, s.relayPreferred); i > firstIndex {
		copy(order[indexStep:], order[:i])
		order[firstIndex] = s.relayPreferred
	}
	return order
}

func (s *Service) doRelays(req *http.Request, policy AssetPolicy) (res *http.Response, sourceID string, err error) {
	setup := req.Context().Value(setupKey{}).(*assetSetup)
	sources := s.availableRelays(policy.RelayOrder, policy.FailedSource)
	if !s.ProxyEnabled() && s.dns.maintained() {
		for _, src := range sources {
			if len(s.dns.cached(src.Host)) == emptyCount {
				s.queryDNS(src.Host, setup)
			}
		}
	}
	lastSource := sourceOfficial
	for len(sources) > emptyCount {
		s.mu.Lock()
		wake := s.relayWake
		s.mu.Unlock()
		var pending []RelaySource
		for _, source := range sources {
			if req.Context().Err() != nil {
				return nil, lastSource, req.Context().Err()
			}
			s.mu.Lock()
			state := s.relays[source.ID]
			skip := !state.available(time.Now())
			enabled := s.relayEnabled
			s.mu.Unlock()
			if !enabled || skip {
				continue
			}
			res, version, requestErr := s.requestRelay(req, source, state, false, policy.ValidatorSource)
			if errors.Is(requestErr, errNoAvailableRelay) {
				continue
			}
			if errors.Is(requestErr, errRelayBusy) {
				pending = append(pending, source)
				continue
			}
			lastSource, err = source.ID, requestErr
			if IsProxyFailure(err) {
				return nil, lastSource, err
			}
			if err != nil {
				RouteFallback(req.Context(), err)
				continue
			}
			// Relay eligibility already requires a trusted full SHA-256.
			if res.StatusCode == http.StatusOK && req.Header.Get(headerRange) != emptyString {
				if err := res.Body.Close(); err != nil {
					return nil, source.ID, err
				}
				err = ErrNoRange
				RouteFallback(req.Context(), err)
				continue
			}
			if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusPartialContent {
				setup.relayExit = version
				return res, source.ID, nil
			}
			// A missing resource only rejects this endpoint. Limits and access denials
			// stop all aliases of that operator, while independent operators remain usable.
			if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests || (&StatusError{Status: res.StatusCode}).Retryable() {
				err = errors.Join(&StatusError{Status: res.StatusCode}, res.Body.Close())
				RouteFallback(req.Context(), err)
				continue
			}
			return res, source.ID, nil
		}
		if len(pending) == emptyCount {
			break
		}
		resume := pauseAssetSetup(req.Context())
		select {
		case <-wake:
			resume()
		case <-req.Context().Done():
			return nil, lastSource, req.Context().Err()
		}
		sources = pending
	}
	if err == nil {
		err = errNoAvailableRelay
	}
	return nil, lastSource, err
}

func (s *Service) wakeRelaysLocked() { close(s.relayWake); s.relayWake = make(chan struct{}) }

var errRelayBusy = errors.New(errMsgAttachmentFallbackBusy)
var errNoAvailableRelay = errors.New(errMsgNoAvailableAttachmentFallback)

type customRelayHostKey struct{}

func (s *Service) requestRelay(req *http.Request, source RelaySource, state *relayState, probe bool, validatorSource string) (*http.Response, uint64, error) {
	var version uint64
	if probe {
		select {
		case state.slot <- struct{}{}:
		case <-req.Context().Done():
			return nil, version, req.Context().Err()
		}
	} else {
		select {
		case state.slot <- struct{}{}:
		default:
			return nil, version, errRelayBusy
		}
	}
	var once sync.Once
	release := func() { once.Do(func() { <-state.slot; s.mu.Lock(); s.wakeRelaysLocked(); s.mu.Unlock() }) }
	// A queued request may outlive a configuration change.
	s.mu.Lock()
	allowed := s.relayAllowedLocked(state, probe)
	s.mu.Unlock()
	if !allowed {
		release()
		return nil, version, errNoAvailableRelay
	}
	target := httpsPrefix + source.Host + slash + req.URL.String()
	custom := source.Endpoint.Host != emptyString
	parent := req.Context()
	if custom {
		target = source.Endpoint.target(req.URL)
		parent = context.WithValue(parent, customRelayHostKey{}, source.Host)
	}
	ctx, cancel := context.WithCancel(parent)
	if probe {
		timer := time.AfterFunc(requestSeconds*time.Second, cancel)
		defer timer.Stop()
	}
	proxyReq, err := http.NewRequestWithContext(ctx, req.Method, target, nil)
	if err != nil {
		cancel()
		release()
		return nil, version, err
	}
	for _, name := range []string{headerRange, headerIfRange} {
		if name == headerIfRange && validatorSource != source.ID {
			continue
		}
		if value := req.Header.Get(name); value != emptyString {
			proxyReq.Header.Set(name, value)
		}
	}
	proxyReq.Header.Set(headerAcceptEncoding, identityEncoding)
	proxyReq.Header.Set(headerUserAgent, userAgent)
	start := time.Now()
	client := *s.relayClient
	market := req.URL.Host == iconHost
	if custom || market {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New(errMsgRelayRedirectRefused) }
	}
	if custom {
		// Never reuse a built-in transport's TUN connection for a custom URL.
		if client.Transport == s.relayTransport && relayHost(source.Host) {
			isolated := s.relayTransport.Clone()
			defer isolated.CloseIdleConnections()
			client.Transport = isolated
		}
	}
	transport := client.Transport
	client.Transport = budgetTransport{&s.budget, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return s.openRoute(r, state, probe, func(r *http.Request, p *proxyExit, current uint64) (*http.Response, error) {
			version = current
			if p != nil {
				return p.relay.RoundTrip(r)
			}
			var failure atomic.Pointer[TLSFailure]
			trace := &httptrace.ClientTrace{
				GetConn: func(string) { failure.Store(nil) },
				TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
					if err != nil {
						reason := handshakeFailure(err)
						failure.Store(&reason)
					}
				},
			}
			res, err := transport.RoundTrip(r.WithContext(httptrace.WithClientTrace(r.Context(), trace)))
			if reason := failure.Load(); err != nil && reason != nil && r.Context().Err() == nil {
				err = fmt.Errorf(wrappedErrorFormat, *reason, err)
			}
			return res, err
		})
	})}
	if setup, ok := req.Context().Value(setupKey{}).(*assetSetup); ok {
		setup.attempting()
	}
	res, err := client.Do(proxyReq)
	if IsProxyFailure(err) || errors.Is(err, errNoAvailableRelay) {
		cancel()
		release()
		return nil, version, safeError(err)
	}
	if err != nil && req.Context().Err() == nil && ctx.Err() != nil {
		err = context.DeadlineExceeded
	}
	o := Observation{Host: source.Host, Route: sourceThirdParty, Duration: time.Since(start)}
	s.mu.Lock()
	if err == nil {
		o.Status = res.StatusCode
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable {
			state.cooling = retryAfter(res.Header.Get(headerRetryAfter))
		}
	}
	if !market && version == s.exitVersion {
		state.status.CheckedAt = time.Now()
		state.status.RangeReadable = false
		state.status.Error = emptyString
		state.status.Status = noHTTPStatus
		if err != nil {
			state.status.Error = codeRequestFailed
			if req.Context().Err() == nil {
				state.status.CoolingUntil = time.Now().Add(time.Minute)
			}
		} else {
			state.status.Status = res.StatusCode
			if res.StatusCode != http.StatusServiceUnavailable && (&StatusError{Status: res.StatusCode}).Retryable() {
				state.status.CoolingUntil = time.Now().Add(time.Minute)
			}
		}
	}
	s.mu.Unlock()
	if err != nil {
		cancel()
		release()
		o.Error = codeRequestFailed
		s.recordForExit(o, version)
		return nil, version, fmt.Errorf(errMsgAttachmentFallbackFailed, source.ID, safeError(err))
	}
	s.recordForExit(o, version)
	res.Body = &relayBody{ReadCloser: res.Body, done: func() { cancel(); release() }, complete: func() {
		if market || probe || (res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent) {
			return
		}
		s.mu.Lock()
		if version == s.exitVersion && s.relays[source.ID] == state && !state.disabled && s.relayEnabled {
			s.relayPreferred = source.ID
		}
		s.mu.Unlock()
	}}
	return res, version, nil
}

func retryAfter(value string) time.Time {
	until := time.Now().Add(time.Minute)
	if date, err := http.ParseTime(value); err == nil && date.After(until) {
		return date
	}
	if duration, err := time.ParseDuration(value + secondsSuffix); err == nil && time.Now().Add(duration).After(until) {
		return time.Now().Add(duration)
	}
	return until
}

// ProbeRelay is an explicit small Range check, not a full-file integrity claim.
// It uses the same endpoint, TLS, concurrency and cooldown policy as downloads.
func (s *Service) ProbeRelay(ctx context.Context, id string) error {
	s.mu.Lock()
	state := s.relays[id]
	if state == nil {
		s.mu.Unlock()
		return errors.New(errMsgUnknownAttachmentFallback)
	}
	src := state.status.RelaySource
	s.mu.Unlock()
	return s.probeRelay(ctx, src, state)
}

// ProbeRelayDraft shares the operator limit but never enters the saved list.
func (s *Service) ProbeRelayDraft(ctx context.Context, ep RelayEndpoint) error {
	if !ep.valid() {
		return ErrRelayAddress
	}
	src := (RelayChoice{ID: customRelayPrefix, Endpoint: ep}).Source()
	src.ID = emptyString
	s.mu.Lock()
	state := &relayState{relayGroup: s.groupLocked(src.Group)}
	s.mu.Unlock()
	return s.probeRelay(ctx, src, state)
}

var ErrRelayRange = errors.New(errMsgRelayRangeCheckFailed)

func (s *Service) probeRelay(ctx context.Context, source RelaySource, state *relayState) error {
	ctx, cancel := context.WithTimeout(ctx, relayProbeSeconds*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set(headerRange, probeRange)
	res, version, err := s.requestRelay(req, source, state, true, emptyString)
	if IsProxyFailure(err) {
		return err
	}
	if err == nil {
		if res.StatusCode >= http.StatusBadRequest {
			err = &StatusError{Status: res.StatusCode, RetryAfter: res.Header.Get(headerRetryAfter)}
		} else if res.StatusCode != http.StatusPartialContent || res.Header.Get(headerContentRange) != probeContentRange {
			err = ErrRelayRange
		} else {
			var data []byte
			data, err = io.ReadAll(io.LimitReader(res.Body, probeReadLimit))
			sum := sha256.Sum256(data)
			if err == nil && (len(data) != probeByteCount || hex.EncodeToString(sum[:]) != probeSHA256) {
				err = errors.New(errMsgRelayRangeContentMismatch)
			}
		}
		err = errors.Join(err, res.Body.Close())
	}
	s.mu.Lock()
	if version != s.exitVersion {
		s.mu.Unlock()
		return err
	}
	state.status.RangeReadable = err == nil
	if err != nil {
		state.status.Error = codeProbeFailed
	}
	s.mu.Unlock()
	return err
}

type relayBody struct {
	io.ReadCloser
	once     sync.Once
	done     func()
	complete func()
}

func (b *relayBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF && b.complete != nil {
		b.complete()
	}
	return n, err
}
func (b *relayBody) Close() error { err := b.ReadCloser.Close(); b.once.Do(b.done); return err }

const (
	downloadIndex        = 3
	minDownloadParts     = 6
	probeByteCount       = 16384
	probeReadLimit       = 16385
	relayIdleConnections = 4
	relayIdlePerHost     = 1
	relayProbeSeconds    = 20
	relayRedirectLimit   = 3
	releasesIndex        = 2
)
