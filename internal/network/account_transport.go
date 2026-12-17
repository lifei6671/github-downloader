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
		TLSHandshakeTimeout:    handshakeSeconds * time.Second,
		ResponseHeaderTimeout:  responseHeaderSeconds * time.Second,
		MaxResponseHeaderBytes: headerLimitKiB << kibShift,
	}
	t.Protocols.SetHTTP1(true)
	return &AccountTransport{s, t}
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
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, noHTTPStatus, ErrOAuthTransport
	}
	req.GetBody = nil
	req.Header.Set(headerAccept, string(accept))
	req.Header.Set(headerUserAgent, userAgent)
	if method == http.MethodPost {
		req.Header.Set(headerContentType, formMediaType)
	} else {
		req.Header.Set(headerAuthorization, bearerPrefix+token)
		req.Header.Set(headerAPIVersion, githubAPIVersion)
	}
	var connected atomic.Bool
	if form != nil {
		req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}))
	}
	res, err := (budgetTransport{&p.service.budget, p.transport}).RoundTrip(req)
	if err != nil {
		if errors.Is(err, ErrBudget) {
			if errors.Is(err, ErrBackgroundBudget) {
				return nil, noHTTPStatus, backgroundLimit(RetryAt(err))
			}
			return nil, noHTTPStatus, &budgetError{RetryAt(err)}
		}
		if form != nil && !connected.Load() {
			return nil, noHTTPStatus, ErrNotSent
		}
		if ctx.Err() != nil {
			return nil, noHTTPStatus, ctx.Err()
		}
		return nil, noHTTPStatus, ErrOAuthTransport
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+overflowByte))
	if res.Body.Close() != nil || err != nil {
		return nil, res.StatusCode, ErrOAuthTransport
	}
	if int64(len(data)) > limit {
		if ctx.Value(subscriptionRequest{}) != nil && res.StatusCode == http.StatusOK {
			return nil, res.StatusCode, ErrSubscriptionPageSize
		}
		return nil, res.StatusCode, ErrOAuthTransport
	}
	if res.StatusCode/statusClassDivisor == redirectClass {
		return nil, res.StatusCode, ErrAccountEndpoint
	}
	if method == http.MethodGet && res.StatusCode == http.StatusOK && res.Header.Get(headerSelectedVersion) != githubAPIVersion {
		return nil, res.StatusCode, errors.New(errMsgAPIVersion)
	}
	if scope := res.Header.Get(headerScopes); scope != emptyString && scope != offlineScope {
		return nil, res.StatusCode, errors.New(errMsgScopes)
	}
	if out != nil {
		for _, k := range []string{headerLink, headerRetryAfter, headerXRateLimitRemaining, headerXRateLimitLimit, headerXRateLimitUsed, headerXRateLimitReset, headerXRateLimitResource} {
			if v := res.Header.Values(k); len(v) > emptyCount {
				out[http.CanonicalHeaderKey(k)] = v
			}
		}
	}
	return data, res.StatusCode, nil
}

const (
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
