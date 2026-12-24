package assetmatch

import (
	"slices"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	fixtureZFMInstaller              = "zfm-setup-0.4.2-amd64.exe"
	fixtureWinShunPrefix             = "WinShun-0.88.0-x64-"
	fixtureWinShunOcr                = "WinShun-ocr-ppocr-v6-ort1.30.0-x64.zip"
	fixtureOpenBoxPrefix             = "open-box-v0.1.513-linux-arm64"
	fixtureOpenBoxFull               = fixtureOpenBoxPrefix + extTarGz
	fixtureOpenBoxSetup              = "open-box-windows-0.1.513-x64-setup.exe"
	portableX64File                  = "app-1-x64-portable.zip"
	fixtureArkeWindowsPairsSetup     = "arke-0.12.3-setup.exe"
	windowsSetupFile                 = "tool-2-setup.exe"
	windowsARMSetupFile              = "tool-2-arm64-setup.exe"
	fixtureDBXStableAndLocaleBeta    = "DBX_0.6.79-beta.20261209.1_x64-setup.exe"
	fixtureDBXStableAndLocaleStable  = "DBX_0.6.79_x64-setup.exe"
	fixtureDBXStableAndLocaleEnglish = "DBX_0.6.79_x64_en-US.msi"
	fixtureNimbraInstallersSetup     = "Nimbra-Setup-0.1.58.exe"
	fixtureNimbraInstallersDmg       = "Nimbra-0.1.58.dmg"
	fixtureNimbraInstallersIntel     = "Nimbra-Intel-0.1.58.dmg"
	fixtureNimbraInstallersPkg       = "nimbra-bin-0.1.58-1-aarch64.pkg.tar.zst"
	plainDMG                         = "App-1.2.3.dmg"
	intelDMG                         = "App-Intel-1.2.3.dmg"
	untaggedDMG                      = "App.dmg"
	intelRepoLink                    = "https://github.com/intel/App/releases/download/v1.2.3/" + plainDMG
	intelDMGAlias                    = "App-Intel.dmg"
	betaDMG                          = "App-1.2.3-beta.1.dmg"
	macUniversalDMG                  = "App-mac-universal-1.2.3.dmg"
	macUniversalZip                  = "App-macos-universal2-1.2.3.zip"
	universalPkg                     = "App-universal2.pkg"
	universalZip                     = "App-universal.zip"
	macNativeZip                     = "App-mac-arm64-1.2.3.zip"
	macConflictingDMG                = "App-mac-universal-x64-1.2.3.dmg"
)

func sample(repo string, names ...string) github.Release {
	r := github.Release{Repo: repo}
	for i, name := range names {
		r.Assets = append(r.Assets, github.Asset{Name: name, ID: int64(i + indexStep), URL: urlGithubComExample + repo + testReleasesDownloadV1 + name})
	}
	return r
}

// Reversing the list must not turn a patch into an installation candidate.
func expect(t *testing.T, r github.Release, os, arch, want string) map[string]Match {
	t.Helper()
	var byName map[string]Match
	for range sampleCount2 {
		orig := slices.Clone(r.Assets)
		rows := Rank(r, os, arch)
		if !slices.Equal(r.Assets, orig) || len(rows) != len(orig) {
			t.Fatal(msgChangedOriginalRelease)
		}
		byName = map[string]Match{}
		for i, m := range rows {
			if !slices.Contains(orig, m.Asset) || m.Recommended != (m.Name == want) || (m.Recommended && i != firstIndex) || m.System == emptyString || m.Arch == emptyString {
				t.Fatalf(msgExpectedGot, want, m)
			}
			byName[m.Name] = m
		}
		if len(byName) != len(orig) || (want != emptyString && !byName[want].Recommended) {
			t.Fatal(byName)
		}
		slices.Reverse(r.Assets)
	}
	return byName
}

func TestZFM(t *testing.T) {
	r := sample(testZfm, testInstallPs1, testInstallSh, testPkgbuild, testSha256SumsTxt, testUpdateWindowsAmd64Json, testZfm0421X8664Rpm, testZfm042Arm64Dmg, testZfm042WindowsAmd64PortableZip, testZfm042WindowsAmd64TarGz, fixtureZFMInstaller, testZfm042Amd64Deb)
	rows := expect(t, r, systemWindows, archAmd64, fixtureZFMInstaller)
	if rows[testPkgbuild].Kind != Script || rows[testUpdateWindowsAmd64Json].Kind != Metadata || rows[testSha256SumsTxt].Kind != Checksum || rows[testZfm0421X8664Rpm].System != systemLinux || rows[testZfm042Amd64Deb].Arch != archAmd64 {
		t.Fatal(rows)
	}
	expect(t, r, systemDarwin, archArm64, testZfm042Arm64Dmg)
}

