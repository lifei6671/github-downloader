package github

// Shared test data
const (
	databaseFilename                  = "state.db"
	msgOfficialDigestAndAccessFailure = "%+v %v"
	testB                             = "b"
	testOld                           = "old"
	testOwner                         = "owner"
	testRepo                          = "repo"
	testV1                            = "v1"
	testV2                            = "v2"
)

// github_test.go
const (
	fixtureOfficialDigestAndAccessFailure             = `{"tag_name":"v1","assets":[{"id":1,"name":"a.zip","size":2,"browser_download_url":"https://github.com/a/b/releases/download/v1/a.zip","digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`
	fixtureParse                                      = "https://github.com/owner/repo/releases/download/release/v1/a.zip"
	msg304LostMetadata                                = "304 lost metadata: %+v %v"
	msgAPICacheOverwrotePageCache                     = "API cache overwrote page cache"
	msgAcceptMissing                                  = "Accept missing"
	msgAccepted                                       = "accepted %s"
	msgBodyFailureCache                               = "body failure cache: %+v %v"
	msgConditionalRequestMissing                      = "conditional request missing"
	msgMismatchedAssetReturnedOffline                 = "mismatched asset returned offline: %+v %v"
	msgOpaqueIdentityLost                             = "opaque identity lost: %+v %v"
	msgParse                                          = "%s: %+v %v"
	msgRateLimitBecameASuccessfulRelease              = "rate limit became a successful release"
	msgTimeoutCache                                   = "timeout cache: %+v %v"
	msgUserCancellationHidden                         = "user cancellation hidden: %v"
	msgValidWebCacheLost                              = "valid web cache lost: %+v %v"
	quotedVersion1                                    = `"version-1"`
	testNew                                           = "new"
	testOwner2                                        = "owner/.."
	testOwnerRepo                                     = "owner/repo"
	testProject                                       = "project"
	testReleaseHttpsApiGithubComReposABReleasesLatest = "release/https://api.github.com/repos/a/b/releases/latest"
	testV0                                            = "v0"
	urlEvilTestOwnerRepo                              = "https://evil.test/owner/repo"
	urlGithubComNewProjectReleasesDownloadV1File      = "https://github.com/new/project/releases/download/v1/file"
	urlGithubComOldProjectReleasesDownloadV1File      = "https://github.com/old/project/releases/download/v1/file"
	urlGithubComOldProjectReleasesDownloadV2File      = "https://github.com/old/project/releases/download/v2/file"
	urlGithubComOwnerRepo                             = "https://github.com/owner/repo"
	urlGithubComOwnerRepoIssues                       = "https://github.com/owner/repo/issues"
	urlGithubComOwnerRepoReleasesLatest               = "https://github.com/owner/repo/releases/latest"
	urlGithubComOwnerRepoReleasesTagReleaseV1         = "https://github.com/owner/repo/releases/tag/release/v1"
	urlUserGithubComAB                                = "https://user@github.com/a/b"
)

