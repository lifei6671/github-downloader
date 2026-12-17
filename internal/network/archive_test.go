package network

import (
	"net/http"
	"testing"
)

const (
	archiveRedirectSource = "https://github.com/o/r/archive/refs/tags/v%2F1.zip"
	archiveRedirectTarget = "https://codeload.github.com/o/r/zip/refs/tags/v/1"
)

func TestSourceArchiveRedirect(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		ok       bool
	}{
		{archiveRedirectSource, archiveRedirectTarget, true},
		{urlGithubComORArchiveRefsTagsV1TarGz, urlCodeloadGithubComORTarGzRefsTagsV1, true},
		{urlGithubComORReleasesDownloadV1AppZip, archiveRedirectTarget, false},
		{archiveRedirectSource, archiveRedirectTarget + zeroText, false},
		{archiveRedirectSource, urlCodeloadGithubComOOtherZipRefsTagsV1, false},
		{archiveRedirectSource, urlCodeloadGithubComORZipRefsTagsV1, false},
		{archiveRedirectSource, urlCodeloadGithubCom444ORZipRefsTagsV1, false},
		{archiveRedirectSource, archiveRedirectTarget + testS1, false},
		{archiveRedirectSource + testS1, archiveRedirectTarget, false},
		{urlGithubComORArchiveRefsTagsZip, urlCodeloadGithubComORZipRefsTags, false},
		{urlGithubComORArchiveRefsTagsV1Zip, urlCodeloadGithubComORZipRefsTagsV12, false},
		{archiveRedirectSource, urlCodeloadGithubComORTarGzRefsTagsV12, false},
		{archiveRedirectTarget, archiveRedirectTarget, false},
	} {
		s := New(nil, true)
		calls := sampleCount0
		s.client.Transport = diagnosticTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == wantCount1 {
				res := budgetResponse(r, http.StatusFound)
				res.Header.Set(headerLocation, tc.to)
				return res, nil
			}
			return budgetResponse(r, http.StatusOK), nil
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
		if (err == nil) != tc.ok || (calls == wantCount2) != tc.ok {
			t.Errorf(msgCallsErr, tc.from, tc.to, calls, err)
		}
	}
}