func TestWinShun(t *testing.T) {
	r := sample(testWinShun, fixtureWinShunPrefix+testDeltaFrom0870Zip, fixtureWinShunPrefix+testOfflineSetupExe, fixtureWinShunPrefix+testPortableZip, fixtureWinShunPrefix+testSetupExe, fixtureWinShunOcr)
	rows := expect(t, r, systemWindows, archAmd64, fixtureWinShunPrefix+testSetupExe)
	p, d := rows[fixtureWinShunPrefix+testPortableZip], rows[fixtureWinShunPrefix+testDeltaFrom0870Zip]
	if p.Kind != Portable || !p.Inferred || p.System != systemWindows || d.Kind != Delta || d.System != systemWindows || rows[fixtureWinShunOcr].Kind != Component || rows[fixtureWinShunPrefix+testOfflineSetupExe].Kind != Offline {
		t.Fatal(rows)
	}
}

func TestOpenBox(t *testing.T) {
	r := sample(testOpenBox, testOpenBoxV01513DockerLinuxArm64TarGz, fixtureOpenBoxPrefix+testAppTarGz, fixtureOpenBoxPrefix+testGeoTarGz, fixtureOpenBoxPrefix+testKernelTarGz, fixtureOpenBoxPrefix+testComponentsJson, fixtureOpenBoxFull, fixtureOpenBoxFull+extSha256, fixtureOpenBoxSetup, fixtureOpenBoxSetup+extSha256, testOpenBoxAndroid01513Apk, testMihomoV11934Openbox30SourceTarGz)
	rows := expect(t, r, systemLinux, archArm64, fixtureOpenBoxFull)
	for _, row := range rows {
		wantProgram := row.Name == fixtureOpenBoxSetup || row.Name == fixtureOpenBoxFull || row.Name == testOpenBoxAndroid01513Apk
		if row.Program() != wantProgram {
			t.Fatalf(msgUnexpectedProgram, row)
		}
	}
	if rows[fixtureOpenBoxFull].Companion != fixtureOpenBoxFull+extSha256 || rows[fixtureOpenBoxFull].SHA256() != emptyString || rows[fixtureOpenBoxSetup+extSha256].System != systemWindows {
		t.Fatal(rows)
	}
	expect(t, r, systemWindows, archAmd64, fixtureOpenBoxSetup)
}

func TestOnlyInferWithConsistentEvidence(t *testing.T) {
	r := sample(testApp, portableX64File, testApp1X64SetupExe, testApp1X64Dmg)
	if m := expect(t, r, systemLinux, archAmd64, emptyString)[portableX64File]; m.System != systemOther || m.Inferred {
		t.Fatal(m)
	}
	for _, name := range []string{testApp2X64SetupExe, testOther1X64SetupExe, testApp1Arm64SetupExe} {
		if m := Rank(sample(testApp, portableX64File, name), systemLinux, archAmd64)[firstIndex]; m.System != systemOther {
			t.Fatal(m)
		}
	}
	r = sample(testApp, testMysteryZip, testUnknownZip)
	r.Body = fixtureOnlyInferWithConsistentEvidence
	if m := expect(t, r, systemWindows, archAmd64, testMysteryZip)[testMysteryZip]; !m.Inferred {
		t.Fatal(m)
	}
	for _, notes := range []string{testWindowsArm64MysteryZipLinuxArm64MysteryZip, testWindowsArm64MysteryZipUnknownZip, testWindowsArm64MysteryZip, testWindowsArm64MysteryZipSha256} {
		r.Body = notes
		expect(t, r, systemWindows, archArm64, emptyString)
	}
}

func TestReleaseNotesCannotOverrideKnownPlatform(t *testing.T) {
	r := sample(testApp, testAppSetupExe)
	r.Body = testLinuxArm64AppSetupExe
	expect(t, r, systemWindows, archArm64, emptyString)
	r.Body = testWindowsArm64AppSetupExe
	expect(t, r, systemWindows, archArm64, testAppSetupExe)
}

