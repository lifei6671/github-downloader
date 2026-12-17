package assetmatch

import (
	"slices"
	"strings"
	"unicode/utf8"
)

type PlanKind string

const (
	SmartMerge  PlanKind = "smart"
	FewestRules PlanKind = "fewest"

	versionMarker     = "{version}"
	formatDot         = "."
	keywordDelimiters = ",，"
	mergeCandidateID  = "merge"
	includeCost       = 3
	excludeCost       = 4
	strictCoverCost   = 32
	fallbackCoverCost = 2
)

// Generate two bounded sets of OR predicates. The first keeps formats
// independent. The second can bind a keyword to its extension to avoid
// the cross product of unrelated builds and formats.
func keywordCovers(samples []trainingAsset) (grouped, compact []hypothesis) {
	var formats []string
	byFormat := make(map[string][]int)
	var all []int
	for i, s := range samples {
		if !s.positive || s.features.Format == emptyString {
			continue
		}
		format := s.features.Format
		if byFormat[format] == nil {
			formats = append(formats, format)
		}
		byFormat[format] = append(byFormat[format], i)
		all = append(all, i)
	}
	collect := func(indices []int, dest *[]hypothesis) {
		for chunk := range slices.Chunk(indices, MaxWords) {
			if len(chunk) < minUnionSize {
				continue
			}
			if h, ok := keywordUnion(samples, chunk); ok {
				*dest = append(*dest, h)
			}
		}
	}
	for _, format := range formats {
		collect(byFormat[format], &grouped)
	}
	if len(formats) > singleValue {
		collect(all, &compact)
	}
	return grouped, compact
}

func keywordUnion(samples []trainingAsset, indices []int) (hypothesis, bool) {
	var formats []string
	for _, i := range indices {
		format := samples[i].features.Format
		if !slices.Contains(formats, format) {
			formats = append(formats, format)
		}
	}
	rule := Rule{ID: mergeCandidateID, Enabled: true, Policy: All, AnyKeyword: true,
		Extension: formats[firstValue], OtherExtensions: formats[singleValue:]}
	var negatives []int
	for i, s := range samples {
		if !s.positive {
			if why, _ := rule.mismatch(s.name, s.features); why == emptyString {
				negatives = append(negatives, i)
			}
		}
	}
	overlaps := func(word string) bool {
		return slices.ContainsFunc(negatives, func(i int) bool { return strings.Contains(samples[i].name, word) })
	}
	for _, i := range indices {
		f := samples[i].features
		extension := formatDot + f.Format
		stem := strings.TrimSuffix(f.Pattern, extension)
		before, after, found := strings.Cut(stem, versionMarker)
		word := strings.Trim(after, filenameSeparators)
		if !found || word == emptyString {
			word = strings.Trim(before, filenameSeparators)
		}
		if word != emptyString && strings.HasSuffix(stem, word) && overlaps(word) && !overlaps(word+extension) {
			word += extension
		}
		if word == emptyString || strings.ContainsAny(word, keywordDelimiters) || utf8.RuneCountInString(word) > MaxWordLength {
			return hypothesis{}, false
		}
		if !slices.Contains(rule.Include, word) {
			rule.Include = append(rule.Include, word)
		}
	}
	// e.g. arm64-v8a.apk may also select a legacy Android build. Only
	// exclude a token absent from every selected filename in this group.
	for _, i := range negatives {
		s := samples[i]
		if why, _ := rule.mismatch(s.name, s.features); why != emptyString {
			continue
		}
		word := distinguishingExclusion(s.features, samples, indices)
		if word == emptyString || len(rule.Exclude) >= MaxWords {
			return hypothesis{}, false
		}
		rule.Exclude = append(rule.Exclude, word)
	}
	normalized, err := NormalizeRules([]Rule{rule})
	if err != nil {
		return hypothesis{}, false
	}
	h := hypothesis{rule: normalized[firstValue], cost: len(formats) + includeCost*len(rule.Include) + excludeCost*len(rule.Exclude)}
	for i, s := range samples {
		if why, _ := h.rule.mismatch(s.name, s.features); why != emptyString {
			continue
		}
		if !s.positive {
			return hypothesis{}, false
		}
		h.positive = append(h.positive, i)
	}
	return h, !slices.ContainsFunc(indices, func(i int) bool { return !slices.Contains(h.positive, i) })
}

func distinguishingExclusion(f Features, samples []trainingAsset, indices []int) string {
	for _, word := range append([]string{f.Build}, f.Keywords...) {
		if word != emptyString && !slices.ContainsFunc(indices, func(i int) bool {
			return strings.Contains(samples[i].name, word)
		}) {
			return word
		}
	}
	return emptyString
}
