package assetmatch

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	historyVariant = "SFA-1.14.9-debug-arm64-v8a.apk"
	oldLinuxARM    = "sing-box_1.14.9_linux_armv7.apk"
	oldLinuxAlias  = "sing-box_1.14.9_linux_armhf.apk"
	oldUnavailable = "sing-box_1.14.9_linux_mipsel.deb"
	oldOther       = "sing-box_1.14.9_linux_mips64.deb"
)

func TestBothPlansLearnHistory(t *testing.T) {
	r, old := fixtureRelease(t, singCurrent), fixtureRelease(t, singPrevious)
	var selected []github.Asset
	for _, a := range r.Assets {
		if slices.Contains(strings.Split(string(tenFiles), selectionLine), a.Name) {
			selected = append(selected, a)
		}
	}
	// Augment the real fixture with a historical-only extra, one renamed
	// architecture and an unavailable package. The last must not be learned.
	for i, a := range old.Assets {
		if a.Name == oldLinuxARM {
			old.Assets[i].Name = oldLinuxAlias
		}
	}
	old.Assets = slices.DeleteFunc(old.Assets, func(a github.Asset) bool { return a.Name == oldUnavailable })
	old.Assets = append(old.Assets, github.Asset{ID: singAssetCount + singleValue, Name: historyVariant})
	before := InferRules(r, selected, nil)
	history := []github.Release{old}
	next, deltas, err := OptimizeHistory(r, selected, history, before)
	if err != nil || len(deltas) != dimensionPair || len(next) != dimensionPair {
		t.Fatal(err, deltas, next)
	}
	for i, d := range deltas {
		if d.Plan != before[i].ID || d.Before != (HistoryCounts{Extra: singleValue, Missing: singleValue, Unavailable: singleValue}) || d.After != (HistoryCounts{Unavailable: singleValue}) {
			t.Fatal(d, next)
		}
		if next[i].ID != d.Plan || len(next[i].Rules) != d.AfterRules {
			t.Fatal(d, next)
		}
		c := Compare(r, selected, next[i].Rules, true)
		if c == nil || c.Match != len(selected) || c.Missing+c.Extra != firstValue {
			t.Fatal(c)
		}
		h, err := ValidateHistory(r.Tag, selected, old, next[i].Rules)
		if err != nil || h.Count != len(selected)-singleValue || len(h.Renamed) != singleValue || len(h.Unavailable) != singleValue || len(h.Missing)+len(h.Added) != firstValue {
			t.Fatal(err, h)
		}
	}
	if !reflect.DeepEqual(before, InferRules(r, selected, nil)) || !reflect.DeepEqual(next, InferRules(r, selected, history)) {
		t.Fatal(before, next)
	}
	again, ds, err := OptimizeHistory(r, selected, history, next)
	if err != nil || !reflect.DeepEqual(next, again) || slices.ContainsFunc(ds, func(d HistoryDelta) bool { return d.Before != d.After }) {
		t.Fatal(err, ds, again)
	}
}

func TestNoMatchingHistoricalBuild(t *testing.T) {
	r := sample(dimensionRepo, oldUnavailable, oldOther)
	old := sample(dimensionRepo, oldOther)
	before := InferRules(r, r.Assets[:singleValue], nil)
	plans, ds, err := OptimizeHistory(r, r.Assets[:singleValue], []github.Release{old}, before)
	if err != nil || !reflect.DeepEqual(plans[firstValue].Rules, before[firstValue].Rules) ||
		ds[firstValue].Before != (HistoryCounts{Unavailable: singleValue}) || ds[firstValue].After != ds[firstValue].Before {
		t.Fatal(err, ds, plans)
	}
}
