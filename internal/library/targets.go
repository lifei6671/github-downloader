package library

import (
	"slices"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	targetX64 = "amd64"
	targetARM = "arm64"
)

// Target keeps the normalized labels of a single release attachment together.
// An empty field in a filter accepts every value of that dimension.
type Target struct {
	System, Arch string
}

func (c Card) Supports(want Target) bool {
	if want == (Target{}) {
		return true
	}
	targets := c.targets
	if targets == nil {
		targets = programTargets(c.DisplayRelease())
	}
	for _, t := range targets {
		if (want.System == emptyString || want.System == t.System) &&
			(want.Arch == emptyString || want.Arch == t.Arch) {
			return true
		}
	}
	return false
}

func programTargets(r github.Release) []Target {
	if len(r.Assets) == emptyCount {
		return nil
	}
	targets := []Target{}
	add := func(t Target) {
		if !slices.Contains(targets, t) {
			targets = append(targets, t)
		}
	}
	for _, m := range assetmatch.Rank(r, emptyString, emptyString) {
		if !m.Program() {
			continue
		}
		if m.MacUniversal {
			add(Target{System: m.System, Arch: targetX64})
			add(Target{System: m.System, Arch: targetARM})
		} else {
			add(Target{System: m.System, Arch: m.Arch})
		}
	}
	return targets
}

// IndexTargets runs on the library observer before publishing a new snapshot.
// Releases can be edited in place, so neither tag nor release ID alone suffices.
func IndexTargets(cards, previous []Card) {
	old := make(map[int64]*Card, len(previous))
	for i := range previous {
		old[previous[i].ID] = &previous[i]
	}
	for i := range cards {
		c := &cards[i]
		if prev := old[c.ID]; prev != nil && prev.targets != nil {
			a, b := prev.DisplayRelease(), c.DisplayRelease()
			if a.ID == b.ID && a.Repo == b.Repo && a.Tag == b.Tag && a.Prerelease == b.Prerelease &&
				a.Body == b.Body && slices.Equal(a.Assets, b.Assets) {
				c.targets = prev.targets
				continue
			}
		}
		c.targets = programTargets(c.DisplayRelease())
	}
}
