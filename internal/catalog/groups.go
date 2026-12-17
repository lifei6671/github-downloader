package catalog

import (
	"errors"
	"fmt"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"golang.org/x/mod/semver"
	"strings"
	"unicode/utf8"
)

const (
	DefaultGroup  = "default"
	MaxGroups     = 16
	MaxRulesTotal = 128
	MaxRaw        = 1024
	MaxText       = 128
	errInvalid    = "invalid catalog value"
	groupError    = "release_rules[%d]: %w"
	ruleError     = "rules[%d]: %w"
)

var ErrInvalid = errors.New(errInvalid)

func label(s string) bool {
	return strings.TrimSpace(s) != empty && utf8.RuneCountInString(s) <= MaxText
}
func raw(s string) bool { return strings.TrimSpace(s) != empty && len(s) <= MaxRaw }

const semverPrefix = "v"

func canonical(v string) bool {
	tag := semverPrefix + v
	return v != empty && semver.Canonical(tag) == tag && semver.Prerelease(tag) == empty
}
func before(lower, upper string) bool {
	return lower == empty || upper == empty || semver.Compare(github.ComparableTag(lower), github.ComparableTag(upper)) < zero
}

// Bounds are canonical schema values. They are never release tags, so
// checking interval structure does not consult the upstream tag parser.
func validInterval(lower, upper string) bool {
	return lower == empty || upper == empty || semver.Compare(semverPrefix+lower, semverPrefix+upper) < zero
}
func (s Selector) valid() bool {
	if s.Tag != empty {
		return raw(s.Tag) && s.Min == empty && s.Max == empty
	}
	return (s.Min != empty || s.Max != empty) && (s.Min == empty || canonical(s.Min)) && (s.Max == empty || canonical(s.Max)) && validInterval(s.Min, s.Max)
}
func (s Selector) overlaps(b Selector) bool {
	if s.Tag != empty || b.Tag != empty {
		return s.Tag == b.Tag
	}
	return validInterval(s.Min, b.Max) && validInterval(b.Min, s.Max)
}
func validateRules(rules []assetmatch.Rule) error {
	for i, r := range rules {
		if !label(r.ID) || r.Expected != nil || utf8.RuneCountInString(r.Pattern) > MaxText {
			return fmt.Errorf(ruleError, i, ErrInvalid)
		}
		for _, words := range [][]string{r.Include, r.Exclude, r.OtherExtensions, r.OtherOS, r.OtherBuild, r.OtherArch} {
			if len(words) > assetmatch.MaxWords {
				return fmt.Errorf(ruleError, i, ErrInvalid)
			}
			for _, w := range words {
				if !label(w) {
					return fmt.Errorf(ruleError, i, ErrInvalid)
				}
			}
		}
	}
	_, err := assetmatch.NormalizeRules(rules)
	return err
}
func (p Profile) validateGroups() error {
	total := len(p.Rules)
	if len(p.Groups) > MaxGroups {
		return ErrInvalid
	}
	if p.Rules != nil {
		if err := validateRules(p.Rules); err != nil {
			return err
		}
	}
	for i, g := range p.Groups {
		total += len(g.Rules)
		if !label(g.ID) || g.ID == DefaultGroup || !g.Selector.valid() || total > MaxRulesTotal {
			return fmt.Errorf(groupError, i, ErrInvalid)
		}
		for _, prev := range p.Groups[:i] {
			if prev.ID == g.ID || prev.Selector.overlaps(g.Selector) {
				return fmt.Errorf(groupError, i, ErrInvalid)
			}
		}
		if err := validateRules(g.Rules); err != nil {
			return fmt.Errorf(groupError, i, err)
		}
	}
	return nil
}

// SelectGroup operates on a validated profile. Missing or conflicting matches
// never trigger another group or release search.
func (p Profile) SelectGroup(tag string, pre bool) (string, []assetmatch.Rule) {
	v := github.ComparableTag(tag)
	comparable := !pre && semver.IsValid(v) && semver.Prerelease(v) == empty
	var selected Group
	for _, g := range p.Groups {
		s := g.Selector
		if s.Tag != empty {
			if s.Tag == tag {
				return g.ID, g.Rules
			}
		} else if comparable && (s.Min == empty || !before(tag, s.Min)) && before(tag, s.Max) {
			selected = g
		}
	}
	if selected.ID != empty {
		return selected.ID, selected.Rules
	}
	if len(p.Rules) > zero {
		return DefaultGroup, p.Rules
	}
	return empty, nil
}

func allowed(lock Asset, name string, size int64, sha string) bool {
	return lock.Name == name && lock.Size == size && (lock.SHA == empty || sha == empty || strings.EqualFold(lock.SHA, sha))
}

// Restrict keeps official assets intact. A publisher digest never becomes an official one.
func (p Policy) Restrict(r github.Release) (github.Release, error) {
	if !p.accepts(digits(r.ID), r.Tag, r.Prerelease) || r.Draft {
		return github.Release{}, ErrChanged
	}
	if len(p.Locked) == zero {
		return r, nil
	}
	byID := make(map[int64]github.Asset, len(r.Assets))
	for _, a := range r.Assets {
		if _, ok := byID[a.ID]; ok {
			return github.Release{}, ErrChanged
		}
		byID[a.ID] = a
	}
	r.Assets = nil
	for _, lock := range p.Locked {
		a, ok := byID[number(lock.ID)]
		if !ok || !allowed(lock, a.Name, a.Size, a.SHA256()) {
			return github.Release{}, ErrChanged
		}
		r.Assets = append(r.Assets, a)
	}
	return r, nil
}
