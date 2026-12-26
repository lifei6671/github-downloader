package network

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func officialFirstOrder() AssetOrder {
	return AssetOrder{PreferredIP, SystemDNS, ThirdParty}
}

func TestAllAssetOrdersDriveDialAndRelaySequence(t *testing.T) {
	for _, order := range []AssetOrder{
		{PreferredIP, SystemDNS, ThirdParty}, {PreferredIP, ThirdParty, SystemDNS},
		{SystemDNS, PreferredIP, ThirdParty}, {SystemDNS, ThirdParty, PreferredIP},
		{ThirdParty, PreferredIP, SystemDNS}, {ThirdParty, SystemDNS, PreferredIP},
	} {
		t.Run(string(order[firstIndex])+hyphen+string(order[secondIndex]), func(t *testing.T) {
			hosts := &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
			s := New(hosts, false)
			defer s.Close()
			s.SetFallbackEnabled(true)
			choices := DefaultRelays()
			for i := sampleCount1; i < len(choices); i++ {
				choices[i].Enabled = false
			}
			s.SetRelayChoices(choices)
			s.SetAssetOrder(order)
			calls := make(chan AssetRoute, sampleCount12)
			s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr(test1981801)}, nil
			}
			s.dialSocket = func(_ context.Context, _, address string) (net.Conn, error) {
				switch address {
				case test8888443:
					calls <- PreferredIP
				case test1981801443:
					calls <- SystemDNS
				default:
					t.Errorf(msgUnexpectedDial, address)
				}
				return nil, errors.New(testOffline)
			}
			s.relayClient.Transport = diagnosticTransport(func(*http.Request) (*http.Response, error) { calls <- ThirdParty; return nil, errors.New(testOffline) })
			req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
			if requestErr != nil {
				t.Fatal(requestErr)
			}
			if _, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA}); err == nil {
				t.Fatal(msgNoRouteSucceeded)
			}
			var got []AssetRoute
			for len(calls) > emptyCount {
				got = append(got, <-calls)
			}
			if !slices.Equal(got, order[:]) {
				t.Fatal(got)
			}
		})
	}
}

