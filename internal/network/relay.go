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
		{RelayID, "GH-Proxy", RelayHost, "gh-proxy", RelayPolicyURL},
		{"gh-proxy-cdn", "GH-Proxy CDN", "cdn.gh-proxy.org", "gh-proxy", RelayPolicyURL},
		{"gh-proxy-edgeone", "GH-Proxy EdgeOne", "edgeone.gh-proxy.org", "gh-proxy", RelayPolicyURL},
		{"ghproxy-net", "GHProxy.net", "ghproxy.net", "ghproxy-net", "https://ghproxy.net/"},
	}
}

func RelayName(id string) string {
	for _, source := range RelaySources() {
		if source.ID == id {
			return source.Name
		}
	}
	return ""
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
	status  RelayStatus
	slot    chan struct{}
	cooling time.Time
}

func (s *Service) RelayStatuses() []RelayStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]RelayStatus, 0, len(s.relays))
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
		slot := make(chan struct{}, 1)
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
	t.TLSHandshakeTimeout = 5 * time.Second
	t.ResponseHeaderTimeout = 10 * time.Second
	t.MaxConnsPerHost = 1
	t.MaxIdleConns = 4
	t.MaxResponseHeaderBytes = 64 << 10
	s.relayTransport = t
	s.relayClient = &http.Client{Transport: t, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || validateRelayURL(req.URL) != nil || req.URL.Host != via[0].URL.Host || req.URL.EscapedPath() != via[0].URL.EscapedPath() {
			return errors.New("relay redirect refused")
		}
		return nil
	}}
}

func validateRelayURL(u *url.URL) error {
	if u == nil || u.Scheme != "https" || !relayHost(u.Host) || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("unsupported relay endpoint")
	}
	inner, err := url.Parse(strings.TrimPrefix(u.EscapedPath(), "/"))
	if err != nil || inner.Host != "github.com" {
		return errors.New("invalid relay asset path")
	}
	return validateOriginalAsset(inner)
}
func validateOriginalAsset(u *url.URL) error {
	if ValidateURL(u) != nil || u.Host != "github.com" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("expected original public asset URL")
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) < 6 || p[0] == "" || p[1] == "" || p[2] != "releases" || p[3] != "download" || p[len(p)-1] == "" {
		return errors.New("not a Release asset path")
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
	SHA256           string
	AfterBodyFailure bool
	FailedSource     string
}

// DoAsset keeps official priority and only crosses sources for trusted full digests.
func (s *Service) DoAsset(req *http.Request, policy AssetPolicy) (res *http.Response, sourceID string, err error) {
	eligible := s.FallbackEnabled() && (req.Method == http.MethodGet || req.Method == http.MethodHead) && policy.SHA256 != "" && validateOriginalAsset(req.URL) == nil && req.Header.Get("Authorization") == "" && req.Header.Get("Cookie") == "" && req.Context().Err() == nil
	allowed := policy.AfterBodyFailure
	if !eligible || !policy.AfterBodyFailure {
		res, err = s.Do(req)
		allowed = err != nil
		if res != nil {
			allowed = (&StatusError{Status: res.StatusCode}).Retryable()
		}
	}
	if !allowed || !eligible || req.Context().Err() != nil {
		return res, "official", err
	}
	if res != nil {
		res.Body.Close()
	}
	if policy.AfterBodyFailure && RelayName(policy.FailedSource) != "" {
		s.mu.Lock()
		state := s.relays[policy.FailedSource]
		state.status.Error = "body_failed"
		state.status.RangeReadable = false
		state.status.CoolingUntil = time.Now().Add(time.Minute)
		s.mu.Unlock()
	}
	// Each compiled endpoint is attempted at most once, under the caller context.
	// Try idle operators first; queue only if every eligible operator is busy.
	sources := RelaySources()
	s.mu.Lock()
	preferred := s.relayPreferred
	s.mu.Unlock()
	for i, source := range sources {
		if source.ID == preferred {
			sources = append([]RelaySource{source}, append(sources[:i], sources[i+1:]...)...)
			break
		}
	}
	lastSource := "official"
	for len(sources) > 0 {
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
			skip := time.Now().Before(state.status.CoolingUntil) || time.Now().Before(group.cooling)
			enabled := s.relayEnabled
			s.mu.Unlock()
			if !enabled {
				return nil, lastSource, errors.New("attachment fallback disabled")
			}
			if skip {
				continue
			}
			lastSource = source.ID
			res, err = s.requestRelay(req, source, false, false)
			if errors.Is(err, errRelayBusy) {
				pending = append(pending, source)
				continue
			}
			if err != nil {
				continue
			}
			if res.StatusCode == 200 || res.StatusCode == 206 {
				return res, source.ID, nil
			}
			// A missing resource only rejects this endpoint. Limits and access denials
			// stop all aliases of that operator, while independent operators remain usable.
			if res.StatusCode == 404 || res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 429 || (&StatusError{Status: res.StatusCode}).Retryable() {
				err = &StatusError{Status: res.StatusCode}
				res.Body.Close()
				continue
			}
			return res, source.ID, nil
		}
		if len(pending) == 0 {
			break
		}
		select {
		case <-wake:
		case <-req.Context().Done():
			return nil, lastSource, req.Context().Err()
		}
		sources = pending
	}
	if err == nil || errors.Is(err, errRelayBusy) {
		err = errors.New("no available attachment fallback")
	}
	return nil, lastSource, err
}