const (
	mobileSampleAPK  = "net-sample.apk"
	mobileDebugAPK   = "sample-debug-arm64-v8a.APK"
	mobileArmv7APK   = "sample-armeabi-v7a-release.apk"
	mobileArmv7Alt   = "app_ARMEABI_V7A.apk"
	mobileX86APK     = "app-x86.apk"
	mobileX64APK     = "app-X86_64.apk"
	mobileSet        = "bundle.apks"
	mobileSplit      = "sample.xapk"
	mobileBundle     = "sample.aab"
	mobileIPA        = "sample-arm64.IPA"
	mobileIOSZip     = "sample-ios.zip"
	mobileAndroidZip = "sample-android-arm64v8.zip"
	mobileLinuxAPK   = "sing-box_linux_aarch64.apk"
	mobileOpenWrtAPK = "sing-box_openwrt_armv7.apk"
)

func TestMobileReleasePackages(t *testing.T) {
	for _, tc := range []struct {
		name, os, arch string
		kind           Kind
	}{
		{mobileSampleAPK, systemAndroid, systemOther, Installer},
		{mobileDebugAPK, systemAndroid, archArm64, Installer},
		{mobileArmv7APK, systemAndroid, tokenArmv7, Installer},
		{mobileArmv7Alt, systemAndroid, tokenArmv7, Installer},
		{mobileX86APK, systemAndroid, arch386, Installer},
		{mobileX64APK, systemAndroid, archAmd64, Installer},
		{mobileSet, systemAndroid, systemOther, Installer},
		{mobileSplit, systemAndroid, systemOther, Installer},
		{mobileBundle, systemAndroid, systemOther, Archive},
		{mobileIPA, systemIos, archArm64, Installer},
		{mobileIOSZip, systemIos, systemOther, Archive},
		{mobileAndroidZip, systemAndroid, archArm64, Archive},
		{mobileLinuxAPK, systemLinux, archArm64, Installer},
		{mobileOpenWrtAPK, systemOther, tokenArmv7, Installer},
	} {
		rows := Rank(sample(testTool, tc.name), systemWindows, archAmd64)
		m := rows[firstIndex]
		os, arch, auxiliary := DisplayTarget(m.Asset, emptyString, testTool)
		if m.System != tc.os || m.Arch != tc.arch || m.Kind != tc.kind || m.Candidate || m.Recommended || os != tc.os || tc.arch != systemOther && arch != tc.arch || auxiliary {
			t.Error(tc, m, os, arch, auxiliary)
		}
	}
	if m := Rank(sample(testTool, mobileSampleAPK+extSha256), systemWindows, archAmd64)[firstIndex]; m.Kind != Checksum || m.Program() {
		t.Fatal(m)
	}
}

func TestNoIncompleteOrWrongTarget(t *testing.T) {
	r := sample(testTool, testToolWinX64ExeSig, testToolWinX64Pdb, testToolWinX64SymbolsZip, testToolWinX64DeltaZip, testToolWinX64PluginZip, testToolWinX64DockerTarGz, testToolWinX64Json, testToolWinX64Sha256, testToolWinX64SourceZip, testToolWindowsArm64X64Zip, testToolWindowsX64LinuxZip, testToolAndroidX64Apk, testToolWinExe, testToolWin32X86Exe, testToolDarwinX8664Zip)
	for i := range r.Assets {
		r.Assets[i].Digest = sha256Prefix + strings.Repeat(testF, sampleCount64)
	}
	expect(t, r, systemWindows, archAmd64, emptyString)
}

func TestArkeWindowsPairs(t *testing.T) {
	var names []string
	for _, base := range []string{testArke0123Arm64, testArke0123, testArkeArm64, testArke} {
		for _, suffix := range []string{testSetupExeArkeWindowsPairs, extExe} {
			file := base + suffix
			names = append(names, file, file+extMinisig, file+extSha256)
		}
	}
	r := sample(testArke, append(names, testArke0123NotesMd, testInstallSh)...)
	r.Tag = testV0123
	rows := expect(t, r, systemWindows, archAmd64, fixtureArkeWindowsPairsSetup)
	for _, name := range []string{fixtureArkeWindowsPairsSetup, testArke0123Exe, testArkeSetupExe, testArkeExe} {
		m := rows[name]
		if !m.Inferred || m.Arch != archAmd64 || m.System != systemWindows || m.Companion != name+extSha256 {
			t.Fatal(m)
		}
		for _, suffix := range []string{extMinisig, extSha256} {
			if file := rows[name+suffix]; file.Arch != archAmd64 || file.System != systemWindows || file.Program() {
				t.Fatal(file)
			}
		}
	}
	expect(t, r, systemWindows, archArm64, testArke0123Arm64SetupExe)
	expect(t, r, systemLinux, archAmd64, emptyString)
}

