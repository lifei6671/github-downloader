package network

// Shared test data
const (
	databaseFilename = "state.db"
	emptyObject      = "{}"
	headerLocation   = "Location"
	msgAccepted      = "accepted %s"
	oneText          = "1"
	test1111         = "1.1.1.1"
	test120          = "120"
	test8888         = "8.8.8.8"
	test8888443      = "8.8.8.8:443"
	testBytes3       = "bytes=3-"
	testBytes356     = "bytes 3-5/6"
	testCancel       = "cancel"
	testOffline      = "offline"
	testPrivate      = "private"
	testTest         = "test"
)

// archive_test.go
const (
	msgCallsErr                             = "%s -> %s: calls=%d err=%v"
	testS1                                  = "?s=1"
	urlCodeloadGithubCom444ORZipRefsTagsV1  = "https://codeload.github.com:444/o/r/zip/refs/tags/v/1"
	urlCodeloadGithubComOOtherZipRefsTagsV1 = "https://codeload.github.com/o/other/zip/refs/tags/v/1"
	urlCodeloadGithubComORTarGzRefsTagsV1   = "https://codeload.github.com/o/r/tar.gz/refs/tags/v1"
	urlCodeloadGithubComORTarGzRefsTagsV12  = "https://codeload.github.com/o/r/tar.gz/refs/tags/v/1"
	urlCodeloadGithubComORZipRefsTags       = "https://codeload.github.com/o/r/zip/refs/tags/.."
	urlCodeloadGithubComORZipRefsTagsV1     = "http://codeload.github.com/o/r/zip/refs/tags/v/1"
	urlCodeloadGithubComORZipRefsTagsV12    = "https://codeload.github.com/o/r/zip/refs/tags/v1/"
	urlGithubComORArchiveRefsTagsV1TarGz    = "https://github.com/o/r/archive/refs/tags/v1.tar.gz"
	urlGithubComORArchiveRefsTagsV1Zip      = "https://github.com/o/r/archive/refs/tags/v1%2F.zip"
	urlGithubComORArchiveRefsTagsZip        = "https://github.com/o/r/archive/refs/tags/%2E%2E.zip"
	urlGithubComORReleasesDownloadV1AppZip  = "https://github.com/o/r/releases/download/v1/app.zip"
)

// asset_order_test.go
const (
	hyphen                                    = "-"
	msgFirstPassRouteRelayCalls               = "first pass: route=%s relay calls=%d"
	msgNoRouteSucceeded                       = "no route succeeded"
	msgOverLimitRequestToReturned             = "over limit request to %s returned %v"
	msgPathsErr                               = "paths=%v err=%v"
	msgRejectedSourceReused                   = "rejected source reused"
	msgRelayRequestsRoute                     = "relay requests=%d route=%s"
	msgResumeRouteRelayCalls                  = "resume: route=%s relay calls=%d"
	msgSourceRouteRelayCallsHeaders           = "source=%s route=%s relay calls=%d headers=%v"
	msgUnexpectedDial                         = "unexpected dial %s"
	test1981801                               = "198.18.0.1"
	test1981801443                            = "198.18.0.1:443"
	testG                                     = "g"
	testRelayUnavailable                      = "relay unavailable"
	testSigned1                               = "signed=1"
	urlApiGithubComAsset                      = "https://api.github.com/asset"
	urlObjectsGithubusercontentComAsset       = "https://objects.githubusercontent.com/asset"
	urlReleaseAssetsGithubusercontentComAsset = "https://release-assets.githubusercontent.com/asset"
)

