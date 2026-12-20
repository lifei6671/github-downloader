package library

import (
	"bytes"
	"errors"
	"net/http"
	"slices"
	"testing"
)

const (
	collectionREADME = "![Logo](logo.svg)"
	collectionLogo   = "logo.svg"
	collectionSquare = `<svg width="64" height="64"><rect width="64" height="64"/></svg>`
	collectionHeader = `<svg width="1000" height="286.64285"/>`
	collectionRemote = `<svg><use href="https://example.org/external"/></svg>`
	collectionScript = `<svg><script/></svg>`
	collectionOldSVG = "old.svg"
	collectionWebP   = "old.webp"
)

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
		raw, svg, err := CollectIcon(t.Context(), request, testAgalwoodMotrix, tc.name)
		want := []string{prefix + tc.name, prefix + readmeFilename, prefix + collectionLogo}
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
			if calls == sampleCount2 {
				return iconResponse(http.StatusOK, emptyString, []byte(collectionREADME)), nil
			}
			return iconResponse(status, emptyString, nil), nil
		})
		raw, _, err := CollectIcon(t.Context(), request, testAgalwoodMotrix, collectionLogo)
		if raw != nil || status == http.StatusTooManyRequests && (err == nil || calls != unitStep) ||
			status == http.StatusNotFound && (err != nil || calls != sampleCount2) {
			t.Fatal(status, calls, err)
		}
	}
}

func TestCollectIcon(t *testing.T) {
	var paths []string
	logo := []byte(collectionSquare)
	request := iconDoer(func(req *http.Request) (*http.Response, error) {
		paths = append(paths, req.URL.Path)
		if len(paths) == unitStep {
			return iconResponse(http.StatusOK, emptyString, []byte(collectionREADME)), nil
		}
		return iconResponse(http.StatusOK, emptyString, logo), nil
	})
	prefix := slash + testAgalwoodMotrix + slash + collectionRef + slash
	raw, svg, err := CollectIcon(t.Context(), request, testAgalwoodMotrix, emptyString)
	if err != nil || !svg || !bytes.Equal(raw, logo) || len(paths) != sampleCount2 || paths[firstIndex] != prefix+readmeFilename || paths[secondIndex] != prefix+collectionLogo {
		t.Fatal(paths, err)
	}
	for _, bad := range []string{collectionHeader, collectionRemote, collectionScript} {
		logo = []byte(bad)
		if !errors.Is(ValidateIconSVG(logo), ErrInvalidIcon) {
			t.Fatal(bad)
		}
		if raw, _, err = CollectIcon(t.Context(), request, testAgalwoodMotrix, collectionLogo); err != nil || raw != nil {
			t.Fatal(err, bad)
		}
	}
	logo = iconFixture(t, sampleCount320, sampleCount256)
	raw, svg, err = CollectIcon(t.Context(), request, testAgalwoodMotrix, testPublicAppIconPng)
	want, e := Thumbnail(logo)
	if err != nil || e != nil || svg || !bytes.Equal(raw, want) {
		t.Fatal(err, e)
	}
}
