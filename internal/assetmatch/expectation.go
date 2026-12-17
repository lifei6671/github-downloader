package assetmatch

import (
	"slices"

	"github.com/lifei6671/github-downloader/internal/github"
)

// Expectation is the user's reference selection, not download metadata.
// Store only names and the source tag so future version numbers can vary.
type Expectation struct {
	Tag   string   `json:"tag"`
	Names []string `json:"names"`
}

// SameCriteria excludes presentation, activation and the reference sample.
func (a Rule) SameCriteria(b Rule) bool {
	return a.Conditions == b.Conditions && slices.Equal(a.OtherOS, b.OtherOS) &&
		slices.Equal(a.OtherArch, b.OtherArch) && slices.Equal(a.OtherBuild, b.OtherBuild) &&
		a.Extension == b.Extension && slices.Equal(a.OtherExtensions, b.OtherExtensions) &&
		a.AnyKeyword == b.AnyKeyword && a.Policy == b.Policy &&
		slices.Equal(a.Include, b.Include) && slices.Equal(a.Exclude, b.Exclude)
}

// Capture only rules without an existing reference. Renaming a rule, pausing
// it or changing the destination must not teach it a different selection.
func Capture(r github.Release, rules []Rule) ([]Rule, error) {
	if r.Tag == emptyString || len(r.Assets) == firstValue {
		return rules, nil
	}
	p, err := MatchSubscription(r, rules, true)
	if err != nil {
		return nil, err
	}
	if !p.Complete || p.Overflow {
		return rules, nil
	}
	names := make(map[string][]string)
	for _, hit := range p.Matches {
		for _, id := range hit.Rules {
			names[id] = append(names[id], hit.Asset.Name)
		}
	}
	out := slices.Clone(rules)
	for i, rule := range out {
		if rule.Expected == nil && len(names[rule.ID]) > firstValue {
			out[i].Expected = &Expectation{Tag: r.Tag, Names: names[rule.ID]}
		}
	}
	return out, nil
}

// Deviations compares the union of enabled selections before task deduplication.
// A file can move between rules. A legacy or manual rule with no reference
// still explicitly permits its own matches.
func Deviations(r github.Release, rules []Rule, p Preview) (unexpected map[int64]bool, missing bool) {
	groups := make(map[string]map[string]bool)
	unrestricted := make(map[string]bool)
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		b := rule.Expected
		if b == nil {
			unrestricted[rule.ID] = true
			continue
		}
		if groups[b.Tag] == nil {
			groups[b.Tag] = make(map[string]bool)
		}
		for _, name := range b.Names {
			groups[b.Tag][name] = true
		}
	}
	if len(groups) == firstValue {
		return nil, false
	}
	expected := make(map[github.Asset]bool)
	for tag, names := range groups {
		var selected []github.Asset
		for name := range names {
			selected = append(selected, github.Asset{Name: name})
		}
		frame := alignHistory(tag, selected, r)
		for a := range frame.expected {
			expected[a] = true
		}
		missing = missing || len(frame.unavailable) > firstValue
	}
	unexpected = make(map[int64]bool)
	for _, hit := range p.Matches {
		if len(hit.Rules) == firstValue {
			continue
		}
		if !expected[hit.Asset] && !slices.ContainsFunc(hit.Rules, func(id string) bool { return unrestricted[id] }) {
			unexpected[hit.Asset.ID] = true
		}
		delete(expected, hit.Asset)
	}
	return unexpected, missing || len(expected) > firstValue
}
