package assetmatch

import (
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/github"
)

// SuggestRules proposes a specific and a broader alternative. Only use
// positive tokens present in every selected filename, never inferred aliases.
func SuggestRules(selected []github.Asset, tag string) []Rule {
	if len(selected) == emptyCount {
		return nil
	}
	specific, prefix := suggestionParts(selected[firstIndex].Name, tag)
	specific.ID = specificRuleID
	allHaveExtensions := specific.Extension != emptyString
	for _, a := range selected[secondIndex:] {
		other, otherPrefix := suggestionParts(a.Name, tag)
		if otherPrefix != prefix {
			prefix = emptyString
		}
		if other.Extension == emptyString {
			allHaveExtensions = false
		} else if other.Extension != specific.Extension && !slices.Contains(specific.OtherExtensions, other.Extension) {
			if len(specific.OtherExtensions) >= MaxWords-indexStep {
				return nil
			}
			specific.OtherExtensions = append(specific.OtherExtensions, other.Extension)
		}
		specific.Include = slices.DeleteFunc(specific.Include, func(w string) bool { return !slices.Contains(other.Include, w) })
	}
	if !allHaveExtensions {
		// A suffix filter would omit at least one selected file.
		specific.Extension, specific.OtherExtensions = emptyString, nil
	} else if len(specific.OtherExtensions) > emptyCount && prefix != emptyString && !slices.Contains(specific.Include, prefix) {
		specific.Include = append(specific.Include, prefix)
	}
	common := func(word string) bool {
		return !slices.ContainsFunc(selected, func(a github.Asset) bool { return !strings.Contains(strings.ToLower(noExtension(a.Name)), word) })
	}
	broad := Rule{ID: broadRuleID, Enabled: true, Policy: All, Extension: specific.Extension, OtherExtensions: slices.Clone(specific.OtherExtensions)}
	if common(tokenRelease) {
		broad.Include = []string{tokenRelease}
	}
	for _, w := range []string{tokenDebug, tokenSymbols} {
		if !slices.ContainsFunc(selected, func(a github.Asset) bool { return strings.Contains(strings.ToLower(a.Name), w) }) {
			specific.Exclude = append(specific.Exclude, w)
		}
	}
	broad.Exclude = slices.Clone(specific.Exclude)
	if len(specific.Include) == emptyCount && len(broad.Include) > emptyCount {
		specific.Include, broad.Include = broad.Include, nil
	}
	var options []Rule
	for _, r := range []Rule{specific, broad} {
		if _, err := NormalizeRules([]Rule{r}); err != nil {
			continue
		}
		if len(options) == emptyCount || !slices.Equal(options[firstIndex].Include, r.Include) {
			options = append(options, r)
		}
	}
	return options
}

const (
	broadRuleID    = "broad"
	specificRuleID = "specific"
)
