package network

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAccountTransportIsolatedTLS(t *testing.T) {
	cert, roots := testCertificate(t, githubHost, apiHost)
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.ProtoMajor != 1 || r.Host != r.TLS.ServerName || r.Header.Get("Cookie") != "" {
			t.Error("unexpected protocol, Host or cookie")
		}
		if r.Host == apiHost {
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("X-GitHub-Api-Version") != "2026-03-10" {
				t.Error("API contract")
			}
			switch r.URL.Path {
			case "/user":
				w.Header().Set("X-GitHub-Api-Version-Selected", "2026-03-10")
				io.WriteString(w, "{}")
			case "/user/starred":
				if r.URL.Query().Get("per_page") != "100" || r.Header.Get("Accept") != "application/vnd.github.star+json" {
					t.Error("star query")
				}
				http.Redirect(w, r, "https://github.com/unexpected", 302)
			default:
				t.Error("unexpected endpoint")
			}
			return
		}
		if r.Host != githubHost || r.URL.Path != "/login/oauth/access_token" || r.URL.RawQuery != "" || r.Method != "POST" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.Header.Get("Accept") != "application/json" || r.ParseForm() != nil || r.PostForm.Get("client_secret") != "fixture&+%" {
			t.Error("OAuth contract")
		}
		switch r.PostForm.Get("code") {
		case "redirect":
			http.Redirect(w, r, "https://api.github.com/user", 307)
		case "oversize":
			io.WriteString(w, strings.Repeat("x", 65537))
		case "timeout":
			<-r.Context().Done()
		default:
			w.WriteHeader(503)
		}
	}))
	server.EnableHTTP2 = true
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	s := New(nil, false)
	defer s.Close()
	s.SetFallbackEnabled(true)
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("140.82.112.3")}, nil
	}
	s.dialSocket = func(ctx context.Context, n, a string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, server.Listener.Addr().String())
	}
	p := s.NewAccountTransport()
	if _, _, err := p.User(t.Context(), "fixture"); !errors.Is(err, ErrOAuthTransport) || calls.Load() != 0 {
		t.Fatal("accepted untrusted TLS")
	}
	p.transport.TLSClientConfig.RootCAs = roots
	if _, status, err := p.User(t.Context(), "fixture"); err != nil || status != 200 {
		t.Fatal(status, err)
	}
	if _, status, err := p.StarSample(t.Context(), "fixture"); err == nil || status != 302 {
		t.Fatal("followed API redirect")
	}
	for _, code := range []string{"redirect", "oversize", "unavailable", "timeout"} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		before := calls.Load()
		_, status, err := p.Token(ctx, url.Values{"code": {code}, "client_secret": {"fixture&+%"}})
		cancel()
		if calls.Load() != before+1 || (code == "unavailable" && status != 503) || (code != "unavailable" && err == nil) {
			t.Error(code, status, err)
		}
	}
	if calls.Load() != 6 || len(s.Observations()) != 0 {
		t.Fatal("extra request or diagnostic data")
	}
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	if _, _, err := p.User(t.Context(), "fixture"); err == nil || calls.Load() != 6 {
		t.Fatal("accepted private DNS answer")
	}
}
