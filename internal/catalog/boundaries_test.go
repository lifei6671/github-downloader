package catalog

import (
	"github.com/lifei6671/github-downloader/internal/github"
	"testing"
)

const (
	beforeTag        = "v0.10.3"
	limitTag         = "0.10.4"
	boundaryTag      = "v0.10.4"
	exactNightly     = "nightly"
	boundaryOlderTag = "v0.10.1"
	newerTag         = "v0.11.0"
	pairCount        = 2
)

func TestBoundaryNeighbours(t *testing.T) {
	var releases []github.Release
	for i, tag := range []string{newerTag, exactNightly, boundaryOlderTag, boundaryTag, beforeTag} {
		releases = append(releases, github.Release{ID: int64(i + one), Tag: tag, Prerelease: tag == exactNightly})
	}
	for _, s := range []Selector{{Min: limitTag}, {Max: limitTag}} {
		pair := s.neighbours(releases)
		if len(pair) != pairCount || pair[zero].Tag != beforeTag || pair[one].Tag != boundaryTag {
			t.Fatal(pair)
		}
	}
	exact := Selector{Tag: exactNightly}.neighbours(releases)
	if len(exact) != one || exact[zero].Tag != exactNightly {
		t.Fatal(exact)
	}
}
