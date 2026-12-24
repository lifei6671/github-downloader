package library

type iconReason string

const (
	codeImageMissing     iconReason = "image_missing"
	codeNoCandidate      iconReason = "no_candidate"
	codeRateLimited      iconReason = "rate_limited"
	codeRequestFailed    iconReason = "request_failed"
	codeRequestRejected  iconReason = "request_rejected"
	codeUnsupportedImage iconReason = "unsupported_image"
)

// Errors
const (
	errMsgIconHTTP                      = "icon HTTP %d"
	errMsgInvalidApplicationIcon        = "invalid application icon"
	errMsgInvalidIconRepositoryOrBranch = "invalid icon repository or branch"
	errMsgReleaseRepositoryMismatch     = "release repository mismatch"
	errMsgRepositoryIdentityChanged     = "repository identity changed"
	errMsgUnexpectedIcon304             = "unexpected icon 304"
	errMsgUnknownLibraryAction          = "unknown library action"
)

// Formats
const (
	hexFormat          = "%x"
	iconCacheKeyFormat = "%s/%s/%d/%d"
	iconFilenameFormat = "%d.png"
	iconKeyFormat      = "library_icon/%d"
	idPathFormat       = "%s/%d"
	localIconKeyFormat = "library_icon_local/%d"
	taskErrorFormat    = "%w for task %s"
)

// HTTP headers
const (
	headerETag            = "ETag"
	headerIfModifiedSince = "If-Modified-Since"
	headerIfNoneMatch     = "If-None-Match"
	headerLastModified    = "Last-Modified"
)

// Sources
const (
	sourceTag = "source"
)

// Text and separators
const (
	backtickFence      = "```"
	comma              = ","
	dot                = "."
	emptyString        = ""
	iconSizeText       = "128"
	lineBreak          = "\n"
	parentDir          = ".."
	queryOrFragment    = "?#"
	secondLevelHeading = "##"
	slash              = "/"
	space              = " "
	tabSeparator       = "\t"
	tildeFence         = "~~~"
	unsafeHostChars    = ":%"
)

// icon.go
const (
	extIco               = ".ico"
	extSvg               = ".svg"
	httpsScheme          = "https"
	iconDirectory        = "icons"
	readmeFilename       = "README.md"
	temporaryIconPattern = "icon-*"
)

// icon_fallback.go
const (
	pathAssetsIconPng        = "assets/icon.png"
	pathBuildIconIco         = "build/icon.ico"
	pathTouchIcon            = "public/apple-touch-icon.png"
	pathWebAppIcon           = "public/branding/web-app-icon-192.png"
	pathWebFavicon           = "public/favicon.ico"
	pathSrcTauriIconsIconPng = "src-tauri/icons/icon.png"
	textJavaScript           = "JavaScript"
	textRust                 = "Rust"
	textTypeScript           = "TypeScript"
)

// icon_ico.go
const (
	pngSignature = "\x89PNG\r\n\x1a\n"
)

// icon_readme.go
const (
	altAttribute         = "alt"
	extJpeg              = ".jpeg"
	extJpg               = ".jpg"
	extPng               = ".png"
	fourSpaces           = "    "
	headingPrefix        = "<h2"
	imageTag             = "img"
	invalidRepoChars     = "\\%\x00\r\n"
	patternIconCode      = "(?is)<(?:pre|code|script)\\b[^>]*>.*?(?:</(?:pre|code|script)>|$)"
	patternIconComments  = "(?s)<!--.*?(?:-->|$)"
	patternIconInline    = "`[^`\\n]*`"
	patternIconMarkdown  = "!\\[([^]\\n]*)\\](?:\\(\\s*<?([^\\s)>]+)>?[^)\\n]*\\)|\\[([^]\\n]*)\\])"
	patternIconReference = "(?m)^ {0,3}\\[([^]\\n]+)\\]:[ \\t]*<?([^\\s>]+)"
	patternIconRepo      = "^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$"
	patternIconSkip      = "(?i)badge|shields|sponsor|donat|screenshot|preview|banner|app.?store|google.?play|workflow|coverage|build.status|(^|[^a-z])(ci|downloads?|releases?|version)([^a-z]|$)|截图|下载|赞助|预览"
	patternIconWord      = "(?i)(^|[^a-z])(logo|icon)([^a-z]|$)"
	pictureTag           = "picture"
	srcAttribute         = "src"
	srcsetAttribute      = "srcset"
	textIcon             = " icon"
	textLogo             = " logo"
)

// icon_windows.go
const (
	extExe                              = ".exe"
	extMsi                              = ".msi"
	fieldError                          = "error"
	fieldLastError                      = "last_error"
	fieldStatus                         = "status"
	installerDLL                        = "msi.dll"
	kernelDLL                           = "kernel32.dll"
	procEnumResourceNamesW              = "EnumResourceNamesW"
	procFindResourceW                   = "FindResourceW"
	procMsiCloseHandle                  = "MsiCloseHandle"
	procMsiDatabaseOpenViewW            = "MsiDatabaseOpenViewW"
	procMsiOpenDatabaseW                = "MsiOpenDatabaseW"
	procMsiRecordReadStream             = "MsiRecordReadStream"
	procMsiViewExecute                  = "MsiViewExecute"
	procMsiViewFetch                    = "MsiViewFetch"
	textEnumerateIconResources          = "enumerate icon resources"
	textFindIconResource                = "find icon resource"
	textReleaseIconModule               = "release icon module"
	textReleaseInstallerHandleFailed    = "release installer handle failed"
	textWindowsInstallerIconQueryFailed = "Windows Installer icon query failed"
)

// library.go
const (
	candidateTagKey     = "candidate_tag"
	keyAssetChanged     = "asset_changed"
	keyByCustom         = "by_custom"
	keyByName           = "by_name"
	keyByRelease        = "by_release"
	keyByStars          = "by_stars"
	keyCheckLimited     = "check_limited"
	keyDifferentVersion = "different_version"
	keyDownloadedLatest = "downloaded_latest"
	IdentityChanged     = "identity_changed"
	keyIdentityChanged  = IdentityChanged
	keyPinApp           = "pin_app"
	keyRefreshFailed    = "refresh_failed"
	keyRemoveApp        = "remove_app"
	keyResumeTracking   = "resume_tracking"
	keyStopTracking     = "stop_tracking"
	keyTrackingPaused   = "tracking_paused"
	keyUnknownVersion   = "unknown_version"
	keyUnpinApp         = "unpin_app"
	keyUpdateAvailable  = "update_available"
	releaseKind         = "release"
	releaseListKind     = "release_including_previews"
	repositoryKind      = "repository"
	keyNotDownloaded    = "not_downloaded"
	tagKind             = "tag"
)

// Shared values
const (
	emptyCount      = 0
	firstIndex      = 0
	indexStep       = 1
	lastIndexOffset = 1
	noHTTPStatus    = 0
	privateDirMode  = 0700
	secondIndex     = 1
	signalBuffer    = 1
	unsetID         = 0
)

const (
	maxBackoffHours       = 6
	initialBackoffMinutes = 5
	maxBackoffShift       = 7
	hoursPerDay           = 24
	minIconSize           = 32
)
