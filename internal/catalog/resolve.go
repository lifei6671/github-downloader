package catalog

import (
	"errors"
	"fmt"
	"github.com/lifei6671/github-downloader/internal/github"
	"io"
	"math"
)

type Issue string

const (
	Retry   Issue = "retry"
	Changed Issue = "identity_changed"
)

type Observation struct {
	Fingerprint string     `json:"assets_fingerprint,omitempty"`
	ID          string     `json:"package_id"`
	Repository  Repository `json:"repository"`
	Policy      Policy     `json:"policy"`
	Observed    string     `json:"observed_at"`
	Status      Status     `json:"status"`
	Complete    bool       `json:"complete"`
	Release     *Release   `json:"release,omitempty"`
	Assets      []Asset    `json:"assets"`
	Issue       Issue      `json:"issue,omitempty"`
}
type Facts struct {
	ID           string        `json:"catalog_id"`
	Observations []Observation `json:"observations"`
}
type Evidence struct {
	Profile   string   `json:"profile_id"`
	Selected  []string `json:"selected"`
	Conflicts []string `json:"conflicts"`
	Unmatched []string `json:"unmatched"`
	Bytes     int64    `json:"bytes"`
}

func ReadFacts(r io.Reader) (Facts, error) {
	b, err := limited(r, maxBatchBytes)
	if err != nil {
		return Facts{}, err
	}
	var f Facts
	err = decode(b, &f)
	return f, err
}
func (t Tree) Resolve(f Facts, old Catalog) (Resolution, error) {
	if f.ID != t.ID || old.ID != empty && old.ID != t.ID || len(f.Observations) != len(t.Packages) {
		return Resolution{}, errors.New(errBinding)
	}
	inputs := map[string]Observation{}
	for _, o := range f.Observations {
		inputs[o.ID] = o
	}
	defs, display := old.index()
	v := Resolution{ID: t.ID, Previous: hash(old), Rows: []Row{}}
	for _, p := range t.Packages {
		o, ok := inputs[p.ID]
		if !ok || o.Repository != p.Repository || hash(o.Policy) != hash(p.Policy) || !utc(o.Observed) {
			return Resolution{}, fmt.Errorf(fieldError, p.ID, ErrChanged)
		}
		row, err := p.resolve(o)
		if err != nil {
			return Resolution{}, fmt.Errorf(fieldError, p.ID, err)
		}
		row.PackageHash = p.PublishedHash()
		if row.Issue == Retry && defs[p.ID] == row.PackageHash {
			row.Display = display[p.ID]
		}
		row.DisplayHash = row.Display.Hash()
		v.Rows = append(v.Rows, row)
	}
	return v, nil
}
func (p Package) resolve(o Observation) (Row, error) {
	row := Row{Display: Display{ID: p.ID, Observed: o.Observed, Status: o.Status, Profiles: []Result{}}}
	switch o.Status {
	case NoRelease:
		if !o.Complete || o.Issue != empty || p.Policy.Mode == Pinned || o.Release != nil || len(o.Assets) != zero {
			return Row{}, ErrInvalid
		}
		return row, nil
	case Unavailable:
		if o.Complete || o.Release != nil || len(o.Assets) != zero || (o.Issue != Retry && o.Issue != Changed) {
			return Row{}, ErrInvalid
		}
		row.Issue = o.Issue
		return row, nil
	case Ready:
		if !o.Complete || o.Issue != empty || o.Release == nil || !o.Release.valid(p.Policy) || checkAssets(o.Assets) != nil {
			return Row{}, ErrIncomplete
		}
	default:
		return Row{}, ErrInvalid
	}
	r := github.Release{ID: number(o.Release.ID), Tag: o.Release.Tag, Prerelease: o.Release.Prerelease}
	for _, a := range o.Assets {
		file := github.Asset{ID: number(a.ID), Name: a.Name, Size: a.Size}
		if a.SHA != empty {
			file.Digest = officialDigest + a.SHA
		}
		r.Assets = append(r.Assets, file)
	}
	r, err := p.Policy.Restrict(r)
	if errors.Is(err, ErrChanged) {
		row.Display.Status = Unavailable
		row.Issue = Changed
		return row, nil
	}
	if err != nil {
		return Row{}, err
	}
	row.Display.Release = o.Release
	selected := map[int64]bool{}
	for _, profile := range p.Profiles {
		group, rules := profile.SelectGroup(r.Tag, r.Prerelease)
		result, matches, err := MatchProfile(profile.ID, group, rules, r, o.Complete)
		if err != nil {
			return Row{}, err
		}
		row.Display.Profiles = append(row.Display.Profiles, result)
		evidence := Evidence{Profile: profile.ID, Bytes: matches.Bytes, Selected: []string{}, Conflicts: []string{}, Unmatched: append([]string{}, matches.Unmatched...)}
		for _, m := range matches.Matches {
			if len(m.Rules) > zero {
				if !selected[m.Asset.ID] {
					if m.Asset.Size > math.MaxInt64-row.Bytes {
						return Row{}, ErrIncomplete
					}
					selected[m.Asset.ID] = true
					row.Selected = append(row.Selected, digits(m.Asset.ID))
					row.Bytes += m.Asset.Size
					row.Count++
				}
				evidence.Selected = append(evidence.Selected, digits(m.Asset.ID))
			}
			if len(m.Conflicts) > zero {
				evidence.Conflicts = append(evidence.Conflicts, digits(m.Asset.ID))
			}
		}
		row.Matches = append(row.Matches, evidence)
	}
	return row, nil
}

const officialDigest = "sha256:"
