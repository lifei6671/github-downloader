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

const (
	iconBudgetRepo     = "jimmgreen/pulse"
	svgIconRepo        = "Koimsurai/Arke"
	svgLogoPath        = "crates/app/assets/brand/arke.svg"
	kazumiRepo         = "Predidit/Kazumi"
	kazumiLogo         = "assets/images/logo/logo_rounded.png"
	kazumiHeader       = "<div align=center>\n\n<h1>Kazumi</h1>\n\n<img src=\"" + kazumiLogo + "\" width=200></img>"
	wantIconRetryDelay = 3 * time.Second
)

func icoFixture(frame []byte, side byte) []byte {
	header := []byte{sampleCount0, sampleCount0, sampleCount1, sampleCount0, sampleCount1, sampleCount0, side, side, sampleCount0, sampleCount0, sampleCount1, sampleCount0, sampleCount32, sampleCount0, sampleCount0, sampleCount0, sampleCount0, sampleCount0, sampleCount22, sampleCount0, sampleCount0, sampleCount0}
	binary.LittleEndian.PutUint32(header[sampleCount14:], uint32(len(frame)))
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
	src := image.NewRGBA(image.Rect(sampleCount0, sampleCount0, w, h))
	src.Set(sampleCount1, sampleCount1, color.White)
	var out bytes.Buffer
	if err := png.Encode(&out, src); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestIconThumbnail(t *testing.T) {
	for _, data := range [][]byte{[]byte(fixtureIconThumbnail), make([]byte, MaxIconBytes+unitStep), iconFixture(t, sampleCount300, sampleCount87), iconFixture(t, sampleCount31, sampleCount31), iconFixture(t, sampleSize2049, sampleCount32), iconFixture(t, sampleCount64, sampleCount64)[:sampleCount36]} {
		if _, err := Thumbnail(data); !errors.Is(err, ErrInvalidIcon) {
			t.Fatalf(msgUnsupportedImageError, err)
		}
	}
	var jpegFile bytes.Buffer
	if err := jpeg.Encode(&jpegFile, image.NewGray(image.Rect(sampleCount0, sampleCount0, sampleCount320, sampleCount256)), nil); err != nil {
		t.Fatal(err)
	}
	for _, src := range [][]byte{jpegFile.Bytes(), iconFixture(t, sampleCount320, sampleCount256)} {
		out, err := Thumbnail(src)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil || img.Bounds().Size() != image.Pt(sampleCount128, sampleCount102) {
			t.Fatal(msgUnexpectedThumbnail, err)
		}
		if src[firstIndex] == wantCount137 {
			if _, _, _, alpha := img.At(sampleCount64, sampleCount64).RGBA(); alpha != wantCount0 {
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
	n := firstIndex
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		n++
		if r.URL.Host != rawHost || r.URL.Scheme != httpsScheme || !strings.HasPrefix(r.URL.Path, testOwnerRepoDev) {
			t.Fatal(r.URL)
		}
		switch n {
		case sampleCount1:
			return iconResponse(http.StatusOK, testReadme, []byte(testLogoAppIconPng)), nil
		case sampleCount2:
			return nil, network.ErrBudget
		case sampleCount3:
			if r.URL.Path != testOwnerRepoDevAppIconPng {
				t.Fatal(msgDidNotReuseCandidate, r.URL)
			}
			return iconResponse(http.StatusOK, testFirst, iconFixture(t, sampleCount64, sampleCount64)), nil
		case sampleCount4:
			if r.Header.Get(headerIfNoneMatch) != testReadme {
				t.Fatal(r.Header)
			}
			return iconResponse(http.StatusNotModified, emptyString, nil), nil
		case sampleCount5:
			if r.Header.Get(headerIfNoneMatch) != testFirst {
				t.Fatal(r.Header)
			}
			return iconResponse(http.StatusOK, testSecond, iconFixture(t, sampleCount48, sampleCount48)), nil
		case sampleCount6:
			return nil, errors.New(testOffline)
		case sampleCount7:
			if r.Header.Get(headerIfNoneMatch) != emptyString || !strings.HasSuffix(r.URL.Path, testAppIconPng) {
				t.Fatalf(msgMissingCachedBytes, r.URL, r.Header)
			}
			return iconResponse(http.StatusOK, testThird, iconFixture(t, sampleCount48, sampleCount48)), nil
		default:
			t.Fatal(msgUnexpectedRequest, n)
			return nil, nil
		}
	})
	refresh := func() ([]byte, error) { return i.Refresh(ctx, sampleCount1, testOwnerRepo, testDev, nil) }
	if _, err := refresh(); !errors.Is(err, network.ErrBudget) {
		t.Fatal(err)
	}
	if _, err := refresh(); err != nil || n != wantCount2 {
		t.Fatal(msgNoBackoff, err, n)
	}
	expireIcon(t, i)
	a, err := refresh()
	if err != nil || len(a) == emptyCount || n != wantCount3 {
		t.Fatal(err, n)
	}
	if cached, err := refresh(); err != nil || !bytes.Equal(cached, a) || n != wantCount3 {
		t.Fatal(msgCacheMiss, err, n)
	}
	if cross, err := i.Load(ctx, singleIncrement, testOtherRepo); err != nil || cross != nil {
		t.Fatal(msgWrongRepo, err)
	}
	expireIcon(t, i)
	b, err := refresh()
	if err != nil || len(b) == emptyCount || bytes.Equal(a, b) || n != wantCount5 {
		t.Fatal(msgUnchangedReadmePreventedImageRevalidation, err, n)
	}
	local, err := i.SetLocal(ctx, sampleCount1, testOwnerRepo, iconFixture(t, sampleCount80, sampleCount80))
	if err != nil {
		t.Fatal(err)
	}
	expireIcon(t, i)
	if cached, err := refresh(); err != nil || !bytes.Equal(cached, local) || n != wantCount5 {
		t.Fatal(msgOverrodeManualChoice, err, n)
	}
	if old, err := i.SetLocal(ctx, sampleCount1, testOwnerRepo, nil); err != nil || !bytes.Equal(old, b) {
		t.Fatal(msgRestore, err)
	}
	if cached, err := refresh(); err == nil || !bytes.Equal(cached, b) || n != wantCount6 {
		t.Fatal(msgLostOldCache, err, n)
	}
	if err := os.Remove(i.filename(sampleCount1)); err != nil {
		t.Fatal(err)
	}
	if cached, err := refresh(); err != nil || len(cached) == emptyCount || n != wantCount7 {
		t.Fatal(msgMissingFileRecovery, err, n)
	}
}

func TestVisibleIconResumesAfterBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var card Card
		card.ID, card.Repo, card.Metadata.DefaultBranch = sampleCount1, iconBudgetRepo, testMain
		start := time.Now()
		calls := sampleCount0
		i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case sampleCount1:
				if time.Since(start) < time.Hour || r.URL.Path != testJimmgreenPulseMainReadmeMd {
					t.Fatal(msgUnexpectedReadmeRequest, r.URL, time.Since(start))
				}
				return iconResponse(http.StatusOK, testReadme, []byte(fixtureVisibleIconResumesAfterBudget)), nil
			case sampleCount2:
				return nil, network.ErrBudget
			case sampleCount3:
				if time.Since(start) <= time.Hour || r.URL.Path != testJimmgreenPulseMainAssetsPulseLogoPng {
					t.Fatal(msgDidNotResumeDeferredImage, r.URL, time.Since(start))
				}
				return iconResponse(http.StatusOK, testPulse, iconFixture(t, sampleCount64, sampleCount64)), nil
			default:
				t.Fatal(msgUnexpectedRequest, r.URL)
				return nil, nil
			}
		})
		rec := iconRecord{Repo: iconBudgetRepo, Ref: testMain, Reason: codeRateLimited, Next: start.Add(time.Hour)}
		if err := i.db.Put(t.Context(), testLibraryIcon1, rec); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if _, err := i.RefreshVisible(ctx, card, nil); !errors.Is(err, context.DeadlineExceeded) || calls != wantCount0 {
			t.Fatal(msgHiddenCardKeptWorking, calls, err)
		}
		data, err := i.RefreshVisible(t.Context(), card, nil)
		if err != nil || len(data) == emptyCount || calls != wantCount3 {
			t.Fatal(msgMissingLogo, calls, err)
		}
	})
}

func TestVisibleIconResumesAfterRequestFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var card Card
		card.ID, card.Repo, card.Metadata.DefaultBranch = sampleCount1, testOwnerRepo, testDev
		start := time.Now()
		calls := emptyCount
		i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case sampleCount1:
				return nil, io.ErrUnexpectedEOF
			case sampleCount2:
				if time.Since(start) != wantIconRetryDelay || r.URL.Path != testOwnerRepoDev+readmeFilename {
					t.Fatal(msgUnexpectedReadmeRequest, r.URL, time.Since(start))
				}
				return iconResponse(http.StatusOK, testReadme, []byte(testLogoAppIconPng)), nil
			case sampleCount3:
				return iconResponse(http.StatusOK, testFirst, iconFixture(t, sampleCount64, sampleCount64)), nil
			default:
				t.Fatal(msgUnexpectedRequest, calls)
				return nil, nil
			}
		})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := i.RefreshVisible(ctx, card, nil); !errors.Is(err, context.DeadlineExceeded) || calls != wantCount1 {
			t.Fatal(msgHiddenCardKeptWorking, calls, err)
		}
		data, err := i.RefreshVisible(t.Context(), card, nil)
		if err != nil || len(data) == emptyCount || calls != wantCount3 {
			t.Fatal(msgMissingLogo, calls, err)
		}
	})
}

