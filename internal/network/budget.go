package network

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

type backgroundKey struct{}
type firstHopKey struct{}

// Background marks a request as deferrable work. Foreground operations never
// wait on background slots, but must still respect server cooldowns.
func Background(ctx context.Context) context.Context {
	if ctx.Value(backgroundKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, backgroundKey{}, true)
}

// FirstHop returns the initial response without following redirects. A caller
// using the Location as metadata must still validate the target.
func FirstHop(ctx context.Context) context.Context {
	return context.WithValue(ctx, firstHopKey{}, true)
}

var ErrBudget = errors.New(errMsgGitHubRequestDeferredByRateLimit)

// ErrBackgroundBudget marks a local reservation, never a host cooldown.
// Foreground callers sharing the request may still use their own allowance.
var ErrBackgroundBudget = errors.New(errMsgBackgroundRequestAllowanceExhausted)

func backgroundLimit(until time.Time) error {
	return errors.Join(ErrBackgroundBudget, &budgetError{until})
}

type budgetError struct{ until time.Time }

func (e *budgetError) Error() string { return ErrBudget.Error() }
func (e *budgetError) Unwrap() error { return ErrBudget }

func RetryAt(err error) time.Time {
	var e *budgetError
	if errors.As(err, &e) {
		return e.until
	}
	return time.Time{}
}

const iconHost = "raw.githubusercontent.com"

// DoIcon handles repository icons on Raw. Callers resolve the README and image within
// the same repository and ref. Never forward credentials or follow redirects.
func (s *Service) DoIcon(req *http.Request) (*http.Response, error) {
	u := req.URL
	if req.Method != http.MethodGet || req.Body != nil || u == nil || u.Scheme != httpsScheme || u.Host != iconHost ||
		req.Host != iconHost || u.User != nil || u.RawQuery != emptyString || u.Fragment != emptyString || u.Opaque != emptyString ||
		path.Clean(u.Path) != u.Path || strings.Contains(u.Path, backslash) || strings.Count(u.Path, slash) < minPathSlashes {
		return nil, errors.New(errMsgUnsupportedRepositoryIconURL)
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case extPng, extJpeg, extJpg, extSvg, extIco:
	default:
		if path.Base(u.Path) != readmeFilename && path.Base(u.Path) != packageFilename && !strings.HasSuffix(u.Path, pathSrcTauriTauriConfJson) {
			return nil, errors.New(errMsgUnsupportedRepositoryIconFormat)
		}
	}
	r := req.Clone(FirstHop(Background(req.Context())))
	r.Header = make(http.Header)
	for _, name := range []string{headerIfNoneMatch, headerIfModifiedSince} {
		if value := req.Header.Get(name); value != emptyString {
			r.Header.Set(name, value)
		}
	}
	return s.do(r, nil)
}

type apiResource string

const (
	coreResource   apiResource = "core"
	searchResource apiResource = "search"
	graphResource  apiResource = "graphql"
)

func requestResource(ctx context.Context) apiResource {
	if ctx.Value(graphRequest{}) != nil {
		return graphResource
	}
	if ctx.Value(searchRequest{}) != nil {
		return searchResource
	}
	return coreResource
}

type requestBudget struct {
	mu           sync.Mutex
	primary      map[int64]Quota
	search       map[int64]Quota
	graph        map[int64]Quota
	reserveUntil time.Time
	cooldown     map[string]time.Time
	slots        [requestPriorityCount]chan struct{}
	doh          chan struct{}
	global       chan struct{}
	byHost       map[string]chan struct{}
	changed      chan struct{}
	flush        func()
}

// The caller holds b.mu. A missing map is an unknown allowance.
func (b *requestBudget) quotas(resource apiResource) map[int64]Quota {
	if resource == searchResource {
		return b.search
	}
	if resource == graphResource {
		return b.graph
	}
	return b.primary
}

const (
	maxRequests     = 8
	maxHostRequests = 3
	maxDoHRequests  = maxRequests / 2
)

// All transports, including isolated probes and redirected requests, share
// these slots. Wait for the narrower limit first so a busy CDN cannot
// consume every global slot while waiting for another connection.
func (b *requestBudget) acquire(ctx context.Context, host string) (func(), error) {
	var limit chan struct{}
	if ctx.Value(backgroundKey{}) != nil {
		index := firstIndex
		if host == apiHost {
			index = backgroundSlot
		}
		limit = b.slots[index]
	}
	return b.acquireSlots(ctx, host, limit)
}

