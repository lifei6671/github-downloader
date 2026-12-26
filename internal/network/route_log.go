package network

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"sync"
)

// RouteEvent contains only controlled codes and transport metadata, never
// request URLs, headers, response bodies or raw error text.
type RouteEvent struct {
	ID        string     `json:"id"`
	Task      string     `json:"task_id,omitempty"`
	Stage     RouteStage `json:"stage"`
	Host      string     `json:"host,omitempty"`
	Source    string     `json:"source,omitempty"`
	Channel   AssetRoute `json:"channel,omitempty"`
	IP        string     `json:"ip,omitempty"`
	AttemptIP string     `json:"attempt_ip,omitempty"`
	Proxy     bool       `json:"proxy,omitempty"`
	ProxyIP   string     `json:"proxy_ip,omitempty"`
	TUN       bool       `json:"tun,omitempty"`
	Reused    bool       `json:"reused,omitempty"`
	Status    int        `json:"status,omitempty"`
	Failure   string     `json:"error,omitempty"`
	Fallback  bool       `json:"fallback"`
	Reason    string     `json:"fallback_reason,omitempty"`
	Retry     string     `json:"retry_reason,omitempty"`
}

type RouteStage string

const (
	MarketIdentity     RouteStage = "market_identity"
	MarketRef          RouteStage = "market_ref"
	MarketWeb          RouteStage = "market_web"
	MarketIndex        RouteStage = "market_index"
	MarketList         RouteStage = "market_list"
	MarketIcons        RouteStage = "market_icons"
	MarketCache        RouteStage = "market_unchanged"
	MarketIconCache    RouteStage = "market_icons_cached"
	MarketIconsDone    RouteStage = "market_icons_done"
	MarketDone         RouteStage = "market_done"
	DownloadRequest    RouteStage = "download"
	DownloadDone       RouteStage = "download_done"
	routeHTTP                     = "http_%d"
	routeNoRange                  = "range_unsupported"
	routeBudget                   = "rate_limited"
	routeProxyAuth                = "proxy_auth"
	routeProxyConnect             = "proxy_connect"
	routeProxyTunnel              = "proxy_tunnel"
	routeProxyResponse            = "proxy_response"
	routeInvalidFile              = "market_file_invalid"
	routeDigest                   = "sha256_mismatch"
	routeUnavailable              = "relay_unavailable"
	routeBusy                     = "relay_busy"
	routeExitChanged              = "exit_changed"
	routeDial                     = "dial_failed"
	routeIdle                     = "idle_timeout"
)

func routeReason(err error) string {
	if err == nil {
		return emptyString
	}
	var status *StatusError
	if reason := TLSReason(err); reason != emptyString {
		return string(reason)
	}
	switch {
	case errors.As(err, &status):
		return fmt.Sprintf(routeHTTP, status.Status)
	case errors.Is(err, ErrNoRange):
		return routeNoRange
	case errors.Is(err, ErrBudget):
		return routeBudget
	case errors.Is(err, ErrProxyAuth), errors.Is(err, ErrProxyCredentials):
		return routeProxyAuth
	case errors.Is(err, ErrProxyConnect):
		return routeProxyConnect
	case errors.Is(err, ErrProxyTunnel):
		return routeProxyTunnel
	case errors.Is(err, ErrProxyResponse):
		return routeProxyResponse
	case errors.Is(err, errMarketDigest):
		return routeDigest
	case errors.Is(err, ErrMarketFile):
		return routeInvalidFile
	case errors.Is(err, errNoAvailableRelay):
		return routeUnavailable
	case errors.Is(err, errRelayBusy):
		return routeBusy
	case errors.Is(err, errExitChanged):
		return routeExitChanged
	}
	f := RegistryFailure{Stage: registryExchange, Cause: registryUnknown}
	f.classify(err)
	if f.Cause == registryUnknown {
		return codeRequestFailed
	}
	return string(f.Cause)
}

type routeLogKey struct{}
type routeStageKey struct{}

// Each log belongs to one sequential refresh or transfer, including its
// retries. Detached transport callbacks only touch their own locked hop.
type routeLog struct {
	id, task                   string
	write                      func(RouteEvent)
	next, retry, firstFallback string
	lastFailure                string
}

func WithRouteLog(ctx context.Context, task string, write func(RouteEvent)) context.Context {
	if write == nil {
		return ctx
	}
	var id string
	if parent := logFor(ctx); parent != nil && task == emptyString {
		id = parent.id
	} else {
		id = rand.Text()
	}
	return context.WithValue(ctx, routeLogKey{}, &routeLog{id: id, task: task, write: write})
}

func logFor(ctx context.Context) *routeLog {
	l, _ := ctx.Value(routeLogKey{}).(*routeLog)
	return l
}

func WithRouteStage(ctx context.Context, stage RouteStage) context.Context {
	if logFor(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, routeStageKey{}, stage)
}

