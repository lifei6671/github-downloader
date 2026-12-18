package catalog

import (
	"context"
	"slices"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const historyExamples = 3

type Samples struct {
	Releases    []github.Release
	Partial     bool
	Interrupted bool
}

func (p Package) Samples(ctx context.Context, client *github.Client) (Samples, error) {
	var out Samples
	src, _, e := client.CatalogSource(ctx, p.Repository.Owner, p.Repository.Name, number(p.Repository.ID))
	if e != nil {
		return out, e
	}
	if !p.Policy.valid() {
		return out, ErrInvalid
	}
	current, e := OfficialRelease(ctx, src, p.Policy, zero)
	if e != nil {
		return out, e
	}
	if current.ID == zero {
		return out, nil
	}
	current, e = p.Policy.Restrict(current)
	if e != nil {
		return out, e
	}
	out.Releases = []github.Release{current}
	if p.Policy.Mode == Pinned {
		return out, nil
	}
	var all []github.Release
	needBoundaries := slices.ContainsFunc(p.Profiles, func(profile Profile) bool { return len(profile.Groups) > zero })
	unique := map[int64]bool{current.ID: true}
	var candidates []github.Release
	for page := one; page <= previewPages; page++ {
		rows, more, e := src.ReleasePage(ctx, github.ReleasesPageSize, page)
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if e != nil {
			out.Partial, out.Interrupted = true, true
			return out, nil
		}
		for _, r := range rows {
			if !r.Draft && (p.Policy.Channel == Mixed || !r.Prerelease) {
				all = append(all, r)
				if !unique[r.ID] && len(candidates) < historyExamples {
					unique[r.ID] = true
					candidates = append(candidates, r)
				}
			}
		}
		if !more || !needBoundaries && len(candidates) == historyExamples {
			break
		}
		if page == previewPages {
			out.Partial, out.Interrupted = true, true
		}
	}
	if len(candidates) < historyExamples {
		out.Partial = true
	}
	for _, profile := range p.Profiles {
		for _, g := range profile.Groups {
			near := g.Selector.neighbours(all)
			if len(near) == zero {
				out.Partial = true
			}
			candidates = append(candidates, near...)
		}
	}
	seen := map[int64]bool{current.ID: true}
	for _, item := range candidates {
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		if len(seen) > maxBoundaryReleases {
			out.Partial, out.Interrupted = true, true
			break
		}
		r, e := OfficialRelease(ctx, src, p.Policy, item.ID)
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if e != nil || r.Tag != item.Tag || r.Prerelease != item.Prerelease {
			out.Partial, out.Interrupted = true, true
			break
		}
		out.Releases = append(out.Releases, r)
	}
	return out, nil
}
func (s Samples) Suggest(index int, ids map[int64]bool) (Profile, error) {
	if index < zero || index >= len(s.Releases) {
		return Profile{}, ErrInvalid
	}
	r := s.Releases[index]
	var selected []github.Asset
	for _, file := range r.Assets {
		if ids[file.ID] {
			selected = append(selected, file)
		}
	}
	if len(selected) == zero {
		return Profile{}, ErrInvalid
	}
	history := slices.Delete(slices.Clone(s.Releases), index, index+one)
	for _, plan := range assetmatch.InferRules(r, selected, history) {
		if plan.Missing+plan.Extra != zero || plan.Diagnostic != empty || validateRules(plan.Rules) != nil {
			continue
		}
		p := Profile{ID: string(plan.ID), Name: selected[zero].Name, OS: AnyOS, Arch: AnyArch, Rules: plan.Rules}
		res, preview, e := MatchProfile(p.ID, empty, p.Rules, r, true)
		if e != nil || res.Status != Matched || res.Count != len(selected) {
			continue
		}
		if slices.ContainsFunc(preview.Matches, func(m assetmatch.Candidate) bool { return len(m.Rules) > zero && !ids[m.Asset.ID] }) {
			continue
		}
		return p, nil
	}
	return Profile{}, ErrChanged
}
