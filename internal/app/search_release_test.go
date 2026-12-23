package app

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	searchTestOrgParentPath = "/repos/Org/tool"
	searchTestOrgParent     = `{"id":42,"full_name":"Org/tool","private":false}`
)

func TestSearchAcceptanceIsTheHistoryBoundary(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	select {
	case <-a.Library.Changed:
	default:
	}
	calls := emptyCount
	a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		calls++
		body := fixtureQueryCacheAndRefresh
		if req.URL.Path == searchTestOrgParentPath {
			body = searchTestOrgParent
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s, err := a.SelectRepository(ctx, testOrg, testTool, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Release(ctx, emptyString, false)
	if err != nil || r.RepositoryID != sampleID42 {
		t.Fatal(r, err)
	}
	if recent, err := a.Recent(ctx); err != nil || len(recent) != emptyCount || len(a.Library.Changed) != emptyCount {
		t.Fatal(recent, err)
	}
	if err := a.AcceptSearchRelease(ctx, s, r); err != nil {
		t.Fatal(err)
	}
	if recent, err := a.Recent(ctx); err != nil || len(recent) != singleItem || recent[firstIndex] != testOrgTool || len(a.Library.Changed) != singleItem {
		t.Fatal(recent, err)
	}
	if hit, err := s.Release(ctx, emptyString, false); err != nil || !hit.Cached || hit.RepositoryID != sampleID42 {
		t.Fatal(hit, err)
	}
	before := calls
	reopened, err := a.SelectRepository(ctx, testOrg, testTool, sampleID42)
	if err != nil {
		t.Fatal(err)
	}
	if hit, err := reopened.Release(ctx, emptyString, false); err != nil || !hit.Cached || !hit.FetchedAt.Equal(r.FetchedAt) || calls != before {
		t.Fatal(hit, err, calls, before)
	}
	// A path-only candidate must still resolve its official repository ID.
	unknown, err := a.SelectRepository(ctx, testOrg, testTool, unsetID)
	if err != nil || unknown.ID != sampleID42 || calls != before+singleItem {
		t.Fatal(unknown, err, calls)
	}
}