// budget_test.go
const (
	fixtureSecondaryLimitWithOnlyAPIMessage             = `{"message":"You have exceeded a secondary rate limit."}`
	msgAPIProbeRepeated                                 = "API probe repeated: %+v %+v %d"
	msgBlockedRequest                                   = "%s blocked request %d: %v"
	msgCalls                                            = "calls=%d"
	msgCooldownDidNotExpire                             = "cooldown did not expire: %v"
	msgCooldownIgnoredCalls                             = "cooldown ignored: %v, calls=%d"
	msgExpectedServiceCooldownInsteadOfMetadataFallback = "expected service cooldown instead of metadata fallback"
	msgFollowedFirstHop                                 = "followed first hop"
	msgFollowedRawRedirect                              = "followed Raw redirect"
	msgHostCooldownMustBlockAllCallers                  = "host cooldown must block all callers"
	msgIgnoredCooldown                                  = "ignored cooldown: %v %d"
	msgIncorrectRawHeaders                              = "incorrect Raw headers"
	msgLostBudget                                       = "lost %s budget: %v %v"
	msgLostServiceStatus                                = "lost service status: %v"
	msgMissingForegroundReserve                         = "missing foreground reserve"
	msgOrdinaryForbiddenIsNotARateLimit                 = "ordinary forbidden is not a rate limit"
	msgPastCooldown                                     = "past cooldown: %v"
	msgRateLimitLost                                    = "rate limit lost: %v"
	msgRawAllowedInOrdinaryRequest                      = "Raw allowed in ordinary request"
	msgSecondaryLimitNotEnforced                        = "secondary limit not enforced: %v"
	msgUnexpectedCooldownFor                            = "unexpected cooldown for %q: %v"
	msgUnrelatedHostBlocked                             = "unrelated host blocked: %v"
	test15                                              = "15"
	test60                                              = "60"
	testAPngTokenSecret                                 = "a.png?token=secret"
	testASvgRaw1                                        = "a.svg?raw=1"
	testASvgz                                           = "a.svgz"
	testAlternate                                       = "/alternate"
	testBad                                             = "bad"
	testFileZip                                         = "file.zip"
	testIconIco                                         = "icon.ico"
	testIconIcoRaw1                                     = "icon.ico?raw=1"
	testIconPng                                         = "../icon.png"
	testIconPng2                                        = "icon.png"
	testIconSvg                                         = "icon.svg"
	testOtherJson                                       = "other.json"
	testSrcTauriTauriConfJson                           = "src-tauri/tauri.conf.json"
	testV1                                              = "v1"
	testXTauriConfJson                                  = "x/tauri.conf.json"
	urlApiGithubComReposAB                              = "https://api.github.com/repos/a/b"
	urlApiGithubComReposORReleasesLatest                = "https://api.github.com/repos/o/r/releases/latest"
	urlGithubComABReleasesLatest                        = "https://github.com/a/b/releases/latest"
	urlGithubComURMainAPng                              = "https://github.com/u/r/main/a.png"
	urlGithubComUnexpected                              = "https://github.com/unexpected"
	urlLocalhostURMainAPng                              = "https://localhost/u/r/main/a.png"
	urlRawGithubusercontentComURMain                    = "https://raw.githubusercontent.com/u/r/main/"
)

// diagnostics_test.go
const (
	githubBaseURL                          = "https://github.com/"
	msgAPIDiagnosticRejected               = "API diagnostic rejected: %+v"
	msgAcceptedUnsupportedProbeTarget      = "accepted unsupported probe target"
	msgCanceledCheckSucceeded              = "canceled check succeeded"
	msgLostResponseOrBodyClosed            = "lost response or body: %+v, closed=%v"
	msgMappingMissing                      = "mapping missing"
	msgMappingSwitchDidNotAffectRouting    = "mapping switch did not affect routing"
	msgMissingActualObservation            = "missing actual observation: %+v"
	msgMissingEndpointBudget               = "missing endpoint budget"
	msgMissingRetryObservations            = "missing retry observations: %+v"
	msgResponseDurationIncludes1sRetryWait = "response duration includes 1s retry wait: %v"
	msgUnexpectedRequest                   = "unexpected request: %s %s"
	testExampleCom                         = "example.com"
	urlReleaseAssetsGithubusercontentCom   = "https://release-assets.githubusercontent.com/"
)

