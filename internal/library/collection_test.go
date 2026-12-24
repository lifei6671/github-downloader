package library

import (
	"bytes"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	collectionREADME     = "![Logo](logo.svg)"
	collectionLogo       = "logo.svg"
	collectionSquare     = `<svg width="64" height="64"><rect width="64" height="64"/></svg>`
	collectionHeader     = `<svg width="1000" height="286.64285"/>`
	collectionRemote     = `<svg><use href="https://example.org/external"/></svg>`
	collectionScript     = `<svg><script/></svg>`
	collectionAnimate    = `<svg><rect><animate attributeName="opacity" values="0;1" dur="1s"/></rect></svg>`
	collectionTransform  = `<svg><animateTransform/></svg>`
	collectionMotion     = `<svg><animateMotion/></svg>`
	collectionColor      = `<svg><animateColor/></svg>`
	collectionSet        = `<svg><set attributeName="x" to="2"/></svg>`
	collectionDiscard    = `<svg><discard/></svg>`
	collectionKeyframes  = `<svg><style>@keyframes fade { to { opacity: 0; } }</style></svg>`
	collectionAnimation  = `<svg><path style="animation: fade 1s"/></svg>`
	collectionTransition = `<svg><style>.a { transition-property: fill }</style></svg>`
	collectionOldSVG     = "old.svg"
	collectionWebP       = "old.webp"
	iconTestRepo         = "owner/project"
	iconTestPath         = "main/assets/icon.png"
	iconTestTarget       = iconRawPrefix + iconTestRepo + slash + iconTestPath
	iconTestCSS          = `<svg><style>@import "https://example.org/font";</style></svg>`
	iconTestPaint        = `<svg><path fill="url(https://example.org/paint)"/></svg>`
	iconTestXML          = `<?xml-stylesheet href="https://example.org/file.css"?><svg/>`
	iconTestGradient     = `<svg><path fill="url(#gradient)"/></svg>`
	iconTestSingleQuote  = `<svg><path fill="url( '#a' )"/></svg>`
	iconTestDoubleQuote  = `<svg><path fill='url("#a")'/></svg>`
	iconTestStyle        = `<svg><style>.a {fill:url("#a"); stroke: url('#b')}</style></svg>`
	iconTestTitle        = `<svg><title>A\B</title><desc>Animation: off</desc><path fill="red"/></svg>`
	iconTestMetadata     = `<svg xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" inkscape:export-filename="C:\art\logo.png"><path fill="red"/></svg>`
	iconTestStyleSplit   = `<svg><style>.a {fill:ur<![CDATA[l(https://example.org/file.svg)]]>}</style></svg>`
	iconTestEscapedStyle = `<svg><path style="fill:u\72l(https://example.org/file.svg)"/></svg>`
	iconTestRemoteQuoted = `<svg><path fill="url( 'https://example.org/file.svg#a')"/></svg>`
	iconTestMixedPaint   = `<svg><style>.a {fill:url("#a");stroke:URL("//example.org/b")}</style></svg>`
	iconTestHTTP         = "http://raw.githubusercontent.com/owner/project/main/icon.png"
	iconTestOrigin       = "https://example.org/owner/project/main/icon.png"
	iconTestUser         = "https://guest@github.com/owner/project/blob/main/icon.png"
	iconTestPort         = "https://github.com:8443/owner/project/blob/main/icon.png"
	iconTestSuffix       = "https://github.com.example.org/owner/project/blob/main/icon.png"
	iconTestMissingRef   = "https://github.com/owner/project/blob/icon.png"
	iconTestEscape       = "https://raw.githubusercontent.com/a/b/main/%2e%2e/icon.png"
	iconTestTraversal    = "https://raw.githubusercontent.com/a/b/main/../icon.png"
	iconTestQuery        = "?tracking=sample"
	iconTestFragment     = "#track"
	iconTestOther        = ".html"
)

