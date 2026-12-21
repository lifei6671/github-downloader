package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	fixtureCheckedAssetsRequireLiveConfirmationAssetBytes = 128
	fixtureCheckedAssetsRequireLiveConfirmationAssetIndex = 0
)

const (
	previewTestRepositoryID    = 1
	previewTestOtherID         = 2
	previewTestReleaseID       = 3
	previewTestNextGeneration  = 1
	previewTestNoCalls         = 0
	previewTestParentAndLatest = 2
	previewTestLatestPath      = "/latest"
	previewTestLatestBody      = `{"id":3,"tag_name":"v1","published_at":"2026-12-15T11:00:00Z","assets":[]}`
)

type previewTestAccount struct {
	mockAccount
	calls int
}

func (m *previewTestAccount) Get(ctx context.Context, g uint64, endpoint string) (*http.Response, error) {
	m.calls++
	if strings.HasSuffix(endpoint, previewTestLatestPath) {
		return apiResult(http.StatusOK, previewTestLatestBody), nil
	}
	return m.mockAccount.Get(ctx, g, endpoint)
}

func TestPreviewIdentityAndExpiry(t *testing.T) {
	account := &previewTestAccount{}
	c := Client{Account: account}
	ctx := t.Context()
	source := func() *SubscriptionSource {
		t.Helper()
		s, err := c.HistoryPreviewSource(ctx, anchorTag, testB, previewTestRepositoryID)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := source()
	r := Release{ID: previewTestReleaseID, Tag: testV1}
	scan := s.NewAssetScan(r, ReleasesPageSize)
	scan.StartedAt = time.Now()
	scan.Status = AssetsPartial
	s.rememberAssets(&scan)
	if _, ok := s.CachedAssets(ctx, r); ok {
		t.Fatal(scan)
	}
	scan.Status = AssetsComplete
	s.rememberAssets(&scan)
	if _, ok := source().CachedAssets(ctx, r); !ok {
		t.Fatal(scan)
	}
	if _, ok := s.CachedAssets(ctx, Release{ID: r.ID, Tag: testV2}); ok {
		t.Fatal(r)
	}
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, ok := s.CachedAssets(canceled, r); ok {
		t.Fatal(r)
	}
	entry := s.preview.assets[r.ID]
	entry.at = time.Now().Add(-ReleasePreviewTTL)
	s.preview.assets[r.ID] = entry
	if _, ok := s.CachedAssets(ctx, r); ok {
		t.Fatal(entry)
	}
	s.rememberAssets(&scan)
	account.generation.Add(previewTestNextGeneration)
	if _, ok := s.CachedAssets(ctx, r); ok {
		t.Fatal(s.account)
	}
	if _, ok := source().CachedAssets(ctx, r); ok {
		t.Fatal(r)
	}
	if _, err := c.HistoryPreviewSource(ctx, anchorTag, testB, previewTestOtherID); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
	s = source()
	s.preview.started = time.Now().Add(-ReleasePreviewTTL)
	account.private = true
	if _, err := c.HistoryPreviewSource(ctx, anchorTag, testB, previewTestRepositoryID); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
}

const previewNumericNext = `<https://api.github.com/repositories/1/releases?page=2&per_page=20>; rel="next"`

func TestPickerPreviewValidatesNumericNext(t *testing.T) {
	c := Client{}
	ctx := t.Context()
	p := c.previewFor(anchorTag, testB, previewUnknownID, c.account())
	page := ReleaseListPage{Items: []Release{{ID: previewTestReleaseID, Tag: testV1, PublishedAt: time.Now()}}, FetchedAt: time.Now(),
		Number: previewFirstPage, Size: ReleasesPageSize, links: []string{previewNumericNext}, rawCount: previewFirstPage}
	c.rememberPickerPage(p, page)
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, releasesSegment) {
			t.Fatal(req.URL)
		}
		return (&mockAccount{}).Get(ctx, previewTestNoCalls, req.URL.String())
	})
	s, err := c.HistoryPreviewSource(ctx, anchorTag, testB, previewTestRepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	rows, more, err := s.ReleasePage(ctx, ReleasesPageSize, previewFirstPage)
	if err != nil || !more || len(rows) != len(page.Items) {
		t.Fatal(err, more, rows)
	}
}