// local_selection_test.go
const (
	msg429Ignored                = "429 ignored"
	msgAcceptedExpiredAlias      = "accepted expired alias"
	msgArchiveOpenedForDownloads = "archive opened for downloads"
	msgCycle                     = "cycle"
	msgExpired                   = "expired"
	msgManualSelectionRemoved    = "manual selection removed"
	msgMustReuseAPIObservation   = "must reuse API observation"
	msgStaleNetwork              = "stale network"
	msgTruncatedResponse         = "truncated response"
	systemOther                  = "other"
	test1981807                  = "198.18.0.7"
	test2606470047001111         = "2606:4700:4700::1111"
	test9999                     = "9.9.9.9"
	testAliasExample             = "alias.example."
	testFfff1981944              = "::ffff:198.19.4.4"
	testFfff8888                 = "::ffff:8.8.8.8"
	testGithubCom                = "github.com."
	testOtherExample             = "other.example."
	testPreviousNetwork          = "previous network"
	testTestDb                   = "test.db"
	testUnexpectedDial           = "unexpected dial"
)

// network_test.go
const (
	emptyArray                                    = `[]`
	fixtureParseHosts                             = `[["8.8.8.8","github.com"],["8.8.8.8","github.com"],["127.0.0.1","api.github.com"],["203.0.113.1","github.com"],["1.1.1.1","unrelated.example"]]`
	msgAcceptedBadCertificateInLocalSelection     = "accepted bad certificate in local selection"
	msgAcceptedUntrustedCertificate               = "accepted untrusted certificate"
	msgBadCandidateMustFailTLS                    = "bad candidate must fail TLS"
	msgBadEntries                                 = "bad entries: %v"
	msgComparisonFailedToIsolateSystemDNSAttempts = "comparison failed to isolate system DNS: %+v, attempts=%v"
	msgDataSourceErr                              = "%v: data=%q source=%s err=%v"
	msgHealthySecondMappingShouldNotNeedDNS       = "healthy second mapping should not need DNS"
	msgHostDiffersFromSNI                         = "Host %q differs from SNI %q"
	msgIdentityChanged                            = "identity changed: %s %s"
	msgIncompleteComparison                       = "incomplete comparison: %+v"
	msgOfficialHostAndTLSArePreserved             = "%q %v"
	msgTLSFallbackSkipped                         = "TLS fallback skipped: %v"
	msgTestAssetRedirect                          = "%v: %v"
	msgUnauthorizedTUNDial                        = "unauthorized TUN dial"
	msgUnexpectedHost                             = "unexpected host %s"
	msgUnexpectedSuccessfulDial                   = "unexpected successful dial"
	test10001GithubCom                            = `[["10.0.0.1","github.com"]]`
	test1111443                                   = "1.1.1.1:443"
	test127001                                    = "127.0.0.1"
	test19216801                                  = "192.168.0.1"
	test19818010                                  = "198.18.0.10"
	test19818011                                  = "198.18.0.11"
	test19818011443                               = "198.18.0.11:443"
	test19818022                                  = "198.18.0.22"
	test19818022443                               = "198.18.0.22:443"
	test19818022GithubCom                         = `[["198.18.0.22","github.com"]]`
	test1981912                                   = "198.19.1.2"
	test8844                                      = "8.8.4.4"
	test8844443                                   = "8.8.4.4:443"
	test8888ParseHosts                            = `[["8.8.8.8"]]`
	testAbcdef                                    = "abcdef"
	testCertificate2                              = "CERTIFICATE"
	testDef                                       = "def"
	testExampleOrg443                             = "example.org:443"
	testFile                                      = "/file"
	testGithubCom443                              = "github.com:443"
	testGithubCom80                               = "github.com:80"
	testMissingCDNMapping                         = "missing CDN mapping"
	testOfficialUnreachable                       = "official unreachable"
	testOk                                        = "ok"
	testRSAPrivateKEY                             = "RSA PRIVATE KEY"
	testRelay                                     = "relay"
	testTUNOfficialThenEnabledRelay               = "TUN official then enabled relay"
	testTestOffline                               = "test offline"
	testUnreachableCDNMapping                     = "unreachable CDN mapping"
	url127001A                                    = "https://127.0.0.1/a"
	urlGithubCom444A                              = "https://github.com:444/a"
	urlGithubComA                                 = "http://github.com/a"
	urlGithubComEvilTestA                         = "https://github.com.evil.test/a"
	urlGithubComTest                              = "https://github.com/test"
	urlUserGithubComA                             = "https://user@github.com/a"
)

