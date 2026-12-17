package catalog

import (
	"encoding/json"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"slices"
	"testing"
)

const (
	matchInput  = `[{"rule_id":"product","enabled":true,"os":"windows","arch":"arm64","include_keywords":["editor"],"exclude_keywords":["debug"],"match_policy":"all"},{"rule_id":"archives","enabled":true,"extension":"tar.gz","match_policy":"unique"},{"rule_id":"other","enabled":false,"extension":"zip","match_policy":"all"}]`
	matchAssets = `[{"id":1,"name":"editor-win-arm64.tar.gz"},{"id":2,"name":"editor-darwin-arm64.tar.gz"},{"id":3,"name":"editor-win-arm.zip"},{"id":4,"name":"editor-windows-aarch64-debug.zip"},{"id":5,"name":"viewer-win-arm64.zip"},{"id":6,"name":"editor-win-arm64"}]`
	archive     = "tar.gz"
	noSuffixID  = "6"
)

func TestSharedMatch(t *testing.T) {
	var rules []assetmatch.Rule
	var r github.Release
	if err := json.Unmarshal([]byte(matchInput), &rules); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(matchAssets), &r.Assets); err != nil {
		t.Fatal(err)
	}
	for range secondPage {
		s, p, e := MatchProfile(empty, empty, rules, r, true)
		if e != nil || s.Status != Ambiguous || s.Count != secondPage || s.Assets[zero].ID != noSuffixID || s.Assets[zero].Format != empty || s.Assets[one].Format != archive || len(p.Matches) != maxSamples {
			t.Fatal(s, p, e)
		}
		slices.Reverse(r.Assets)
	}
	if _, _, err := MatchProfile(empty, empty, rules, r, false); err == nil {
		t.Fatal(ErrIncomplete)
	}
	if _, _, err := MatchProfile(empty, empty, append(rules, rules[zero]), r, true); err == nil {
		t.Fatal(assetmatch.ErrInvalidRule)
	}
}
