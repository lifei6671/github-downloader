package assetmatch

// match_test.go
const (
	fixtureOnlyInferWithConsistentEvidence         = "| Windows x86_64 | [Download](https://example.com/mystery.zip) |"
	msgChangedOriginalRelease                      = "changed original release"
	msgExpectedGot                                 = "expected %q, got %+v"
	msgUnexpectedProgram                           = "unexpected program %+v"
	sha256Prefix                                   = "sha256:"
	testA                                          = "a"
	testAlpha2                                     = "Alpha2"
	testApp                                        = "app"
	testApp1Arm64SetupExe                          = "app-1-arm64-setup.exe"
	testApp1X64Dmg                                 = "app-1-x64.dmg"
	testApp1X64SetupExe                            = "app-1-x64-setup.exe"
	testApp20                                      = "app-2.0-"
	testApp20X64PortableExe                        = "app-2.0-x64-portable.exe"
	testApp2X64SetupExe                            = "app-2-x64-setup.exe"
	testAppSetupExe                                = "app-setup.exe"
	testAppTarGz                                   = "-app.tar.gz"
	testArke                                       = "arke"
	testArke0123                                   = "arke-0.12.3"
	testArke0123Arm64                              = "arke-0.12.3-arm64"
	testArke0123Arm64SetupExe                      = "arke-0.12.3-arm64-setup.exe"
	testArke0123Exe                                = "arke-0.12.3.exe"
	testArke0123NotesMd                            = "arke-0.12.3-notes.md"
	testArkeArm64                                  = "arke-arm64"
	testArkeExe                                    = "arke.exe"
	testArkeSetupExe                               = "arke-setup.exe"
	testBeta                                       = "beta"
	testBetaArm64ZhHansMsi                         = "beta-arm64-zh-Hans.msi"
	testBetaX64EnUSMsi                             = "beta-x64-en_US.msi"
	testBetaX64ZhCNMsi                             = "beta-x64-zh-CN.msi"
	testBetaX64ZhTWMsi                             = "beta-x64-zh-TW.msi"
	testComponentsJson                             = "-components.json"
	testDBX0679Arm64SetupExe                       = "DBX_0.6.79_arm64-setup.exe"
	testDBX0679Beta202612091X64EnUSMsi             = "DBX_0.6.79-beta.20261209.1_x64_en-US.msi"
	testDBX0679X64OfflineSetupExe                  = "DBX_0.6.79_x64-offline-setup.exe"
	testDbx                                        = "dbx"
	testDeltaFrom0870Zip                           = "delta-from-0.87.0.zip"
	testDev                                        = "dev"
	testEnUS                                       = "en-US"
	testF                                          = "f"
	testGeoTarGz                                   = "-geo.tar.gz"
	testInstallPs1                                 = "install.ps1"
	testInstallSh                                  = "install.sh"
	testKernelTarGz                                = "-kernel.tar.gz"
	testLinuxArm64AppSetupExe                      = "Linux ARM64 app-setup.exe"
	testMihomoV11934Openbox30SourceTarGz           = "mihomo-v1.19.34-openbox.30-source.tar.gz"
	testMysteryZip                                 = "mystery.zip"
	testNightly                                    = "nightly"
	testOfflineSetupExe                            = "offline-setup.exe"
	testOpenBox                                    = "open-box"
	testOpenBoxAndroid01513Apk                     = "open-box-android-0.1.513.apk"
	testOpenBoxV01513DockerLinuxArm64TarGz         = "open-box-v0.1.513-docker-linux-arm64.tar.gz"
	testOther1X64SetupExe                          = "other-1-x64-setup.exe"
	testOther2Arm64SetupExe                        = "other-2-arm64-setup.exe"
	testPkgbuild                                   = "PKGBUILD"
	testPortableZip                                = "portable.zip"
	testPreview                                    = "preview"
	testRC1                                        = "RC1"
	testReleasesDownloadV1                         = "/releases/download/v1/"
	testSetupExe                                   = "setup.exe"
	testSetupExeArkeWindowsPairs                   = "-setup.exe"
	testSha256SumsTxt                              = "SHA256SUMS.txt"
	testTool                                       = "tool"
	testTool1Arm64SetupExe                         = "tool-1-arm64-setup.exe"
	testTool2Arm64Exe                              = "tool-2-arm64.exe"
	testTool2Arm64SetupMsi                         = "tool-2-arm64-setup.msi"
	testTool2Arm64SetupZip                         = "tool-2-arm64-setup.zip"
	testTool2X64SetupExe                           = "tool-2-x64-setup.exe"
	testTool2X86SetupExe                           = "tool-2-x86-setup.exe"
	testToolAndroidX64Apk                          = "tool-android-x64.apk"
	testToolDarwinX8664Zip                         = "tool-darwin-x86_64.zip"
	testToolSetupAarch64Msi                        = "tool_setup_aarch64.msi"
	testToolSetupMsi                               = "tool_setup.msi"
	testToolWin32X86Exe                            = "tool-win32-x86.exe"
	testToolWinExe                                 = "tool-win.exe"
	testToolWinX64DeltaZip                         = "tool-win-x64-delta.zip"
	testToolWinX64DockerTarGz                      = "tool-win-x64-docker.tar.gz"
	testToolWinX64ExeSig                           = "tool-win-x64.exe.sig"
	testToolWinX64Json                             = "tool-win-x64.json"
	testToolWinX64Pdb                              = "tool-win-x64.pdb"
	testToolWinX64PluginZip                        = "tool-win-x64-plugin.zip"
	testToolWinX64Sha256                           = "tool-win-x64.sha256"
	testToolWinX64SourceZip                        = "tool-win-x64-source.zip"
	testToolWinX64SymbolsZip                       = "tool-win-x64-symbols.zip"
	testToolWindowsArm64X64Zip                     = "tool-windows-arm64-x64.zip"
	testToolWindowsX64LinuxZip                     = "tool-windows-x64-linux.zip"
	testUnknownZip                                 = "unknown.zip"
	testUpdateWindowsAmd64Json                     = "update-windows-amd64.json"
	testV0123                                      = "v0.12.3"
	testV0679                                      = "v0.6.79"
	testV0679Beta202612091                         = "v0.6.79-beta.20261209.1"
	testV20                                        = "v2.0"
	testWinShun                                    = "WinShun"
	testWindowsArm64AppSetupExe                    = "Windows ARM64 app-setup.exe"
	testWindowsArm64MysteryZip                     = "~~~\nWindows ARM64 mystery.zip\n~~~"
	testWindowsArm64MysteryZipLinuxArm64MysteryZip = "Windows ARM64 mystery.zip\nLinux ARM64 mystery.zip"
	testWindowsArm64MysteryZipSha256               = "Windows ARM64 mystery.zip.sha256"
	testWindowsArm64MysteryZipUnknownZip           = "Windows ARM64 mystery.zip unknown.zip"
	testWindowsX86                                 = "Windows x86 "
	testX64SetupExe                                = "-x64-setup.exe"
	testZfm                                        = "zfm"
	testZfm0421X8664Rpm                            = "zfm-0.4.2-1.x86_64.rpm"
	testZfm042Amd64Deb                             = "zfm_0.4.2_amd64.deb"
	testZfm042Arm64Dmg                             = "zfm-0.4.2-arm64.dmg"
	testZfm042WindowsAmd64PortableZip              = "zfm-0.4.2-windows-amd64-portable.zip"
	testZfm042WindowsAmd64TarGz                    = "zfm-0.4.2-windows-amd64.tar.gz"
	urlGithubComExample                            = "https://github.com/example/"
)

