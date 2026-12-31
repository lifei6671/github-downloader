package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	marketHeadRef           = "refs/heads/catalog-head"
	marketHeadName          = "catalog-head.json"
	marketHeadLimit         = 4096
	marketRawBase           = rawRepositoryBase + ProjectCatalog + slash
	marketIndex             = "icons-index.json"
	marketCatalogIndex      = "catalog-index.json"
	marketCatalog           = "catalog.json"
	marketPartPrefix        = "icons-"
	marketPartSuffix        = ".part"
	marketAttempt           = 6 * time.Second
	marketRouteShare        = 2
	marketRelayBudget       = 15 * time.Second
	marketRelayWait         = 2 * time.Second
	marketCooldown          = time.Minute
	marketBulkRawTimeout    = 24 * time.Second
	marketRawTimeout        = 8 * time.Second
	marketRawIdleTimeout    = 3 * time.Second
	marketWebConnectTimeout = 5 * time.Second
	marketWebIdleTimeout    = 6 * time.Second
	marketWebHeaderTimeout  = 5 * time.Second
	marketPreferredTimeout  = 2 * time.Second
	marketPreferredCooldown = 5 * time.Minute
	marketAPIForbidden      = "GitHub API disabled for marketplace requests"
	marketInvalid           = "invalid marketplace file"
)

var ErrMarketAPI = errors.New(marketAPIForbidden)
var ErrMarketFile = errors.New(marketInvalid)
var errMarketDigest = errors.New(routeDigest)

type marketConnectKey struct{}
type marketPhaseKey struct{}

// The connection timer starts before slot acquisition. A later HTTP retry
// shares the active header timer, including time spent waiting to retry.
type marketPhase struct {
	deadline atomic.Pointer[time.Time]
}

func (p *marketPhase) start(ctx context.Context, budget time.Duration) {
	end := time.Now().Add(budget)
	if parent, ok := ctx.Deadline(); ok && parent.Before(end) {
		end = parent
	}
	p.deadline.Store(&end)
}

// MarketRequest scopes file timeouts and forbids GitHub API sends on every hop.
func MarketRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, marketConnectKey{}, true)
}

func IsMarketRequest(ctx context.Context) bool { return ctx.Value(marketConnectKey{}) != nil }

// The caller bounds the entire transfer. Reset the first-byte deadline on
// connection reuse or establishment, then only time out stalled reads.
func (s *Service) doMarketRead(req *http.Request, connect, header, idle time.Duration) (*http.Response, error) {
	phase := new(marketPhase)
	phase.start(req.Context(), connect)
	ctx := context.WithValue(req.Context(), marketPhaseKey{}, phase)
	ctx, cancel := context.WithCancelCause(ctx)
	body := newMarketBody(ctx, cancel, connect, idle)
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) {
		phase.start(ctx, header)
		body.timer.Reset(header)
	}}
	res, err := s.do(req.WithContext(httptrace.WithClientTrace(ctx, trace)), nil)
	if err = body.finishWait(err); err != nil {
		cancel(nil)
		return nil, err
	}
	body.ReadCloser = &cancelBody{ReadCloser: res.Body, cancel: func() { cancel(nil) }}
	res.Body = body
	return res, nil
}

func (s *Service) marketCooling(host, ip string) bool {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	return time.Now().Before(s.local.marketSlow[host+slash+ip])
}

func (s *Service) coolMarketIP(host, ip string) {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	if s.local.marketSlow == nil {
		s.local.marketSlow = make(map[string]time.Time)
	}
	s.local.marketSlow[host+slash+ip] = time.Now().Add(marketPreferredCooldown)
}

// MarketRoutes is scoped to one catalog or artwork read. Skip
// failed sites for later parts, without demoting them for Release downloads.
type MarketRoutes struct {
	service *Service
	order   []string
	routes  AssetOrder
}

func (s *Service) MarketRoutes() *MarketRoutes {
	m := &MarketRoutes{service: s, routes: s.AssetOrder()}
	if s.hasEnabledRelay() {
		m.order = slices.DeleteFunc(s.RelayOrder(), IsExtensionRelay)
	}
	return m
}

// Old publications lack a digest for these indexes. Never forward them
// without a separate, authenticated descriptor.
func (m *MarketRoutes) CatalogIndex(ctx context.Context, commit string) ([]byte, error) {
	return m.read(ctx, commit, marketCatalogIndex, CatalogMetadataLimit, emptyString, RelaySource{})
}

func (m *MarketRoutes) Index(ctx context.Context, commit string) ([]byte, error) {
	return m.read(ctx, commit, marketIndex, CatalogMetadataLimit, emptyString, RelaySource{})
}

const (
	CatalogRootIndex CatalogResource = marketCatalogIndex
	CatalogIconIndex CatalogResource = marketIndex
)

// Metadata only accepts fixed public files. A descriptor cannot choose a URL.
func (m *MarketRoutes) Metadata(ctx context.Context, commit string, kind CatalogResource, digest string) ([]byte, error) {
	switch kind {
	case CatalogRootIndex, CatalogIconIndex, CatalogStats, CatalogListings, CatalogLegacyIcons:
		return m.verified(ctx, commit, string(kind), CatalogMetadataLimit, digest)
	default:
		return nil, ErrMarketFile
	}
}