// library_test.go
const (
	closeBracket                                                      = "]"
	fixtureBackgroundWaiterCanCancelWithoutStoppingForeground         = `{"tag_name":"v1"}`
	fixtureLibraryReusesForegroundMetadataAndNoStaleConfirmation      = `{"id":44,"tag_name":"v1","body":"release notes","published_at":"2026-12-10T02:03:04Z"}`
	fixtureReleaseCacheIsolatedAfterPathReuse                         = `{"id":1,"tag_name":"v1","assets":[]}`
	fixtureReleaseCacheIsolatedAfterPathReuse2                        = `{"id":2,"tag_name":"v2","assets":[]}`
	fixtureReleasePageCachesSummariesAndRejectsCrossRepositoryAssets  = `[{"tag_name":"ignore","draft":true},{"tag_name":"test-v1","prerelease":true,"body":"notes"},{"tag_name":"v1"}]`
	fixtureReleasePageCachesSummariesAndRejectsCrossRepositoryAssets2 = `{"tag_name":"v1","assets":[{"browser_download_url":"https://github.com/a/other/releases/download/v1/asset"}]}`
	fixtureRepositoryConditionalAndIdentity                           = `{"id":123,"full_name":"Foo/Bar","default_branch":"dev","language":"Go","stargazers_count":0}`
	fixtureRepositoryConditionalAndIdentity2                          = `{"id":999,"full_name":"someone/else"}`
	msg304                                                            = "304: %+v %v"
	msgBackgroundEscapedLimit                                         = "background escaped limit"
	msgBudgetDenialBecameSuccessfulCheckCalls                         = "budget denial became successful check: %v, calls=%d"
	msgCached                                                         = "cached=%+v"
	msgCallsForeground                                                = "calls=%d foreground=%v"
	msgCaseInsensitiveCacheNotReused                                  = "case-insensitive cache not reused"
	msgCrossRepositoryAssetAccepted                                   = "cross-repository asset accepted"
	msgDuplicateMetadataRequest                                       = "duplicate metadata request"
	msgForegroundCanceledCalls                                        = "foreground canceled: %v calls=%d"
	msgForegroundDidNotJoin                                           = "foreground did not join"
	msgLatest                                                         = "latest=%+v %v"
	msgManualStop                                                     = "manual stop: %v"
	msgMissingValidator                                               = "missing validator"
	msgNewScopedReleaseMissing                                        = "new scoped release missing: %+v"
	msgOldRepositoryValidatorReused                                   = "old repository validator reused"
	msgPageCalls                                                      = "page: %+v %v calls=%d"
	msgRateLimitTriggeredHTMLFallbackCalls                            = "rate limit triggered HTML fallback: %v calls=%d"
	msgReusedCachedLatest                                             = "reused cached latest"
	msgReusedOldRESTOrWebCache                                        = "reused old REST or web cache: %v"
	msgReusedOldReleaseList                                           = "reused old release list: %v"
	msgSharedResultLostCalls                                          = "shared result lost: %v calls=%d"
	msgTagErrCalls                                                    = "%+v: tag=%q err=%v calls=%d"
	msgUnverifiedRepositoryIdentity                                   = "unverified repository identity"
	msgWrongRequest                                                   = "wrong request: %s %s"
	openBracket                                                       = "["
	quotedOld                                                         = `"old"`
	test2                                                             = "2"
	test20                                                            = "20"
	testBackgroundAllowance                                           = "background allowance"
	testBar                                                           = "bar"
	testDev                                                           = "dev"
	testDuplicate                                                     = "duplicate"
	testFoo                                                           = "foo"
	testFooBarReleases                                                = "/foo/bar/releases"
	testFooBarReleasesLatest                                          = "/foo/bar/releases/latest"
	testFooBarReleasesTagV3                                           = "/foo/bar/releases/tag/v3"
	testFooOtherReleasesTagV1                                         = "/foo/other/releases/tag/v1"
	testGo                                                            = "Go"
	testHostCooldown                                                  = "host cooldown"
	testIssuedSecondRequest                                           = "issued second request"
	testLogin                                                         = "/login"
	testNAME                                                          = "NAME"
	testName                                                          = "name"
	testOld2                                                          = "Old"
	testOldTool                                                       = "old/tool"
	testOwner3                                                        = "Owner"
	testPage                                                          = "page"
	testPerPage                                                       = "per_page"
	testReleaseNotes                                                  = "release notes"
	testRepo2                                                         = "Repo"
	testTagV2                                                         = "tag/v2"
	testTestV1                                                        = "test-v1"
	testTool                                                          = "Tool"
	testTool2                                                         = "tool"
	testV1Test                                                        = "v1/test"
	testV3                                                            = "v3"
	urlApiGithubComReposFooBar                                        = "https://api.github.com/repos/foo/bar"
	urlExampleComFooBarReleasesTagV1                                  = "https://example.com/foo/bar/releases/tag/v1"
	urlGithubComFooBarReleasesTagV1Test                               = "https://github.com/Foo/bar/releases/tag/v1%2Ftest"
)

