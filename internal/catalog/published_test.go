package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	publishedParent = `{"id":` + sampleID + `,"owner":{"id":` + sampleID + `},"full_name":"` + github.ProjectCatalog + `","private":false}`
	publishedRef    = `{"ref":"refs/heads/catalog","object":{"type":"commit","sha":"` + commitSHA + `"}}`
	publishedData   = "test catalog"
	publishedReads  = 4
	anonymousLimit  = "60"
	anonymousLeft   = "12"
	quotaDetail     = "remaining=12/60"
	requestDetail   = "requests=1"
	authLimit       = "1000"
	authLeft        = "801"
	retryDetail     = "cooldown_until="
	unexpectedData  = "changed catalog"
)

type publishedAPI struct {
	*fixtureAPI
	headers http.Header
}

func (a publishedAPI) Do(r *http.Request) (*http.Response, error) {
	res, err := a.fixtureAPI.Do(r)
	if err == nil {
		res.Header = a.headers
	}
	return res, err
}

func TestPublishedQuotaReserve(t *testing.T) {
	in := CheckInput{Source: sampleID, Owner: sampleID, Commit: commitSHA, Snapshot: Digest([]byte(publishedData))}
	p, api := fakePoll(http.StatusOK, publishedParent, publishedRef, publishedData, publishedParent)
	h := make(http.Header)
	h.Set(hdrLimit, anonymousLimit)
	h.Set(hdrRemaining, anonymousLeft)
	err := in.VerifyPublished(t.Context(), publishedAPI{api, h}, p)
	if !errors.Is(err, ErrLimit) || p.Requests != one || p.Cooldown <= p.Now().Unix() ||
		!strings.Contains(err.Error(), quotaDetail) || !strings.Contains(err.Error(), requestDetail) {
		t.Fatal(err, p.Requests, p.Cooldown)
	}
}

func TestPublishedAuthenticationAndBudget(t *testing.T) {
	in := CheckInput{Source: sampleID, Owner: sampleID, Commit: commitSHA, Snapshot: Digest([]byte(publishedData))}
	h := make(http.Header)
	h.Set(hdrLimit, authLimit)
	h.Set(hdrRemaining, authLeft)
	for _, tc := range []struct {
		data          string
		budget, calls int
		want          error
	}{
		{publishedData, MaxRequests, publishedReads, nil},
		{unexpectedData, MaxRequests, publishedReads, ErrChanged},
		{publishedData, one, one, ErrLimit},
	} {
		p, api := fakePoll(http.StatusOK, publishedParent, publishedRef, tc.data, publishedParent)
		p.Authenticated, p.Budget = true, tc.budget
		err := in.VerifyPublished(t.Context(), publishedAPI{api, h}, p)
		if !errors.Is(err, tc.want) || p.Requests != tc.calls || p.Cooldown != zero ||
			err != nil && strings.Contains(err.Error(), retryDetail) {
			t.Fatal(err, p.Requests, p.Cooldown)
		}
	}
	h.Set(hdrRetry, retryDelay)
	p, api := fakePoll(http.StatusOK, publishedParent)
	p.Authenticated = true
	err := in.VerifyPublished(t.Context(), publishedAPI{api, h}, p)
	if !errors.Is(err, ErrLimit) || p.Requests != one || !strings.Contains(err.Error(), retryDetail) {
		t.Fatal(err, p.Requests, p.Cooldown)
	}
}

const releaseConfiguration = "../../mygo.json"

func TestReleaseCatalogCompatibility(t *testing.T) {
	raw, err := os.ReadFile(releaseConfiguration)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if config.Version != ClientVersion {
		t.Fatal(config.Version, ClientVersion)
	}
	for _, minimum := range []string{firstClientVersion, previousClientVersion, catalogDiscoveryVersion, catalogHealthVersion, catalogAuthVersion, catalogRetryVersion, catalogReportVersion, catalogDNSRetryVersion, catalogIconVersion, catalogBackoffVersion, catalogDoHVersion, catalogMarketVersion, catalogSnapshotVersion, catalogReadmeVersion, catalogSignedVersion, ClientVersion} {
		if !SupportsMinimum(minimum) {
			t.Fatal(minimum)
		}
	}
}

type publishedRaw struct {
	*fixtureAPI
	code  int
	calls int
}

func (r *publishedRaw) RawCatalog(_ context.Context, repo, commit string, kind network.CatalogResource) (*http.Response, error) {
	if repo != github.ProjectCatalog || commit != commitSHA || kind != network.CatalogList {
		return nil, ErrInvalid
	}
	r.calls++
	return &http.Response{StatusCode: r.code, Body: io.NopCloser(strings.NewReader(publishedRef))}, nil
}

func TestPublishedRawBudget(t *testing.T) {
	in := CheckInput{Source: sampleID, Owner: sampleID, Commit: commitSHA, Snapshot: Digest([]byte(publishedRef))}
	for _, code := range []int{http.StatusOK, http.StatusBadGateway} {
		queue := []string{publishedParent, publishedRef}
		want := publishedReads
		if code != http.StatusOK {
			queue = append(queue, publishedRef)
			want++
		}
		p, api := fakePoll(http.StatusOK, append(queue, publishedParent)...)
		r := &publishedRaw{fixtureAPI: api, code: code}
		if err := in.VerifyPublished(t.Context(), r, p); err != nil || p.Requests != want || r.calls != one {
			t.Fatal(err, p.Requests, r.calls)
		}
	}
}
