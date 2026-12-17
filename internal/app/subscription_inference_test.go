package app

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

func TestInferredRulesDispatchOnce(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileClientLinuxX8664Zip, fileClientLinuxArm64Zip, fileClientWinX64Zip, fileClientWinAarch64Zip}
	// Simulate a partial embedded asset list. Fetch the complete official
	// snapshot before learning the diagonal of the OS / CPU matrix.
	r, err := f.a.RuleRelease(f.ctx, f.s, github.Release{ID: sampleID3, Tag: guardTag, Assets: []github.Asset{{Name: f.entries[firstIndex]}}})
	if err != nil || len(r.Assets) != wantCount4 {
		t.Fatal(r, err)
	}
	selected := []github.Asset{r.Assets[firstIndex], r.Assets[fourthIndex]}
	plans := assetmatch.InferRules(r, selected, nil)
	if len(plans) == emptyCount || len(plans[firstIndex].Rules) != wantCount2 {
		t.Fatal(plans)
	}
	rules := plans[firstIndex].Rules
	// Another existing subscription rule overlaps the first inferred rule.
	rules = append(rules, assetmatch.Rule{ID: sampleExisting, Enabled: true, Policy: assetmatch.All, Extension: testZip, Include: []string{sampleLinux, sampleX8664}})
	f.s, err = f.a.saveSubscription(f.ctx, f.s, rules, nil, f.now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	stored, err := f.a.Subscription(f.ctx, f.s.EntryID, f.s.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := assetmatch.MatchSubscription(r, stored.Rules(), true)
	if err != nil || p.Count != wantCount2 || len(p.Matches[firstIndex].Rules) != wantCount2 {
		t.Fatal(p, err)
	}
	result := f.check(t, true, f.now.Add(testHours5*time.Hour))
	if len(result.Tasks) != wantCount2 {
		t.Fatal(result)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if task.Resource.AssetID != sampleID301 && task.Resource.AssetID != sampleID304 {
			t.Fatal(task.Resource)
		}
	}
	if again := f.check(t, true, f.now.Add(testHours6*time.Hour)); len(again.Tasks) != emptyCount || len(f.a.Downloads.Tasks()) != wantCount2 {
		t.Fatal(again)
	}
}

func TestRuleReleaseAllPages(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	partial := false
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, previewTestAssets) {
			return f.Do(req)
		}
		res := &http.Response{Request: req, StatusCode: http.StatusOK, Header: make(http.Header)}
		page := req.URL.Query().Get(previewTestPage)
		body := jsonRuleReleaseAllPagesId10Name
		if page == previewTestFirstPage {
			res.Header.Set(previewTestLink, previewTestAssetNext)
		} else if page == text2 {
			if partial {
				res.StatusCode = http.StatusServiceUnavailable
			}
			body = jsonRuleReleaseAllPagesId11Name
		} else {
			t.Fatalf(msgUnexpectedRequestS, req.URL)
		}
		res.Body = io.NopCloser(strings.NewReader(body))
		return res, nil
	})
	r := github.Release{ID: sampleID3, Tag: guardTag}
	full, err := f.a.RuleRelease(f.ctx, f.s, r)
	if err != nil || len(full.Assets) != wantCount2 {
		t.Fatal(full, err)
	}
	p := assetmatch.InferRules(full, full.Assets[:sampleCount1], nil)
	if p[firstIndex].Extra != wantCount0 || p[firstIndex].Match != wantCount1 || p[firstIndex].Rules[firstIndex].OS != sampleLinux {
		t.Fatal(p)
	}
	partial = true
	if err := f.a.GitHub.InvalidateReleasePreview(f.ctx, previewTestOwner, previewTestRepo); err != nil {
		t.Fatal(err)
	}
	if bad, err := f.a.RuleRelease(f.ctx, f.s, r); err == nil || len(bad.Assets) != emptyCount {
		t.Fatal(msgPageFailureExposedAPartialTrainingSet, bad, err)
	}
}

const (
	fileClientLinuxArm64Zip                  = "client-linux-arm64.zip"
	fileClientLinuxX8664Zip                  = "client-linux-x86_64.zip"
	fileClientWinAarch64Zip                  = "client-win-aarch64.zip"
	fileClientWinX64Zip                      = "client-win-x64.zip"
	jsonRuleReleaseAllPagesId10Name          = `[{"id":10,"name":"app-linux-amd64.zip","state":"uploaded","size":40,"browser_download_url":"https://github.com/example/client/releases/download/v1.3/app-linux-amd64.zip"}]`
	jsonRuleReleaseAllPagesId11Name          = `[{"id":11,"name":"app-windows-amd64.zip","state":"uploaded","size":40,"browser_download_url":"https://github.com/example/client/releases/download/v1.3/app-windows-amd64.zip"}]`
	msgPageFailureExposedAPartialTrainingSet = "page failure exposed a partial training set"
	msgUnexpectedRequestS                    = "unexpected request %s"
	sampleExisting                           = "existing"
	sampleLinux                              = "linux"
	sampleX8664                              = "x86_64"
	text2                                    = "2"
)