// relay_chain_test.go
const (
	msgBusyPreferredGroupHidIndependentOperator           = "busy preferred group hid independent operator"
	msgBusyQueueFailed                                    = "busy queue failed"
	msgCompletedEndpointNotPreferred                      = "completed endpoint not preferred"
	msgFailedStreamEndpointRetriedImmediately             = "failed stream endpoint retried immediately"
	msgFallback                                           = "fallback: %s %v"
	msgFreeIndependentOperatorDidNotWakeQueuedTask        = "free independent operator did not wake queued task"
	msgHeaderBudgetCancelledLiveBody                      = "header budget cancelled live body"
	msgIncorrectOperatorConcurrencyGroups                 = "incorrect operator concurrency groups"
	msgIndependentServiceInheritedOperatorLimit           = "independent service inherited operator limit"
	msgInvalidRangeContentAccepted                        = "invalid Range content accepted"
	msgOperatorAliasEscapedRetryAfter                     = "operator alias escaped Retry-After"
	msgOperatorConcurrencyExceeded                        = "operator concurrency exceeded"
	msgProbeAlteredConsentOrTriedOtherEndpoints           = "probe altered consent or tried other endpoints"
	msgQueueEndedEarly                                    = "queue ended early"
	msgQueuedTaskDidNotUnblock                            = "queued task did not unblock"
	msgResource404CooledDownWholeService                  = "resource 404 cooled down whole service"
	msgResumeOffsetLost                                   = "resume offset lost"
	msgUnknownServiceContacted                            = "unknown service contacted"
	testAsset                                             = "asset"
	testDisable                                           = "disable"
	testEnd                                               = "end"
	testGhProxyOrgCdnGhProxyOrgEdgeoneGhProxyOrgGhproxyNe = "gh-proxy.org,cdn.gh-proxy.org,edgeone.gh-proxy.org,ghproxy.net"
	testGhProxyOrgGhproxyNet                              = "gh-proxy.org,ghproxy.net"
	testUnknown                                           = "unknown"
	testWrong                                             = "wrong"
)

// relay_live_test.go
const (
	contentRangeFormat                                   = "bytes %d-%d/%d"
	envRelayCandidates                                   = "GHD_RELAY_CANDIDATES"
	envRelayIPS                                          = "GHD_RELAY_IPS"
	envRelayLIVE                                         = "GHD_RELAY_LIVE"
	fixtureLiveRelayResume                               = "https://github.com/jqlang/jq/releases/download/jq-1.8.2/does-not-exist-20261211.tar.gz"
	msgInitialResponse                                   = "initial response %d %s"
	msgMissingAsset                                      = "missing asset: %v"
	msgMissingAssetReturned                              = "missing asset returned %d"
	msgOversizedResponse                                 = "oversized response"
	msgPausedAtBytesVia                                  = "paused at %d bytes via %s"
	msgRelayIntegrityFailedAtBytes                       = "relay integrity failed at %d bytes"
	msgResume                                            = "resume %d %s"
	msgResumeOffsetSourceError                           = "resume %d: offset=%d, source=%s, error=%v"
	msgSetGHDRelayLIVE1ForPublicRelayCapabilityVerificat = "set GHD_RELAY_LIVE=1 for public relay capability verification"
	msgSha256MissingAssetHTTP404                         = "SHA256=%s, missing asset HTTP 404"
	rangeFormat                                          = "bytes=%d-"
	testTestOfficialConnectionFailure                    = "test official connection failure"
)