// A failed attempt alone is not a fallback. Consume the reason only when
// the replacement request actually starts.
func RouteFallback(ctx context.Context, err error) {
	if l := logFor(ctx); l != nil && l.next == emptyString {
		l.next = routeReason(err)
		if l.next == codeRequestFailed && l.lastFailure != emptyString {
			l.next = l.lastFailure
		}
	}
}

func RouteBodyFailure(ctx context.Context, err error) {
	if l := logFor(ctx); l != nil {
		l.next = routeReason(err)
		switch l.next {
		case string(registryCanceled):
			l.next = routeIdle
		case codeRequestFailed:
			l.next = codeBodyFailed
		}
	}
}

func RouteResult(ctx context.Context, stage RouteStage, err error) {
	if l := logFor(ctx); l != nil {
		l.write(RouteEvent{ID: l.id, Task: l.task, Stage: stage, Failure: routeReason(err), Fallback: l.firstFallback != emptyString, Reason: l.firstFallback})
	}
}

func (l *routeLog) emit(e RouteEvent) {
	e.ID, e.Task = l.id, l.task
	e.Reason, e.Retry = l.next, l.retry
	e.Fallback = e.Reason != emptyString
	if e.Fallback && l.firstFallback == emptyString {
		l.firstFallback = e.Reason
	}
	l.lastFailure = e.Failure
	l.next, l.retry = emptyString, emptyString
	l.write(e)
}

// Keep the original selection even if the mapping changes while a pooled
// TLS connection is idle. The outer connection is still a *tls.Conn.
type selectedConn struct {
	net.Conn
	route AssetRoute
}

type hopLogKey struct{}
type hopLog struct {
	mu        sync.Mutex
	event     RouteEvent
	attempts  []RouteEvent
	connected bool
}

func beginHop(ctx context.Context, req *http.Request, relay *relayState, proxy bool) (context.Context, *hopLog) {
	if logFor(ctx) == nil {
		return ctx, nil
	}
	stage, _ := ctx.Value(routeStageKey{}).(RouteStage)
	e := RouteEvent{Stage: stage, Host: req.URL.Hostname(), Source: sourceOfficial, Proxy: proxy}
	switch {
	case relay != nil:
		e.Channel, e.Source = ThirdParty, relay.status.ID
	case proxy:
		e.Channel = OfficialProxy
	default:
		path, _ := ctx.Value(assetRouteKey{}).(assetPath)
		e.Channel = path.routeFor(e.Host)
		if e.Channel == emptyString {
			e.Channel = SystemDNS
		}
	}
	hop := &hopLog{event: e}
	return context.WithValue(ctx, hopLogKey{}, hop), hop
}

func (h *hopLog) got(info httptrace.GotConnInfo) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.connected = true
	e := &h.event
	e.Reused = info.Reused
	addr, err := netip.ParseAddrPort(info.Conn.RemoteAddr().String())
	if err == nil {
		ip := addr.Addr().Unmap()
		if e.Proxy {
			e.ProxyIP = ip.String()
			return
		}
		e.IP, e.TUN = ip.String(), benchmarkRange.Contains(ip)
	}
	if c, ok := info.Conn.(*tls.Conn); ok && !e.Proxy && e.Channel != ThirdParty {
		if selected, ok := c.NetConn().(*selectedConn); ok {
			e.Channel = selected.route
		}
	}
}

// Called by the dialer, which may outlive the request. Never attribute a
// speculative connection to a request that got a different pooled socket.
func recordDial(ctx context.Context, ip string, route AssetRoute, tun bool, err error) {
	h, _ := ctx.Value(hopLogKey{}).(*hopLog)
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.connected {
		return
	}
	e := h.event
	if e.Channel != ThirdParty {
		e.Channel = route
	}
	if e.Proxy {
		e.ProxyIP = ip
	} else {
		e.AttemptIP, e.TUN = ip, tun
	}
	e.Failure = routeReason(err)
	if e.Failure == codeRequestFailed {
		e.Failure = routeDial
	}
	h.attempts = append(h.attempts, e)
}

func (h *hopLog) finish(ctx context.Context, res *http.Response, err error) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.connected = true
	attempts, e := h.attempts, h.event
	h.mu.Unlock()
	l := logFor(ctx)
	if e.Reused {
		attempts = nil
	}
	if res != nil {
		e.Status = res.StatusCode
		if e.Status >= http.StatusBadRequest {
			e.Failure = fmt.Sprintf(routeHTTP, e.Status)
		}
	}
	if err != nil {
		e.Failure = routeReason(err)
	}
	for i, a := range attempts {
		if i == len(attempts)-lastIndexOffset && e.IP == emptyString && e.ProxyIP == emptyString && err != nil {
			if a.Failure == emptyString || e.Proxy {
				a.Failure = e.Failure
			}
			l.emit(a)
			return
		}
		if a.Failure != emptyString {
			l.emit(a)
			l.next = a.Failure
		}
	}
	l.emit(e)
}
