package assetmatch

import (
	"slices"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

func TestSuggestRulesFromSelectedAssets(t *testing.T) {
	r := github.Release{Tag: sampleV2115}
	for i, n := range []string{fileCmfa2115MetaArm64V8, fileCmfa2115FossArm64V8, fileCmfa2115MetaArm64V8SuggestionSet, fileCmfa2115ArmeabiV7A, fileCmfa2115UniversalReleaseApk, fileCmfa2115NativeSymbolsZip} {
		r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: n, Size: sampleBytes10})
	}
	rules := SuggestRules(r.Assets[:sampleCount2], r.Tag)
	if len(rules) != wantCount2 || !slices.Equal(rules[firstIndex].Include, []string{archArm64, tokenV8A}) || !slices.Equal(rules[secondIndex].Include, []string{tokenRelease}) {
		t.Fatal(rules)
	}
	for i, count := range []int{sampleCount2, sampleCount4} {
		p, err := MatchSubscription(r, rules[i:i+indexStep], false)
		if err != nil || p.Count != count || p.Bytes != int64(count)*sampleCount10 {
			t.Fatal(p, err)
		}
	}
	for i, want := range []MismatchKind{emptyString, emptyString, MismatchExclude, MismatchInclude, MismatchInclude, MismatchFormat} {
		if k, _ := rules[firstIndex].Mismatch(r.Assets[i].Name); k != want {
			t.Fatal(i, k)
		}
	}
	for _, rule := range SuggestRules(r.Assets[secondIndex:sampleCount3], r.Tag) {
		if !rule.matches(r.Assets[thirdIndex].Name) {
			t.Fatal(msgExcludedSelectedDebugFile, rule)
		}
	}
	// Selecting the symbols archive as well must keep both formats bounded.
	mixed := SuggestRules(r.Assets, r.Tag)
	if len(mixed) == emptyCount {
		t.Fatal(msgMissingMixedFormatSuggestion)
	}
	for _, rule := range mixed {
		if rule.Extension != formatAPK || !slices.Equal(rule.OtherExtensions, []string{sampleZip}) || rule.matches(fileCmfa2115Exe) {
			t.Fatal(msgUnboundedRule, rule)
		}
		for _, a := range r.Assets {
			if !rule.matches(a.Name) {
				t.Fatal(msgMissingSelectedAsset, a.Name, rule)
			}
		}
	}
}

func TestSuggestRulesMixedFormats(t *testing.T) {
	r := github.Release{Tag: sampleV605}
	for i, suffix := range []string{fileLinuxAarch64Rpm, fileLinuxAmd64Deb, fileLinuxArm64Deb, fileLinuxX8664Rpm, fileMacArm64Dmg, fileMacX64Dmg, fileWinArm64Exe, fileWinX64Exe} {
		r.Assets = append(r.Assets, github.Asset{ID: int64(i + indexStep), Name: sampleBoxplayer605 + suffix})
	}
	opts := SuggestRules(r.Assets, r.Tag)
	if len(opts) != wantCount2 || !slices.Equal(opts[firstIndex].Include, []string{sampleBoxplayer}) || len(opts[secondIndex].Include) != emptyCount {
		t.Fatal(msgExpectedAProductSpecificRuleAndA, opts)
	}
	r.Assets = append(r.Assets, github.Asset{ID: sampleID9, Name: fileHelper605WinX64Exe}, github.Asset{ID: sampleID10, Name: fileBoxplayer605WinArm64Exe}, github.Asset{ID: sampleID11, Name: fileBoxplayer605WinDebugExe})
	for i, rule := range opts {
		if rule.Extension != formatRPM || !slices.Equal(rule.OtherExtensions, []string{formatDeb, formatDMG, formatExe}) || !rule.matches(fileBoxplayer606WinX64Exe) {
			t.Fatal(rule)
		}
		p, err := MatchSubscription(r, []Rule{rule}, true)
		if err != nil || p.Count != wantCount8+i {
			t.Fatal(p, err)
		}
		for _, asset := range r.Assets[:sampleCount8] {
			if !rule.matches(asset.Name) {
				t.Fatal(asset.Name, rule)
			}
		}
	}
}

