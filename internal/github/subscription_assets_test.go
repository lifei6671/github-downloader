package github

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const assetPageJSON = `{"id":1,"name":"a.apk","state":"uploaded","size":0,"browser_download_url":"https://github.com/a/b/releases/download/v1/a.apk"}`

func TestSubscriptionAssetPages(t *testing.T) {
	body := openBracket + assetPageJSON + closeBracket
	next := emptyString
	status := http.StatusOK
	c := &Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		h := make(http.Header)
		if next != emptyString {
			h.Set(previewLinkHeader, next)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	s := &SubscriptionSource{client: c, owner: anchorTag, repo: testB, id: sampleID1}
	r := Release{ID: sampleID2, Tag: testV1, Assets: []Asset{{ID: sampleID3, Name: sampleEmbedded}}}
	ctx := t.Context()
	scan := s.NewAssetScan(r, sampleCount1)
	next = htmlSubscriptionAssetPagesHttpsApiGithub
	if more, err := s.ReadAssets(ctx, &scan); err != nil || !more || scan.Status != AssetsPartial || len(scan.Assets) != singleItem || scan.Assets[firstIndex].Size != sampleBytes0 {
		t.Fatal(scan, err)
	}
	next = emptyString
	if _, err := s.ReadAssets(ctx, &scan); err == nil || scan.Next != wantCount2 {
		t.Fatal(msgDuplicatePage)
	}
	status = http.StatusNotModified
	if _, err := s.ReadAssets(ctx, &scan); err == nil || scan.Status == AssetsComplete {
		t.Fatal(msg304UpgradedMissingPage)
	}
	status = http.StatusOK
	body = strings.NewReplacer(fileAApk, fileBApk, sampleId1, sampleId2, sampleSize0, sampleSize123).Replace(body)
	if more, err := s.ReadAssets(ctx, &scan); err != nil || more || scan.Status != AssetsComplete || len(scan.Assets) != wantCount2 || scan.Assets[secondIndex].Size != sampleBytes123 {
		t.Fatal(scan, err)
	}
	for _, item := range []string{strings.Replace(assetPageJSON, assetUploaded, sampleStarter, sampleCount1), strings.Replace(assetPageJSON, sampleSize0Raw, emptyString, sampleCount1), strings.Replace(assetPageJSON, sampleSize0Raw2, sampleSizeNull, sampleCount1), strings.Replace(assetPageJSON, legacyRepoPath, sampleAC, sampleCount1), strings.Replace(assetPageJSON, testV1, testV2, sampleCount1), strings.Replace(assetPageJSON, fileAApk, fileBApk, sampleCount1)} {
		body = fmt.Sprintf(jsonSubscriptionAssetPagesS, item)
		scan = s.NewAssetScan(r, sampleCount20)
		if _, err := s.ReadAssets(ctx, &scan); err == nil || scan.Status == AssetsComplete {
			t.Fatal(item)
		}
	}
	body = sampleNull
	scan = s.NewAssetScan(r, sampleCount20)
	if _, err := s.ReadAssets(ctx, &scan); err == nil || scan.Status != AssetsUnknown {
		t.Fatal(scan, err)
	}
	body = sampleEmptyArray
	if _, err := s.ReadAssets(ctx, &scan); err != nil || scan.Status != AssetsComplete || len(scan.Assets) != emptyCount {
		t.Fatal(scan, err)
	}
}

const (
	fileAApk                                 = "a.apk"
	fileBApk                                 = "b.apk"
	htmlSubscriptionAssetPagesHttpsApiGithub = `<https://api.github.com/repos/a/b/releases/2/assets?per_page=1&page=2>; rel="next"`
	jsonSubscriptionAssetPagesS              = "[%s]"
	msg304UpgradedMissingPage                = "304 upgraded missing page"
	msgDuplicatePage                         = "duplicate page"
	sampleAC                                 = "a/c"
	sampleEmbedded                           = "embedded"
	sampleId1                                = "id\":1"
	sampleId2                                = "id\":2"
	sampleSize0                              = "size\":0"
	sampleSize0Raw                           = `"size":0,`
	sampleSize0Raw2                          = `"size":0`
	sampleSize123                            = "size\":123"
	sampleSizeNull                           = `"size":null`
	sampleStarter                            = "starter"
)