func TestCheckedAssetsRequireLiveConfirmation(t *testing.T) {
	ctx := t.Context()
	account := &previewTestAccount{}
	c := Client{Account: account}
	s, err := c.SubscriptionSource(ctx, anchorTag, testB, previewTestRepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	row := Asset{ID: previewTestReleaseID, Name: testB, Size: fixtureCheckedAssetsRequireLiveConfirmationAssetBytes, State: assetUploaded}
	r := Release{ID: previewTestReleaseID, Tag: testV1, Assets: []Asset{row}}
	scan := s.NewAssetScan(r, ReleasesPageSize)
	scan.StartedAt = time.Now()
	scan.Status = AssetsComplete
	scan.Assets = r.Assets
	s.rememberAssets(&scan)
	check := func(want bool) {
		t.Helper()
		got, ok := s.CheckedAssets(ctx, r)
		if ok != want || ok && got[fixtureCheckedAssetsRequireLiveConfirmationAssetIndex] != row {
			t.Fatal(want, got, ok)
		}
		if ok {
			got[fixtureCheckedAssetsRequireLiveConfirmationAssetIndex].Name = testV2
		}
	}
	check(false)
	c.confirmAssets(s.preview, &r)
	check(true)
	check(true)
	r.Assets[fixtureCheckedAssetsRequireLiveConfirmationAssetIndex].UpdatedAt = testV2
	c.confirmAssets(s.preview, &r)
	check(false)
	r.Assets[fixtureCheckedAssetsRequireLiveConfirmationAssetIndex] = row
	c.confirmAssets(s.preview, &r)
	check(true)
	account.generation.Add(previewTestNextGeneration)
	check(false)
}

func TestRepositoryCheckRenewsExpiringBatch(t *testing.T) {
	ctx := WithReleaseCheck(t.Context())
	original := currentCheck(ctx)
	if currentCheck(ForRepositoryCheck(ctx)) != original {
		t.Fatal(original)
	}
	original.started = time.Now().Add(-releaseCheckTTL + releaseTimeout)
	account := &previewTestAccount{}
	c := Client{Account: account}
	fresh := ForRepositoryCheck(ctx)
	if currentCheck(fresh) == original || currentCheck(ctx) != original {
		t.Fatal(original, currentCheck(fresh))
	}
	if _, err := c.Repository(fresh, anchorTag, testB); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Latest(fresh, anchorTag, testB, false); err != nil || account.calls != previewTestParentAndLatest {
		t.Fatal(err, account.calls)
	}
}

func TestLibraryAndSubscriptionShareOnlyCurrentCheck(t *testing.T) {
	account := &previewTestAccount{}
	c := Client{Account: account}
	ctx := WithReleaseCheck(t.Context())
	if _, err := c.Repository(ctx, anchorTag, testB); err != nil {
		t.Fatal(err)
	}
	latest, err := c.Latest(ctx, anchorTag, testB, false)
	if err != nil || account.calls != previewTestParentAndLatest {
		t.Fatal(latest, err, account.calls)
	}
	scan := func(ctx context.Context) {
		t.Helper()
		s, err := c.SubscriptionSource(ctx, anchorTag, testB, previewTestRepositoryID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Release(ctx, previewUnknownID)
		if err != nil || got.ID != latest.ID || got.Tag != latest.Tag || got.Assets != nil {
			t.Fatal(got, err)
		}
	}
	account.calls = previewTestNoCalls
	if got, err := c.ProbeSubscriptionHead(ctx, anchorTag, testB, previewTestRepositoryID, false); err != nil || got.ID != latest.ID {
		t.Fatal(got, err)
	}
	if got, err := c.ProbeSubscriptionHead(WithReleaseCheck(t.Context()), anchorTag, testB, previewTestRepositoryID, false); err != nil || got.ID != previewUnknownID {
		t.Fatal(got, err)
	}
	scan(ctx)
	if account.calls != previewTestNoCalls {
		t.Fatal(account.calls)
	}
	scan(WithReleaseCheck(t.Context()))
	if account.calls != previewTestParentAndLatest {
		t.Fatal(account.calls)
	}
}
