package app

// Shared test data
const (
	testV1 = "v1"
)

// asset_order_test.go
const (
	msgAcceptedDuplicateRoute = "accepted duplicate route"
	wantLanguageLabel         = "Language"
)

// checks_test.go
const (
	msgLiveChecksMutated                        = "live checks mutated"
	msgUnexpectedReport                         = "unexpected report: %+v"
	sourceOfficialMapping                       = "official-mapping"
	sourceSystemDNS                             = "system-dns"
	test192021                                  = "192.0.2.1"
	testConnectionFailedAtExampleInvalid        = "connection failed at example.invalid"
	testContextDeadlineExceededAtExampleInvalid = "context deadline exceeded at example.invalid"
	testExampleCA                               = "Example CA"
)

// diagnostics_test.go
const (
	msgNotRotated              = "not rotated"
	msgUserPathInDiagnostics   = "user path in diagnostics"
	test010                    = "0.1.0"
	testA                      = "a"
	testAsset                  = "asset"
	testB                      = "b"
	testC                      = "c"
	testCheckUpdate            = "check_update"
	testDisk                   = "disk"
	testHttp404                = "http_404"
	testMissing                = "-missing"
	testORepo                  = "o/repo"
	testSecret                 = "secret"
	testStartup                = "startup"
	urlExampleOrgSecretPrivate = "https://example.org/?secret=private"
)

// workflow_test.go
const (
	extZip                                               = ".zip"
	fixtureLegacyReleaseCacheRefetchedOnce               = `{"id":42,"tag_name":"v1","body":"notes","published_at":"2026-12-10T02:03:04Z"}`
	fixtureQueryCacheAndRefresh                          = `{"id":30,"tag_name":"v1","assets":[]}`
	headerIfModifiedSince                                = "If-Modified-Since"
	headerIfNoneMatch                                    = "If-None-Match"
	msgBaselineOrPreferences                             = "baseline or preferences"
	msgClearArchives                                     = "clear archives"
	msgClearedATaskWithoutDurableHistory                 = "cleared a task without durable history: %+v"
	msgDirectIndexingShouldStillReportARepositoryMismatc = "direct indexing should still report a repository mismatch"
	msgExpectedOneFullFetchAndOneRefreshGotRequests      = "expected one full fetch and one refresh, got %d requests"
	msgFileLost                                          = "file lost"
	msgInvalidPreferenceAccepted                         = "invalid preference accepted"
	msgNetworkSettings                                   = "network settings"
	msgQuery                                             = "query %d: %+v %v"
	msgReappeared                                        = "reappeared"
	msgReconciliationDiscardedACompletedTask             = "reconciliation discarded a completed task"
	msgTaskNotCleared                                    = "task not cleared"
	msgUnexpectedHistory                                 = "unexpected history: %+v %v"
	msgUpgradedSnapshotLostItsValidator                  = "upgraded snapshot lost its validator"
	parentDir                                            = ".."
	sourceOfficial                                       = "official"
	sourceOfficialAPI                                    = "official-api"
	testDownload                                         = "download"
	testEtag                                             = "etag"
	testEtag2                                            = "Etag"
	testFetchedAt                                        = "fetched_at"
	testLastModified                                     = "last_modified"
	testNew                                              = "new"
	testNewProject                                       = "new/project"
	testNotes                                            = "notes"
	testO                                                = "o"
	testOR                                               = "o/r"
	testOld                                              = "old"
	testOrg                                              = "Org"
	testOrgTool                                          = "Org/tool"
	testProject                                          = "project"
	testProvider                                         = "provider"
	testR                                                = "r"
	testReleaseV1                                        = "release/v1"
	testReleaseZip                                       = "release.zip"
	testRemoveApp                                        = "remove_app"
	testSame                                             = "same"
	testSource                                           = "source."
	testTagName                                          = "tag_name"
	testTarGz                                            = "tar.gz"
	testTest                                             = "test"
	testTool                                             = "tool"
	testZip                                              = "zip"
	urlGithubComNewProjectReleasesDownloadV1FileZip      = "https://github.com/new/project/releases/download/v1/file.zip"
	urlGithubComORArchiveRefsTagsReleaseV1               = "https://github.com/o/r/archive/refs/tags/release%2Fv1."
	urlGithubComOwnerAppReleasesDownloadV1ReleaseZip     = "https://github.com/owner/app/releases/download/v1/release.zip"
)

// Shared fixtures
const (
	fileAppArm64Dmg                           = "App-arm64.dmg"
	pathReposExampleClient                    = "/repos/example/client"
	sampleArm64                               = "arm64"
	sampleDmg                                 = "dmg"
	sampleEmptyObject                         = "{}"
	sampleRecurring                           = "recurring"
	sampleSubNoRelease                        = "sub_no_release"
	urlGithubComExampleClientReleasesDownload = "https://github.com/example/client/releases/download/v1.3/App-arm64.dmg"
)

// Shared values
const (
	bitUnit       = 1
	directoryMode = 0755
	fifthIndex    = 4
	firstPage     = 1
	fourthIndex   = 3
	kibShift      = 10
	mibShift      = 20
	noHTTPStatus  = 0
	secondIndex   = 1
	sixthIndex    = 5
	thirdIndex    = 2
	unitStep      = 1
)

// Test inputs and expectations
const (
	sampleBytes2    = 2
	sampleBytes3    = 3
	sampleBytes4    = 4
	sampleBytes5    = 5
	sampleBytes512  = 512
	sampleBytes1234 = 1234
	sampleCount0    = 0
	sampleCount1    = 1
	sampleCount2    = 2
	sampleCount3    = 3
	sampleCount4    = 4
	sampleCount5    = 5
	sampleCount6    = 6
	sampleCount7    = 7
	sampleCount8    = 8
	sampleCount9    = 9
	sampleCount10   = 10
	sampleCount12   = 12
	sampleCount15   = 15
	sampleCount16   = 16
	sampleCount20   = 20
	sampleCount22   = 22
	sampleCount32   = 32
	sampleCount49   = 49
	sampleCount50   = 50
	sampleCount100  = 100
	sampleCount101  = 101
	sampleCount150  = 150
	sampleCount300  = 300
	sampleCount301  = 301
	sampleCount1000 = 1000
	sampleID1       = 1
	sampleID2       = 2
	sampleID3       = 3
	sampleID4       = 4
	sampleID11      = 11
	sampleID42      = 42
	sampleID43      = 43
	sampleID100     = 100
	sampleID101     = 101
	sampleID301     = 301
	sampleID304     = 304
	sampleSize1536  = 1536
	testHours2      = 2
	testHours3      = 3
	testHours4      = 4
	testHours5      = 5
	testHours6      = 6
	testHours10     = 10
	testHours23     = 23
	testHours24     = 24
	testHours25     = 25
	testMinutes2    = 2
	testMinutes29   = 29
	testMinutes30   = 30
	testMinutes90   = 90
	testSeconds25   = 25
	wantCount0      = 0
	wantCount1      = 1
	wantCount2      = 2
	wantCount3      = 3
	wantCount4      = 4
	wantCount5      = 5
	wantCount6      = 6
	wantCount7      = 7
	wantCount8      = 8
	wantCount9      = 9
	wantCount12     = 12
	wantCount18     = 18
	wantCount20     = 20
	wantCount32     = 32
	wantCount33     = 33
	wantCount50     = 50
	wantCount51     = 51
	wantCount301    = 301
	wantCount400    = 400
)
