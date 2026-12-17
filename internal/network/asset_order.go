package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

const assetRequestTimeout = 12 * time.Second

// AssetOrder is only used for downloads. Metadata, diagnostics and relay
// host resolution have their own routing and trust rules.
type AssetRoute string

const (
	PreferredIP AssetRoute = "preferred-ip"
	SystemDNS   AssetRoute = "system-dns"
	ThirdParty  AssetRoute = "third-party"
)

type AssetOrder [assetRouteCount]AssetRoute

func DefaultAssetOrder() AssetOrder { return AssetOrder{PreferredIP, SystemDNS, ThirdParty} }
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

// One ordered pass has one header deadline. Only the serial request path
// changes it; the timer callback just cancels the context.
type assetSetup struct {
	timer     *time.Timer
	deadline  time.Time
	retried   bool
	attempted bool
	onSwitch  func()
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
	if setup == nil || !setup.timer.Stop() {
		return func() {}
	}
	left := time.Until(setup.deadline)
	return func() {
		setup.deadline = time.Now().Add(left)
		setup.timer.Reset(left)
	}
}

// Route order applies to the original URL. A redirect to a different
// host may need system DNS even when the entry requires a mapped IP.
type assetPath struct {
	route     AssetRoute
	entryHost string
}

func (p assetPath) routeFor(host string) AssetRoute {
	if strings.EqualFold(host, p.entryHost) {
		return p.route
	}
	return emptyString
}

// AssetResponseRoute distinguishes the two official paths on stream errors.
// Source IDs used by the download history remain unchanged.
func AssetResponseRoute(res *http.Response) AssetRoute {
	if res.Request == nil {
		return emptyString
	}
	path, _ := res.Request.Context().Value(assetRouteKey{}).(assetPath)
	return path.route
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
	ctx, cancel := context.WithCancel(req.Context())
	setup := &assetSetup{deadline: time.Now().Add(assetRequestTimeout), timer: time.AfterFunc(assetRequestTimeout, cancel), onSwitch: policy.OnSwitch}
	res, source, err := s.doAsset(req.WithContext(context.WithValue(ctx, setupKey{}, setup)), policy)
	stopped := setup.timer.Stop()
	if err != nil || !stopped || ctx.Err() != nil {
		var closeErr error
		if res != nil {
			closeErr = res.Body.Close()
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
	res.Body = &cancelBody{ReadCloser: res.Body, cancel: cancel}
	return res, source, nil
}

func (s *Service) doAsset(req *http.Request, policy AssetPolicy) (*http.Response, string, error) {
	setup := req.Context().Value(setupKey{}).(*assetSetup)
	setup.attempted = policy.AfterBodyFailure
	order := policy.Order
	if !order.Valid() {
		order = s.AssetOrder()
	}
	eligible := !policy.OfficialOnly && s.hasEnabledRelay() && relayEligible(req, policy.SHA256)
	routes := order[:]
	if policy.AfterBodyFailure {
		failed := policy.FailedRoute
		if RelayName(policy.FailedSource) != emptyString {
			s.mu.Lock()
			state := s.relays[policy.FailedSource]
			state.status.Error = codeBodyFailed
			state.status.RangeReadable = false
			state.status.CoolingUntil = time.Now().Add(time.Minute)
			s.mu.Unlock()
			// Resume at the same group, skipping the failed endpoint.
			routes = routes[slices.Index(routes, ThirdParty):]
		} else if i := slices.Index(routes, failed); i >= firstIndex {
			// An empty tail retries the last official route without wrapping.
			routes = routes[i+indexStep:]
		} else if failed == emptyString && eligible {
			// Callers without per-route information already exhausted official paths.
			routes = []AssetRoute{ThirdParty}
		}
	}
	var lastErr error
	officialExhausted := false
	source := sourceOfficial
	for _, route := range routes {
		if err := req.Context().Err(); err != nil {
			return nil, source, err
		}
		if route == ThirdParty {
			if !eligible {
				continue
			}
			res, id, err := s.doRelays(req)
			if err == nil {
				return res, id, nil
			}
			// A skipped relay group has no response to supersede the last route.
			if lastErr != nil && errors.Is(err, errNoAvailableRelay) {
				continue
			}
			source, lastErr = id, err
			continue
		}
		if officialExhausted || route == PreferredIP && len(s.candidates(req.URL.Hostname())) == emptyCount {
			continue
		}
		source = sourceOfficial
		path := assetPath{route: route, entryHost: req.URL.Hostname()}
		attempt := req.WithContext(context.WithValue(req.Context(), assetRouteKey{}, path))
		setup.attempting()
		res, err := s.do(attempt, nil)
		if errors.Is(err, ErrBudget) {
			return nil, source, err
		}
		if err != nil {
			lastErr = err
			continue
		}
		if skipWholeFile(req, res, policy.SHA256) {
			if err := res.Body.Close(); err != nil {
				return nil, source, err
			}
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
		lastErr = status
	}
	if lastErr == nil {
		// No usable subsequent path (e.g. relay disabled or no mapped address).
		// Let the engine's bounded retry resume on the same official path.
		path := assetPath{route: policy.FailedRoute, entryHost: req.URL.Hostname()}
		res, err := s.do(req.WithContext(context.WithValue(req.Context(), assetRouteKey{}, path)), nil)
		if err == nil && skipWholeFile(req, res, policy.SHA256) {
			return nil, sourceOfficial, errors.Join(ErrNoRange, res.Body.Close())
		}
		return res, sourceOfficial, err
	}
	return nil, source, lastErr
}

const (
	assetRouteCount          = 3
	errMsgResumeUnsupported  = "download route does not support resuming"
	headerProxyAuthorization = "Proxy-Authorization"
	quote                    = `"`
)
