package app

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

// Project is a display candidate. Local metadata never grants download authority.
type Project struct {
	github.SearchResult
	EntryID               int64
	Name                  string
	Owned, Market, Online bool
	Platforms             []catalog.Platform
}

type SearchMatches struct {
	Items      []Project
	Suggestion string
	MoreLocal  bool
}

type projectName struct {
	original, compact, split string
}

func newProjectName(s string) projectName {
	split := strings.ToLower(splitSearchName(s))
	return projectName{strings.ToLower(s), compactSearchName(split), split}
}

type projectRecord struct {
	item  Project
	names []projectName
	text  string
}

// LocalProjects is an immutable projection of the selected sources. It owns no
// application cards, history, icons, full release bodies, or downloaded files.
type LocalProjects struct {
	rows []projectRecord
	byID map[int64]int
}

// LocalProjects reads only the library snapshot and, if enabled, the already
// bound official market. A damaged market never hides valid library results.
func (a *App) LocalProjects(ctx context.Context, cards []library.Card) (LocalProjects, error) {
	local := LocalProjects{rows: make([]projectRecord, emptyCount, len(cards)), byID: make(map[int64]int, len(cards))}
	for _, c := range cards {
		if c.Problem == library.IdentityChanged {
			continue
		}
		owner, repo, ok := strings.Cut(c.Repo, slash)
		if !ok {
			continue
		}
		r := github.SearchResult{ID: c.RepositoryID, Owner: owner, Repo: repo, Stars: github.SearchStarsUnknown}
		if c.Metadata.ID == c.RepositoryID {
			r.Description, r.Language, r.Archived = c.Metadata.Description, c.Metadata.Language, c.Metadata.Archived
			if c.Metadata.Stars != nil {
				r.Stars = int(*c.Metadata.Stars)
			}
		}
		local.add(Project{SearchResult: r, EntryID: c.ID, Owned: r.ID > unsetID}, nil)
	}
	if !a.Preferences().Recommendations || a.Store == nil {
		return local, ctx.Err()
	}
	id, err := a.marketSource(ctx)
	if err != nil || id == unsetID {
		return local, err
	}
	source, err := a.Store.CatalogSource(ctx, id)
	if err != nil {
		return local, err
	}
	if !source.IsMarket() || source.Reason == github.ErrCatalogIdentity.Error() {
		return local, github.ErrCatalogIdentity
	}
	// Neither MarketView nor CatalogView is read-only. Validate the exact
	// snapshot (including profile/asset pairs) without touching their sidecars.
	snapshot, err := readSnapshot(source)
	if err != nil {
		return local, err
	}
	if !a.Preferences().Recommendations || ctx.Err() != nil {
		return local, ctx.Err()
	}
	displays := make(map[string]catalog.Display, len(snapshot.Display))
	for _, d := range snapshot.Display {
		displays[d.ID] = d
	}
	local.rows = slices.Grow(local.rows, len(snapshot.Packages))
	for _, p := range snapshot.Packages {
		repo := p.Repository
		r := github.SearchResult{ID: repo.NumericID(), Owner: repo.Owner, Repo: repo.Name, Description: p.Description, Stars: github.SearchStarsUnknown}
		if r.ID <= unsetID {
			continue
		}
		local.add(Project{SearchResult: r, Name: p.Name, Market: true, Platforms: projectPlatforms(p, displays[p.ID])}, p.Tags)
	}
	return local, nil
}

func projectPlatforms(p catalog.Package, d catalog.Display) []catalog.Platform {
	if d.Status != catalog.Ready || d.Release == nil {
		return nil
	}
	var platforms []catalog.Platform
	for _, result := range d.Profiles {
		if result.Status != catalog.Matched || len(result.Assets) == emptyCount {
			continue
		}
		for _, profile := range p.Profiles {
			if profile.ID == result.ID && profile.OS != catalog.AnyOS && profile.OS != catalog.OtherOS && !slices.Contains(platforms, profile.OS) {
				platforms = append(platforms, profile.OS)
			}
		}
	}
	return platforms
}

func (local *LocalProjects) add(p Project, tags []string) {
	idx, found := local.byID[p.ID]
	if !found {
		idx = len(local.rows)
		if p.ID > unsetID {
			local.byID[p.ID] = idx
		}
		local.rows = append(local.rows, projectRecord{item: p})
	}
	row := &local.rows[idx]
	if found && p.Market {
		row.item.Market = true
		row.item.Name = p.Name
		row.item.Platforms = p.Platforms
		if row.item.Description == emptyString {
			row.item.Description = p.Description
		}
	}
	row.text += searchSpace + strings.ToLower(p.Owner+slash+p.Repo+searchSpace+p.Description+searchSpace+strings.Join(tags, searchSpace))
	for _, s := range []string{p.Repo, p.Name} {
		if s == emptyString {
			continue
		}
		n := newProjectName(s)
		row.names = append(row.names, n)
		row.text += searchSpace + n.split
	}
}

