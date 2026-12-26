package network

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	filterTestPath     = "Owner/app"
	filterInvalidPath  = "owner/name\") { viewer { login } }"
	filterTestAssets   = "releaseAssets(first:1){totalCount}"
	filterTestReleases = "releases(first:%d"
	filterTestCursor   = "cursor"
	filterTestDepth    = 100
)

func TestReleaseFilterHistoryBudget(t *testing.T) {
	target := ReleaseFilterTarget{Path: filterTestPath}
	total := emptyCount
	for step := firstPage; step <= ReleaseFilterLastStep; step++ {
		ctx, _, err := ReleaseFilterRequest(t.Context(), []ReleaseFilterTarget{target}, step)
		if err != nil {
			t.Fatal(err)
		}
		doc := ctx.Value(filterDocument{}).(string)
		size := releaseFilterPageSize
		if step == firstPage {
			size = releaseFilterPreview
		} else if step == firstPage+singleItem {
			size -= releaseFilterPreview
		}
		if !strings.Contains(doc, fmt.Sprintf(filterTestReleases, size)) || strings.Contains(doc, filterTestCursor) != (step > firstPage) {
			t.Fatal(step, doc)
		}
		total += size
		target.After = filterTestCursor
	}
	if total != filterTestDepth {
		t.Fatal(total)
	}
}

func TestReleaseFilterTransport(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	account := s.NewAccountTransport()
	for _, targets := range [][]ReleaseFilterTarget{nil, {{Path: filterInvalidPath}}, make([]ReleaseFilterTarget, ReleaseFilterBatchSize+singleItem)} {
		if _, _, err := ReleaseFilterRequest(t.Context(), targets, firstPage); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(err)
		}
	}
	ctx, target, err := ReleaseFilterRequest(t.Context(), []ReleaseFilterTarget{{Path: filterTestPath}}, firstPage)
	if err != nil {
		t.Fatal(err)
	}
	calls := emptyCount
	account.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != releaseFilterEndpoint || req.Header.Get(headerAuthorization) != bearerPrefix+testListCredential || req.Header.Get(headerContentType) != string(jsonMediaType) || req.GetBody == nil {
			t.Fatal(ErrAccountEndpoint)
		}
		b, err := io.ReadAll(req.Body)
		if err != nil || !strings.Contains(string(b), filterTestAssets) {
			t.Fatal(err)
		}
		body, err := req.GetBody()
		if err != nil {
			t.Fatal(err)
		}
		defer body.Close()
		rewound, err := io.ReadAll(body)
		if err != nil || string(rewound) != string(b) {
			t.Fatal(ErrAccountEndpoint, err)
		}
		res := budgetResponse(req, http.StatusOK)
		res.Header.Set(headerXRateLimitRemaining, zeroText)
		res.Header.Set(headerXRateLimitResource, string(graphResource))
		return res, nil
	}))
	if _, err := account.API(t.Context(), testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
	account.registryOnly = true
	if _, err := account.API(ctx, testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
	account.registryOnly = false
	res, err := account.API(ctx, testListAccountID, target, testListCredential)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if _, err := account.API(ctx, testListAccountID, target, testListCredential); !errors.Is(err, ErrBudget) || calls != singleItem || !s.Quota(testListAccountID).Reset.IsZero() || !s.SearchQuota(testListAccountID).Reset.IsZero() {
		t.Fatal(err, calls)
	}
}
