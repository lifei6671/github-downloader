package network

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRelayChainOrderResourceFailureAndPreferredCompletion(t *testing.T) {
	s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
	var hosts []string
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		status := http.StatusNotFound
		if req.URL.Host == pathGhproxyNet {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(testAsset)), Request: req}, nil
	})
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || id != relayGhproxyNet {
		t.Fatalf(msgFallback, id, err)
	}
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		t.Error(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if strings.Join(hosts, comma) != testGhProxyOrgCdnGhProxyOrgEdgeoneGhProxyOrgGhproxyNe {
		t.Fatal(hosts)
	}
	if s.RelayOrder()[firstIndex] != RelayID {
		t.Fatal(s.RelayOrder())
	}
	FinishAsset(res, RelayVerified)
	hosts = nil
	res, id, err = s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if len(hosts) != singleItem || hosts[firstIndex] != pathGhproxyNet {
		t.Fatal(msgCompletedEndpointNotPreferred, hosts)
	}
	for _, item := range s.RelayStatuses() {
		if !item.CoolingUntil.IsZero() {
			t.Fatal(msgResource404CooledDownWholeService)
		}
	}
}

func TestRelayOperatorLimitStopsCurrentTaskButDoesNotCoolIndependentService(t *testing.T) {
	s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
	var hosts []string
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		status := http.StatusOK
		if req.URL.Host == RelayHost {
			status = http.StatusTooManyRequests
		}
		return &http.Response{StatusCode: status, Header: http.Header{headerRetryAfter: {test120}}, Body: io.NopCloser(strings.NewReader(testAsset)), Request: req}, nil
	})
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if res.StatusCode != http.StatusTooManyRequests || id != RelayID || !slices.Equal(hosts, []string{RelayHost}) {
		t.Fatal(id, hosts)
	}
	statuses := s.RelayStatuses()
	for _, item := range statuses[:sampleCount3] {
		if time.Until(item.CoolingUntil) < time.Minute {
			t.Fatal(msgOperatorAliasEscapedRetryAfter, item)
		}
	}
	if !statuses[fourthIndex].CoolingUntil.IsZero() {
		t.Fatal(msgIndependentServiceInheritedOperatorLimit)
	}
	if s.relays[RelayID].slot != s.relays[relayGhProxyCdn].slot || s.relays[RelayID].slot == s.relays[relayGhproxyNet].slot {
		t.Fatal(msgIncorrectOperatorConcurrencyGroups)
	}
}

func TestFailedBodySourceIsNotImmediatelySelectedAgain(t *testing.T) {
	s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
	s.mu.Lock()
	s.relayPreferred = RelayID
	s.mu.Unlock()
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == RelayHost {
			t.Fatal(msgFailedStreamEndpointRetriedImmediately)
		}
		if req.Header.Get(headerRange) != testBytes3 {
			t.Fatal(msgResumeOffsetLost)
		}
		return &http.Response{StatusCode: http.StatusPartialContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(testEnd)), Request: req}, nil
	})
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	req.Header.Set(headerRange, testBytes3)
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, AfterBodyFailure: true, FailedSource: RelayID})
	if err != nil || id != relayGhProxyCdn {
		t.Fatal(id, err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
}

func TestRelayCancellationDoesNotFanOutAndStreamLivesAfterHeaders(t *testing.T) {
	s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
	ctx, cancel := context.WithCancel(context.Background())
	calls := sampleCount0
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, req.Context().Err()
	})
	req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	if _, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA}); !errors.Is(err, context.Canceled) || calls != wantCount1 {
		t.Fatal(err, calls)
	}
	if stalls := s.relays[RelayID].health.rotation.stalls; stalls != emptyCount {
		t.Fatal(stalls)
	}
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: &contextBody{ctx: req.Context()}, Request: req}, nil
	})
	req, requestErr = http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	s.SetRelayChoices(nil)
	if _, err = res.Body.Read(make([]byte, sampleCount1)); err != io.EOF {
		t.Fatal(msgHeaderBudgetCancelledLiveBody, err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
}

type contextBody struct{ ctx context.Context }

func (b *contextBody) Read([]byte) (int, error) {
	if b.ctx.Err() != nil {
		return sampleCount0, b.ctx.Err()
	}
	return sampleCount0, io.EOF
}
func (b *contextBody) Close() error { return nil }

func TestExplicitRelayProbeDoesNotEnableDownloadsAndRejectsBadContent(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	s.SetFallbackEnabled(false)
	calls := sampleCount0
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != pathGhproxyNet || req.Header.Get(headerRange) != probeRange {
			t.Fatal(req.URL, req.Header)
		}
		return &http.Response{StatusCode: http.StatusPartialContent, Header: http.Header{headerContentRange: {probeContentRange}}, Body: io.NopCloser(strings.NewReader(testWrong)), Request: req}, nil
	})
	if err := s.ProbeRelay(t.Context(), BuiltinRelayID); err == nil || calls != emptyCount {
		t.Fatal(err, calls)
	}
	s.SetFallbackEnabled(true)
	s.SetRelayChoices(DefaultRelays()[fourthIndex:])
	if err := s.ProbeRelay(t.Context(), relayGhproxyNet); err == nil || calls != emptyCount {
		t.Fatal(err, calls)
	}
	if err := s.ProbeRelay(context.Background(), BuiltinRelayID); err == nil {
		t.Fatal(msgInvalidRangeContentAccepted)
	}
	if !s.FallbackEnabled() || calls != wantCount1 {
		t.Fatal(msgProbeAlteredConsentOrTriedOtherEndpoints)
	}
	if err := s.ProbeRelay(context.Background(), testUnknown); err == nil || calls != wantCount1 {
		t.Fatal(msgUnknownServiceContacted)
	}
	item := s.RelayStatuses()[firstIndex]
	if item.RangeReadable || item.Error == emptyString {
		t.Fatal(item)
	}
}

