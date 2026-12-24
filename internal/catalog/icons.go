package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image/png"
	"io"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

// IconPack is optional and deliberately outside the strict v1 catalog schema.
type IconPack struct {
	ID       string        `json:"catalog_id"`
	Snapshot string        `json:"snapshot_hash"`
	Icons    []ProjectIcon `json:"icons"`
	Apps     []MarketApp   `json:"apps,omitempty"`
}

// MarketApp carries the last successful observation, even when the v1
// display hash did not change. No download URLs are accepted from a publisher.
type MarketApp struct {
	ID         string     `json:"package_id"`
	Repository Repository `json:"repository"`
	Stars      *int64     `json:"stars,omitempty"`
	Language   string     `json:"language"`
	Checked    string     `json:"checked_at"`
	Release    *Release   `json:"release,omitempty"`
	Assets     []Asset    `json:"assets,omitempty"`
}

func (a MarketApp) Matches(p Package, d Display) bool {
	return a.Validate(p, d) == nil
}

// Validate distinguishes unrelated optional metadata from contradictory files
// for this release. Only an omitted list permits using the snapshot alone.
func (a MarketApp) Validate(p Package, d Display) error {
	if a.ID != p.ID || a.Repository != p.Repository {
		return ErrInvalid
	}
	if a.Release != nil && (d.Release == nil || *a.Release != *d.Release) ||
		a.Release == nil && (d.Release != nil || len(a.Assets) != zero) {
		return ErrInvalid
	}
	if a.Assets != nil && !a.matchesAssets(p.Policy.Locked, d.Profiles) {
		return ErrChanged
	}
	if !utc(a.Checked) || a.Stars != nil && *a.Stars < zero || a.Language != empty && !raw(a.Language) {
		return ErrInvalid
	}
	return nil
}

func (a MarketApp) matchesAssets(locks []Asset, profiles []Result) bool {
	if checkAssets(a.Assets) != nil {
		return false
	}
	byID := make(map[string]Asset, len(a.Assets))
	for _, file := range a.Assets {
		byID[file.ID] = file
	}
	for _, lock := range locks {
		if f, ok := byID[lock.ID]; !ok || !allowed(lock, f.Name, f.Size, f.SHA) {
			return false
		}
	}
	for _, profile := range profiles {
		for _, sample := range profile.Assets {
			if f, ok := byID[sample.ID]; !ok || f.Name != sample.Name || f.Size != sample.Size {
				return false
			}
		}
	}
	return true
}

type ProjectIcon struct {
	Repository Repository `json:"repository"`
	SVG        bool       `json:"svg"`
	Data       string     `json:"data"`
}

// The transport limit applies to a single file. The aggregate limit also
// bounds offline decoding, publication input and the number of requests.
const (
	IconPartBytes = network.CatalogMetadataLimit
	MaxIconParts  = 64
	MaxIconsBytes = MaxIconParts * IconPartBytes
)
const maxIconSide = 128

func (i ProjectIcon) Bytes() ([]byte, error) {
	b, err := base64.StdEncoding.Strict().DecodeString(i.Data)
	if err != nil || len(b) == zero || len(b) > library.MaxArtworkBytes {
		return nil, ErrInvalid
	}
	if i.SVG {
		return b, library.ValidateIconSVG(b)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || max(cfg.Width, cfg.Height) > maxIconSide {
		return nil, ErrInvalid
	}
	if _, err = png.Decode(bytes.NewReader(b)); err != nil {
		return nil, err
	}
	return b, nil
}

func ReadIcons(r io.Reader) (IconPack, error) {
	return readIcons(r, false)
}

// ReadIconCache drops unusable images so the publisher can collect them again.
// The pack structure, repository identities and current image rules stay strict.
func ReadIconCache(r io.Reader) (IconPack, error) {
	return readIcons(r, true)
}

func readIcons(r io.Reader, cache bool) (IconPack, error) {
	b, err := limited(r, MaxIconsBytes)
	if err != nil {
		return IconPack{}, err
	}
	var pack IconPack
	if err = decode(b, &pack); err != nil {
		return IconPack{}, err
	}
	sum, err := hex.DecodeString(pack.Snapshot)
	if !uuid.MatchString(pack.ID) || err != nil || len(sum) != sha256.Size || len(pack.Icons) > MaxPackages || len(pack.Apps) > MaxPackages {
		return IconPack{}, ErrInvalid
	}
	seen := make(map[string]bool)
	appIDs := make(map[string]bool)
	for _, app := range pack.Apps {
		if appIDs[app.ID] {
			return IconPack{}, ErrInvalid
		}
		appIDs[app.ID] = true
	}
	valid := pack.Icons[:zero]
	for _, icon := range pack.Icons {
		r := icon.Repository
		if r.NumericID() == zero || seen[r.ID] || !owner.MatchString(r.Owner) || !repo.MatchString(r.Name) || r.Name == current || r.Name == parent {
			return IconPack{}, ErrInvalid
		}
		seen[r.ID] = true
		if _, err = icon.Bytes(); err != nil {
			if cache {
				continue
			}
			return IconPack{}, err
		}
		valid = append(valid, icon)
	}
	pack.Icons = valid
	return pack, nil
}
