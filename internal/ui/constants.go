package ui

// Diagnostics
const (
	codeCanceled         = "canceled"
	codeConnectionFailed = "connection_failed"
	codeDeadline         = "deadline"
	eventAttributePrefix = "on"
	eventCheckUpdate     = "check_update"
	eventLoadDiagnostics = "load_diagnostics"
	eventLoadIcon        = "load_icon"
	eventNetworkChange   = "network_change"
	eventProbeRelay      = "probe_relay"
	eventRefreshIcon     = "refresh_icon"
	eventRefreshMapping  = "refresh_mapping"
	eventReleaseQuery    = "release_query"
	eventShutdown        = "shutdown"
	eventTraySetup       = "tray_setup"
)

// Formats
const (
	countFormat              = "%d/%d"
	formatCheckDetails       = "%s    %s    %s    %s\nDNS %s    TCP %s    TLS %s    HTTP %s"
	formatDiagnosticTools    = "%s   %s   %s   %s\n%s\n"
	httpErrorFormat          = "%s (HTTP %d)"
	httpStatusFormat         = "HTTP %d"
	httpsStatusFormat        = "HTTPS / HTTP %d"
	jpegFormat               = "jpeg"
	jpgFormat                = "jpg"
	millionFormat            = "%.1fM"
	millisecondFormat        = "%.0f ms"
	paddedPercentFormat      = "  %d%%"
	parenthesizedCountFormat = "(%d)"
	percentFormat            = "%.0f%%"
	pngFormat                = "png"
	preciseMillisecondFormat = "%.1f ms"
	progressFormat           = "%s %.0f%%"
	quantityFormat           = "%.1f %s"
	shareCountFormat         = "%s  %.1f%%  (%d)"
	spacedCountFormat        = "%d / %d"
	thousandFormat           = "%.1fk"
	zipFormat                = "zip"
)

// Hosts
const (
	apiHost           = "api.github.com"
	githubHost        = "github.com"
	objectsHost       = "objects.githubusercontent.com"
	rawHost           = "raw.githubusercontent.com"
	releaseAssetsHost = "release-assets.githubusercontent.com"
)

// Icon names
const (
	iconAdd            = "add"
	iconEdit           = "edit"
	iconPalette        = "palette"
	iconArrowUp        = "arrow-up"
	iconArrowDown      = "arrow-down"
	iconDeleteBin      = "delete-bin"
	iconFolderTransfer = "folder-transfer"
	iconFolderAdd      = "folder-add"
	iconHistory        = "history"
	iconApps2          = "apps-2"
	iconArrowDownS     = "arrow-down-s"
	iconArrowRightS    = "arrow-right-s"
	iconBox3           = "box-3"
	iconCheck          = "check"
	iconCheckboxCircle = "checkbox-circle"
	iconClipboard      = "clipboard"
	iconClose          = "close"
	iconCodeSSlash     = "code-s-slash"
	iconErrorWarning   = "error-warning"
	iconExternalLink   = "external-link"
	iconFileText       = "file-text"
	iconFocus3         = "focus-3"
	iconFolder         = "folder"
	iconInformation    = "information"
	iconLogout         = "logout-box-r"
	iconMore           = "more"
	iconNodeTree       = "node-tree"
	iconPlay           = "play"
	iconRestart        = "restart"
	iconRouter         = "router"
	iconSearch         = "search"
	iconServer         = "server"
	iconSettings3      = "settings-3"
	iconShieldCheck    = "shield-check"
	iconStar           = "star"
	iconTerminal       = "terminal"
	iconTime           = "time"
)

// Languages
const (
	languageChinese = "zh-Hans"
	languageEnglish = "en"
)

// Sources
const (
	sourceLocalPreference = "local-preference"
	sourceOfficial        = "official"
	sourceOfficialAPI     = "official-api"
	sourceOfficialMapping = "official-mapping"
	sourceOfficialWeb     = "official-web"
	sourceSystemDNS       = "system-dns"
)

