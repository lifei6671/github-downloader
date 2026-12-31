package app

import (
	"bytes"
	"encoding/json"
	"maps"
	"regexp"
	"slices"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	relayProtocol        = 1
	relayFileLimit       = 64 << 10
	relayIDPattern       = "^reviewed-[a-z0-9][a-z0-9-]{0,53}$"
	relayGroupPattern    = "^[a-z0-9][a-z0-9.-]{0,252}$"
	relayReservedPattern = `(^|\.)(local|internal|localhost|home|lan|arpa|test|invalid|example|onion|example\.(com|org|net))$`
	relayDomainPattern   = `\.[a-z][a-z0-9-]*$`
	relayMaxHost         = 253
	relayExtensionsKey   = "extensions"
	relayRevokeKey       = "relay_revocations"
	relayFileKey         = "relays"
	relayNewline         = "\n"
	relayComma           = ","
	relayOpenObject      = '{'
)

var (
	relayIDRE       = regexp.MustCompile(relayIDPattern)
	relayGroupRE    = regexp.MustCompile(relayGroupPattern)
	relayReservedRE = regexp.MustCompile(relayReservedPattern)
	relayDomainRE   = regexp.MustCompile(relayDomainPattern)
)

type relayRevocations struct {
	Version  int      `json:"version"`
	Revision int64    `json:"revision"`
	Disabled []string `json:"disabled"`
}
type relayDescriptor struct {
	relayRevocations
	File        *github.MarketFile
	InvalidFile bool
}
type relayEntry struct {
	ID           string   `json:"id"`
	Host         string   `json:"host"`
	Group        string   `json:"group"`
	MaxFileBytes int64    `json:"max_file_bytes,omitempty"`
	Correction   []string `json:"integrity_correction_for,omitempty"`
}
type relayManifest struct {
	Version  int          `json:"version"`
	Catalog  string       `json:"catalog_id"`
	Revision int64        `json:"revision"`
	Entries  []relayEntry `json:"entries"`
	Disabled []string     `json:"disabled"`
}

// Decode just one object level. In particular, a bad relays descriptor
// must not prevent processing a valid sibling revocation set.
func uniqueFields(raw []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim(relayOpenObject) {
		return nil, github.ErrMarketHead
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		tok, err := d.Token()
		name, ok := tok.(string)
		if err != nil || !ok || fields[name] != nil {
			return nil, github.ErrMarketHead
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, github.ErrMarketHead
		}
		fields[name] = v
	}
	if _, err := d.Token(); err != nil {
		return nil, github.ErrMarketHead
	}
	return fields, nil
}

func exactRelayObject(raw []byte, v any) bool {
	fields, err := uniqueFields(raw)
	if err != nil || json.Unmarshal(raw, v) != nil {
		return false
	}
	canonical, err := json.Marshal(v)
	if err != nil {
		return false
	}
	want, err := uniqueFields(canonical)
	return err == nil && maps.EqualFunc(fields, want, func(a, b json.RawMessage) bool {
		var compact bytes.Buffer
		return json.Compact(&compact, a) == nil && bytes.Equal(compact.Bytes(), b)
	})
}

func validDisabled(ids []string) bool {
	if ids == nil {
		return false
	}
	prev := emptyString
	for _, id := range ids {
		if id <= prev || !relayIDRE.MatchString(id) && network.RelayName(id) == emptyString {
			return false
		}
		prev = id
	}
	return true
}

func describeRelays(raw []byte) (relayDescriptor, error) {
	var d relayDescriptor
	root, err := uniqueFields(raw)
	if err != nil || root[relayExtensionsKey] == nil {
		return d, err
	}
	ext, err := uniqueFields(root[relayExtensionsKey])
	if err != nil {
		return d, err
	}
	rev, file := ext[relayRevokeKey], ext[relayFileKey]
	if rev == nil && file == nil {
		return d, nil
	}
	if !exactRelayObject(rev, &d.relayRevocations) || d.Version != relayProtocol || d.Revision <= emptyCount || !validDisabled(d.Disabled) {
		return relayDescriptor{}, github.ErrMarketHead
	}
	if file != nil {
		var f github.MarketFile
		if !exactRelayObject(file, &f) || !f.Valid() || f.Version != relayProtocol || f.Size > relayFileLimit {
			d.InvalidFile = true
		} else {
			d.File = &f
		}
	}
	return d, nil
}

