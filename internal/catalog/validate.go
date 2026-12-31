package catalog

import (
	"cmp"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/library"
)

const (
	LegacySchemaVersion     = 1
	SchemaVersion           = 2
	MatchVersion            = 1
	ClientVersion           = "0.7.1"
	catalogSignedVersion    = "0.7.0"
	catalogReadmeVersion    = "0.6.0"
	catalogSnapshotVersion  = "0.5.0"
	catalogMarketVersion    = "0.4.11"
	catalogDoHVersion       = "0.4.10"
	catalogBackoffVersion   = "0.4.9"
	catalogIconVersion      = "0.4.8"
	catalogDNSRetryVersion  = "0.4.7"
	catalogReportVersion    = "0.4.6"
	catalogRetryVersion     = "0.4.5"
	catalogAuthVersion      = "0.4.4"
	catalogHealthVersion    = "0.4.3"
	catalogDiscoveryVersion = "0.4.2"
	previousClientVersion   = "0.4.1"
	firstClientVersion      = "0.4.0"
	Prefix                  = "github:"
	MaxDescription          = 1024
	maxDigest               = 64
	uuidPattern             = "^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"
	ownerPattern            = "^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$"
	repoPattern             = "^[A-Za-z0-9_.-]{1,100}$"
	parent                  = ".."
	current                 = "."
	slash                   = "/"
	separators              = "/\\"
	utcSuffix               = "Z"
	errVersion              = "unsupported schema_version, match_version or min_client_version"
	errSource               = "invalid catalog_id or source metadata"
	errRepository           = "invalid id, name or repository"
	errPolicy               = "invalid release or locked_assets"
	errCategory             = "invalid category_id"
	errIconURL              = "icon_url must be an HTTPS GitHub repository image"
	errProfile              = "profiles[%d]: %w"
	errPackage              = "packages[%d]: %w"
	errDisplay              = "display[%d]: %w"
	errDuplicate            = "duplicate repository or package id"
)

var (
	uuid       = regexp.MustCompile(uuidPattern)
	owner      = regexp.MustCompile(ownerPattern)
	repo       = regexp.MustCompile(repoPattern)
	ErrVersion = errors.New(errVersion)
)

