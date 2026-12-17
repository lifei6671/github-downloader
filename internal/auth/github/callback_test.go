package github

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPKCE(t *testing.T) {
	if challenge(sampleDBjftJeZ4CVPMB92K27UhbUJU1P1R) != sampleE9Melhoa2OwvFrEMTJguCHaoeK1T8URWbuGJSstwCM {
		t.Fatal(msgRFC7636S256)
	}
	a, b := randomValue(), randomValue()
	if a == b || len(a) != wantCount43 || strings.ContainsAny(a+b, sampleTestPKCE) {
		t.Fatal(msgInvalidNonce)
	}
}

func TestCallbackRejectsThenConsumesOnce(t *testing.T) {
	var calls atomic.Int32
	c := &callback{host: sample12700154321, state: sampleValid, language: sampleEn, done: make(chan error, signalBuffer), exchange: func(code string) error {
		if code != sampleSecret {
			t.Error(msgWrongCode)
		}
		calls.Add(singleIncrement)
		return nil
	}}
	request := func() *http.Request {
		r := httptest.NewRequest(sampleGET, pathOauthCallbackStateValidCodeSecret, nil)
		r.Host = c.host
		r.RemoteAddr = sample12700156789
		return r
	}
	for _, alter := range []func(*http.Request){
		func(r *http.Request) { r.Host = sampleLocalhost54321 },
		func(r *http.Request) { r.RemoteAddr = sample19202180 },
		func(r *http.Request) { r.Method = samplePOST },
		func(r *http.Request) { r.URL.Path += sampleSlash },
		func(r *http.Request) { r.URL.RawPath = pathOauth63Allback },
		func(r *http.Request) { r.URL.RawQuery = sampleCodeSecret },
		func(r *http.Request) { r.URL.RawQuery = sampleStateInvalidCodeSecret },
		func(r *http.Request) { r.URL.RawQuery += sampleCodeSecretCallback },
		func(r *http.Request) { r.URL.RawQuery += sampleStateValid },
		func(r *http.Request) { r.URL.RawQuery += sampleErrorDenied },
		func(r *http.Request) { r.URL.RawQuery += urlExampleOrg },
		func(r *http.Request) { r.URL.RawQuery += formatExtraZZ },
		func(r *http.Request) { r.URL.RawQuery += strings.Repeat(sampleA, sampleSize8192) },
	} {
		r, w := request(), httptest.NewRecorder()
		alter(r)
		c.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), sampleSecret) || w.Header().Get(headerCacheControl) != noStore || w.Header().Get(headerReferrerPolicy) != noReferrer || w.Header().Get(headerCSP) == emptyString {
			t.Fatal(msgInvalidCallbackAcceptedOrReflected)
		}
	}
	var wg sync.WaitGroup
	for range sampleCount12 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			c.ServeHTTP(w, request())
			if w.Code != http.StatusOK && w.Code != http.StatusConflict {
				t.Error(w.Code)
			}
		})
	}
	wg.Wait()
	if calls.Load() != singleIncrement || <-c.done != nil {
		t.Fatal(msgCallbackNotConsumedExactlyOnce)
	}
}

