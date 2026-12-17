package assetmatch

import (
	"slices"
	"testing"
)

const (
	dimensionRepo        = "client"
	dimensionRuleID      = "platforms"
	buildPortable        = "portable"
	buildInstaller       = "installer"
	buildSetup           = "setup"
	dimensionInvalid     = "unsupported"
	dimensionLinux       = "client-linux-amd64-portable.zip"
	dimensionWindows     = "client-win-arm64-setup.zip"
	dimensionDarwin      = "client-mac-x64-debug.zip"
	dimensionAndroid     = "client-android-arm64-portable.zip"
	dimensionX86         = "client-windows-i386-setup.zip"
	dimensionMissing     = "client.zip"
	dimensionMacPortable = "client-mac-x64-portable.zip"
	dimensionArm         = "client-linux-arm64-setup.zip"
	dimensionWinX64      = "client-win-x64-portable.zip"
	dimensionMacArm      = "client-mac-aarch64-setup.zip"
	dimensionFirst       = 0
	dimensionOne         = 1
	dimensionPair        = 2
	dimensionTriple      = 3
	dimensionDiagonal    = 5
	dimensionError       = "unexpected dimension match"
)

func TestMultiConditionsRoundTrip(t *testing.T) {
	r := sample(dimensionRepo, dimensionLinux, dimensionWindows, dimensionDarwin, dimensionAndroid, dimensionX86, dimensionMissing)
	rule := Rule{ID: dimensionRuleID, Enabled: true, Policy: All}
	rule.SetValues(OperatingSystem, []string{systemLinux, systemWindows, systemDarwin})
	rule.SetValues(Architecture, []string{archAmd64, archArm64, tokenArm64V8a})
	rule.SetValues(BuildType, []string{buildPortable, buildInstaller, buildSetup})
	rules, err := NormalizeRules([]Rule{rule})
	if err != nil {
		t.Fatal(err)
	}
	canonical := rules[dimensionFirst]
	if len(canonical.Values(OperatingSystem)) != dimensionTriple || len(canonical.Values(Architecture)) != dimensionPair || len(canonical.Values(BuildType)) != dimensionPair {
		t.Fatal(canonical)
	}
	p, err := MatchSubscription(r, rules, true)
	if err != nil || p.Count != dimensionPair {
		t.Fatal(p, err)
	}
	c := Compare(r, r.Assets[:dimensionPair], rules, true)
	if c == nil || c.Missing != dimensionFirst || c.Extra != dimensionFirst {
		t.Fatal(c)
	}
	rule.SetValues(BuildType, nil)
	p, err = MatchSubscription(r, []Rule{rule}, true)
	if err != nil || p.Count != dimensionTriple {
		t.Fatal(p, err)
	}
	rule.OtherArch = []string{dimensionInvalid}
	if _, err = NormalizeRules([]Rule{rule}); err == nil {
		t.Fatal(dimensionError)
	}
}

func TestInferMultiPlatformSelection(t *testing.T) {
	r := sample(dimensionRepo, dimensionLinux, dimensionWindows, dimensionMacPortable, dimensionAndroid)
	plans := InferRules(r, r.Assets[:dimensionTriple], nil)
	best := plans[dimensionFirst]
	if best.Extra != dimensionFirst || best.Missing != dimensionFirst || len(best.Rules) != dimensionOne || !slices.Equal(best.Rules[dimensionFirst].Values(OperatingSystem), []string{systemLinux, systemWindows, systemDarwin}) {
		t.Fatal(plans)
	}
	// Both Linux and macOS builds are selected, but only the Windows x64 build.
	r = sample(dimensionRepo, dimensionLinux, dimensionArm, dimensionMacPortable, dimensionMacArm, dimensionWinX64, dimensionWindows)
	selected := slices.Clone(r.Assets[:dimensionDiagonal])
	best = InferRules(r, selected, nil)[dimensionFirst]
	if len(best.Rules) != dimensionPair || best.Match != len(selected) || best.Extra != dimensionFirst || best.Missing != dimensionFirst {
		t.Fatal(best)
	}
	if !slices.ContainsFunc(best.Rules, func(rule Rule) bool { return len(rule.Values(OperatingSystem)) == dimensionPair }) {
		t.Fatal(best.Rules)
	}
}

func TestMultiConditionHistory(t *testing.T) {
	release := sample(dimensionRepo, dimensionLinux, dimensionMacPortable, dimensionWindows)
	selected := release.Assets[:dimensionPair]
	rule := Rule{ID: dimensionRuleID, Enabled: true, Policy: All}
	rule.SetValues(OperatingSystem, []string{systemLinux, systemDarwin})
	past := sample(dimensionRepo, dimensionLinux, dimensionMacPortable, dimensionArm, dimensionWindows)
	result, err := ValidateHistory(release.Tag, selected, past, []Rule{rule})
	if err != nil || result.Delta != dimensionOne || !result.Added[past.Assets[dimensionPair]] {
		t.Fatal(rule, result, err)
	}
}
