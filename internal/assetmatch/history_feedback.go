package assetmatch

import (
	"cmp"
	"reflect"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	taggedVersionSlot  = "{{.Version}}"
	bareVersionSlot    = "{{trimV .Version}}"
	invalidHistory     = -1
	maxFeedbackPasses  = 2
	maxHistoryExamples = MaxRules * MaxWords
)

type HistoryCounts struct {
	Extra, Missing, Unavailable int
}

func (counts *HistoryCounts) add(h HistoricalMatch) {
	counts.Extra += len(h.Added)
	counts.Missing += len(h.Missing)
	counts.Unavailable += len(h.Unavailable)
}

type HistoryDelta struct {
	Plan                    PlanKind
	Before, After           HistoryCounts
	BeforeRules, AfterRules int
}

type evaluatedPlan struct {
	plan   RuleSet
	counts HistoryCounts
}

// Only distinct errors and alternate spellings need to enter the bounded
// candidate search. Every finalist is still tested against every full release.
type historyEvidence struct {
	examples []trainingAsset
	seen     map[string]bool
}

func (e *historyEvidence) record(a github.Asset, tag string, positive bool) {
	if len(e.examples) >= maxHistoryExamples {
		return
	}
	f := ParseFeatures(a.Name, tag)
	if e.seen[f.Pattern] {
		return
	}
	e.seen[f.Pattern] = true
	e.examples = append(e.examples, trainingAsset{name: strings.ToLower(a.Name), features: f, positive: positive})
}

func (e *historyEvidence) evaluate(p RuleSet, frames []historyFrame) (evaluatedPlan, error) {
	var counts HistoryCounts
	p.HistoryChanges = firstValue
	for _, frame := range frames {
		h, err := frame.validate(p.Rules)
		if err != nil {
			return evaluatedPlan{}, err
		}
		if h.Overflow || !h.Complete {
			return evaluatedPlan{}, ErrInvalidRule
		}
		counts.add(h)
		if h.Changed() {
			p.HistoryChanges++
		}
		for _, a := range frame.release.Assets {
			if h.Added[a] || h.Renamed[a] {
				e.record(a, frame.release.Tag, h.Renamed[a])
			}
		}
		for _, a := range h.Missing {
			e.record(a, frame.release.Tag, true)
		}
	}
	p.TemplateChanges = counts.Extra + counts.Missing
	return evaluatedPlan{p, counts}, nil
}

// Preserve the user's format groups when a distinguishing word is enough.
// Clone the keyword lists so the previous proposal remains editable.
func refineExclusions(p RuleSet, selected []github.Asset, evidence []trainingAsset) RuleSet {
	p.Rules = slices.Clone(p.Rules)
	for i, r := range p.Rules {
		for _, s := range evidence {
			if s.positive || len(r.Exclude) >= MaxWords {
				continue
			}
			if reason, _ := r.mismatch(s.name, s.features); reason != emptyString {
				continue
			}
			for _, word := range append([]string{s.features.Build}, s.features.Keywords...) {
				if word == emptyString || slices.ContainsFunc(selected, func(a github.Asset) bool { return strings.Contains(strings.ToLower(a.Name), word) }) ||
					slices.ContainsFunc(evidence, func(a trainingAsset) bool { return a.positive && strings.Contains(a.name, word) }) {
					continue
				}
				r.Exclude = append(slices.Clone(r.Exclude), word)
				p.Cost += excludeCost
				break
			}
		}
		p.Rules[i] = r
	}
	return p
}

