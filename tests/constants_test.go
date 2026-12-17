package tests

// Shared test data
const (
	emptyString       = ""
	envLIVECandidates = "GHD_LIVE_CANDIDATES"
	oneText           = "1"
	testJq182         = "jq-1.8.2"
	testJq182TarGz    = "jq-1.8.2.tar.gz"
)

// live_test.go
const (
	envLIVETEST                                          = "GHD_LIVE_TEST"
	msgExpectedInterruptedTransferGot                    = "expected interrupted transfer, got %v"
	msgHistoryAfterResume                                = "history after resume: %v %v"
	msgHostIpRouteStatusElapsed                          = "host=%s ip=%s route=%s status=%d elapsed=%s"
	msgIncorrectCompletion                               = "incorrect completion: %+v"
	msgNoDurablePrefix                                   = "no durable prefix: %+v"
	msgOfficialDigestIsRequiredForThisAcceptanceSample   = "official digest is required for this acceptance sample"
	msgSampleAssetIdSizeInterruptedAtSha256              = "sample=%s asset_id=%d size=%d interrupted_at=%d sha256=%s"
	msgSetGHDLIVETEST1ForTheAuthorizedPublicNetworkAccep = "set GHD_LIVE_TEST=1 for the authorized public-network acceptance test"
	testJq                                               = "jq"
	testJqlang                                           = "jqlang"
)

// metadata_live_test.go
const (
	apiHost                                             = "api.github.com"
	envLibraryLIVE                                      = "GHD_LIBRARY_LIVE"
	envPAGELIVE                                         = "GHD_PAGE_LIVE"
	fixtureLiveOfficialPageFallback                     = "71b8d6e8f5fe81f6c6d0d110e3892251f6ce76ed095abd315e26e6e1193af3af"
	msgCacheMiss                                        = "cache miss"
	msgIconRequestedREST                                = "icon requested REST"
	msgOfficialPageDigestMissing                        = "official page digest missing"
	msgProviderTagAssetsDigest                          = "provider=%s tag=%s assets=%d digest=%s"
	msgRepoBranchTagThumbnailX                          = "repo=%s branch=%s tag=%s thumbnail=%dx%d"
	msgSampleAssetMissing                               = "sample asset missing"
	msgSetGHDLibraryLIVE1ForThePublicRepositorySample   = "set GHD_LIBRARY_LIVE=1 for the public repository sample"
	msgSetGHDPAGELIVE1ForPublicOfficialPageVerification = "set GHD_PAGE_LIVE=1 for public official-page verification"
	msgWrongProvider                                    = "wrong provider: %+v"
	sourceOfficialWeb                                   = "official-web"
	testAgalwood                                        = "agalwood"
	testJQ                                              = "JQ"
	testJqlang2                                         = "JQLANG"
	testMotrix                                          = "Motrix"
	testTestAPIConnectionFailure                        = "test API connection failure"
)

// Shared values
const (
	emptyCount = 0
	firstIndex = 0
	mibShift   = 20
	singleItem = 1
)

// Test inputs and expectations
const (
	sampleBytes0  = 0
	sampleBytes10 = 10
	sampleCount0  = 0
	sampleCount1  = 1
	sampleCount3  = 3
	testMinutes2  = 2
	testSeconds30 = 30
	testSeconds40 = 40
	wantCount1    = 1
	wantCount2    = 2
)
