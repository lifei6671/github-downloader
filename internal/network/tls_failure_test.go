package network

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestMappedTLSFailureSurvivesDuplicateDNSAnswer(t *testing.T) {
	hosts := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
	s := New(hosts, false)
	defer s.Close()
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test8888)}, nil
	}
	s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		server.Close()
		return client, nil
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.DoAsset(req, AssetPolicy{})
	if TLSReason(err) != TLSInterrupted {
		t.Fatal(err)
	}
}

func TestTLSHandshakeClassification(t *testing.T) {
	for _, tc := range []struct {
		cause error
		want  TLSFailure
	}{
		{x509.UnknownAuthorityError{}, TLSAuthority},
		{x509.HostnameError{}, TLSHostname},
		{x509.CertificateInvalidError{Reason: x509.Expired}, TLSValidity},
		{tls.RecordHeaderError{}, TLSProtocol},
		{socketReset, TLSInterrupted},
		{io.ErrUnexpectedEOF, TLSInterrupted},
		{context.DeadlineExceeded, TLSTimeout},
		{errors.New(testOffline), TLSHandshake},
	} {
		if got := handshakeFailure(tc.cause); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
	if TLSReason(io.EOF) != emptyString || TLSReason(context.DeadlineExceeded) != emptyString {
		t.Fatal(msgProxyRoute)
	}
}

func TestProxyTargetTLSFailureReasons(t *testing.T) {
	for _, want := range []TLSFailure{TLSTimeout, TLSInterrupted, TLSHostname} {
		t.Run(string(want), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := isolatedDNS(t)
				wrong, roots := testCertificate(t, mirrorHost)
				s.transport.TLSClientConfig = &tls.Config{RootCAs: roots}
				s.SetProxy(ProxyEndpoint{ProxyHTTP, proxyLoopback, proxyTestPort}, ProxyLogin{}, false)
				s.dialSocket = func(context.Context, string, string) (net.Conn, error) {
					client, server := net.Pipe()
					go func() {
						defer server.Close()
						connect, err := http.ReadRequest(bufio.NewReader(server))
						if err != nil || connect.Method != http.MethodConnect {
							t.Error(msgProxyRoute, err)
							return
						}
						connect.Body.Close()
						if _, err := io.WriteString(server, proxyReady); err != nil {
							t.Error(err)
							return
						}
						if want == TLSHostname {
							target := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{wrong}})
							if target.Handshake() == nil {
								t.Error(msgAcceptedUntrustedCertificate)
							}
							return
						}
						var b [singleItem]byte
						if _, err := server.Read(b[:]); err != nil {
							t.Error(err)
							return
						}
						if want == TLSTimeout {
							io.Copy(io.Discard, server)
						}
					}()
					return client, nil
				}
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
				if err != nil {
					t.Fatal(err)
				}
				_, _, err = s.DoAsset(req, AssetPolicy{})
				if !errors.Is(err, ErrProxyTargetTLS) || TLSReason(err) != want || strings.Contains(err.Error(), mirrorHost) {
					t.Fatal(err)
				}
			})
		})
	}
}