func TestVisibleIconRetriesTimedOutImageWithoutRepeatingReadme(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var card Card
		card.ID, card.Repo, card.Metadata.DefaultBranch = sampleCount1, kazumiRepo, testMain
		calls := emptyCount
		var failed time.Time
		i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case sampleCount1:
				if r.URL.Path != slash+kazumiRepo+testMainReadmeMd {
					t.Fatal(msgUnexpectedReadmeRequest, r.URL)
				}
				return iconResponse(http.StatusOK, testReadme, []byte(kazumiHeader)), nil
			case sampleCount2, sampleCount3:
				if r.URL.Path != slash+kazumiRepo+testMain2+kazumiLogo {
					t.Fatal(msgUnexpectedRequest, r.URL)
				}
				if calls == sampleCount2 {
					<-r.Context().Done()
					failed = time.Now()
					return nil, r.Context().Err()
				}
				if time.Since(failed) != wantIconRetryDelay {
					t.Fatal(msgDidNotResumeDeferredImage, time.Since(failed))
				}
				return iconResponse(http.StatusOK, testFirst, iconFixture(t, sampleCount64, sampleCount64)), nil
			default:
				t.Fatal(msgUnexpectedRequest, calls)
				return nil, nil
			}
		})
		data, err := i.RefreshVisible(t.Context(), card, nil)
		if err != nil || len(data) == emptyCount || calls != wantCount3 {
			t.Fatal(msgMissingLogo, calls, err)
		}
	})
}

func TestVisibleIconBoundsRequestRetries(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusBadGateway} {
		synctest.Test(t, func(t *testing.T) {
			var card Card
			card.ID, card.Repo, card.Metadata.DefaultBranch = sampleCount1, testOwnerRepo, testDev
			calls := emptyCount
			want := wantCount1
			if status == http.StatusBadGateway {
				want = wantCount2
			}
			i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > want {
					t.Fatal(msgUnexpectedRequest, calls)
				}
				return iconResponse(status, emptyString, nil), nil
			})
			var failure *network.StatusError
			if _, err := i.RefreshVisible(t.Context(), card, nil); !errors.As(err, &failure) || failure.Status != status || calls != want {
				t.Fatal(status, calls, err)
			}
			if _, err := i.RefreshVisible(t.Context(), card, nil); err != nil || calls != want {
				t.Fatal(msgNoBackoff, calls, err)
			}
		})
	}
}

func TestVisibleIconResumesAfterServerLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var card Card
		card.ID, card.Repo, card.Metadata.DefaultBranch = sampleCount1, testOwnerRepo, testDev
		start := time.Now()
		calls := sampleCount0
		i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case sampleCount1:
				return iconResponse(http.StatusOK, testReadme, []byte(testLogoAppIconPng)), nil
			case sampleCount2:
				res := iconResponse(http.StatusTooManyRequests, emptyString, nil)
				res.Header.Set(sampleRetryAfter, text120)
				return res, nil
			case sampleCount3:
				if r.URL.Path != testOwnerRepoDevAppIconPng || time.Since(start) != testMinutes2*time.Minute {
					t.Fatal(msgDidNotResumeDeferredImage, r.URL, time.Since(start))
				}
				return iconResponse(http.StatusOK, testFirst, iconFixture(t, sampleCount64, sampleCount64)), nil
			default:
				t.Fatal(msgUnexpectedRequest, r.URL)
				return nil, nil
			}
		})
		data, err := i.RefreshVisible(t.Context(), card, nil)
		if err != nil || len(data) == emptyCount || calls != wantCount3 {
			t.Fatal(msgMissingLogo, calls, err)
		}
	})
}