func TestWindowsPairNeedsMatchingVariant(t *testing.T) {
	for _, other := range []string{testTool1Arm64SetupExe, testOther2Arm64SetupExe, testTool2Arm64Exe, windowsARMSetupFile + extSha256, testTool2Arm64SetupMsi, testTool2Arm64SetupZip, testTool2X86SetupExe} {
		expect(t, sample(testTool, windowsSetupFile, other), systemWindows, archAmd64, emptyString)
	}
	r := sample(testTool, windowsSetupFile, windowsARMSetupFile, testTool2X64SetupExe)
	if m := expect(t, r, systemWindows, archAmd64, testTool2X64SetupExe)[windowsSetupFile]; m.Arch != systemOther {
		t.Fatal(m)
	}
	r = sample(testTool, windowsSetupFile, windowsARMSetupFile)
	r.Body = testWindowsX86 + windowsSetupFile
	expect(t, r, systemWindows, archAmd64, emptyString)
	r.Body = emptyString
	for i := range r.Assets {
		r.Assets[i].Digest = sha256Prefix + strings.Repeat(testA, sampleCount64)
	}
	expect(t, r, systemWindows, archAmd64, emptyString)
	expect(t, sample(testTool, testToolSetupMsi, testToolSetupAarch64Msi), systemWindows, archAmd64, testToolSetupMsi)
}

func TestDBXStableAndLocale(t *testing.T) {
	r := sample(testDbx, fixtureDBXStableAndLocaleBeta, testDBX0679Beta202612091X64EnUSMsi, fixtureDBXStableAndLocaleEnglish, testDBX0679X64OfflineSetupExe, fixtureDBXStableAndLocaleStable, testDBX0679Arm64SetupExe)
	r.Tag = testV0679
	expect(t, r, systemWindows, archAmd64, fixtureDBXStableAndLocaleStable)
	for _, tc := range []struct{ lang, want string }{{languageChinese, fixtureDBXStableAndLocaleStable}, {languageEnglish, fixtureDBXStableAndLocaleEnglish}} {
		rows := RankForLanguage(r, systemWindows, archAmd64, tc.lang)
		if !rows[firstIndex].Recommended || rows[firstIndex].Name != tc.want {
			t.Fatal(rows)
		}
		for _, m := range rows {
			if m.Preview != strings.Contains(m.Name, testBeta) || (m.Name == fixtureDBXStableAndLocaleEnglish && m.Locale != testEnUS) {
				t.Fatal(m)
			}
		}
	}
	r.Tag = testV0679Beta202612091
	expect(t, r, systemWindows, archAmd64, fixtureDBXStableAndLocaleBeta)
}

func TestBuildQualifiers(t *testing.T) {
	for _, marker := range []string{testBeta, testAlpha2, testRC1, testPreview, testNightly, testDev} {
		r := sample(testApp, testApp20+marker+testX64SetupExe, testApp20X64PortableExe)
		r.Tag = testV20
		expect(t, r, systemWindows, archAmd64, r.Assets[secondIndex].Name)
		r.Assets = r.Assets[:sampleCount1]
		expect(t, r, systemWindows, archAmd64, emptyString)
		r.Prerelease = true
		expect(t, r, systemWindows, archAmd64, r.Assets[firstIndex].Name)
	}
	r := sample(testBeta, testBetaX64ZhTWMsi, testBetaX64EnUSMsi, testBetaX64ZhCNMsi, testBetaArm64ZhHansMsi)
	for _, tc := range []struct{ lang, want string }{{languageChinese, tokenZhCN}, {languageEnglish, testEnUS}} {
		rows := RankForLanguage(r, systemWindows, archAmd64, tc.lang)
		if !rows[firstIndex].Recommended || rows[firstIndex].Locale != tc.want || rows[firstIndex].Preview {
			t.Fatal(rows)
		}
	}
}

