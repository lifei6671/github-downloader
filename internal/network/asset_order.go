package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	assetRequestTimeout      = 12 * time.Second
	assetSetupTimeoutMessage = "asset connection budget exhausted"
)

var errAssetSetupTimeout = errors.New(assetSetupTimeoutMessage)

// AssetOrder controls attachments and digest-bound marketplace files.
// Diagnostics and relay host resolution use their own routing rules.
type AssetRoute string

const (
	OfficialProxy AssetRoute = "official-proxy"
	PreferredIP   AssetRoute = "preferred-ip"
	SystemDNS     AssetRoute = "system-dns"
	ThirdParty    AssetRoute = "third-party"
)

type AssetOrder [assetRouteCount]AssetRoute

func DefaultAssetOrder() AssetOrder { return AssetOrder{ThirdParty, PreferredIP, SystemDNS} }

// ProxyRoutes keeps the first official position without changing saved preferences.
func (order AssetOrder) ProxyRoutes() []AssetRoute {
	if order[firstIndex] == ThirdParty {
		return []AssetRoute{ThirdParty, OfficialProxy}
	}
	return []AssetRoute{OfficialProxy, ThirdParty}
}

func (order AssetOrder) Valid() bool {
	return slices.Contains(order[:], PreferredIP) && slices.Contains(order[:], SystemDNS) && slices.Contains(order[:], ThirdParty)
}
func (s *Service) AssetOrder() AssetOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.assetOrder
}
func (s *Service) SetAssetOrder(order AssetOrder) {
	if !order.Valid() {
		return
	}
	s.mu.Lock()
	s.assetOrder = order
	s.mu.Unlock()
}

type assetRouteKey struct{}

type setupKey struct{}

// net/http may finish an outstanding dial after RoundTrip returns.
// Synchronize the shared clock with those dial callbacks.
type assetSetup struct {
	manualRetry bool
	mu          sync.Mutex
	dnsLeft     time.Duration
	resumeDNS   func()
	queries     map[string]*dnsQuery
	failedDials map[string]bool
	timer       *time.Timer
	deadline    time.Time
	retried     bool
	attempted   bool
	viaProxy    bool
	relayExit   uint64
	onSwitch    func()
}

// ErrNoRange signals that a resume request received a whole file instead.
var ErrNoRange = errors.New(errMsgResumeUnsupported)

func (a *assetSetup) attempting() {
	if a.attempted && a.onSwitch != nil {
		a.onSwitch()
	}
	a.attempted = true
}

// Only skip whole responses if the checkpoint has an independent identity.
// A changed If-Range validator without a digest requires a fresh generation.
func skipWholeFile(req *http.Request, res *http.Response, digest string) bool {
	if res.StatusCode != http.StatusOK || req.Header.Get(headerRange) == emptyString {
		return false
	}
	tag := req.Header.Get(headerIfRange)
	sum, err := hex.DecodeString(digest)
	return err == nil && len(sum) == sha256.Size || strings.HasPrefix(tag, quote) && tag == res.Header.Get(headerETag)
}

func pauseAssetSetup(ctx context.Context) func() {
	setup, _ := ctx.Value(setupKey{}).(*assetSetup)
	if setup == nil {
		return func() {}
	}
	setup.mu.Lock()
	defer setup.mu.Unlock()
	resume := setup.pauseLocked()
	return func() {
		setup.mu.Lock()
		defer setup.mu.Unlock()
		resume()
	}
}

// The caller holds mu both when pausing and when resuming the timer.
func (a *assetSetup) pauseLocked() func() {
	if a.timer == nil || !a.timer.Stop() {
		return func() {}
	}
	left := time.Until(a.deadline)
	return func() {
		if a.timer == nil {
			return
		}
		a.deadline = time.Now().Add(left)
		a.timer.Reset(left)
	}
}

// A detached dial can outlive RoundTrip. Settle its DNS wait before another
// route uses the shared clock, even if its waiter hasn't run its defer yet.
func (a *assetSetup) finishDNS() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.resumeDNS != nil {
		a.resumeDNS()
	}
}

// A candidate timeout only rules out this address for the current asset open.
// A successful connection can still be reused for redirects and HTTP retries.
func (a *assetSetup) dialFailed(host, ip string) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.failedDials[host+slash+ip]
}

