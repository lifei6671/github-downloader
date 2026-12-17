package github

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	renamedRepo = "owner/new"
	boundID     = 1
	boundOwner  = 2
	numberPath  = "1"
)

func TestCatalogRenamed(t *testing.T) {
	reader := CatalogReader{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusOK
		body := strings.ReplaceAll(catParent, catRepo, renamedRepo)
		switch req.URL.String() {
		case repositoryAPIBase + catRepo:
			status = http.StatusMovedPermanently
		case repositoryByID + numberPath, repositoryAPIBase + renamedRepo:
		case repositoryAPIBase + renamedRepo + catalogRefPath:
			body = catRef
		case repositoryAPIBase + renamedRepo + catalogFile + catSHA:
			body = catBody
		default:
			t.Fatal(req.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	r, e := reader.Fetch(t.Context(), catRepo, CatalogBinding{RepoID: boundID, OwnerID: boundOwner, Name: catRepo})
	if e != nil || r.Name != renamedRepo {
		t.Fatal(r, e)
	}
}