func TestNimbraInstallers(t *testing.T) {
	r := sample(sampleDesktop, fileNimbraSetupExe, fixtureNimbraInstallersSetup, fileNimbraDmg, fixtureNimbraInstallersDmg, fixtureNimbraInstallersIntel, fixtureNimbraInstallersPkg, fixtureNimbraInstallersPkg+extSig, sampleAptReleaseGpg,
		sampleAptInRelease, sampleAptPackagesArm64, sampleArchAarch64NimbraDb, fileRpmX8664AbcPrimaryXmlGz)
	r.Tag = sampleV0158
	for i, digit := range []string{testA, testA, sampleB, sampleB, sampleC} {
		r.Assets[i].Digest = sha256Prefix + strings.Repeat(digit, sampleCount64)
	}
	for _, arch := range []string{archAmd64, archArm64} {
		rows := expect(t, r, systemWindows, arch, emptyString)
		if !rows[fixtureNimbraInstallersSetup].Candidate || rows[fixtureNimbraInstallersSetup].Arch != systemOther || rows[fileNimbraSetupExe].AliasOf != fixtureNimbraInstallersSetup || Rank(r, systemWindows, arch)[firstIndex].Name != fixtureNimbraInstallersSetup {
			t.Fatal(rows[fixtureNimbraInstallersSetup], rows[fileNimbraSetupExe])
		}
		for _, asset := range r.Assets[ninthIndex:] {
			if rows[asset.Name].Kind != Metadata {
				t.Fatal(rows[asset.Name])
			}
		}
		if rows[fixtureNimbraInstallersPkg].LinuxFormat != tokenArchLinux || rows[fixtureNimbraInstallersPkg].System != systemLinux || rows[fixtureNimbraInstallersPkg].Kind != Installer || rows[fixtureNimbraInstallersPkg+extSig].Kind != Signature || rows[sampleAptReleaseGpg].Kind != Signature {
			t.Fatal(rows[fixtureNimbraInstallersPkg], rows[fixtureNimbraInstallersPkg+extSig], rows[sampleAptReleaseGpg])
		}
	}
	expect(t, r, systemDarwin, archAmd64, fixtureNimbraInstallersIntel)
	rows := expect(t, r, systemDarwin, archArm64, fixtureNimbraInstallersDmg)
	if !rows[fixtureNimbraInstallersDmg].Inferred || rows[fileNimbraDmg].AliasOf != fixtureNimbraInstallersDmg || rows[fileNimbraDmg].Arch != archArm64 {
		t.Fatal(rows[fixtureNimbraInstallersDmg], rows[fileNimbraDmg])
	}
	r.Assets = append(r.Assets, github.Asset{Name: fileNimbraUniversalDmg})
	if got := expect(t, r, systemDarwin, archArm64, fileNimbraUniversalDmg)[fixtureNimbraInstallersDmg]; got.Inferred {
		t.Fatal(got)
	}
}

func TestMacUniversalRecommendation(t *testing.T) {
	for _, name := range []string{fileNimbraUniversalDmg, universalPkg} {
		for _, cpu := range []string{archArm64, archAmd64} {
			rows := expect(t, sample(testApp, name), systemDarwin, cpu, name)
			os, arch, auxiliary := DisplayTarget(rows[name].Asset, emptyString, testApp)
			if !rows[name].MacUniversal || os != systemDarwin || arch != archUniversal || auxiliary {
				t.Fatal(name, cpu, rows[name], os, arch)
			}
		}
	}
	expect(t, sample(testApp, universalZip), systemDarwin, archArm64, emptyString)
	r := sample(testApp, macUniversalDMG, macUniversalZip, macUniversalDMG+extSig)
	for _, cpu := range []string{archArm64, archAmd64} {
		rows := expect(t, r, systemDarwin, cpu, macUniversalDMG)
		for _, m := range rows {
			if !m.MacUniversal || m.Arch != systemOther {
				t.Fatal(m)
			}
		}
	}
	expect(t, r, systemLinux, archAmd64, emptyString)
	r.Assets = append(r.Assets, github.Asset{Name: macNativeZip})
	expect(t, r, systemDarwin, archArm64, macNativeZip)
	expect(t, r, systemDarwin, archAmd64, macUniversalDMG)
	expect(t, sample(testApp, plainDMG, macConflictingDMG), systemDarwin, archArm64, emptyString)
}

func TestMacPairRespectsIntelNotes(t *testing.T) {
	r := sample(testApp, plainDMG, fileAppIntel123Dmg)
	r.Tag = sampleV123
	r.Assets[firstIndex].Digest = sha256Prefix + strings.Repeat(testA, sampleCount64)
	r.Assets[secondIndex].Digest = sha256Prefix + strings.Repeat(sampleB, sampleCount64)
	for _, label := range []string{sampleMacOSIntel, sampleINTEL, sampleIntelAppleSilicon} {
		r.Body = label + sampleTestMacPairRespectsIntelNotes + plainDMG
		if m := expect(t, r, systemDarwin, archArm64, emptyString)[plainDMG]; m.Arch == archArm64 {
			t.Fatal(label, m)
		}
	}
	r.Body = fileMacOSIntelAppIntel123
	expect(t, r, systemDarwin, archArm64, plainDMG)

	// The product name itself is not an architecture hint.
	r = sample(tokenIntel, fileIntel123Dmg)
	r.Body = fileMacOSIntel123Dmg
	expect(t, r, systemDarwin, archAmd64, emptyString)
}

