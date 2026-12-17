package assetmatch

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/github"
)

const maxCandidates = 2048

type RuleSet struct {
	ID                                    PlanKind
	Rules                                 []Rule
	Match, Missing, Extra                 int
	Cost, HistoryChanges, TemplateChanges int
	Diagnostic                            InferenceDiagnostic
}

type trainingAsset struct {
	name     string
	features Features
	positive bool
}
type hypothesis struct {
	rule               Rule
	positive, negative []int
	cost               int
}

// One shared predicate is used by inference and MatchSubscription. Cache the
// parsed features across hypotheses, never across releases.
func candidates(samples []trainingAsset, selected []github.Asset, tag string) []hypothesis {
	var pool []hypothesis
	type candidateKey struct {
		Conditions
		format, other, include, exclude, os, arch, build string
	}
	seen := map[candidateKey]bool{}
	// A single architecture-specific example gives weak evidence for
	// subscribing to every CPU in future releases.
	singleArch := len(selected) == singleItem && ParseFeatures(selected[firstIndex].Name, tag).Arch != emptyString
	add := func(rule Rule, cost int) {
		if len(pool) >= maxCandidates {
			return
		}
		rule.Enabled, rule.Policy, rule.ID = true, All, candidateID
		key := candidateKey{rule.Conditions, rule.Extension, strings.Join(rule.OtherExtensions, comma), strings.Join(rule.Include, comma), strings.Join(rule.Exclude, comma), strings.Join(rule.OtherOS, dimensionSeparator), strings.Join(rule.OtherArch, dimensionSeparator), strings.Join(rule.OtherBuild, dimensionSeparator)}
		if singleArch && rule.Conditions == (Conditions{}) {
			cost += genericRulePenalty
		}
		cost += len(rule.OtherExtensions)
		if seen[key] {
			return
		}
		seen[key] = true
		norm, err := NormalizeRules([]Rule{rule})
		if err != nil {
			return
		}
		h := hypothesis{rule: norm[firstIndex], cost: cost}
		for i, s := range samples {
			if k, _ := h.rule.mismatch(s.name, s.features); k != emptyString {
				continue
			}
			if s.positive {
				h.positive = append(h.positive, i)
			} else {
				h.negative = append(h.negative, i)
			}
		}
		if len(h.positive) > emptyCount {
			pool = append(pool, h)
		}
	}
	// The suffix union is useful across platforms. Keep the product prefix
	// before the version when that avoids e.g. an unrelated helper.exe.
	var formats []string
	var prefix string
	var avoid []string
	for _, s := range samples {
		f := s.features
		if !s.positive {
			for _, w := range append([]string{f.Build}, f.Keywords...) {
				if w != emptyString && len(avoid) < maxExclusions && !slices.Contains(avoid, w) {
					avoid = append(avoid, w)
				}
			}
			continue
		}
		if f.Format != emptyString && !slices.Contains(formats, f.Format) {
			formats = append(formats, f.Format)
		}
		if f.Version != emptyString && prefix == emptyString {
			prefix, _, _ = strings.Cut(f.Pattern, versionMarker)
			if strings.ContainsAny(prefix, keywordDelimiters) || strings.Trim(prefix, prefixTrimChars) == emptyString {
				prefix = emptyString
			}
		}
	}
	var union Rule
	if len(formats) > emptyCount && len(formats) <= MaxWords {
		union = Rule{Extension: formats[firstIndex], OtherExtensions: formats[secondIndex:]}
		add(union, baseRuleCost)
		if prefix != emptyString {
			product := union
			product.Include = []string{prefix}
			add(product, productCost)
		}
	}
	addDimensionUnions(samples, union, add)
	// Enumerate at most 2^3 structural combinations for each positive,
	// then bounded keyword refinements and a version-free template.
	for _, s := range samples {
		if !s.positive || len(pool) >= maxCandidates {
			continue
		}
		f := s.features
		exact := Rule{Extension: f.Format, Conditions: Conditions{Pattern: f.Pattern}}
		add(exact, patternCost)
		for mask := noDimensions; mask < dimensionMaskLimit; mask++ {
			r := Rule{Extension: f.Format}
			cost := baseRuleCost
			if mask&archMask != noDimensions {
				if f.Arch == emptyString {
					continue
				}
				r.Arch = f.Arch
				cost += dimensionCost
			}
			if mask&osMask != noDimensions {
				if f.OS == emptyString {
					continue
				}
				r.OS = f.OS
				cost += dimensionCost
			}
			if mask&buildMask != noDimensions {
				if f.Build == emptyString {
					continue
				}
				r.Build = f.Build
				cost += dimensionCost
			}
			add(r, cost)
			if len(union.OtherExtensions) > emptyCount && mask != noDimensions {
				combined := union
				combined.Conditions = r.Conditions
				add(combined, cost)
			}
			for _, w := range f.Keywords {
				with := r
				with.Include = []string{w}
				add(with, cost+includeCost)
			}
			for _, w := range avoid {
				if strings.Contains(s.name, w) {
					continue
				}
				without := r
				without.Exclude = []string{w}
				add(without, cost+excludeCost)
			}
		}
		if len(f.Keywords) > singleItem {
			add(Rule{Extension: f.Format, Include: f.Keywords}, baseRuleCost+len(f.Keywords)*includeCost)
		}
	}
	// Literal suggestions remain alternatives when e.g. two uploads use
	// different spellings of the same architecture in the same release.
	for _, r := range SuggestRules(selected, tag) {
		add(r, suggestedRuleCost+includeCost*len(r.Include)+excludeCost*len(r.Exclude))
	}
	return pool
}

