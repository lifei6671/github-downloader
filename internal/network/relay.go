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

type relayState struct {
	*relayGroup
	disabled    bool
	status      RelayStatus
	marketUntil time.Time
	choice      RelayChoice
	health      relayHealth
}

func DefaultRelays() []RelayChoice {
	result := make([]RelayChoice, emptyCount, len(RelaySources()))
	for _, src := range RelaySources() {
		result = append(result, RelayChoice{ID: src.ID, Enabled: true})
	}
	return result
}

func (s *Service) relayAllowedLocked(state *relayState, probe bool) bool {
	if id := state.status.ID; id != emptyString && s.relays[id] != state {
		return false
	}
	if probe && !IsBuiltinRelay(state.status.ID) {
		now := time.Now()
		if state.status.ID == emptyString {
			// Draft probes have no saved ID to invalidate on regrouping.
			// Check the shared mapping again after queuing and before dialing.
			s.budget.mu.Lock()
			current := s.budget.operators[state.status.Host]
			s.budget.mu.Unlock()
			if current != state.status.Group {
				return false
			}
			// An explicit draft keeps its own authorization even at a
			// reviewed address, but not an exemption from its cooldown.
			for _, saved := range s.relays {
				if saved.status.Endpoint == state.status.Endpoint && (!saved.health.probeable() || now.Before(saved.status.CoolingUntil)) {
					return false
				}
			}
		}
		return state.health.probeable() && !now.Before(state.status.CoolingUntil) && !now.Before(s.draftCooldown[state.status.Endpoint]) && !now.Before(state.until()) && !state.isolated()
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
		if until := state.until(); until.After(item.CoolingUntil) {
			item.CoolingUntil = until
		}
		result = append(result, item)
	}
	return result
}

