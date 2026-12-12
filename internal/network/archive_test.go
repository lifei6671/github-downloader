package network

import (
	"net/http"
	"testing"
)

func TestSourceArchiveRedirect(t *testing.T) {
	const source = "https://github.com/o/r/archive/refs/tags/v%2F1.zip"
	const target = "https://codeload.github.com/o/r/zip/refs/tags/v/1"
	for _, tc := range []struct {
		from, to string
		ok       bool
	}{
		{source, target, true},
		{urlGithubComORArchiveRefsTagsV1TarGz, urlCodeloadGithubComORTarGzRefsTagsV1, true},
		{urlGithubComORReleasesDownloadV1AppZip, target, false},
		{source, target + zeroText, false},
		{source, urlCodeloadGithubComOOtherZipRefsTagsV1, false},
		{source, urlCodeloadGithubComORZipRefsTagsV1, false},
		{source, urlCodeloadGithubCom444ORZipRefsTagsV1, false},
		{source, target + testS1, false},
		{source + testS1, target, false},
		{urlGithubComORArchiveRefsTagsZip, urlCodeloadGithubComORZipRefsTags, false},
		{urlGithubComORArchiveRefsTagsV1Zip, urlCodeloadGithubComORZipRefsTagsV12, false},
		{source, urlCodeloadGithubComORTarGzRefsTagsV12, false},
		{target, target, false},
	} {
		s := New(nil, true)
		calls := 0
		s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				res := budgetResponse(r, 302)
				res.Header.Set(headerLocation, tc.to)
				return res, nil
			}
			return budgetResponse(r, 200), nil
		})
		req, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet, tc.from, nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		res, err := s.Do(req)
		if res != nil {
			if err := res.Body.Close(); err != nil {
				t.Error(err)
			}
		}
		s.Close()
		if (err == nil) != tc.ok || (calls == 2) != tc.ok {
			t.Errorf(msgCallsErr, tc.from, tc.to, calls, err)
		}
	}
}
