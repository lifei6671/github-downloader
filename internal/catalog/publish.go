package catalog

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
)

const (
	newline        = '\n'
	warningPercent = 80
	percent        = 100
	maxBatchBytes  = 64 << 20
	errBinding     = "wrong source, input set or previous snapshot"
)

type Tree struct {
	Source
	Packages []Package
}
type Delta struct {
	SourceChanged bool     `json:"source_changed"`
	Definitions   []string `json:"definitions"`
	Displays      []string `json:"displays"`
	Removed       []string `json:"removed"`
	Changed       bool     `json:"changed"`
}
type Report struct {
	Revision int32  `json:"revision"`
	Packages int    `json:"packages"`
	Bytes    int    `json:"bytes"`
	SHA      string `json:"sha256"`
	Warning  bool   `json:"warning"`
}

func Digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

// All hashed values are concrete wire structs of JSON primitives.
func hash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return Digest(b)
}
func (p Package) Hash() string { return hash(p) }

// Only the publisher consumes the icon URL. Keep it out of v1 snapshots,
// release polling checkpoints and the desktop client's network inputs.
func (p Package) PublishedHash() string {
	p.IconURL = empty
	return p.Hash()
}

func (t Tree) publishedPackages() []Package {
	items := append([]Package{}, t.Packages...)
	for i := range items {
		items[i].IconURL = empty
	}
	slices.SortFunc(items, func(a, b Package) int { return cmp.Compare(a.ID, b.ID) })
	return items
}
func (d Display) Hash() string { d.Observed = empty; return hash(d) }
func (c Catalog) Report(b []byte) Report {
	r := c.DefinitionReport(len(b))
	r.SHA = Digest(b)
	return r
}
func (c Catalog) DefinitionReport(n int) Report {
	return Report{c.Revision, len(c.Packages), n, empty, n*percent >= MaxBytes*warningPercent || len(c.Packages)*percent >= MaxPackages*warningPercent || len(c.Categories)*percent >= MaxCategories*warningPercent}
}
func InspectFile(path string) (Report, error) {
	f, e := os.Open(path)
	if e != nil {
		return Report{}, e
	}
	defer f.Close()
	var b bytes.Buffer
	c, e := Read(io.TeeReader(f, &b))
	if e != nil {
		return Report{}, e
	}
	return c.Report(b.Bytes()), nil
}
func (c Catalog) index() (map[string]string, map[string]Display) {
	packages := map[string]string{}
	results := map[string]Display{}
	for _, p := range c.Packages {
		packages[p.ID] = p.Hash()
	}
	for _, d := range c.Display {
		results[d.ID] = d
	}
	return packages, results
}
func Diff(old, next Catalog) (Delta, error) {
	if old.ID != empty && old.ID != next.ID {
		return Delta{}, fmt.Errorf(errBinding)
	}
	delta := Delta{SourceChanged: hash(old.Source) != hash(next.Source), Definitions: []string{}, Displays: []string{}, Removed: []string{}}
	prev, display := old.index()
	defs, results := next.index()
	for id, h := range defs {
		if prev[id] != h {
			delta.Definitions = append(delta.Definitions, id)
		}
		if display[id].Hash() != results[id].Hash() {
			delta.Displays = append(delta.Displays, id)
		}
	}
	for id := range prev {
		if _, ok := defs[id]; !ok {
			delta.Removed = append(delta.Removed, id)
		}
	}
	slices.Sort(delta.Definitions)
	slices.Sort(delta.Displays)
	slices.Sort(delta.Removed)
	delta.Changed = delta.SourceChanged || len(delta.Definitions)+len(delta.Displays)+len(delta.Removed) > zero
	return delta, nil
}

type Resolution struct {
	SourceCommit string `json:"source_commit,omitempty"`
	ID           string `json:"catalog_id"`
	Previous     string `json:"previous_hash"`
	Rows         []Row  `json:"rows"`
}
type Row struct {
	Selected    []string   `json:"selected,omitempty"`
	Count       int        `json:"count"`
	Bytes       int64      `json:"bytes"`
	PackageHash string     `json:"package_hash"`
	DisplayHash string     `json:"display_hash"`
	Display     Display    `json:"display"`
	Issue       Issue      `json:"issue,omitempty"`
	Matches     []Evidence `json:"matches,omitempty"`
}

func ReadResolution(r io.Reader) (Resolution, error) {
	b, err := limited(r, maxBatchBytes)
	if err != nil {
		return Resolution{}, err
	}
	var v Resolution
	err = decode(b, &v)
	return v, err
}

// Build joins by identity, never by array position. A nil prior file must be
// explicitly authorized by the CLI's initialization mode.
func (t Tree) Build(v Resolution, old Catalog, updated string) (Catalog, []byte, error) {
	if v.ID != t.ID || v.Previous != hash(old) || len(v.Rows) != len(t.Packages) || !utc(updated) {
		return Catalog{}, nil, fmt.Errorf(errBinding)
	}
	rows := map[string]Row{}
	for _, row := range v.Rows {
		rows[row.Display.ID] = row
	}
	c := Catalog{Source: t.Source, Revision: old.Revision + one, Updated: updated, Packages: t.publishedPackages(), Display: []Display{}}
	prev, display := old.index()
	for _, p := range c.Packages {
		row := rows[p.ID]
		if row.PackageHash != p.Hash() || row.DisplayHash != row.Display.Hash() {
			return Catalog{}, nil, fmt.Errorf(fieldError, p.ID, ErrChanged)
		}
		d := row.Display
		if prev[p.ID] == row.PackageHash && display[p.ID].Hash() == row.DisplayHash {
			d.Observed = display[p.ID].Observed
		}
		c.Display = append(c.Display, d)
	}
	delta, err := Diff(old, c)
	if err != nil {
		return Catalog{}, nil, err
	}
	if !delta.Changed {
		c = old
	}
	b, err := json.Marshal(c)
	if err != nil {
		return Catalog{}, nil, err
	}
	b = append(b, newline)
	checked, err := Read(bytes.NewReader(b))
	if err != nil {
		return Catalog{}, nil, err
	}
	return checked, b, nil
}
