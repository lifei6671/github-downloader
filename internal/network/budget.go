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

// DoIcon is the only path to Raw; callers resolve the README and image within
// the same repository and ref. Never forward credentials or follow redirects.
func (s *Service) DoIcon(req *http.Request) (*http.Response, error) {
	u := req.URL
	if req.Method != http.MethodGet || req.Body != nil || u == nil || u.Scheme != httpsScheme || u.Host != iconHost ||
		req.Host != iconHost || u.User != nil || u.RawQuery != emptyString || u.Fragment != emptyString || u.Opaque != emptyString ||
		path.Clean(u.Path) != u.Path || strings.Contains(u.Path, backslash) || strings.Count(u.Path, slash) < 4 {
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

type window []time.Time

func (w *window) available(now time.Time, limit int) time.Time {
	for len(*w) > 0 && !(*w)[0].After(now.Add(-time.Hour)) {
		*w = (*w)[1:]
	}
	if len(*w) >= limit {
		return (*w)[0].Add(time.Hour)
	}
	return time.Time{}
}

type requestBudget struct {
	mu              sync.Mutex
	api, web, icons window
	reserveUntil    time.Time
	cooldown        map[string]time.Time
	slots           [2]chan struct{}
	global          chan struct{}
	byHost          map[string]chan struct{}
	changed         chan struct{}
	flush           func()
}

const (
	maxRequests     = 8
	maxHostRequests = 3
)

// All transports, including isolated probes and redirected requests, share
// these slots. Wait for the narrower limit first so a busy CDN cannot
// consume every global slot while waiting for another connection.
func (b *requestBudget) acquire(ctx context.Context, host string) (func(), error) {
	b.mu.Lock()
	perHost := b.byHost[host]
	if perHost == nil {
		perHost = make(chan struct{}, maxHostRequests)
		b.byHost[host] = perHost
	}
	b.mu.Unlock()
	slots := []chan struct{}{perHost, b.global}
	if ctx.Value(backgroundKey{}) != nil {
		index := 0
		if host == apiHost {
			index = 1
		}
		slots = append([]chan struct{}{b.slots[index]}, slots...)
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
	if until := b.cooldown[host]; now.Before(until) {
		return &budgetError{until}
	}
	if ctx.Value(backgroundKey{}) == nil {
		return nil
	}
	if host == apiHost {
		if now.Before(b.reserveUntil) {
			return backgroundLimit(b.reserveUntil)
		}
		if until := b.api.available(now, 20); !until.IsZero() {
			return backgroundLimit(until)
		}
		b.api = append(b.api, now)
	} else {
		if until := b.web.available(now, 30); !until.IsZero() {
			return backgroundLimit(until)
		}
		if host == iconHost {
			if until := b.icons.available(now, 6); !until.IsZero() {
				return backgroundLimit(until)
			}
			b.icons = append(b.icons, now)
		}
		b.web = append(b.web, now)
	}
	b.markChanged()
	return nil
}

func resetTime(h http.Header, now time.Time) time.Time {
	if epoch, err := strconv.ParseInt(h.Get(headerXRateLimitReset), 10, 64); err == nil && epoch > now.Unix() {
		return time.Unix(epoch, 0)
	}
	return now.Add(time.Hour)
}

func limitUntil(res *http.Response, now time.Time) time.Time {
	h := res.Header
	retry := h.Get(headerRetryAfter)
	exhausted := h.Get(headerXRateLimitRemaining) == zeroText
	unavailable := res.StatusCode == http.StatusServiceUnavailable
	if !unavailable && res.StatusCode != 429 && !(res.StatusCode == 403 && (retry != emptyString || exhausted)) {
		return time.Time{}
	}
	var until time.Time
	if sec, err := strconv.ParseUint(retry, 10, 32); err == nil {
		until = now.Add(time.Duration(sec) * time.Second)
	} else if date, err := http.ParseTime(retry); err == nil {
		until = date
	}
	if unavailable {
		// Only a future Retry-After establishes a shared service cooldown.
		if !until.After(now) {
			return time.Time{}
		}
		return until
	}
	if exhausted {
		if reset := resetTime(h, now); reset.After(until) {
			until = reset
		}
	}
	if !until.After(now) {
		return now.Add(time.Minute)
	}
	return until
}

func (b *requestBudget) observe(host string, res *http.Response, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	until := limitUntil(res, now)
	if host == apiHost {
		if remaining, err := strconv.Atoi(res.Header.Get(headerXRateLimitRemaining)); err == nil && remaining >= 0 && remaining <= 15 {
			reset := resetTime(res.Header, now)
			if reset.After(b.reserveUntil) {
				b.reserveUntil = reset
				b.markChanged()
			}
			if remaining == 0 && reset.After(until) {
				until = reset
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
type budgetTransport struct {
	budget *requestBudget
	next   http.RoundTripper
}

// A secondary limit may only be identified by the API error message.
// Inspect a bounded prefix and preserve it for ordinary permission errors.
func secondaryLimit(res *http.Response) bool {
	if res.StatusCode != http.StatusForbidden || res.Body == nil || res.Header.Get(headerRetryAfter) != emptyString || res.Header.Get(headerXRateLimitRemaining) == zeroText {
		return false
	}
	body := res.Body
	data, err := io.ReadAll(io.LimitReader(body, 4096))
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
	if host == apiHost && secondaryLimit(res) {
		closeErr := res.Body.Close()
		until := time.Now().Add(time.Minute)
		t.budget.mu.Lock()
		t.budget.deferHost(host, until)
		t.budget.mu.Unlock()
		release()
		return nil, errors.Join(&StatusError{Status: res.StatusCode}, &budgetError{until}, closeErr)
	}
	t.budget.observe(host, res, time.Now())
	if res.Body != nil {
		res.Body = &cancelBody{ReadCloser: res.Body, cancel: sync.OnceFunc(release)}
	} else {
		release()
	}
	return res, nil
}