func (m *MarketRoutes) Catalog(ctx context.Context, commit, digest string) ([]byte, error) {
	return m.verified(ctx, commit, marketCatalog, CatalogLimit, digest)
}

func (m *MarketRoutes) IconPart(ctx context.Context, commit string, part int, digest string) ([]byte, error) {
	if part < firstIndex {
		return nil, ErrMarketFile
	}
	return m.verified(ctx, commit, marketPartPrefix+strconv.Itoa(part)+marketPartSuffix, CatalogMetadataLimit, digest)
}

// MarketFallback excludes explicit denials, policy limits and proxy failures.
func MarketFallback(err error) bool {
	if err == nil || errors.Is(err, ErrMarketAPI) || IsProxyFailure(err) || errors.Is(err, ErrBudget) || errors.Is(err, context.Canceled) {
		return false
	}
	var status *StatusError
	if errors.As(err, &status) {
		// Raw can return 503 with Retry-After: 0. No cooldown applies.
		return status.Retryable() && (status.RetryAfter == emptyString || status.RetryAfter == zeroText)
	}
	return true
}

func (m *MarketRoutes) verified(ctx context.Context, commit, file string, limit int64, digest string) (result []byte, resultErr error) {
	if sum, err := hex.DecodeString(digest); err != nil || len(sum) != sha256.Size || !ValidCatalogCommit(commit) {
		return nil, ErrMarketFile
	}
	// A later verified response can resolve a mismatch. A missing file or
	// transport failure cannot turn it into a legacy index fallback.
	var failure error
	// The metadata deadline can expire before the parent refresh. Preserve
	// both causes so a digest conflict cannot become a deferrable timeout.
	defer func() {
		if resultErr != nil && errors.Is(failure, ErrMarketFile) && !errors.Is(resultErr, ErrMarketFile) {
			resultErr = errors.Join(resultErr, failure)
		}
	}()
	// Keep tried addresses local to this file. A transport dial may finish
	// after cancellation, so never share an ordinary map between dialers.
	var tried sync.Map
	routes := m.routes[:]
	if m.service.ProxyEnabled() {
		routes = m.routes.ProxyRoutes()
	}
	for i, route := range routes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if route == ThirdParty {
			if len(m.order) == emptyCount {
				continue
			}
			// The optional metadata budget can be shorter than the relay
			// group budget. Leave time for the next official path.
			budget := marketRelayBudget
			if deadline, ok := ctx.Deadline(); ok && i+indexStep < len(routes) {
				budget = min(budget, time.Until(deadline)/marketRouteShare)
			}
			data, err := m.relayFile(ctx, commit, file, limit, digest, nil, budget)
			if err == nil || !RawFallback(ctx, err) {
				return data, err
			}
			if errors.Is(err, ErrMarketFile) && !errors.Is(failure, errMarketDigest) {
				failure = err
			}
			continue
		}
		path := assetPath{route: route, entryHost: iconHost, marketDials: &tried}
		if route == PreferredIP && !slices.ContainsFunc(m.service.candidates(iconHost), path.marketAddressAvailable) {
			continue
		}
		// The two official paths must not borrow a pooled connection from
		// another path. Explicit proxies own resolution and use a single hop.
		attempt := context.WithValue(ctx, assetRouteKey{}, path)
		data, err := m.read(attempt, commit, file, limit, digest, RelaySource{})
		if failure != nil && errors.Is(err, errNoUsableDNSCandidates) {
			continue
		}
		// A trusted digest proves this file exists at this commit even if
		// a Raw edge has not caught up. Never retry a denial or cooldown.
		if !RawFallback(ctx, err) {
			return data, err
		}
		if !errors.Is(failure, ErrMarketFile) || errors.Is(err, errMarketDigest) {
			failure = err
		}
		RouteFallback(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, failure
}

// Head is the only mutable marketplace path. Treat a failed signature like
// a failed digest and continue to the next authorized site, never to REST.
func (m *MarketRoutes) Head(ctx context.Context, verify func([]byte) error) ([]byte, error) {
	if verify == nil {
		return nil, ErrMarketFile
	}
	ctx = WithRouteStage(MarketRequest(ctx), MarketRef)
	data, err := m.read(ctx, marketHeadRef, marketHeadName, marketHeadLimit, emptyString, RelaySource{})
	if err == nil {
		if err = verify(data); err == nil {
			return data, nil
		}
	}
	if !RawFallback(ctx, err) || len(m.order) == emptyCount {
		return nil, err
	}
	RouteFallback(ctx, err)
	data, fallback := m.relayFile(ctx, marketHeadRef, marketHeadName, marketHeadLimit, emptyString, verify, marketRelayBudget)
	if fallback == nil {
		return data, nil
	}
	if !errors.Is(fallback, errNoAvailableRelay) {
		if errors.Is(err, ErrMarketFile) {
			return nil, errors.Join(err, fallback)
		}
		return nil, fallback
	}
	return nil, err
}

func (m *MarketRoutes) relayFile(ctx context.Context, commit, file string, limit int64, digest string, verify func([]byte) error, budget time.Duration) ([]byte, error) {
	// Exhausting the relay budget stops attempts, but only the caller's
	// cancellation or deadline can supersede a recorded digest mismatch.
	relayCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	sources := m.service.availableRelays(m.order, emptyString)
	if len(sources) == emptyCount {
		RouteFallback(ctx, errNoAvailableRelay)
	}
	// Only retry occupied slots. Snapshot the wake channel before trying
	// them so a slot released during the scan cannot be missed.
	remaining := marketRelayWait
	var failure error
	for len(sources) > emptyCount && relayCtx.Err() == nil {
		wake := m.service.budget.waiter()
		pending := sources[:firstIndex]
		for _, source := range sources {
			if relayCtx.Err() != nil {
				break
			}
			data, err := m.read(relayCtx, commit, file, limit, digest, source)
			if err == nil && verify != nil {
				err = verify(data)
			}
			if err == nil {
				return data, nil
			}
			var status *StatusError
			if !marketBulkFile(file) && errors.As(err, &status) && !RawFallback(ctx, err) {
				// requestRelay already applies the cooldown to this service.
				status.RelayID = source.ID
				return nil, errors.Join(err, failure)
			}
			if IsProxyFailure(err) || errors.Is(err, ErrMarketAPI) {
				return nil, errors.Join(err, failure)
			}
			// Empty and oversized bodies fail before the digest or signature check.
			if errors.Is(err, ErrMarketFile) && !errors.Is(failure, errMarketDigest) {
				failure = err
			}
			RouteFallback(ctx, err)
			if errors.Is(err, errRelayBusy) {
				pending = append(pending, source)
			}
		}
		if len(pending) == emptyCount || remaining <= noDelay || relayCtx.Err() != nil {
			break
		}
		start := time.Now()
		wait, stop := context.WithTimeout(relayCtx, remaining)
		select {
		case <-wake:
		case <-wait.Done():
		}
		err := wait.Err()
		stop()
		remaining -= time.Since(start)
		RouteStep(ctx, MarketRelayWait, start, err)
		if err != nil {
			break
		}
		sources = pending
	}
	if ctx.Err() != nil {
		return nil, errors.Join(ctx.Err(), failure)
	}
	if failure == nil {
		return nil, errNoAvailableRelay
	}
	return nil, failure
}

func marketBulkFile(file string) bool {
	return file == marketCatalog || strings.HasSuffix(file, marketPartSuffix)
}

func (m *MarketRoutes) read(ctx context.Context, commit, file string, limit int64, digest string, source RelaySource) (data []byte, err error) {
	if !ValidCatalogCommit(commit) && !(commit == marketHeadRef && file == marketHeadName) {
		return nil, ErrMarketFile
	}
	ctx = MarketRequest(ctx)
	s := m.service
	var res *http.Response
	if source.ID == emptyString {
		start := time.Now()
		defer func() { RouteStep(ctx, MarketRawDone, start, err) }()
		res, err = s.rawFile(ctx, ProjectCatalog, commit, file)
	} else {
		ctx, cancel := context.WithTimeout(FirstHop(ctx), marketAttempt)
		defer cancel()
		req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, marketRawBase+commit+slash+file, nil)
		if requestErr != nil {
			return nil, requestErr
		}
		// A missing optional file must not disable the site for unrelated
		// files. Retain the bulk-transfer cooldown and service-wide limits.
		bulk := marketBulkFile(file)
		s.mu.Lock()
		state := s.relays[source.ID]
		allowed := !IsExtensionRelay(source.ID) && state != nil && state.status.RelaySource == source && (!bulk || !time.Now().Before(state.marketUntil)) && s.relayAllowedLocked(state, false)
		s.mu.Unlock()
		if !allowed {
			return nil, errNoAvailableRelay
		}
		var version uint64
		res, version, err = s.requestRelay(req, source, state, false, emptyString)
		// A relay may support Release assets but not Raw. Don't keep retrying
		// it for artwork or manual refreshes, or affect attachment downloads.
		defer func() {
			if !bulk || err == nil || errors.Is(err, ErrMarketAPI) || IsProxyFailure(err) || errors.Is(err, context.Canceled) ||
				errors.Is(err, errRelayBusy) || errors.Is(err, errNoAvailableRelay) || errors.Is(err, ErrBudget) {
				return
			}
			var status *StatusError
			if errors.As(err, &status) && status.RetryAfter == zeroText {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if version == s.exitVersion && s.relays[source.ID] == state {
				state.marketUntil = time.Now().Add(marketCooldown)
			}
		}()
	}
	if err != nil {
		return nil, err
	}
	data, err = ReadRawResponse(res, limit)
	if err != nil {
		return nil, err
	}
	if digest != emptyString {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != digest {
			return nil, errors.Join(ErrMarketFile, errMarketDigest)
		}
	}
	return data, nil
}
