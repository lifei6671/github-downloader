package library

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

func icoFixture(frame []byte, side byte) []byte {
	header := []byte{0, 0, 1, 0, 1, 0, side, side, 0, 0, 1, 0, 32, 0, 0, 0, 0, 0, 22, 0, 0, 0}
	binary.LittleEndian.PutUint32(header[14:], uint32(len(frame)))
	return append(header, frame...)
}

func TestDiscoverIcon(t *testing.T) {
	for _, tc := range []struct{ readme, want string }{
		{fixtureDiscoverIcon, testPublicAppIconPng},
		{fixtureDiscoverIcon2, testArtBrandJpg},
		{testMotrixAssetsBrandPngMyLogo, testAssetsBrandPng},
		{fixtureDiscoverIcon3, pathAssetsIconPng},
		{fixtureDiscoverIcon4, testPublicIconPng},
		{fixtureDiscoverIcon5, emptyString},
		{fixtureDiscoverIcon6, emptyString},
		{testLogoLogoPngSecondIconPng, emptyString},
		{fixtureDiscoverIcon7, emptyString},
	} {
		if got := discoverIcon(testAgalwoodMotrix, testMain, []byte(tc.readme)); got != tc.want {
			t.Errorf(msgPathWant, tc.readme, got, tc.want)
		}
	}
	for _, p := range []string{urlRawGithubusercontentComUserRepoMainLogoPng, fixtureDiscoverIcon8, fixtureDiscoverIcon9, testExampleOrgLogoPng, testAIconPng, testAssetsIconPng, testLogoPng, testAIconPngToken, testLogoPngSignX, testLogoPngFoo, testLogoJpg, testLogoPngTestJpg} {
		if got := iconPath(testAgalwoodMotrix, testMain, p); got != emptyString {
			t.Errorf(msgAcceptedAs, p, got)
		}
	}
}

func iconFixture(t *testing.T, w, h int) []byte {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	src.Set(1, 1, color.White)
	var out bytes.Buffer
	if err := png.Encode(&out, src); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestIconThumbnail(t *testing.T) {
	for _, data := range [][]byte{[]byte(fixtureIconThumbnail), make([]byte, maxIconBytes+1), iconFixture(t, 300, 87), iconFixture(t, 31, 31), iconFixture(t, 2049, 32), iconFixture(t, 64, 64)[:36]} {
		if _, err := thumbnail(data); !errors.Is(err, ErrInvalidIcon) {
			t.Fatalf(msgUnsupportedImageError, err)
		}
	}
	var jpegFile bytes.Buffer
	if err := jpeg.Encode(&jpegFile, image.NewGray(image.Rect(0, 0, 320, 256)), nil); err != nil {
		t.Fatal(err)
	}
	for _, src := range [][]byte{jpegFile.Bytes(), iconFixture(t, 320, 256)} {
		out, err := thumbnail(src)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil || img.Bounds().Size() != image.Pt(128, 102) {
			t.Fatal(msgUnexpectedThumbnail, err)
		}
		if src[0] == 137 {
			if _, _, _, alpha := img.At(64, 64).RGBA(); alpha != 0 {
				t.Fatal(msgLostTransparency)
			}
		}
	}
}

type iconDoer func(*http.Request) (*http.Response, error)

func (d iconDoer) DoIcon(req *http.Request) (*http.Response, error) { return d(req) }

func iconResponse(status int, tag string, data []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{testEtag: {tag}}, Body: io.NopCloser(bytes.NewReader(data))}
}

func iconsForTest(t *testing.T, do iconDoer) *Icons {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return NewIcons(db, do, dir)
}
func expireIcon(t *testing.T, i *Icons) {
	t.Helper()
	var rec iconRecord
	if err := i.db.Get(t.Context(), testLibraryIcon1, &rec); err != nil {
		t.Fatal(err)
	}
	rec.Next = time.Time{}
	if err := i.db.Put(t.Context(), testLibraryIcon1, rec); err != nil {
		t.Fatal(err)
	}
}