func utc(s string) bool {
	_, e := time.Parse(time.RFC3339, s)
	return e == nil && strings.HasSuffix(s, utcSuffix)
}
func optionalText(v string) bool { return utf8.RuneCountInString(v) <= MaxText }
func SupportsMinimum(v string) bool {
	return v == empty || v == firstClientVersion || v == previousClientVersion || v == catalogDiscoveryVersion || v == catalogHealthVersion || v == catalogAuthVersion || v == catalogRetryVersion || v == catalogReportVersion || v == catalogDNSRetryVersion || v == catalogIconVersion || v == catalogBackoffVersion || v == catalogDoHVersion || v == catalogMarketVersion || v == catalogSnapshotVersion || v == catalogReadmeVersion || v == catalogSignedVersion || v == ClientVersion
}
func (s Source) Supported() bool {
	return (s.Schema == LegacySchemaVersion || s.Schema == SchemaVersion) && s.Match == MatchVersion && SupportsMinimum(s.Minimum)
}
func (s Source) validate() error {
	if !s.Supported() {
		return ErrVersion
	}
	if !uuid.MatchString(s.ID) || !label(s.Name) || !optionalText(s.Publisher) || utf8.RuneCountInString(s.Description) > MaxDescription || len(s.Categories) > MaxCategories {
		return errors.New(errSource)
	}
	seen := map[string]bool{}
	for _, c := range s.Categories {
		if !label(c.ID) || seen[c.ID] || !label(c.Name) {
			return errors.New(errCategory)
		}
		seen[c.ID] = true
	}
	return nil
}
func (r Repository) path() string { return strings.ToLower(r.Owner + slash + r.Name) }
func validAsset(id, name string, size int64) bool {
	return number(id) > zero && raw(name) && !strings.ContainsAny(name, separators) && size >= zero
}
func checkAssets(assets []Asset) error {
	seen := map[string]bool{}
	for _, a := range assets {
		if seen[a.ID] || !validAsset(a.ID, a.Name, a.Size) {
			return ErrInvalid
		}
		if a.SHA != empty {
			if len(a.SHA) != maxDigest {
				return ErrInvalid
			}
			if _, err := hex.DecodeString(a.SHA); err != nil {
				return ErrInvalid
			}
		}
		seen[a.ID] = true
	}
	return nil
}
func (p Policy) valid() bool {
	switch p.Mode {
	case Pinned:
		return p.Channel == empty && number(p.ID) > zero && raw(p.Tag) && (p.Locked == nil || len(p.Locked) > zero && checkAssets(p.Locked) == nil)
	case Latest:
		return (p.Channel == Stable || p.Channel == Mixed) && p.ID == empty && p.Tag == empty && p.Locked == nil
	}
	return false
}
func (p Profile) valid() bool {
	switch p.OS {
	case Windows, Mac, Linux, Android, IOS, OtherOS, AnyOS:
	default:
		return false
	}
	switch p.Arch {
	case X64, X86, ARM64, ARM, RISCV, Universal, OtherArch, AnyArch:
	default:
		return false
	}
	return label(p.ID) && label(p.Name) && optionalText(p.Product) && optionalText(p.Build)
}
func (p Package) validate(s Source) error {
	if p.IconURL != empty {
		if _, err := library.ParseIconURL(p.IconURL); err != nil {
			return errors.New(errIconURL)
		}
	}
	r := p.Repository
	if number(r.ID) == zero || p.ID != Prefix+r.ID || !owner.MatchString(r.Owner) || !repo.MatchString(r.Name) || r.Name == current || r.Name == parent || !label(p.Name) {
		return errors.New(errRepository)
	}
	if !p.Policy.valid() {
		return errors.New(errPolicy)
	}
	if utf8.RuneCountInString(p.Description) > MaxDescription || len(p.Profiles) > MaxProfiles || len(p.Tags) > MaxTags {
		return ErrInvalid
	}
	for _, v := range p.Tags {
		if !label(v) {
			return ErrInvalid
		}
	}
	found := p.Category == empty
	for _, c := range s.Categories {
		if c.ID == p.Category {
			found = true
		}
	}
	if !found {
		return errors.New(errCategory)
	}
	seen := map[string]bool{}
	for i, f := range p.Profiles {
		if !f.valid() || seen[f.ID] {
			return fmt.Errorf(errProfile, i, ErrInvalid)
		}
		seen[f.ID] = true
		if err := f.validateGroups(); err != nil {
			return fmt.Errorf(errProfile, i, err)
		}
	}
	return nil
}
func validatePackages(s Source, packages []Package) error {
	if err := s.validate(); err != nil {
		return err
	}
	if len(packages) > MaxPackages {
		return ErrInvalid
	}
	ids, paths := map[string]bool{}, map[string]bool{}
	for i, p := range packages {
		if err := p.validate(s); err != nil {
			return fmt.Errorf(errPackage, i, err)
		}
		path := p.Repository.path()
		if ids[p.ID] || paths[path] {
			return fmt.Errorf(errPackage, i, errors.New(errDuplicate))
		}
		ids[p.ID], paths[path] = true, true
	}
	return nil
}
func (r Release) valid(p Policy) bool {
	return raw(r.Tag) && number(r.ID) > zero && utc(r.Published) && p.accepts(r.ID, r.Tag, r.Prerelease)
}
func (r Result) valid(f Profile) bool {
	if r.Group == empty {
		if r.Status != NoRule {
			return false
		}
	} else {
		found := r.Group == DefaultGroup && len(f.Rules) > zero
		for _, g := range f.Groups {
			if g.ID == r.Group {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	switch r.Status {
	case Matched:
		if r.Count <= zero {
			return false
		}
	case NoMatch, NoRule:
		if r.Count != zero {
			return false
		}
	case Ambiguous:
	default:
		return false
	}
	return r.Count >= zero && r.Count <= maxEntries && len(r.Assets) == min(maxSamples, r.Count)
}
func sampleOrder(a, b Sample) int {
	return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(number(a.ID), number(b.ID)))
}

const maxRepositoryTopics = 20

// Valid checks a complete set of repository fields. A verified empty topic
// list is valid, a missing list is not evidence that a repository has none.
func (s RepositoryStats) Valid() bool {
	if !utc(s.Checked) || s.Stars != nil && *s.Stars < zero || s.Language != empty && !raw(s.Language) ||
		s.Topics == nil || len(s.Topics) > maxRepositoryTopics {
		return false
	}
	for _, topic := range s.Topics {
		if !label(topic) {
			return false
		}
	}
	return true
}

func (d Display) validate(p Package) error {
	if !utc(d.Observed) {
		return ErrInvalid
	}
	if d.Status != Ready {
		if (d.Status != Unavailable && d.Status != NoRelease) || d.Release != nil || len(d.Profiles) != zero || d.Status == NoRelease && p.Policy.Mode == Pinned {
			return ErrInvalid
		}
		return nil
	}
	if d.Release == nil || !d.Release.valid(p.Policy) || len(d.Profiles) != len(p.Profiles) {
		return ErrInvalid
	}
	profiles := map[string]Profile{}
	for _, f := range p.Profiles {
		profiles[f.ID] = f
	}
	locks := map[string]Asset{}
	for _, a := range p.Policy.Locked {
		locks[a.ID] = a
	}
	samples := map[string]Sample{}
	for i, r := range d.Profiles {
		f, ok := profiles[r.ID]
		delete(profiles, r.ID)
		if !ok || !r.valid(f) || len(locks) > zero && r.Count > len(locks) {
			return fmt.Errorf(errProfile, i, ErrInvalid)
		}
		for j, a := range r.Assets {
			old, seen := samples[a.ID]
			if !validAsset(a.ID, a.Name, a.Size) || len(a.Format) > MaxRaw || seen && a != old || j > zero && sampleOrder(r.Assets[j-one], a) >= zero {
				return fmt.Errorf(errProfile, i, ErrInvalid)
			}
			if len(locks) > zero && !allowed(locks[a.ID], a.Name, a.Size, empty) {
				return ErrChanged
			}
			samples[a.ID] = a
		}
	}
	return nil
}
func (c Catalog) validate() error {
	if c.Revision <= zero || !utc(c.Updated) || len(c.Display) != len(c.Packages) {
		return ErrInvalid
	}
	if err := validatePackages(c.Source, c.Packages); err != nil {
		return err
	}
	byID := map[string]Package{}
	for _, p := range c.Packages {
		if p.IconURL != empty {
			return ErrInvalid
		}
		byID[p.ID] = p
	}
	for i, d := range c.Display {
		p, ok := byID[d.ID]
		if !ok {
			return fmt.Errorf(errDisplay, i, ErrInvalid)
		}
		delete(byID, d.ID)
		if d.Stats != nil && (c.Schema != SchemaVersion || !d.Stats.Valid()) {
			return fmt.Errorf(errDisplay, i, ErrInvalid)
		}
		if err := d.validate(p); err != nil {
			return fmt.Errorf(errDisplay, i, err)
		}
	}
	return nil
}

// Read accepts only a complete snapshot. It never chooses a release, selects
// a group, infers file features or matches assets.
func Read(r io.Reader) (Catalog, error) {
	b, err := limited(r, MaxBytes)
	if err != nil {
		return Catalog{}, err
	}
	var c Catalog
	if err = decode(b, &c); err != nil {
		return Catalog{}, err
	}
	if err = c.validate(); err != nil {
		return Catalog{}, err
	}
	return c, nil
}
