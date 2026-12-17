package github

// Errors
const (
	errMsgAssetDoesNotBelongToRequestedRelease       = "asset does not belong to requested release"
	errMsgAssetLinkDoesNotMatchRelease               = "asset link does not match Release"
	errMsgDecodeGitHubMetadata                       = "decode GitHub metadata: %w"
	errMsgExpectedAPublicGithubComHttpsLink          = "expected a public github.com HTTPS link"
	errMsgExpectedOwnerRepoOrAGitHubReleaseLink      = "expected owner/repo or a GitHub Release link"
	errMsgGitHubResponseExceeds2MiB                  = "GitHub response exceeds 2 MiB"
	errMsgInvalidAssetFilename                       = "invalid asset filename"
	errMsgInvalidAssetFragmentURL                    = "invalid asset fragment URL"
	errMsgInvalidAssetLink                           = "invalid asset link"
	errMsgInvalidAssetMetadata                       = "invalid asset metadata"
	errMsgInvalidGitHubURL                           = "invalid GitHub URL"
	errMsgInvalidReleaseList                         = "invalid release list"
	errMsgInvalidReleasePage                         = "invalid release page"
	errMsgInvalidReleaseResponse                     = "invalid Release response"
	errMsgInvalidRepository                          = "invalid repository"
	errMsgInvalidRepositoryMetadata                  = "invalid repository metadata"
	errMsgLatestReleaseDidNotRedirectToATag          = "latest release did not redirect to a tag"
	errMsgOfficialAssetFragmentUnrecognizedStructure = "official asset fragment: unrecognized structure"
	errMsgOfficialReleasePageAssetFragmentNotFound   = "official Release page: asset fragment not found"
	errMsgParseOfficialReleaseHTML                   = "parse official Release HTML: %w"
	errMsgReleaseHTMLExceeds2MiB                     = "Release HTML exceeds 2 MiB"
	errMsgReleaseTagDoesNotMatchAssetFragment        = "Release tag does not match asset fragment"
	errMsgTooManyReleaseAssets                       = "too many Release assets"
	errMsgUnconfirmedRepositoryTransfer              = "unconfirmed repository transfer"
	errMsgUnexpectedAssetFragmentURL                 = "unexpected asset fragment URL"
	errMsgUnexpectedLatestReleaseLocation            = "unexpected latest release location"
	errMsgUnexpectedLatestReleaseTag                 = "unexpected latest release tag"
	errMsgUnsupportedReleaseLink                     = "unsupported Release link"
	errMsgUnsupportedRepositoryPath                  = "unsupported repository path"
)

// Formats
const (
	releasePageURLFormat = "https://api.github.com/repos/%s/%s/releases?per_page=%d&page=%d"
	typeFormat           = "%T"
)

// HTTP headers
const (
	headerAccept            = "Accept"
	headerETag              = "ETag"
	headerIfModifiedSince   = "If-Modified-Since"
	headerIfNoneMatch       = "If-None-Match"
	headerLastModified      = "Last-Modified"
	headerLocation          = "Location"
	headerXGitHubApiVersion = "X-GitHub-Api-Version"
)

// Hosts
const (
	githubHost = "github.com"
)

// Sources
const (
	sourceOfficialAPI = "official-api"
	sourceOfficialWeb = "official-web"
)

// Text and separators
const (
	dot              = "."
	emptyString      = ""
	invalidLineChars = "\r\n\x00"
	parentDir        = ".."
	schemeSeparator  = "://"
	slash            = "/"
)

// github.go
const (
	downloadSegment            = "download"
	extGit                     = ".git"
	fieldErrorType             = "error_type"
	githubAPIVersion           = "2026-03-10"
	githubMediaType            = "application/vnd.github+json"
	httpsScheme                = "https"
	latestRef                  = "latest"
	pathTags                   = "tags/"
	patternVarNamePattern      = `^[A-Za-z0-9_.-]+$`
	releaseCachePrefix         = "release/"
	mixedReleaseCachePrefix    = "release/mixed-first/"
	releasesPath               = "/releases/"
	releasesSegment            = "releases"
	repositoryAPIBase          = "https://api.github.com/repos/"
	repositoryCachePrefix      = "repository/"
	sha256Prefix               = "sha256:"
	tagSegment                 = "tag"
	textReleaseCacheReadFailed = "release cache read failed"
	webCacheSuffix             = "/web"
)

// library.go
const (
	githubBaseURL          = "https://github.com/"
	latestReleasePath      = "/releases/latest"
	releaseDownloadPath    = "/releases/download/"
	releasePageCachePrefix = "release-page/"
	releaseTagPath         = "/releases/tag/"
)

// page.go
const (
	anchorTag          = "a"
	archiveTagPath     = "/archive/refs/tags/"
	clipboardTag       = "clipboard-copy"
	expandedAssetsPath = "/releases/expanded_assets/"
	extTarGz           = ".tar.gz"
	extZip             = ".zip"
	fragmentTag        = "include-fragment"
	headingTag         = "h1"
	hrefAttribute      = "href"
	htmlMediaType      = "text/html"
	listItemTag        = "li"
	pathTag            = "tag/"
	srcAttribute       = "src"
	valueAttribute     = "value"
)

// Shared values
const (
	decimalBase = 10
	emptyCount  = 0
	firstIndex  = 0
	firstPage   = 1
	mibShift    = 20
	secondIndex = 1
	unsetID     = 0
)

const (
	apiHost          = "api.github.com"
	maxReleaseAssets = 1000
	emptyBytes       = 0
	unknownSize      = -1
	pageStep         = 1
)