func (b *requestBudget) acquireSlots(ctx context.Context, host string, limit chan struct{}) (func(), error) {
	b.mu.Lock()
	perHost := b.byHost[host]
	if perHost == nil {
		perHost = make(chan struct{}, maxHostRequests)
		b.byHost[host] = perHost
	}
	b.mu.Unlock()
	slots := []chan struct{}{perHost, b.global}
	if limit != nil {
		slots = append([]chan struct{}{limit}, slots...)
	}
	defer pauseAssetSetup(ctx)()
	for i, slot := range slots {
		select {
		case slot <- struct{}{}:
		case <-ctx.Done():
			for _, acquired := range slots[:i] {
				<-acquired
			}
			return nil, ctx.Err()
		}
	}
	return func() {
		for _, slot := range slots {
			<-slot
		}
	}, nil
}

func (b *requestBudget) take(ctx context.Context, host string, now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	until := b.cooldown[host]
	if host == apiHost {
		id := principal(ctx)
		resource := requestResource(ctx)
		q := b.quotas(resource)[id]
		if q.Remaining == exhaustedQuota && q.Reset.After(until) {
			until = q.Reset
		}
		if now.Before(until) {
			return &budgetError{until}
		}
		if resource == searchResource {
			return nil
		}
		if now.Before(q.Reset) {
			reserve := minimumReserve
			if id != unsetID && q.Limit > exhaustedQuota {
				reserve = min(q.Limit, max(minimumReserve, (q.Limit+reserveRounding)/reserveDivisor))
			}
			if IsBackground(ctx) && q.Remaining <= reserve {
				return backgroundLimit(q.Reset)
			}
		}
		if id != unsetID {
			return nil
		}
	} else if now.Before(until) {
		return &budgetError{until}
	}
	// Reserve remaining REST calls for foreground work only when GitHub
	// has reported a low balance. Host cooldowns above apply to everyone.
	if host == apiHost && ctx.Value(backgroundKey{}) != nil && now.Before(b.reserveUntil) {
		return backgroundLimit(b.reserveUntil)
	}
	return nil
}

func resetTime(h http.Header, now time.Time, resource apiResource) time.Time {
	if epoch, err := strconv.ParseInt(h.Get(headerXRateLimitReset), decimalBase, epochBits); err == nil && epoch > now.Unix() {
		return time.Unix(epoch, noNanoseconds)
	}
	if resource == searchResource {
		return now.Add(time.Minute)
	}
	return now.Add(time.Hour)
}

func limitUntil(res *http.Response, now time.Time) time.Time {
	return resourceLimitUntil(res, now, apiResource(res.Header.Get(headerXRateLimitResource)))
}

func resourceLimitUntil(res *http.Response, now time.Time, resource apiResource) time.Time {
	h := res.Header
	retry := h.Get(headerRetryAfter)
	exhausted := h.Get(headerXRateLimitRemaining) == zeroText
	unavailable := res.StatusCode == http.StatusServiceUnavailable
	if !unavailable && res.StatusCode != http.StatusTooManyRequests && !(res.StatusCode == http.StatusForbidden && (retry != emptyString || exhausted)) {
		return time.Time{}
	}
	var until time.Time
	if sec, err := strconv.ParseUint(retry, decimalBase, retryBits); err == nil {
		until = now.Add(time.Duration(sec) * time.Second)
	} else if date, err := http.ParseTime(retry); err == nil {
		until = date
	}
	if unavailable || res.StatusCode == http.StatusForbidden && !exhausted {
		// Only a future Retry-After establishes a shared service cooldown.
		if !until.After(now) {
			return time.Time{}
		}
		return until
	}
	if exhausted {
		if reset := resetTime(h, now, resource); reset.After(until) {
			until = reset
		}
	}
	if !until.After(now) {
		return now.Add(time.Minute)
	}
	return until
}

func (b *requestBudget) observe(host string, res *http.Response, now time.Time) {
	b.observeFor(anonymousPrincipal, host, res, now)
}