func uncovered(indices []int, seen []int) int {
	n := firstIndex
	for _, i := range indices {
		if seen[i] == emptyCount {
			n++
		}
	}
	return n
}

// Weighted greedy set cover. Prefer clean candidates, then minimize new
// false positives. Compare gain/cost by cross multiplication for stable ties.
func cover(pool []hypothesis, n, goal, base int, strict bool) []hypothesis {
	hits := make([]int, n)
	var chosen []hypothesis
	for goal > emptyCount && len(chosen) < MaxRules {
		best, gain, extra, weight := missingIndex, emptyCount, n+indexStep, baseRuleCost
		for i, h := range pool {
			if strict && len(h.negative) > emptyCount {
				continue
			}
			g := uncovered(h.positive, hits)
			if g == emptyCount {
				continue
			}
			e := uncovered(h.negative, hits)
			w := base + h.cost
			if e < extra || (e == extra && g*weight > gain*w) {
				best, gain, extra, weight = i, g, e, w
			}
		}
		if best < firstIndex {
			break
		}
		h := pool[best]
		chosen = append(chosen, h)
		goal -= gain
		for _, i := range h.positive {
			hits[i]++
		}
		for _, i := range h.negative {
			hits[i]++
		}
	}
	// Remove earlier choices that later rules made redundant.
	for j := len(chosen) - lastIndexOffset; j >= firstIndex; j-- {
		h := chosen[j]
		if !slices.ContainsFunc(h.positive, func(i int) bool { return hits[i] == singleValue }) {
			for _, i := range h.positive {
				hits[i]--
			}
			chosen = slices.Delete(chosen, j, j+indexStep)
		}
	}
	return chosen
}

func better(a, b RuleSet) int {
	return cmp.Or(cmp.Compare(a.Missing, b.Missing), cmp.Compare(a.Extra, b.Extra),
		cmp.Compare(a.TemplateChanges, b.TemplateChanges), cmp.Compare(len(a.Rules), len(b.Rules)), cmp.Compare(a.Cost, b.Cost))
}

// InferRules requires the original release, never a filtered list of rows.
// IDs are local to a suggestion. Editors assign persistent IDs on acceptance.
func InferRules(r github.Release, selected []github.Asset, history []github.Release) []RuleSet {
	plans := inferCurrent(r, selected, nil)
	if len(history) == firstValue || len(plans) == firstValue || plans[firstValue].Diagnostic != emptyString {
		return plans
	}
	optimized, _, err := OptimizeHistory(r, selected, history, plans)
	if err != nil {
		return plans
	}
	return optimized
}

