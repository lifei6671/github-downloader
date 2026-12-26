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
	"testing"
)

func captureRoutes(t *testing.T, stage RouteStage) (context.Context, *[]RouteEvent) {
	t.Helper()
	var events []RouteEvent
	ctx := WithRouteLog(t.Context(), emptyString, func(e RouteEvent) { events = append(events, e) })
	return WithRouteStage(ctx, stage), &events
}

func TestRouteLogRelayAndPooledIP(t *testing.T) {
	cert, roots := testCertificate(t, RelayHost)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, marketTestData)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.relayTransport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(test8888)}, nil
	}
	s.dialSocket = func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		if err != nil {
			return nil, err
		}
		return redirectTestConn{c, net.TCPAddrFromAddrPort(netip.MustParseAddrPort(address))}, nil
	}
	ctx, events := captureRoutes(t, MarketList)
	if _, err := s.MarketRoutes().Catalog(ctx, marketTestCommit, marketDigest()); err != nil {
		t.Fatal(err)
	}
	ctx = WithRouteStage(ctx, DownloadRequest)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(*events) != sampleCount2 || !(*events)[secondIndex].Reused {
		t.Fatal(*events)
	}
	for _, e := range *events {
		if e.IP != test8888 || e.Source != RelayID || e.Channel != ThirdParty || e.Fallback || e.Failure != emptyString {
			t.Fatal(e)
		}
	}
}

func TestRouteLogRetryThenFallback(t *testing.T) {
	s, _ := relayFixture(t, http.StatusBadGateway, nil)
	s.SetAssetOrder(officialFirstOrder())
	ctx, events := captureRoutes(t, DownloadRequest)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	RouteResult(ctx, DownloadDone, nil)
	const badGateway = "http_502"
	const eventCount = 4
	if len(*events) != eventCount || (*events)[firstIndex].Fallback || (*events)[secondIndex].Fallback ||
		(*events)[secondIndex].Retry != badGateway || (*events)[thirdIndex].Reason != badGateway ||
		(*events)[thirdIndex].Source != RelayID || !(*events)[sampleCount3].Fallback {
		t.Fatal(*events)
	}
}

func TestRouteLogTLSAndBodySwitch(t *testing.T) {
	s, _ := relayFixture(t, noHTTPStatus, errors.Join(TLSAuthority, errors.New(testSecret)))
	s.SetAssetOrder(officialFirstOrder())
	ctx, events := captureRoutes(t, DownloadRequest)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(*events) != sampleCount2 || (*events)[firstIndex].Failure != string(TLSAuthority) ||
		(*events)[secondIndex].Reason != string(TLSAuthority) || (*events)[secondIndex].Channel != ThirdParty {
		t.Fatal(*events)
	}
	RouteBodyFailure(ctx, io.ErrUnexpectedEOF)
	policy := AssetPolicy{SHA256: testSHA, AfterBodyFailure: true, FailedRoute: SystemDNS, FailedSource: sourceOfficial}
	res, _, err = s.DoAsset(req, policy)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(*events) != sampleCount3 || (*events)[thirdIndex].Reason != string(registryTruncated) {
		t.Fatal(*events)
	}
}
