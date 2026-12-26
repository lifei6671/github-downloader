package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	marketTestCommit = "0123456789abcdef0123456789abcdef01234567"
	marketTestData   = "verified public marketplace bytes"
	marketWrongData  = "<html>error</html>"
)

func marketResponse(req *http.Request, data string) *http.Response {
	res := budgetResponse(req, http.StatusOK)
	res.Body = io.NopCloser(strings.NewReader(data))
	return res
}

func marketDigest() string {
	sum := sha256.Sum256([]byte(marketTestData))
	return hex.EncodeToString(sum[:])
}

func TestMarketFilesSwitchAndVerify(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		if s.MarketRoutes() != nil {
			t.Fatal(msgUnapprovedFallbackStarted)
		}
		s.SetFallbackEnabled(true)
		sources := RelaySources()
		var calls []string
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != marketRawBase+marketTestCommit+slash+marketIndex {
				t.Fatal(r.URL)
			}
			return marketResponse(r, marketTestData), nil
		})
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if !strings.HasPrefix(r.URL.String(), httpsPrefix+r.URL.Host+slash+marketRawBase+marketTestCommit+slash) || r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString || r.Header.Get(headerIfRange) != emptyString {
				t.Fatal(r.URL, r.Header)
			}
			calls = append(calls, r.URL.Host)
			switch r.URL.Host {
			case sources[firstIndex].Host:
				<-r.Context().Done()
				return nil, r.Context().Err()
			case sources[secondIndex].Host:
				return marketResponse(r, marketWrongData), nil
			default:
				return marketResponse(r, marketTestData), nil
			}
		})
		m := s.MarketRoutes()
		if _, err := m.Index(t.Context(), marketTestCommit); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Catalog(t.Context(), marketTestCommit, emptyString); !errors.Is(err, ErrMarketFile) {
			t.Fatal(err)
		}
		if _, err := m.Catalog(t.Context(), parentDir, marketDigest()); !errors.Is(err, ErrMarketFile) {
			t.Fatal(err)
		}
		start := time.Now()
		ctx, events := captureRoutes(t, MarketList)
		b, err := m.Catalog(ctx, marketTestCommit, marketDigest())
		if err != nil || string(b) != marketTestData || time.Since(start) != marketAttempt {
			t.Fatal(calls, err, time.Since(start))
		}
		if len(*events) != sampleCount3 || (*events)[firstIndex].Fallback ||
			(*events)[secondIndex].Reason != string(registryTimeout) || (*events)[thirdIndex].Reason != routeDigest ||
			(*events)[thirdIndex].Source != sources[thirdIndex].ID || !(*events)[thirdIndex].Fallback {
			t.Fatal(*events)
		}
		if _, err = m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); err != nil {
			t.Fatal(err)
		}
		// A separate artwork fetch should also skip both unhealthy sites.
		if _, err = s.MarketRoutes().IconPart(t.Context(), marketTestCommit, secondIndex, marketDigest()); err != nil {
			t.Fatal(err)
		}
		want := []string{sources[firstIndex].Host, sources[secondIndex].Host, sources[thirdIndex].Host, sources[thirdIndex].Host, sources[thirdIndex].Host}
		if !slices.Equal(calls, want) || s.RelayOrder()[firstIndex] != RelayID {
			t.Fatal(calls, s.RelayOrder())
		}
	})
}

func TestMarketFallbackAndRevocation(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		var calls []string
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls = append(calls, r.URL.Host)
			return marketResponse(r, marketTestData), nil
		})
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls = append(calls, r.URL.Host)
			if revoke {
				s.SetFallbackEnabled(false)
			}
			res := budgetResponse(r, http.StatusTooManyRequests)
			res.Header.Set(headerRetryAfter, test120)
			return res, nil
		})
		m := s.MarketRoutes()
		b, err := m.Catalog(t.Context(), marketTestCommit, marketDigest())
		want := []string{RelayHost, pathGhproxyNet, iconHost}
		if revoke {
			want = []string{RelayHost, iconHost}
		}
		if err != nil || string(b) != marketTestData || !slices.Equal(calls, want) {
			t.Fatal(calls, err)
		}
	}
}

func TestMarketOfficialOrderAndAccessPolicy(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.SetAssetOrder(officialFirstOrder())
	status := http.StatusForbidden
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if status == noHTTPStatus {
			return nil, TLSTimeout
		}
		return budgetResponse(r, status), nil
	})
	calls := emptyCount
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return marketResponse(r, marketTestData), nil
	})
	m := s.MarketRoutes()
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err == nil || calls != emptyCount {
		t.Fatal(err, calls)
	}
	status = noHTTPStatus
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err != nil || calls != singleItem {
		t.Fatal(err, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Catalog(ctx, marketTestCommit, marketDigest()); !errors.Is(err, context.Canceled) || calls != singleItem {
		t.Fatal(err, calls)
	}
}
