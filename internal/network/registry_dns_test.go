package network

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

const (
	registryDNSPublicCount = "public_answers=1"
	registryDNSBearer      = bearerPrefix + registrySecret
)

func registryDNSStub(t *testing.T, calls *atomic.Int32, ips ...string) *http.Client {
	return &http.Client{Transport: diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls.Add(singleIncrement)
		if req.URL.String() != httpsPrefix+cloudflareDNSHost+dohPath || req.Method != http.MethodPost ||
			req.Header.Get(headerAuthorization) != emptyString || len(req.Cookies()) != emptyCount {
			t.Error(msgUnexpectedEndpoint)
			return nil, errAnswer
		}
		data, err := io.ReadAll(req.Body)
		req.Body.Close()
		var msg dnsmessage.Message
		if err != nil || msg.Unpack(data) != nil || len(msg.Questions) != singleItem ||
			bytes.Contains(data, []byte(registrySecret)) || bytes.Contains(data, []byte(registryRepo)) {
			t.Error(msgInvalidQuery)
			return nil, errAnswer
		}
		q := msg.Questions[firstIndex]
		if q.Name.String() != apiHost+dot || q.Type != dnsmessage.TypeA || q.Class != dnsmessage.ClassINET {
			t.Error(msgInvalidQuery)
			return nil, errAnswer
		}
		msg.Response = true
		for _, ip := range ips {
			msg.Answers = append(msg.Answers, dnsmessage.Resource{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type, TTL: sampleCount60},
				Body:   &dnsmessage.AResource{A: netip.MustParseAddr(ip).As4()},
			})
		}
		reply, err := msg.Pack()
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{headerContentType: {dnsMediaType}}, Body: io.NopCloser(bytes.NewReader(reply))}, nil
	})}
}

func TestRegistryCIDNSFallback(t *testing.T) {
	cert, roots := testCertificate(t, apiHost)
	var queries, requests atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(singleIncrement)
		if r.Method != http.MethodGet || r.TLS.ServerName != apiHost || r.Host != apiHost || r.Header.Get(headerAuthorization) != registryDNSBearer {
			t.Error(msgAPIContract)
		}
		w.WriteHeader(http.StatusOK)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	svc := New(nil, true)
	defer svc.Close()
	svc.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test19216801)}, nil
	}
	svc.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != test8888443 {
			t.Error(errMsgNonPublicDestination)
			return nil, errAnswer
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	var log bytes.Buffer
	reader := svc.NewRegistryCIReader(registrySecret, &log)
	reader.transport.transport.TLSClientConfig.RootCAs = roots
	reader.dns.resolver.client = registryDNSStub(t, &queries, test127001, test1981801, test8888)
	res, err := reader.Discover(t.Context(), DiscoveryRepo, []string{registryOwner + slash + registryRepo})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if queries.Load() != singleItem || requests.Load() != singleItem || !strings.Contains(log.String(), registryDNSPublicCount) || strings.Contains(log.String(), registrySecret) || strings.Contains(log.String(), test8888) {
		t.Fatal(queries.Load(), requests.Load(), log.String())
	}
	// A valid DNS response cannot authorize the wrong certificate.
	untrusted := svc.NewRegistryCIReader(registrySecret, nil)
	untrusted.dns.resolver.client = reader.dns.resolver.client
	_, err = untrusted.Discover(t.Context(), DiscoveryRepo, []string{registryOwner + slash + registryRepo})
	var failure *RegistryFailure
	if !errors.As(err, &failure) || failure.Cause != registryCertificate || failure.Retryable() || requests.Load() != singleItem {
		t.Fatal(err, requests.Load())
	}
}

func TestRegistryCIDNSGuards(t *testing.T) {
	svc := New(nil, true)
	defer svc.Close()
	var calls atomic.Int32
	reader := svc.NewRegistryCIReader(registrySecret, nil)
	reader.dns.resolver.client = registryDNSStub(t, &calls, test127001, test1981801)
	svc.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		t.Error(errMsgNonPublicDestination)
		return nil, errAnswer
	}
	keys := []string{registryOwner + slash + registryRepo}
	for _, tc := range []struct {
		kind      DiscoveryResource
		lookupErr error
		count     int32
	}{
		{DiscoveryRepo, &net.DNSError{IsNotFound: true}, emptyCount},
		{DiscoveryBatch, nil, emptyCount},
		{DiscoveryRepo, nil, singleItem},
		{DiscoveryRepo, &net.DNSError{IsTemporary: true}, singleItem},
	} {
		calls.Store(emptyCount)
		svc.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return nil, tc.lookupErr
		}
		_, err := reader.Discover(t.Context(), tc.kind, keys)
		if err == nil || calls.Load() != tc.count {
			t.Fatal(tc, err, calls.Load())
		}
	}
	if svc.NewRegistryReader(registrySecret).dns != nil {
		t.Fatal(msgUnexpectedEndpoint)
	}
}
