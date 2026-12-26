package network

import (
	"net/http"
	"testing"
)

const (
	introFixtureRepo   = "u/r"
	introFixtureBranch = "feature/current"
	introFixturePath   = "docs/README_CN.md"
	introFixtureOther  = "docs/README_CN.md/../other"
	introFixtureDelay  = "20"
)

func TestReadmeSendBudget(t *testing.T) {
	for _, source := range []ReadmeSource{ReadmeRaw, ReadmeDefault, ReadmeFile, ReadmeDirectory} {
		for _, delay := range []string{emptyString, introFixtureDelay} {
			s := New(nil, false)
			count := sampleCount0
			s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
				count++
				if r.Header.Get(headerCookie) != emptyString || r.Header.Get(headerAuthorization) != emptyString {
					t.Fatal(msgIncorrectRawHeaders)
				}
				res := budgetResponse(r, http.StatusServiceUnavailable)
				if delay != emptyString {
					res.Header.Set(headerRetryAfter, delay)
				}
				return res, nil
			})
			req, err := ReadmeRequest(t.Context(), introFixtureRepo, introFixtureBranch, introFixturePath, source)
			if err != nil {
				t.Fatal(err)
			}
			if source == ReadmeRaw {
				req.Header.Set(headerAuthorization, testTest)
				req.Header.Set(headerCookie, testTest)
			} else if !allowedReadme(req.Context(), req.URL) {
				t.Fatal(req.URL)
			}
			res, err := s.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			s.Close()
			if count != singleItem || res.StatusCode != http.StatusServiceUnavailable {
				t.Fatal(count, res.StatusCode)
			}
			req.URL.Path += slash
			if allowedReadme(req.Context(), req.URL) {
				t.Fatal(req.URL)
			}
		}
	}
	if _, err := ReadmeRequest(t.Context(), introFixtureRepo, introFixtureBranch, introFixtureOther, ReadmeFile); err == nil {
		t.Fatal(introFixtureOther)
	}
}