func TestPublisherIconURLs(t *testing.T) {
	for _, bad := range []string{iconTestHTTP, iconTestOrigin, iconTestUser, iconTestPort, iconTestSuffix,
		iconTestMissingRef, iconTestEscape, iconTestTraversal, iconTestTarget + iconTestQuery,
		iconTestTarget + iconTestFragment, iconTestTarget + iconTestOther, collectionLogo} {
		if _, err := ParseIconURL(bad); !errors.Is(err, ErrInvalidIcon) {
			t.Fatal(bad, err)
		}
	}
	raw := iconFixture(t, sampleCount320, sampleCount256)
	want, err := Thumbnail(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{iconTestTarget, iconWebPrefix + iconTestRepo + slash + iconBlob + iconTestPath,
		iconWebPrefix + iconTestRepo + slash + iconRaw + iconTestPath} {
		src, err := ParseIconURL(address)
		if err != nil {
			t.Fatal(address, err)
		}
		got, svg, err := src.Collect(t.Context(), iconDoer(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != iconTestTarget || len(req.Header) != emptyCount {
				t.Fatal(req.URL, req.Header)
			}
			return iconResponse(http.StatusOK, emptyString, raw), nil
		}))
		if err != nil || svg || !bytes.Equal(got, want) {
			t.Fatal(address, err)
		}
	}
}

func TestCollectIconConfiguredFallback(t *testing.T) {
	prefix := slash + testAgalwoodMotrix + slash + collectionRef + slash
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{testPublicAppIconPng, http.StatusNotFound, emptyString},
		{testPublicAppIconPng, http.StatusOK, collectionHeader},
		{collectionOldSVG, http.StatusOK, collectionScript},
		{collectionWebP, http.StatusOK, emptyString},
	} {
		var paths []string
		request := iconDoer(func(req *http.Request) (*http.Response, error) {
			paths = append(paths, req.URL.Path)
			switch req.URL.Path {
			case prefix + readmeFilename:
				return iconResponse(http.StatusOK, emptyString, []byte(collectionREADME)), nil
			case prefix + collectionLogo:
				return iconResponse(http.StatusOK, emptyString, []byte(collectionSquare)), nil
			default:
				return iconResponse(tc.status, emptyString, []byte(tc.body)), nil
			}
		})
		raw, svg, err := CollectIcon(t.Context(), request, testAgalwoodMotrix, tc.name, emptyString)
		want := []string{prefix + tc.name, prefix + pathSiteFavicon, prefix + readmeFilename, prefix + collectionLogo}
		if tc.name == collectionWebP {
			want = want[unitStep:]
		}
		if err != nil || !svg || string(raw) != collectionSquare || !slices.Equal(paths, want) {
			t.Fatal(tc, paths, err)
		}
	}
}

func TestCollectIconFallbackStops(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusNotFound} {
		var calls int
		request := iconDoer(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == sampleCount3 {
				return iconResponse(http.StatusOK, emptyString, []byte(collectionREADME)), nil
			}
			return iconResponse(status, emptyString, nil), nil
		})
		raw, _, err := CollectIcon(t.Context(), request, testAgalwoodMotrix, collectionLogo, emptyString)
		if raw != nil || status == http.StatusTooManyRequests && (err == nil || calls != unitStep) ||
			status == http.StatusNotFound && (err != nil || calls != sampleCount3) {
			t.Fatal(status, calls, err)
		}
	}
}

