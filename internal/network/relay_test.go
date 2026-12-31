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
		return &http.Response{StatusCode: officialStatus, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(sourceOfficial)), Request: req}, nil
	})
	calls := new(int)
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		*calls++
		if req.URL.String() != httpsPrefix+RelayHost+slash+assetTestURL {
			t.Errorf(msgEncodedResourceChanged, req.URL)
		}
		if req.Header.Get(headerAuthorization) != emptyString || req.Header.Get(headerCookie) != emptyString || req.Header.Get(testXTest) != emptyString {
			t.Error(msgPrivateHeadersCrossedToRelay)
		}
		return &http.Response{StatusCode: http.StatusPartialContent, Header: http.Header{headerContentType: {testApplicationOctetStream}, headerContentRange: {testBytes356}}, Body: io.NopCloser(strings.NewReader(testLay)), Request: req}, nil
	})
	return s, calls
}

func TestRelayUsesOnlyEligibleFailureAndExplicitConsent(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			s, calls := relayFixture(t, status, nil)
			s.SetAssetOrder(officialFirstOrder())
			req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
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
			if source != sourceOfficial || *calls != wantCount0 {
				t.Fatal(msgHealthyOrAccessControlledOfficialRequestUsedRelay)
			}
		})
	}
	for _, mode := range []string{testDisabled, testDigestMissing, testAuthorization, testCookie, testCancel} {
		t.Run(mode, func(t *testing.T) {
			s, calls := relayFixture(t, sampleCount0, errors.New(testOffline))
			req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
			if requestErr != nil {
				t.Fatal(requestErr)
			}
			digest := testSHA
			switch mode {
			case testDisabled:
				s.SetFallbackEnabled(false)
			case testDigestMissing:
				digest = emptyString
			case testAuthorization:
				req.Header.Set(headerAuthorization, testSecret)
			case testCookie:
				req.Header.Set(headerCookie, testPrivate)
			case testCancel:
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			}
			_, _, err := s.DoAsset(req, AssetPolicy{SHA256: digest})
			if err == nil || *calls != wantCount0 {
				t.Fatal(msgUnapprovedFallbackStarted)
			}
		})
	}
}

func TestRelayRangeProvenanceAndBodyRelease(t *testing.T) {
	s, calls := relayFixture(t, sampleCount0, errors.New(testOffline))
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	req.Header.Set(headerRange, testBytes3)
	req.Header.Set(headerIfRange, quotedV1)
	req.Header.Set(testXTest, testPrivate)
	res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, ValidatorSource: RelayID})
	if err != nil {
		t.Fatal(err)
	}
	if source != RelayID || *calls != wantCount1 || res.Request.Header.Get(headerRange) != testBytes3 || res.Request.Header.Get(headerIfRange) != quotedV1 {
		t.Fatal(msgRangeOrSourceLost)
	}
	if len(s.relays[RelayID].slot) != singleItem {
		t.Fatal(msgServiceSlotReleasedBeforeStreamClose)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if len(s.relays[RelayID].slot) != emptyCount {
		t.Fatal(msgServiceSlotLeaked)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = s.DoAsset(req.WithContext(ctx), AssetPolicy{SHA256: testSHA})
	if err == nil {
		t.Fatal(msgCanceledRequestSucceeded)
	}
}

func TestRelayDoesNotGuessIntegrityFromMIMEAndRespectsCooldown(t *testing.T) {
	s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	s.relayClient.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{headerContentType: {htmlMediaType}}, Body: io.NopCloser(strings.NewReader(fixtureRelayDoesNotGuessIntegrityFromMIMEAndRespectsCooldown)), Request: r}, nil
	})
	htmlRes, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil {
		t.Fatal(msgMIMERejectedAPotentiallyValidHTMLAsset)
	}
	if err := htmlRes.Body.Close(); err != nil {
		t.Error(err)
	}
	if len(s.relays[RelayID].slot) != emptyCount {
		t.Fatal(msgHTMLStreamSlotLeaked)
	}
	s.relayClient.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{headerRetryAfter: {test120}, headerContentType: {htmlMediaType}}, Body: io.NopCloser(strings.NewReader(testLimited)), Request: r}, nil
	})
	for _, id := range []string{RelayID, relayGhproxyNet} {
		limited, src, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
		if err != nil || src != id || limited.StatusCode != http.StatusTooManyRequests {
			t.Fatal(msgAllLimitedServicesSucceeded, src, err)
		}
		limited.Body.Close()
		if time.Until(s.relays[id].cooling) < time.Minute {
			t.Fatal(msgRetryAfterNotHonoredByServiceGroup)
		}
	}
	if _, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA}); err == nil || len(s.relays[RelayID].slot) != emptyCount {
		t.Fatal(msgCoolingServiceRetried)
	}
	for _, raw := range []string{httpsPrefix + RelayHost + testHttpsApiGithubComReposAB, httpsPrefix + RelayHost + testHttpsGithubComABReleasesDownloadV1ATokenX, fixtureRelayDoesNotGuessIntegrityFromMIMEAndRespectsCooldown2} {
		u, parseErr := url.Parse(raw)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		if validateRelayURL(u) == nil {
			t.Errorf(msgAccepted, raw)
		}
	}
}

func TestObservedBodyFailureCanContinueAtRelay(t *testing.T) {
	s, calls := relayFixture(t, http.StatusOK, nil)
	officialCalls := sampleCount0
	s.client.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		officialCalls++
		return nil, errors.New(testShouldNotRestartKnownFailedStream)
	})
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	req.Header.Set(headerRange, testBytes3)
	res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA, AfterBodyFailure: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	if officialCalls != wantCount0 || *calls != wantCount1 || source != RelayID {
		t.Fatal(msgObservedStreamFailureDidNotContinueAtRelay)
	}
}

func TestUserRelayOrderAndDisable(t *testing.T) {
	s, _ := relayFixture(t, sampleCount0, errors.New(testOffline))
	choices := DefaultRelays()
	choices[firstIndex], choices[fourthIndex] = choices[fourthIndex], choices[firstIndex]
	s.relayPreferred = RelayID
	s.SetRelayChoices(choices)
	var hosts []string
	s.relayClient.Transport = diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(testBody)), Request: req}, nil
	})
	req, requestErr := http.NewRequest(http.MethodGet, assetTestURL, nil)
	if requestErr != nil {
		t.Fatal(requestErr)
	}
	res, source, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA})
	if err != nil || source != choices[firstIndex].ID || len(hosts) != singleItem {
		t.Fatal(source, err, hosts)
	}
	if err := res.Body.Close(); err != nil {
		t.Error(err)
	}
	for i := range choices {
		choices[i].Enabled = false
	}
	s.SetRelayChoices(choices)
	if _, _, err := s.DoAsset(req, AssetPolicy{SHA256: testSHA}); err == nil || len(hosts) != singleItem {
		t.Fatal(msgDisabledSourceUsed, hosts)
	}
}