func (d relayDescriptor) supersedes(old relayDescriptor) bool {
	if d.Revision < old.Revision {
		return false
	}
	for _, id := range old.Disabled {
		if _, found := slices.BinarySearch(d.Disabled, id); !found {
			return false
		}
	}
	if d.Revision != old.Revision {
		return true
	}
	if !slices.Equal(d.Disabled, old.Disabled) {
		return false
	}
	if old.InvalidFile || d.InvalidFile {
		return old.InvalidFile && d.InvalidFile
	}
	if d.File == nil || old.File == nil {
		return d.File == old.File
	}
	return *d.File == *old.File
}

func (e relayEntry) endpoint() network.RelayEndpoint {
	return network.RelayEndpoint{Host: e.Host, Prefix: slash, Format: network.RelayURL}
}
func (e relayEntry) valid() bool {
	if !relayIDRE.MatchString(e.ID) || !relayGroupRE.MatchString(e.Group) || e.MaxFileBytes < emptyCount {
		return false
	}
	ep := e.endpoint()
	parsed, err := network.ParseRelayEndpoint(ep.Base(), network.RelayURL)
	if err != nil || parsed != ep {
		return false
	}
	return len(e.Host) <= relayMaxHost && !relayReservedRE.MatchString(e.Host) && relayDomainRE.MatchString(e.Host)
}

func (d relayDescriptor) verify(data []byte, history map[string]relayEntry) (relayManifest, error) {
	var m relayManifest
	if d.File == nil || d.File.Verify(data) != nil || json.Unmarshal(data, &m) != nil || m.Version != relayProtocol || m.Catalog != store.MarketCatalog || m.Revision != d.Revision || m.Entries == nil || m.Disabled == nil || !slices.Equal(m.Disabled, d.Disabled) {
		return relayManifest{}, network.ErrMarketFile
	}
	// Fixed field order and exact encoding also reject duplicate keys,
	// unrecognised options, nulls and explicit zero limits.
	canonical, err := json.Marshal(m)
	if err != nil || !bytes.Equal(bytes.TrimSuffix(data, []byte(relayNewline)), canonical) {
		return relayManifest{}, network.ErrMarketFile
	}
	seen := make(map[string]bool)
	for _, host := range network.CandidateHosts() {
		seen[host] = true
	}
	for _, src := range network.RelaySources() {
		seen[src.Host] = true
	}
	bindings := make(map[string]string, len(history))
	for id, old := range history {
		if _, revoked := slices.BinarySearch(m.Disabled, id); !revoked {
			bindings[old.Host] = id
		}
	}
	prev := emptyString
	for _, e := range m.Entries {
		_, disabled := slices.BinarySearch(m.Disabled, e.ID)
		if !e.valid() || e.ID <= prev || seen[e.Host] || disabled {
			return relayManifest{}, network.ErrMarketFile
		}
		if id, bound := bindings[e.Host]; bound && id != e.ID {
			return relayManifest{}, network.ErrMarketFile
		}
		if old, ok := history[e.ID]; ok && (old.Host != e.Host || old.Group != e.Group || e.MaxFileBytes > emptyCount && (old.MaxFileBytes == emptyCount || old.MaxFileBytes > e.MaxFileBytes)) {
			return relayManifest{}, network.ErrMarketFile
		}
		last := emptyString
		for _, id := range e.Correction {
			_, revoked := slices.BinarySearch(m.Disabled, id)
			if !revoked || !relayIDRE.MatchString(id) || id <= last {
				return relayManifest{}, network.ErrMarketFile
			}
			if old, ok := history[id]; ok && old.Host != e.Host {
				return relayManifest{}, network.ErrMarketFile
			}
			last = id
		}
		seen[e.Host] = true
		prev = e.ID
	}
	return m, nil
}

// Unknown root fields must also match. Only the two relay extensions may
// change without invalidating an open marketplace selection.
func sameMarketContent(a, b []byte) bool {
	strip := func(raw []byte) (map[string]json.RawMessage, bool) {
		root, err := uniqueFields(raw)
		if err != nil {
			return nil, false
		}
		if ext := root[relayExtensionsKey]; ext != nil {
			fields, err := uniqueFields(ext)
			if err != nil {
				return nil, false
			}
			delete(fields, relayRevokeKey)
			delete(fields, relayFileKey)
			if len(fields) == emptyCount {
				delete(root, relayExtensionsKey)
			} else {
				root[relayExtensionsKey], _ = json.Marshal(fields)
			}
		}
		return root, true
	}
	left, ok := strip(a)
	right, valid := strip(b)
	return ok && valid && maps.EqualFunc(left, right, func(x, y json.RawMessage) bool { return bytes.Equal(x, y) })
}
