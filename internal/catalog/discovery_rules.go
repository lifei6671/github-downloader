package catalog

import (
	"regexp"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"golang.org/x/mod/semver"
)

const (
	installerFormats  = "exe msi msix appx dmg pkg deb rpm appimage apk apks xapk ipa snap flatpak zip tar.gz tar.xz"
	unsafeMarker      = `(?i)(^|[^a-z0-9])(debug|symbol[s]?|pdb|src|source|checksums?|sha[0-9]*|nightly|beta|unsigned|signature|dev|test)([^a-z0-9]|$)`
	productSeparator  = "-"
	discoveryRule     = "target"
	discoveryHistoric = "previous"
	discoveryShort    = 12
	ambiguousAPK      = "apk"
	androidMarker     = "android"
	androidABI        = "-v8a"
)

var ignoreDownload = regexp.MustCompile(unsafeMarker)

type ProfileReview struct {
	ID       string   `json:"id"`
	Release  string   `json:"release_id"`
	Tag      string   `json:"tag"`
	Group    string   `json:"group"`
	TargetID string   `json:"target_id"`
	HitIDs   []string `json:"hit_ids,omitempty"`
	Target   []string `json:"target"`
	Hits     []string `json:"hits"`
	Extra    []string `json:"extra"`
	Missing  []string `json:"missing"`
}
type downloadTarget struct{ product, os, arch, format, build string }

