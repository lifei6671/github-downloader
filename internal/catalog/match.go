package catalog

import (
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"slices"
)

const maxSamples = 3

// MatchProfile uses no host preference and only accepts a complete scan.
func MatchProfile(id, group string, rules []assetmatch.Rule, r github.Release, complete bool) (Result, assetmatch.Preview, error) {
	result := Result{ID: id, Group: group, Assets: []Sample{}, Status: NoRule}
	if !complete {
		return Result{}, assetmatch.Preview{}, ErrIncomplete
	}
	if len(rules) == zero {
		return result, assetmatch.Preview{Complete: true}, nil
	}
	preview, err := assetmatch.MatchSubscription(r, rules, complete)
	if err != nil {
		return Result{}, preview, err
	}
	if !preview.Complete || preview.Overflow {
		return Result{}, preview, ErrIncomplete
	}
	if !slices.ContainsFunc(rules, func(v assetmatch.Rule) bool { return v.Enabled }) {
		return result, preview, nil
	}
	result.Count = preview.Count
	result.Status = NoMatch
	if result.Count > zero {
		result.Status = Matched
	}
	for _, m := range preview.Matches {
		if len(m.Conflicts) > zero {
			result.Status = Ambiguous
		}
		if len(m.Rules) == zero || len(result.Assets) >= maxSamples {
			continue
		}
		a := m.Asset
		result.Assets = append(result.Assets, Sample{ID: digits(a.ID), Name: a.Name, Size: a.Size, Format: assetmatch.Extension(a.Name)})
	}
	return result, preview, nil
}
