package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const RelayHost = "gh-proxy.org"
const RelayID = "gh-proxy"
const RelayPolicyURL = "https://gh-proxy.com/terms/"

// RelaySource is a reviewed, compiled public Release endpoint, not a remote rule.
type RelaySource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Group     string `json:"group"`
	PolicyURL string `json:"policy_url"`
}

func RelaySources() []RelaySource {
	return []RelaySource{
		{RelayID, textGHProxy, RelayHost, RelayID, RelayPolicyURL},
		{relayGhProxyCdn, textGHProxyCDN, hostCdnGhProxyOrg, RelayID, RelayPolicyURL},
		{relayGhProxyEdgeone, textGHProxyEdgeOne, hostEdgeoneGhProxyOrg, RelayID, RelayPolicyURL},
		{relayGhproxyNet, pathGHProxyNet, pathGhproxyNet, relayGhproxyNet, urlGhproxyNet},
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
	RelaySource
	Status        int       `json:"status"`
	Error         string    `json:"error,omitempty"`
	CheckedAt     time.Time `json:"checked_at"`
	RangeReadable bool      `json:"range_readable"`
	CoolingUntil  time.Time `json:"cooling_until"`
}

type relayState struct {
	priority int
	disabled bool
	status   RelayStatus
	slot     chan struct{}
	cooling  time.Time
}

type RelayChoice struct {
	ID      string
	Enabled bool
}

func DefaultRelays() [RelayCount]RelayChoice {
	var result [RelayCount]RelayChoice
	for i, src := range RelaySources() {
		result[i] = RelayChoice{src.ID, true}
	}
	return result
}

func (s *Service) SetRelayChoices(choices [RelayCount]RelayChoice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for rank, choice := range choices {
		state := s.relays[choice.ID]
		state.priority = rank
		state.disabled = !choice.Enabled
	}
	s.wakeRelaysLocked()
}

func (s *Service) RelayStatuses() []RelayStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]RelayStatus, emptyCount, len(s.relays))
	for _, source := range RelaySources() {
		state := s.relays[source.ID]
		item := state.status
		item.RelaySource = source
		if group := s.relays[source.Group]; group != nil && group.cooling.After(item.CoolingUntil) {
			item.CoolingUntil = group.cooling
		}
		result = append(result, item)
	}
	return result
}

func (s *Service) initRelay() {
	s.relays = make(map[string]*relayState)
	s.relayWake = make(chan struct{})
	for _, source := range RelaySources() {
		slot := make(chan struct{}, signalBuffer)
		if group := s.relays[source.Group]; group != nil {
			slot = group.slot
		}
		s.relays[source.ID] = &relayState{slot: slot}
	}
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
	if ValidateURL(u) != nil || u.Host != githubHost || u.RawQuery != emptyString || u.Fragment != emptyString {
		return errors.New(errMsgExpectedOriginalPublicAssetURL)
	}
	p := strings.Split(strings.Trim(u.Path, slash), slash)
	if len(p) < minDownloadParts || p[firstIndex] == emptyString || p[secondIndex] == emptyString || p[releasesIndex] != releasesSegment || p[downloadIndex] != downloadSegment || p[len(p)-lastIndexOffset] == emptyString {
		return errors.New(errMsgNotAReleaseAssetPath)
	}
	return nil
}
func (s *Service) FallbackEnabled() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.relayEnabled }
func (s *Service) SetFallbackEnabled(enabled bool) {
	s.mu.Lock()
	s.relayEnabled = enabled
	s.wakeRelaysLocked()
	s.mu.Unlock()
	if !enabled {
		s.relayTransport.CloseIdleConnections()
	}
}

type AssetPolicy struct {
	Order            AssetOrder
	OfficialOnly     bool
	FailedRoute      AssetRoute
	SHA256           string
	AfterBodyFailure bool
	FailedSource     string
	// OnSwitch runs synchronously before a subsequent route is tried.
	OnSwitch func()
}

func (s *Service) availableRelayHosts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.relayEnabled {
		return nil
	}
	now := time.Now()
	var hosts []string
	for _, source := range RelaySources() {
		state := s.relays[source.ID]
		if !state.disabled && !now.Before(state.status.CoolingUntil) && !now.Before(s.relays[source.Group].cooling) {
			hosts = append(hosts, source.Host)
		}
	}
	return hosts
}