// page_test.go
const (
	fixtureAccessAndMalformedAPIDoNotStartPageFallback = `{"bad":"schema"}`
	fixtureEmptyReleaseAndChangedStructureAreDistinct  = `<ul><li><a href="/a/b/archive/refs/tags/v1.zip">Source code</a></li></ul>`
	fixtureEmptyReleaseAndChangedStructureAreDistinct2 = `<div>Sorry, failed to load</div>`
	fixtureEmptyReleaseAndChangedStructureAreDistinct3 = `<a href="/a/b/archive/refs/tags/v2.zip">wrong Release</a>`
	fixtureEmptyReleaseAndChangedStructureAreDistinct4 = `<ul><li><a href="https://evil.test/a/b/releases/download/v1/a.zip">a.zip</a></li></ul>`
	fixtureOfficialPageFallbackUsesRealDelayedAssets   = "71b8d6e8f5fe81f6c6d0d110e3892251f6ce76ed095abd315e26e6e1193af3af"
	fixturePageBudgetCancellationAndUnexpectedFragment = `<include-fragment src="`
	msgAPIErrorBypassedCalls                           = "API error bypassed: %d calls"
	msgBudgetErrorLost                                 = "budget error lost: %v"
	msgCanonicalRepositoryCasingRejected               = "canonical repository casing rejected: %+v %v"
	msgEmptyReleaseAndChangedStructureAreDistinct      = "%q: %+v %v"
	msgInventedOrLostMetadata                          = "invented or lost metadata: %+v"
	msgPageFallback                                    = "page fallback: %+v %v"
	msgUnexpectedFragmentFetched                       = "unexpected fragment fetched"
	msgWrongProviderOrder                              = "wrong provider order: %v"
	testAPIUnavailable                                 = "API unavailable"
	testExpandedAssets                                 = "expanded_assets"
	testIncludeFragment                                = `"></include-fragment>`
	testJQ                                             = "JQ"
	testJq                                             = "jq"
	testJq182                                          = "jq-1.8.2"
	testJq182TarGz                                     = "jq-1.8.2.tar.gz"
	testJqlang                                         = "jqlang"
	testJqlang2                                        = "JQLANG"
	testOffline                                        = "offline"
	testTestdataJqAssetsHtml                           = "testdata/jq-assets.html"
	testTestdataJqMainHtml                             = "testdata/jq-main.html"
	urlEvilTestABReleasesExpandedAssetsV1              = "https://evil.test/a/b/releases/expanded_assets/v1"
	urlGithubComABReleasesExpandedAssetsV2             = "https://github.com/a/b/releases/expanded_assets/v2"
	urlGithubComXBReleasesExpandedAssetsV1             = "https://github.com/x/b/releases/expanded_assets/v1"
)

// Shared fixtures
const (
	sampleEmptyArray = "[]"
	sampleNull       = "null"
	sampleRelNext    = `>; rel="next"`
)

// Shared values
const (
	signalBuffer = 1
	singleItem   = 1
	thirdIndex   = 2
	unitStep     = 1
)

// Test inputs and expectations
const (
	sampleBytes0       = 0
	sampleBytes123     = 123
	sampleCount0       = 0
	sampleCount1       = 1
	sampleCount2       = 2
	sampleCount4       = 4
	sampleCount20      = 20
	sampleCount40      = 40
	sampleCount80      = 80
	sampleCount100     = 100
	sampleID1          = 1
	sampleID2          = 2
	sampleID3          = 3
	sampleID5          = 5
	sampleID44         = 44
	sampleID123        = 123
	testMilliseconds10 = 10
	testMilliseconds20 = 20
	wantCount0         = 0
	wantCount1         = 1
	wantCount2         = 2
	wantCount3         = 3
	wantCount4         = 4
)
