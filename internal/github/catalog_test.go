package github

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	catRepo   = "owner/demo"
	catParent = `{"id":1,"owner":{"id":2},"full_name":"owner/demo","private":false}`
	catSHA    = "0123456789abcdef0123456789abcdef01234567"
	catRef    = `{"ref":"refs/heads/catalog","object":{"type":"commit","sha":"` + catSHA + `"}}`
	catBody   = "catalog"
	catToken  = "Authorization"
	catCookie = "Cookie"
	catProxy  = "Proxy-Authorization"
	catTwo    = 2
	catFour   = 4
	catETag   = `"catalog"`
	catTag    = "refs/tags/catalog"
	catRaw    = "https://raw.githubusercontent.com/owner/demo/catalog/catalog.json"
	badPath   = "owner/demo/blob/main/catalog.json"
	catQuery  = "?ref=main"
)

func TestReadCatalog(t *testing.T) {
	var calls int
	code := http.StatusOK
	ref, final := catRef, catParent
	var content bytes.Buffer
	reader := CatalogReader{HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		for _, k := range []string{catToken, catCookie, catProxy} {
			if r.Header.Get(k) != emptyString {
				t.Fatal(k)
			}
		}
		body := catParent
		status := http.StatusOK
		h := make(http.Header)
		switch r.URL.String() {
		case repositoryAPIBase + catRepo:
			if calls == catFour {
				body = final
			}
		case repositoryAPIBase + catRepo + catalogRefPath:
			body = ref
			status = code
			h.Set(headerETag, catETag)
		case repositoryAPIBase + catRepo + catalogFile + catSHA:
			if r.Header.Get(headerAccept) != CatalogMedia {
				t.Fatal(r.Header)
			}
			body = catBody
			if content.Len() > emptyCount {
				body = content.String()
				h.Set(catalogEncoding, compressed)
			}
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	file, e := reader.Fetch(t.Context(), catalogHost+catRepo+catalogPage, CatalogBinding{})
	if e != nil || calls != catFour || string(file.Data) != catBody {
		t.Fatal(e, calls)
	}
	for _, status := range []int{http.StatusOK, http.StatusNotModified} {
		code = status
		calls = emptyCount
		v, e := reader.Fetch(t.Context(), catRepo, file.CatalogBinding)
		if e != nil || calls != catTwo || v.Data != nil {
			t.Fatal(e, calls)
		}
	}
	for _, invalid := range []string{catRaw, badPath, catRepo + catQuery} {
		if _, e = CatalogName(invalid); e == nil {
			t.Fatal(invalid)
		}
	}
	for _, status := range []int{http.StatusNotModified, http.StatusMovedPermanently} {
		code = status
		if _, e = reader.Fetch(t.Context(), catRepo, CatalogBinding{}); e == nil {
			t.Fatal(status)
		}
	}
	code = http.StatusOK
	for _, bad := range []string{strings.ReplaceAll(catRef, catalogRef, catTag), strings.ReplaceAll(catRef, catalogObject, catTag)} {
		ref = bad
		if _, e = reader.Fetch(t.Context(), catRepo, CatalogBinding{}); e == nil {
			t.Fatal(bad)
		}
	}
	ref = catRef
	calls = emptyCount
	final = catBody
	if _, e = reader.Fetch(t.Context(), catRepo, CatalogBinding{}); e == nil {
		t.Fatal(final)
	}
	final = catParent
	calls = emptyCount
	z := gzip.NewWriter(&content)
	_, _ = z.Write(make([]byte, catalogLimit+responseOverflowByte))
	_ = z.Close()
	if _, e = reader.Fetch(t.Context(), catRepo, CatalogBinding{}); e == nil {
		t.Fatal(ErrCatalog)
	}
}