func (s *Service) doRelays(req *http.Request) (res *http.Response, sourceID string, err error) {
	// Each compiled endpoint is attempted at most once, under the caller context.
	// Try idle operators first; queue only if every eligible operator is busy.
	sources := RelaySources()
	s.mu.Lock()
	slices.SortStableFunc(sources, func(a, b RelaySource) int { return s.relays[a.ID].priority - s.relays[b.ID].priority })
	preferred := s.relayPreferred
	if !slices.Equal(sources, RelaySources()) {
		preferred = emptyString
	}
	s.mu.Unlock()
	// Only prepare enabled services once this eligible download reaches
	// the relay group. Never look up disabled endpoints on the desktop tick.
	if !s.ProxyEnabled() && s.dns.maintained() {
		for _, host := range s.availableRelayHosts() {
			if len(s.dns.cached(host)) == emptyCount {
				s.queryDNS(host, req.Context().Value(setupKey{}).(*assetSetup))
			}
		}
	}
	for i, source := range sources {
		if source.ID == preferred {
			sources = append([]RelaySource{source}, append(sources[:i], sources[i+indexStep:]...)...)
			break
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
			group := s.relays[source.Group]
			skip := state.disabled || time.Now().Before(state.status.CoolingUntil) || time.Now().Before(group.cooling)
			enabled := s.relayEnabled
			s.mu.Unlock()
			if !enabled {
				return nil, lastSource, errors.New(errMsgAttachmentFallbackDisabled)
			}
			if skip {
				continue
			}
			res, requestErr := s.requestRelay(req, source, false, false)
			if errors.Is(requestErr, errRelayBusy) {
				pending = append(pending, source)
				continue
			}
			lastSource, err = source.ID, requestErr
			if IsProxyFailure(err) {
				return nil, lastSource, err
			}
			if err != nil {
				continue
			}
			// Relay eligibility already requires a trusted full SHA-256.
			if res.StatusCode == http.StatusOK && req.Header.Get(headerRange) != emptyString {
				if err := res.Body.Close(); err != nil {
					return nil, source.ID, err
				}
				err = ErrNoRange
				continue
			}
			if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusPartialContent {
				return res, source.ID, nil
			}
			// A missing resource only rejects this endpoint. Limits and access denials
			// stop all aliases of that operator, while independent operators remain usable.
			if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests || (&StatusError{Status: res.StatusCode}).Retryable() {
				err = errors.Join(&StatusError{Status: res.StatusCode}, res.Body.Close())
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

func (s *Service) requestRelay(req *http.Request, source RelaySource, probe, wait bool) (*http.Response, error) {
	state := s.relays[source.ID]
	if wait {
		select {
		case state.slot <- struct{}{}:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	} else {
		select {
		case state.slot <- struct{}{}:
		default:
			return nil, errRelayBusy
		}
	}
	var once sync.Once
	release := func() { once.Do(func() { <-state.slot; s.mu.Lock(); s.wakeRelaysLocked(); s.mu.Unlock() }) }
	s.mu.Lock()
	group := s.relays[source.Group]
	blocked := (!probe && (!s.relayEnabled || state.disabled)) || time.Now().Before(group.cooling) || (!probe && time.Now().Before(state.status.CoolingUntil))
	s.mu.Unlock()
	if blocked {
		release()
		return nil, errors.New(errMsgAttachmentFallbackDisabledOrCoolingDown)
	}
	u, err := url.Parse(httpsPrefix + source.Host + slash + req.URL.String())
	if err != nil || validateRelayURL(u) != nil {
		release()
		return nil, errors.New(errMsgInvalidAttachmentRelayURL)
	}
	ctx, cancel := context.WithCancel(req.Context())
	if probe {
		timer := time.AfterFunc(requestSeconds*time.Second, cancel)
		defer timer.Stop()
	}
	proxyReq, err := http.NewRequestWithContext(ctx, req.Method, u.String(), nil)
	if err != nil {
		cancel()
		release()
		return nil, err
	}
	for _, name := range []string{headerRange, headerIfRange} {
		if value := req.Header.Get(name); value != emptyString {
			proxyReq.Header.Set(name, value)
		}
	}
	proxyReq.Header.Set(headerAcceptEncoding, identityEncoding)
	proxyReq.Header.Set(headerUserAgent, userAgent)
	start := time.Now()
	client := *s.relayClient
	if p := s.proxyExit(); p != nil {
		client.Transport = p.relay
	}
	client.Transport = budgetTransport{&s.budget, client.Transport}
	if setup, ok := req.Context().Value(setupKey{}).(*assetSetup); ok {
		setup.attempting()
	}
	res, err := client.Do(proxyReq)
	if IsProxyFailure(err) {
		cancel()
		release()
		return nil, safeError(err)
	}
	if err != nil && req.Context().Err() == nil && ctx.Err() != nil {
		err = context.DeadlineExceeded
	}
	o := Observation{Host: source.Host, Route: sourceThirdParty, Duration: time.Since(start)}
	s.mu.Lock()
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
		o.Status = res.StatusCode
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable {
			group.cooling = retryAfter(res.Header.Get(headerRetryAfter))
		} else if (&StatusError{Status: res.StatusCode}).Retryable() {
			state.status.CoolingUntil = time.Now().Add(time.Minute)
		}
	}
	s.mu.Unlock()
	if err != nil {
		cancel()
		release()
		o.Error = codeRequestFailed
		s.record(o)
		return nil, fmt.Errorf(errMsgAttachmentFallbackFailed, source.ID, safeError(err))
	}
	s.record(o)
	res.Body = &relayBody{ReadCloser: res.Body, done: func() { cancel(); release() }, complete: func() {
		if probe || (res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent) {
			return
		}
		s.mu.Lock()
		s.relayPreferred = source.ID
		s.mu.Unlock()
	}}
	return res, nil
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
	for _, source := range RelaySources() {
		if source.ID == id {
			ctx, cancel := context.WithTimeout(ctx, relayProbeSeconds*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
			if err != nil {
				return err
			}
			req.Header.Set(headerRange, probeRange)
			res, err := s.requestRelay(req, source, true, true)
			if IsProxyFailure(err) {
				return err
			}
			if err == nil {
				if res.StatusCode != http.StatusPartialContent || res.Header.Get(headerContentRange) != probeContentRange {
					err = errors.New(errMsgRelayRangeCheckFailed)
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
			state := s.relays[id]
			state.status.RangeReadable = err == nil
			if err != nil {
				state.status.Error = codeProbeFailed
			}
			s.mu.Unlock()
			return err
		}
	}
	return errors.New(errMsgUnknownAttachmentFallback)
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
	RelayCount           = 4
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
