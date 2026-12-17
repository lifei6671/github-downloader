package catalog

import (
	"context"
	"errors"
	"github.com/lifei6671/github-downloader/internal/github"
	"testing"
	"time"
)

const (
	testTag    = "v2"
	olderTag   = "2.0"
	sampleID   = "42"
	testID     = 42
	secondPage = 2
)

type pages struct {
	calls int
	row   github.Release
	fail  bool
}

func (p *pages) Release(context.Context, int64) (github.Release, error) { p.calls++; return p.row, nil }
func (p *pages) ReleasePage(_ context.Context, _ int, n int) ([]github.Release, bool, error) {
	p.calls++
	if n == one {
		return []github.Release{{ID: testID, Draft: true, PublishedAt: time.Now()}}, true, nil
	}
	if p.fail {
		return nil, false, context.Canceled
	}
	return []github.Release{p.row, {ID: testID + one, PublishedAt: time.Now()}}, true, nil
}
func TestChannel(t *testing.T) {
	src := &pages{row: github.Release{ID: testID, Tag: testTag, PublishedAt: time.Now(), Prerelease: true}}
	mixed := Policy{Mode: Latest, Channel: Mixed}
	if r, e := selectRelease(t.Context(), src, mixed); e != nil || r.ID != testID || src.calls != secondPage {
		t.Fatal(r, e, src.calls)
	}
	src.fail = true
	if _, e := selectRelease(t.Context(), src, mixed); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	stable := Policy{Mode: Latest, Channel: Stable}
	if _, e := selectRelease(t.Context(), src, stable); !errors.Is(e, ErrChanged) {
		t.Fatal(e)
	}
	src.row.Prerelease = false
	if _, e := selectRelease(t.Context(), src, stable); e != nil {
		t.Fatal(e)
	}
	pin := Policy{Mode: Pinned, ID: sampleID, Tag: testTag}
	if _, e := selectRelease(t.Context(), src, pin); e != nil {
		t.Fatal(e)
	}
	src.row.ID++
	if _, e := selectRelease(t.Context(), src, pin); !errors.Is(e, ErrChanged) {
		t.Fatal(e)
	}
	src.row.ID = testID
	src.row.Tag = olderTag
	if _, e := selectRelease(t.Context(), src, pin); !errors.Is(e, ErrChanged) {
		t.Fatal(e)
	}
}
