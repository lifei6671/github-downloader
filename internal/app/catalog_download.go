package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
	"slices"
	"strconv"
	"time"
)

const (
	catalogBase    = 10
	catalogBits    = 64
	noCatalogFiles = "select an official asset"
)

var ErrSelectAsset = errors.New(noCatalogFiles)

type CatalogChoice struct {
	SourceID         int64
	PackageID, Hash  string
	Snapshot, Commit string
	Profile          string
	History          int64
}

type CatalogOrigin struct {
	Local                           bool `json:",omitempty"`
	SourceID                        int64
	Source, UUID, Commit, Snapshot  string
	Revision                        int32
	Schema, Match                   int
	PackageID, Hash, Profile, Group string
	Rules                           []string
	Manual                          bool
}
type CatalogFile struct {
	Asset            github.Asset
	Expected         string
	Rules, Conflicts []string
}
type CatalogPlan struct {
	Choice                     CatalogChoice
	Origin                     CatalogOrigin
	RepoID, ReleaseID          int64
	Owner, Repo, Tag, Provider string
	Prerelease                 bool
	PublishedAt                time.Time
	Files                      []CatalogFile
	Result                     catalog.Result
	seal                       string
	market                     bool
	meta                       github.Repository
}

func (a *App) catalogTarget(ctx context.Context, c CatalogChoice) (store.CatalogSource, store.CatalogPackage, catalog.Package, error) {
	s, err := a.Store.CatalogSource(ctx, c.SourceID)
	var row store.CatalogPackage
	var p catalog.Package
	if err != nil {
		return s, row, p, err
	}
	if s.ID != c.SourceID || s.Reason == github.ErrCatalogIdentity.Error() || c.Snapshot != emptyString && (s.Hash != c.Snapshot || s.Commit != c.Commit) {
		return s, row, p, store.ErrCatalogStale
	}
	if s.Reason == catalog.ErrVersion.Error() {
		return s, row, p, catalog.ErrVersion
	}
	if _, err = readSnapshot(s); err != nil {
		return s, row, p, err
	}
	row, err = a.Store.CatalogItem(ctx, c.SourceID, c.PackageID)
	if err != nil {
		return s, row, p, err
	}
	if err = json.Unmarshal(row.Definition, &p); err != nil {
		return s, row, p, err
	}
	if p.ID != c.PackageID || row.Hash != c.Hash || p.Hash() != c.Hash {
		return s, row, p, store.ErrCatalogStale
	}
	return s, row, p, nil
}
func (a *App) catalogUpstream(ctx context.Context, c CatalogChoice) (store.CatalogSource, catalog.Package, *github.SubscriptionSource, github.Repository, error) {
	s, row, p, err := a.catalogTarget(ctx, c)
	if err != nil {
		return s, p, nil, github.Repository{}, err
	}
	repo := p.Repository
	id, err := strconv.ParseInt(repo.ID, catalogBase, catalogBits)
	if err != nil {
		return s, p, nil, github.Repository{}, err
	}
	src, meta, err := a.GitHub.CatalogSource(ctx, repo.Owner, repo.Name, id)
	if err == nil || errors.Is(err, github.ErrSubscriptionIdentity) && s.IsMarket() {
		verified := id
		if err != nil {
			verified = store.CatalogIdentityConflict
		}
		a.catalog.mu.Lock()
		defer a.catalog.mu.Unlock()
		current, readErr := a.Store.CatalogItem(ctx, s.ID, row.ID)
		if readErr != nil {
			return s, p, nil, meta, errors.Join(err, readErr)
		}
		if current.Hash != row.Hash {
			return s, p, nil, meta, errors.Join(err, store.ErrCatalogStale)
		}
		if current.VerifiedRepo != verified {
			if update := a.Store.VerifyCatalogItem(ctx, s.ID, row, verified); update != nil {
				return s, p, nil, meta, errors.Join(err, update)
			}
			a.catalog.changes.Add(singleItem)
		}
		if err == nil && s.IsMarket() {
			if update := a.Store.ResolveRemovedConflict(ctx, id, library.IdentityChanged); update != nil {
				return s, p, nil, meta, update
			}
		}
	}
	return s, p, src, meta, err
}
func (a *App) AddCatalogApp(ctx context.Context, c CatalogChoice, category int64) error {
	_, _, src, meta, err := a.catalogUpstream(ctx, c)
	if err != nil {
		return err
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if !src.Valid() || a.catalog.closed {
		return store.ErrCatalogStale
	}
	if _, _, _, err = a.catalogTarget(ctx, c); err != nil {
		return err
	}
	entry := store.StarEntry{ID: meta.ID, Repo: meta.FullName, Metadata: meta, Fetched: a.catalogNow()}
	result, err := a.Store.ImportBatch(ctx, []store.StarEntry{entry}, category, src.Valid)
	if err != nil {
		return err
	}
	if result.Conflicts > emptyCount {
		return github.ErrSubscriptionIdentity
	}
	a.Library.Notify()
	if result.Skipped > emptyCount {
		return library.ErrAlreadyAdded
	}
	return nil
}

func (a *App) CatalogHistory(ctx context.Context, c CatalogChoice, page int) ([]github.Release, bool, error) {
	_, p, src, _, err := a.catalogUpstream(ctx, c)
	if err != nil {
		return nil, false, err
	}
	if p.Policy.Mode == catalog.Pinned || page < singleItem || page > github.MaxPickerPage {
		return nil, false, catalog.ErrChanged
	}
	rows, more, err := src.ReleasePage(ctx, github.ReleasesPageSize, page)
	if err != nil {
		return nil, false, err
	}
	return slices.DeleteFunc(rows, func(r github.Release) bool { return r.Draft || r.Prerelease && p.Policy.Channel != catalog.Mixed }), more && page < github.MaxPickerPage, nil
}

func (p CatalogPlan) Repository() github.Repository { return p.meta }

func (p CatalogPlan) fingerprint() string {
	raw, _ := json.Marshal(p)
	return catalog.Digest(raw)
}
func (a *App) PreviewCatalogDownload(ctx context.Context, c CatalogChoice) (CatalogPlan, error) {
	s, p, src, meta, err := a.catalogUpstream(ctx, c)
	if err != nil {
		return CatalogPlan{}, err
	}
	r, err := catalog.OfficialRelease(ctx, src, p.Policy, c.History)
	if err != nil {
		return CatalogPlan{}, err
	}
	if r.ID == unsetID {
		return CatalogPlan{}, github.ErrReleaseWithdrawn
	}
	r, err = p.Policy.Restrict(r)
	if err != nil {
		return CatalogPlan{}, err
	}
	if !src.Valid() {
		return CatalogPlan{}, github.ErrSubscriptionIdentity
	}
	plan, err := catalogPlan(s, p, c, meta.ID, r)
	plan.meta = meta
	return plan, err
}
func catalogPlan(s store.CatalogSource, p catalog.Package, c CatalogChoice, repoID int64, r github.Release) (CatalogPlan, error) {
	origin := CatalogOrigin{Local: s.Local, SourceID: s.ID, Source: s.Name, UUID: s.UUID, Commit: s.Commit, Snapshot: s.Hash, Revision: s.Revision, Schema: s.Schema, Match: s.Match, PackageID: p.ID, Hash: c.Hash, Profile: c.Profile}
	plan := CatalogPlan{market: s.IsMarket() && s.Name == github.ProjectCatalog, Origin: origin, Choice: c, RepoID: repoID, ReleaseID: r.ID, Owner: r.Owner, Repo: r.Repo, Tag: r.Tag, Provider: r.Provider, Prerelease: r.Prerelease, PublishedAt: r.PublishedAt}
	locks := map[string]string{}
	for _, lock := range p.Policy.Locked {
		locks[lock.ID] = lock.SHA
	}
	indices := map[int64]int{}
	for _, file := range r.Assets {
		indices[file.ID] = len(plan.Files)
		plan.Files = append(plan.Files, CatalogFile{Asset: file, Expected: locks[strconv.FormatInt(file.ID, catalogBase)]})
	}
	if c.Profile != emptyString {
		i := slices.IndexFunc(p.Profiles, func(v catalog.Profile) bool { return v.ID == c.Profile })
		if i < emptyCount {
			return CatalogPlan{}, catalog.ErrChanged
		}
		profile := p.Profiles[i]
		group, rules := profile.SelectGroup(r.Tag, r.Prerelease)
		result, preview, err := catalog.MatchProfile(profile.ID, group, rules, r, true)
		if err != nil {
			return CatalogPlan{}, err
		}
		plan.Origin.Group, plan.Result = group, result
		for _, candidate := range preview.Matches {
			f := &plan.Files[indices[candidate.Asset.ID]]
			f.Rules, f.Conflicts = candidate.Rules, candidate.Conflicts
		}
	}
	plan.seal = plan.fingerprint()
	return plan, nil
}

func (a *App) EnqueueCatalog(ctx context.Context, p CatalogPlan, ids []int64, dir string) (downloader.BatchResult, error) {
	var result downloader.BatchResult
	if len(ids) == emptyCount {
		return result, ErrSelectAsset
	}
	if p.fingerprint() != p.seal {
		return result, catalog.ErrChanged
	}
	ids = slices.Clone(ids)
	current := p
	if !p.market {
		var err error
		current, err = a.PreviewCatalogDownload(ctx, p.Choice)
		if err != nil {
			return result, err
		}
		// Display-only revisions never change the provenance of an open preview.
		if p.Origin.UUID != current.Origin.UUID || p.Origin.Schema != current.Origin.Schema || p.Origin.Match != current.Origin.Match {
			return result, store.ErrCatalogStale
		}
		current.Origin = p.Origin
		if current.fingerprint() != p.seal {
			return result, catalog.ErrChanged
		}
	}
	chosen := map[int64]bool{}
	for _, id := range ids {
		chosen[id] = true
	}
	r := github.Release{ID: p.ReleaseID, Tag: p.Tag, Owner: p.Owner, Repo: p.Repo, Provider: p.Provider, Prerelease: p.Prerelease}
	var items []downloader.Selection
	for _, file := range current.Files {
		if !chosen[file.Asset.ID] {
			continue
		}
		delete(chosen, file.Asset.ID)
		origin := p.Origin
		origin.Rules = file.Rules
		origin.Manual = len(file.Rules) == emptyCount
		data, err := json.Marshal(origin)
		if err != nil {
			return result, err
		}
		items = append(items, downloader.Selection{Resource: ReleaseResource(p.RepoID, r, file.Asset), Name: file.Asset.Name, ExpectedSHA256: file.Expected, CatalogOrigin: string(data)})
	}
	if len(chosen) != emptyCount {
		return result, ErrSelectAsset
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if a.catalog.closed {
		return result, store.ErrCatalogStale
	}
	s, row, pkg, err := a.catalogTarget(ctx, p.Choice)
	if err != nil {
		return result, err
	}
	if p.market &&
		(!s.IsMarket() || s.Name != p.Origin.Source || s.Hash != p.Origin.Snapshot || s.Commit != p.Origin.Commit) {
		return result, store.ErrCatalogStale
	}
	if p.market {
		if err := a.checkMarketIdentity(ctx, row, pkg); err != nil {
			return result, err
		}
		// The optional file list may have arrived since the preview opened.
		if p.Provider == marketProvider && a.catalog.marketCommit == s.Commit && a.catalog.market[pkg.ID].assetConflict {
			return result, catalog.ErrChanged
		}
	}
	return a.Downloads.EnqueueBatch(ctx, dir, items)
}
