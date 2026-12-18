package catalog

import (
	"context"
	"slices"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"golang.org/x/mod/semver"
)

const (
	repairStale    = "unconfirmed or stale observation"
	repairManual   = "cannot prove a unique replacement across required releases"
	repairDiff     = "candidate does not match reconstructed rules"
	repairCurrent  = "different release, assets or failure"
	repairPartial  = "official history incomplete"
	repairDebug    = "debug"
	repairPrevious = "before-repair"
	repairRules    = "rules"
	repairGroups   = "release_rules"
)

type RepairReport struct {
	Source     string          `json:"source_repo_id"`
	Snapshot   string          `json:"snapshot_hash"`
	Commit     string          `json:"catalog_commit"`
	Revision   int32           `json:"revision"`
	Checker    string          `json:"checker_version"`
	Package    string          `json:"package_id"`
	Definition string          `json:"package_hash"`
	Track      Track           `json:"track"`
	Requests   int             `json:"requests"`
	Cooldown   int64           `json:"cooldown"`
	Reason     string          `json:"reason,omitempty"`
	Fields     []string        `json:"fields,omitempty"`
	Before     []ProfileReview `json:"before,omitempty"`
	After      []ProfileReview `json:"after,omitempty"`
	Proof      string          `json:"proof,omitempty"`
	Candidate  *Package        `json:"candidate,omitempty"`
	NewHash    string          `json:"candidate_hash,omitempty"`
}

func (c Catalog) Repair(ctx context.Context, in CheckInput, checker string, state CheckState, poll *Poller) (RepairReport, error) {
	out := RepairReport{Source: in.Source, Snapshot: in.Snapshot, Commit: in.Commit, Revision: in.Revision, Checker: checker, Package: in.IDs[zero], Reason: repairStale, Cooldown: poll.Cooldown, Requests: poll.Requests}
	now := poll.Now()
	if !state.usable(in, checker, now) || state.Snapshot != in.Snapshot || state.Commit != in.Commit || poll.Cooldown > now.Unix() || state.Cooldown > now.Unix() {
		return out, nil
	}
	for _, v := range state.Entries {
		if v.ID != out.Package || v.Result != Abnormal || v.Release == nil || v.Checked > now.Unix() || v.Checked < now.Add(-Interval).Unix() || v.Poll > now.Unix() {
			continue
		}
		t := v.track(in.Profile)
		if !t.eligible() || t.Last != v.Checked || t.Fingerprint != in.Fingerprint {
			continue
		}
		for _, p := range c.Packages {
			if p.ID != v.ID || p.Hash() != v.Definition || p.Policy.Mode != Latest {
				continue
			}
			out.Definition, out.Track = v.Definition, t
			samples, err := p.Samples(ctx, &github.Client{HTTP: poll})
			out.Requests, out.Cooldown = poll.Requests, poll.Cooldown
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if err != nil || samples.Interrupted || samples.Partial || len(samples.Releases) < historyExamples+one {
				out.Reason = repairPartial
				return out, nil
			}
			current := samples.Releases[zero]
			if v.Release.ID != digits(current.ID) || v.Release.Tag != current.Tag || v.Release.Prerelease != current.Prerelease || v.Assets != assetFingerprint(current) {
				out.Reason = repairCurrent
				return out, nil
			}
			out.propose(c.Source, p, samples, in.Candidate)
			if out.Candidate != nil && slices.Contains(out.Fields, repairGroups) {
				// A proposed new boundary can require older neighbours outside the first four.
				expanded, err := out.Candidate.Samples(ctx, &github.Client{HTTP: poll})
				out.Requests, out.Cooldown = poll.Requests, poll.Cooldown
				expected := out.Candidate
				out.Before, out.After, out.Fields, out.Candidate, out.Proof, out.NewHash = nil, nil, nil, nil, empty, empty
				if err != nil || expanded.Partial || expanded.Interrupted || len(expanded.Releases) == zero || expanded.Releases[zero].ID != current.ID || expanded.Releases[zero].Tag != current.Tag || assetFingerprint(expanded.Releases[zero]) != v.Assets {
					out.Reason = repairPartial
					return out, nil
				}
				out.propose(c.Source, p, expanded, expected)
			}
			return out, nil
		}
	}
	return out, nil
}

func covered(profile Profile, releases []github.Release) bool {
	for _, g := range profile.Groups {
		sel := g.Selector
		if sel.Tag != empty && len(sel.neighbours(releases)) != one {
			return false
		}
		for _, edge := range []string{sel.Min, sel.Max} {
			if edge != empty && len((Selector{Min: edge}).neighbours(releases)) != one+one {
				return false
			}
		}
	}
	return true
}