func (a *assetSetup) dialContext(ctx context.Context, more bool) (context.Context, context.CancelFunc) {
	if a == nil || !more {
		return ctx, func() {}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return context.WithTimeout(ctx, time.Until(a.deadline)/connectionBudgetDivisor)
}

// Route order applies to the original URL. A redirect to a different
// host may need system DNS even when the entry requires a mapped IP.
type assetPath struct {
	route        AssetRoute
	entryHost    string
	remaining    []AssetRoute
	relayOrder   []string
	relayNeeds   relayRequirements
	failedSource string
	marketDials  *sync.Map
}

// An explicit HTTP retry on the same path still follows the service policy.
func (p assetPath) marketAddressAvailable(ip string) bool {
	if p.marketDials == nil {
		return true
	}
	route, tried := p.marketDials.Load(ip)
	return !tried || route == p.route
}

func (s *Service) readyRelay(path assetPath) bool {
	if len(path.relayOrder) == emptyCount || !slices.Contains(path.remaining, ThirdParty) {
		return false
	}
	s.mu.Lock()
	sources := s.eligibleRelaysLocked(path.relayOrder, path.failedSource, path.relayNeeds, nil)
	s.mu.Unlock()
	for _, source := range sources {
		if len(s.dns.cached(source.Host)) != emptyCount {
			return true
		}
	}
	return false
}

func (p assetPath) routeFor(host string) AssetRoute {
	if strings.EqualFold(host, p.entryHost) {
		return p.route
	}
	return emptyString
}

// AssetResponseRoute reports the official path used before a stream error.
// Source IDs used by the download history remain unchanged.
func AssetResponseRoute(res *http.Response) AssetRoute {
	if res.Request == nil {
		return emptyString
	}
	ctx := res.Request.Context()
	path, ok := ctx.Value(assetRouteKey{}).(assetPath)
	if ok {
		if setup, _ := ctx.Value(setupKey{}).(*assetSetup); setup != nil && setup.viaProxy {
			return OfficialProxy
		}
	}
	return path.route
}

// BodyFailed keeps stream failures on the exit that produced the response.
func (p *AssetPolicy) BodyFailed(res *http.Response, source string) {
	FinishAsset(res, RelayInterrupted)
	p.AfterBodyFailure = true
	p.FailedSource = source
	p.FailedRoute = AssetResponseRoute(res)
	if res.Request != nil {
		if setup, _ := res.Request.Context().Value(setupKey{}).(*assetSetup); setup != nil {
			p.failedExit = setup.relayExit
		}
	}
}

func relayEligible(req *http.Request, digest string) bool {
	for name := range req.Header {
		if strings.EqualFold(name, headerAuthorization) || strings.EqualFold(name, headerCookie) || strings.EqualFold(name, headerProxyAuthorization) {
			return false
		}
	}
	sum, err := hex.DecodeString(digest)
	return err == nil && len(sum) == sha256.Size && validateOriginalAsset(req.URL) == nil
}

func (s *Service) hasEnabledRelay() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.relayEnabled {
		for _, relay := range s.relays {
			if !relay.disabled {
				return true
			}
		}
	}
	return false
}

// DoAsset runs one ordered pass. Only the original public URL can cross the
// trust boundary. Redirect URLs never become the input for another path.
func (s *Service) DoAsset(req *http.Request, policy AssetPolicy) (*http.Response, string, error) {
	if err := validateRequest(req); err != nil {
		return nil, sourceOfficial, err
	}
	ctx, abort := context.WithCancelCause(req.Context())
	cancel := func() { abort(nil) }
	setup := &assetSetup{
		dnsLeft: resolverTimeout, queries: make(map[string]*dnsQuery), failedDials: make(map[string]bool),
		deadline: time.Now().Add(assetRequestTimeout), timer: time.AfterFunc(assetRequestTimeout, func() { abort(errAssetSetupTimeout) }),
		onSwitch: policy.OnSwitch, manualRetry: policy.ManualRetry && !policy.AfterBodyFailure,
	}
	res, source, err := s.doAsset(req.WithContext(context.WithValue(ctx, setupKey{}, setup)), policy)
	setup.mu.Lock()
	stopped := setup.timer.Stop()
	setup.timer = nil
	setup.mu.Unlock()
	if err != nil || !stopped || ctx.Err() != nil {
		var closeErr error
		if res != nil {
			closeErr = res.Body.Close()
			FinishAsset(res, RelayNeutral)
		}
		if req.Context().Err() != nil {
			err = req.Context().Err()
		} else if !stopped {
			err = context.DeadlineExceeded
		}
		cancel()
		if closeErr != nil {
			err = errors.Join(err, closeErr)
		}
		return nil, source, err
	}
	if body, ok := res.Body.(*assetBody); ok {
		old := body.cancel
		body.cancel = func() { old(); cancel() }
	} else {
		res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
	}
	return res, source, nil
}