func TestMacPairIncludesAllProgramDMGs(t *testing.T) {
	for _, tc := range []struct {
		extra string
		kind  Kind
		want  string
	}{
		{fileApp123OfflineDmg, Offline, emptyString},
		{fileApp123PortableDMG, Portable, emptyString},
		{fileApp123DebugDmg, Debug, plainDMG},
	} {
		t.Run(tc.extra, func(t *testing.T) {
			r := sample(testApp, plainDMG, intelDMG, tc.extra)
			r.Tag = sampleV123
			for i, digit := range []string{testA, sampleB, sampleC} {
				r.Assets[i].Digest = sha256Prefix + strings.Repeat(digit, sampleCount64)
			}
			rows := expect(t, r, systemDarwin, archArm64, tc.want)
			if rows[tc.extra].Kind != tc.kind || rows[plainDMG].Inferred != (tc.want == plainDMG) {
				t.Fatal(rows)
			}
			expect(t, r, systemDarwin, archAmd64, intelDMG)
		})
	}
}

func TestNoteHintsIgnoreParenthesesInLinkTitles(t *testing.T) {
	for _, title := range []string{
		sampleMacOSAppleSiliconIntel,
		sampleMacOSAppleSiliconIntelRaw,
		sampleMacOSUniversalAppleSiliconIntel,
		sampleMacOSAppleSiliconIntelRaw2,
	} {
		t.Run(title, func(t *testing.T) {
			r := sample(testApp, untaggedDMG)
			r.Body = jsonNoteHintsIgnoreParenthesesInLinkTitlesMacOS + untaggedDMG + space + title + symbolU0029
			expect(t, r, systemDarwin, archAmd64, emptyString)
			expect(t, r, systemDarwin, archArm64, emptyString)
			r.Body += sampleARM64
			expect(t, r, systemDarwin, archArm64, untaggedDMG)
			r.Body = jsonNoteHintsIgnoreParenthesesInLinkTitlesMacOSIntelHttps + untaggedDMG + space + title + symbolU0029
			expect(t, r, systemDarwin, archAmd64, untaggedDMG)
		})
	}
}

func TestNoteHintsIgnoreLinkDestinations(t *testing.T) {
	r := sample(testApp, plainDMG)
	for _, body := range []string{
		jsonNoteHintsIgnoreParenthesesInLinkTitlesMacOS + intelRepoLink + symbolU0029,
		sampleMacOS + intelRepoLink + symbolU003E,
		jsonNoteHintsIgnoreLinkDestinationsMacOSIntel + plainDMG + symbolU0029,
		jsonNoteHintsIgnoreLinkDestinationsMacOSHttpsExample + plainDMG + symbolU0029,
		jsonNoteHintsIgnoreLinkDestinationsMacOSHttpsExamplePrefix + plainDMG + sampleIntel,
		jsonNoteHintsIgnoreLinkDestinationsMacOSHttpsExamplePrefix + plainDMG + urlGithubComIntel,
	} {
		r.Body = body
		expect(t, r, systemDarwin, archAmd64, emptyString)
	}
	for _, body := range []string{
		jsonNoteHintsIgnoreLinkDestinationsMacOSAppleSilicon + intelRepoLink + symbolU0029,
		sampleARM64MacOS + intelRepoLink + samplePlatformIntelX64,
		sampleMacOSArm64 + intelRepoLink,
		jsonNoteHintsIgnoreLinkDestinationsARM64HttpsGithub,
	} {
		r.Body = body
		expect(t, r, systemDarwin, archArm64, plainDMG)
	}
	r = sample(testApp, plainDMG, fileOtherDmg)
	r.Body = jsonNoteHintsIgnoreLinkDestinationsARM64 + intelRepoLink + urlExampleComOtherDmg
	expect(t, r, systemDarwin, archArm64, emptyString)
	r.Body = jsonNoteHintsIgnoreLinkDestinationsARM64HttpsExample + plainDMG + pathOtherDmg
	expect(t, r, systemDarwin, archArm64, fileOtherDmg)
	r = sample(testApp, fileAppDesktopDmg)
	r.Body = jsonNoteHintsIgnoreLinkDestinationsMacOSARM64Https
	expect(t, r, systemDarwin, archArm64, fileAppDesktopDmg)
}