func (out *RepairReport) propose(source Source, p Package, s Samples, candidate *Package) {
	out.Reason = repairManual
	t := out.Track
	original, ok := t.original()
	if !ok || p.Policy.Mode != Latest || s.Interrupted || s.Partial || len(s.Releases) < historyExamples+one {
		return
	}
	index := slices.IndexFunc(p.Profiles, func(f Profile) bool { return f.ID == t.ID })
	if index < zero {
		return
	}
	old := p.Profiles[index]
	if !original.fits(old) || !covered(old, s.Releases) {
		return
	}
	var targets []github.Asset
	var evidence []string
	for i, r := range s.Releases {
		var selected []github.Asset
		for _, a := range r.Assets {
			if target, valid := targetFor(a, r.Tag); valid && target == original {
				selected = append(selected, a)
			}
		}
		if len(selected) != one {
			return
		}
		target := selected[zero]
		row, pass := reviewTarget(old, r, target)
		out.Before = append(out.Before, row)
		if pass == (i == zero) {
			return
		}
		targets = append(targets, target)
		evidence = append(evidence, hash([]string{row.Release, r.Tag, assetFingerprint(r)}))
	}
	current := s.Releases[zero]
	for _, next := range repairOptions(old, current, targets[zero], original, t.Problem) {
		proof, ok := prove(next, s.Releases, targets)
		if !ok || !covered(next, s.Releases) {
			continue
		}
		updated := p
		updated.Profiles = slices.Clone(p.Profiles)
		updated.Profiles[index] = next
		if updated.validate(source) != nil || updated.Hash() == p.Hash() {
			continue
		}
		if candidate != nil && candidate.Hash() != updated.Hash() {
			out.Reason = repairDiff
			return
		}
		if hash(old.Rules) != hash(next.Rules) {
			out.Fields = append(out.Fields, repairRules)
		}
		if hash(old.Groups) != hash(next.Groups) {
			out.Fields = append(out.Fields, repairGroups)
		}
		out.After, out.Candidate, out.NewHash, out.Reason = proof, &updated, updated.Hash(), empty
		out.Proof = hash([]string{t.Fingerprint, p.Hash(), out.NewHash, hash(evidence), hash(out.Before), hash(proof)})
		return
	}
}

// Keep the rule identity, unique semantics and original conditions. A split
// retains the former default below the new boundary.
func repairOptions(p Profile, r github.Release, target github.Asset, k downloadTarget, problem Problem) []Profile {
	group, rules := p.SelectGroup(r.Tag, r.Prerelease)
	if len(rules) != one || !rules[zero].Enabled || rules[zero].Policy != assetmatch.Unique {
		return nil
	}
	rule := rules[zero]
	var options []Profile
	set := func(next assetmatch.Rule) Profile {
		q := p
		if group == DefaultGroup {
			q.Rules = []assetmatch.Rule{next}
		} else {
			q.Groups = slices.Clone(p.Groups)
			for i, g := range q.Groups {
				if g.ID == group {
					q.Groups[i].Rules = []assetmatch.Rule{next}
				}
			}
		}
		return q
	}
	if problem == ManyHits && !slices.Contains(rule.Exclude, repairDebug) {
		narrow := rule
		narrow.Exclude = append(slices.Clone(rule.Exclude), repairDebug)
		options = append(options, set(narrow))
	}
	if len(rule.OtherExtensions) > zero || rule.Extension != empty && rule.Extension != k.format {
		return options
	}
	suggested := specificRule(k, r, target)
	if rule.OS == empty {
		rule.OS = suggested.OS
	}
	if rule.Arch == empty {
		rule.Arch = suggested.Arch
	}
	if rule.Build == empty {
		rule.Build = suggested.Build
	}
	rule.Extension = k.format
	rule.Pattern = suggested.Pattern
	rule.Include = suggested.Include
	rule.AnyKeyword = false
	if rule.Pattern == empty || len(rule.Include) == zero {
		return options
	}
	q := set(rule)
	options = append(options, q)
	edge := semver.Canonical(github.ComparableTag(r.Tag))
	if group == DefaultGroup && !slices.ContainsFunc(p.Groups, func(g Group) bool { return g.Selector.Tag == empty || g.ID == repairPrevious }) && edge != empty && semver.Prerelease(edge) == empty && !r.Prerelease {
		q.Groups = append(slices.Clone(p.Groups), Group{ID: repairPrevious, Selector: Selector{Max: edge[one:]}, Rules: p.Rules})
		options = append(options, q)
	}
	return options
}
