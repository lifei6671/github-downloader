package github

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const assetPageJSON = `{"id":1,"name":"a.apk","state":"uploaded","size":0,"browser_download_url":"https://github.com/a/b/releases/download/v1/a.apk"}`

const (
	downloadZero     = `"download_count":0,`
	downloadNegative = `"download_count":-1,`
	downloadInvalid  = `"download_count":"unknown",`
	downloadFraction = `"download_count":1.5,`
	downloadOverflow = `"download_count":9223372036854775808,`
)

func TestCheckedAssetsIgnoreDownloadCount(t *testing.T) {
	ctx := t.Context()
	asset := strings.Replace(assetPageJSON, sampleSize0Raw, downloadZero+sampleSize0Raw, singleItem)
	page := openBracket + strings.Replace(asset, sampleSize0, sampleSize123, singleItem) + closeBracket
	body := jsonGetId1Full
	c := Client{HTTP: doerFunc(func(*http.Request) (*http.Response, error) {
		return apiResult(http.StatusOK, body), nil
	})}
	src, err := c.SubscriptionSource(ctx, anchorTag, testB, previewTestRepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	body = page
	scan := src.NewAssetScan(Release{ID: previewTestReleaseID, Tag: testV1}, ReleasesPageSize)
	if more, err := src.ReadAssets(ctx, &scan); err != nil || more || len(scan.Assets) != singleItem {
		t.Fatal(more, err, scan)
	}
	if count := scan.Assets[firstIndex].DownloadCount; count == nil || *count != sampleBytes0 {
		t.Fatal(scan.Assets)
	}
	for _, invalid := range []string{downloadNegative, downloadInvalid, downloadFraction, downloadOverflow} {
		body = strings.Replace(page, downloadZero, invalid, singleItem)
		check := src.NewAssetScan(Release{ID: previewTestReleaseID, Tag: testV1}, ReleasesPageSize)
		if more, err := src.ReadAssets(ctx, &check); err != nil || more || len(check.Assets) != singleItem || check.Assets[firstIndex].DownloadCount != nil {
			t.Fatal(invalid, more, err, check.Assets)
		}
	}
	body = strings.Replace(previewTestLatestBody, sampleEmptyArray, page, singleItem)
	r, err := src.Release(ctx, previewTestReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := src.CheckedAssets(ctx, r)
	if !ok || len(got) != singleItem || got[firstIndex].DownloadCount != nil || got[firstIndex].ID != scan.Assets[firstIndex].ID {
		t.Fatal(got, ok)
	}
}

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
	body = strings.Replace(body, sampleSize0Raw, downloadZero+sampleSize0Raw, sampleCount1)
	body = strings.NewReplacer(fileAApk, fileBApk, sampleId1, sampleId2, sampleSize0, sampleSize123).Replace(body)
	if more, err := s.ReadAssets(ctx, &scan); err != nil || more || scan.Status != AssetsComplete || len(scan.Assets) != wantCount2 || scan.Assets[secondIndex].Size != sampleBytes123 {
		t.Fatal(scan, err)
	}
	count := scan.Assets[secondIndex].DownloadCount
	if scan.Assets[firstIndex].DownloadCount != nil || count == nil || *count != sampleBytes0 {
		t.Fatal(scan.Assets)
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
