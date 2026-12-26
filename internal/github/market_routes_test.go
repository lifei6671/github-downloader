package github

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	testMarketPage = `<meta name="octolytics-dimension-repository_id" content="1500376503">
 <meta name="octolytics-dimension-user_id" content="3665700">
 <meta name="octolytics-dimension-repository_nwo" content="lifei6671/github-downloader-registry">
 <meta name="octolytics-dimension-repository_public" content="true">
 <script data-target="react-app.embeddedData">{"payload":{"codeViewTreeRoute":{"refInfo":{"name":"catalog","refType":"branch","currentOid":"` + catSHA + `"}}}}</script>`
	testMarketOwner = "3665700"
	testWrongOwner  = "3665701"
	testTagType     = "tag"
)

func TestMarketWebRequiresOfficialIdentityAndBranch(t *testing.T) {
	s := network.New(nil, true)
	defer s.Close()
	s.SetFallbackEnabled(true)
	prior := CatalogBinding{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: ProjectCatalog, Commit: catSHA, Representation: CatalogMedia}
	page := testMarketPage
	var apiErr error = network.TLSTimeout
	calls := emptyCount
	c := CatalogReader{Market: s.MarketRoutes(), HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.String() {
		case repositoryAPIBase + ProjectCatalog:
			return nil, apiErr
		case marketTreeURL:
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(page))}, nil
		default:
			t.Fatal(r.URL)
			return nil, ErrCatalog
		}
	})}
	f, err := c.Fetch(t.Context(), ProjectCatalog, prior)
	if err != nil || f.CatalogBinding != prior || f.Data != nil || calls != catTwo {
		t.Fatal(f, err, calls)
	}
	page = strings.ReplaceAll(testMarketPage, testMarketOwner, testWrongOwner)
	if _, err = c.Fetch(t.Context(), ProjectCatalog, prior); !errors.Is(err, ErrCatalogIdentity) {
		t.Fatal(err)
	}
	page = strings.ReplaceAll(testMarketPage, marketBranchType, testTagType)
	if _, err = c.Fetch(t.Context(), ProjectCatalog, prior); !errors.Is(err, ErrCatalog) {
		t.Fatal(err)
	}
	for _, cause := range []error{network.ErrBudget, network.ErrProxyConnect, &network.StatusError{Status: http.StatusForbidden}, &network.StatusError{Status: http.StatusServiceUnavailable, RetryAfter: catETag}} {
		apiErr = cause
		calls = emptyCount
		if _, err = c.Fetch(t.Context(), ProjectCatalog, prior); !errors.Is(err, cause) || calls != singleItem {
			t.Fatal(err, calls)
		}
	}
}