func (b *requestBudget) observeFor(id int64, host string, res *http.Response, now time.Time) {
	b.observeResource(id, host, coreResource, res, now)
}

func (b *requestBudget) observeResource(id int64, host string, expected apiResource, res *http.Response, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	until := resourceLimitUntil(res, now, expected)
	if host == apiHost {
		resource := res.Header.Get(headerXRateLimitResource)
		if remaining, err := strconv.Atoi(res.Header.Get(headerXRateLimitRemaining)); err == nil && remaining >= exhaustedQuota && (resource == emptyString || resource == string(expected)) {
			reset := resetTime(res.Header, now, expected)
			limit, _ := strconv.Atoi(res.Header.Get(headerXRateLimitLimit))
			used, _ := strconv.Atoi(res.Header.Get(headerXRateLimitUsed))
			quotas := b.quotas(expected)
			if quotas == nil {
				quotas = make(map[int64]Quota)
				if expected == searchResource {
					b.search = quotas
				} else if expected == graphResource {
					b.graph = quotas
				} else {
					b.primary = quotas
				}
			}
			if old := quotas[id]; (id >= unsetID || remaining == exhaustedQuota) && (!old.Reset.After(now) || reset.After(old.Reset) || reset.Equal(old.Reset) && remaining <= old.Remaining) {
				quotas[id] = Quota{limit, remaining, used, reset}
				b.markChanged()
			}
			// A known primary reset belongs only to this principal and resource.
			// Retry-After still applies to all users of the service.
			if remaining == exhaustedQuota && (res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests) {
				service := &http.Response{StatusCode: http.StatusServiceUnavailable, Header: res.Header}
				until = limitUntil(service, now)
			}
		}
	}
	b.deferHost(host, until)
}

func (b *requestBudget) deferHost(host string, until time.Time) {
	if until.After(b.cooldown[host]) {
		if b.cooldown == nil {
			b.cooldown = make(map[string]time.Time)
		}
		b.cooldown[host] = until
		b.markChanged()
	}
}

// RoundTrip is called once per hop, including redirects and Service retries.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (send roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return send(r) }

type budgetTransport struct {
	budget *requestBudget
	next   http.RoundTripper
}

// A secondary limit may only be identified by the API error message.
// Inspect a bounded prefix and preserve it for ordinary permission errors.
func secondaryLimit(res *http.Response) bool {
	if (res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusTooManyRequests) || res.Body == nil || res.Header.Get(headerRetryAfter) != emptyString {
		return false
	}
	body := res.Body
	data, err := io.ReadAll(io.LimitReader(body, errorBodyLimit))
	res.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(data), body), body}
	var problem struct{ Message string }
	return err == nil && json.Unmarshal(data, &problem) == nil && strings.Contains(strings.ToLower(problem.Message), textSecondaryRateLimit)
}

func (t budgetTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := strings.ToLower(req.URL.Hostname())
	ctx := req.Context()
	release, err := t.budget.acquire(ctx, host)
	if err != nil {
		return nil, err
	}
	if err := t.budget.take(ctx, host, time.Now()); err != nil {
		release()
		return nil, err
	}
	res, err := t.next.RoundTrip(req)
	if err != nil {
		release()
		return nil, err
	}
	now := time.Now()
	resource := requestResource(ctx)
	t.budget.observeResource(principal(ctx), host, resource, res, now)
	if host == apiHost && secondaryLimit(res) {
		closeErr := res.Body.Close()
		t.budget.mu.Lock()
		t.budget.deferHost(host, now.Add(time.Minute))
		t.budget.mu.Unlock()
		release()
		return nil, errors.Join(&StatusError{Status: res.StatusCode}, t.budget.take(ctx, host, now), closeErr)
	}
	if res.Body != nil {
		res.Body = &cancelBody{ReadCloser: res.Body, cancel: sync.OnceFunc(release)}
	} else {
		release()
	}
	return res, nil
}

const (
	anonymousPrincipal   = 0
	backgroundSlot       = 1
	epochBits            = 64
	errorBodyLimit       = 4096
	exhaustedQuota       = 0
	minPathSlashes       = 4
	minimumReserve       = 15
	noNanoseconds        = 0
	requestPriorityCount = 2
	reserveDivisor       = 20
	reserveRounding      = 19
	retryBits            = 32
)
