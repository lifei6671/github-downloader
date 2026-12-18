package catalog

import (
	"cmp"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	NotPublished Problem = "no_release"
	MissingRule  Problem = "no_rule"
	ZeroHits     Problem = "no_match"
	ManyHits     Problem = "ambiguous"
)

func (v HealthEntry) track(id string) Track {
	for _, t := range v.Tracks {
		if t.ID == id {
			return t
		}
	}
	return Track{ID: id}
}
func (k downloadTarget) fits(p Profile) bool {
	return (p.OS == AnyOS || string(p.OS) == k.os) && (p.Arch == AnyArch || string(p.Arch) == k.arch) && (p.Product == empty || p.Product == k.product) && (p.Build == empty || p.Build == k.build)
}
func (t Track) original() (downloadTarget, bool) {
	return targetFor(github.Asset{Name: t.Target, Size: one}, t.Tag)
}
func (t Track) eligible() bool {
	return t.Confirmed && t.TargetAt > zero && t.First > t.TargetAt && t.Last-t.First >= int64(Interval/time.Second) && (t.Problem == ZeroHits || t.Problem == ManyHits || t.Problem == Drift)
}
func (t *Track) record(problem Problem, key string, at int64, qualifies bool) {
	if problem == empty {
		if t.Problem != empty {
			t.Recovered = at
		}
		t.First, t.Last, t.Fingerprint, t.Problem, t.Confirmed = zero, zero, empty, empty, false
		return
	}
	if t.Fingerprint != key {
		t.First, t.Confirmed = at, false
	}
	t.Problem, t.Fingerprint, t.Last = problem, key, at
	t.Confirmed = qualifies && at-t.First >= int64(Interval/time.Second)
}
func (v *HealthEntry) evaluate(p Package, o Observation, problem Problem, at int64, due bool, f *Finding) {
	v.Checked = at
	f.Status = Unknown
	defer func() { v.Result = f.Status }()
	if problem != empty {
		f.Problem = problem
		return
	}
	row, err := p.resolve(o)
	if err != nil || row.Issue == Retry {
		f.Problem = IncompleteCheck
		return
	}
	if row.Issue == Changed {
		f.Problem = IdentityProblem
		if p.Policy.Mode == Pinned {
			f.Problem = LockChange
			f.Status = Abnormal
		}
		return
	}
	v.Release = o.Release
	v.Assets = o.Fingerprint
	if v.Assets == empty {
		v.Assets = hash(o.Assets)
	}
	f.Status = Healthy
	if o.Status == NoRelease || len(o.Assets) == zero {
		f.Problem = EmptyRelease
		if o.Status == NoRelease {
			f.Problem = NotPublished
		}
		if len(p.Profiles) > zero {
			f.Status = Abnormal
		} else {
			v.Success = at
		}
		v.Tracks = nil
		return
	}
	tracks := make([]Track, zero, len(p.Profiles))
	for i, profile := range p.Profiles {
		t := v.track(profile.ID)
		result := row.Display.Profiles[i]
		diag := Diagnostic{Group: result.Group, Rule: hash(profile)}
		group, rules := profile.SelectGroup(o.Release.Tag, o.Release.Prerelease)
		unique := len(rules) == one && rules[zero].Policy == assetmatch.Unique && p.Policy.Mode == Latest
		issue := Problem(empty)
		switch result.Status {
		case NoRule:
			issue = MissingRule
		case Ambiguous:
			issue = ManyHits
		case NoMatch:
			issue = ZeroHits
		}
		previous, known := t.original()
		var relevant []Asset
		possible := zero
		for _, a := range o.Assets {
			target, ok := targetFor(github.Asset{ID: number(a.ID), Name: a.Name, Size: a.Size}, o.Release.Tag)
			ok = ok && target.fits(profile)
			corresponding := known && ok && target == previous
			if corresponding {
				possible++
			}
			hit := slices.Contains(row.Matches[i].Selected, a.ID) || slices.Contains(row.Matches[i].Conflicts, a.ID)
			if hit || corresponding {
				relevant = append(relevant, a)
				diag.Matches = append(diag.Matches, a.Name)
			}
			if hit && result.Status == Matched && unique && result.Count == one {
				if known && (!ok || target != previous) {
					issue = Drift
				} else if ok {
					t.Target, t.Tag, t.TargetAt = a.Name, o.Release.Tag, at
				}
			}
		}
		slices.SortFunc(relevant, func(a, b Asset) int { return cmp.Compare(a.ID, b.ID) })
		slices.Sort(diag.Matches)
		key := hash([]string{p.ID, profile.ID, group, diag.Rule, string(issue), o.Release.ID, o.Release.Tag, hash(relevant)})
		t.record(issue, key, at, due && unique && known && possible == one)
		if issue != empty {
			f.Status = Abnormal
			if f.Problem == empty {
				f.Problem = issue
			}
		}
		diag.Track = t
		f.Profiles = append(f.Profiles, diag)
		tracks = append(tracks, t)
	}
	v.Tracks = tracks
	if f.Status == Healthy {
		v.Success = at
	}
}
