package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const assetTestURL = "https://github.com/a/b/releases/download/v1/file%20name.zip"
const testSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func relayFixture(t *testing.T, officialStatus int, officialErr error) (*Service, *int) {
	t.Helper()
	s := New(nil, false)
	t.Cleanup(s.Close)
	s.SetFallbackEnabled(true)
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if officialErr != nil {
			return nil, officialErr
		}
		return &http.Response{StatusCode: officialStatus, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("official")), Request: req}, nil
	})
	calls := new(int)
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		*calls++
		if req.URL.String() != "https://"+RelayHost+"/"+assetTestURL {
			t.Errorf("encoded resource changed: %s", req.URL)
		}
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.Header.Get("X-Test") != "" {
			t.Error("private headers crossed to relay")
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Type": {"application/octet-stream"}, "Content-Range": {"bytes 3-5/6"}}, Body: io.NopCloser(strings.NewReader("lay")), Request: req}, nil
	})
	return s, calls
}

func TestRelayUsesOnlyEligibleFailureAndExplicitConsent(t *testing.T) {
	for _, status := range []int{200, 401, 403, 404, 429} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s, calls := relayFixture(t, status, nil)
			req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
			res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if source != "official" || *calls != 0 {
				t.Fatal("healthy or access-controlled official request used relay")
			}
		})
	}
	for _, mode := range []string{"disabled", "digest-missing", "authorization", "cookie", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			s, calls := relayFixture(t, 0, errors.New("offline"))
			req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
			digest := testSHA
			switch mode {
			case "disabled":
				s.SetFallbackEnabled(false)
			case "digest-missing":
				digest = ""
			case "authorization":
				req.Header.Set("Authorization", "secret")
			case "cookie":
				req.Header.Set("Cookie", "private")
			case "cancel":
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			}
			_, _, err := s.DoAsset(req, AssetPolicy{SHA256: digest})
			if err == nil || *calls != 0 {
				t.Fatal("unapproved fallback started")
			}
		})
	}
}

func TestRelayRangeProvenanceAndBodyRelease(t *testing.T) {
	s, calls := relayFixture(t, 0, errors.New("offline"))
	req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
	req.Header.Set("Range", "bytes=3-")
	req.Header.Set("If-Range", `"v1"`)
	req.Header.Set("X-Test", "private")
	res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	if source != RelayID || *calls != 1 || res.Request.Header.Get("Range") != "bytes=3-" || res.Request.Header.Get("If-Range") != `"v1"` {
		t.Fatal("Range or source lost")
	}
	if len(s.relays[RelayID].slot) != 1 {
		t.Fatal("service slot released before stream close")
	}
	res.Body.Close()
	res.Body.Close()
	if len(s.relays[RelayID].slot) != 0 {
		t.Fatal("service slot leaked")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = s.DoAsset(req.WithContext(ctx), AssetPolicy{SHA256: testSHA})
	if err == nil {
		t.Fatal("canceled request succeeded")
	}
}

func TestRelayDoesNotGuessIntegrityFromMIMEAndRespectsCooldown(t *testing.T) {
	s, _ := relayFixture(t, 0, errors.New("offline"))
	req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
	s.relayClient.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("<html>error</html>")), Request: r}, nil
	})
	htmlRes, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal("MIME rejected a potentially valid HTML asset")
	}
	htmlRes.Body.Close()
	if len(s.relays[RelayID].slot) != 0 {
		t.Fatal("HTML stream slot leaked")
	}
	s.relayClient.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"120"}, "Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader("limited")), Request: r}, nil
	})
	if _, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA}); err == nil {
		t.Fatal("all limited services succeeded")
	}
	if time.Until(s.relays[RelayID].cooling) < time.Minute || time.Until(s.relays["ghproxy-net"].cooling) < time.Minute {
		t.Fatal("Retry-After not honored by service group")
	}
	if _, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA}); err == nil || len(s.relays[RelayID].slot) != 0 {
		t.Fatal("cooling service retried")
	}

	for _, raw := range []string{"https://" + RelayHost + "/https://api.github.com/repos/a/b", "https://" + RelayHost + "/https://github.com/a/b/releases/download/v1/a?token=x", "https://evil.test/https://github.com/a/b/releases/download/v1/a"} {
		u, _ := url.Parse(raw)
		if validateRelayURL(u) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestObservedBodyFailureCanContinueAtRelay(t *testing.T) {
	s, calls := relayFixture(t, 200, nil)
	officialCalls := 0
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		officialCalls++
		return nil, errors.New("should not restart known failed stream")
	})
	req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
	req.Header.Set("Range", "bytes=3-")
	res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, AfterBodyFailure: true})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if officialCalls != 0 || *calls != 1 || source != RelayID {
		t.Fatal("observed stream failure did not continue at relay")
	}
}
