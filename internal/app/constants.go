package app

// Diagnostics
const (
	codeCanceled          = "canceled"
	codeConnectionFailed  = "connection_failed"
	codeDeadline          = "deadline"
	codeFailed            = "failed"
	codeInsufficientSpace = "insufficient_space"
	codeOK                = "ok"
	codeRateLimited       = "rate_limited"
	codeSyntheticDNS      = "synthetic_dns"
	codeTimeout           = "timeout"
)

// Errors
const (
	errMsgInvalidPreferences      = "invalid preferences"
	errMsgInvalidSavedPreferences = "invalid saved preferences"
)

// Formats
const (
	formatDiagnosticSummary = ProductName + " %s\nOS=%s/%s\nMapping=%t\nRefreshMinutes=%d\nFallback=%t\nConcurrency=%d\nMaxBytesPerSecond=%d\nAutoCheck=%t\n"
	httpCodeFormat          = "http_%d"
	typeFormat              = "%T"
)

// Languages
const (
	languageChinese = "zh-Hans"
	languageEnglish = "en"
)

// Text and separators
const (
	emptyString = ""
	slash       = "/"
)

// app.go
const (
	ProductName = "GitTrove"
	// Keep the existing profile, including settings, history and cached data.
	applicationDirName  = "GitHubDownloader"
	databaseFilename    = "state.db"
	fallbackSettingsKey = "attachment_fallback"
)

// diagnostics.go
const (
	ext1                      = ".1"
	fieldErrorType            = "error_type"
	fieldResult               = "result"
	logsDirectory             = "logs"
	pathDesktopLog            = "desktop.log"
	systemWindows             = "windows"
	textDesktopLogUnavailable = "desktop log unavailable"
)

// downloads.go
const (
	recentQueriesKey = "recent_queries"
)

// preferences.go
const (
	preferencesKey = "preferences"
	themeDark      = "theme_dark"
	themeLight     = "theme_light"
	themeSystem    = "theme_system"
)

// Shared values
const (
	emptyCount      = 0
	firstIndex      = 0
	gibShift        = 30
	indexStep       = 1
	initialRevision = 0
	lastIndexOffset = 1
	privateDirMode  = 0700
	privateFileMode = 0600
	signalBuffer    = 1
	singleItem      = 1
	unsetID         = 0
)

const githubHost = "github.com"