// Text and separators
const (
	arrowSeparator  = " → "
	commentEnd      = "-->"
	dot             = "."
	doubleSpace     = "  "
	emDash          = "—"
	emptyString     = ""
	enDash          = "–"
	hashSign        = "#"
	hyphen          = "-"
	lineBreak       = "\n"
	parentDir       = ".."
	pathSlash       = "/"
	perSecondSuffix = "/s"
	questionMark    = "?"
	singleSpace     = " "
	spacedSlash     = " / "
	tripleSpace     = "   "
	versionPrefix   = "v"
	zeroPercent     = "0%"
	zeroText        = "0"
)

// address_table.go
const (
	clockLayout = "15:04"
)

// asset_order.go
const (
	hex00000060 = "#00000060"
	hex004BC326 = "#004bc326"
	hex2E3135   = "#2e3135"
	hex858DA4   = "#858da4"
	hexA3ABC0   = "#a3abc0"
	hexE4E4E9   = "#e4e4e9"
)

// assets.go
const (
	archiveTagPath       = "/archive/refs/tags/"
	borderHoverDarkHex   = "#5378bf"
	borderLightHex       = "#e8eeff"
	focusedBorderDarkHex = "#7da4f9"
	githubBaseURL        = "https://github.com/"
	hex11264D            = "#11264d"
	hex202635            = "#202635"
	hex513917            = "#513917"
	hex955300            = "#955300"
	hexC8D8FF            = "#c8d8ff"
	hexF6F7FF            = "#f6f7ff"
	hexFFBD77            = "#ffbd77"
	hexFFEFD2            = "#ffefd2"
	invalidFilenameChars = "/\\:*?\"<>|"
	navSelectionDarkHex  = "#243962"
	paddedSlash          = "  /  "
	pathTarGz            = "tar.gz"
	prefixRelease        = "release_"
	systemLinux          = "linux"
	systemOther          = "other"
)

// charts.go
const (
	clockSecondsLayout = "15:04:05"
	hex097B53          = "#097b53"
	hex90FFCC00        = "#90ffcc00"
	hex90FFCC49        = "#90ffcc49"
	hex9CF2CF          = "#9cf2cf"
	hexE3F5F1          = "#e3f5f1"
	hexFFFFFF38        = "#ffffff38"
)

// diagnostics.go
const (
	fourSpaces        = "    "
	hex075534         = "#075534"
	hex123C31         = "#123c31"
	hex202737         = "#202737"
	hex233355         = "#233355"
	hex252F44         = "#252f44"
	hex59647C         = "#59647c"
	hex7837CE         = "#7837ce"
	hexABB6CF         = "#abb6cf"
	hexC5A5FF         = "#c5a5ff"
	hexC9CDDC         = "#c9cddc"
	hexD2DAEB         = "#d2daeb"
	hexD8F5E5         = "#d8f5e5"
	hexEAF0FF         = "#eaf0ff"
	hexF2F5FF         = "#f2f5ff"
	hexF8FAFF         = "#f8faff"
	hexFFFFFF28       = "#ffffff28"
	hexFFFFFF40       = "#ffffff40"
	hexFFFFFF42       = "#ffffff42"
	paddedFakeIPLabel = "  TUN / Fake-IP"
	textDNS           = "DNS"
	textFakeIP        = "Fake-IP  "
	textHTTP          = "HTTP"
	textHTTP404       = "HTTP 404  "
	textHelloGitHub   = "HelloGitHub"
	textTCP           = "TCP"
	textTLS           = "TLS"
	textTUNFakeIP     = "TUN / Fake-IP"
	timestampLayout   = "2006-01-02 15:04:05"
)

// library.go
const (
	dateLayout        = "2006-01-02"
	dateTimeLayout    = "2006-01-02 15:04"
	filterElement     = "filter"
	hex513918         = "#513918"
	hexA75A00         = "#a75a00"
	hexD13415         = "#d13415"
	hexFF977D         = "#ff977d"
	hexFFCA76         = "#ffca76"
	hexFFF0CF         = "#fff0cf"
	hrefAttribute     = "href"
	iframeElement     = "iframe"
	imageElement      = "image"
	libraryCheckEvent = "library-check"
	monospaceFont     = "monospace" // MyGo prefers Cascadia Mono on Windows.
	releaseTagPath    = "/releases/tag/"
	scriptElement     = "script"
	svgForeignObject  = "foreignObject"
	textPNGJPEG       = "PNG / JPEG"
)