// Shared fixtures
const (
	fileAppArm64Apk = "App-arm64.apk"
	fileTarGz       = "tar.gz"
	sampleB         = "b"
	sampleC         = "c"
	sampleZip       = "zip"
)

// Shared values
const (
	fourthIndex = 3
	ninthIndex  = 8
	thirdIndex  = 2
)

// Test inputs and expectations
const (
	sampleBytes2   = 2
	sampleBytes3   = 3
	sampleBytes10  = 10
	sampleBytes100 = 100
	sampleCount0   = 0
	sampleCount1   = 1
	sampleCount2   = 2
	sampleCount3   = 3
	sampleCount4   = 4
	sampleCount6   = 6
	sampleCount8   = 8
	sampleCount9   = 9
	sampleCount10  = 10
	sampleCount11  = 11
	sampleCount21  = 21
	sampleCount22  = 22
	sampleCount24  = 24
	sampleCount26  = 26
	sampleCount32  = 32
	sampleCount33  = 33
	sampleCount64  = 64
	sampleCount128 = 128
	sampleCount140 = 140
	sampleID1      = 1
	sampleID2      = 2
	sampleID3      = 3
	sampleID4      = 4
	sampleID9      = 9
	sampleID10     = 10
	sampleID11     = 11
	wantCount0     = 0
	wantCount1     = 1
	wantCount2     = 2
	wantCount3     = 3
	wantCount8     = 8
	wantCount16    = 16
)