func TestMacPairChecksAliasHints(t *testing.T) {
	r := sample(testApp, plainDMG, intelDMG, intelDMGAlias, fileAppDmg)
	r.Tag = sampleV123
	for i, digit := range []string{testA, sampleB, sampleB, testA} {
		r.Assets[i].Digest = sha256Prefix + strings.Repeat(digit, sampleCount64)
	}
	for _, body := range []string{sampleMacOSARM64 + intelDMGAlias, fileLinuxAppDmg} {
		r.Body = body
		rows := expect(t, r, systemDarwin, archArm64, emptyString)
		if rows[intelDMGAlias].AliasOf != intelDMG || rows[fileAppDmg].AliasOf != plainDMG || rows[plainDMG].Inferred {
			t.Fatal(body, rows)
		}
	}
	r.Body = sampleMacOSX64 + intelDMGAlias + fileNmacOSAppDmg
	expect(t, r, systemDarwin, archArm64, plainDMG)
}

func TestInstallerAliasUsesWholeTag(t *testing.T) {
	for _, tc := range []struct{ tag, alias, primary string }{
		{sampleV1231, fileAppSetupExe, fileAppSetup1231Exe},
		{sampleV123Beta1, fileAppSetupBetaExe, fileAppV123Beta1Setup},
		{sampleV1231, fileAppSetup12310Exe, fileApp1231SetupExe},
		{sampleV1231, fileAppSetup11231Exe, fileAppSetupV1231Exe},
	} {
		r := sample(testApp, tc.alias, tc.primary)
		r.Tag = tc.tag
		for i := range r.Assets {
			r.Assets[i].Digest = sha256Prefix + strings.Repeat(testA, sampleCount64)
		}
		for range sampleCount2 {
			rows := Rank(r, systemWindows, archAmd64)
			if rows[firstIndex].Name != tc.primary || !rows[firstIndex].Candidate || rows[secondIndex].AliasOf != tc.primary {
				t.Errorf(msgTagSExpectedSToBeThe, tc.tag, tc.primary, rows[firstIndex].Name)
			}
			slices.Reverse(r.Assets)
		}
	}
	r := sample(testApp, betaDMG, fileAppIntel123Beta1)
	r.Tag = sampleV123Beta1
	r.Assets[firstIndex].Digest = sha256Prefix + strings.Repeat(testA, sampleCount64)
	r.Assets[secondIndex].Digest = sha256Prefix + strings.Repeat(sampleB, sampleCount64)
	expect(t, r, systemDarwin, archArm64, betaDMG)
}

func TestUncertainInstallersStaySeparate(t *testing.T) {
	r := sample(sampleDesktop, fileAppSetupExe, fileAppSetup123Exe, fileApp123Dmg, fileAppIntel123Dmg)
	r.Tag = sampleV123
	for pass := sampleCount0; pass < wantCount2; pass++ {
		for _, m := range expect(t, r, systemWindows, archAmd64, emptyString) {
			if m.Candidate || m.AliasOf != emptyString {
				t.Fatal(m)
			}
		}
		expect(t, r, systemDarwin, archArm64, emptyString)
		for i := range r.Assets {
			r.Assets[i].Digest = sha256Prefix + strings.Repeat(testA, sampleCount64)
		}
		r.Assets[firstIndex].Size = sampleBytes100
	}
}

