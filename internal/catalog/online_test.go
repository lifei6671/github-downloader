package catalog

import (
	"context"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	parentBody   = `{"id":123456,"private":false,"full_name":"example-owner/example-app"}`
	wrongBody    = `{"id":42,"private":false,"full_name":"example-owner/example-app"}`
	latestBody   = `{"id":234567,"tag_name":"v1.2.3","published_at":"2026-12-14T10:00:00Z"}`
	firstBody    = `[{"id":345678,"name":"windows-x64.zip","size":1,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.3/windows-x64.zip"}]`
	nextBody     = `[{"id":345679,"name":"windows-x64b.zip","size":2,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.3/windows-x64b.zip"}]`
	nextLink     = `<https://api.github.com/repositories/123456/releases/234567/assets?per_page=100&page=2>; rel="next"`
	link         = "Link"
	correctState = "uploaded"
	pendingState = "starter"
	sizeField    = `"size":2,`
)

type mockScan struct {
	replies []string
	step    int
}

func (m *mockScan) Do(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || m.step >= len(m.replies) {
		return nil, context.DeadlineExceeded
	}
	body := m.replies[m.step]
	m.step++
	h := make(http.Header)
	if m.step == maxSamples {
		h.Set(link, nextLink)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: h}, nil
}
func TestLivePagination(t *testing.T) {
	_, tree, _ := example(t)
	tree.Packages[zero].Profiles[zero].Rules[zero].Policy = assetmatch.Unique
	for _, last := range []string{nextBody, strings.ReplaceAll(nextBody, correctState, pendingState), strings.ReplaceAll(nextBody, sizeField, empty), empty} {
		src := &mockScan{replies: []string{parentBody, latestBody, firstBody}}
		if last != empty {
			src.replies = append(src.replies, last)
		}
		facts, e := tree.Collect(t.Context(), &github.Client{HTTP: src}, Catalog{}, time.Now)
		if e != nil {
			t.Fatal(e)
		}
		v, e := tree.Resolve(facts, Catalog{})
		if e != nil {
			t.Fatal(e)
		}
		row := v.Rows[zero]
		if last == nextBody {
			if row.Display.Status != Ready || row.Display.Profiles[zero].Status != Ambiguous || len(row.Matches[zero].Conflicts) != secondPage || row.Count != zero {
				t.Fatal(row)
			}
		} else if row.Display.Status != Unavailable || row.Issue != Retry {
			t.Fatal(row)
		}
	}
	if _, e := tree.Collect(t.Context(), &github.Client{HTTP: &mockScan{replies: []string{wrongBody}}}, Catalog{}, time.Now); e == nil {
		t.Fatal(ErrChanged)
	}
}
