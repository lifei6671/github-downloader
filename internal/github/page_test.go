package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func TestOfficialPageFallbackUsesRealDelayedAssets(t *testing.T) {
	main, err := os.ReadFile(testTestdataJqMainHtml)
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := os.ReadFile(testTestdataJqAssetsHtml)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Host+req.URL.EscapedPath())
		if req.URL.Host == apiHost {
			return nil, errors.New(testAPIUnavailable)
		}
		body := main
		if strings.Contains(req.URL.Path, testExpandedAssets) {
			body = fragment
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	r, err := c.Fetch(context.Background(), Query{Owner: testJqlang, Repo: testJq, Tag: testJq182})
	if err != nil || r.Provider != sourceOfficialWeb || r.Tag != testJq182 || len(r.Assets) != singleItem {
		t.Fatalf(msgPageFallback, r, err)
	}
	asset := r.Assets[firstIndex]
	if asset.ID != unsetID || asset.Size != -unitStep || asset.Name != testJq182TarGz || asset.SHA256() != fixtureOfficialPageFallbackUsesRealDelayedAssets {
		t.Fatalf(msgInventedOrLostMetadata, asset)
	}
	if len(calls) != wantCount3 || !strings.Contains(calls[thirdIndex], testExpandedAssets) {
		t.Fatalf(msgWrongProviderOrder, calls)
	}
	upper, err := c.Fetch(context.Background(), Query{Owner: testJqlang2, Repo: testJQ, Tag: testJq182})
	if err != nil || len(upper.Assets) != singleItem || upper.Assets[firstIndex].URL != asset.URL {
		t.Fatalf(msgCanonicalRepositoryCasingRejected, upper, err)
	}
}

func TestAccessAndMalformedAPIDoNotStartPageFallback(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := sampleCount0
			c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fixtureAccessAndMalformedAPIDoNotStartPageFallback))}, nil
			})}
			if _, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB}); err == nil || calls != wantCount1 {
				t.Fatalf(msgAPIErrorBypassedCalls, calls)
			}
		})
	}
}

func TestPageBudgetCancellationAndUnexpectedFragment(t *testing.T) {
	for _, fragment := range []string{urlEvilTestABReleasesExpandedAssetsV1, urlGithubComXBReleasesExpandedAssetsV1, urlGithubComABReleasesExpandedAssetsV2} {
		calls := sampleCount0
		c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == wantCount1 {
				return nil, errors.New(testOffline)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fixturePageBudgetCancellationAndUnexpectedFragment + fragment + testIncludeFragment))}, nil
		})}
		if _, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB, Tag: testV1}); err == nil || calls != wantCount2 {
			t.Fatal(msgUnexpectedFragmentFetched)
		}
	}
	c := Client{timeout: testMilliseconds20 * time.Millisecond, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	if _, err := c.Fetch(context.Background(), Query{Owner: anchorTag, Repo: testB}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(msgBudgetErrorLost, err)
	}
}

func TestEmptyReleaseAndChangedStructureAreDistinct(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{fixtureEmptyReleaseAndChangedStructureAreDistinct, true},
		{fixtureEmptyReleaseAndChangedStructureAreDistinct2, false},
		{fixtureEmptyReleaseAndChangedStructureAreDistinct3, false},
		{fixtureEmptyReleaseAndChangedStructureAreDistinct4, false},
	} {
		doc, parseErr := html.Parse(strings.NewReader(tc.body))
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		assets, err := pageAssets(doc, anchorTag, testB, testV1)
		if (err == nil) != tc.valid || len(assets) != emptyCount {
			t.Fatalf(msgEmptyReleaseAndChangedStructureAreDistinct, tc.body, assets, err)
		}
	}
}