const (
	fileApp123DebugDmg                                         = "App-1.2.3-debug.dmg"
	fileApp123Dmg                                              = "App-1.2.3.dmg"
	fileApp123OfflineDmg                                       = "App-1.2.3-offline.dmg"
	fileApp123PortableDMG                                      = "App-1.2.3-portable.DMG"
	fileApp1231SetupExe                                        = "App_1.2.3-1_Setup.exe"
	fileAppDesktopDmg                                          = "App (desktop).dmg"
	fileAppDmg                                                 = "App.dmg"
	fileAppIntel123Beta1                                       = "App-Intel-1.2.3-beta.1.dmg"
	fileAppIntel123Dmg                                         = "App-Intel-1.2.3.dmg"
	fileAppSetup123Exe                                         = "App-Setup-1.2.3.exe"
	fileAppSetup1231Exe                                        = "App-Setup-1.2.3-1.exe"
	fileAppSetup11231Exe                                       = "App-Setup-11.2.3-1.exe"
	fileAppSetup12310Exe                                       = "App-Setup-1.2.3-10.exe"
	fileAppSetupBetaExe                                        = "App-Setup-beta.exe"
	fileAppSetupExe                                            = "App-Setup.exe"
	fileAppSetupV1231Exe                                       = "App-Setup-v1.2.3-1.exe"
	fileAppV123Beta1Setup                                      = "App-v1.2.3-beta.1-Setup.exe"
	fileIntel123Dmg                                            = "Intel-1.2.3.dmg"
	fileLinuxAppDmg                                            = "Linux | App.dmg"
	fileMacOSIntel123Dmg                                       = "macOS | Intel-1.2.3.dmg"
	fileMacOSIntelAppIntel123                                  = "macOS Intel | App-Intel-1.2.3.dmg"
	fileNimbraDmg                                              = "Nimbra.dmg"
	fileNimbraSetupExe                                         = "Nimbra-Setup.exe"
	fileNimbraUniversalDmg                                     = "Nimbra-universal.dmg"
	fileNmacOSAppDmg                                           = "\nmacOS | App.dmg"
	fileOtherDmg                                               = "Other.dmg"
	fileRpmX8664AbcPrimaryXmlGz                                = "rpm-x86_64-abc-primary.xml.gz"
	jsonNoteHintsIgnoreLinkDestinationsARM64                   = "[ARM64]("
	jsonNoteHintsIgnoreLinkDestinationsARM64HttpsExample       = "[ARM64](https://example.com/"
	jsonNoteHintsIgnoreLinkDestinationsARM64HttpsGithub        = "[ARM64](https://github.com/intel/App/App%2D1.2.3.dmg)"
	jsonNoteHintsIgnoreLinkDestinationsMacOSARM64Https         = "[macOS ARM64](https://example.com/App%20%28desktop%29.dmg)"
	jsonNoteHintsIgnoreLinkDestinationsMacOSAppleSilicon       = "[macOS Apple Silicon]("
	jsonNoteHintsIgnoreLinkDestinationsMacOSHttpsExample       = "[macOS](https://example.com/build(1)/intel/"
	jsonNoteHintsIgnoreLinkDestinationsMacOSHttpsExamplePrefix = "[macOS](https://example.com/"
	jsonNoteHintsIgnoreLinkDestinationsMacOSIntel              = "[macOS](../intel/"
	jsonNoteHintsIgnoreParenthesesInLinkTitlesMacOS            = "[macOS]("
	jsonNoteHintsIgnoreParenthesesInLinkTitlesMacOSIntelHttps  = "[macOS Intel](https://example.com/"
	msgTagSExpectedSToBeThe                                    = "tag %s: expected %s to be the primary installer, got %s"
	pathOtherDmg                                               = "/Other.dmg)"
	sampleARM64                                                = " ARM64"
	sampleARM64MacOS                                           = "ARM64 | [macOS]("
	sampleAptInRelease                                         = "apt-InRelease"
	sampleAptPackagesArm64                                     = "apt-Packages-arm64"
	sampleAptReleaseGpg                                        = "apt-Release.gpg"
	sampleArchAarch64NimbraDb                                  = "arch-aarch64-nimbra.db"
	sampleDesktop                                              = "desktop"
	sampleINTEL                                                = "INTEL"
	sampleIntel                                                = " \"Intel\")"
	sampleIntelAppleSilicon                                    = "Intel / Apple Silicon"
	sampleMacOS                                                = "macOS <"
	sampleMacOSARM64                                           = "macOS ARM64 | "
	sampleMacOSAppleSiliconIntel                               = `"macOS (Apple Silicon) / Intel"`
	sampleMacOSAppleSiliconIntelRaw                            = `'macOS (Apple Silicon) / Intel'`
	sampleMacOSAppleSiliconIntelRaw2                           = `(macOS \(Apple Silicon\) / Intel)`
	sampleMacOSArm64                                           = "macOS arm64 "
	sampleMacOSIntel                                           = "macOS Intel"
	sampleMacOSUniversalAppleSiliconIntel                      = `"macOS \"Universal\" (Apple Silicon) / Intel"`
	sampleMacOSX64                                             = "macOS x64 | "
	samplePlatformIntelX64                                     = "?platform=intel#x64)"
	sampleTestMacPairRespectsIntelNotes                        = " | "
	sampleV123                                                 = "v1.2.3"
	sampleV123Beta1                                            = "v1.2.3-beta.1"
	sampleV0158                                                = "v0.1.58"
	sampleV1231                                                = "v1.2.3-1"
	symbolU003E                                                = ">"
	symbolU0029                                                = ")"
	urlExampleComOtherDmg                                      = ") [other](https://example.com/Other.dmg)"
	urlGithubComIntel                                          = ") https://github.com/intel/"
)