// OptimizeHistory uses the visible proposals as the baseline, including on
// repeated clicks. Results are never persisted here.
func OptimizeHistory(r github.Release, selected []github.Asset, history []github.Release, previous []RuleSet) ([]RuleSet, []HistoryDelta, error) {
	ordered, wanted := selection(r, selected)
	if wanted == nil || len(ordered) == firstValue || len(previous) == firstValue || len(history) == firstValue {
		return nil, nil, ErrInvalidRule
	}
	frames := make([]historyFrame, len(history))
	for i, row := range history {
		frames[i] = alignHistory(r.Tag, ordered, row)
	}
	evidence := historyEvidence{seen: make(map[string]bool)}
	var pool []evaluatedPlan
	add := func(p RuleSet) error {
		c := Compare(r, ordered, p.Rules, true)
		if c == nil || c.Extra != firstValue || c.Missing != firstValue || c.Match != len(ordered) || p.Diagnostic != emptyString {
			return ErrInvalidRule
		}
		p.Match, p.Extra, p.Missing = c.Match, c.Extra, c.Missing
		scored, err := evidence.evaluate(p, frames)
		if err != nil {
			return err
		}
		pool = append(pool, scored)
		return nil
	}
	for _, p := range previous {
		if err := add(p); err != nil {
			return nil, nil, err
		}
	}
	before := slices.Clone(pool)
	for pass := firstValue; pass < maxFeedbackPasses; pass++ {
		n := len(evidence.examples)
		if n == firstValue || !slices.ContainsFunc(before, func(p evaluatedPlan) bool { return p.plan.TemplateChanges > firstValue }) {
			break
		}
		proposals := inferCurrent(r, ordered, evidence.examples)
		for _, old := range before {
			proposals = append(proposals, refineExclusions(old.plan, ordered, evidence.examples))
		}
		for _, p := range proposals {
			if p.Diagnostic != emptyString || slices.ContainsFunc(pool, func(other evaluatedPlan) bool { return reflect.DeepEqual(p.Rules, other.plan.Rules) }) {
				continue
			}
			if err := add(p); err != nil {
				continue
			}
		}
		if n == len(evidence.examples) {
			break
		}
	}
	plans, deltas := selectHistoryPlans(pool, before)
	return plans, deltas, nil
}

func selectHistoryPlans(pool, before []evaluatedPlan) ([]RuleSet, []HistoryDelta) {
	// Don't exchange an extra download for an omission or vice versa.
	eligible := slices.DeleteFunc(slices.Clone(pool), func(p evaluatedPlan) bool {
		return slices.ContainsFunc(before, func(old evaluatedPlan) bool {
			return p.counts.Extra > old.counts.Extra || p.counts.Missing > old.counts.Missing
		})
	})
	if len(eligible) == firstValue {
		// Incomparable baselines: keep the original pair instead of replacing
		// one by a proposal that regresses a different error category.
		var plans []RuleSet
		var deltas []HistoryDelta
		for _, old := range before {
			plans = append(plans, old.plan)
			deltas = append(deltas, historyDelta(old, old))
		}
		return plans, deltas
	}
	smart := slices.MinFunc(eligible, func(a, b evaluatedPlan) int {
		if a.plan.TemplateChanges != b.plan.TemplateChanges {
			return cmp.Compare(a.plan.TemplateChanges, b.plan.TemplateChanges)
		}
		if a.plan.ID != b.plan.ID {
			if a.plan.ID == SmartMerge {
				return -singleValue
			}
			return singleValue
		}
		return better(a.plan, b.plan)
	})
	fewest := slices.MinFunc(eligible, func(a, b evaluatedPlan) int { return better(a.plan, b.plan) })
	smart.plan.ID = SmartMerge
	plans := []RuleSet{smart.plan}
	if fewest.plan.TemplateChanges == smart.plan.TemplateChanges && len(fewest.plan.Rules) < len(smart.plan.Rules) {
		fewest.plan.ID = FewestRules
		plans = append(plans, fewest.plan)
	} else {
		fewest = smart
	}
	var deltas []HistoryDelta
	for _, old := range before {
		now := smart
		if old.plan.ID == FewestRules {
			now = fewest
		}
		deltas = append(deltas, historyDelta(old, now))
	}
	return plans, deltas
}

func historyDelta(old, now evaluatedPlan) HistoryDelta {
	return HistoryDelta{Plan: old.plan.ID, Before: old.counts, After: now.counts, BeforeRules: len(old.plan.Rules), AfterRules: len(now.plan.Rules)}
}
