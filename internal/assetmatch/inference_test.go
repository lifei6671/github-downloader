package assetmatch

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

func TestStructuredFeatures(t *testing.T) {
	for _, tc := range []struct{ name, os, arch, format, build string }{
		{fileAppV20Arm64V8ARelease, systemAndroid, archArm64, formatAPK, tokenRelease},
		{fileApp20Amd64Deb, systemLinux, archAmd64, formatDeb, emptyString},
		{fileApp20Aarch64Rpm, systemLinux, archArm64, formatRPM, emptyString},
		{fileAppWin32SetupMSI, systemWindows, arch386, formatMSI, tokenInstaller},
		{fileAppLinuxX8664AppImage, systemLinux, archAmd64, tokenAppimage, emptyString},
		{fileTestArmAppleDarwinTarXz, systemDarwin, archArm, sampleTarXz, emptyString},
		{fileToolX8664UnknownLinuxMuslTar, systemLinux, archAmd64, sampleTarZst, tokenMusl},
		{fileToolArm64PcWindowsMsvcZip, systemWindows, archArm64, sampleZip, tokenMsvc},
		{fileDrawingSwarmWin117ZipZip, emptyString, emptyString, sampleZip, emptyString},
		{fileTestWin64Exe, systemWindows, archAmd64, formatExe, emptyString},
		{fileTestArmeabiV7ADebugApk, systemAndroid, tokenArmv7, formatAPK, tokenDebug},
	} {
		f := ParseFeatures(tc.name, testV20)
		if f.OS != tc.os || f.Arch != tc.arch || f.Format != tc.format || f.Build != tc.build {
			t.Errorf(msgSV, tc.name, f)
		}
	}
	f := ParseFeatures(file7Zip20FlavorX64Linux, testV20)
	if f.Version != sample20 || f.Template != sampleStructuredFeatures7ZipTrimV || !slices.Equal(f.Keywords, []string{sample7Zip, sampleFlavor}) {
		t.Fatal(f)
	}
	f = ParseFeatures(fileAppV20WinArm64Exe, testV20)
	if f.Pattern != fileAppVersionWinArm64Exe || !strings.Contains(f.Template, taggedVersionSlot) {
		t.Fatal(f)
	}
}

func TestExtensionlessVersionBeforePlatform(t *testing.T) {
	f := ParseFeatures(versionedLinuxBinary, testV0123)
	if f.Format != emptyString || f.OS != systemLinux || f.Arch != archAmd64 || f.Pattern != linuxBinaryPattern {
		t.Fatal(f)
	}
	current := sample(testApp, versionedLinuxBinary, versionedLinuxARM)
	current.Tag = testV0123
	next := sample(testApp, newerLinuxBinary, newerLinuxARM)
	next.Tag = testV0679
	options := InferRules(current, current.Assets[:singleItem], nil)
	if len(options) == emptyCount {
		t.Fatal(current)
	}
	for _, option := range options {
		p, err := MatchSubscription(next, option.Rules, true)
		if err != nil || p.Count != singleItem || p.Matches[firstIndex].Asset.Name != newerLinuxBinary {
			t.Fatal(option, p, err)
		}
	}
}

func TestStructuredMatchAndLegacy(t *testing.T) {
	r := sample(testApp, fileAppArmApk, fileAppArm64Apk, fileAppAarch64Apk, fileAppArm64V8AApk, fileAppX8664Apk)
	rule := Rule{ID: sampleTest, Enabled: true, Extension: formatAPK, Policy: All, Conditions: Conditions{Arch: sampleAARCH64, OS: systemAndroid}}
	p, err := MatchSubscription(r, []Rule{rule}, true)
	if err != nil || p.Count != wantCount3 {
		t.Fatal(p, err)
	}
	rule.Arch = archArm
	p, err = MatchSubscription(r, []Rule{rule}, true)
	if err != nil || p.Count != wantCount1 || p.Matches[firstIndex].Asset.ID != sampleID1 {
		t.Fatal(p, err)
	}
	rule.Arch = sampleMadeUp
	if _, err = NormalizeRules([]Rule{rule}); err == nil {
		t.Fatal(msgUnknownConditionAccepted)
	}
	rule.Conditions = Conditions{}
	rule.Include = []string{archArm}
	p, err = MatchSubscription(r, []Rule{rule}, true)
	if err != nil || p.Count != wantCount3 || p.Matches[firstIndex].Asset.ID != sampleID1 {
		t.Fatal(p, err)
	}
}