func (s *Service) doAsset(req *http.Request, policy AssetPolicy) (*http.Response, string, error) {
	setup := req.Context().Value(setupKey{}).(*assetSetup)
	setup.attempted = policy.AfterBodyFailure
	officialReq := req
	if policy.ValidatorSource != emptyString && policy.ValidatorSource != sourceOfficial {
		officialReq = req.Clone(req.Context())
		officialReq.Header.Del(headerIfRange)
	}
	order := policy.Order
	if !order.Valid() {
		order = s.AssetOrder()
	}
	eligible := !policy.OfficialOnly && s.hasEnabledRelay() && relayEligible(req, policy.SHA256)
	if eligible && policy.RelayOrder == nil {
		policy.RelayOrder = s.RelayOrder()
	}
	// Keep the direct order until a slot is acquired. A proxy, when used,
	// consumes both official positions in a single attempt.
	routes := order[:]
	officialExhausted := false
	if policy.AfterBodyFailure {
		failed := policy.FailedRoute
		if IsRelay(policy.FailedSource) {
			// Resume at the same group, skipping the failed endpoint.
			i := slices.Index(routes, ThirdParty)
			officialExhausted = i > firstIndex && s.ProxyEnabled()
			routes = routes[i:]
		} else if failed == OfficialProxy {
			// Never replay an earlier relay. Without a later eligible relay,
			// retry the official group with its full direct order if the proxy is disabled.
			if order[firstIndex] == ThirdParty {
				routes = routes[indexStep:]
			} else if eligible && s.ProxyEnabled() {
				routes = []AssetRoute{ThirdParty}
			}
		} else if i := slices.Index(routes, failed); i >= firstIndex {
			// An empty tail retries the last official route without wrapping.
			routes = routes[i+indexStep:]
		} else if failed == emptyString && eligible {
			// Callers without per-route information already exhausted official paths.
			routes = []AssetRoute{ThirdParty}
		}
	}
	var lastErr error
	source := sourceOfficial
	for i, route := range routes {
		if err := req.Context().Err(); err != nil {
			return nil, source, err
		}
		if route == ThirdParty {
			if !eligible {
				continue
			}
			res, id, err := s.openRelays(req, policy, !officialExhausted && i+indexStep < len(routes))
			var saveErr *roundSaveError
			if IsProxyFailure(err) || errors.As(err, &saveErr) {
				return nil, id, err
			}
			if err == nil {
				return res, id, nil
			}
			// A skipped relay group has no response to supersede the last route.
			if errors.Is(err, errNoAvailableRelay) && (lastErr != nil || policy.AfterBodyFailure && !IsRelay(policy.FailedSource)) {
				continue
			}
			RouteFallback(req.Context(), err)
			source, lastErr = id, err
			continue
		}
		if officialExhausted || route == PreferredIP && !s.ProxyEnabled() && len(s.candidates(req.URL.Hostname())) == emptyCount {
			continue
		}
		source = sourceOfficial
		path := assetPath{route: route, entryHost: req.URL.Hostname(), remaining: routes[i+indexStep:]}
		if eligible {
			path.relayOrder, path.failedSource = policy.RelayOrder, policy.FailedSource
			path.relayNeeds = policy.requirements(req.Header.Get(headerRange) != emptyString)
		}
		attempt := officialReq.WithContext(context.WithValue(req.Context(), assetRouteKey{}, path))
		setup.attempting()
		res, err := s.do(attempt, nil)
		officialExhausted = setup.viaProxy
		if errors.Is(err, ErrBudget) || IsProxyFailure(err) {
			return nil, source, err
		}
		if err != nil {
			// A DNS answer that only repeated an already failed IP made no
			// new connection. Keep the actual handshake failure.
			if errors.Is(err, errNoUsableDNSCandidates) && TLSReason(lastErr) != emptyString {
				continue
			}
			RouteFallback(req.Context(), err)
			lastErr = err
			continue
		}
		if skipWholeFile(req, res, policy.SHA256) {
			if err := res.Body.Close(); err != nil {
				return nil, source, err
			}
			RouteFallback(req.Context(), ErrNoRange)
			lastErr = ErrNoRange
			continue
		}
		status := &StatusError{Status: res.StatusCode, RetryAfter: res.Header.Get(headerRetryAfter)}
		if !status.Retryable() || status.RetryAfter != emptyString {
			return res, source, nil
		}
		if closeErr := res.Body.Close(); closeErr != nil {
			return nil, source, errors.Join(status, closeErr)
		}
		// Both official routes address the same service. Its 5xx retry has
		// already run in do, but a later eligible relay may still be usable.
		officialExhausted = true
		RouteFallback(req.Context(), status)
		lastErr = status
	}
	if lastErr == nil {
		// No usable subsequent path (e.g. relay disabled or no mapped address).
		// Let the engine's bounded retry resume on the same official path.
		if l := logFor(req.Context()); l != nil && policy.AfterBodyFailure {
			l.retry, l.next = l.next, emptyString
		}
		path := assetPath{route: policy.FailedRoute, entryHost: req.URL.Hostname()}
		res, err := s.do(officialReq.WithContext(context.WithValue(req.Context(), assetRouteKey{}, path)), nil)
		if err == nil && skipWholeFile(req, res, policy.SHA256) {
			return nil, sourceOfficial, errors.Join(ErrNoRange, res.Body.Close())
		}
		return res, sourceOfficial, err
	}
	return nil, source, lastErr
}

const (
	connectionBudgetDivisor  = 2
	assetRouteCount          = 3
	errMsgResumeUnsupported  = "download route does not support resuming"
	headerProxyAuthorization = "Proxy-Authorization"
	quote                    = `"`
)
