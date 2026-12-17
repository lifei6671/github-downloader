package network

// Diagnostics
const (
	codeBodyFailed           = "body_failed"
	codeConnectOrTlsFailed   = "connect_or_tls_failed"
	codeInvalidRemoteAddress = "invalid_remote_address"
	codeLocalBusiness        = "local_business"
	codeLocalCdn             = "local_cdn"
	codeLocalFailed          = "local_failed"
	codeLocalLimited         = "local_limited"
	codeLocalNone            = "local_none"
	codeLocalPending         = "local_pending"
	codeLocalUncached        = "local_uncached"
	codeLocalVerified        = "local_verified"
	codeProbeFailed          = "probe_failed"
	codeRequestFailed        = "request_failed"
)

// Errors
const (
	errMsgAttachmentFallbackBusy                   = "attachment fallback busy"
	errMsgAttachmentFallbackDisabled               = "attachment fallback disabled"
	errMsgAttachmentFallbackDisabledOrCoolingDown  = "attachment fallback disabled or cooling down"
	errMsgAttachmentFallbackFailed                 = "attachment fallback %s failed: %w"
	errMsgBackgroundRequestAllowanceExhausted      = "background request allowance exhausted"
	errMsgCandidateMustBeAPublicIP                 = "candidate must be a public IP"
	errMsgDNS                                      = "DNS %s: %w"
	errMsgExpectedOriginalPublicAssetURL           = "expected original public asset URL"
	errMsgGitHubRequestDeferredByRateLimit         = "GitHub request deferred by rate limit"
	errMsgIPSelectionDisabled                      = "IP selection disabled"
	errMsgInvalidAttachmentRelayURL                = "invalid attachment relay URL"
	errMsgInvalidCandidateHostOrCount              = "invalid candidate host or count"
	errMsgInvalidDNSResponse                       = "invalid DNS response"
	errMsgInvalidRelayAssetPath                    = "invalid relay asset path"
	errMsgMappingContainsNoValidBusinessHosts      = "mapping contains no valid business hosts"
	errMsgMappingHTTP                              = "mapping HTTP %d"
	errMsgMappingJSON                              = "mapping JSON: %w"
	errMsgMappingRecordMustContainIPAndHost        = "mapping record must contain IP and host"
	errMsgMappingRedirectRefused                   = "mapping redirect refused"
	errMsgMappingResponseExceeds256KiB             = "mapping response exceeds 256 KiB"
	errMsgMappingReturned304WithoutACachedSnapshot = "mapping returned 304 without a cached snapshot"
	errMsgNoActiveNetwork                          = "no active network"
	errMsgNoAvailableAttachmentFallback            = "no available attachment fallback"
	errMsgNoAvailablePreferredIPFor                = "no available preferred IP for %s"
	errMsgNoUsableDNSCandidates                    = "no usable DNS candidates"
	errMsgNonPublicDestination                     = "non-public destination"
	errMsgNotAReleaseAssetPath                     = "not a Release asset path"
	errMsgOfficialAttemptsExhausted                = "official attempts exhausted"
	errMsgOfficialRequestFailed                    = "official request %s failed: %w"
	errMsgOnlyGETAndHEADAreSupported               = "only GET and HEAD are supported"
	errMsgRefreshMapping                           = "refresh mapping: %w"
	errMsgRelayRangeCheckFailed                    = "relay Range check failed"
	errMsgRelayRangeContentMismatch                = "relay Range content mismatch"
	errMsgRelayRedirectRefused                     = "relay redirect refused"
	errMsgRequestBudgetAlreadyInitialized          = "request budget already initialized"
	errMsgRestoreRequestBudget                     = "restore request budget: %w"
	errMsgSelectionAlreadyRunning                  = "selection already running"
	errMsgTUNFakeIPConnectionFailed                = "TUN Fake-IP connection failed"
	errMsgTooManyMappingRecords                    = "too many mapping records"
	errMsgTooManyRedirects                         = "too many redirects"
	errMsgUnexpectedSourceArchiveRedirect          = "unexpected source archive redirect"
	errMsgUnknownAttachmentFallback                = "unknown attachment fallback"
	errMsgUnsupportedDialTarget                    = "unsupported dial target"
	errMsgUnsupportedOfficialHttpsEndpoint         = "unsupported official HTTPS endpoint"
	errMsgUnsupportedRelayEndpoint                 = "unsupported relay endpoint"
	errMsgUnsupportedRepositoryIconFormat          = "unsupported repository icon format"
	errMsgUnsupportedRepositoryIconURL             = "unsupported repository icon URL"
)

// Formats
const (
	diagnosticCloseErrorFormat = "close diagnostic response: %v"
	httpStatusFormat           = "HTTP %d"
	wrappedErrorFormat         = "%w: %w"
)

// HTTP headers
const (
	headerAccept              = "Accept"
	headerAcceptEncoding      = "Accept-Encoding"
	headerAuthorization       = "Authorization"
	headerContentRange        = "Content-Range"
	headerContentType         = "Content-Type"
	headerCookie              = "Cookie"
	headerETag                = "ETag"
	headerIfModifiedSince     = "If-Modified-Since"
	headerIfNoneMatch         = "If-None-Match"
	headerIfRange             = "If-Range"
	headerLastModified        = "Last-Modified"
	headerRange               = "Range"
	headerRetryAfter          = "Retry-After"
	headerUserAgent           = "User-Agent"
	headerXRateLimitRemaining = "X-RateLimit-Remaining"
	headerXRateLimitReset     = "X-RateLimit-Reset"
)

