package network

import (
	"crypto/rand"
	"errors"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

type RelayFormat string

const (
	RelayURL             RelayFormat = "url"
	RelayPath            RelayFormat = "path"
	RelayQuery           RelayFormat = "query"
	customRelayPrefix                = "custom-"
	BuiltinRelayID                   = "builtin"
	extensionPrefix                  = "reviewed-"
	urlToken                         = "{url}"
	pathToken                        = "{path}"
	relayBraces                      = "{}"
	queryStart                       = "?"
	DefaultRelayQueryKey             = "url"
	queryKeyPattern                  = "^[a-zA-Z0-9_.-]+$"
	msgRelayAddress                  = "invalid HTTPS relay address"
	msgDuplicateRelay                = "duplicate relay address"
	msgRelayName                     = "missing relay name"
)

var (
	ErrRelayAddress   = errors.New(msgRelayAddress)
	ErrDuplicateRelay = errors.New(msgDuplicateRelay)
	ErrRelayName      = errors.New(msgRelayName)
	relayQueryKey     = regexp.MustCompile(queryKeyPattern)
)

// Prefix is a canonical escaped path. The only variable is the final value.
type RelayEndpoint struct {
	Host, Prefix string
	Format       RelayFormat
	Query        string `json:",omitempty"`
}

func ValidRelayQueryKey(key string) bool { return relayQueryKey.MatchString(key) }

func ParseRelayEndpoint(raw string, format RelayFormat) (RelayEndpoint, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != httpsScheme || u.User != nil || u.ForceQuery || strings.Contains(raw, fragmentMarker) || u.Port() != emptyString && u.Port() != httpsPort || strings.HasSuffix(u.Host, colon) {
		return RelayEndpoint{}, ErrRelayAddress
	}
	ep := RelayEndpoint{Host: u.Hostname(), Format: format}
	prefix := u.Path
	switch {
	case u.RawQuery != emptyString:
		key, value, ok := strings.Cut(u.RawQuery, equalsSign)
		if !ok || value != urlToken {
			return RelayEndpoint{}, ErrRelayAddress
		}
		ep.Format, ep.Query = RelayQuery, key
	case strings.HasSuffix(prefix, slash+pathToken):
		ep.Format = RelayPath
		prefix = strings.TrimSuffix(prefix, pathToken)
	case strings.HasSuffix(prefix, slash+urlToken):
		ep.Format = RelayURL
		prefix = strings.TrimSuffix(prefix, urlToken)
	case format == RelayQuery:
		ep.Query = DefaultRelayQueryKey
	}
	return ep.normalized(prefix)
}

// Both pasted templates and stored settings use the same canonical fields.
func (ep RelayEndpoint) normalized(prefix string) (RelayEndpoint, error) {
	ep.Host = strings.ToLower(strings.TrimSuffix(ep.Host, dot))
	if _, err := netip.ParseAddr(ep.Host); err == nil || ep.Host == apiHost || !strings.Contains(ep.Host, dot) || !domainPattern.MatchString(ep.Host) {
		return RelayEndpoint{}, ErrRelayAddress
	}
	if ep.Format == RelayQuery {
		if !ValidRelayQueryKey(ep.Query) {
			return RelayEndpoint{}, ErrRelayAddress
		}
	} else if ep.Query != emptyString || ep.Format != RelayURL && ep.Format != RelayPath {
		return RelayEndpoint{}, ErrRelayAddress
	}
	if strings.ContainsAny(prefix, relayBraces+invalidPathChars) {
		return RelayEndpoint{}, ErrRelayAddress
	}
	for _, part := range strings.Split(prefix, slash) {
		if part == dot || part == parentDir {
			return RelayEndpoint{}, ErrRelayAddress
		}
	}
	trailingSlash := ep.Format != RelayQuery || strings.HasSuffix(prefix, slash)
	prefix = path.Clean(slash + prefix)
	if trailingSlash && prefix != slash {
		prefix += slash
	}
	ep.Prefix = (&url.URL{Path: prefix}).EscapedPath()
	return ep, nil
}

func (e RelayEndpoint) Base() string { return httpsPrefix + e.Host + e.Prefix }

func (e RelayEndpoint) valid() bool {
	prefix, err := url.PathUnescape(e.Prefix)
	if err != nil {
		return false
	}
	normalized, err := e.normalized(prefix)
	return err == nil && normalized == e
}

func (e RelayEndpoint) target(original *url.URL) string {
	base := e.Base()
	switch e.Format {
	case RelayQuery:
		return base + queryStart + e.Query + equalsSign + url.QueryEscape(original.String())
	case RelayPath:
		return base + strings.TrimPrefix(original.EscapedPath(), slash)
	default:
		return base + original.String()
	}
}

func (e RelayEndpoint) Preview() string {
	u, _ := url.Parse(probeURL)
	return e.target(u)
}

func IsFixedRelayEndpoint(ep RelayEndpoint) bool {
	return ep.Format == RelayURL && ep.Prefix == slash && ep.Query == emptyString && relayHost(ep.Host)
}

func IsCustomRelay(id string) bool {
	return strings.HasPrefix(id, customRelayPrefix) && !strings.HasPrefix(id, customRelayPrefix+extensionPrefix)
}
func IsExtensionRelay(id string) bool { return strings.HasPrefix(id, extensionPrefix) }
func IsBuiltinRelay(id string) bool   { return id == BuiltinRelayID || !IsCustomRelay(id) && IsRelay(id) }

// Extensions use a reserved custom- namespace on disk so older clients still
// recognize a rejected checkpoint as third-party content.
func StoredRelayID(id string) string {
	if IsExtensionRelay(id) {
		return customRelayPrefix + id
	}
	return id
}
func RouteRelayID(id string) string {
	if strings.HasPrefix(id, customRelayPrefix+extensionPrefix) {
		return strings.TrimPrefix(id, customRelayPrefix)
	}
	return id
}
func IsRelay(id string) bool {
	if IsCustomRelay(id) || IsExtensionRelay(RouteRelayID(id)) {
		return true
	}
	for _, src := range RelaySources() {
		if src.ID == id {
			return true
		}
	}
	return false
}

type RelayChoice struct {
	ID       string
	Enabled  bool
	Name     string        `json:",omitempty"`
	Endpoint RelayEndpoint `json:",omitzero"`
	// Runtime only. Decoding user preferences can never grant an extension.
	Group         string    `json:"-"`
	MaxFileBytes  int64     `json:"-"`
	ExpiresAt     time.Time `json:"-"`
	Sequence      int64     `json:"-"`
	Revision      int64     `json:"-"`
	CorrectionFor string    `json:"-"`
}

// Older preferences allowed an API endpoint as a custom relay.
func (c RelayChoice) TargetsGitHubAPI() bool {
	return IsCustomRelay(c.ID) && isAPIHost(c.Endpoint.Host)
}

func (c RelayChoice) Source() RelaySource {
	if IsExtensionRelay(c.ID) && c.Endpoint.valid() && c.Endpoint.Format == RelayURL && c.Endpoint.Prefix == slash && c.Group != emptyString && c.MaxFileBytes >= emptyCount {
		return RelaySource{ID: c.ID, Host: c.Endpoint.Host, Group: c.Group, Endpoint: c.Endpoint}
	}
	if !IsCustomRelay(c.ID) {
		for _, src := range RelaySources() {
			if c.ID == src.ID {
				return src
			}
		}
		return RelaySource{}
	}
	group := c.Endpoint.Host
	for _, src := range RelaySources() {
		if src.Host == group {
			group = src.Group
			break
		}
	}
	return RelaySource{ID: c.ID, Name: c.Name, Host: c.Endpoint.Host, Group: group, Endpoint: c.Endpoint}
}

// A different target is a new source, even when the display name is reused.
func (c RelayChoice) Edit(name string, ep RelayEndpoint, enabled bool) RelayChoice {
	if c.Endpoint != ep || c.ID == emptyString {
		c.ID = customRelayPrefix + rand.Text()
	}
	c.Name, c.Endpoint, c.Enabled = strings.TrimSpace(name), ep, enabled
	return c
}

func ValidateRelays(choices []RelayChoice) error {
	seen := make(map[string]bool)
	targets := make(map[RelayEndpoint]bool)
	for _, c := range choices {
		if seen[c.ID] {
			return ErrDuplicateRelay
		}
		seen[c.ID] = true
		ep := c.Endpoint
		if IsCustomRelay(c.ID) {
			if strings.TrimSpace(c.Name) == emptyString {
				return ErrRelayName
			}
			if !ep.valid() {
				return ErrRelayAddress
			}
		} else {
			src := c.Source()
			if src.ID == emptyString || c.Name != emptyString || ep != (RelayEndpoint{}) {
				return ErrRelayAddress
			}
			ep = RelayEndpoint{Host: src.Host, Prefix: slash, Format: RelayURL}
		}
		if targets[ep] {
			return ErrDuplicateRelay
		}
		targets[ep] = true
	}
	for _, src := range RelaySources() {
		if !seen[src.ID] {
			return ErrRelayAddress
		}
	}
	return nil
}
