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
	if challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk") != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatal("RFC 7636 S256")
	}
	a, b := randomValue(), randomValue()
	if a == b || len(a) != 43 || strings.ContainsAny(a+b, "+/=") {
		t.Fatal("invalid nonce")
	}
}

func TestCallbackRejectsThenConsumesOnce(t *testing.T) {
	var calls atomic.Int32
	c := &callback{host: "127.0.0.1:54321", state: "valid", language: "en", done: make(chan error, 1), exchange: func(code string) error {
		if code != "secret" {
			t.Error("wrong code")
		}
		calls.Add(1)
		return nil
	}}
	request := func() *http.Request {
		r := httptest.NewRequest("GET", "/oauth/callback?state=valid&code=secret", nil)
		r.Host = c.host
		r.RemoteAddr = "127.0.0.1:56789"
		return r
	}
	for _, alter := range []func(*http.Request){
		func(r *http.Request) { r.Host = "localhost:54321" },
		func(r *http.Request) { r.RemoteAddr = "192.0.2.1:80" },
		func(r *http.Request) { r.Method = "POST" },
		func(r *http.Request) { r.URL.Path += "/" },
		func(r *http.Request) { r.URL.RawPath = "/oauth/%63allback" },
		func(r *http.Request) { r.URL.RawQuery = "code=secret" },
		func(r *http.Request) { r.URL.RawQuery = "state=invalid&code=secret" },
		func(r *http.Request) { r.URL.RawQuery += "&code=secret" },
		func(r *http.Request) { r.URL.RawQuery += "&state=valid" },
		func(r *http.Request) { r.URL.RawQuery += "&error=denied" },
		func(r *http.Request) { r.URL.RawQuery += "&iss=https://example.org" },
		func(r *http.Request) { r.URL.RawQuery += "&extra=%ZZ" },
		func(r *http.Request) { r.URL.RawQuery += strings.Repeat("a", 8192) },
	} {
		r, w := request(), httptest.NewRecorder()
		alter(r)
		c.ServeHTTP(w, r)
		if w.Code != 400 || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatal("invalid callback accepted or reflected")
		}
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			c.ServeHTTP(w, request())
			if w.Code != 200 && w.Code != 409 {
				t.Error(w.Code)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 || <-c.done != nil {
		t.Fatal("callback not consumed exactly once")
	}
}

func TestAuthorizeLoopback(t *testing.T) {
	cfg := Config{"fixture", "not-real"}
	var lastState, lastChallenge string
	for _, mode := range []string{"ok", "denied", "cancel", "open", "timeout", "exchange", "client"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if mode == "timeout" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 80*time.Millisecond)
				defer stop()
			}
			var query url.Values
			var redirect *url.URL
			var calls int
			ready := make(chan struct{})
			err := cfg.Authorize(ctx, "en", func(raw string) error {
				u, e := url.Parse(raw)
				if e != nil {
					t.Fatal(e)
				}
				query = u.Query()
				redirect, e = url.Parse(query.Get("redirect_uri"))
				if e != nil || redirect.Hostname() != "127.0.0.1" || redirect.Port() == "" || redirect.Path != callbackPath || redirect.Scheme != "http" ||
					u.Host != "github.com" || u.Scheme != "https" || u.Path != "/login/oauth/authorize" || query.Get("scope") != "offline_access" ||
					query.Get("code_challenge_method") != "S256" || query.Get("state") == lastState || query.Get("code_challenge") == lastChallenge || strings.Contains(raw, cfg.Secret) {
					t.Fatal("invalid browser URL")
				}
				lastState, lastChallenge = query.Get("state"), query.Get("code_challenge")
				close(ready)
				switch mode {
				case "cancel":
					cancel()
					return nil
				case "open":
					return errors.New(raw)
				case "timeout":
					return nil
				}
				target := redirect.String() + "?state=" + query.Get("state") + "&code=secret&iss=https%3A%2F%2Fgithub.com%2Flogin%2Foauth"
				if mode == "denied" {
					target = strings.Replace(target, "code=secret", "error=access_denied&error_description=secret", 1)
				}
				client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
				res, e := client.Get(target)
				if e != nil {
					t.Fatal("loopback callback failed")
				}
				defer res.Body.Close()
				body, e := io.ReadAll(res.Body)
				if mode == "client" && !strings.Contains(string(body), "Client ID") {
					t.Error("missing remediation")
				}
				if e != nil || strings.Contains(string(body), "secret") || (res.StatusCode == 200) != (mode == "ok") {
					t.Error("callback result")
				}
				return nil
			}, func(_ context.Context, form url.Values) error {
				<-ready
				calls++
				if form.Get("client_id") != cfg.ID || form.Get("client_secret") != cfg.Secret || form.Get("code") != "secret" || form.Get("redirect_uri") != redirect.String() || challenge(form.Get("code_verifier")) != query.Get("code_challenge") {
					t.Error("exchange mismatch")
				}
				if mode == "exchange" {
					return ErrToken
				}
				if mode == "client" {
					return ErrClient
				}
				return nil
			})
			want := map[string]error{"denied": ErrDenied, "cancel": context.Canceled, "open": ErrBrowser, "timeout": context.DeadlineExceeded, "exchange": ErrToken, "client": ErrClient}[mode]
			if !errors.Is(err, want) || (calls == 1) != (mode == "ok" || mode == "exchange" || mode == "client") {
				t.Fatal(mode, err, calls)
			}
			conn, e := net.DialTimeout("tcp4", redirect.Host, 100*time.Millisecond)
			if e == nil {
				conn.Close()
				t.Fatal("listener survived authorization")
			}
		})
	}
}