func TestAuthorizeLoopback(t *testing.T) {
	cfg := Config{sampleFixture, sampleNotReal}
	var lastState, lastChallenge string
	for _, mode := range []string{sampleOk, sampleDenied, sampleCancel, sampleOpen, sampleTimeout, sampleExchange, sampleClient} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), testSeconds3*time.Second)
			defer cancel()
			if mode == sampleTimeout {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, testMilliseconds80*time.Millisecond)
				defer stop()
			}
			var query url.Values
			var redirect *url.URL
			var calls int
			ready := make(chan struct{})
			err := cfg.Authorize(ctx, sampleEn, func(raw string) error {
				u, e := url.Parse(raw)
				if e != nil {
					t.Fatal(e)
				}
				query = u.Query()
				redirect, e = url.Parse(query.Get(paramRedirectURI))
				if e != nil || redirect.Hostname() != sample127001 || redirect.Port() == emptyString || redirect.Path != callbackPath || redirect.Scheme != sampleHttp ||
					u.Host != sampleGithubCom || u.Scheme != sampleHttps || u.Path != pathLoginOauthAuthorize || query.Get(paramScope) != offlineScope ||
					query.Get(paramChallengeMethod) != challengeMethod || query.Get(paramState) == lastState || query.Get(paramChallenge) == lastChallenge || strings.Contains(raw, cfg.Secret) {
					t.Fatal(msgInvalidBrowserURL)
				}
				lastState, lastChallenge = query.Get(paramState), query.Get(paramChallenge)
				close(ready)
				switch mode {
				case sampleCancel:
					cancel()
					return nil
				case sampleOpen:
					return errors.New(raw)
				case sampleTimeout:
					return nil
				}
				target := redirect.String() + sampleState + query.Get(paramState) + formatCodeSecretIssHttps3A
				if mode == sampleDenied {
					target = strings.Replace(target, sampleCodeSecret, sampleErrorAccessDeniedErrorDescriptionSecret, sampleCount1)
				}
				client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
				res, e := client.Get(target)
				if e != nil {
					t.Fatal(msgLoopbackCallbackFailed)
				}
				defer res.Body.Close()
				body, e := io.ReadAll(res.Body)
				if mode == sampleClient && !strings.Contains(string(body), sampleClientID) {
					t.Error(msgMissingRemediation)
				}
				if e != nil || strings.Contains(string(body), sampleSecret) || (res.StatusCode == http.StatusOK) != (mode == sampleOk) {
					t.Error(msgCallbackResult)
				}
				return nil
			}, func(_ context.Context, form url.Values) error {
				<-ready
				calls++
				if form.Get(paramClientID) != cfg.ID || form.Get(paramClientSecret) != cfg.Secret || form.Get(paramCode) != sampleSecret || form.Get(paramRedirectURI) != redirect.String() || challenge(form.Get(paramVerifier)) != query.Get(paramChallenge) {
					t.Error(msgExchangeMismatch)
				}
				if mode == sampleExchange {
					return ErrToken
				}
				if mode == sampleClient {
					return ErrClient
				}
				return nil
			})
			want := map[string]error{sampleDenied: ErrDenied, sampleCancel: context.Canceled, sampleOpen: ErrBrowser, sampleTimeout: context.DeadlineExceeded, sampleExchange: ErrToken, sampleClient: ErrClient}[mode]
			if !errors.Is(err, want) || (calls == wantCount1) != (mode == sampleOk || mode == sampleExchange || mode == sampleClient) {
				t.Fatal(mode, err, calls)
			}
			conn, e := net.DialTimeout(loopbackNetwork, redirect.Host, testMilliseconds100*time.Millisecond)
			if e == nil {
				conn.Close()
				t.Fatal(msgListenerSurvivedAuthorization)
			}
		})
	}
}

const (
	formatCodeSecretIssHttps3A                       = "&code=secret&iss=https%3A%2F%2Fgithub.com%2Flogin%2Foauth"
	formatExtraZZ                                    = "&extra=%ZZ"
	msgCallbackNotConsumedExactlyOnce                = "callback not consumed exactly once"
	msgCallbackResult                                = "callback result"
	msgExchangeMismatch                              = "exchange mismatch"
	msgInvalidBrowserURL                             = "invalid browser URL"
	msgInvalidCallbackAcceptedOrReflected            = "invalid callback accepted or reflected"
	msgInvalidNonce                                  = "invalid nonce"
	msgListenerSurvivedAuthorization                 = "listener survived authorization"
	msgLoopbackCallbackFailed                        = "loopback callback failed"
	msgMissingRemediation                            = "missing remediation"
	msgRFC7636S256                                   = "RFC 7636 S256"
	msgWrongCode                                     = "wrong code"
	pathLoginOauthAuthorize                          = "/login/oauth/authorize"
	pathOauth63Allback                               = "/oauth/%63allback"
	pathOauthCallbackStateValidCodeSecret            = "/oauth/callback?state=valid&code=secret"
	sample127001                                     = "127.0.0.1"
	sample19202180                                   = "192.0.2.1:80"
	sample12700154321                                = "127.0.0.1:54321"
	sample12700156789                                = "127.0.0.1:56789"
	sampleA                                          = "a"
	sampleCancel                                     = "cancel"
	sampleClient                                     = "client"
	sampleClientID                                   = "Client ID"
	sampleCodeSecret                                 = "code=secret"
	sampleCodeSecretCallback                         = "&code=secret"
	sampleDBjftJeZ4CVPMB92K27UhbUJU1P1R              = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	sampleDenied                                     = "denied"
	sampleE9Melhoa2OwvFrEMTJguCHaoeK1T8URWbuGJSstwCM = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	sampleErrorAccessDeniedErrorDescriptionSecret    = "error=access_denied&error_description=secret"
	sampleErrorDenied                                = "&error=denied"
	sampleExchange                                   = "exchange"
	sampleGET                                        = "GET"
	sampleGithubCom                                  = "github.com"
	sampleHttp                                       = "http"
	sampleHttps                                      = "https"
	sampleLocalhost54321                             = "localhost:54321"
	sampleNotReal                                    = "not-real"
	sampleOk                                         = "ok"
	sampleOpen                                       = "open"
	samplePOST                                       = "POST"
	sampleSecret                                     = "secret"
	sampleSlash                                      = "/"
	sampleStateInvalidCodeSecret                     = "state=invalid&code=secret"
	sampleStateValid                                 = "&state=valid"
	sampleTestPKCE                                   = "+/="
	sampleTimeout                                    = "timeout"
	sampleValid                                      = "valid"
	singleIncrement                                  = 1
	urlExampleOrg                                    = "&iss=https://example.org"
)
