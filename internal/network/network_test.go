package network

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func TestParseHosts(t *testing.T) {
	entries, err := ParseHosts([]byte(`[["8.8.8.8","github.com"],["8.8.8.8","github.com"],["127.0.0.1","api.github.com"],["203.0.113.1","github.com"],["1.1.1.1","unrelated.example"]]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || len(entries["github.com"]) != 1 || entries["github.com"][0] != "8.8.8.8" {
		t.Fatalf("bad entries: %v", entries)
	}
	for _, input := range []string{`{}`, `[]`, `[["8.8.8.8"]]`, `[["10.0.0.1","github.com"]]`} {
		if _, err := ParseHosts([]byte(input)); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}

func TestURLBoundary(t *testing.T) {
	for _, input := range []string{"http://github.com/a", "https://github.com.evil.test/a", "https://user@github.com/a", "https://github.com:444/a", "https://127.0.0.1/a"} {
		u, _ := url.Parse(input)
		if ValidateURL(u) == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}

func TestOfficialHostAndTLSArePreserved(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, DNSNames: []string{"github.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "github.com" || r.TLS.ServerName != "github.com" {
			t.Errorf("identity changed: %s %s", r.Host, r.TLS.ServerName)
		}
		w.Write([]byte("ok"))
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	s := New(nil, true)
	defer s.Close()
	s.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	s.transport.DialTLSContext = nil
	// Only this test redirects the socket to the fixture; TLS still verifies github.com.
	s.transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	req, _ := http.NewRequestWithContext(context.Background(), "GET", "https://github.com/test", nil)
	res, err := s.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || string(data) != "ok" {
		t.Fatalf("%q %v", data, err)
	}
	if len(s.Observations()) != 1 || s.Observations()[0].Status != 200 {
		t.Fatal(s.Observations())
	}
	s.transport.CloseIdleConnections()
	s.transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if res, err := s.Do(req); err == nil {
		res.Body.Close()
		t.Fatal("accepted untrusted certificate")
	}
	bad := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("bad candidate must fail TLS") }))
	defer bad.Close()
	fallback := New(&Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{"github.com": {"8.8.8.8", "1.1.1.1"}}}}, false)
	defer fallback.Close()
	fallback.transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	var attempts []string
	fallback.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
		attempts = append(attempts, address)
		target := server.Listener.Addr().String()
		if address == "8.8.8.8:443" {
			target = bad.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	fallback.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		t.Error("healthy second mapping should not need DNS")
		return nil, nil
	}
	res, err = fallback.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(attempts) != 2 || attempts[1] != "1.1.1.1:443" {
		t.Fatalf("TLS fallback skipped: %v", attempts)
	}
}
