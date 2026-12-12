package assetmatch

import (
	"slices"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

func sample(repo string, names ...string) github.Release {
	r := github.Release{Repo: repo}
	for i, name := range names {
		r.Assets = append(r.Assets, github.Asset{Name: name, ID: int64(i + 1), URL: urlGithubComExample + repo + testReleasesDownloadV1 + name})
	}
	return r
}

// Reversing the list must not turn a patch into an installation candidate.
func expect(t *testing.T, r github.Release, os, arch, want string) map[string]Match {
	t.Helper()
	var byName map[string]Match
	for range 2 {
		orig := slices.Clone(r.Assets)
		rows := Rank(r, os, arch)
		if !slices.Equal(r.Assets, orig) || len(rows) != len(orig) {
			t.Fatal(msgChangedOriginalRelease)
		}
		byName = map[string]Match{}
		for i, m := range rows {
			if !slices.Contains(orig, m.Asset) || m.Recommended != (m.Name == want) || (m.Recommended && i != 0) || m.System == emptyString || m.Arch == emptyString {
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
	const installer = "zfm-setup-0.4.2-amd64.exe"
	r := sample(testZfm, testInstallPs1, testInstallSh, testPkgbuild, testSha256SumsTxt, testUpdateWindowsAmd64Json, testZfm0421X8664Rpm, testZfm042Arm64Dmg, testZfm042WindowsAmd64PortableZip, testZfm042WindowsAmd64TarGz, installer, testZfm042Amd64Deb)
	rows := expect(t, r, systemWindows, archAmd64, installer)
	if rows[testPkgbuild].Kind != Script || rows[testUpdateWindowsAmd64Json].Kind != Metadata || rows[testSha256SumsTxt].Kind != Checksum || rows[testZfm0421X8664Rpm].System != systemLinux || rows[testZfm042Amd64Deb].Arch != archAmd64 {
		t.Fatal(rows)
	}
	expect(t, r, systemDarwin, archArm64, testZfm042Arm64Dmg)
}

func TestWinShun(t *testing.T) {
	const prefix = "WinShun-0.88.0-x64-"
	const ocr = "WinShun-ocr-ppocr-v6-ort1.30.0-x64.zip"
	r := sample(testWinShun, prefix+testDeltaFrom0870Zip, prefix+testOfflineSetupExe, prefix+testPortableZip, prefix+testSetupExe, ocr)
	rows := expect(t, r, systemWindows, archAmd64, prefix+testSetupExe)
	p, d := rows[prefix+testPortableZip], rows[prefix+testDeltaFrom0870Zip]
	if p.Kind != Portable || !p.Inferred || p.System != systemWindows || d.Kind != Delta || d.System != systemWindows || rows[ocr].Kind != Component || rows[prefix+testOfflineSetupExe].Kind != Offline {
		t.Fatal(rows)
	}
}

func TestOpenBox(t *testing.T) {
	const prefix = "open-box-v0.1.513-linux-arm64"
	const full = prefix + ".tar.gz"
	const setup = "open-box-windows-0.1.513-x64-setup.exe"
	r := sample(testOpenBox, testOpenBoxV01513DockerLinuxArm64TarGz, prefix+testAppTarGz, prefix+testGeoTarGz, prefix+testKernelTarGz, prefix+testComponentsJson, full, full+extSha256, setup, setup+extSha256, testOpenBoxAndroid01513Apk, testMihomoV11934Openbox30SourceTarGz)
	rows := expect(t, r, systemLinux, archArm64, full)
	for _, row := range rows {
		if row.Name != setup && row.Name != full && row.Program() {
			t.Fatalf(msgUnexpectedProgram, row)
		}
	}
	if rows[full].Companion != full+extSha256 || rows[full].SHA256() != emptyString || rows[setup+extSha256].System != systemWindows {
		t.Fatal(rows)
	}
	expect(t, r, systemWindows, archAmd64, setup)
}

func TestOnlyInferWithConsistentEvidence(t *testing.T) {
	const p = "app-1-x64-portable.zip"
	r := sample(testApp, p, testApp1X64SetupExe, testApp1X64Dmg)
	if m := expect(t, r, systemLinux, archAmd64, emptyString)[p]; m.System != systemOther || m.Inferred {
		t.Fatal(m)
	}
	for _, name := range []string{testApp2X64SetupExe, testOther1X64SetupExe, testApp1Arm64SetupExe} {
		if m := Rank(sample(testApp, p, name), systemLinux, archAmd64)[0]; m.System != systemOther {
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

func TestNoIncompleteOrWrongTarget(t *testing.T) {
	r := sample(testTool, testToolWinX64ExeSig, testToolWinX64Pdb, testToolWinX64SymbolsZip, testToolWinX64DeltaZip, testToolWinX64PluginZip, testToolWinX64DockerTarGz, testToolWinX64Json, testToolWinX64Sha256, testToolWinX64SourceZip, testToolWindowsArm64X64Zip, testToolWindowsX64LinuxZip, testToolAndroidX64Apk, testToolWinExe, testToolWin32X86Exe, testToolDarwinX8664Zip)
	for i := range r.Assets {
		r.Assets[i].Digest = sha256Prefix + strings.Repeat(testF, 64)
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
	const setup = "arke-0.12.3-setup.exe"
	rows := expect(t, r, systemWindows, archAmd64, setup)
	for _, name := range []string{setup, testArke0123Exe, testArkeSetupExe, testArkeExe} {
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
	const file = "tool-2-setup.exe"
	const arm = "tool-2-arm64-setup.exe"
	for _, other := range []string{testTool1Arm64SetupExe, testOther2Arm64SetupExe, testTool2Arm64Exe, arm + extSha256, testTool2Arm64SetupMsi, testTool2Arm64SetupZip, testTool2X86SetupExe} {
		expect(t, sample(testTool, file, other), systemWindows, archAmd64, emptyString)
	}
	r := sample(testTool, file, arm, testTool2X64SetupExe)
	if m := expect(t, r, systemWindows, archAmd64, testTool2X64SetupExe)[file]; m.Arch != systemOther {
		t.Fatal(m)
	}
	r = sample(testTool, file, arm)
	r.Body = testWindowsX86 + file
	expect(t, r, systemWindows, archAmd64, emptyString)
	r.Body = emptyString
	for i := range r.Assets {
		r.Assets[i].Digest = sha256Prefix + strings.Repeat(testA, 64)
	}
	expect(t, r, systemWindows, archAmd64, emptyString)
	expect(t, sample(testTool, testToolSetupMsi, testToolSetupAarch64Msi), systemWindows, archAmd64, testToolSetupMsi)
}

func TestDBXStableAndLocale(t *testing.T) {
	const beta = "DBX_0.6.79-beta.20261209.1_x64-setup.exe"
	const stable = "DBX_0.6.79_x64-setup.exe"
	const english = "DBX_0.6.79_x64_en-US.msi"
	r := sample(testDbx, beta, testDBX0679Beta202612091X64EnUSMsi, english, testDBX0679X64OfflineSetupExe, stable, testDBX0679Arm64SetupExe)
	r.Tag = testV0679
	expect(t, r, systemWindows, archAmd64, stable)
	for _, tc := range []struct{ lang, want string }{{languageChinese, stable}, {languageEnglish, english}} {
		rows := RankForLanguage(r, systemWindows, archAmd64, tc.lang)
		if !rows[0].Recommended || rows[0].Name != tc.want {
			t.Fatal(rows)
		}
		for _, m := range rows {
			if m.Preview != strings.Contains(m.Name, testBeta) || (m.Name == english && m.Locale != testEnUS) {
				t.Fatal(m)
			}
		}
	}
	r.Tag = testV0679Beta202612091
	expect(t, r, systemWindows, archAmd64, beta)
}

func TestBuildQualifiers(t *testing.T) {
	for _, marker := range []string{testBeta, testAlpha2, testRC1, testPreview, testNightly, testDev} {
		r := sample(testApp, testApp20+marker+testX64SetupExe, testApp20X64PortableExe)
		r.Tag = testV20
		expect(t, r, systemWindows, archAmd64, r.Assets[1].Name)
		r.Assets = r.Assets[:1]
		expect(t, r, systemWindows, archAmd64, emptyString)
		r.Prerelease = true
		expect(t, r, systemWindows, archAmd64, r.Assets[0].Name)
	}
	r := sample(testBeta, testBetaX64ZhTWMsi, testBetaX64EnUSMsi, testBetaX64ZhCNMsi, testBetaArm64ZhHansMsi)
	for _, tc := range []struct{ lang, want string }{{languageChinese, tokenZhCN}, {languageEnglish, testEnUS}} {
		rows := RankForLanguage(r, systemWindows, archAmd64, tc.lang)
		if !rows[0].Recommended || rows[0].Locale != tc.want || rows[0].Preview {
			t.Fatal(rows)
		}
	}
}
