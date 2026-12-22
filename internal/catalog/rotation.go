package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
)

type Rotation struct {
	CatalogID    string     `json:"catalog_id"`
	SourceID     string     `json:"source_repo_id"`
	SourceCommit string     `json:"source_commit"`
	Snapshot     string     `json:"snapshot_hash"`
	Schema       int        `json:"schema_version"`
	Match        int        `json:"match_version"`
	Checked      int64      `json:"checked"`
	Cooldown     int64      `json:"cooldown"`
	Entries      []Progress `json:"entries"`
}
type Progress struct {
	Poll       int64        `json:"poll_at,omitempty"`
	Fact       *Observation `json:"observation,omitempty"`
	ID         string       `json:"package_id"`
	Definition string       `json:"package_hash"`
	Due        int64        `json:"next_due_at"`
	Failures   int          `json:"failures"`
	Cache      []Page       `json:"cache,omitempty"`
}

func ReadRotation(r io.Reader) (Rotation, error) {
	b, e := limited(r, MaxStateBytes)
	if e != nil {
		return Rotation{}, e
	}
	var state Rotation
	e = decode(b, &state)
	return state, e
}
func (s Rotation) restore(source string, old Catalog, now time.Time) (map[string]Progress, int64) {
	entries := map[string]Progress{}
	if s.SourceID != source || s.CatalogID != old.ID || s.Snapshot != hash(old) || s.Schema != old.Schema || s.Match != old.Match || s.Checked > now.Unix() || s.Checked < now.Add(-maxStateAge).Unix() || len(s.Entries) > MaxPackages {
		return entries, zero
	}
	for _, p := range s.Entries {
		if p.Due < zero || p.Due > now.Add(maxStateAge).Unix() || p.Failures < zero || p.Failures > maxFailures {
			continue
		}
		entries[p.ID] = p
	}
	if s.Cooldown > now.Add(maxStateAge).Unix() {
		return entries, zero
	}
	return entries, s.Cooldown
}

const maxFailures = 8

func (s *Rotation) Bind(c Catalog) error {
	s.Snapshot = hash(c)
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	if len(b) > MaxStateBytes {
		for i := range s.Entries {
			s.Entries[i].Cache = nil
			s.Entries[i].Fact = nil
		}
	}
	return nil
}

type Batch struct {
	Market      map[string]MarketApp
	SourceID    string
	Commit      string
	Previous    Rotation
	ChangesOnly bool
}
type work struct {
	pkg     Package
	state   Progress
	changed bool
}

func (t Tree) Rotate(ctx context.Context, poller *Poller, old Catalog, b Batch) (Resolution, Rotation, error) {
	if old.ID != empty && old.ID != t.ID || number(b.SourceID) == zero || !github.ValidCommit(b.Commit) {
		return Resolution{}, Rotation{}, errors.New(errBinding)
	}
	now := poller.Now()
	entries, cooldown := b.Previous.restore(b.SourceID, old, now)
	if old.ID == empty && b.Previous.SourceID == b.SourceID && b.Previous.CatalogID == t.ID && b.Previous.Snapshot == hash(old) && b.Previous.Cooldown <= now.Add(maxStateAge).Unix() {
		cooldown = b.Previous.Cooldown
	}
	poller.Cooldown = cooldown
	state := Rotation{CatalogID: t.ID, SourceID: b.SourceID, SourceCommit: b.Commit, Schema: t.Schema, Match: t.Match, Checked: now.Unix(), Entries: []Progress{}}
	defs, displays := old.index()
	queue := make([]work, zero, len(t.Packages))
	for _, p := range t.Packages {
		h := p.PublishedHash()
		progress := entries[p.ID]
		changed := defs[p.ID] != h
		if changed || progress.Definition != h {
			progress = Progress{ID: p.ID, Definition: h}
		}
		queue = append(queue, work{p, progress, changed})
	}
	slices.SortFunc(queue, func(a, b work) int {
		if a.changed != b.changed {
			if a.changed {
				return -one
			}
			return one
		}
		return cmp.Or(cmp.Compare(a.state.Due, b.state.Due), cmp.Compare(a.pkg.ID, b.pkg.ID))
	})
	result := Resolution{ID: t.ID, Previous: hash(old), Rows: []Row{}, SourceCommit: b.Commit}
	processed := zero
	for _, w := range queue {
		if e := ctx.Err(); e != nil {
			return Resolution{}, state, e
		}
		progress := w.state
		d := displays[w.pkg.ID]
		row := Row{PackageHash: progress.Definition, Display: d, DisplayHash: d.Hash()}
		due := w.changed || !b.ChangesOnly && progress.Due <= now.Unix()
		budget := processed < MaxBatch && !poller.budgetExhausted() && poller.Cooldown <= poller.Now().Unix()
		if w.changed && !budget {
			return Resolution{}, state, ErrLimit
		}
		if due && budget {
			processed++
			poller.previous = progress.Cache
			poller.pages = nil
			poller.cached = zero
			poller.poll = zero
			single := Tree{Source: t.Source, Packages: []Package{w.pkg}}
			facts, e := single.collect(ctx, &github.Client{HTTP: poller}, old, poller.Now, b.Market)
			// An unfinished scan cannot replace the last complete observation.
			if !w.changed && errors.Is(e, ErrLimit) {
				// A package that consumes a whole run must yield to other due
				// packages. A partial budget at the tail gets a full turn next time.
				if processed == one && poller.budgetExhausted() && len(queue) > one && queue[one].state.Due <= now.Unix() {
					progress.Due = max(now.Add(time.Second).Unix(), poller.poll)
				}
				state.Entries = append(state.Entries, progress)
				result.Rows = append(result.Rows, row)
				continue
			}
			if e != nil {
				return Resolution{}, state, e
			}
			obs := facts.Observations[zero]
			row, e = w.pkg.resolve(obs)
			if e != nil {
				return Resolution{}, state, e
			}
			row.PackageHash = progress.Definition
			if row.Issue == Retry && !w.changed {
				row.Display = d
			}
			row.DisplayHash = row.Display.Hash()
			progress.Poll = poller.poll
			if row.Issue == empty {
				progress.Due = max(poller.Now().Add(Interval).Unix(), poller.poll)
				progress.Failures = zero
				progress.Cache = poller.pages
				progress.Fact = nil
				if len(obs.Assets) <= maxCachedAssets {
					progress.Fact = &obs
				}
			} else {
				progress.Fact = nil
				progress.Failures = min(progress.Failures+one, maxFailures)
				progress.Due = max(poller.Now().Add(time.Minute<<progress.Failures).Unix(), poller.Cooldown, poller.poll)
				if row.Issue == Changed {
					progress.Cache = nil
				}
			}
		}
		state.Entries = append(state.Entries, progress)
		result.Rows = append(result.Rows, row)
	}
	state.Cooldown = poller.Cooldown
	return result, state, nil
}
