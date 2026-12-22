package catalog

import "github.com/lifei6671/github-downloader/internal/assetmatch"

type Source struct {
	Schema      int        `json:"schema_version"`
	Match       int        `json:"match_version"`
	Minimum     string     `json:"min_client_version,omitempty"`
	ID          string     `json:"catalog_id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Publisher   string     `json:"publisher,omitempty"`
	Categories  []Category `json:"categories,omitempty"`
}
type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Repository struct {
	ID    string `json:"id"`
	Owner string `json:"owner"`
	Name  string `json:"name"`
}
type Package struct {
	ID          string     `json:"id"`
	Repository  Repository `json:"repository"`
	IconURL     string     `json:"icon_url,omitempty"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Category    string     `json:"category_id,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Policy      Policy     `json:"release"`
	Profiles    []Profile  `json:"profiles,omitempty"`
}
type Mode string
type Channel string

const (
	Latest Mode    = "latest"
	Pinned Mode    = "pinned"
	Stable Channel = "stable"
	Mixed  Channel = "include_prerelease"
)

type Policy struct {
	Mode    Mode    `json:"mode"`
	Channel Channel `json:"channel,omitempty"`
	ID      string  `json:"release_id,omitempty"`
	Tag     string  `json:"tag,omitempty"`
	Locked  []Asset `json:"locked_assets,omitempty"`
}
type Asset struct {
	ID   string `json:"asset_id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	SHA  string `json:"sha256,omitempty"`
}
type Profile struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	OS      Platform          `json:"os"`
	Arch    Architecture      `json:"arch"`
	Product string            `json:"product,omitempty"`
	Build   string            `json:"build,omitempty"`
	Rules   []assetmatch.Rule `json:"rules,omitempty"`
	Groups  []Group           `json:"release_rules,omitempty"`
}
type Platform string
type Architecture string

const (
	Windows   Platform     = "windows"
	Mac       Platform     = "darwin"
	Linux     Platform     = "linux"
	Android   Platform     = "android"
	IOS       Platform     = "ios"
	OtherOS   Platform     = "other"
	AnyOS     Platform     = "any"
	X64       Architecture = "amd64"
	X86       Architecture = "386"
	ARM64     Architecture = "arm64"
	ARM       Architecture = "arm"
	RISCV     Architecture = "riscv64"
	Universal Architecture = "universal"
	OtherArch Architecture = "other"
	AnyArch   Architecture = "any"
)

type Group struct {
	ID       string            `json:"id"`
	Selector Selector          `json:"selector"`
	Rules    []assetmatch.Rule `json:"rules"`
}
type Selector struct {
	Tag string `json:"tag,omitempty"`
	Min string `json:"min_inclusive,omitempty"`
	Max string `json:"max_exclusive,omitempty"`
}
type Catalog struct {
	Source
	Revision int32     `json:"revision"`
	Updated  string    `json:"updated_at"`
	Packages []Package `json:"packages"`
	Display  []Display `json:"display"`
}
type Status string
type MatchStatus string

const (
	Ready       Status      = "ready"
	NoRelease   Status      = "no_release"
	Unavailable Status      = "unavailable"
	NoRule      MatchStatus = "no_rule"
	NoMatch     MatchStatus = "no_match"
	Ambiguous   MatchStatus = "ambiguous"
	Matched     MatchStatus = "matched"
)

type Display struct {
	ID       string   `json:"package_id"`
	Status   Status   `json:"status"`
	Observed string   `json:"observed_at"`
	Release  *Release `json:"release,omitempty"`
	Profiles []Result `json:"profiles"`
}
type Release struct {
	ID         string `json:"release_id"`
	Tag        string `json:"tag"`
	Prerelease bool   `json:"prerelease"`
	Published  string `json:"published_at"`
}
type Result struct {
	ID     string      `json:"profile_id"`
	Group  string      `json:"group_id,omitempty"`
	Status MatchStatus `json:"status"`
	Count  int         `json:"count"`
	Assets []Sample    `json:"assets"`
}
type Sample struct {
	ID     string `json:"asset_id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Format string `json:"format"`
}

const (
	empty   = ""
	zero    = 0
	one     = 1
	decimal = 10
	idBits  = 64
)
