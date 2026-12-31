package network

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// AccountTransport never shares connections with anonymous or relay requests.
type AccountTransport struct {
	registryOnly  bool
	service       *Service
	transport     *http.Transport
	OnDialFailure func(token bool, stage DialStage)
}

type DialStage string

const (
	DialDNS       DialStage = "dns_failed"
	DialTCP       DialStage = "tcp_failed"
	DialTLS       DialStage = "tls_failed"
	DialLocalTCP  DialStage = "local_tcp_failed"
	DialLocalTLS  DialStage = "local_tls_failed"
	DialMappedTCP DialStage = "mapping_tcp_failed"
	DialMappedTLS DialStage = "mapping_tls_failed"
)

func (s *Service) NewAccountTransport() *AccountTransport {
	// A refresh with a lost response must never be replayed on another IP.
	t := &http.Transport{
		DisableKeepAlives:      true,
		Protocols:              new(http.Protocols),
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{accountHTTP1}},
		ResponseHeaderTimeout:  responseHeaderSeconds * time.Second,
		MaxResponseHeaderBytes: headerLimitKiB << kibShift,
	}
	t.Protocols.SetHTTP1(true)
	p := &AccountTransport{service: s, transport: t}
	t.DialTLSContext = p.dialTLS
	return p
}

// Complete TLS before handing a connection to net/http. Only dial attempts
// can fail over. The form or bearer header is written by a single RoundTrip.
func (p *AccountTransport) dialTLS(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != httpsPort || (host != githubHost && host != apiHost) {
		return nil, ErrAccountEndpoint
	}
	// Keep the request deadline for route selection, but also honor the
	// transport cancelling a surplus dial when an idle connection wins.
	if request, ok := ctx.Value(routeContextKey{}).(context.Context); ok {
		var cancel context.CancelFunc
		ctx, cancel = routeDialContext(request, ctx)
		defer cancel()
	}
	attempted := make(map[string]bool)
	routes := p.accountRoutes(host)
	for i, route := range routes {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// A selection can expire or be cleared during a slow handshake.
		if route.ip != emptyString && (attempted[route.ip] || i != firstIndex && !slices.Contains(p.accountRoutes(host), route)) {
			continue
		}
		probe := &endpointProbe{direct: true, pin: route.ip, attempted: attempted, tlsConfig: p.transport.TLSClientConfig, stage: DialDNS}
		dial := ctx
		var cancel context.CancelFunc
		if remaining := len(routes) - i; remaining > singleItem {
			// Share the original deadline and leave time for the HTTP exchange.
			limit := dialSeconds * time.Second
			if deadline, ok := ctx.Deadline(); ok {
				limit = min(limit, time.Until(deadline)/time.Duration(remaining+singleItem))
			}
			dial, cancel = context.WithTimeout(ctx, limit)
		}
		var conn net.Conn
		conn, err = p.service.connectProbe(dial, network, address, true, probe)
		dialExpired := dial.Err() != nil
		if cancel != nil {
			cancel()
		}
		if err == nil {
			return conn, nil
		}
		stage := route.failure(probe.stage)
		if !dialExpired && ctx.Err() == nil && route.tcp == DialLocalTCP {
			p.service.rejectAddress(host, route.ip, probe.stage == DialTCP || errors.Is(err, context.DeadlineExceeded))
		}
		if p.registryOnly {
			err = registryFailure(stage, err, nil)
		}
		if ctx.Err() == nil && p.OnDialFailure != nil {
			p.OnDialFailure(host == githubHost, stage)
		}
	}
	if p.registryOnly && host == apiHost && ctx.Err() == nil {
		if fallback, ok := ctx.Value(registryDNSKey{}).(*registryDNS); ok {
			return fallback.dial(ctx, p, network, address, err)
		}
	}
	return nil, err
}

type accountRoute struct {
	ip       string
	tcp, tls DialStage
}

func (r accountRoute) failure(stage DialStage) DialStage {
	if r.ip == emptyString {
		return stage
	}
	if stage == DialTLS {
		return r.tls
	}
	return r.tcp
}