type projectRank uint8

const SearchDisplaySize = 20

const (
	rankExact projectRank = iota
	rankEquivalent
	rankPrefix
	rankPartial
	rankMissing
)

func (r *projectRecord) rank(q projectName, words []string) projectRank {
	best := rankMissing
	for _, n := range r.names {
		switch {
		case n.original == q.original:
			return rankExact
		case n.compact == q.compact:
			best = rankEquivalent
		case strings.HasPrefix(n.compact, q.compact):
			best = min(best, rankPrefix)
		case strings.Contains(n.compact, q.compact):
			best = min(best, rankPartial)
		}
	}
	if best != rankMissing {
		return best
	}
	for _, w := range words {
		if !strings.Contains(r.text, w) {
			return rankMissing
		}
	}
	return rankPartial
}

// A suggestion may only insert spaces at complete, consecutive name words.
// Use the user's runes, never the source spelling or a local description.
func (n projectName) suggest(input string, folded string, previous string) (string, bool) {
	if !strings.Contains(n.split, searchSpace) || !strings.Contains(n.compact, folded) {
		return previous, true
	}
	words := strings.Fields(n.split)
	for i, w := range words {
		if !strings.HasPrefix(folded, w) || len(w) == len(folded) {
			continue
		}
		rest := folded[len(w):]
		for j := i + indexStep; j < len(words) && strings.HasPrefix(rest, words[j]); j++ {
			rest = rest[len(words[j]):]
			if rest != emptyString {
				continue
			}
			runes := []rune(input)
			parts := make([]string, emptyCount, j-i+singleItem)
			for _, piece := range words[i : j+indexStep] {
				size := utf8.RuneCountInString(piece)
				parts = append(parts, string(runes[:size]))
				runes = runes[size:]
			}
			suggestion := strings.Join(parts, searchSpace)
			if !network.ValidSearchTerm(suggestion) {
				continue
			}
			if previous != emptyString && previous != suggestion {
				return emptyString, false
			}
			previous = suggestion
		}
	}
	return previous, true
}

// Match recomputes local badges on the latest pages without altering cached
// online rows, preserving the service order after duplicate IDs are removed.
func (local LocalProjects) Match(input SearchInput, pages []github.SearchPage, expanded bool) SearchMatches {
	var out SearchMatches
	if input.Kind != SearchKeyword {
		return out
	}
	q := newProjectName(input.Original)
	words := strings.Fields(q.split)
	suggest := !input.Literal && input.Original == input.Term && q.original == q.compact
	if !input.Literal && input.Original != input.Term {
		out.Suggestion = input.Original
	}
	seen := make(map[int64]bool)
	var online []Project
	for _, page := range pages {
		for _, r := range page.Items {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			p := Project{SearchResult: r, Online: true}
			if idx, ok := local.byID[r.ID]; ok {
				localItem := local.rows[idx].item
				p.EntryID, p.Name = localItem.EntryID, localItem.Name
				p.Owned, p.Market, p.Platforms = localItem.Owned, localItem.Market, localItem.Platforms
				if p.Description == emptyString {
					p.Description = localItem.Description
				}
				if p.Language == emptyString {
					p.Language = localItem.Language
				}
				if p.Stars < emptyCount {
					p.Stars = localItem.Stars
				}
			}
			online = append(online, p)
		}
	}
	var groups [rankMissing][]Project
	for i := range local.rows {
		row := &local.rows[i]
		if suggest {
			for _, name := range row.names {
				out.Suggestion, suggest = name.suggest(input.Original, q.original, out.Suggestion)
				if !suggest {
					break
				}
			}
		}
		if seen[row.item.ID] {
			continue
		}
		rank := row.rank(q, words)
		if rank == rankMissing {
			continue
		}
		if expanded || len(groups[rank]) < SearchDisplaySize {
			groups[rank] = append(groups[rank], row.item)
		} else {
			out.MoreLocal = true
		}
	}
	shown := emptyCount
	for rank, rows := range groups {
		if projectRank(rank) == rankPrefix {
			out.Items = append(out.Items, online...)
		}
		if !expanded && shown+len(rows) > SearchDisplaySize {
			out.MoreLocal = true
			rows = rows[:SearchDisplaySize-shown]
		}
		out.Items = append(out.Items, rows...)
		shown += len(rows)
	}
	return out
}