// Hosts
const (
	apiHost                       = "api.github.com"
	githubHost                    = "github.com"
	hostCdnGhProxyOrg             = "cdn.gh-proxy.org"
	hostEdgeoneGhProxyOrg         = "edgeone.gh-proxy.org"
	hostsKey                      = "hosts"
	mappingHost                   = "raw.hellogithub.com"
	objectsHost                   = "objects.githubusercontent.com"
	releaseAssetsHost             = "release-assets.githubusercontent.com"
	textUnsupportedDiagnosticHost = "unsupported diagnostic host"
)

// Sources
const (
	sourceLocalPreference  = "local-preference"
	sourceOfficial         = "official"
	sourceOfficialMapping  = "official-mapping"
	sourceOfficialRedirect = "official-redirect"
	sourceSystemDNS        = "system-dns"
	sourceThirdParty       = "third-party"
)

// Text and separators
const (
	backslash   = "\\"
	comma       = ","
	dot         = "."
	emptyString = ""
	equalsSign  = "="
	httpsPort   = "443"
	parentDir   = ".."
	slash       = "/"
	zeroText    = "0"
)

// budget.go
const (
	extIco                    = ".ico"
	extJpeg                   = ".jpeg"
	extJpg                    = ".jpg"
	extPng                    = ".png"
	extSvg                    = ".svg"
	httpsScheme               = "https"
	packageFilename           = "package.json"
	pathSrcTauriTauriConfJson = "/src-tauri/tauri.conf.json"
	readmeFilename            = "README.md"
	textSecondaryRateLimit    = "secondary rate limit"
)

// budget_store.go
const (
	fieldError            = "error"
	textSaveRequestBudget = "save request budget"
)

// diagnostics.go
const (
	httpsPrefix   = "https://"
	rateLimitPath = "/rate_limit"
)

// hosts.go
const (
	benchmarkNetwork      = "198.18.0.0/15"
	candidateOverridesKey = "candidate_overrides"
	documentationIPv6     = "2001:db8::/32"
	documentationNet1     = "192.0.2.0/24"
	documentationNet2     = "198.51.100.0/24"
	documentationNet3     = "203.0.113.0/24"
	protocolAssignments   = "192.0.0.0/24"
	reservedIPv4          = "240.0.0.0/4"
	sharedAddressSpace    = "100.64.0.0/10"
)

// local_dns.go
const (
	aliDNSEndpoint = "223.5.5.5:443"
	dnsMediaType   = "application/dns-message"
)

// local_selection.go
const (
	httpsPortSuffix = ":443"
	lookupNetworkIP = "ip"
	textHelloGitHub = "HelloGitHub"
	textHttps       = "HTTPS"
	transportTCP    = "tcp"
	userAgent       = "GitHub-Downloader"
)

// network.go
const (
	archiveSegment        = "archive"
	connectionAttemptKey  = "connection-attempt"
	diagnosticBaselineKey = "diagnostic-baseline"
	identityEncoding      = "identity"
	invalidPathChars      = "\\\x00\r\n"
	pathTarGz             = "tar.gz"
	refsSegment           = "refs"
	tagRefPath            = "/refs/tags/"
	tagsSegment           = "tags"
	zipSegment            = "zip"
)

// relay.go
const (
	downloadSegment     = "download"
	pathGHProxyNet      = "GHProxy.net"
	pathGhproxyNet      = "ghproxy.net"
	probeContentRange   = "bytes 0-16383/1959950"
	probeRange          = "bytes=0-16383"
	probeSHA256         = "3097ab4cfd37421e22c5607a0bbe81f7049de512b26fa1c1bb35377596742400"
	probeURL            = "https://github.com/jqlang/jq/releases/download/jq-1.8.2/jq-1.8.2.tar.gz"
	relayGhProxyCdn     = "gh-proxy-cdn"
	relayGhProxyEdgeone = "gh-proxy-edgeone"
	relayGhproxyNet     = "ghproxy-net"
	releasesSegment     = "releases"
	secondsSuffix       = "s"
	textGHProxy         = "GH-Proxy"
	textGHProxyCDN      = "GH-Proxy CDN"
	textGHProxyEdgeOne  = "GH-Proxy EdgeOne"
	urlGhproxyNet       = "https://ghproxy.net/"
)

// Shared values
const (
	decimalBase     = 10
	emptyCount      = 0
	firstIndex      = 0
	firstPage       = 1
	indexStep       = 1
	kibShift        = 10
	lastIndexOffset = 1
	mibShift        = 20
	noHTTPStatus    = 0
	secondIndex     = 1
	signalBuffer    = 1
	singleItem      = 1
	unsetID         = 0
)

const (
	overflowByte          = 1
	handshakeSeconds      = 5
	responseHeaderSeconds = 10
	headerLimitKiB        = 64
	maxCandidates         = 8
	mappingFreshHours     = 2
	noLatency             = 0
	requestSeconds        = 12
)