// Keep local verification separate from manual overrides. The empty route
// resolves the original host, including system-only TUN answers.
func (p *AccountTransport) accountRoutes(host string) []accountRoute {
	s := p.service
	if !s.MappingEnabled() {
		return []accountRoute{{}}
	}
	var routes []accountRoute
	if !p.registryOnly {
		for _, ip := range s.localCandidates(host) {
			routes = append(routes, accountRoute{ip, DialLocalTCP, DialLocalTLS})
		}
	}
	routes = append(routes, accountRoute{})
	if h := s.Hosts; h != nil {
		snapshot := h.Snapshot()
		if snapshot.fresh() {
			for _, ip := range snapshot.Entries[host] {
				if !p.registryOnly && s.localCooling(host, ip) {
					continue
				}
				if !slices.ContainsFunc(routes, func(r accountRoute) bool { return r.ip == ip }) {
					routes = append(routes, accountRoute{ip, DialMappedTCP, DialMappedTLS})
				}
				if p.registryOnly {
					break
				}
			}
		}
	}
	return routes
}

var ErrOAuthTransport = errors.New(errMsgOAuthRequest)

func (p *AccountTransport) Token(ctx context.Context, form url.Values) ([]byte, int, error) {
	return p.send(ctx, tokenURL, form, emptyString, jsonMediaType, accountLimitKiB<<kibShift, nil)
}

func (p *AccountTransport) User(ctx context.Context, token string) ([]byte, int, error) {
	// Before /user there is no trusted account ID. Keep this response out
	// of the anonymous allowance, then associate it with the verified ID.
	h := make(http.Header)
	data, status, err := p.send(context.WithValue(ctx, principalKey{}, int64(unknownPrincipal)), userURL, nil, token, accountJSON, accountLimitKiB<<kibShift, h)
	var user struct{ ID int64 }
	if err == nil && status == http.StatusOK && json.Unmarshal(data, &user) == nil && user.ID > unsetID {
		p.service.budget.observeFor(user.ID, apiHost, &http.Response{Header: h, StatusCode: status}, time.Now())
	}
	return data, status, err
}

func (p *AccountTransport) StarSample(ctx context.Context, token string) ([]byte, int, error) {
	return p.send(context.WithValue(ctx, principalKey{}, int64(unknownPrincipal)), starURL, nil, token, starredJSON, starLimitMiB<<mibShift, nil)
}

