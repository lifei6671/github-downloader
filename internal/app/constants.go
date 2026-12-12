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
	formatDiagnosticSummary = "GitHub Downloader %s\nOS=%s/%s\nMapping=%t\nRefreshMinutes=%d\nFallback=%t\nConcurrency=%d\nMaxBytesPerSecond=%d\nAutoCheck=%t\n"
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
