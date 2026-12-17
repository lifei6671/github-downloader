package library

// Shared test data
const (
	msgManualIconLost = "manual icon lost"
	testMain          = "main"
	testOffline       = "offline"
	testOld           = "old"
	testOwnerApp      = "owner/app"
)

// icon_test.go
const (
	databaseFilename                          = "state.db"
	fixtureDiscoverIcon                       = "<div>\n  <img src=\"./public/app-icon.png\" alt=\"Motrix\" width=\"256\" />\n</div>"
	fixtureDiscoverIcon2                      = "# Motrix\n![CI](badge.png)\n![Motrix][mark]\n[mark]: /Art/Brand.jpg"
	fixtureDiscoverIcon3                      = "<picture><source srcset='assets/icon.png 1x, other.png 2x'><img alt='logo' src='poster.svg'></picture>"
	fixtureDiscoverIcon4                      = "![Logo](https://raw.githubusercontent.com/agalwood/Motrix/main/public/icon.png)"
	fixtureDiscoverIcon5                      = "\n```html\n<img src='icon.png'>\n```\n<!-- ![Logo](icon.png) -->\n<code>![Logo](icon.png)</code>\n`![Logo](icon.png)`\n## Examples\n![Logo](icon.png)"
	fixtureDiscoverIcon6                      = "![Motrix](badge.png)\n![Motrix](preview.jpg)\n![Motrix](sponsor.png)\n![Logo](header.svg)"
	fixtureDiscoverIcon7                      = "![Motrix](https://outside.org/icon.png)\n![Motrix](a.png?token=bad)"
	fixtureDiscoverIcon8                      = "https://raw.githubusercontent.com/agalwood/Motrix/master/logo.png"
	fixtureDiscoverIcon9                      = "https://fake@raw.githubusercontent.com/agalwood/Motrix/main/logo.png"
	fixtureIconFallbackResumesConfiguredImage = `{"bundle":{"icon":["../unsafe.png","icons/icon.png","art/32.png","art/128.png"]}}`
	fixtureIconPathsAndConfigBoundaries       = `{"build":{"icon":"`
	fixtureIconPathsAndConfigBoundaries2      = `{"build":{"win":{"icon":"./resources/logo.ico"}}}`
	fixtureIconThumbnail                      = "<svg/>"
	fixtureSVGRescansOldMissAndCachesPNG      = `<p><img src="crates/app/assets/brand/arke.svg" width="96" alt="Arke logo"></p>
<img src="https://img.shields.io/github/v/release/org/tool" alt="Latest release">
<img src="assets/preview.png" alt="Screenshot">`
	fixtureVisibleIconResumesAfterBudget = `# Pulse
<img src="assets/pulse-logo.png" alt="Pulse" width="80">
![Pulse](docs/images/hero.png)`
	jsonSuffix                                    = `"}}`
	msgAcceptedAs                                 = "accepted %q as %q"
	msgCacheMiss                                  = "cache miss"
	msgDidNotResumeDeferredImage                  = "did not resume deferred image"
	msgDidNotReuseCandidate                       = "did not reuse candidate"
	msgHiddenCardKeptWorking                      = "hidden card kept working"
	msgIncorrectDIBChannelOrderOrOrientation      = "incorrect DIB channel order or orientation"
	msgInvalidFrameAccepted                       = "invalid frame accepted"
	msgLostOldCache                               = "lost old cache"
	msgLostTransparency                           = "lost transparency"
	msgMissingCachedBytes                         = "missing cached bytes: %v %v"
	msgMissingFileRecovery                        = "missing file recovery"
	msgMissingLogo                                = "missing logo"
	msgNegativeCacheOrHeaderSizeLimitNotRespected = "negative cache or header size limit not respected"
	msgNoBackoff                                  = "no backoff"
	msgNoIconRequest                              = "no icon request"
	msgOverrodeManualChoice                       = "overrode manual choice"
	msgPathWant                                   = "%q: path %q, want %q"
	msgRestore                                    = "restore"
	msgStaleReadmeValidatorWouldProduceA304       = "stale README validator would produce a 304"
	msgUnchangedReadmePreventedImageRevalidation  = "unchanged README prevented image revalidation"
	msgUnexpectedReadmeRequest                    = "unexpected README request"
	msgUnexpectedRequest                          = "unexpected request"
	msgUnexpectedRequest2                         = "unexpected request %d: %s %v"
	msgUnexpectedThumbnail                        = "unexpected thumbnail"
	msgUnsupportedImageError                      = "unsupported image error %v"
	msgWrongRepo                                  = "wrong repo"
	msgWrongRequest                               = "wrong request"
	msgWrongVectorData                            = "wrong vector data"
	testAB                                        = "a/b"
	testABMain                                    = "/a/b/main/"
	testABMainReadmeMd                            = "/a/b/main/README.md"
	testABPng                                     = "a%2fb.png"
	testAIconPng                                  = "../a/icon.png"
	testAIconPngToken                             = "./a/icon.png#token"
	testAgalwoodMotrix                            = "agalwood/Motrix"
	testAppIconPng                                = "/app-icon.png"
	testArtBrandJpg                               = "Art/Brand.jpg"
	testAssetsBrandPng                            = "assets/brand.png"
	testAssetsIconPng                             = "assets/%2e%2e/icon.png"
	testAutomatic                                 = "automatic"
	testB                                         = "# B"
	testBadPng                                    = "../bad.png"
	testConfig                                    = "config"
	testDev                                       = "dev"
	testEtag                                      = "Etag"
	testExampleOrgLogoIco                         = "//example.org/logo.ico"
	testExampleOrgLogoPng                         = "//example.org/logo.png"
	testFileExe                                   = "file.exe"
	testFilePngTokenBad                           = "file.png?token=bad"
	testFirst                                     = "first"
	testGo                                        = "Go"
	testHeader                                    = "header"
	testIco                                       = "ico"
	testIconIconPng                               = "![Icon](icon.png)"
	testImage                                     = "image"
	testJimmgreenPulseMainAssetsPulseLogoPng      = "/jimmgreen/pulse/main/assets/pulse-logo.png"
	testJimmgreenPulseMainReadmeMd                = "/jimmgreen/pulse/main/README.md"
	testLibraryIcon1                              = "library_icon/1"
	testLogoAppIconPng                            = "![Logo](./app-icon.png)"
	testLogoIco                                   = "/logo.ico"
	testLogoJpg                                   = "../logo.jpg"
	testLogoLogoPng                               = "\n![Logo](logo.png)"
	testLogoLogoPngSecondIconPng                  = "![Logo](logo.png)\n![Second](icon.png)"
	testLogoPng                                   = "%252e%252e/logo.png"
	testLogoPngFoo                                = "logo.png%3Ffoo"
	testLogoPngSignX                              = "logo.png?sign=x"
	testLogoPngTestJpg                            = "logo.png%5Ctest.jpg"
	testMain2                                     = "/main/"
	testMainReadmeMd                              = "/main/README.md"
	testMotrixAssetsBrandPngMyLogo                = "![Motrix](assets/brand.png \"My logo\")"
	testOtherRepo                                 = "other/repo"
	testOwnerAppMain                              = "/owner/app/main/"
	testOwnerRepo                                 = "owner/repo"
	testOwnerRepoDev                              = "/owner/repo/dev/"
	testOwnerRepoDevAppIconPng                    = "/owner/repo/dev/app-icon.png"
	testPng                                       = "png"
	testPublicAppIconPng                          = "public/app-icon.png"
	testPublicIconPng                             = "public/icon.png"
	testPulse                                     = "pulse"
	testReadme                                    = "readme"
	testResourcesLogoIco                          = "resources/logo.ico"
	testSecond                                    = "second"
	testSrcTauriArt128Png                         = "src-tauri/art/128.png"
	testThird                                     = "third"
	testVector                                    = "vector"
	urlExampleOrgLogoPng                          = "https://example.org/logo.png"
	urlRawGithubusercontentComUserRepoMainLogoPng = "https://raw.githubusercontent.com/user/repo/main/logo.png"
)