// relay_test.go
const (
	fixtureRelayDoesNotGuessIntegrityFromMIMEAndRespectsCooldown  = "<html>error</html>"
	fixtureRelayDoesNotGuessIntegrityFromMIMEAndRespectsCooldown2 = "https://evil.test/https://github.com/a/b/releases/download/v1/a"
	htmlMediaType                                                 = "text/html"
	msgAllLimitedServicesSucceeded                                = "all limited services succeeded"
	msgCanceledRequestSucceeded                                   = "canceled request succeeded"
	msgCoolingServiceRetried                                      = "cooling service retried"
	msgDisabledSourceUsed                                         = "disabled source used"
	msgEncodedResourceChanged                                     = "encoded resource changed: %s"
	msgHTMLStreamSlotLeaked                                       = "HTML stream slot leaked"
	msgHealthyOrAccessControlledOfficialRequestUsedRelay          = "healthy or access-controlled official request used relay"
	msgMIMERejectedAPotentiallyValidHTMLAsset                     = "MIME rejected a potentially valid HTML asset"
	msgObservedStreamFailureDidNotContinueAtRelay                 = "observed stream failure did not continue at relay"
	msgPrivateHeadersCrossedToRelay                               = "private headers crossed to relay"
	msgRangeOrSourceLost                                          = "Range or source lost"
	msgRetryAfterNotHonoredByServiceGroup                         = "Retry-After not honored by service group"
	msgServiceSlotLeaked                                          = "service slot leaked"
	msgServiceSlotReleasedBeforeStreamClose                       = "service slot released before stream close"
	msgUnapprovedFallbackStarted                                  = "unapproved fallback started"
	quotedV1                                                      = `"v1"`
	testApplicationOctetStream                                    = "application/octet-stream"
	testAuthorization                                             = "authorization"
	testBody                                                      = "body"
	testCookie                                                    = "cookie"
	testDigestMissing                                             = "digest-missing"
	testDisabled                                                  = "disabled"
	testHttpsApiGithubComReposAB                                  = "/https://api.github.com/repos/a/b"
	testHttpsGithubComABReleasesDownloadV1ATokenX                 = "/https://github.com/a/b/releases/download/v1/a?token=x"
	testLay                                                       = "lay"
	testLimited                                                   = "limited"
	testSecret                                                    = "secret"
	testShouldNotRestartKnownFailedStream                         = "should not restart known failed stream"
	testXTest                                                     = "X-Test"
)

// Shared fixtures
const (
	sampleGET = "GET"
	sampleX   = "x"
	text5000  = "5000"
)

// Shared values
const (
	fourthIndex = 3
	thirdIndex  = 2
	unitStep    = 1
)

// Test inputs and expectations
const (
	sampleCount0 = 0
	sampleCount1 = 1
	sampleCount2 = 2
	sampleCount3 = 3
	sampleCount5 = 5
	sampleCount6 = 6

	sampleCount12 = 12

	sampleCount27  = 27
	sampleCount30  = 30
	sampleCount45  = 45
	sampleCount60  = 60
	sampleCount64  = 64
	sampleCount77  = 77
	sampleCount100 = 100
	sampleCount101 = 101
	sampleCount123 = 123
	sampleCount150 = 150

	sampleCount234       = 234
	sampleCount300       = 300
	sampleSize512        = 512
	sampleSize2048       = 2048
	sampleSize16384      = 16384
	sampleSize65537      = 65537
	sampleSize1700000000 = 1700000000
	testMilliseconds2    = 2
	testMilliseconds10   = 10
	testMilliseconds20   = 20
	testMilliseconds40   = 40
	testMilliseconds50   = 50
	testMilliseconds80   = 80
	testMilliseconds81   = 81
	testMilliseconds90   = 90
	testMilliseconds100  = 100
	testMilliseconds500  = 500
	testMinutes2         = 2
	testMinutes3         = 3
	testMinutes29        = 29
	testMinutes30        = 30
	testSeconds5         = 5
	testSeconds8         = 8
	testSeconds27        = 27
	testSeconds30        = 30
	testSeconds45        = 45
	testSeconds55        = 55
	testSeconds90        = 90
	testSeconds120       = 120
	wantCount0           = 0
	wantCount1           = 1
	wantCount2           = 2
	wantCount3           = 3
	wantCount4           = 4
	wantCount5           = 5
	wantCount6           = 6
	wantCount7           = 7
	wantCount15          = 15
	wantCount100         = 100
	wantCount101         = 101
	wantCount102         = 102
	wantCount129         = 129
	wantCount250         = 250
)