func TestInduceCrossProduct(t *testing.T) {
	r := sample(testApp, fileAppV2LinuxAmd64Zip, fileAppV2LinuxArm64Zip, fileAppV2WinX64Zip, fileAppV2WinAarch64Zip, fileAppV2WinAarch64ZipSha256)
	r.Tag = mergeTag
	selected := []github.Asset{r.Assets[firstIndex], r.Assets[fourthIndex]}
	opts := InferRules(r, selected, nil)
	if len(opts) != dimensionPair || len(opts[firstValue].Rules) != dimensionPair || opts[firstValue].Match != dimensionPair || opts[firstValue].Extra != firstValue || opts[firstValue].Missing != firstValue {
		t.Fatal(opts)
	}
	if compact := opts[singleValue]; compact.ID != FewestRules || len(compact.Rules) != singleValue || compact.Extra != firstValue || compact.Match != dimensionPair || compact.Missing != firstValue {
		t.Fatal(opts)
	}
	slices.Reverse(selected)
	if !reflect.DeepEqual(opts, InferRules(r, selected, nil)) {
		t.Fatal(msgSelectionOrderChangedResult)
	}
	older := sample(testApp, fileAppV1LinuxX8664Zip, fileAppV1WinArm64Zip, fileAppV1LinuxArm64Zip, fileAppV1WinAmd64Zip)
	older.Tag = sampleV1
	h, err := ValidateHistory(r.Tag, selected, older, opts[firstIndex].Rules)
	if err != nil || h.Count != dimensionPair || h.Delta != firstValue || h.TemplateChanges != firstValue || !h.Changed() || len(h.Renamed) != dimensionPair || len(h.Added)+len(h.Missing) != firstValue {
		t.Fatal(opts, h, err)
	}
	older.Assets = older.Assets[secondIndex:]
	h, err = ValidateHistory(r.Tag, selected, older, opts[firstIndex].Rules)
	if err != nil || h.Delta != -singleValue || len(h.Unavailable) != singleValue || len(h.Missing) != firstValue {
		t.Fatal(h, err)
	}
	edited := slices.Clone(opts[firstIndex].Rules)
	edited[secondIndex].Arch = emptyString
	if c := Compare(r, selected, edited, true); c.Extra == wantCount0 || c.Match != wantCount2 {
		t.Fatal(c)
	}
}

func TestInferenceConflict(t *testing.T) {
	r := sample(testApp, fileAArm64Zip, fileAArm64Zip)
	opts := InferRules(r, r.Assets[:sampleCount1], nil)
	if len(opts) == emptyCount || opts[firstIndex].Diagnostic != diagnosticIdentical || opts[firstIndex].Extra != wantCount1 || opts[firstIndex].Missing != wantCount0 || len(opts[firstIndex].Rules) == emptyCount {
		t.Fatal(opts)
	}
	if bad := InferRules(r, []github.Asset{{Name: sampleGone}}, nil); bad[firstIndex].Diagnostic != diagnosticSelection {
		t.Fatal(bad)
	}
	r = sample(testApp, strings.Repeat(sampleZ, sampleCount140))
	if bad := InferRules(r, r.Assets, nil); bad[firstIndex].Diagnostic != diagnosticIncomplete || len(bad[firstIndex].Rules) == emptyCount {
		t.Fatal(bad)
	}
}

func TestInferenceHistoryTiebreak(t *testing.T) {
	now := sample(testApp, fileAppLinuxArm64Zip, fileAppWinX64Zip)
	prev := sample(testApp, fileAppLinuxArm64Zip, fileAppWinArm64Zip)
	plans := InferRules(now, now.Assets[:sampleCount1], []github.Release{prev})
	if plans[firstIndex].HistoryChanges != wantCount0 || plans[firstIndex].Rules[firstIndex].OS != systemLinux {
		t.Fatal(plans)
	}
}

func fixtureRelease(t *testing.T, file string) github.Release {
	t.Helper()
	data, err := os.ReadFile(sampleTestdata + file + extJson)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Source, Tag string
		Names       []string
	}
	if err = json.Unmarshal(data, &fixture); err != nil || fixture.Source == emptyString || fixture.Tag == emptyString || len(fixture.Names) == emptyCount {
		t.Fatal(file, err)
	}
	r := sample(file, fixture.Names...)
	r.Tag = fixture.Tag
	return r
}

func TestRealReleaseSets(t *testing.T) {
	for _, tc := range []struct {
		now, previous string
		indices       []int
	}{
		{sampleLocalsendV1170, sampleLocalsendV1161, []int{sampleCount1, sampleCount4, sampleCount6, sampleCount9, sampleCount11}},
		{sampleRipgrep1411, sampleRipgrep1410, []int{sampleCount0, sampleCount22, sampleCount24, sampleCount26}},
		{sampleJqJq171, sampleJqJq17, []int{sampleCount2, sampleCount21, sampleCount24}},
	} {
		t.Run(tc.now, func(t *testing.T) {
			current, previous := fixtureRelease(t, tc.now), fixtureRelease(t, tc.previous)
			var selected []github.Asset
			for _, i := range tc.indices {
				selected = append(selected, current.Assets[i])
			}
			opts := InferRules(current, selected, []github.Release{previous})
			if len(opts) == emptyCount || opts[firstIndex].Match != len(selected) || opts[firstIndex].Extra != wantCount0 || opts[firstIndex].Diagnostic != emptyString {
				t.Fatal(opts)
			}
			for _, r := range []github.Release{current, previous} {
				p, err := MatchSubscription(r, opts[firstIndex].Rules, true)
				if err != nil || p.Count != len(selected) {
					t.Fatal(r.Tag, opts, p, err)
				}
				for _, hit := range p.Matches {
					if !slices.ContainsFunc(selected, func(a github.Asset) bool {
						return ParseFeatures(a.Name, current.Tag).Pattern == ParseFeatures(hit.Asset.Name, r.Tag).Pattern
					}) {
						t.Fatal(hit)
					}
				}
			}
		})
	}
}