func TestIconsBudgetRevalidationAndManualOverride(t *testing.T) {
	ctx := t.Context()
	n := 0
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		n++
		if r.URL.Host != rawHost || r.URL.Scheme != httpsScheme || !strings.HasPrefix(r.URL.Path, testOwnerRepoDev) {
			t.Fatal(r.URL)
		}
		switch n {
		case 1:
			return iconResponse(200, testReadme, []byte(testLogoAppIconPng)), nil
		case 2:
			return nil, network.ErrBudget
		case 3:
			if r.URL.Path != testOwnerRepoDevAppIconPng {
				t.Fatal(msgDidNotReuseCandidate, r.URL)
			}
			return iconResponse(200, testFirst, iconFixture(t, 64, 64)), nil
		case 4:
			if r.Header.Get(headerIfNoneMatch) != testReadme {
				t.Fatal(r.Header)
			}
			return iconResponse(304, emptyString, nil), nil
		case 5:
			if r.Header.Get(headerIfNoneMatch) != testFirst {
				t.Fatal(r.Header)
			}
			return iconResponse(200, testSecond, iconFixture(t, 48, 48)), nil
		case 6:
			return nil, errors.New(testOffline)
		case 7:
			if r.Header.Get(headerIfNoneMatch) != emptyString || !strings.HasSuffix(r.URL.Path, testAppIconPng) {
				t.Fatalf(msgMissingCachedBytes, r.URL, r.Header)
			}
			return iconResponse(200, testThird, iconFixture(t, 48, 48)), nil
		default:
			t.Fatal(msgUnexpectedRequest, n)
			return nil, nil
		}
	})
	refresh := func() ([]byte, error) { return i.Refresh(ctx, 1, testOwnerRepo, testDev, nil) }
	if _, err := refresh(); !errors.Is(err, network.ErrBudget) {
		t.Fatal(err)
	}
	if _, err := refresh(); err != nil || n != 2 {
		t.Fatal(msgNoBackoff, err, n)
	}
	expireIcon(t, i)
	a, err := refresh()
	if err != nil || len(a) == 0 || n != 3 {
		t.Fatal(err, n)
	}
	if cached, err := refresh(); err != nil || !bytes.Equal(cached, a) || n != 3 {
		t.Fatal(msgCacheMiss, err, n)
	}
	if cross, err := i.Load(ctx, 1, testOtherRepo); err != nil || cross != nil {
		t.Fatal(msgWrongRepo, err)
	}
	expireIcon(t, i)
	b, err := refresh()
	if err != nil || len(b) == 0 || bytes.Equal(a, b) || n != 5 {
		t.Fatal(msgUnchangedReadmePreventedImageRevalidation, err, n)
	}
	local, err := i.SetLocal(ctx, 1, testOwnerRepo, iconFixture(t, 80, 80))
	if err != nil {
		t.Fatal(err)
	}
	expireIcon(t, i)
	if cached, err := refresh(); err != nil || !bytes.Equal(cached, local) || n != 5 {
		t.Fatal(msgOverrodeManualChoice, err, n)
	}
	if old, err := i.SetLocal(ctx, 1, testOwnerRepo, nil); err != nil || !bytes.Equal(old, b) {
		t.Fatal(msgRestore, err)
	}
	if cached, err := refresh(); err == nil || !bytes.Equal(cached, b) || n != 6 {
		t.Fatal(msgLostOldCache, err, n)
	}
	if err := os.Remove(i.filename(1)); err != nil {
		t.Fatal(err)
	}
	if cached, err := refresh(); err != nil || len(cached) == 0 || n != 7 {
		t.Fatal(msgMissingFileRecovery, err, n)
	}
}

func TestVisibleIconResumesAfterBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const repo = "jimmgreen/pulse"
		var card Card
		card.ID, card.Repo, card.Metadata.DefaultBranch = 1, repo, testMain
		start := time.Now()
		calls := 0
		i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case 1:
				if time.Since(start) < time.Hour || r.URL.Path != testJimmgreenPulseMainReadmeMd {
					t.Fatal(msgUnexpectedReadmeRequest, r.URL, time.Since(start))
				}
				return iconResponse(200, testReadme, []byte(fixtureVisibleIconResumesAfterBudget)), nil
			case 2:
				return nil, network.ErrBudget
			case 3:
				if time.Since(start) <= time.Hour || r.URL.Path != testJimmgreenPulseMainAssetsPulseLogoPng {
					t.Fatal(msgDidNotResumeDeferredImage, r.URL, time.Since(start))
				}
				return iconResponse(200, testPulse, iconFixture(t, 64, 64)), nil
			default:
				t.Fatal(msgUnexpectedRequest, r.URL)
				return nil, nil
			}
		})
		rec := iconRecord{Repo: repo, Ref: testMain, Reason: codeRateLimited, Next: start.Add(time.Hour)}
		if err := i.db.Put(t.Context(), testLibraryIcon1, rec); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if _, err := i.RefreshVisible(ctx, card, nil); !errors.Is(err, context.DeadlineExceeded) || calls != 0 {
			t.Fatal(msgHiddenCardKeptWorking, calls, err)
		}
		data, err := i.RefreshVisible(t.Context(), card, nil)
		if err != nil || len(data) == 0 || calls != 3 {
			t.Fatal(msgMissingLogo, calls, err)
		}
	})
}

func TestVisibleIconResumesAfterServerLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var card Card
		card.ID, card.Repo, card.Metadata.DefaultBranch = 1, testOwnerRepo, testDev
		start := time.Now()
		calls := 0
		i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case 1:
				return iconResponse(200, testReadme, []byte(testLogoAppIconPng)), nil
			case 2:
				res := iconResponse(http.StatusTooManyRequests, emptyString, nil)
				res.Header.Set("Retry-After", "120")
				return res, nil
			case 3:
				if r.URL.Path != testOwnerRepoDevAppIconPng || time.Since(start) != 2*time.Minute {
					t.Fatal(msgDidNotResumeDeferredImage, r.URL, time.Since(start))
				}
				return iconResponse(200, testFirst, iconFixture(t, 64, 64)), nil
			default:
				t.Fatal(msgUnexpectedRequest, r.URL)
				return nil, nil
			}
		})
		data, err := i.RefreshVisible(t.Context(), card, nil)
		if err != nil || len(data) == 0 || calls != 3 {
			t.Fatal(msgMissingLogo, calls, err)
		}
	})
}

func TestIconsNegativeCacheAndLimits(t *testing.T) {
	calls := 0
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		calls++
		text := strings.Repeat(space, maxReadmeBytes) + testLogoLogoPng
		return iconResponse(200, testHeader, []byte(text)), nil
	})
	for _, branch := range []string{emptyString, testMain, testMain} {
		if data, err := i.Refresh(t.Context(), 1, testOwnerRepo, branch, nil); err != nil || data != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatal(msgNegativeCacheOrHeaderSizeLimitNotRespected, calls)
	}
}

func TestIconFallbackResumesConfiguredImage(t *testing.T) {
	ctx := t.Context()
	var card Card
	card.ID, card.Repo = 1, testOwnerApp
	card.Metadata.DefaultBranch, card.Metadata.Language = testMain, textRust
	paths := []string{pathSrcTauriIconsIconPng, tauriConfig, testSrcTauriArt128Png, testSrcTauriArt128Png}
	frame := iconFixture(t, 64, 64)
	calls := 0
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		if calls >= len(paths) || r.URL.Path != testOwnerAppMain+paths[calls] || r.Header.Get(headerIfNoneMatch) != emptyString {
			t.Fatalf(msgUnexpectedRequest2, calls, r.URL, r.Header)
		}
		calls++
		switch calls {
		case 1:
			return iconResponse(404, emptyString, nil), nil
		case 2:
			return iconResponse(200, testConfig, []byte(fixtureIconFallbackResumesConfiguredImage)), nil
		case 3:
			return nil, network.ErrBudget
		default:
			return iconResponse(200, testImage, frame), nil
		}
	})
	rec := iconRecord{Repo: card.Repo, Ref: testMain, Reason: codeNoCandidate, ScannedSVG: true, Next: time.Now().Add(time.Hour)}
	if err := i.db.Put(ctx, testLibraryIcon1, rec); err != nil {
		t.Fatal(err)
	}
	if _, retry, err := i.refresh(ctx, card, nil); !errors.Is(err, network.ErrBudget) || retry.IsZero() {
		t.Fatal(retry, err)
	}
	expireIcon(t, i)
	for range 2 {
		got, err := i.RefreshVisible(ctx, card, nil)
		if err != nil || !bytes.Equal(frame, got) || calls != 4 {
			t.Fatal(err, calls)
		}
	}
}

func TestIconPathsAndConfigBoundaries(t *testing.T) {
	for _, tc := range []struct{ language, want string }{
		{testGo, pathAssetsIconPng}, {textTypeScript, pathBuildIconIco}, {textRust, pathSrcTauriIconsIconPng},
	} {
		t.Run(tc.language, func(t *testing.T) {
			frame := iconFixture(t, 64, 64)
			calls := 0
			i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
				calls++
				switch r.URL.Path {
				case testABMainReadmeMd:
					return iconResponse(200, testReadme, []byte(testB)), nil
				case testABMain + tc.want:
					if strings.HasSuffix(tc.want, extIco) {
						return iconResponse(200, testIco, icoFixture(frame, 64)), nil
					}
					return iconResponse(200, testPng, frame), nil
				}
				t.Fatal(r.URL)
				return nil, nil
			})
			var card Card
			card.ID, card.Repo = 1, testAB
			card.Metadata.DefaultBranch, card.Metadata.Language = testMain, tc.language
			got, err := i.RefreshVisible(t.Context(), card, nil)
			if err != nil || !bytes.Equal(got, frame) || calls != 2 {
				t.Fatal(err, calls)
			}
		})
	}
	rec := iconRecord{Repo: testAB, Ref: testMain, Path: electronConfig}
	for _, src := range []string{testBadPng, urlExampleOrgLogoPng, testExampleOrgLogoIco, testLogoIco, testABPng, testFilePngTokenBad, testFileExe, electronConfig} {
		if got := rec.configuredIcon([]byte(fixtureIconPathsAndConfigBoundaries + src + jsonSuffix)); got != emptyString {
			t.Fatal(src, got)
		}
	}
	if got := rec.configuredIcon([]byte(fixtureIconPathsAndConfigBoundaries2)); got != testResourcesLogoIco {
		t.Fatal(got)
	}
}