func (p *AccountTransport) send(ctx context.Context, endpoint string, form url.Values, token string, accept accountMediaType, limit int64, out http.Header) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, accountTimeoutSeconds*time.Second)
	defer cancel()
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	} else if token == emptyString {
		return nil, noHTTPStatus, ErrOAuthTransport
	} else if endpoint == releaseFilterEndpoint && ctx.Value(graphRequest{}) != nil {
		method = http.MethodPost
		body = strings.NewReader(ctx.Value(filterDocument{}).(string))
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, noHTTPStatus, ErrOAuthTransport
	}
	req.Header.Set(headerAccept, string(accept))
	req.Header.Set(headerUserAgent, userAgent)
	if form != nil {
		// OAuth forms are single-use. Keep the fixed read-only GraphQL body
		// rewindable if a reused connection fails before writing any bytes.
		req.GetBody = nil
		req.Header.Set(headerContentType, formMediaType)
	} else if method == http.MethodPost {
		req.Header.Set(headerContentType, string(jsonMediaType))
		req.Header.Set(headerAuthorization, bearerPrefix+token)
	} else {
		req.Header.Set(headerAuthorization, bearerPrefix+token)
		req.Header.Set(headerAPIVersion, githubAPIVersion)
		if p.registryOnly {
			validators, _ := ctx.Value(registryValidators{}).(http.Header)
			for k, v := range validators {
				req.Header[k] = v
			}
		}
	}
	var connected atomic.Bool
	if form != nil {
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}))
	}
	res, err := (budgetTransport{p.service.budget, roundTripFunc(p.outbound)}).RoundTrip(req)
	if err != nil {
		if errors.Is(err, ErrMarketAPI) {
			return nil, noHTTPStatus, ErrMarketAPI
		}
		if errors.Is(err, ErrBudget) {
			if errors.Is(err, ErrBackgroundBudget) {
				return nil, noHTTPStatus, backgroundLimit(RetryAt(err))
			}
			return nil, noHTTPStatus, &budgetError{RetryAt(err)}
		}
		if p.registryOnly && method == http.MethodGet {
			return nil, noHTTPStatus, registryFailure(registryExchange, err, nil)
		}
		if form != nil && !connected.Load() {
			return nil, noHTTPStatus, ErrNotSent
		}
		if ctx.Err() != nil {
			return nil, noHTTPStatus, ctx.Err()
		}
		return nil, noHTTPStatus, ErrOAuthTransport
	}
	var data []byte
	if p.registryOnly && method == http.MethodGet {
		data, err = readRegistryBody(res, limit, ctx.Value(subscriptionRequest{}) != nil)
		if err != nil {
			return nil, res.StatusCode, err
		}
	} else {
		data, err = io.ReadAll(io.LimitReader(res.Body, limit+overflowByte))
		if res.Body.Close() != nil || err != nil {
			return nil, res.StatusCode, ErrOAuthTransport
		}
		if int64(len(data)) > limit {
			if ctx.Value(searchRequest{}) != nil {
				return nil, res.StatusCode, ErrSearchSize
			}
			if ctx.Value(subscriptionRequest{}) != nil && res.StatusCode == http.StatusOK {
				return nil, res.StatusCode, ErrSubscriptionPageSize
			}
			return nil, res.StatusCode, ErrOAuthTransport
		}
	}
	if res.StatusCode/statusClassDivisor == redirectClass && !(p.registryOnly && res.StatusCode == http.StatusNotModified) {
		// Keep permanent moves distinguishable without exposing Location or
		// following it with account credentials.
		if method == http.MethodGet && (res.StatusCode == http.StatusMovedPermanently || res.StatusCode == http.StatusPermanentRedirect) {
			return nil, res.StatusCode, errors.Join(ErrAccountEndpoint, &StatusError{Status: res.StatusCode})
		}
		return nil, res.StatusCode, ErrAccountEndpoint
	}
	if method == http.MethodGet && res.StatusCode == http.StatusOK && res.Header.Get(headerSelectedVersion) != githubAPIVersion {
		return nil, res.StatusCode, errors.New(errMsgAPIVersion)
	}
	if scope := res.Header.Get(headerScopes); !p.registryOnly && scope != emptyString && scope != offlineScope {
		return nil, res.StatusCode, errors.New(errMsgScopes)
	}
	if out != nil {
		if p.registryOnly {
			for _, k := range []string{headerETag, headerLastModified, registryPollHeader} {
				if v := res.Header.Get(k); v != emptyString {
					out.Set(k, v)
				}
			}
		}
		for _, k := range []string{headerLink, headerRetryAfter, headerXRateLimitRemaining, headerXRateLimitLimit, headerXRateLimitUsed, headerXRateLimitReset, headerXRateLimitResource} {
			if v := res.Header.Values(k); len(v) > emptyCount {
				out[http.CanonicalHeaderKey(k)] = v
			}
		}
	}
	return data, res.StatusCode, nil
}

const (
	accountHTTP1          = "http/1.1"
	accountLimitKiB       = 64
	accountTimeoutSeconds = 15
	bearerPrefix          = "Bearer "
	errMsgAPIVersion      = "unexpected GitHub API version"
	errMsgOAuthRequest    = "OAuth request failed or result unknown"
	errMsgScopes          = "unexpected account scopes"
	formMediaType         = "application/x-www-form-urlencoded"
	githubAPIVersion      = "2026-03-10"

	headerAPIVersion = "X-GitHub-Api-Version"

	headerLink                                = "Link"
	headerScopes                              = "X-OAuth-Scopes"
	headerSelectedVersion                     = "X-GitHub-Api-Version-Selected"
	headerXRateLimitLimit                     = "X-RateLimit-Limit"
	headerXRateLimitResource                  = "X-RateLimit-Resource"
	headerXRateLimitUsed                      = "X-RateLimit-Used"
	jsonMediaType            accountMediaType = "application/json"
	offlineScope                              = "offline_access"
	redirectClass                             = 3

	starLimitMiB       = 16
	starURL            = "https://api.github.com/user/starred?per_page=100&page=1&sort=created&direction=desc"
	statusClassDivisor = 100
	tokenURL           = "https://github.com/login/oauth/access_token"
	unknownPrincipal   = -1
	userURL            = "https://api.github.com/user"
)