const (
	versionedLinuxBinary              = "tool-v0.12.3-linux-amd64"
	versionedLinuxARM                 = "tool-v0.12.3-linux-arm64"
	newerLinuxBinary                  = "tool-v0.6.79-linux-amd64"
	newerLinuxARM                     = "tool-v0.6.79-linux-arm64"
	linuxBinaryPattern                = "tool-{version}-linux-amd64"
	file7Zip20FlavorX64Linux          = "7zip-2.0-flavor-x64-linux.tar.gz"
	fileAArm64Zip                     = "a-arm64.zip"
	fileApp20Aarch64Rpm               = "app-2.0-aarch64.rpm"
	fileApp20Amd64Deb                 = "app_2.0_amd64.deb"
	fileAppAarch64Apk                 = "App-aarch64.apk"
	fileAppArm64V8AApk                = "App-arm64-v8a.apk"
	fileAppArmApk                     = "App-arm.apk"
	fileAppLinuxArm64Zip              = "app-linux-arm64.zip"
	fileAppLinuxX8664AppImage         = "app-linux-x86_64.AppImage"
	fileAppV1LinuxArm64Zip            = "App-v1-linux-arm64.zip"
	fileAppV1LinuxX8664Zip            = "App-v1-linux-x86_64.zip"
	fileAppV1WinAmd64Zip              = "App-v1-win-amd64.zip"
	fileAppV1WinArm64Zip              = "App-v1-win-arm64.zip"
	fileAppV2LinuxAmd64Zip            = "App-v2-linux-amd64.zip"
	fileAppV2LinuxArm64Zip            = "App-v2-linux-arm64.zip"
	fileAppV2WinAarch64Zip            = "App-v2-win-aarch64.zip"
	fileAppV2WinAarch64ZipSha256      = "App-v2-win-aarch64.zip.sha256"
	fileAppV2WinX64Zip                = "App-v2-win-x64.zip"
	fileAppV20Arm64V8ARelease         = "app-v2.0-arm64-v8a-release.APK"
	fileAppV20WinArm64Exe             = "App-v2.0-win-arm64.exe"
	fileAppVersionWinArm64Exe         = "app-{version}-win-arm64.exe"
	fileAppWin32SetupMSI              = "app-win32-setup.MSI"
	fileAppWinArm64Zip                = "app-win-arm64.zip"
	fileAppWinX64Zip                  = "app-win-x64.zip"
	fileAppX8664Apk                   = "App-x86_64.apk"
	fileDrawingSwarmWin117ZipZip      = "drawing-swarm-win11-7zip.zip"
	fileTestArmAppleDarwinTarXz       = "test-arm-apple-darwin.tar.xz"
	fileTestArmeabiV7ADebugApk        = "test-armeabi-v7a-debug.apk"
	fileTestWin64Exe                  = "test-win64.exe"
	fileToolArm64PcWindowsMsvcZip     = "tool-arm64-pc-windows-msvc.zip"
	fileToolX8664UnknownLinuxMuslTar  = "tool-x86-64-unknown-linux-musl.tar.zst"
	msgSV                             = "%s: %+v"
	msgSelectionOrderChangedResult    = "selection order changed result"
	msgUnknownConditionAccepted       = "unknown condition accepted"
	sample7Zip                        = "7zip"
	sample20                          = "2.0"
	sampleAARCH64                     = "AARCH64"
	sampleFlavor                      = "flavor"
	sampleGone                        = "gone"
	sampleJqJq17                      = "jq-jq-1.7"
	sampleJqJq171                     = "jq-jq-1.7.1"
	sampleLocalsendV1161              = "localsend-v1.16.1"
	sampleLocalsendV1170              = "localsend-v1.17.0"
	sampleMadeUp                      = "made-up"
	sampleRipgrep1410                 = "ripgrep-14.1.0"
	sampleRipgrep1411                 = "ripgrep-14.1.1"
	sampleStructuredFeatures7ZipTrimV = "7zip-{{trimV .Version}}-flavor-{{.Arch}}-{{.OS}}.{{.Format}}"
	sampleTarXz                       = "tar.xz"
	sampleTarZst                      = "tar.zst"
	sampleTest                        = "test"
	sampleTestdata                    = "testdata/"
	sampleV1                          = "v1"
	sampleZ                           = "z"
)
