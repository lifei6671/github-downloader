package library

import (
	"net/http"
	"testing"
)

const (
	submissionRawIcon      = "https://raw.githubusercontent.com/owner/repo/dev/app-icon.png"
	submissionExternalPath = "https://example.com/image.png"
	submissionQueryPath    = "logo.png?token=private"
)

func TestMarketSubmissionIcon(t *testing.T) {
	ctx := t.Context()
	png := iconFixture(t, sampleCount64, sampleCount64)
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == testOwnerRepoDevAppIconPng {
			return iconResponse(http.StatusOK, testFirst, png), nil
		}
		return iconResponse(http.StatusOK, testReadme, []byte(testLogoAppIconPng)), nil
	})
	check := func(repo, branch, want string) {
		t.Helper()
		got, err := i.SubmissionIcon(ctx, sampleCount1, repo, branch)
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	check(testOwnerRepo, testDev, emptyString)
	if _, err := i.Refresh(ctx, sampleCount1, testOwnerRepo, testDev, nil); err != nil {
		t.Fatal(err)
	}
	check(testOwnerRepo, testDev, submissionRawIcon)
	check(testOtherRepo, testDev, emptyString)
	check(testOwnerRepo, emptyString, emptyString)
	if _, err := i.SetLocal(ctx, sampleCount1, testOwnerRepo, png); err != nil {
		t.Fatal(err)
	}
	check(testOwnerRepo, testDev, emptyString)
	if _, err := i.SetLocal(ctx, sampleCount1, testOwnerRepo, nil); err != nil {
		t.Fatal(err)
	}
	check(testOwnerRepo, testDev, submissionRawIcon)
	var original iconRecord
	if err := i.db.Get(ctx, testLibraryIcon1, &original); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*iconRecord){
		func(r *iconRecord) { r.PendingImage = true },
		func(r *iconRecord) { r.Embedded = true },
		func(r *iconRecord) { r.Path = submissionExternalPath },
		func(r *iconRecord) { r.Path = submissionQueryPath },
		func(r *iconRecord) { r.Hash = testOtherRepo },
	} {
		rec := original
		change(&rec)
		if err := i.db.Put(ctx, testLibraryIcon1, rec); err != nil {
			t.Fatal(err)
		}
		check(testOwnerRepo, testDev, emptyString)
	}
}
