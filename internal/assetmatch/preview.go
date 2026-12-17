package assetmatch

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/github"
)

type Candidate struct {
	Asset     github.Asset
	Rules     []string
	Conflicts []string
}

type Preview struct {
	Matches   []Candidate
	Unmatched []string
	Count     int
	Bytes     int64
	Complete  bool
	Overflow  bool
}

func Extension(name string) string {
	name = strings.ToLower(name)
	return strings.TrimPrefix(name[len(noExtension(name)):], formatDot)
}

// Mismatch returns the first failed condition of a normalized rule.
func (r Rule) Mismatch(name string) (MismatchKind, string) { return r.MismatchAt(name, emptyString) }

func (r Rule) MismatchAt(name, tag string) (MismatchKind, string) {
	return r.mismatch(strings.ToLower(name), ParseFeatures(name, tag))
}

func (r Rule) mismatch(name string, f Features) (MismatchKind, string) {
	if r.Extension != emptyString {
		actual := Extension(name)
		matches := func(ext string) bool {
			return actual == ext || strings.Contains(ext, formatDot) && strings.HasSuffix(name, formatDot+ext)
		}
		if !matches(r.Extension) && !slices.ContainsFunc(r.OtherExtensions, matches) {
			if len(r.OtherExtensions) == emptyCount {
				return MismatchFormat, r.Extension
			}
			return MismatchFormat, r.Extension + dimensionSeparator + strings.Join(r.OtherExtensions, dimensionSeparator)
		}
	}
	if k, w := r.dimensionMismatch(OperatingSystem, f.OS); k != emptyString {
		return k, w
	}
	if k, w := r.dimensionMismatch(Architecture, f.Arch); k != emptyString {
		return k, w
	}
	if k, w := r.dimensionMismatch(BuildType, f.Build); k != emptyString {
		return k, w
	}
	if r.Pattern != emptyString && r.Pattern != f.Pattern {
		return MismatchPattern, r.Pattern
	}
	if r.AnyKeyword && len(r.Include) > emptyCount {
		if !slices.ContainsFunc(r.Include, func(w string) bool { return strings.Contains(name, w) }) {
			return MismatchAny, strings.Join(r.Include, dimensionSeparator)
		}
	} else {
		for _, w := range r.Include {
			if !strings.Contains(name, w) {
				return MismatchInclude, w
			}
		}
	}
	for _, w := range r.Exclude {
		if strings.Contains(name, w) {
			return MismatchExclude, w
		}
	}
	return emptyString, emptyString
}

func (r Rule) matches(name string) bool {
	condition, _ := r.Mismatch(name)
	return condition == emptyString
}

// MatchSubscription never uses device ranking. A partial snapshot can explain
// candidate names, but cannot establish a unique match or authorize dispatch.
func MatchSubscription(release github.Release, rules []Rule, complete bool) (Preview, error) {
	normalized, err := NormalizeRules(rules)
	if err != nil {
		return Preview{}, err
	}
	p := Preview{Complete: complete}
	seen := map[int64]github.Asset{}
	var candidates []Candidate
	for _, a := range release.Assets {
		if a.ID <= unsetID || a.Size < emptyBytes || a.Name == emptyString {
			p.Complete = false
		}
		if a.ID > unsetID {
			if prev, ok := seen[a.ID]; ok {
				if prev != a {
					p.Complete = false
				}
				continue
			}
			seen[a.ID] = a
		}
		candidates = append(candidates, Candidate{Asset: a})
	}
	features := make([]Features, len(candidates))
	if slices.ContainsFunc(normalized, func(r Rule) bool { return r.Enabled && r.Conditions != (Conditions{}) }) {
		for i, c := range candidates {
			features[i] = ParseFeatures(c.Asset.Name, release.Tag)
		}
	}
	for _, r := range normalized {
		if !r.Enabled {
			continue
		}
		var hits []int
		for i, c := range candidates {
			if k, _ := r.mismatch(strings.ToLower(c.Asset.Name), features[i]); k == emptyString {
				hits = append(hits, i)
			}
		}
		if len(hits) == emptyCount && p.Complete {
			p.Unmatched = append(p.Unmatched, r.ID)
		}
		for _, i := range hits {
			c := &candidates[i]
			if r.Policy == Unique && (len(hits) != singleItem || !p.Complete) {
				c.Conflicts = append(c.Conflicts, r.ID)
			} else {
				c.Rules = append(c.Rules, r.ID)
			}
		}
	}
	for _, c := range candidates {
		if len(c.Rules) > emptyCount {
			p.Count++
			if c.Asset.Size > math.MaxInt64-p.Bytes {
				p.Overflow = true
			} else if c.Asset.Size >= emptyBytes {
				p.Bytes += c.Asset.Size
			}
		} else if len(c.Conflicts) == emptyCount {
			continue
		}
		p.Matches = append(p.Matches, c)
	}
	slices.SortFunc(p.Matches, func(a, b Candidate) int {
		return cmp.Or(strings.Compare(a.Asset.Name, b.Asset.Name), cmp.Compare(a.Asset.ID, b.Asset.ID))
	})
	return p, nil
}

type MismatchKind string

const (
	MismatchAny     MismatchKind = "any"
	MismatchExclude MismatchKind = "exclude"
	MismatchFormat  MismatchKind = "format"
	MismatchInclude MismatchKind = "include"
	MismatchPattern MismatchKind = "pattern"
)

const (
	emptyBytes = 0
)
