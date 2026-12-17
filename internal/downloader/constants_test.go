package downloader

// Shared test data
const (
	databaseFilename    = "state.db"
	headerContentLength = "Content-Length"
	quotedV1            = `"v1"`
	slash               = "/"
	testAbc             = "abc"
	testAssetBin        = "asset.bin"
	testBytes4          = "bytes=4-"
	testData            = "data"
	testX               = "x"
)

// bandwidth_test.go
const (
	msgCanceledWait                           = "canceled wait"
	msgExpectedOneSharedLimitFor16KiBAt32KiBS = "expected one shared limit for 16 KiB at 32 KiB/s"
	msgIncorrectElapsedTime                   = "incorrect elapsed time"
	msgLimitNotRemovedImmediately             = "limit not removed immediately"
)

// destination_test.go
const (
	applicationName        = "GitHub Downloader"
	msgAccepted            = "accepted %q"
	msgExistingFileChanged = "existing file changed: %q %v"
	parentDir              = ".."
	testA                  = "a\n"
	testAB                 = "a/b"
	testAB2                = "a\\b"
	testAB3                = "a:b"
	testEscape             = "../escape"
	testExample1TarGz      = "example (1).tar.gz"
	testExample2TarGz      = "example (2).tar.gz"
	testTest               = "test"
	testTrailing           = "trailing."
)

// engine_test.go
const (
	msgBadResumeHeaders                       = "bad resume headers: %v"
	msgCancellationCommitsSafePrefixAndStops  = "%v"
	msgCancellationCommitsSafePrefixAndStops2 = "%+v"
	msgChangedTemporaryFilePublished          = "changed temporary file published"
	msgExistingFileAccepted                   = "existing file accepted"
	msgExpectedResponseCloseErrorGot          = "expected response close error, got %v"
	msgFileOrCompletionMismatch               = "file or completion mismatch"
	msgInvalidTransferPublished               = "invalid transfer published"
	msgInvalidTransferSucceeded               = "invalid transfer succeeded"
	msgPrefixTailRecoveryFailed               = "prefix/tail recovery failed"
	msgRecoveryShouldNotAccessNetwork         = "recovery should not access network"
	msgRecoveryShouldNotRequestNetwork        = "recovery should not request network"
	msgUnexpectedFinalFile                    = "unexpected final file"
	msgUnexpectedPublicationAfterCloseFailure = "unexpected publication after close failure: %v"
	msgUnsafeCheckpoint                       = "unsafe checkpoint"
	msgWorkerDidNotStop                       = "worker did not stop"
	testAbcdefghij                            = "abcdefghij"
	testAsset                                 = "asset"
	testBytes134                              = "bytes 1-3/4"
	testBytes4910                             = "bytes 4-9/10"
	testDigest                                = "digest"
	testElse                                  = "else"
	testEvil                                  = "evil"
	testRange                                 = "range"
	testResponseCloseFailed                   = "response close failed"
	testUncommittedGarbage                    = "uncommitted garbage"
)

// history_test.go
const (
	msgCapacity             = "capacity: %v"
	msgHistory              = "history %v, %v"
	msgPublishedFileChanged = "published file changed"
	msgStartTimeout         = "start timeout"
	msgTaskRows             = "task rows %d, %v"
	testAbcXyz              = "abc/xyz"
	testAnother             = "-another"
	testV2                  = "v2"
	testXyz                 = "xyz"
	wantReleaseItems        = "%d"
)

// queue_test.go
const (
	extCli                                               = ".cli"
	msgDidNotWait                                        = "did not wait: %v"
	msgDownloadedVerifiedTask                            = "downloaded=%t verified=%t task=%+v"
	msgDuplicateAdmission                                = "duplicate admission %v"
	msgExit                                              = "exit: %v"
	msgExpectedFailure                                   = "expected failure"
	msgFailedTask                                        = "failed task: %+v"
	msgInconsistentSnapshot                              = "inconsistent snapshot: %+v"
	msgMissingActiveDownload                             = "missing active download"
	msgNewlyQueuedDownloadsMustBlockAnUnconfirmedQuit    = "newly queued downloads must block an unconfirmed quit"
	msgPausedCanceledAndCompletedTasksShouldNotPromptOnE = "paused, canceled and completed tasks should not prompt on exit"
	msgPublishedErr                                      = "published %q, err=%v"
	msgResumeHeaders                                     = "resume headers: %v"
	msgStartedWant                                       = "started %d, want %d"
	msgStartedWhileFull                                  = "started %d while full"
	msgTaskRestart                                       = "task %d restart=%v"
	msgTaskStateWant                                     = "task %d state %s, want %s"
	msgTransientSampleAdvancedCheckpoint                 = "transient sample advanced checkpoint"
	msgUnexpectedDurableSnapshot                         = "unexpected durable snapshot: %s %v"
	msgUnexpectedExtraHTTPTransfer                       = "unexpected extra HTTP transfer"
	msgUnexpectedRestart                                 = "unexpected restart: %+v"
	msgUnexpectedStartupWork                             = "unexpected startup work: %+v"
	msgWorkerErrorWant                                   = "worker %d error: %v want %v"
	test8                                                = "8"
	testAbcd                                             = "abcd"
	testAbcdefgh                                         = "abcdefgh"
	testBytes478                                         = "bytes 4-7/8"
	testBytesPerSecond                                   = "BytesPerSecond"
	testEfgh                                             = "efgh"
	testOk                                               = "ok"
	testOld                                              = "old"
	testRunQueuedAdmissionAndCancellation                = "%s.%d"
	testTransferred                                      = "Transferred"
	testVerifiedBytes                                    = "VerifiedBytes"
)

