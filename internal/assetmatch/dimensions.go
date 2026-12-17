package assetmatch

import (
	"slices"
	"strings"
)

// Dimension is one axis of a rule. Values within an axis are alternatives.
// The first value stays in the original scalar field for existing snapshots.
type Dimension string

const (
	OperatingSystem    Dimension = "os"
	Architecture       Dimension = "arch"
	BuildType          Dimension = "build"
	dimensionSeparator           = ", "
	firstValue                   = 0
	singleValue                  = 1
	baseRuleCost                 = 1
	dimensionCost                = 2
	minUnionSize                 = 2
)

var dimensions = [...]Dimension{OperatingSystem, Architecture, BuildType}

func (d Dimension) aliases() []alias {
	switch d {
	case OperatingSystem:
		return platforms
	case Architecture:
		return architectures
	case BuildType:
		return builds
	}
	return nil
}

func (d Dimension) Choices() []string {
	var result []string
	for _, a := range d.aliases() {
		if !slices.Contains(result, a.value) {
			result = append(result, a.value)
		}
	}
	slices.Sort(result)
	switch d {
	case OperatingSystem:
		result = prioritize(result, systemWindows, systemDarwin, systemLinux, systemAndroid, systemIos)
	case Architecture:
		result = prioritize(result, archAmd64, archArm64, arch386, archArm, archUniversal)
	}
	return result
}

func prioritize(values []string, first ...string) []string {
	return append(first, slices.DeleteFunc(values, func(k string) bool { return slices.Contains(first, k) })...)
}

func (r *Rule) fields(d Dimension) (*string, *[]string) {
	switch d {
	case OperatingSystem:
		return &r.OS, &r.OtherOS
	case Architecture:
		return &r.Arch, &r.OtherArch
	case BuildType:
		return &r.Build, &r.OtherBuild
	}
	panic(ErrInvalidRule)
}

func (r Rule) Values(d Dimension) []string {
	primary, others := r.fields(d)
	if *primary == emptyString {
		return slices.Clone(*others)
	}
	return append([]string{*primary}, *others...)
}

func (r *Rule) SetValues(d Dimension, values []string) {
	primary, others := r.fields(d)
	*primary, *others = emptyString, nil
	if len(values) > firstValue {
		*primary = values[firstValue]
		if len(values) > singleValue {
			*others = slices.Clone(values[singleValue:])
		}
	}
}

func (r *Rule) normalizeDimensions() bool {
	for _, d := range dimensions {
		var normalized []string
		for _, value := range r.Values(d) {
			value = strings.ToLower(strings.TrimSpace(value))
			if value == emptyString {
				continue
			}
			value = canonical(value, d.aliases())
			if value == emptyString {
				return false
			}
			if !slices.Contains(normalized, value) {
				normalized = append(normalized, value)
			}
		}
		r.SetValues(d, normalized)
	}
	return true
}

func (r Rule) dimensionMismatch(d Dimension, actual string) (MismatchKind, string) {
	primary, others := r.fields(d)
	if *primary == emptyString || *primary == actual || slices.Contains(*others, actual) {
		return emptyString, emptyString
	}
	return MismatchKind(d), strings.Join(r.Values(d), dimensionSeparator)
}

// Propose the union only as a candidate. Full-release validation rejects
// cross-products (e.g. a Windows ARM build the user did not select).
func addDimensionUnions(samples []trainingAsset, formats Rule, add func(Rule, int)) {
	groups := []Rule{formats}
	for _, d := range dimensions {
		var values []string
		for _, sample := range samples {
			if !sample.positive {
				continue
			}
			rule := Rule{Conditions: sample.features.Conditions}
			value, _ := rule.fields(d)
			if *value == emptyString {
				values = nil
				break
			}
			if !slices.Contains(values, *value) {
				values = append(values, *value)
			}
		}
		if len(values) > minUnionSize {
			// Also try leaving out a platform with a different architecture selection.
			for i := range values {
				subset := formats
				subset.SetValues(d, slices.Delete(slices.Clone(values), i, i+singleValue))
				add(subset, baseRuleCost+dimensionCost+len(values)-minUnionSize)
			}
		}
		if len(values) == firstValue {
			continue
		}
		for _, g := range groups {
			g.SetValues(d, values)
			groups = append(groups, g)
		}
	}
	for _, g := range groups {
		cost := baseRuleCost
		multi := false
		for _, d := range dimensions {
			n := len(g.Values(d))
			if n > firstValue {
				cost += dimensionCost + n - singleValue
			}
			multi = multi || n > singleValue
		}
		if multi {
			add(g, cost)
		}
	}
}