func TestThirdPartyFirstEligibilityAndSnapshot(t *testing.T) {
	s, calls := relayFixture(t, http.StatusOK, nil)
	first := AssetOrder{ThirdParty, SystemDNS, PreferredIP}
	s.SetAssetOrder(first)
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	for _, tc := range []struct{ digest, header, query string }{
		{emptyString, emptyString, emptyString}, {strings.Repeat(testG, sampleCount64), emptyString, emptyString}, {testSHA, headerCookie, emptyString}, {testSHA, headerAuthorization, emptyString}, {testSHA, emptyString, testSigned1},
	} {
		r := req.Clone(req.Context())
		if tc.header != emptyString {
			r.Header.Set(tc.header, testPrivate)
		}
		r.URL.RawQuery = tc.query
		res, id, err := s.DoAsset(r, AssetPolicy{SHA256: tc.digest})
		if err != nil || id != sourceOfficial || *calls != wantCount0 {
			t.Fatal(id, err, *calls)
		}
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}
	res, id, err := s.DoAsset(req, AssetPolicy{Order: officialFirstOrder(), SHA256: testSHA})
	if err != nil || id != sourceOfficial || *calls != wantCount0 {
		t.Fatal(id, err, *calls)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	res, id, err = s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || id != RelayID || *calls != wantCount1 {
		t.Fatal(id, err, *calls)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	s.SetFallbackEnabled(false)
	res, id, err = s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || id != sourceOfficial || *calls != wantCount1 {
		t.Fatal(id, err, *calls)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
}

func TestAssetBodyResumeContinuesAtNextRoute(t *testing.T) {
	s, calls := relayFixture(t, http.StatusOK, nil)
	s.SetAssetOrder(AssetOrder{SystemDNS, ThirdParty, PreferredIP})
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || id != sourceOfficial || AssetResponseRoute(res) != SystemDNS {
		t.Fatal(id, err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	req.Header.Set(headerRange, testBytes3)
	res, id, err = s.DoAsset(req, AssetPolicy{SHA256: testSHA, AfterBodyFailure: true, FailedSource: id, FailedRoute: AssetResponseRoute(res)})
	if err != nil || id != RelayID || *calls != wantCount1 {
		t.Fatal(id, err, *calls)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
}

func TestResumeSkipsDisabledRelayGroup(t *testing.T) {
	s, calls := relayFixture(t, http.StatusPartialContent, nil)
	s.SetAssetOrder(officialFirstOrder())
	choices := DefaultRelays()
	for i := range choices {
		choices[i].Enabled = false
	}
	s.SetRelayChoices(choices)
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	req.Header.Set(headerRange, testBytes3)
	res, source, err := s.DoAsset(req, AssetPolicy{
		SHA256: testSHA, AfterBodyFailure: true, FailedSource: sourceOfficial, FailedRoute: SystemDNS,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if source != sourceOfficial || AssetResponseRoute(res) != SystemDNS || *calls != wantCount0 || res.Request.Header.Get(headerRange) != testBytes3 {
		t.Fatalf(msgSourceRouteRelayCallsHeaders, source, AssetResponseRoute(res), *calls, res.Request.Header)
	}
}

func TestResumeAfterLastRouteDoesNotReplayEarlierRelays(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	s.SetAssetOrder(AssetOrder{ThirdParty, PreferredIP, SystemDNS})
	calls := sampleCount0
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusNotFound, Request: req, Body: http.NoBody}, nil
	})
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	route := AssetResponseRoute(res)
	if route != SystemDNS || calls != len(RelaySources()) {
		t.Fatalf(msgFirstPassRouteRelayCalls, route, calls)
	}
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusPartialContent, Header: http.Header{headerContentRange: {testBytes356}}, Request: req, Body: http.NoBody}, nil
	})
	req.Header.Set(headerRange, testBytes3)
	res, _, err = s.DoAsset(req, AssetPolicy{
		SHA256: testSHA, AfterBodyFailure: true, FailedSource: source, FailedRoute: route,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if AssetResponseRoute(res) != SystemDNS || calls != len(RelaySources()) {
		t.Fatalf(msgResumeRouteRelayCalls, AssetResponseRoute(res), calls)
	}
}

func TestResumeSkipsWholeResponsesWithinOnePass(t *testing.T) {
	for _, allWhole := range []bool{false, true} {
		s, _ := relayFixture(t, http.StatusOK, nil)
		s.SetAssetOrder(officialFirstOrder())
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(headerRange, testBytes3)
		calls, switches := sampleCount0, sampleCount0
		s.relayClient.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Header.Get(headerRange) != testBytes3 {
				t.Fatal(r.Header)
			}
			code := http.StatusOK
			if calls == wantCount2 && !allWhole {
				code = http.StatusPartialContent
			}
			return &http.Response{StatusCode: code, Request: r, Body: http.NoBody, Header: make(http.Header)}, nil
		})
		res, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, OnSwitch: func() { switches++ }})
		if allWhole {
			if res != nil || !errors.Is(err, ErrNoRange) || calls != len(RelaySources()) {
				t.Fatal(res, err, calls)
			}
		} else {
			if err != nil || res.StatusCode != http.StatusPartialContent || calls != wantCount2 {
				t.Fatal(res, err, calls)
			}
			if err := res.Body.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if switches != calls {
			t.Fatal(switches, calls)
		}
	}
}

func TestResumePreservesNoRangeWhenRelaysCooling(t *testing.T) {
	s, calls := relayFixture(t, http.StatusOK, nil)
	s.SetAssetOrder(officialFirstOrder())
	s.mu.Lock()
	for _, state := range s.relays {
		state.status.CoolingUntil = time.Now().Add(time.Minute)
	}
	s.mu.Unlock()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(headerRange, testBytes3)
	res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if res != nil || source != sourceOfficial || !errors.Is(err, ErrNoRange) || *calls != wantCount0 {
		t.Fatal(res, source, err, *calls)
	}
}

func TestChangedValidatorCannotResumeThroughRelay(t *testing.T) {
	s, calls := relayFixture(t, http.StatusOK, nil)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(headerRange, testBytes3)
	req.Header.Set(headerIfRange, sampleOld)
	res, _, err := s.DoAsset(req, AssetPolicy{})
	if err != nil || res.StatusCode != http.StatusOK || *calls != wantCount0 {
		t.Fatal(res, err, *calls)
	}
	if err := res.Body.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestFreshDownloadSkipsFailedOfficialRouteWithoutDigest(t *testing.T) {
	s, calls := relayFixture(t, http.StatusOK, nil)
	s.Hosts = &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
	s.SetAssetOrder(AssetOrder{PreferredIP, ThirdParty, SystemDNS})
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, _, err := s.DoAsset(req, AssetPolicy{AfterBodyFailure: true, FailedSource: sourceOfficial, FailedRoute: PreferredIP})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if *calls != wantCount0 || AssetResponseRoute(res) != SystemDNS {
		t.Fatalf(msgRelayRequestsRoute, *calls, AssetResponseRoute(res))
	}
}

func TestRelayFailureContinuesOnOfficialWithoutBypassingLimits(t *testing.T) {
	s, _ := relayFixture(t, http.StatusOK, nil)
	s.SetAssetOrder(AssetOrder{ThirdParty, SystemDNS, PreferredIP})
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) { return nil, errors.New(testRelayUnavailable) })
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || id != sourceOfficial || AssetResponseRoute(res) != SystemDNS {
		t.Fatal(id, err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	s, calls := relayFixture(t, http.StatusOK, nil)
	s.SetAssetOrder(AssetOrder{SystemDNS, ThirdParty, PreferredIP})
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{Request: req, StatusCode: http.StatusServiceUnavailable, Header: http.Header{headerRetryAfter: {test120}}, Body: http.NoBody}, nil
	})
	res, _, err = s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || res.StatusCode != http.StatusServiceUnavailable || *calls != wantCount0 {
		t.Fatal(res, err, *calls)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
}

func TestOfficialServerFailureHasOneRetryAcrossRoutes(t *testing.T) {
	s := New(&Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}, false)
	defer s.Close()
	var paths []AssetRoute
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		res := budgetResponse(r, http.StatusInternalServerError)
		paths = append(paths, AssetResponseRoute(res))
		return res, nil
	})
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	_, _, err := s.DoAsset(req, AssetPolicy{})
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusInternalServerError || !slices.Equal(paths, []AssetRoute{PreferredIP, PreferredIP}) {
		t.Fatalf(msgPathsErr, paths, err)
	}
}