// source_test.go
const (
	fixtureHTMLAttachmentUsesDigestInsteadOfMIMEGuess = "<html><body>proxy failed</body></html>"
	headerContentType                                 = "Content-Type"
	htmlMediaType                                     = "text/html"
	msgAcceptedInvalidRelayData                       = "accepted invalid relay data"
	msgCallsErr                                       = "calls=%d err=%v"
	msgCorruptRelayPublished                          = "corrupt relay published"
	msgExpectedRejectedRelayData                      = "expected rejected relay data"
	msgFailedEndpointOrCheckpointNotPropagated        = "failed endpoint or checkpoint not propagated"
	msgHTMLErrorPageBecameACompletedAsset             = "HTML error page became a completed asset"
	msgHTMLErrorPagePublished                         = "HTML error page published"
	msgLegitimateHTMLRejected                         = "legitimate HTML rejected: %v"
	msgLostRejectedSourceOrPrematurelyResetTask       = "lost rejected source or prematurely reset task: %+v"
	msgNewTaskInheritedAStreamFailure                 = "new task inherited a stream failure"
	msgPause                                          = "pause: %v"
	msgRequestsTask                                   = "requests=%d task=%+v"
	msgRouteChangesMustNotReorderARunningTask         = "route changes must not reorder a running task"
	msgSizeErr                                        = "%s: size=%d err=%v"
	msgUnverifiedOutputExists                         = "unverified output exists"
	msgWrongProvenanceOrDigest                        = "wrong provenance or digest: %+v"
	testA2                                            = "a"
	testAbcdef                                        = "abcdef"
	testBad                                           = "bad"
	testBytes3                                        = "bytes=3-"
	testBytes356                                      = "bytes 3-5/6"
	testDef                                           = "def"
	testErrorPage                                     = "error page"
	testGhProxy                                       = "gh-proxy"
	testGhproxyNet                                    = "ghproxy-net"
	testGood                                          = "good"
	testInferredLengthAndWrongDigest                  = "inferred length and wrong digest"
	testOops                                          = "oops"
	testOversizedStream                               = "oversized stream"
	testTrustedDigestWasNotPassedToTransport          = "trusted digest was not passed to transport"
	testUnexpectedPlainRequest                        = "unexpected plain request"
	testUnsafePartialRequestWithoutAValidator         = "unsafe partial request without a validator"
	testWrongContentLength                            = "wrong Content-Length"
	testX2                                            = "X"
	urlGithubComABReleasesDownloadV1A                 = "https://github.com/a/b/releases/download/v1/a"
	urlGithubComORReleasesDownloadV1Data              = "https://github.com/o/r/releases/download/v1/data"
)

// space_test.go
const (
	msgTaskRequestsErr      = "task=%+v requests=%d err=%v"
	test4611686018427387904 = "4611686018427387904"
)

// Shared values
const (
	bitUnit       = 1
	directoryMode = 0755
	fifthIndex    = 4
	fourthIndex   = 3
	signalBuffer  = 1
	singleItem    = 1
	thirdIndex    = 2
	unitStep      = 1
)

// Test inputs and expectations
const (
	sampleBytes0        = 0
	sampleBytes2        = 2
	sampleBytes4        = 4
	sampleBytes6        = 6
	sampleBytes8        = 8
	sampleBytes10       = 10
	sampleBytes4096     = 4096
	sampleCount0        = 0
	sampleCount1        = 1
	sampleCount2        = 2
	sampleCount3        = 3
	sampleCount4        = 4
	sampleCount5        = 5
	sampleCount6        = 6
	sampleCount7        = 7
	sampleCount9        = 9
	sampleCount10       = 10
	sampleCount16       = 16
	sampleCount32       = 32
	sampleID1           = 1
	sampleID2           = 2
	sampleID3           = 3
	sampleID7           = 7
	sampleID9           = 9
	sampleSize1024      = 1024
	sampleSize4096      = 4096
	sampleSize4097      = 4097
	sampleSize10000     = 10000
	sampleSize32768     = 32768
	sampleSize40000     = 40000
	testMilliseconds300 = 300
	testMilliseconds440 = 440
	testSeconds3        = 3
	testSeconds5        = 5
	testSeconds8        = 8
	testSeconds10       = 10
	wantCount0          = 0
	wantCount1          = 1
	wantCount2          = 2
	wantCount3          = 3
	wantCount4          = 4
	wantCount5          = 5
	wantCount8          = 8
	wantCount62         = 62
)
