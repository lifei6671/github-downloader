package assetmatch

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type MatchPolicy string

const (
	All           MatchPolicy = "all"
	Unique        MatchPolicy = "unique"
	MaxRules                  = 32
	MaxWords                  = 16
	MaxWordLength             = 128
)

var ErrInvalidRule = errors.New(errMsgInvalidRule)

type Rule struct {
	Conditions
	OtherOS         []string     `json:"other_os,omitempty"`
	OtherArch       []string     `json:"other_arch,omitempty"`
	OtherBuild      []string     `json:"other_build,omitempty"`
	ID              string       `json:"rule_id"`
	Name            string       `json:"name,omitempty"`
	Enabled         bool         `json:"enabled"`
	Extension       string       `json:"extension,omitempty"`
	OtherExtensions []string     `json:"other_extensions,omitempty"`
	AnyKeyword      bool         `json:"any_keyword,omitempty"`
	Include         []string     `json:"include_keywords,omitempty"`
	Exclude         []string     `json:"exclude_keywords,omitempty"`
	Policy          MatchPolicy  `json:"match_policy"`
	Expected        *Expectation `json:"expected,omitempty"`
}

func Keywords(input string) []string {
	var result []string
	for _, s := range strings.FieldsFunc(input, func(r rune) bool { return r == commaRune || r == wideCommaRune }) {
		if s = strings.TrimSpace(s); s != emptyString {
			result = append(result, s)
		}
	}
	return result
}

func normalizeWords(words []string) ([]string, error) {
	var result []string
	seen := map[string]bool{}
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		if w == emptyString || seen[w] {
			continue
		}
		if len(result) >= MaxWords || utf8.RuneCountInString(w) > MaxWordLength {
			return nil, ErrInvalidRule
		}
		seen[w] = true
		result = append(result, w)
	}
	return result, nil
}

func NormalizeRules(input []Rule) ([]Rule, error) {
	if len(input) == emptyCount || len(input) > MaxRules {
		return nil, ErrInvalidRule
	}
	result := make([]Rule, emptyCount, len(input))
	seen := map[string]bool{}
	for _, r := range input {
		if strings.TrimSpace(r.ID) == emptyString || seen[r.ID] || (r.Policy != All && r.Policy != Unique) {
			return nil, ErrInvalidRule
		}
		seen[r.ID] = true
		r.Name = strings.TrimSpace(r.Name)
		if utf8.RuneCountInString(r.Name) > MaxWordLength {
			return nil, ErrInvalidRule
		}
		exts := append([]string{r.Extension}, r.OtherExtensions...)
		for i, ext := range exts {
			exts[i] = strings.TrimPrefix(strings.TrimSpace(ext), formatDot)
			if exts[i] == emptyString && strings.TrimSpace(ext) != emptyString {
				return nil, ErrInvalidRule
			}
		}
		exts, err := normalizeWords(exts)
		if err != nil {
			return nil, err
		}
		for _, ext := range exts {
			for _, part := range strings.Split(ext, formatDot) {
				if part == emptyString || strings.IndexFunc(part, func(c rune) bool {
					return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune(validWordSymbols, c)
				}) >= firstValue {
					return nil, ErrInvalidRule
				}
			}
		}
		r.Extension, r.OtherExtensions = emptyString, nil
		if len(exts) > emptyCount {
			r.Extension = exts[firstIndex]
			if len(exts) > singleItem {
				r.OtherExtensions = exts[secondIndex:]
			}
		}
		if r.Include, err = normalizeWords(r.Include); err != nil {
			return nil, err
		}
		if r.Exclude, err = normalizeWords(r.Exclude); err != nil {
			return nil, err
		}
		if !r.normalizeDimensions() || !r.Conditions.normalize() || (r.Extension == emptyString && len(r.Include) == emptyCount && r.Conditions == (Conditions{})) {
			return nil, ErrInvalidRule
		}
		result = append(result, r)
	}
	return result, nil
}

const (
	commaRune         = ','
	errMsgInvalidRule = "invalid subscription rule"
	validWordSymbols  = "_+-"
	wideCommaRune     = '，'
)