// local_selection.go
const (
	statusSuccess = "success"
	textHttps     = "HTTPS"
	wideSlash     = "   /   "
)

// motion.go
const (
	hex0E7951   = "#0e7951"
	hex18835E   = "#18835e"
	hex51596E   = "#51596e"
	hex80808013 = "#80808013"
	hexDFE2EC   = "#dfe2ec"
)

// network_controls.go
const (
	fakeIPDetailLine = "\nTUN / Fake-IP"
	hex492B1D        = "#492b1d"
	hex651A18        = "#651a18"
	hex8CEAC0        = "#8ceac0"
	hex94CAFF        = "#94caff"
	hexB84B00        = "#b84b00"
	hexFFAAA4        = "#ffaaa4"
	hexFFAC73        = "#ffac73"
	hexFFAE76        = "#ffae76"
	hexFFDAD6        = "#ffdad6"
	hexFFEAD8        = "#ffead8"
)

// overview.go
const (
	githubContentSuffix = ".githubusercontent.com"
	hex074F30           = "#074f30"
	hex08784E           = "#08784e"
	hexD5E2DF           = "#d5e2df"
	hexFFFFFF66         = "#ffffff66"
	monthTimeLayout     = "01-02 15:04"
)

// release.go
const (
	accentBlueHex    = "#004bc3"
	commentStart     = "<!--"
	hex00379499      = "#00379499"
	hex005236        = "#005236"
	hexD7F6E6        = "#d7f6e6"
	httpsScheme      = "https"
	invalidPathChars = "\\\x00\r\n"
)

// settings.go
const (
	extraWideSlash                  = "    /    "
	hex003794                       = "#003794"
	hex191B23                       = "#191b23"
	hex561A1E                       = "#561a1e"
	hex626779                       = "#626779"
	hex8C2025                       = "#8c2025"
	hexB4BACB                       = "#b4bacb"
	hexBB252B                       = "#bb252b"
	hexCBDCFF                       = "#cbdcff"
	hexCE2C31                       = "#ce2c31"
	hexF7F8FF                       = "#f7f8ff"
	hexFFFFFF29                     = "#ffffff29"
	pathBlobHEADThirdPartyNoticesMd = "/blob/HEAD/THIRD_PARTY_NOTICES.md"
	pathIssues                      = "/issues"
	pathReleases                    = "/releases"
	suffixAction                    = "_action"
	suffixConfirm                   = "_confirm"
	suffixHint                      = "_hint"
	updateResultEvent               = "update-result"
)

// shell.go
const (
	hex0000000E        = "#0000000e"
	hex202333F2        = "#202333f2"
	hexFFFFFFF2        = "#fffffff2"
	statusTransferring = "transferring"
	unitEiB            = "EiB"
	unitGiB            = "GiB"
	unitKiB            = "KiB"
	unitMiB            = "MiB"
	unitPiB            = "PiB"
	unitTiB            = "TiB"
)

// speed_limit.go
const (
	decimalChars = "0123456789."
)

// storage.go
const (
	hexFFFFFF44   = "#ffffff44"
	hexFFFFFF60   = "#ffffff60"
	systemWindows = "windows"
)

// tasks.go
const (
	hex075438 = "#075438"
	hex087249 = "#087249"
	hex3B2F5E = "#3b2f5e"
	hex6D28D9 = "#6d28d9"
	hexC3C6D7 = "#c3c6d7"
	hexC4B5FD = "#c4b5fd"
	hexEDE9FE = "#ede9fe"
)

