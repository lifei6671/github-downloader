package network

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"testing/iotest"
)

func TestRegistryDialFailure(t *testing.T) {
	svc := New(nil, true)
	defer svc.Close()
	reader := RegistryCatalogReader{svc.NewRegistryReader(registrySecret)}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, registryRefURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: registrySecret, Name: registryRefURL, IsTemporary: true}
	}
	_, err = reader.Do(req)
	var f *RegistryFailure
	if !errors.As(err, &f) || f.Stage != DialDNS || f.Cause != registryTemporary || !f.Retryable() || strings.Contains(err.Error(), registrySecret) || strings.Contains(err.Error(), registryRefURL) {
		t.Fatal(err)
	}
	svc.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(sample140821123)}, nil
	}
	svc.dialSocket = func(context.Context, string, string) (net.Conn, error) { return nil, socketReset }
	_, err = reader.Do(req)
	if !errors.As(err, &f) || f.Stage != DialTCP || f.Cause != RegistryReset || !f.Retryable() {
		t.Fatal(err)
	}
}

func TestRegistrySearchDNSFailure(t *testing.T) {
	const searchKey = "q=topic%3Acli+is%3Apublic&page=1&sort=stars"
	svc := New(nil, true)
	defer svc.Close()
	reader := svc.NewRegistryReader(registrySecret)
	svc.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		t.Error(errMsgNonPublicDestination)
		return nil, context.Canceled
	}
	for _, tc := range []struct {
		answers []netip.Addr
		err     error
		cause   RegistryCause
		retry   bool
	}{
		{nil, &net.DNSError{Err: registrySecret, Name: registryRefURL}, RegistryDNSResolver, true},
		{nil, &net.DNSError{IsNotFound: true}, registryDNSMissing, false},
		{nil, nil, registryNoAddress, true},
		{[]netip.Addr{netip.MustParseAddr(test127001), netip.MustParseAddr(test19216801)}, nil, registryNoAddress, true},
	} {
		svc.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return tc.answers, tc.err }
		_, err := reader.Discover(t.Context(), DiscoverySearch, []string{searchKey})
		var failure *RegistryFailure
		if !errors.As(err, &failure) || failure.Stage != DialDNS || failure.Cause != tc.cause || failure.Retryable() != tc.retry ||
			strings.Contains(err.Error(), registrySecret) || strings.Contains(err.Error(), registryRefURL) {
			t.Fatal(tc.cause, err)
		}
	}
}

func TestRegistryDNSRejectionCounts(t *testing.T) {
	const (
		emptyAnswers    = "answers=0 ipv4=0 ipv6=0 non_public=0 already_tried=0 cooling=0"
		rejectedAnswers = "answers=2 ipv4=1 ipv6=1 non_public=1 already_tried=0 cooling=1"
	)
	svc := New(nil, true)
	defer svc.Close()
	svc.rejectAddress(apiHost, test2606470047001111, true)
	reader := RegistryCatalogReader{svc.NewRegistryReader(registrySecret)}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, registryRefURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.dialSocket = func(context.Context, string, string) (net.Conn, error) {
		t.Error(errMsgNonPublicDestination)
		return nil, context.Canceled
	}
	for _, tc := range []struct {
		answers []netip.Addr
		want    string
	}{
		{nil, emptyAnswers},
		{[]netip.Addr{netip.MustParseAddr(test19216801), netip.MustParseAddr(test2606470047001111)}, rejectedAnswers},
	} {
		svc.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return tc.answers, nil }
		_, err := reader.Do(req)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), test19216801) ||
			strings.Contains(err.Error(), test2606470047001111) || strings.Contains(err.Error(), registrySecret) {
			t.Fatal(tc, err)
		}
	}
}

func TestRegistryFailureClassification(t *testing.T) {
	for _, tc := range []struct {
		err   error
		cause RegistryCause
		retry bool
	}{
		{&tls.CertificateVerificationError{Err: errors.New(registrySecret)}, registryCertificate, false},
		{&net.DNSError{IsNotFound: true}, registryDNSMissing, false},
		{context.Canceled, registryCanceled, false},
		{socketTimeout, registryTimeout, true},
		{socketRefused, registryRefused, true},
		{socketPipe, registryBrokenPipe, true},
		{io.EOF, registryEOF, true},
		{errors.New(registrySecret), registryUnknown, false},
	} {
		err := registryFailure(DialTLS, tc.err, nil)
		var f *RegistryFailure
		if !errors.As(err, &f) || f.Cause != tc.cause || f.Retryable() != tc.retry || strings.Contains(err.Error(), registrySecret) {
			t.Fatal(err)
		}
	}
}

func TestRegistryInterruptedBody(t *testing.T) {
	svc := New(nil, true)
	defer svc.Close()
	reader := svc.NewRegistryReader(registrySecret)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, registryRefURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	var body *diagnosticBody
	status := http.StatusOK
	rt := diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		res := budgetResponse(r, status)
		res.Header.Set(headerXRateLimitRemaining, registryQuota)
		res.Header.Set(headerAuthorization, registrySecret)
		body = &diagnosticBody{Reader: iotest.ErrReader(io.ErrUnexpectedEOF)}
		res.Body = body
		return res, nil
	})
	reader.transport.transport.RegisterProtocol(httpsScheme, rt)
	svc.client.Transport = rt
	for _, source := range []RegistryCatalogReader{{reader}, {svc.NewRegistryReader(emptyString)}} {
		res, err := source.Do(req)
		var f *RegistryFailure
		if res != nil || !errors.As(err, &f) || !body.closed || f.Stage != registryBody || f.Cause != registryTruncated || f.Status != status || !f.Retryable() || f.Quota.Get(headerXRateLimitRemaining) != registryQuota || f.Quota.Get(headerAuthorization) != emptyString {
			t.Fatal(err)
		}
	}
	status = http.StatusUnauthorized
	_, err = (RegistryCatalogReader{reader}).Do(req)
	var f *RegistryFailure
	if !errors.As(err, &f) || f.Status != status || f.Retryable() {
		t.Fatal(err)
	}
	body = &diagnosticBody{Reader: strings.NewReader(emptyString), closeErr: io.ErrUnexpectedEOF}
	_, err = readRegistryBody(&http.Response{Body: body, StatusCode: http.StatusOK}, CatalogMetadataLimit, false)
	if !errors.As(err, &f) || f.Stage != registryClose || f.Retryable() {
		t.Fatal(err)
	}
}
