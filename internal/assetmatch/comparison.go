package assetmatch

import (
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/github"
)

type Comparison struct {
	Sources               map[github.Asset][]string
	Match, Extra, Missing int
	Bytes                 int64
}

// selection preserves release order and does not depend on UI filters.
func selection(r github.Release, selected []github.Asset) ([]github.Asset, map[github.Asset]bool) {
	wanted := make(map[github.Asset]bool, len(selected))
	for _, a := range selected {
		wanted[a] = true
	}
	var ordered []github.Asset
	for _, a := range r.Assets {
		if wanted[a] {
			ordered = append(ordered, a)
			delete(wanted, a)
		}
	}
	if len(wanted) != emptyCount {
		return nil, nil
	}
	for _, a := range ordered {
		wanted[a] = true
	}
	return ordered, wanted
}

func Compare(r github.Release, selected []github.Asset, rules []Rule, complete bool) *Comparison {
	ordered, wanted := selection(r, selected)
	if wanted == nil {
		return nil
	}
	p, err := MatchSubscription(r, rules, complete)
	if err != nil || p.Overflow {
		return nil
	}
	c := &Comparison{Sources: map[github.Asset][]string{}, Missing: len(ordered), Bytes: p.Bytes}
	for _, h := range p.Matches {
		if len(h.Rules) == emptyCount {
			continue
		}

		c.Sources[h.Asset] = h.Rules
		if wanted[h.Asset] {
			c.Match++
			c.Missing--
		} else {
			c.Extra++
		}
	}
	return c
}

type HistoricalMatch struct {
	Preview
	Delta, TemplateChanges int
	Added, Renamed         map[github.Asset]bool
	Missing, Unavailable   []github.Asset
}

func (h HistoricalMatch) Changed() bool {
	return h.TemplateChanges > firstValue || len(h.Unavailable)+len(h.Renamed) > firstValue
}

// Establish expected files from the entire release before evaluating any
// rules. Prefer literal patterns and accept only one-to-one alias changes.
type historyFrame struct {
	release           github.Release
	expected, renamed map[github.Asset]bool
	unavailable       []github.Asset
}

type historyIdentity struct{ template, os, arch, build, format string }

func historyKey(f Features) historyIdentity {
	return historyIdentity{strings.ReplaceAll(f.Template, bareVersionSlot, taggedVersionSlot), f.OS, f.Arch, f.Build, f.Format}
}

func alignHistory(tag string, selected []github.Asset, release github.Release) historyFrame {
	frame := historyFrame{release: release, expected: make(map[github.Asset]bool), renamed: make(map[github.Asset]bool)}
	byPattern := make(map[string][]github.Asset)
	aliases := make(map[historyIdentity][]github.Asset)
	for _, a := range release.Assets {
		f := ParseFeatures(a.Name, release.Tag)
		byPattern[f.Pattern] = append(byPattern[f.Pattern], a)
		key := historyKey(f)
		aliases[key] = append(aliases[key], a)
	}
	var unmatched []github.Asset
	keys := make(map[github.Asset]historyIdentity)
	counts := make(map[historyIdentity]int)
	for _, a := range selected {
		f := ParseFeatures(a.Name, tag)
		files := byPattern[f.Pattern]
		if len(files) > firstValue {
			frame.expected[files[firstValue]] = true
			byPattern[f.Pattern] = files[singleValue:]
			continue
		}
		unmatched = append(unmatched, a)
		keys[a] = historyKey(f)
		counts[keys[a]]++
	}
	for _, a := range unmatched {
		key := keys[a]
		files := aliases[key]
		if counts[key] == singleValue && len(files) == singleValue && !frame.expected[files[firstValue]] {
			frame.expected[files[firstValue]] = true
			frame.renamed[files[firstValue]] = true
		} else {
			frame.unavailable = append(frame.unavailable, a)
		}
	}
	return frame
}

func ValidateHistory(tag string, selected []github.Asset, release github.Release, rules []Rule) (HistoricalMatch, error) {
	return alignHistory(tag, selected, release).validate(rules)
}

func (frame historyFrame) validate(rules []Rule) (HistoricalMatch, error) {
	p, err := MatchSubscription(frame.release, rules, true)
	if err != nil {
		return HistoricalMatch{}, err
	}
	h := HistoricalMatch{Preview: p, Delta: p.Count - len(frame.expected) - len(frame.unavailable), Added: make(map[github.Asset]bool), Renamed: frame.renamed, Unavailable: frame.unavailable}
	matched := make(map[github.Asset]bool)
	for _, hit := range p.Matches {
		if len(hit.Rules) == firstValue {
			continue
		}
		matched[hit.Asset] = true
		if !frame.expected[hit.Asset] {
			h.Added[hit.Asset] = true
		}
	}
	for _, a := range frame.release.Assets {
		if frame.expected[a] && !matched[a] {
			h.Missing = append(h.Missing, a)
		}
	}
	h.TemplateChanges = len(h.Added) + len(h.Missing)
	return h, nil
}

func HistoryChanges(tag string, selected []github.Asset, rows []github.Release, rules []Rule) int {
	changed, _ := HistorySummary(tag, selected, rows, rules)
	return changed
}

func HistorySummary(tag string, selected []github.Asset, rows []github.Release, rules []Rule) (int, HistoryCounts) {
	var changed int
	var counts HistoryCounts
	for _, r := range rows {
		h, err := ValidateHistory(tag, selected, r, rules)
		if err != nil || h.Overflow {
			return invalidHistory, HistoryCounts{}
		}
		counts.add(h)
		if h.Changed() {
			changed++
		}
	}
	return changed, counts
}

func countChanges(rows []github.Release, rule Rule, expected int) int {
	n := firstIndex
	for _, r := range rows {
		p, err := MatchSubscription(r, []Rule{rule}, true)
		if err != nil || p.Overflow {
			return missingIndex
		}
		if p.Count != expected {
			n++
		}
	}
	return n
}

// SuggestAdjustment only relaxes conditions when coverage remains exact
// and fewer sampled releases differ in count.
func SuggestAdjustment(r github.Release, selected []github.Asset, rows []github.Release, rule Rule) (Rule, []string) {
	if rule.AnyKeyword || len(rows) == emptyCount {
		return rule, nil
	}
	best := countChanges(rows, rule, len(selected))
	if best <= firstIndex {
		return rule, nil
	}
	adjusted := rule
	adjusted.Include = slices.DeleteFunc(slices.Clone(rule.Include), func(w string) bool {
		return slices.ContainsFunc(selected, func(a github.Asset) bool { return !strings.Contains(strings.ToLower(a.Name), strings.ToLower(w)) })
	})
	candidate := rule
	try := func(opt Rule) {
		c := Compare(r, selected, []Rule{opt}, true)
		if c == nil || c.Extra > emptyCount || c.Missing > emptyCount {
			return
		}
		if n := countChanges(rows, opt, len(selected)); n >= firstIndex && n < best {
			best = n
			candidate = opt
		}
	}
	try(adjusted)
	for i := range adjusted.Include {
		opt := adjusted
		opt.Include = slices.Delete(slices.Clone(adjusted.Include), i, i+indexStep)
		try(opt)
	}
	var removed []string
	for _, w := range rule.Include {
		if !slices.Contains(candidate.Include, w) {
			removed = append(removed, w)
		}
	}
	return candidate, removed
}
