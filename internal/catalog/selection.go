package catalog

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	errIdentity   = "release or asset identity changed"
	errIncomplete = "incomplete official data"
)

var (
	ErrChanged    = errors.New(errIdentity)
	ErrIncomplete = errors.New(errIncomplete)
)

func number(id string) int64 {
	n, err := strconv.ParseInt(id, decimal, idBits)
	if err != nil || n <= zero || digits(n) != id {
		return zero
	}
	return n
}
func (r Repository) NumericID() int64 { return number(r.ID) }

func digits(n int64) string { return strconv.FormatInt(n, decimal) }

type releaseSource interface {
	Release(context.Context, int64) (github.Release, error)
	ReleasePage(context.Context, int, int) ([]github.Release, bool, error)
}

// A zero release without an error means the channel is confirmed empty.
func selectRelease(ctx context.Context, src releaseSource, p Policy) (github.Release, error) {
	if p.Channel == Mixed {
		for page := one; page <= github.MaxPickerPage; page++ {
			rows, more, err := src.ReleasePage(ctx, github.ReleasesPageSize, page)
			if err != nil {
				return github.Release{}, err
			}
			r := github.FirstPublished(rows)
			if r.ID != zero || !more {
				return r, nil
			}
		}
		return github.Release{}, ErrIncomplete
	}
	id := number(p.ID)
	if p.Mode == Pinned && id == zero {
		return github.Release{}, ErrChanged
	}
	r, err := src.Release(ctx, id)
	var status *network.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		if p.Mode == Pinned {
			return github.Release{}, errors.Join(ErrChanged, github.ErrReleaseWithdrawn)
		}
		return github.Release{}, nil
	}
	if errors.Is(err, github.ErrReleaseWithdrawn) {
		return github.Release{}, errors.Join(ErrChanged, err)
	}
	if err != nil {
		return github.Release{}, err
	}
	if r.Draft || r.ID <= zero || r.PublishedAt.IsZero() || !p.accepts(digits(r.ID), r.Tag, r.Prerelease) {
		return github.Release{}, ErrChanged
	}
	return r, nil
}
func (p Policy) accepts(id, tag string, pre bool) bool {
	if p.Mode == Pinned {
		return p.ID == id && p.Tag == tag
	}
	return p.Channel == Mixed || !pre
}