func TestIconsNegativeCacheAndLimits(t *testing.T) {
	calls := sampleCount0
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		calls++
		text := strings.Repeat(space, maxReadmeBytes) + testLogoLogoPng
		return iconResponse(http.StatusOK, testHeader, []byte(text)), nil
	})
	for _, branch := range []string{emptyString, testMain, testMain} {
		if data, err := i.Refresh(t.Context(), sampleCount1, testOwnerRepo, branch, nil); err != nil || data != nil {
			t.Fatal(err)
		}
	}
	if calls != wantCount1 {
		t.Fatal(msgNegativeCacheOrHeaderSizeLimitNotRespected, calls)
	}
}

const (
	largeAppIconPath = "public/branding/app-icon-windows.png"
	largeAppReadme   = `<p align="center">
  <img src="public/branding/app-icon-windows.png" alt="落叶画板 App 图标" width="128" height="128">
</p>`
	largeIconSide     = 640
	legacyIconLimit   = 1 << 20
	expectedIconLimit = 5 << 20
	testTouchIcon     = "public/apple-touch-icon.png"
	testTouchReadme   = "![Logo](" + testTouchIcon + ")"
	testWebAppIcon    = "public/branding/web-app-icon-192.png"
	testWebFavicon    = "public/favicon.ico"
)

func TestLargeReadmeIconRescansLegacyMiss(t *testing.T) {
	var raw bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&raw, image.NewRGBA(image.Rect(imageOrigin, imageOrigin, largeIconSide, largeIconSide))); err != nil || raw.Len() <= legacyIconLimit {
		t.Fatal(err, raw.Len())
	}
	ctx := t.Context()
	var card Card
	card.ID, card.Repo = sampleCount1, testOwnerApp
	card.Metadata.DefaultBranch, card.Metadata.Language = testMain, textJavaScript
	calls := emptyCount
	icons := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get(headerIfNoneMatch) != emptyString || r.Header.Get(headerIfModifiedSince) != emptyString {
			t.Fatal(msgStaleReadmeValidatorWouldProduceA304)
		}
		switch r.URL.Path {
		case testOwnerAppMain + readmeFilename:
			return iconResponse(http.StatusOK, testReadme, []byte(largeAppReadme)), nil
		case testOwnerAppMain + largeAppIconPath:
			return iconResponse(http.StatusOK, testImage, raw.Bytes()), nil
		default:
			t.Fatal(msgWrongRequest, r.URL)
			return nil, nil
		}
	})
	rec := iconRecord{Repo: card.Repo, Ref: testMain, ScannedSVG: true, Probed: true, Reason: codeNoCandidate,
		Next: time.Now().Add(time.Hour), Readme: iconValidators{ETag: testOld, LastModified: testOld}}
	if err := icons.db.Put(ctx, testLibraryIcon1, rec); err != nil {
		t.Fatal(err)
	}
	for range sampleCount2 {
		got, err := icons.RefreshVisible(ctx, card, nil)
		if err != nil || calls != wantCount2 {
			t.Fatal(err, calls)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(got))
		if err != nil || cfg.Width != thumbnailSize || cfg.Height != thumbnailSize {
			t.Fatal(err, cfg)
		}
	}
	if _, err := icons.SetLocal(ctx, card.ID, card.Repo, raw.Bytes()); err != nil {
		t.Fatal(err)
	}
	// Even a complete, decodable PNG prefix must not bypass the input limit.
	padded := make([]byte, expectedIconLimit+unitStep)
	copy(padded, raw.Bytes())
	if _, err := Thumbnail(padded[:expectedIconLimit]); err != nil {
		t.Fatal(err)
	}
	if _, err := Thumbnail(padded); !errors.Is(err, ErrInvalidIcon) {
		t.Fatalf(msgUnsupportedImageError, err)
	}
}