// theme.go
const (
	accentTextDarkHex         = "#b3c5ff"
	canvasColorDarkHex        = "#131722"
	canvasColorLightHex       = "#faf8ff"
	hex00000040               = "#00000040"
	hex004BC315               = "#004bc315"
	hex0B201A                 = "#0b201a"
	hex0E231D                 = "#0e231d"
	hex144EC4                 = "#144ec4"
	hex1552D1                 = "#1552d1"
	hex162023                 = "#162023"
	hex16382F55               = "#16382f55"
	hex1A1F2C                 = "#1a1f2c"
	hex1D63ED                 = "#1d63ed"
	hex1E242B                 = "#1e242b"
	hex22366287               = "#22366287"
	hex26275A55               = "#26275a55"
	hex292E40                 = "#292e40"
	hex324678                 = "#324678"
	hex363D54                 = "#363d54"
	hex424655                 = "#424655"
	hex84DAAF                 = "#84daaf"
	hex885509                 = "#885509"
	hexBA1A1A                 = "#ba1a1a"
	hexCEE0FF                 = "#cee0ff"
	hexDCE4FF                 = "#dce4ff"
	hexDCE4FFDE               = "#dce4ffde"
	hexE0F7EEA8               = "#e0f7eea8"
	hexE8E6FFBC               = "#e8e6ffbc"
	hexEDEDF9                 = "#ededf9"
	hexFFB4AB                 = "#ffb4ab"
	hexFFCF84                 = "#ffcf84"
	insetColorLightHex        = "#f2f3ff"
	inverseDarkHex            = "#e1e2ed"
	inverseLightHex           = "#2e3039"
	navSelectionColorLightHex = "#dfe8ff"
	onInverseLightHex         = "#eff0fc"
	panelColorDarkHex         = "#1a1f2ceb"
	panelColorLightHex        = "#ffffffe6"
	separatorColorDarkHex     = "#424655aa"
	separatorColorLightHex    = "#c3c6d766"
	whiteHex                  = "#ffffff"
	raiseSansFamily           = "Raise Sans"
	windowsUIFont             = raiseSansFamily + ", Segoe UI Variable Text, Segoe UI, Microsoft YaHei UI"
)

// toast.go
const (
	fieldError          = "error"
	hex00000066         = "#00000066"
	hex17295336         = "#17295336"
	hex242B3AFC         = "#242b3afc"
	hexFFFFFFFA         = "#fffffffa"
	operationErrorEvent = "operation-error"
	prefixLibraryFailed = "library_failed_"
	symbolDarkHex       = "#572528"
	symbolLightHex      = "#ffebe8"
)

// window.go
const (
	systemDarwin = "darwin"
)

// Control surfaces, shadows and status tints
const (
	hex00000014 = "#00000014"
	hex00000016 = "#00000016"
	hex00000021 = "#00000021"
	hex00000024 = "#00000024"
	hex00000026 = "#00000026"
	hex00000034 = "#00000034"
	hex00000050 = "#00000050"
	hex0B173111 = "#0b173111"
	hex0B173118 = "#0b173118"
	hex12244517 = "#12244517"
	hex13204412 = "#13204412"
	hex145DE2   = "#145de2"
	hex15203B24 = "#15203b24"
	hex212733   = "#212733"
	hex303643   = "#303643"
	hex3A4152   = "#3a4152"
	hex6E778D   = "#6e778d"
	hex848DA2   = "#848da2"
	hexE8F5EB   = "#e8f5eb"
	hexE9ECF5   = "#e9ecf5"
	hexE9EFFF   = "#e9efff"
	hexF1EBFF   = "#f1ebff"
	hexF5F6FB   = "#f5f6fb"
	hexF6F8FF   = "#f6f8ff"
	hexFDECE9   = "#fdece9"
	hexFDFDFE   = "#fdfdfe"
	hexFFF6DC   = "#fff6dc"
	hexFFFFFF16 = "#ffffff16"
	hexFFFFFF21 = "#ffffff21"
	hexFFFFFF27 = "#ffffff27"
	hexFFFFFFDF = "#ffffffdf"
)

// Shared values
const (
	bitUnit         = 1
	centerDivisor   = 2
	decimalBase     = 10
	directoryMode   = 0755
	emptyCount      = 0
	firstIndex      = 0
	flexUnit        = 1
	hairlineWidth   = .5
	indexStep       = 1
	kibShift        = 10
	lastIndexOffset = 1
	mibShift        = 20
	noHTTPStatus    = 0
	percentScale    = 100
	privateDirMode  = 0700
	secondIndex     = 1
	singleItem      = 1
	unsetID         = 0
)

// Test inputs and expectations
const (
	cornerCount = 4
)

const (
	missingIndex     = -1
	emptyBytes       = 0
	unknownSize      = -1
	fullOpacity      = 1
	noModifiers      = 0
	transparentAlpha = 0
	fullProgress     = 1
	noProgress       = 0
	noLatency        = 0
	nativeScale      = 1
	noDelay          = 0
	unlimitedSpeed   = 0
)