// icon_windows_test.go
const (
	msgCachedIconLost                   = "cached icon lost"
	msgCommit                           = "commit"
	msgCreate                           = "create"
	msgExecute                          = "execute"
	msgMSIProductIconMissing            = "MSI product icon missing"
	msgMissingEmbeddedImage             = "missing embedded image"
	msgOpen                             = "open"
	msgReReadMissingFile                = "re-read missing file"
	msgStream                           = "stream"
	msgUnexpectedNetworkRequest         = "unexpected network request"
	testBeginUpdateResourceW            = "BeginUpdateResourceW"
	testDownload1                       = "download-1"
	testEndUpdateResourceW              = "EndUpdateResourceW"
	testExe                             = "应用.exe"
	testLogoIcoMSIProductIcon           = "logo.ico"
	testMsiCreateRecord                 = "MsiCreateRecord"
	testMsiDatabaseCommit               = "MsiDatabaseCommit"
	testMsiRecordSetStreamW             = "MsiRecordSetStreamW"
	testSQLMSIProductIconCreateIcon     = "CREATE TABLE `Icon` (`Name` CHAR(72) NOT NULL, `Data` OBJECT NOT NULL PRIMARY KEY `Name`)"
	testSQLMSIProductIconCreateProperty = "CREATE TABLE `Property` (`Property` CHAR(72) NOT NULL, `Value` CHAR(0) NOT NULL PRIMARY KEY `Property`)"
	testSQLMSIProductIconInsertIcon     = "INSERT INTO `Icon` (`Name`, `Data`) VALUES ('app.ico', ?)"
	testSQLMSIProductIconInsertProperty = "INSERT INTO `Property` (`Property`, `Value`) VALUES ('ARPPRODUCTICON', 'app.ico')"
	testTestMsi                         = "test.msi"
	testUpdateResourceW                 = "UpdateResourceW"
)

