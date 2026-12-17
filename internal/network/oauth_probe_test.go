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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAccountFailsOverBeforeSendingToken(t *testing.T) {
	cert, roots := testCertificate(t, githubHost, apiHost)
	var posts, gets atomic.Int32
	good := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.ServerName != r.Host || r.ProtoMajor != wantCount1 {
			t.Error(msgUnexpectedProtocolHostOrCookie)
		}
		switch r.Host {
		case githubHost:
			posts.Add(singleIncrement)
			if r.Method != http.MethodPost || r.URL.Path != pathLoginOauthAccessToken || r.PostFormValue(sampleClientSecret) != formatFixture {
				t.Error(msgOAuthContract)
			}
		case apiHost:
			gets.Add(singleIncrement)
			w.Header().Set(testListVersionField, testListVersion)
			if r.Method != http.MethodGet || r.Header.Get(headerAuthorization) != sampleBearerFixture {
				t.Error(msgAPIContract)
			}
		default:
			t.Error(msgUnexpectedEndpoint)
		}
		w.WriteHeader(http.StatusOK)
	}))
	good.EnableHTTP2 = true
	good.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	good.StartTLS()
	defer good.Close()
	bad := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error(msgBadCandidateMustFailTLS)
	}))
	defer bad.Close()
	for _, tc := range []struct {
		dnsFailure, tcpFailure, secondDNS, disabled, stale bool
		want                                               []string
	}{
		{dnsFailure: true, want: []string{test1111443}},
		{tcpFailure: true, want: []string{test8888443, test1111443}},
		{want: []string{test8888443, test1111443}},
		{secondDNS: true, disabled: true, want: []string{test8888443, test1111443}},
		{disabled: true, want: []string{test8888443}},
		{stale: true, want: []string{test8888443}},
	} {
		confirmed := time.Now()
		if tc.stale {
			confirmed = confirmed.Add(-mappingFreshHours*time.Hour - time.Minute)
		}
		hosts := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: confirmed, Entries: map[string][]string{githubHost: {test1111}, apiHost: {test1111}}}}
		s := New(hosts, tc.disabled)
		t.Cleanup(s.Close)
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			if tc.dnsFailure {
				return nil, errors.New(testOfficialUnreachable)
			}
			ips := []netip.Addr{netip.MustParseAddr(test8888)}
			if tc.secondDNS {
				ips = append(ips, netip.MustParseAddr(test1111))
			}
			return ips, nil
		}
		var attempts []string
		s.dialSocket = func(ctx context.Context, network, addr string) (net.Conn, error) {
			attempts = append(attempts, addr)
			target := good.Listener.Addr().String()
			if addr == test8888443 {
				if tc.tcpFailure {
					return nil, errors.New(testOfficialUnreachable)
				}
				target = bad.Listener.Addr().String()
			}
			return (&net.Dialer{}).DialContext(ctx, network, target)
		}
		p := s.NewAccountTransport()
		p.transport.TLSClientConfig.RootCAs = roots
		var stages []DialStage
		p.OnDialFailure = func(token bool, stage DialStage) {
			stages = append(stages, stage)
		}
		before := posts.Load()
		_, status, err := p.Token(t.Context(), url.Values{sampleClientSecret: {formatFixture}})
		if !slices.Equal(attempts, tc.want) {
			t.Errorf(msgTLSFallbackSkipped, attempts)
		}
		wantStages := []DialStage{DialTLS}
		switch {
		case tc.secondDNS:
			wantStages = nil
		case tc.dnsFailure:
			wantStages = []DialStage{DialDNS}
		case tc.tcpFailure:
			wantStages = []DialStage{DialTCP}
		}
		if !slices.Equal(stages, wantStages) {
			t.Error(tc, stages)
		}
		if tc.stale || tc.disabled && !tc.secondDNS {
			if !errors.Is(err, ErrNotSent) || posts.Load() != before {
				t.Error(tc, err, posts.Load())
			}
			continue
		}
		if err != nil || status != http.StatusOK || posts.Load() != before+singleIncrement {
			t.Error(tc, status, err, posts.Load())
		}
		attempts = nil
		before = gets.Load()
		_, status, err = p.User(t.Context(), testListCredential)
		if err != nil || status != http.StatusOK || gets.Load() != before+singleIncrement || !slices.Equal(attempts, tc.want) {
			t.Error(tc, status, err, attempts, gets.Load())
		}
	}
}

func TestAccountCancellationStopsDial(t *testing.T) {
	s := New(&Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test1111}}}}, false)
	defer s.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan struct{})
	s.lookup = func(dial context.Context, _, _ string) ([]netip.Addr, error) {
		cancel()
		<-dial.Done()
		close(stopped)
		return nil, dial.Err()
	}
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		t.Error(msgUnexpectedEndpoint)
		return nil, context.Canceled
	}
	_, _, err := s.NewAccountTransport().Token(ctx, url.Values{sampleCode: {formatFixture}})
	if !errors.Is(err, ErrNotSent) {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal(ctx.Err())
	}
}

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
	s := New(&Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test1111}}}}, false)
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
		if calls.Load() != before+singleIncrement || errors.Is(err, ErrNotSent) || (code == sampleUnavailable && status != http.StatusServiceUnavailable) || (code != sampleUnavailable && err == nil) {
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