func TestCollectIcon(t *testing.T) {
	var paths []string
	logo := []byte(collectionSquare)
	request := iconDoer(func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		if strings.HasSuffix(req.URL.Path, slash+pathSiteFavicon) {
			return iconResponse(http.StatusNotFound, emptyString, nil), nil
		}
		if len(paths) == sampleCount2 {
			return iconResponse(http.StatusOK, emptyString, []byte(collectionREADME)), nil
		}
		return iconResponse(http.StatusOK, emptyString, logo), nil
	})
	prefix := slash + testAgalwoodMotrix + slash + collectionRef + slash
	raw, svg, err := CollectIcon(t.Context(), request, testAgalwoodMotrix, emptyString, emptyString)
	if err != nil || !svg || !bytes.Equal(raw, logo) || !slices.Equal(paths, []string{prefix + pathSiteFavicon, prefix + readmeFilename, prefix + collectionLogo}) {
		t.Fatal(paths, err)
	}
	for _, good := range []string{iconTestGradient, iconTestSingleQuote, iconTestDoubleQuote, iconTestStyle, iconTestTitle, iconTestMetadata} {
		if err := ValidateIconSVG([]byte(good)); err != nil {
			t.Fatal(good, err)
		}
	}
	for _, bad := range []string{collectionHeader, collectionRemote, collectionScript, iconTestCSS, iconTestPaint, iconTestXML, iconTestRemoteQuoted, iconTestMixedPaint,
		collectionAnimate, collectionTransform, collectionMotion, collectionColor, collectionSet, collectionDiscard,
		collectionKeyframes, collectionAnimation, collectionTransition, iconTestStyleSplit, iconTestEscapedStyle} {
		logo = []byte(bad)
		if !errors.Is(ValidateIconSVG(logo), ErrInvalidIcon) {
			t.Fatal(bad)
		}
		if raw, _, err = CollectIcon(t.Context(), request, testAgalwoodMotrix, collectionLogo, emptyString); err != nil || raw != nil {
			t.Fatal(err, bad)
		}
	}
	logo = iconFixture(t, sampleCount320, sampleCount256)
	raw, svg, err = CollectIcon(t.Context(), request, testAgalwoodMotrix, testPublicAppIconPng, emptyString)
	want, e := Thumbnail(logo)
	if err != nil || e != nil || svg || !bytes.Equal(raw, want) {
		t.Fatal(err, e)
	}
}

func TestPublisherDesktopArtwork(t *testing.T) {
	const (
		tauriImage       = "src-tauri/brand/product.svg"
		electronImage    = "brand/product.svg"
		tauriManifest    = `{"bundle":{"icon":["brand/product.svg"]}}`
		electronManifest = `{"build":{"win":{"icon":"brand/product.svg"}}}`
	)
	for _, tc := range []struct{ lang, manifest, config, image string }{
		{textRust, tauriConfig, tauriManifest, tauriImage},
		{textTypeScript, electronConfig, electronManifest, electronImage},
		{languageDart, emptyString, emptyString, pathFlutterPNG},
		{languageGo, emptyString, emptyString, pathWailsPNG},
		{textTypeScript, emptyString, emptyString, pathSiteFavicon},
		{emptyString, emptyString, emptyString, pathSiteFavicon},
	} {
		var paths []string
		req := iconDoer(func(r *http.Request) (*http.Response, error) {
			name := strings.TrimPrefix(r.URL.Path, slash+iconTestRepo+slash+collectionRef+slash)
			paths = append(paths, name)
			if name == readmeFilename {
				t.Fatal(paths)
			}
			if name == tc.manifest {
				return iconResponse(http.StatusOK, emptyString, []byte(tc.config)), nil
			}
			if name == pathSiteFavicon && tc.image != pathSiteFavicon {
				t.Fatal(paths)
			}
			if name == tc.image {
				if tc.lang == languageGo || tc.lang == languageDart {
					return iconResponse(http.StatusOK, emptyString, iconFixture(t, sampleCount64, sampleCount64)), nil
				}
				return iconResponse(http.StatusOK, emptyString, []byte(collectionSquare)), nil
			}
			return iconResponse(http.StatusNotFound, emptyString, nil), nil
		})
		data, _, e := CollectIcon(t.Context(), req, iconTestRepo, emptyString, tc.lang)
		if e != nil || len(data) == emptyCount || paths[len(paths)-unitStep] != tc.image {
			t.Fatal(tc.lang, e, paths)
		}
	}
}
