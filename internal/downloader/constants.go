package downloader

// Diagnostics
const (
	codeTemporaryCleanupFailed = "temporary_cleanup_failed"
)

// Errors
const (
	errMsgActiveDownloadLimitReached                       = "active download limit reached"
	errMsgDestinationAlreadyExists                         = "destination already exists"
	errMsgDownloadAttemptsExhausted                        = "download attempts exhausted"
	errMsgDownloadExceedsExpectedSizeOr20GiBLimit          = "download exceeds expected size or 20 GiB limit"
	errMsgDownloadPausedByUser                             = "download paused by user"
	errMsgEncodedDownloadResponseRefused                   = "encoded download response refused"
	errMsgInsufficientDiskSpaceForDownloadAnd256MiBReserve = "insufficient disk space for download and 256 MiB reserve"
	errMsgInvalidContentRange                              = "invalid Content-Range"
	errMsgInvalidDownloadDestination                       = "invalid download destination"
	errMsgInvalidResource                                  = "invalid resource"
	errMsgInvalidSHA256                                    = "invalid SHA-256"
	errMsgPendingPublicationFileFailedVerification         = "pending publication file failed verification"
	errMsgPublishWithoutOverwrite                          = "publish without overwrite: %w"
	errMsgQueryDownloadVolume                              = "query download volume: %w"
	errMsgRangeResponseLengthMismatch                      = "range response length mismatch"
	errMsgRemovePreviousTemporaryFile                      = "remove previous temporary file: %w"
	errMsgResourceLengthChanged                            = "resource length changed"
	errMsgResourceLengthMismatch                           = "resource length mismatch"
	errMsgResourceRestartLimitReached                      = "resource restart limit reached"
	errMsgResourceValidatorChanged                         = "resource validator changed"
	errMsgSHA256Mismatch                                   = "SHA-256 mismatch"
	errMsgTaskAlreadyRunning                               = "task already running"
	errMsgTaskControllerIsStopping                         = "task controller is stopping"
	errMsgTaskIsCompleted                                  = "task is completed"
	errMsgTaskIsFinished                                   = "task is finished"
	errMsgTemporaryPathIsNotARegularFile                   = "temporary path is not a regular file"
	errMsgUnconfirmedTemporaryFile                         = "cannot confirm ownership of temporary download file"
	errMsgUnexpectedDownloadStatus                         = "unexpected download status"
	errMsgUnknownTask                                      = "unknown task"
)

// Formats
const (
	contentRangeFormat = "bytes %d-%d/%d"
	numberedNameFormat = "%s (%d)%s"
	rangeFormat        = "bytes=%d-"
)

// HTTP headers
const (
	headerAcceptEncoding  = "Accept-Encoding"
	headerContentEncoding = "Content-Encoding"
	headerContentRange    = "Content-Range"
	headerETag            = "ETag"
	headerIfRange         = "If-Range"
	headerRange           = "Range"
)

// Sources
const (
	sourceOfficial    = "official"
	sourceOfficialAPI = "official-api"
	sourceOfficialWeb = "official-web"
)

// Task states
const (
	StateCanceled    = "Canceled"
	StateCompleted   = "Completed"
	StateDownloading = "Downloading"
	StateFailed      = "Failed"
	StateFinalizing  = "Finalizing"
	StatePaused      = "Paused"
	StateQueued      = "Queued"
	StateResolving   = "Resolving"
	StateVerifying   = "Verifying"
)

// Text and separators
const (
	backslash         = "\\"
	doubleQuote       = "\""
	emptyString       = ""
	generationPrefix  = "-g"
	trailingNameChars = " ."
	weakETagPrefix    = "W/"
)

// destination.go
const (
	extTarGz             = ".tar.gz"
	invalidFilenameChars = "/\\:*\"?<>|"
)

// engine.go
const (
	extPart          = ".part"
	identityEncoding = "identity"
	tempFilePrefix   = ".github-downloader-"
)

// Shared values
const (
	emptyCount      = 0
	firstIndex      = 0
	gibShift        = 30
	indexStep       = 1
	kibShift        = 10
	lastIndexOffset = 1
	mibShift        = 20
	privateFileMode = 0600
	secondIndex     = 1
	unsetID         = 0
)

const (
	transferBufferKiB = 128
	emptyBytes        = 0
)