func TestICOFrameValidation(t *testing.T) {
	dib := make([]byte, 40+32*32*4)
	dib[0], dib[4], dib[8], dib[12], dib[14] = 40, 32, 64, 1, 32
	dib[42], dib[43] = 255, 255
	raw := icoFixture(dib, 32)
	img, err := png.Decode(bytes.NewReader(iconFrames(raw, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, a := img.At(0, 31).RGBA(); r != 65535 || a != 65535 {
		t.Fatal(msgIncorrectDIBChannelOrderOrOrientation)
	}
	for _, bad := range [][]byte{raw[:5], raw[:21], raw[:len(raw)-1], icoFixture(dib, 128), icoFixture(iconFixture(t, 32, 32), 64)} {
		if iconFrames(bad, nil) != nil {
			t.Fatal(msgInvalidFrameAccepted)
		}
	}
}

func TestIconManualChoiceDuringRefresh(t *testing.T) {
	ctx := t.Context()
	started := make(chan struct{})
	resume := make(chan struct{})
	auto := iconFixture(t, 64, 64)
	i := iconsForTest(t, func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, readmeFilename) {
			return iconResponse(200, testHeader, []byte(testIconIconPng)), nil
		}
		close(started)
		select {
		case <-resume:
			return iconResponse(200, testAutomatic, auto), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	result := make(chan []byte, 1)
	go func() {
		data, err := i.Refresh(ctx, 1, testOwnerRepo, testMain, nil)
		if err != nil {
			t.Error(err)
		}
		result <- data
	}()
	select {
	case <-started:
	case <-result:
		t.Fatal(msgNoIconRequest)
	}
	if _, err := i.Refresh(ctx, 1, testOwnerRepo, testMain, nil); err != nil {
		t.Fatal(err)
	}
	manual, err := i.SetLocal(ctx, 1, testOwnerRepo, iconFixture(t, 48, 48))
	close(resume)
	if got := <-result; err != nil || !bytes.Equal(got, manual) {
		t.Fatal(msgManualIconLost, err)
	}
}

func TestSVGRescansOldMissAndCachesPNG(t *testing.T) {
	const repo = "Koimsurai/Arke"
	const logo = "crates/app/assets/brand/arke.svg"
	ctx := t.Context()
	calls := 0
	icons := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get(headerIfNoneMatch) != emptyString {
			t.Fatal(msgStaleReadmeValidatorWouldProduceA304)
		}
		switch r.URL.Path {
		case slash + repo + testMainReadmeMd:
			return iconResponse(200, testReadme, []byte(fixtureSVGRescansOldMissAndCachesPNG)), nil
		case slash + repo + testMain2 + logo:
			return iconResponse(200, testVector, []byte(fixtureIconThumbnail)), nil
		default:
			t.Fatal(msgWrongRequest, r.URL)
			return nil, nil
		}
	})
	rec := iconRecord{Repo: repo, Ref: testMain, Reason: codeNoCandidate, Next: time.Now().Add(7 * 24 * time.Hour), Readme: iconValidators{ETag: testOld}}
	if err := icons.db.Put(ctx, testLibraryIcon1, rec); err != nil {
		t.Fatal(err)
	}
	render := func(b []byte) (image.Image, error) {
		if string(b) != fixtureIconThumbnail {
			t.Fatal(msgWrongVectorData)
		}
		return image.NewRGBA(image.Rect(0, 0, 128, 128)), nil
	}
	for range 2 {
		data, err := icons.Refresh(ctx, 1, repo, testMain, render)
		if err != nil || calls != 2 {
			t.Fatal(err, calls)
		}
		if _, err := png.Decode(bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
	}
}
