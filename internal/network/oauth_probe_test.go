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
		calls.Add(singleIncrement)
		if r.ProtoMajor != wantCount1 || r.Host != r.TLS.ServerName || r.Header.Get(headerCookie) != emptyString {
			t.Error(msgUnexpectedProtocolHostOrCookie)
		}
		if r.Host == apiHost {
			if r.Method != sampleGET || r.Header.Get(headerAuthorization) != sampleBearerFixture || r.Header.Get(headerAPIVersion) != testListVersion {
				t.Error(msgAPIContract)
			}
			switch r.URL.Path {
			case userPath:
				w.Header().Set(testListVersionField, testListVersion)
				io.WriteString(w, emptyObject)
			case starredAPIPath:
				if r.URL.Query().Get(pageSizeParam) != text100 || r.Header.Get(headerAccept) != string(starredJSON) {
					t.Error(msgStarQuery)
				}
				http.Redirect(w, r, urlGithubComUnexpected, http.StatusFound)
			default:
				t.Error(msgUnexpectedEndpoint)
			}
			return
		}
		if r.Host != githubHost || r.URL.Path != pathLoginOauthAccessToken || r.URL.RawQuery != emptyString || r.Method != samplePOST || r.Header.Get(headerAuthorization) != emptyString ||
			r.Header.Get(headerContentType) != formMediaType || r.Header.Get(headerAccept) != string(jsonMediaType) || r.ParseForm() != nil || r.PostForm.Get(sampleClientSecret) != formatFixture {
			t.Error(msgOAuthContract)
		}
		switch r.PostForm.Get(sampleCode) {
		case sampleRedirect:
			http.Redirect(w, r, userURL, http.StatusTemporaryRedirect)
		case sampleOversize:
			io.WriteString(w, strings.Repeat(sampleX, sampleSize65537))
		case sampleTimeout:
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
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
		return []netip.Addr{netip.MustParseAddr(sample140821123)}, nil
	}
	s.dialSocket = func(ctx context.Context, n, a string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, server.Listener.Addr().String())
	}
	p := s.NewAccountTransport()
	if _, _, err := p.User(t.Context(), testListCredential); !errors.Is(err, ErrOAuthTransport) || calls.Load() != wantCount0 {
		t.Fatal(msgAcceptedUntrustedTLS)
	}
	p.transport.TLSClientConfig.RootCAs = roots
	if _, status, err := p.User(t.Context(), testListCredential); err != nil || status != http.StatusOK {
		t.Fatal(status, err)
	}
	if _, status, err := p.StarSample(t.Context(), testListCredential); err == nil || status != http.StatusFound {
		t.Fatal(msgFollowedAPIRedirect)
	}
	for _, code := range []string{sampleRedirect, sampleOversize, sampleUnavailable, sampleTimeout} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		before := calls.Load()
		_, status, err := p.Token(ctx, url.Values{sampleCode: {code}, sampleClientSecret: {formatFixture}})
		cancel()
		if calls.Load() != before+singleIncrement || (code == sampleUnavailable && status != http.StatusServiceUnavailable) || (code != sampleUnavailable && err == nil) {
			t.Error(code, status, err)
		}
	}
	if calls.Load() != wantCount6 || len(s.Observations()) != emptyCount {
		t.Fatal(msgExtraRequestOrDiagnosticData)
	}
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test127001)}, nil
	}
	if _, _, err := p.User(t.Context(), testListCredential); err == nil || calls.Load() != wantCount6 {
		t.Fatal(msgAcceptedPrivateDNSAnswer)
	}
}

const (
	formatFixture                     = "fixture&+%"
	msgAPIContract                    = "API contract"
	msgAcceptedPrivateDNSAnswer       = "accepted private DNS answer"
	msgAcceptedUntrustedTLS           = "accepted untrusted TLS"
	msgExtraRequestOrDiagnosticData   = "extra request or diagnostic data"
	msgFollowedAPIRedirect            = "followed API redirect"
	msgOAuthContract                  = "OAuth contract"
	msgStarQuery                      = "star query"
	msgUnexpectedEndpoint             = "unexpected endpoint"
	msgUnexpectedProtocolHostOrCookie = "unexpected protocol, Host or cookie"
	pathLoginOauthAccessToken         = "/login/oauth/access_token"
	sample140821123                   = "140.82.112.3"
	sampleBearerFixture               = "Bearer fixture"
	sampleClientSecret                = "client_secret"
	sampleCode                        = "code"
	sampleOversize                    = "oversize"
	samplePOST                        = "POST"
	sampleRedirect                    = "redirect"
	sampleTimeout                     = "timeout"
	sampleUnavailable                 = "unavailable"
	text100                           = "100"
)
