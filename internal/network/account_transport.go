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
	"strings"
	"sync/atomic"
	"time"
)

// AccountTransport never shares connections with anonymous or relay requests.
type AccountTransport struct {
	service   *Service
	transport *http.Transport
}

func (s *Service) NewAccountTransport() *AccountTransport {
	// Force a new HTTP/1.1 connection even for a refresh. A lost response
	// cannot be disambiguated from a completed rotation. Use the transport's
	// own TLS handshake so the advertised ALPN matches its enabled protocols.
	t := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return s.connectProbe(ctx, network, address, false, &endpointProbe{direct: true})
		},
		DisableKeepAlives:      true,
		Protocols:              new(http.Protocols),
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	t.Protocols.SetHTTP1(true)
	return &AccountTransport{s, t}
}

var ErrOAuthTransport = errors.New("OAuth request failed or result unknown")

func (p *AccountTransport) Token(ctx context.Context, form url.Values) ([]byte, int, error) {
	return p.send(ctx, "https://github.com/login/oauth/access_token", form, "", "application/json", 64<<10, nil)
}

func (p *AccountTransport) User(ctx context.Context, token string) ([]byte, int, error) {
	// Before /user there is no trusted account ID. Keep this response out
	// of the anonymous allowance, then associate it with the verified ID.
	h := make(http.Header)
	data, status, err := p.send(context.WithValue(ctx, principalKey{}, int64(-1)), "https://api.github.com/user", nil, token, "application/vnd.github+json", 64<<10, h)
	var user struct{ ID int64 }
	if err == nil && status == 200 && json.Unmarshal(data, &user) == nil && user.ID > 0 {
		p.service.budget.observeFor(user.ID, apiHost, &http.Response{Header: h, StatusCode: status}, time.Now())
	}
	return data, status, err
}

func (p *AccountTransport) StarSample(ctx context.Context, token string) ([]byte, int, error) {
	return p.send(context.WithValue(ctx, principalKey{}, int64(-1)), "https://api.github.com/user/starred?per_page=100&page=1&sort=created&direction=desc", nil, token, "application/vnd.github.star+json", 16<<20, nil)
}

func (p *AccountTransport) send(ctx context.Context, endpoint string, form url.Values, token, accept string, limit int64, out http.Header) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	} else if token == "" {
		return nil, 0, ErrOAuthTransport
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, 0, ErrOAuthTransport
	}
	req.GetBody = nil
	req.Header.Set(headerAccept, accept)
	req.Header.Set(headerUserAgent, userAgent)
	if method == http.MethodPost {
		req.Header.Set(headerContentType, "application/x-www-form-urlencoded")
	} else {
		req.Header.Set(headerAuthorization, "Bearer "+token)
		req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	}
	var connected atomic.Bool
	if form != nil {
		req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}))
	}
	res, err := (budgetTransport{&p.service.budget, p.transport}).RoundTrip(req)
	if err != nil {
		if errors.Is(err, ErrBudget) {
			if errors.Is(err, ErrBackgroundBudget) {
				return nil, 0, backgroundLimit(RetryAt(err))
			}
			return nil, 0, &budgetError{RetryAt(err)}
		}
		if form != nil && !connected.Load() {
			return nil, 0, ErrNotSent
		}
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, ErrOAuthTransport
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if res.Body.Close() != nil || err != nil || int64(len(data)) > limit {
		return nil, res.StatusCode, ErrOAuthTransport
	}
	if res.StatusCode/100 == 3 {
		return nil, res.StatusCode, ErrAccountEndpoint
	}
	if method == http.MethodGet && res.StatusCode == 200 && res.Header.Get("X-GitHub-Api-Version-Selected") != "2026-03-10" {
		return nil, res.StatusCode, errors.New("unexpected GitHub API version")
	}
	if scope := res.Header.Get("X-OAuth-Scopes"); scope != "" && scope != "offline_access" {
		return nil, res.StatusCode, errors.New("unexpected account scopes")
	}
	if out != nil {
		for _, k := range []string{"Link", "Retry-After", "X-RateLimit-Remaining", "X-RateLimit-Limit", "X-RateLimit-Used", "X-RateLimit-Reset", "X-RateLimit-Resource"} {
			if v := res.Header.Values(k); len(v) > 0 {
				out[http.CanonicalHeaderKey(k)] = v
			}
		}
	}
	return data, res.StatusCode, nil
}