func TestSuggestRulesFormatBounds(t *testing.T) {
	assets := []github.Asset{{Name: file7ZipV2LinuxArm64TarGz}, {Name: file7Zip2LinuxArm64ZIP}}
	opts := SuggestRules(assets, mergeTag)
	if len(opts) == emptyCount || opts[firstIndex].Extension != fileTarGz || !slices.Equal(opts[firstIndex].OtherExtensions, []string{sampleZip}) || !slices.Contains(opts[firstIndex].Include, sample7ZipPrefix) || !slices.Contains(opts[firstIndex].Include, archArm64) {
		t.Fatal(opts)
	}
	if opts := SuggestRules([]github.Asset{{Name: sampleREADME}, {Name: fileAppExe}}, mergeTag); len(opts) > emptyCount {
		t.Fatal(msgShouldNotOmitTheExtensionlessAsset, opts)
	}
	var many []github.Asset
	for i := firstIndex; i <= MaxWords; i++ {
		many = append(many, github.Asset{Name: sampleApp2Linux + string(rune(firstLowercase+i))})
	}
	if opts := SuggestRules(many, mergeTag); len(opts) > emptyCount {
		t.Fatal(msgTooManyFormatsMustNotDropThe, opts)
	}
}

const (
	file7Zip2LinuxArm64ZIP                = "7zip-2-linux-arm64.ZIP"
	file7ZipV2LinuxArm64TarGz             = "7zip-v2-linux-arm64.tar.gz"
	fileAppExe                            = "app.exe"
	fileBoxplayer605WinArm64Exe           = "boxplayer-6.0.5-win-arm64.exe.sha256"
	fileBoxplayer605WinDebugExe           = "boxplayer-6.0.5-win-debug.exe"
	fileBoxplayer606WinX64Exe             = "boxplayer-6.0.6-win-x64.exe"
	fileCmfa2115ArmeabiV7A                = "cmfa-2.11.5-armeabi-v7a-release.apk"
	fileCmfa2115Exe                       = "cmfa-2.11.5.exe"
	fileCmfa2115FossArm64V8               = "cmfa-2.11.5-foss-arm64-v8a-release.apk"
	fileCmfa2115MetaArm64V8               = "cmfa-2.11.5-meta-arm64-v8a-release.apk"
	fileCmfa2115MetaArm64V8SuggestionSet  = "cmfa-2.11.5-meta-arm64-v8a-debug.apk"
	fileCmfa2115NativeSymbolsZip          = "cmfa-2.11.5-native-symbols.zip"
	fileCmfa2115UniversalReleaseApk       = "cmfa-2.11.5-universal-release.apk"
	fileHelper605WinX64Exe                = "helper-6.0.5-win-x64.exe"
	fileLinuxAarch64Rpm                   = "linux-aarch64.rpm"
	fileLinuxAmd64Deb                     = "linux-amd64.deb"
	fileLinuxArm64Deb                     = "linux-arm64.deb"
	fileLinuxX8664Rpm                     = "linux-x86_64.rpm"
	fileMacArm64Dmg                       = "mac-arm64.dmg"
	fileMacX64Dmg                         = "mac-x64.dmg"
	fileWinArm64Exe                       = "win-arm64.exe"
	fileWinX64Exe                         = "win-x64.exe"
	msgExcludedSelectedDebugFile          = "excluded selected debug file"
	msgExpectedAProductSpecificRuleAndA   = "expected a product-specific rule and a formats-only alternative"
	msgMissingMixedFormatSuggestion       = "missing mixed-format suggestion"
	msgMissingSelectedAsset               = "missing selected asset"
	msgShouldNotOmitTheExtensionlessAsset = "should not omit the extensionless asset"
	msgTooManyFormatsMustNotDropThe       = "too many formats must not drop the format constraint"
	msgUnboundedRule                      = "unbounded rule"
	sample7ZipPrefix                      = "7zip-"
	sampleApp2Linux                       = "app-2-linux."
	sampleBoxplayer                       = "boxplayer-"
	sampleBoxplayer605                    = "boxplayer-6.0.5-"
	sampleREADME                          = "README"
	sampleV605                            = "v6.0.5"
	sampleV2115                           = "v2.11.5"
)