func inferCurrent(r github.Release, selected []github.Asset, evidence []trainingAsset) []RuleSet {
	ordered, wanted := selection(r, selected)
	if len(selected) == emptyCount {
		return nil
	}
	fallback := func(reason InferenceDiagnostic) []RuleSet {
		return []RuleSet{{ID: SmartMerge, Rules: []Rule{{ID: firstCandidateID, Enabled: true, Policy: All}}, Missing: len(selected), Diagnostic: reason}}
	}
	if wanted == nil {
		return fallback(diagnosticSelection)
	}
	samples := make([]trainingAsset, emptyCount, len(r.Assets))
	for _, a := range r.Assets {
		samples = append(samples, trainingAsset{strings.ToLower(a.Name), ParseFeatures(a.Name, r.Tag), wanted[a]})
	}
	goal := len(ordered)
	for _, s := range evidence {
		if s.positive {
			goal++
		}
	}
	samples = append(samples, evidence...)
	pool := candidates(samples, ordered, r.Tag)
	// Never create a rule solely to download a historical filename.
	historyOnly := func(h hypothesis) bool {
		return len(h.positive) == firstValue || h.positive[firstValue] >= len(r.Assets)
	}
	pool = slices.DeleteFunc(pool, historyOnly)
	conflicting := false
	positives := map[string]bool{}
	for _, s := range samples {
		if s.positive {
			positives[s.name] = true
		}
	}
	for _, s := range samples {
		if !s.positive && positives[s.name] {
			conflicting = true
			break
		}
	}
	var plans []RuleSet
	consider := func(chosen []hypothesis) {
		if len(chosen) == emptyCount {
			return
		}
		var p RuleSet
		for i, h := range chosen {
			rule := h.rule
			rule.ID = fmt.Sprintf(candidateIDFormat, i+indexStep)
			p.Rules = append(p.Rules, rule)
			p.Cost += h.cost
		}
		for _, other := range plans {
			if reflect.DeepEqual(other.Rules, p.Rules) {
				return
			}
		}
		c := Compare(r, ordered, p.Rules, true)
		if c == nil {
			return
		}
		p.Match, p.Missing, p.Extra = c.Match, c.Missing, c.Extra
		for _, s := range evidence {
			hit := slices.ContainsFunc(chosen, func(h hypothesis) bool {
				why, _ := h.rule.mismatch(s.name, s.features)
				return why == emptyString
			})
			if hit != s.positive {
				p.TemplateChanges++
			}
		}
		switch {
		case c.Missing > emptyCount && len(chosen) == MaxRules:
			p.Diagnostic = diagnosticLimit
		case c.Missing > emptyCount:
			p.Diagnostic = diagnosticIncomplete
		case c.Extra > emptyCount && conflicting:
			p.Diagnostic = diagnosticIdentical
		case c.Extra > emptyCount:
			p.Diagnostic = diagnosticOverlap
		}
		plans = append(plans, p)
	}
	consider(cover(pool, len(samples), goal, strictCoverCost, true))
	consider(cover(pool, len(samples), goal, fallbackCoverCost, false))
	for i, h := range pool {
		if len(h.positive) == goal && len(h.negative) == firstValue {
			if len(plans) == firstValue || len(plans[firstValue].Rules) > singleValue || h.cost <= plans[firstValue].Cost {
				consider(pool[i : i+singleValue])
			}
		}
	}
	if len(plans) == firstValue {
		return fallback(diagnosticIncomplete)
	}
	smart := slices.MinFunc(plans, better)
	smart.ID = SmartMerge
	if goal < minUnionSize || smart.Diagnostic == emptyString && len(smart.Rules) == singleValue && smart.TemplateChanges == firstValue {
		return []RuleSet{smart}
	}

	// Retain a concise structural cover in the recommended plan: canonical
	// OS and CPU conditions survive changes such as amd64 -> x86_64.
	structural := smart.Diagnostic == emptyString && !slices.ContainsFunc(smart.Rules, func(r Rule) bool {
		return r.Pattern != emptyString || len(r.Include)+len(r.Exclude) > firstValue
	})
	extend := func(unions []hypothesis) RuleSet {
		unions = slices.DeleteFunc(unions, historyOnly)
		if len(unions) == firstValue {
			return slices.MinFunc(plans, better)
		}
		pool = append(pool, unions...)
		// A cheaper partial match can otherwise win the first greedy step
		// even when a single keyword union covers the whole selection.
		for _, h := range unions {
			if len(h.positive) == goal {
				consider([]hypothesis{h})
			}
		}
		consider(cover(pool, len(samples), goal, strictCoverCost, true))
		return slices.MinFunc(plans, better)
	}
	grouped, compact := keywordCovers(samples)
	best := extend(grouped)
	if (!structural || best.TemplateChanges < smart.TemplateChanges) && best.Diagnostic == emptyString && (smart.Diagnostic != emptyString ||
		best.TemplateChanges <= smart.TemplateChanges) {
		smart = best
		smart.ID = SmartMerge
	}
	best = extend(compact)
	if best.Diagnostic == emptyString {
		if smart.Diagnostic != emptyString || best.TemplateChanges < smart.TemplateChanges {
			best.ID = SmartMerge
			return []RuleSet{best}
		}
		if best.TemplateChanges == smart.TemplateChanges && len(best.Rules) < len(smart.Rules) {
			best.ID = FewestRules
			return []RuleSet{smart, best}
		}
	}
	return []RuleSet{smart}
}

type InferenceDiagnostic string

const (
	diagnosticIdentical  InferenceDiagnostic = "identical"
	diagnosticIncomplete InferenceDiagnostic = "incomplete"
	diagnosticLimit      InferenceDiagnostic = "limit"
	diagnosticOverlap    InferenceDiagnostic = "overlap"
	diagnosticSelection  InferenceDiagnostic = "selection"
)

const (
	archMask           = 1
	buildMask          = 4
	candidateID        = "candidate"
	candidateIDFormat  = "candidate-%d"
	comma              = ","
	dimensionMaskLimit = 8
	firstCandidateID   = "candidate-1"
	genericRulePenalty = 3
	maxExclusions      = 8
	noDimensions       = 0
	osMask             = 2
	patternCost        = 18
	prefixTrimChars    = ". _-"
	productCost        = 4
	suggestedRuleCost  = 5
)