// scheduler_test.go
const (
	msgAfterV100GotWant                           = "after %s -> v1.0.0: got %s, want %s"
	msgBatchRequestsErr                           = "batch: %+v requests=%+v err=%v"
	msgCacheBindingIdErr                          = "cache binding: id=%d err=%v"
	msgCooldown                                   = "cooldown"
	msgFailedConfirmationReusedPreviousRepository = "failed confirmation reused previous repository: %+v"
	msgFreshReleaseAssignedToWrongRepository      = "fresh release assigned to wrong repository: %+v, %v"
	msgNewerStableDownloadIgnored                 = "newer stable download ignored"
	msgNoStableDownload                           = "no stable download"
	msgNotStarted                                 = "not started"
	msgPreviewTagAloneCountedAsStable             = "preview tag alone counted as stable"
	msgRemovalDuringLookupErr                     = "removal during lookup: %+v err=%v"
	msgRemovedAssetWasMissed                      = "removed asset was missed"
	msgReusedNameMergedIntoOldHistory             = "reused name merged into old history"
	msgSameReleasePromotedInPlace                 = "same release promoted in place"
	msgStaleDownloadMaskedTheReplacement          = "stale download masked the replacement"
	msgUnchangedTagFetchedRelease                 = "unchanged tag fetched release"
	msgUnrelatedDownloadMaskedAChange             = "unrelated download masked a change"
	msgVersionEvidence                            = "%s: %s"
	oneText                                       = "1"
	sha256Prefix                                  = "sha256:"
	test2                                         = "2"
	test200                                       = "2.0.0"
	testA                                         = "a"
	testAnother                                   = "another"
	testBVersionEvidence                          = "b"
	testDenied                                    = "denied"
	testEarlyCloseRecovered                       = "early close recovered"
	testFreshMetadata                             = "fresh metadata"
	testMissingMetadata                           = "missing metadata"
	testNew                                       = "new"
	testNightly                                   = "nightly"
	testOR                                        = "o/r"
	testOR2                                       = "O/R"
	testOtherProject                              = "other/project"
	testRateLimited                               = "rate limited"
	testTestDb                                    = "test.db"
	testTimeoutRecovered                          = "timeout recovered"
	testTimeoutThenOffline                        = "timeout then offline"
	testTimeoutThenQuota                          = "timeout then quota"
	testUnexpectedLatestReleaseLocation           = "unexpected latest release location"
	testUnexpectedRedirect                        = "unexpected redirect"
	testV010                                      = "v0.1.0"
	testV020                                      = "v0.2.0"
	testV1                                        = "v1"
	testV100                                      = "v1.0.0"
	testV123                                      = "v1.2.3"
	testV190                                      = "v1.9.0"
	testV2                                        = "v2"
	testV200                                      = "v2.0.0"
	testV300                                      = "v3.0.0"
	testV300Beta1                                 = "v3.0.0-beta.1"
	testV5                                        = "v5"
)

// Shared values
const (
	fifthIndex      = 4
	ninthIndex      = 8
	privateFileMode = 0600
	singleItem      = 1
	thirdIndex      = 2
	unitStep        = 1
)

// Test inputs and expectations
const (
	sampleCount0    = 0
	sampleCount1    = 1
	sampleCount2    = 2
	sampleCount3    = 3
	sampleCount4    = 4
	sampleCount5    = 5
	sampleCount6    = 6
	sampleCount7    = 7
	sampleCount9    = 9
	sampleCount12   = 12
	sampleCount14   = 14
	sampleCount21   = 21
	sampleCount22   = 22
	sampleCount31   = 31
	sampleCount32   = 32
	sampleCount36   = 36
	sampleCount40   = 40
	sampleCount42   = 42
	sampleCount43   = 43
	sampleCount48   = 48
	sampleCount64   = 64
	sampleCount80   = 80
	sampleCount87   = 87
	sampleCount99   = 99
	sampleCount100  = 100
	sampleCount101  = 101
	sampleCount102  = 102
	sampleCount128  = 128
	sampleCount255  = 255
	sampleCount256  = 256
	sampleCount300  = 300
	sampleCount320  = 320
	sampleCount1000 = 1000
	sampleID1       = 1
	sampleID2       = 2
	sampleID3       = 3
	sampleID4       = 4
	sampleID5       = 5
	sampleID33      = 33
	sampleID42      = 42
	sampleID43      = 43
	sampleID80      = 80
	sampleID88      = 88
	sampleID101     = 101
	sampleSize2049  = 2049
	sampleSize65535 = 65535
	sampleSize99999 = 99999
	testHours2      = 2
	testHours3      = 3
	testHours13     = 13
	testHours24     = 24
	testMinutes2    = 2
	testSeconds5    = 5
	wantCount0      = 0
	wantCount1      = 1
	wantCount2      = 2
	wantCount3      = 3
	wantCount4      = 4
	wantCount5      = 5
	wantCount6      = 6
	wantCount7      = 7
	wantCount10     = 10
	wantCount137    = 137
	wantCount1000   = 1000
)
