package ui

import (
	"errors"
	"testing"

	"github.com/lifei6671/github-downloader/internal/library"
)

func TestStaticProjectSVG(t *testing.T) {
	img, err := renderProjectSVG([]byte(fixtureStaticProjectSVG))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != testDIP128 || img.Bounds().Dy() != testDIP128 {
		t.Fatal(img.Bounds())
	}
	_, _, _, a := img.At(testDIP64, testDIP64).RGBA()
	_, _, _, b := img.At(sampleCount0, sampleCount0).RGBA()
	if a == wantCount0 || b != wantCount0 {
		t.Fatal(msgLostShapeOrTransparency)
	}
	for _, part := range []string{
		fixtureStaticProjectSVG2, fixtureStaticProjectSVG3, fixtureStaticProjectSVG4,
		fixtureStaticProjectSVG5, fixtureStaticProjectSVG6, fixtureStaticProjectSVG7, fixtureStaticProjectSVG8,
	} {
		data := fixtureStaticProjectSVG9 + part + fixtureStaticProjectSVG10
		if _, err := renderProjectSVG([]byte(data)); !errors.Is(err, library.ErrInvalidIcon) {
			t.Error(msgAccepted, part)
		}
	}
	for _, data := range []string{fixtureStaticProjectSVG11, fixtureStaticProjectSVG12, fixtureStaticProjectSVG13} {
		if _, err := renderProjectSVG([]byte(data)); !errors.Is(err, library.ErrInvalidIcon) {
			t.Error(msgAccepted, data)
		}
	}
}