func targetFor(a github.Asset, tag string) (downloadTarget, bool) {
	f := assetmatch.ParseFeatures(a.Name, tag)
	k := downloadTarget{strings.Join(f.Keywords, productSeparator), f.OS, f.Arch, f.Format, f.Build}
	if f.Format == ambiguousAPK && !strings.Contains(strings.ToLower(a.Name), androidMarker) && !strings.Contains(a.Name, androidABI) {
		return k, false
	}
	return k, a.Size > zero && f.OS != empty && k.product != empty && slices.Contains(strings.Fields(installerFormats), f.Format) && !ignoreDownload.MatchString(a.Name)
}
func (k downloadTarget) id() string {
	return strings.Trim(strings.Join([]string{k.product, k.os, k.arch, k.format, k.build}, productSeparator), productSeparator)
}
func reviewTarget(p Profile, r github.Release, target github.Asset) (ProfileReview, bool) {
	group, rules := p.SelectGroup(r.Tag, r.Prerelease)
	res, preview, e := MatchProfile(p.ID, group, rules, r, true)
	row := ProfileReview{ID: p.ID, Release: digits(r.ID), Tag: r.Tag, Group: group, Hits: []string{}, Extra: []string{}, Missing: []string{}, TargetID: digits(target.ID), Target: []string{target.Name}}
	matched := false
	for _, m := range preview.Matches {
		if len(m.Rules)+len(m.Conflicts) == zero {
			continue
		}
		row.Hits = append(row.Hits, m.Asset.Name)
		row.HitIDs = append(row.HitIDs, digits(m.Asset.ID))
		if m.Asset.ID != target.ID {
			row.Extra = append(row.Extra, m.Asset.Name)
		} else {
			matched = true
		}
	}
	if !matched {
		row.Missing = append(row.Missing, target.Name)
	}
	return row, e == nil && res.Status == Matched && matched && len(row.Extra) == zero && res.Count == one
}
func specificRule(k downloadTarget, r github.Release, a github.Asset) assetmatch.Rule {
	f := assetmatch.ParseFeatures(a.Name, r.Tag)
	return assetmatch.Rule{ID: discoveryRule, Enabled: true, Policy: assetmatch.Unique, Extension: k.format, Conditions: f.Conditions, Include: f.Keywords}
}
func prove(p Profile, versions []github.Release, targets []github.Asset) ([]ProfileReview, bool) {
	rows := []ProfileReview{}
	ok := p.valid() && p.validateGroups() == nil
	for i, v := range versions {
		row, pass := reviewTarget(p, v, targets[i])
		rows = append(rows, row)
		ok = ok && pass
	}
	return rows, ok
}
func inferTarget(s Samples, k downloadTarget, targets []github.Asset) (Profile, []ProfileReview, bool) {
	latest := s.Releases[zero]
	p := Profile{ID: k.id(), Name: k.id(), Product: k.product, Build: k.build, OS: Platform(k.os), Arch: Architecture(k.arch)}
	if p.Arch == empty {
		p.Arch = AnyArch
	}
	if !p.valid() {
		p.Arch = OtherArch
	}
	if !p.valid() {
		p.OS = OtherOS
	}
	if len(p.ID) > MaxText {
		p.ID = hash(p.ID)[:discoveryShort]
	}
	// Prefer an exact versioned filename when inference would lose product scope.
	first := specificRule(k, latest, targets[zero])
	p.Rules = []assetmatch.Rule{first}
	if suggestion, e := s.Suggest(zero, map[int64]bool{targets[zero].ID: true}); e == nil {
		for i := range suggestion.Rules {
			rule := &suggestion.Rules[i]
			rule.Policy = assetmatch.Unique
			rule.OS, rule.Arch, rule.Build = k.os, k.arch, k.build
			rule.Extension = k.format
			rule.Include = slices.Clone(first.Include)
			rule.AnyKeyword = false
			if rule.Pattern == empty {
				rule.Pattern = first.Pattern
			}
		}
		q := p
		q.Rules = suggestion.Rules
		if rows, ok := prove(q, s.Releases, targets); ok {
			return q, rows, true
		}
	}
	rows, ok := prove(p, s.Releases, targets)
	if ok {
		return p, rows, true
	}
	// Only propose a split if both sides actually have samples and replay exactly.
	for i := one; i < len(targets); i++ {
		edge := semver.Canonical(github.ComparableTag(s.Releases[i-one].Tag))
		if edge == empty || semver.Prerelease(edge) != empty || semver.Compare(github.ComparableTag(s.Releases[i].Tag), edge) >= zero {
			continue
		}
		q := p
		q.Groups = []Group{{ID: discoveryHistoric, Selector: Selector{Max: strings.TrimPrefix(edge, semverPrefix)}, Rules: []assetmatch.Rule{specificRule(k, s.Releases[i], targets[i])}}}
		if proof, pass := prove(q, s.Releases, targets); pass && proof[i].Group == discoveryHistoric && proof[i-one].Group == DefaultGroup {
			return q, proof, true
		}
	}
	return p, rows, false
}
func (d *DiscoveryRow) profiles(samples Samples, selection []string) []Profile {
	var profiles []Profile
	byRelease := make([]map[downloadTarget][]github.Asset, len(samples.Releases))
	for i, r := range samples.Releases {
		byRelease[i] = map[downloadTarget][]github.Asset{}
		for _, a := range r.Assets {
			k, ok := targetFor(a, r.Tag)
			if !ok {
				if i == zero {
					d.Skipped = append(d.Skipped, a.Name)
				}
				continue
			}
			byRelease[i][k] = append(byRelease[i][k], a)
		}
	}
	var keys []downloadTarget
	for k := range byRelease[zero] {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b downloadTarget) int { return strings.Compare(a.id(), b.id()) })
	for _, k := range keys {
		current := byRelease[zero][k]
		if selection != nil && !slices.ContainsFunc(current, func(a github.Asset) bool { return slices.Contains(selection, digits(a.ID)) }) {
			continue
		}
		var targets []github.Asset
		for _, groups := range byRelease {
			group := groups[k]
			if len(group) != one {
				break
			}
			targets = append(targets, group[zero])
		}
		if len(targets) != len(samples.Releases) {
			for i, r := range samples.Releases {
				matches := byRelease[i][k]
				if len(matches) == one {
					continue
				}
				row := ProfileReview{ID: k.id(), Release: digits(r.ID), Tag: r.Tag}
				for _, a := range matches {
					row.Hits = append(row.Hits, a.Name)
					row.HitIDs = append(row.HitIDs, digits(a.ID))
				}
				d.Reviews = append(d.Reviews, row)
			}
		}
		if len(targets) != len(samples.Releases) || len(profiles) >= MaxProfiles {
			d.Skipped = append(d.Skipped, k.id())
			continue
		}
		p, rows, ok := inferTarget(samples, k, targets)
		d.Reviews = append(d.Reviews, rows...)
		if ok {
			profiles = append(profiles, p)
		} else {
			d.Skipped = append(d.Skipped, k.id())
		}
	}
	return profiles
}
