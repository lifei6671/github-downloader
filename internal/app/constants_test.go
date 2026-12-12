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
	githubHost                                  = "github.com"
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
