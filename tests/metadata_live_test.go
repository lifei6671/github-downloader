package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

type pageOnlyClient struct{ service *network.Service }

// Exercise the public path in an isolated profile. Never consult the desktop
// credential store or modify the user's library, even in an oauthdev build.
func TestLivePublicStarImport(t *testing.T) {
	if os.Getenv(sampleGHDSTARSLIVE) != oneText {
		t.Skip(msgSetGHDSTARSLIVE1ToCheck)
	}
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds40*time.Second)
	defer cancel()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	p, err := a.PreviewStars(ctx, sampleOctocat, false)
	if err != nil {
		t.Fatal(err)
	}
	rows, more, err := p.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == emptyCount {
		t.Skip(msgPublicSampleHasNoVisibleStars)
	}
	t.Logf(msgPublicPageReturnedDRowsMoreT, len(rows), more)
	ids := []int64{rows[firstIndex].ID}
	for round := sampleCount0; round < wantCount2; round++ {
		r, err := a.Library.ImportStars(ctx, p, ids, sampleCount0)
		if err != nil || r.Added != wantCount1-round || r.Skipped != round {
			t.Fatal(r, err)
		}
	}
	if len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(msgUnexpectedDownload)
	}
}

func (c pageOnlyClient) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Host == apiHost {
		return nil, errors.New(testTestAPIConnectionFailure)
	}
	return c.service.Do(req)
}

func TestLiveOfficialPageFallback(t *testing.T) {
	if os.Getenv(envPAGELIVE) != oneText {
		t.Skip(msgSetGHDPAGELIVE1ForPublicOfficialPageVerification)
	}
	ctx, cancel := context.WithTimeout(context.Background(), testSeconds30*time.Second)
	defer cancel()
	a, err := app.Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	if raw := os.Getenv(envLIVECandidates); raw != emptyString {
		var entries map[string][]string
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			t.Fatal(err)
		}
		for host, ips := range entries {
			if err := a.Hosts.Override(ctx, host, ips); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.GitHub.HTTP = pageOnlyClient{a.Network}
	r, err := a.GitHub.Fetch(ctx, github.Query{Owner: testJqlang2, Repo: testJQ, Tag: testJq182})
	if err != nil {
		t.Fatal(err)
	}
	if r.Provider != sourceOfficialWeb || len(r.Assets) == emptyCount {
		t.Fatalf(msgWrongProvider, r)
	}
	for _, asset := range r.Assets {
		if asset.Name == testJq182TarGz {
			if asset.SHA256() != fixtureLiveOfficialPageFallback {
				t.Fatal(msgOfficialPageDigestMissing)
			}
			t.Logf(msgProviderTagAssetsDigest, r.Provider, r.Tag, len(r.Assets), asset.SHA256())
			return
		}
	}
	t.Fatal(msgSampleAssetMissing)
}

func TestLiveLibraryMetadataAndLogo(t *testing.T) {
	if os.Getenv(envLibraryLIVE) != oneText {
		t.Skip(msgSetGHDLibraryLIVE1ForThePublicRepositorySample)
	}
	ctx, cancel := context.WithTimeout(t.Context(), testSeconds40*time.Second)
	defer cancel()
	a, err := app.Open(ctx, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err = a.Hosts.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if raw := os.Getenv(envLIVECandidates); raw != emptyString {
		var candidates map[string][]string
		if err = json.Unmarshal([]byte(raw), &candidates); err != nil {
			t.Fatal(err)
		}
		for host, ips := range candidates {
			if err = a.Hosts.Override(ctx, host, ips); err != nil {
				t.Fatal(err)
			}
		}
	}
	r, err := a.GitHub.Repository(ctx, testAgalwood, testMotrix)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := a.GitHub.CheckLatest(ctx, testAgalwood, testMotrix)
	if err != nil {
		t.Error(err)
	}
	before := len(a.Network.Observations())
	data, err := a.Library.Icons.Refresh(ctx, sampleCount1, r.FullName, r.DefaultBranch, nil)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	after := a.Network.Observations()
	for _, obs := range after[before:] {
		if obs.Host == apiHost {
			t.Fatal(msgIconRequestedREST)
		}
	}
	cached, err := a.Library.Icons.Refresh(ctx, sampleCount1, r.FullName, r.DefaultBranch, nil)
	if err != nil || !bytes.Equal(data, cached) || len(a.Network.Observations()) != len(after) {
		t.Fatal(msgCacheMiss, err)
	}
	t.Logf(msgRepoBranchTagThumbnailX, r.FullName, r.DefaultBranch, tag, img.Width, img.Height)
}

const (
	msgPublicPageReturnedDRowsMoreT  = "public page returned %d rows, more=%t"
	msgPublicSampleHasNoVisibleStars = "public sample has no visible stars"
	msgSetGHDSTARSLIVE1ToCheck       = "set GHD_STARS_LIVE=1 to check the public GitHub Star API"
	msgUnexpectedDownload            = "unexpected download"
	sampleGHDSTARSLIVE               = "GHD_STARS_LIVE"
	sampleOctocat                    = "octocat"
)
