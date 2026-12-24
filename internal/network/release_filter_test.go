package network

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	filterTestPath    = "Owner/app"
	filterInvalidPath = "owner/name\") { viewer { login } }"
	filterTestAssets  = "releaseAssets(first:1){totalCount}"
)

func TestReleaseFilterTransport(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	account := s.NewAccountTransport()
	for _, targets := range [][]ReleaseFilterTarget{nil, {{Path: filterInvalidPath}}, make([]ReleaseFilterTarget, SearchPageSize+singleItem)} {
		if _, _, err := ReleaseFilterRequest(t.Context(), targets); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(err)
		}
	}
	ctx, target, err := ReleaseFilterRequest(t.Context(), []ReleaseFilterTarget{{Path: filterTestPath}})
	if err != nil {
		t.Fatal(err)
	}
	calls := emptyCount
	account.transport.RegisterProtocol(httpsScheme, diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != releaseFilterEndpoint || req.Header.Get(headerAuthorization) != bearerPrefix+testListCredential || req.Header.Get(headerContentType) != string(jsonMediaType) || req.GetBody != nil {
			t.Fatal(ErrAccountEndpoint)
		}
		b, err := io.ReadAll(req.Body)
		if err != nil || !strings.Contains(string(b), filterTestAssets) {
			t.Fatal(err)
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