func (s *Service) wakeRelaysLocked() { close(s.relayWake); s.relayWake = make(chan struct{}) }

var errRelayBusy = errors.New("attachment fallback busy")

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
	blocked := (!probe && !s.relayEnabled) || time.Now().Before(group.cooling) || (!probe && time.Now().Before(state.status.CoolingUntil))
	s.mu.Unlock()
	if blocked {
		release()
		return nil, errors.New("attachment fallback disabled or cooling down")
	}
	u, err := url.Parse("https://" + source.Host + "/" + req.URL.String())
	if err != nil || validateRelayURL(u) != nil {
		release()
		return nil, errors.New("invalid attachment relay URL")
	}
	ctx, cancel := context.WithCancel(req.Context())
	timer := time.AfterFunc(12*time.Second, cancel)
	proxyReq, _ := http.NewRequestWithContext(ctx, req.Method, u.String(), nil)
	for _, name := range []string{"Range", "If-Range"} {
		if value := req.Header.Get(name); value != "" {
			proxyReq.Header.Set(name, value)
		}
	}
	proxyReq.Header.Set("Accept-Encoding", "identity")
	proxyReq.Header.Set("User-Agent", "GitHub-Downloader")
	start := time.Now()
	res, err := s.relayClient.Do(proxyReq)
	timer.Stop()
	if err != nil && req.Context().Err() == nil && ctx.Err() != nil {
		err = context.DeadlineExceeded
	}
	o := Observation{Host: source.Host, Route: "third-party", Duration: time.Since(start)}
	s.mu.Lock()
	state.status.CheckedAt = time.Now()
	state.status.RangeReadable = false
	state.status.Error = ""
	state.status.Status = 0
	if err != nil {
		state.status.Error = "request_failed"
		if req.Context().Err() == nil {
			state.status.CoolingUntil = time.Now().Add(time.Minute)
		}
	} else {
		state.status.Status = res.StatusCode
		o.Status = res.StatusCode
		if res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 429 || res.StatusCode == 503 {
			group.cooling = retryAfter(res.Header.Get("Retry-After"))
		} else if (&StatusError{Status: res.StatusCode}).Retryable() {
			state.status.CoolingUntil = time.Now().Add(time.Minute)
		}
	}
	s.mu.Unlock()
	if err != nil {
		cancel()
		release()
		o.Error = "request_failed"
		s.record(o)
		return nil, fmt.Errorf("attachment fallback %s failed: %w", source.ID, safeError(err))
	}
	s.record(o)
	res.Body = &relayBody{ReadCloser: res.Body, done: func() { cancel(); release() }, complete: func() {
		if probe || (res.StatusCode != 200 && res.StatusCode != 206) {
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
	if duration, err := time.ParseDuration(value + "s"); err == nil && time.Now().Add(duration).After(until) {
		return time.Now().Add(duration)
	}
	return until
}

// ProbeRelay is an explicit small Range check, not a full-file integrity claim.
// It uses the same endpoint, TLS, concurrency and cooldown policy as downloads.
func (s *Service) ProbeRelay(ctx context.Context, id string) error {
	for _, source := range RelaySources() {
		if source.ID == id {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://github.com/jqlang/jq/releases/download/jq-1.8.2/jq-1.8.2.tar.gz", nil)
			req.Header.Set("Range", "bytes=0-16383")
			res, err := s.requestRelay(req, source, true, true)
			if err == nil {
				defer res.Body.Close()
				if res.StatusCode != 206 || res.Header.Get("Content-Range") != "bytes 0-16383/1959950" {
					err = errors.New("relay Range check failed")
				} else {
					var data []byte
					data, err = io.ReadAll(io.LimitReader(res.Body, 16385))
					sum := sha256.Sum256(data)
					if err == nil && (len(data) != 16384 || hex.EncodeToString(sum[:]) != "3097ab4cfd37421e22c5607a0bbe81f7049de512b26fa1c1bb35377596742400") {
						err = errors.New("relay Range content mismatch")
					}
				}
			}
			s.mu.Lock()
			state := s.relays[id]
			state.status.RangeReadable = err == nil
			if err != nil {
				state.status.Error = "probe_failed"
			}
			s.mu.Unlock()
			return err
		}
	}
	return errors.New("unknown attachment fallback")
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