func TestWebIconFallbackAndNegativeCache(t *testing.T) {
	for _, hit := range []string{testTouchIcon, testWebAppIcon, testWebFavicon, emptyString} {
		t.Run(hit, func(t *testing.T) {
			var card Card
			card.ID, card.Repo = sampleCount1, testOwnerApp
			card.Metadata.DefaultBranch, card.Metadata.Language = testMain, textTypeScript
			paths := []string{readmeFilename, pathBuildIconIco, electronConfig, testTouchIcon, testWebAppIcon, testWebFavicon}
			if hit == emptyString {
				// README and package.json both name paths also present in the web list.
				paths = []string{readmeFilename, testTouchIcon, pathBuildIconIco, electronConfig, testWebAppIcon, testWebFavicon}
			}
			frame := iconFixture(t, sampleCount64, sampleCount64)
			calls := emptyCount
			icons := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
				if calls >= len(paths) || r.URL.Path != testOwnerAppMain+paths[calls] {
					t.Fatal(msgWrongRequest, r.URL)
				}
				name := paths[calls]
				calls++
				if hit == emptyString {
					switch name {
					case readmeFilename:
						return iconResponse(http.StatusOK, testReadme, []byte(testTouchReadme)), nil
					case electronConfig:
						return iconResponse(http.StatusOK, testConfig, []byte(fixtureIconPathsAndConfigBoundaries+testWebAppIcon+jsonSuffix)), nil
					}
				}
				if name != hit {
					return iconResponse(http.StatusNotFound, emptyString, nil), nil
				}
				if name == testWebFavicon {
					return iconResponse(http.StatusOK, testIco, icoFixture(frame, sampleCount64)), nil
				}
				return iconResponse(http.StatusOK, testPng, frame), nil
			})
			if hit == emptyString {
				rec := iconRecord{Repo: card.Repo, Ref: testMain, Reason: codeUnsupportedImage, Next: time.Now().Add(time.Hour)}
				if err := icons.db.Put(t.Context(), testLibraryIcon1, rec); err != nil {
					t.Fatal(err)
				}
			}
			for range sampleCount2 {
				got, err := icons.RefreshVisible(t.Context(), card, nil)
				if err != nil || hit == emptyString && (calls != len(paths) || got != nil) ||
					hit != emptyString && !bytes.Equal(got, frame) {
					t.Fatal(err, calls, len(got))
				}
			}
		})
	}
}

func TestIconFallbackResumesConfiguredImage(t *testing.T) {
	ctx := t.Context()
	var card Card
	card.ID, card.Repo = sampleCount1, testOwnerApp
	card.Metadata.DefaultBranch, card.Metadata.Language = testMain, textRust
	paths := []string{pathSrcTauriIconsIconPng, tauriConfig, testSrcTauriArt128Png, testSrcTauriArt128Png}
	frame := iconFixture(t, sampleCount64, sampleCount64)
	calls := sampleCount0
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		if calls >= len(paths) || r.URL.Path != testOwnerAppMain+paths[calls] || r.Header.Get(headerIfNoneMatch) != emptyString {
			t.Fatalf(msgUnexpectedRequest2, calls, r.URL, r.Header)
		}
		calls++
		switch calls {
		case sampleCount1:
			return iconResponse(http.StatusNotFound, emptyString, nil), nil
		case sampleCount2:
			return iconResponse(http.StatusOK, testConfig, []byte(fixtureIconFallbackResumesConfiguredImage)), nil
		case sampleCount3:
			return nil, network.ErrBudget
		default:
			return iconResponse(http.StatusOK, testImage, frame), nil
		}
	})
	rec := iconRecord{Repo: card.Repo, Ref: testMain, Reason: codeNoCandidate, ScanVersion: iconScanVersion, ScannedSVG: true, Next: time.Now().Add(time.Hour)}
	if err := i.db.Put(ctx, testLibraryIcon1, rec); err != nil {
		t.Fatal(err)
	}
	if _, retry, err := i.refresh(ctx, card, nil); !errors.Is(err, network.ErrBudget) || retry.IsZero() {
		t.Fatal(retry, err)
	}
	expireIcon(t, i)
	for range sampleCount2 {
		got, err := i.RefreshVisible(ctx, card, nil)
		if err != nil || !bytes.Equal(frame, got) || calls != wantCount4 {
			t.Fatal(err, calls)
		}
	}
}

