package assetmatch

import (
	"math"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

func TestSubscriptionKeywordModes(t *testing.T) {
	r := github.Release{Assets: []github.Asset{
		{ID: sampleID1, Name: fileAppArm64V8AApkPreview},
		{ID: sampleID2, Name: fileAppV8ATarGz},
		{ID: sampleID3, Name: fileAppArm64DebugApk},
		{ID: sampleID4, Name: fileAppArm64Zip},
	}}
	rule := Rule{ID: sampleMobile, Enabled: true, Extension: sampleAPK, OtherExtensions: []string{extTarGz, formatAPK}, Include: []string{archArm64, tokenV8A}, Exclude: []string{tokenDebug}, Policy: All}
	check := func(count, conflicts int) {
		t.Helper()
		p, err := MatchSubscription(r, []Rule{rule}, true)
		if err != nil || p.Count != count || len(p.Matches) != count+conflicts {
			t.Fatal(p, err)
		}
	}
	check(sampleCount1, sampleCount0)
	rule.AnyKeyword = true
	check(sampleCount2, sampleCount0)
	rule.Policy = Unique
	check(sampleCount0, sampleCount2)
	rule.OtherExtensions = nil
	check(sampleCount1, sampleCount0)
	rule.OtherExtensions = []string{formatDot}
	if _, err := NormalizeRules([]Rule{rule}); err == nil {
		t.Fatal(msgInvalidAdditionalFormatAccepted)
	}
}

func TestSubscriptionNames(t *testing.T) {
	for _, tc := range []struct {
		name, ext, in, out string
		want               bool
	}{
		{fileApp251Arm64Dmg, extDmg, archArm64, emptyString, true},
		{fileApp251Aarch64Dmg, extDmg, archArm64, emptyString, false},
		{fileApp251Arm64DmgSha256, formatDMG, archArm64, emptyString, false},
		{fileAppArm64V8AAPK, formatAPK, tokenV8A, emptyString, true},
		{fileAppArmeabiV7AApk, formatAPK, tokenV7A, emptyString, true},
		{fileAppV8ADebugApk, formatAPK, tokenV8A, tokenDebug, false},
		{fileAppLinuxX64TarGz, fileTarGz, sampleLinuxX64, emptyString, true},
		{fileAppLinuxX64TarGz, sampleGz, sampleLinuxX64, emptyString, false},
		{fileAppLinuxTarGz, fileTarGz, sampleLinuxX64, emptyString, false},
		{fileAppWindowsX64PortableZip, sampleZip, sampleWindowsX64, tokenPortable, false},
		{fileAppArm64Apk, formatAPK, archArm, emptyString, true},
	} {
		p, err := MatchSubscription(github.Release{Assets: []github.Asset{{ID: sampleID1, Name: tc.name}}}, []Rule{{ID: sampleR, Enabled: true, Policy: All, Extension: tc.ext, Include: Keywords(tc.in), Exclude: Keywords(tc.out)}}, true)
		if err != nil || (p.Count == wantCount1) != tc.want || len(p.Unmatched)+p.Count != wantCount1 {
			t.Error(tc, p, err)
		}
	}
}

func TestSubscriptionUnion(t *testing.T) {
	r := github.Release{Assets: []github.Asset{{ID: sampleID1, Name: fileAppV8AApk, Size: sampleBytes3}, {ID: sampleID2, Name: fileAppV7AApk, Size: sampleBytes2}, {ID: sampleID1, Name: fileAppV8AApk, Size: sampleBytes3}}}
	rules := []Rule{{ID: testA, Enabled: true, Extension: formatAPK, Policy: Unique}, {ID: sampleB, Enabled: true, Policy: All, Include: Keywords(tokenV8A)}, {ID: sampleC, Enabled: true, Policy: Unique, Include: Keywords(tokenV8A)}}
	p, e := MatchSubscription(r, rules, true)
	if e != nil || len(p.Matches) != wantCount2 || p.Count != wantCount1 || p.Bytes != sampleBytes3 || p.Matches[firstIndex].Asset.ID != sampleID2 || len(p.Matches[secondIndex].Rules) != wantCount2 || len(p.Matches[secondIndex].Conflicts) != singleItem {
		t.Fatal(p, e)
	}
	p, e = MatchSubscription(r, rules[thirdIndex:], false)
	if e != nil || p.Complete || p.Count != wantCount0 || len(p.Matches) != singleItem || len(p.Unmatched) > emptyCount {
		t.Fatal(p, e)
	}
	r.Assets = r.Assets[:sampleCount2]
	r.Assets[firstIndex].Size = math.MaxInt64
	rules[firstIndex].Policy = All
	p, e = MatchSubscription(r, rules, true)
	if e != nil || !p.Overflow {
		t.Fatal(p, e)
	}
}

const (
	fileApp251Aarch64Dmg               = "App-2.5.1-aarch64.dmg"
	fileApp251Arm64Dmg                 = "App-2.5.1-arm64.dmg"
	fileApp251Arm64DmgSha256           = "App-2.5.1-arm64.dmg.sha256"
	fileAppArm64DebugApk               = "app-arm64-debug.apk"
	fileAppArm64V8AAPK                 = "App-arm64-v8a.APK"
	fileAppArm64V8AApkPreview          = "app-arm64-v8a.apk"
	fileAppArm64Zip                    = "app-arm64.zip"
	fileAppArmeabiV7AApk               = "App-armeabi-v7a.apk"
	fileAppLinuxTarGz                  = "App-linux.tar.gz"
	fileAppLinuxX64TarGz               = "App-linux-x64.tar.gz"
	fileAppV7AApk                      = "app-v7a.apk"
	fileAppV8AApk                      = "app-v8a.apk"
	fileAppV8ADebugApk                 = "App-v8a-debug.apk"
	fileAppV8ATarGz                    = "app-v8a.tar.gz"
	fileAppWindowsX64PortableZip       = "App-windows-x64-portable.zip"
	msgInvalidAdditionalFormatAccepted = "invalid additional format accepted"
	sampleAPK                          = "APK"
	sampleGz                           = "gz"
	sampleLinuxX64                     = "linux,x64"
	sampleMobile                       = "mobile"
	sampleR                            = "r"
	sampleWindowsX64                   = "windows,x64"
)
