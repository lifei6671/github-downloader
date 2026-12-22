package catalog

import (
	"context"
	"slices"

	"github.com/lifei6671/github-downloader/internal/github"
	"golang.org/x/mod/semver"
)

const (
	previewPages        = 5
	maxBoundaryReleases = 16
)

type Boundary struct {
	Package  string   `json:"package_id"`
	Tag      string   `json:"tag"`
	Profiles []Result `json:"profiles"`
}

// Keep both neighbours of a range boundary, respecting the policy channel.
// Exact tags use the literal spelling, including non-semver releases.
func (s Selector) neighbours(releases []github.Release) []github.Release {
	if s.Tag != empty {
		for _, r := range releases {
			if s.Tag == r.Tag {
				return []github.Release{r}
			}
		}
		return nil
	}
	var found []github.Release
	for _, limit := range []string{s.Min, s.Max} {
		if limit == empty {
			continue
		}
		var lower, upper github.Release
		for _, r := range releases {
			v := github.ComparableTag(r.Tag)
			if r.Prerelease || !semver.IsValid(v) || semver.Prerelease(v) != empty {
				continue
			}
			if before(r.Tag, limit) {
				if lower.ID == zero || before(lower.Tag, r.Tag) {
					lower = r
				}
			} else if upper.ID == zero || before(r.Tag, upper.Tag) {
				upper = r
			}
		}
		for _, r := range []github.Release{lower, upper} {
			if r.ID != zero {
				found = append(found, r)
			}
		}
	}
	return found
}

// CheckBoundaries runs only for changed definitions in submission review.
// Missing tags and truncated history are reported separately from verified matches.
func (t Tree) CheckBoundaries(ctx context.Context, poller *Poller, old Catalog) ([]Boundary, []string, error) {
	defs, _ := old.index()
	var preview []Boundary
	var manual []string
	for _, p := range t.Packages {
		if p.Policy.Mode == Pinned || defs[p.ID] == p.PublishedHash() || !slices.ContainsFunc(p.Profiles, func(f Profile) bool { return len(f.Groups) > zero }) {
			continue
		}
		poller.previous = nil
		client := github.Client{HTTP: poller}
		src, err := client.HistoryPreviewSource(ctx, p.Repository.Owner, p.Repository.Name, number(p.Repository.ID))
		if err != nil {
			return nil, nil, err
		}
		var releases []github.Release
		truncated := false
		for page := one; page <= previewPages; page++ {
			rows, more, err := src.ReleasePage(ctx, github.ReleasesPageSize, page)
			if err != nil {
				return nil, nil, err
			}
			for _, r := range rows {
				if p.Policy.Channel == Mixed || !r.Prerelease {
					releases = append(releases, r)
				}
			}
			truncated = more
			if !more {
				break
			}
		}
		seen := map[int64]bool{}
		for _, f := range p.Profiles {
			for _, g := range f.Groups {
				matches := g.Selector.neighbours(releases)
				if len(matches) == zero {
					truncated = true
				}
				for _, pick := range matches {
					if seen[pick.ID] {
						continue
					}
					if len(seen) >= maxBoundaryReleases {
						truncated = true
						break
					}
					seen[pick.ID] = true
					r, err := OfficialRelease(ctx, src, p.Policy, pick.ID)
					if err != nil {
						return nil, nil, err
					}
					if r.Tag != pick.Tag || r.Prerelease != pick.Prerelease {
						return nil, nil, ErrChanged
					}
					b := Boundary{Package: p.ID, Tag: r.Tag}
					for _, profile := range p.Profiles {
						group, rules := profile.SelectGroup(r.Tag, r.Prerelease)
						result, _, err := MatchProfile(profile.ID, group, rules, r, true)
						if err != nil {
							return nil, nil, err
						}
						b.Profiles = append(b.Profiles, result)
					}
					preview = append(preview, b)
				}
			}
		}
		if truncated {
			manual = append(manual, p.ID)
		}
	}
	return preview, manual, nil
}