func TestOfficialOnlyExcludesRelayEvenWhenOfficialFails(t *testing.T) {
	offline := errors.New(testOffline)
	s, calls := relayFixture(t, sampleCount0, offline)
	s.SetAssetOrder(AssetOrder{ThirdParty, SystemDNS, PreferredIP})
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	_, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, OfficialOnly: true})
	if !errors.Is(err, offline) || *calls != wantCount0 {
		t.Fatal(msgRejectedSourceReused, *calls, err)
	}
}

func TestOfficialRetryStillAllowsEligibleRelay(t *testing.T) {
	s, calls := relayFixture(t, http.StatusBadGateway, nil)
	req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, id, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	if id != RelayID || *calls != wantCount1 {
		t.Fatal(id, *calls)
	}
}

func TestAssetSlotsFollowRedirectAndReleaseOnClose(t *testing.T) {
	s := New(nil, true)
	defer s.Close()
	cdn := urlReleaseAssetsGithubusercontentComAsset
	s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		res := budgetResponse(r, http.StatusOK)
		if r.URL.Host == githubHost {
			res.StatusCode = http.StatusFound
			res.Header.Set(headerLocation, cdn)
		}
		return res, nil
	})
	open := func(ctx context.Context, raw string) (*http.Response, error) {
		req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if requestErr != nil {
			return nil, requestErr
		}
		res, _, err := s.DoAsset(req, AssetPolicy{})
		return res, err
	}
	var held []*http.Response
	hold := func(raw string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(cancel)
		res, err := open(ctx, raw)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, res)
		t.Cleanup(func() {
			if err := res.Body.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	blocked := func(raw string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), testMilliseconds50*time.Millisecond)
		defer cancel()
		res, err := open(ctx, raw)
		if res != nil {
			if err := res.Body.Close(); err != nil {
				t.Error(err)
			}
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf(msgOverLimitRequestToReturned, raw, err)
		}
	}
	for range sampleCount3 {
		hold(assetTestURL)
	}
	blocked(cdn)
	for range sampleCount3 {
		hold(urlObjectsGithubusercontentComAsset)
	}
	for range sampleCount2 {
		hold(urlApiGithubComAsset)
	}
	blocked(urlApiGithubComAsset)
	if err := held[firstIndex].Body.Close(); err != nil {
		t.Error(err)
	}
	if err := held[firstIndex].Body.Close(); err != nil {
		t.Error(err)
	}
	hold(assetTestURL)
	blocked(urlApiGithubComAsset)
}

const (
	sampleOld = `"old"`
)
