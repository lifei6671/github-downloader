package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRelayChainOrderResourceFailureAndPreferredCompletion(t *testing.T) {
	s, _ := relayFixture(t, 0, errors.New("offline"))
	var hosts []string
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		status := 404
		if req.URL.Host == "ghproxy.net" {
			status = 200
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("asset")), Request: req}, nil
	})
	req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || id != "ghproxy-net" {
		t.Fatalf("fallback: %s %v", id, err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if strings.Join(hosts, ",") != "gh-proxy.org,cdn.gh-proxy.org,edgeone.gh-proxy.org,ghproxy.net" {
		t.Fatal(hosts)
	}
	hosts = nil
	res, id, err = s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if len(hosts) != 1 || hosts[0] != "ghproxy.net" {
		t.Fatal("completed endpoint not preferred", hosts)
	}
	for _, item := range s.RelayStatuses() {
		if !item.CoolingUntil.IsZero() {
			t.Fatal("resource 404 cooled down whole service")
		}
	}
}

func TestRelayOperatorLimitSkipsAliasesButNotIndependentService(t *testing.T) {
	s, _ := relayFixture(t, 0, errors.New("offline"))
	var hosts []string
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		status := 200
		if req.URL.Host == RelayHost {
			status = 429
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"120"}}, Body: io.NopCloser(strings.NewReader("asset")), Request: req}, nil
	})
	req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if id != "ghproxy-net" || strings.Join(hosts, ",") != "gh-proxy.org,ghproxy.net" {
		t.Fatal(id, hosts)
	}
	statuses := s.RelayStatuses()
	for _, item := range statuses[:3] {
		if time.Until(item.CoolingUntil) < time.Minute {
			t.Fatal("operator alias escaped Retry-After", item)
		}
	}
	if !statuses[3].CoolingUntil.IsZero() {
		t.Fatal("independent service inherited operator limit")
	}
	if s.relays[RelayID].slot != s.relays["gh-proxy-cdn"].slot || s.relays[RelayID].slot == s.relays["ghproxy-net"].slot {
		t.Fatal("incorrect operator concurrency groups")
	}
}

func TestFailedBodySourceIsNotImmediatelySelectedAgain(t *testing.T) {
	s, _ := relayFixture(t, 0, errors.New("offline"))
	s.mu.Lock()
	s.relayPreferred = RelayID
	s.mu.Unlock()
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == RelayHost {
			t.Fatal("failed stream endpoint retried immediately")
		}
		if req.Header.Get("Range") != "bytes=3-" {
			t.Fatal("resume offset lost")
		}
		return &http.Response{StatusCode: 206, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("end")), Request: req}, nil
	})
	req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
	req.Header.Set("Range", "bytes=3-")
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, AfterBodyFailure: true, FailedSource: RelayID})
	if err != nil || id != "gh-proxy-cdn" {
		t.Fatal(id, err)
	}
	res.Body.Close()
}

func TestRelayCancellationDoesNotFanOutAndStreamLivesAfterHeaders(t *testing.T) {
	s, _ := relayFixture(t, 0, errors.New("offline"))
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, req.Context().Err()
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
	if _, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA}); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: &contextBody{ctx: req.Context()}, Request: req}, nil
	})
	req, _ = http.NewRequest(http.MethodGet, assetTestURL, nil)
	res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = res.Body.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("header budget cancelled live body", err)
	}
	res.Body.Close()
}

type contextBody struct{ ctx context.Context }

func (b *contextBody) Read([]byte) (int, error) {
	if b.ctx.Err() != nil {
		return 0, b.ctx.Err()
	}
	return 0, io.EOF
}
func (b *contextBody) Close() error { return nil }

func TestExplicitRelayProbeDoesNotEnableDownloadsAndRejectsBadContent(t *testing.T) {
	s, _ := relayFixture(t, 200, nil)
	s.SetFallbackEnabled(false)
	calls := 0
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "ghproxy.net" || req.Header.Get("Range") != "bytes=0-16383" {
			t.Fatal(req.URL, req.Header)
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {"bytes 0-16383/1959950"}}, Body: io.NopCloser(strings.NewReader("wrong")), Request: req}, nil
	})
	if err := s.ProbeRelay(context.Background(), "ghproxy-net"); err == nil {
		t.Fatal("invalid Range content accepted")
	}
	if s.FallbackEnabled() || calls != 1 {
		t.Fatal("probe altered consent or tried other endpoints")
	}
	if err := s.ProbeRelay(context.Background(), "unknown"); err == nil || calls != 1 {
		t.Fatal("unknown service contacted")
	}
	item := s.RelayStatuses()[3]
	if item.RangeReadable || item.Error == "" {
		t.Fatal(item)
	}
}

func TestBusyOperatorsUseIdleGroupThenWaitForEitherGroup(t *testing.T) {
	s, _ := relayFixture(t, 0, errors.New("offline"))
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("asset")), Request: req}, nil
	})
	req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
	first, firstID, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Body.Close()
	if firstID != RelayID {
		t.Fatal(firstID)
	}
	second, secondID, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	if secondID != "ghproxy-net" {
		t.Fatal("busy preferred group hid independent operator", secondID)
	}
	defer second.Body.Close()
	// Both operators are now occupied. The next task must wait, then use whichever
	// operator becomes free rather than pinning its wait to the preferred group.
	result := make(chan string, 1)
	failed := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
		res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
		if err != nil {
			failed <- err
			return
		}
		res.Body.Close()
		result <- id
	}()
	select {
	case err := <-failed:
		t.Fatal("busy queue failed", err)
	case id := <-result:
		t.Fatal("operator concurrency exceeded", id)
	case <-time.After(20 * time.Millisecond):
	}
	second.Body.Close()
	select {
	case id := <-result:
		if id != "ghproxy-net" {
			t.Fatal(id)
		}
	case err := <-failed:
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("free independent operator did not wake queued task")
	}
}

func TestAllBusyQueueCanBeCancelledOrDisabled(t *testing.T) {
	for _, disable := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "disable"}[disable], func(t *testing.T) {
			s, _ := relayFixture(t, 0, errors.New("offline"))
			s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("asset")), Request: req}, nil
			})
			req, _ := http.NewRequest(http.MethodGet, assetTestURL, nil)
			first, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			defer first.Body.Close()
			second, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			defer second.Body.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				req, _ := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
				res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
				if res != nil {
					res.Body.Close()
				}
				done <- err
			}()
			select {
			case err := <-done:
				t.Fatal("queue ended early", err)
			case <-time.After(20 * time.Millisecond):
			}
			if disable {
				s.SetFallbackEnabled(false)
			} else {
				cancel()
			}
			select {
			case err := <-done:
				if err == nil || (!disable && !errors.Is(err, context.Canceled)) {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("queued task did not unblock")
			}
		})
	}
}