func TestBusyOperatorsUseIdleGroupThenWaitForEitherGroup(t *testing.T) {
	s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(testAsset)), Request: req}, nil
	})
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	first, firstID, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := first.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if firstID != RelayID {
		t.Fatal(firstID)
	}
	second, secondID, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	if secondID != relayGhproxyNet {
		t.Fatal(msgBusyPreferredGroupHidIndependentOperator, secondID)
	}
	defer func() {
		if err := second.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	// Both operators are now occupied. The next task must wait, then use whichever
	// operator becomes free rather than pinning its wait to the preferred group.
	result := make(chan string, signalBuffer)
	failed := make(chan error, signalBuffer)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
		if requestErr != nil {
			failed <- requestErr
			return
		}
		res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
		if err != nil {
			failed <- err
			return
		}
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
		result <- id
	}()
	select {
	case err := <-failed:
		t.Fatal(msgBusyQueueFailed, err)
	case id := <-result:
		t.Fatal(msgOperatorConcurrencyExceeded, id)
	case <-time.After(testMilliseconds20 * time.Millisecond):
	}
	if err := second.Body.Close(); err != nil {
		t.Error(err)
	}
	select {
	case id := <-result:
		if id != relayGhproxyNet {
			t.Fatal(id)
		}
	case err := <-failed:
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal(msgFreeIndependentOperatorDidNotWakeQueuedTask)
	}
}

func TestAllBusyQueueCanBeCancelledOrDisabled(t *testing.T) {
	for _, disable := range []bool{false, true} {
		t.Run(map[bool]string{false: testCancel, true: testDisable}[disable], func(t *testing.T) {
			s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
			s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(testAsset)), Request: req}, nil
			})
			req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
			if requestErr != nil {
				t.Fatal(requestErr)
			}
			first, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := first.Body.Close(); err != nil {
					t.Error(err)
				}
			}()
			second, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := second.Body.Close(); err != nil {
					t.Error(err)
				}
			}()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, signalBuffer)
			go func() {
				req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
				if requestErr != nil {
					done <- requestErr
					return
				}
				res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
				if res != nil {
					if err := res.Body.Close(); err != nil {
						t.Error(err)
					}
				}
				done <- err
			}()
			select {
			case err := <-done:
				t.Fatal(msgQueueEndedEarly, err)
			case <-time.After(testMilliseconds20 * time.Millisecond):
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
				t.Fatal(msgQueuedTaskDidNotUnblock)
			}
		})
	}
}