func TestIconPathsAndConfigBoundaries(t *testing.T) {
	for _, tc := range []struct{ language, want string }{
		{testGo, pathAssetsIconPng}, {textTypeScript, pathBuildIconIco}, {textRust, pathSrcTauriIconsIconPng},
	} {
		t.Run(tc.language, func(t *testing.T) {
			frame := iconFixture(t, sampleCount64, sampleCount64)
			calls := sampleCount0
			i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
				calls++
				switch r.URL.Path {
				case testABMainReadmeMd:
					return iconResponse(http.StatusOK, testReadme, []byte(testB)), nil
				case testABMain + tc.want:
					if strings.HasSuffix(tc.want, extIco) {
						return iconResponse(http.StatusOK, testIco, icoFixture(frame, sampleCount64)), nil
					}
					return iconResponse(http.StatusOK, testPng, frame), nil
				}
				t.Fatal(r.URL)
				return nil, nil
			})
			var card Card
			card.ID, card.Repo = sampleCount1, testAB
			card.Metadata.DefaultBranch, card.Metadata.Language = testMain, tc.language
			got, err := i.RefreshVisible(t.Context(), card, nil)
			if err != nil || !bytes.Equal(got, frame) || calls != wantCount2 {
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
	dib := make([]byte, sampleCount40+sampleCount32*sampleCount32*sampleCount4)
	dib[firstIndex], dib[fifthIndex], dib[ninthIndex], dib[sampleCount12], dib[sampleCount14] = sampleCount40, sampleCount32, sampleCount64, sampleCount1, sampleCount32
	dib[sampleCount42], dib[sampleCount43] = sampleCount255, sampleCount255
	raw := icoFixture(dib, sampleCount32)
	img, err := png.Decode(bytes.NewReader(iconFrames(raw, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, a := img.At(sampleCount0, sampleCount31).RGBA(); r != sampleSize65535 || a != sampleSize65535 {
		t.Fatal(msgIncorrectDIBChannelOrderOrOrientation)
	}
	for _, bad := range [][]byte{raw[:sampleCount5], raw[:sampleCount21], raw[:len(raw)-lastIndexOffset], icoFixture(dib, sampleCount128), icoFixture(iconFixture(t, sampleCount32, sampleCount32), sampleCount64)} {
		if iconFrames(bad, nil) != nil {
			t.Fatal(msgInvalidFrameAccepted)
		}
	}
}

func TestIconManualChoiceDuringRefresh(t *testing.T) {
	ctx := t.Context()
	started := make(chan struct{})
	resume := make(chan struct{})
	auto := iconFixture(t, sampleCount64, sampleCount64)
	i := iconsForTest(t, func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, readmeFilename) {
			return iconResponse(http.StatusOK, testHeader, []byte(testIconIconPng)), nil
		}
		close(started)
		select {
		case <-resume:
			return iconResponse(http.StatusOK, testAutomatic, auto), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	result := make(chan []byte, signalBuffer)
	go func() {
		data, err := i.Refresh(ctx, sampleCount1, testOwnerRepo, testMain, nil)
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
	if _, err := i.Refresh(ctx, sampleCount1, testOwnerRepo, testMain, nil); err != nil {
		t.Fatal(err)
	}
	manual, err := i.SetLocal(ctx, sampleCount1, testOwnerRepo, iconFixture(t, sampleCount48, sampleCount48))
	close(resume)
	if got := <-result; err != nil || !bytes.Equal(got, manual) {
		t.Fatal(msgManualIconLost, err)
	}
}

func TestSVGRescansOldMissAndCachesPNG(t *testing.T) {
	ctx := t.Context()
	calls := sampleCount0
	icons := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get(headerIfNoneMatch) != emptyString {
			t.Fatal(msgStaleReadmeValidatorWouldProduceA304)
		}
		switch r.URL.Path {
		case slash + svgIconRepo + testMainReadmeMd:
			return iconResponse(http.StatusOK, testReadme, []byte(fixtureSVGRescansOldMissAndCachesPNG)), nil
		case slash + svgIconRepo + testMain2 + svgLogoPath:
			return iconResponse(http.StatusOK, testVector, []byte(fixtureIconThumbnail)), nil
		default:
			t.Fatal(msgWrongRequest, r.URL)
			return nil, nil
		}
	})
	rec := iconRecord{Repo: svgIconRepo, Ref: testMain, Reason: codeNoCandidate, Next: time.Now().Add(sampleCount7 * testHours24 * time.Hour), Readme: iconValidators{ETag: testOld}}
	if err := icons.db.Put(ctx, testLibraryIcon1, rec); err != nil {
		t.Fatal(err)
	}
	render := func(b []byte) (image.Image, error) {
		if string(b) != fixtureIconThumbnail {
			t.Fatal(msgWrongVectorData)
		}
		return image.NewRGBA(image.Rect(sampleCount0, sampleCount0, sampleCount128, sampleCount128)), nil
	}
	for range sampleCount2 {
		data, err := icons.Refresh(ctx, sampleCount1, svgIconRepo, testMain, render)
		if err != nil || calls != wantCount2 {
			t.Fatal(err, calls)
		}
		if _, err := png.Decode(bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	sampleRetryAfter = "Retry-After"
	singleIncrement  = 1
	text120          = "120"
)