func (s *Service) initRelay() {
	s.SetRelayChoices(DefaultRelays())
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = s.dial
	t.DialTLSContext = nil
	t.IdleConnTimeout = assetIdleTimeout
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

type AssetPolicy struct {
	TaskID           string
	Size, Offset     int64
	Round            *RelayRound
	SaveRound        func(RelayRound) error
	ManualRetry      bool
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
	return state != nil && !state.disabled && !now.Before(state.status.CoolingUntil) && !now.Before(state.until()) && (state.choice.ExpiresAt.IsZero() || now.Before(state.choice.ExpiresAt)) && !state.isolated()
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
	if len(order) < len(builtins) {
		return order
	}
	for i, src := range builtins {
		if src.ID != order[i] {
			return order
		}
	}
	for _, id := range order[len(builtins):] {
		if !IsExtensionRelay(id) {
			return order
		}
	}
	if i := slices.Index(order, s.relayPreferred); i > firstIndex {
		copy(order[indexStep:], order[:i])
		order[firstIndex] = s.relayPreferred
	}
	return order
}

func (s *Service) doRelays(req *http.Request, stage *relayStage, sources []RelaySource) (res *http.Response, sourceID string, err error) {
	setup := req.Context().Value(setupKey{}).(*assetSetup)
	firstRoute := !setup.attempted
	policy := stage.policy
	lastSource := sourceOfficial
	for len(sources) > emptyCount {
		wake := s.budget.waiter()
		var pending []RelaySource
		for _, source := range sources {
			if req.Context().Err() != nil {
				return nil, lastSource, req.Context().Err()
			}
			s.mu.Lock()
			state := s.relays[source.ID]
			reason := state.exclusion(policy.requirements(stage.resume), time.Now())
			enabled := s.relayEnabled
			s.mu.Unlock()
			if !enabled || reason != emptyString {
				if !enabled {
					reason = excludeUnavailable
				}
				policy.Round.exclude(reason)
				continue
			}
			dnsAvailable := !setup.dnsExhausted()
			if !dnsAvailable && !s.ProxyEnabled() && len(s.dns.cached(source.Host)) == emptyCount && (source.Endpoint.Host != emptyString || len(s.candidates(source.Host)) == emptyCount) {
				policy.Round.exclude(excludeBudget)
				continue
			}
			stage.active = nil
			res, version, requestErr := s.requestRelay(req, source, state, false, policy.ValidatorSource)
			attempt := stage.active
			sent := res != nil || attempt != nil && attempt.sent.Load()
			if sent && policy.Round.FirstSend == emptyString {
				policy.Round.FirstSend = source.ID
			}
			if stage.persistErr != nil {
				attempt.finish(RelayNeutral)
				return nil, source.ID, stage.persistErr
			}
			if errors.Is(requestErr, errNoAvailableRelay) || errors.Is(requestErr, errRelayLimit) {
				policy.Round.exclude(excludeUnavailable)
				attempt.finish(RelayNeutral)
				continue
			}
			if errors.Is(requestErr, errRelayBusy) {
				policy.Round.exclude(excludeBusy)
				pending = append(pending, source)
				continue
			}
			lastSource, err = source.ID, requestErr
			if IsProxyFailure(err) {
				attempt.finish(RelayNeutral)
				return nil, lastSource, err
			}
			exhaustedDNS := err != nil && dnsAvailable && setup.dnsExhausted()
			if stage.rotating || err == nil {
				s.rotationResult(stage, attempt, sent, err)
			} else if firstRoute && stage.starts == singleItem && (exhaustedDNS || req.Context().Err() != nil) {
				// A cached alternative can still start with no DNS time left.
				// Settle only after the whole block has had its chance.
				defer s.rotationResult(stage, attempt, sent, err)
			}
			if err != nil {
				if req.Context().Err() != nil || errors.Is(err, ErrBudget) || errors.Is(err, context.DeadlineExceeded) && stage.queue <= noDelay || exhaustedDNS {
					attempt.finish(RelayNeutral)
				} else {
					attempt.finish(RelayInterrupted)
				}
				RouteFallback(req.Context(), err)
				continue
			}
			// Relay eligibility already requires a trusted full SHA-256.
			if res.StatusCode == http.StatusOK && req.Header.Get(headerRange) != emptyString {
				attempt.finish(RelayNeutral)
				if err := res.Body.Close(); err != nil {
					return nil, source.ID, err
				}
				err = ErrNoRange
				RouteFallback(req.Context(), err)
				continue
			}
			if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusPartialContent {
				setup.relayExit = version
				if attempt != nil {
					res.Body = &assetBody{cancelBody: &cancelBody{ReadCloser: res.Body, cancel: func() {}}, attempt: attempt}
				}
				return res, source.ID, nil
			}
			redirect := IsExtensionRelay(source.ID) && relayRedirect(res, req)
			if redirect {
				attempt.finish(relayUnsupported)
			} else {
				attempt.finish(RelayNeutral)
			}
			// Access denials, throttling and ambiguous redirects remain terminal.
			if res.Header.Get(headerRetryAfter) == emptyString && (redirect || res.StatusCode == http.StatusRequestEntityTooLarge || res.StatusCode == http.StatusNotFound || (&StatusError{Status: res.StatusCode}).Retryable()) {
				err = errors.Join(&StatusError{Status: res.StatusCode}, res.Body.Close())
				if res.StatusCode == http.StatusRequestEntityTooLarge {
					if saveErr := stage.rejectSize(source); saveErr != nil {
						return nil, source.ID, saveErr
					}
				}
				RouteFallback(req.Context(), err)
				continue
			}
			return res, source.ID, nil
		}
		if len(pending) == emptyCount {
			break
		}
		resume := pauseAssetSetup(req.Context())
		wait, done := stage.waitContext(req.Context())
		select {
		case <-wake:
		case <-wait.Done():
			done()
			resume()
			return nil, lastSource, wait.Err()
		}
		done()
		resume()
		sources = pending
	}
	if err == nil {
		err = errNoAvailableRelay
	}
	return nil, lastSource, err
}

var errRelayBusy = errors.New(errMsgAttachmentFallbackBusy)
var errNoAvailableRelay = errors.New(errMsgNoAvailableAttachmentFallback)

type customRelayHostKey struct{}
type relayIdentityKey struct{}

func (s *Service) requestRelay(req *http.Request, source RelaySource, state *relayState, probe bool, validatorSource string) (*http.Response, uint64, error) {
	var version uint64
	reservation := &operatorReservation{group: state.relayGroup, wait: probe}
	release := sync.OnceFunc(func() {
		if reservation.held {
			state.release()
		}
	})
	// A queued request may outlive a configuration change.
	s.mu.Lock()
	allowed := s.relayAllowedLocked(state, probe) && (state.status.ID == emptyString || state.status.RelaySource == source)
	s.mu.Unlock()
	if !allowed {
		release()
		return nil, version, errNoAvailableRelay
	}
	target := httpsPrefix + source.Host + slash + req.URL.String()
	custom := source.Endpoint.Host != emptyString
	parent := context.WithValue(req.Context(), reservationKey{}, reservation)
	parent = context.WithValue(parent, relayIdentityKey{}, source.ID)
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
	if IsExtensionRelay(source.ID) {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	} else if custom || market {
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
	client.Transport = budgetTransport{s.budget, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return s.openRoute(r, state, probe, func(r *http.Request, p *proxyExit, current uint64) (response *http.Response, sendErr error) {
			version = current
			stage, _ := r.Context().Value(relayStageKey{}).(*relayStage)
			var remaining int64
			if stage != nil {
				remaining = stage.policy.Size - stage.policy.Offset
			} else if req.URL.String() == probeURL {
				remaining = probeReadLimit
			}
			usage, err := s.budget.reserveUsage(r.Context(), source, remaining, time.Now())
			if err != nil {
				return nil, err
			}
			if usage != nil {
				r = usage.trace(r)
				defer func() {
					if response == nil {
						sendErr = errors.Join(sendErr, usage.Close())
						return
					}
					usage.sent.Store(true)
					usage.ReadCloser = response.Body
					usage.length = response.ContentLength
					response.Body = usage
				}()
			}
			if stage != nil {
				if stage.active != nil {
					if stage.active.sent.Load() && stage.policy.Round.FirstSend == emptyString {
						stage.policy.Round.FirstSend = stage.active.src.ID
					}
					stage.active.finish(RelayNeutral)
				}
				attempt, err := s.startAttempt(stage, source, state, current)
				if err != nil {
					return nil, err
				}
				stage.active = attempt
				if err = r.Context().Err(); err != nil {
					return nil, err
				}
				if err = stage.charge(source); err != nil {
					return nil, err
				}
				stage.starts++
				attempt.sample.at = time.Now()
				r = r.WithContext(httptrace.WithClientTrace(r.Context(), &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) {
					if info.Err == nil {
						attempt.sent.Store(true)
					}
				}}))
			}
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
	if IsProxyFailure(err) || errors.Is(err, errNoAvailableRelay) || errors.Is(err, errRelayBusy) || errors.Is(err, errRelayLimit) {
		cancel()
		release()
		return nil, version, safeError(err)
	}
	if err != nil && req.Context().Err() == nil && ctx.Err() != nil {
		err = context.DeadlineExceeded
	}
	o := Observation{RelayID: source.ID, Host: source.Host, Route: sourceThirdParty, Duration: time.Since(start)}
	s.mu.Lock()
	if err == nil {
		o.Status = res.StatusCode
		now := time.Now()
		until := retryAfterTime(res.Header.Get(headerRetryAfter), now)
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable && !(market && !until.IsZero()) {
			if minimum := now.Add(time.Minute); minimum.After(until) {
				until = minimum
			}
		}
		if res.StatusCode >= http.StatusBadRequest && until.After(now) {
			state.deferHost(source.Host, until)
		}
	}
	if !market && version == s.exitVersion {
		state.status.CheckedAt = time.Now()
		state.status.RangeReadable = false
		state.status.Error = emptyString
		state.status.Status = noHTTPStatus
		if err != nil {
			state.status.Error = codeRequestFailed
			if req.Context().Err() == nil && req.Context().Value(relayStageKey{}) == nil {
				state.status.CoolingUntil = time.Now().Add(time.Minute)
				state.health.settled = state.health.next
			}
		} else {
			state.status.Status = res.StatusCode
			if res.StatusCode != http.StatusServiceUnavailable && (&StatusError{Status: res.StatusCode}).Retryable() {
				state.status.CoolingUntil = time.Now().Add(time.Minute)
				state.health.settled = state.health.next
			}
		}
		if state.status.ID == emptyString && !state.status.CoolingUntil.IsZero() {
			if s.draftCooldown == nil {
				s.draftCooldown = make(map[RelayEndpoint]time.Time)
			}
			for ep, until := range s.draftCooldown {
				if !time.Now().Before(until) {
					delete(s.draftCooldown, ep)
				}
			}
			s.draftCooldown[state.status.Endpoint] = state.status.CoolingUntil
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
	res.Body = &relayBody{ReadCloser: res.Body, done: func() { cancel(); release() }}
	return res, version, nil
}

// ProbeRelay is an explicit small Range check, not a full-file integrity claim.
// It uses the same endpoint, TLS, concurrency and cooldown policy as downloads.
func (s *Service) ProbeRelay(ctx context.Context, id string) error {
	return s.probeChoice(ctx, id, false)
}

func (s *Service) ProbeEnabledRelay(ctx context.Context, id string) error {
	return s.probeChoice(ctx, id, true)
}

func (s *Service) probeChoice(ctx context.Context, id string, batch bool) error {
	s.mu.Lock()
	var state *relayState
	if id == BuiltinRelayID && s.relayEnabled {
		for _, candidate := range s.relayOrder {
			item := s.relays[candidate]
			if _, blocked := item.conflict(); !blocked && IsBuiltinRelay(candidate) && item.available(time.Now()) && item.fits(probeAssetBytes) && item.health.probeable() && len(item.slot) == emptyCount {
				state = item
				break
			}
		}
	} else if IsCustomRelay(id) {
		state = s.relays[id]
		if state == nil || !state.health.probeable() || batch && (!s.relayEnabled || !state.available(time.Now())) {
			state = nil
		}
	}
	if state == nil {
		s.mu.Unlock()
		return errors.New(errMsgUnknownAttachmentFallback)
	}
	src := state.status.RelaySource
	s.mu.Unlock()
	return s.probeRelay(ctx, src, state, !batch && IsCustomRelay(id))
}

const probeAssetBytes = 1959950

// ProbeRelayDraft shares the operator limit but never enters the saved list.
func (s *Service) ProbeRelayDraft(ctx context.Context, ep RelayEndpoint) error {
	if IsFixedRelayEndpoint(ep) {
		return ErrDuplicateRelay
	}
	if !ep.valid() {
		return ErrRelayAddress
	}
	src := (RelayChoice{ID: customRelayPrefix, Endpoint: ep}).Source()
	src.ID = emptyString
	s.mu.Lock()
	for _, saved := range s.relays {
		if saved.status.Endpoint == ep && IsCustomRelay(saved.status.ID) {
			source := saved.status.RelaySource
			s.mu.Unlock()
			return s.probeRelay(ctx, source, saved, true)
		}
	}
	s.budget.mu.Lock()
	if group := s.budget.operators[src.Host]; group != emptyString {
		src.Group = group
	}
	// Register even a previously unknown host so a later alias merge
	// drains this probe's reservation before allowing another request.
	state := &relayState{relayGroup: s.budget.bindGroupLocked(src), status: RelayStatus{RelaySource: src}}
	s.budget.mu.Unlock()
	s.mu.Unlock()
	return s.probeRelay(ctx, src, state, true)
}

var ErrRelayRange = errors.New(errMsgRelayRangeCheckFailed)

func (s *Service) probeRelay(ctx context.Context, source RelaySource, state *relayState, explicitCustom bool) error {
	ctx, cancel := context.WithTimeout(ctx, relayProbeSeconds*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set(headerRange, probeRange)
	res, version, err := s.requestRelay(req, source, state, explicitCustom, emptyString)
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
	once sync.Once
	done func()
}

func (b *relayBody) Close() error { err := b.ReadCloser.Close(); b.once.Do(b.done); return err }

const (
	downloadIndex        = 3
	minDownloadParts     = 6
	probeByteCount       = 16384
	probeReadLimit       = 16385
	relayIdleConnections = 4
	assetIdleTimeout     = 60 * time.Second
	relayIdlePerHost     = 1
	relayProbeSeconds    = 20
	relayRedirectLimit   = 3
	releasesIndex        = 2
)
