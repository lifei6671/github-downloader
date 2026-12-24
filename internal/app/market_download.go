package app

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketProvider       = "catalog_snapshot"
	marketUploaded       = "uploaded"
	marketPathSeparators = "/\\"
)

func (p CatalogPlan) MarketSnapshot() bool { return p.Provider == marketProvider }

func (a *App) checkMarketIdentity(ctx context.Context, row store.CatalogPackage, p catalog.Package) error {
	if row.VerifiedRepo == store.CatalogIdentityConflict {
		return github.ErrSubscriptionIdentity
	}
	repo := p.Repository.Owner + slash + p.Repository.Name
	id := p.Repository.NumericID()
	current, path, problem, err := a.Store.MarketIdentity(ctx, repo, id, library.IdentityChanged)
	if err != nil {
		return err
	}
	if current != unsetID && (current != id || !strings.EqualFold(repo, path) || problem == library.IdentityChanged) {
		return github.ErrSubscriptionIdentity
	}
	return a.GitHub.CheckRepositoryIdentity(ctx, p.Repository.Owner, p.Repository.Name, id)
}

// Called under catalog.mu. Only the pinned project catalog can substitute
// its published observation for an interactive repository lookup.
func (a *App) marketItem(ctx context.Context, c CatalogChoice) (store.CatalogSource, CatalogItem, error) {
	s, row, p, err := a.catalogTarget(ctx, c)
	if err != nil {
		return s, CatalogItem{}, err
	}
	if a.catalog.closed || !s.IsMarket() || s.Name != github.ProjectCatalog {
		return s, CatalogItem{}, store.ErrCatalogStale
	}
	if err := a.checkMarketIdentity(ctx, row, p); err != nil {
		return s, CatalogItem{}, err
	}
	item, err := decodeCatalogItem(row)
	if err != nil || item.Display.Hash() != row.DisplayHash {
		return s, CatalogItem{}, ErrCatalogRevision
	}
	record := a.marketRecord(s, p.ID)
	item.Market, item.assetConflict = record.info, record.assetConflict
	return s, item, nil
}

// Caller holds catalog.mu. Records are immutable and validated against the
// catalog at this commit by marketArtwork.
func (a *App) marketRecord(s store.CatalogSource, id string) marketRecord {
	if s.IsMarket() && s.Name == github.ProjectCatalog && a.catalog.marketCommit == s.Commit {
		return a.catalog.market[id]
	}
	return marketRecord{}
}

type marketAssetChecksums map[string]catalog.Asset

func marketChecksums(info catalog.MarketApp, repo catalog.Repository, r github.Release) marketAssetChecksums {
	h := info.Release
	if h == nil || info.Repository != repo || h.ID != strconv.FormatInt(r.ID, catalogBase) ||
		h.Tag != r.Tag || h.Prerelease != r.Prerelease {
		return nil
	}
	files := make(marketAssetChecksums, len(info.Assets))
	for _, f := range info.Assets {
		if f.SHA != emptyString {
			files[f.ID] = f
		}
	}
	return files
}

// A matching snapshot can supply a missing expectation, never an official digest.
func (files marketAssetChecksums) expected(id, name string, size int64, official, locked string) (string, error) {
	f, ok := files[id]
	if !ok || f.Name != name || f.Size != size {
		return locked, nil
	}
	if official != emptyString && !strings.EqualFold(official, f.SHA) ||
		locked != emptyString && !strings.EqualFold(locked, f.SHA) {
		return emptyString, catalog.ErrChanged
	}
	if official == emptyString && locked == emptyString {
		return f.SHA, nil
	}
	return locked, nil
}

func (a *App) AddMarketApp(ctx context.Context, c CatalogChoice) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	_, item, err := a.marketItem(ctx, c)
	if err != nil {
		return err
	}
	p, info := item.Package, item.Market
	stamp := item.Display.Observed
	if info.Checked != emptyString {
		stamp = info.Checked
	}
	checked, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return err
	}
	id := p.Repository.NumericID()
	cached, err := a.repositoryCache(ctx, []int64{id})
	if err != nil {
		return err
	}
	meta := cached[id].Metadata
	name := p.Repository.Owner + slash + p.Repository.Name
	if meta.ID == unsetID {
		meta = github.Repository{ID: id, FullName: name, Description: p.Description, FetchedAt: checked}
	} else if meta.FullName != name {
		// Public fields follow the repository ID. Validators belong to the old URL.
		meta.FullName = name
		meta.ETag, meta.LastModified = emptyString, emptyString
	}
	meta = MarketMetadata(meta, info, checked)
	entry := store.StarEntry{ID: id, Repo: name, Metadata: meta, Fetched: meta.FetchedAt}
	result, err := a.Store.ImportMarket(ctx, entry)
	if err != nil {
		return err
	}
	if result.Conflicts > emptyCount {
		return github.ErrSubscriptionIdentity
	}
	if result.Skipped > emptyCount {
		return library.ErrAlreadyAdded
	}
	a.Library.Notify()
	return nil
}

// MarketMetadata combines display fields without advancing the freshness of
// the GitHub API cache. A missing field is not a zero star count.
func MarketMetadata(meta github.Repository, info catalog.MarketApp, checked time.Time) github.Repository {
	newer := !meta.FetchedAt.After(checked)
	if info.Stars != nil && (meta.Stars == nil || newer) {
		meta.Stars = info.Stars
	}
	if info.Language != emptyString && (meta.Language == emptyString || newer) {
		meta.Language = info.Language
	}
	return meta
}

// MarketAssets returns the complete snapshot candidates when available. The
// optional sidecar may omit a long list, but a pinned release still has its
// full allowlist. Never substitute locks for a conflicting sidecar or a missing release.
func (i *CatalogItem) MarketAssets() []catalog.Asset {
	if i.assetConflict {
		return nil
	}
	if len(i.Market.Assets) == emptyCount && i.Display.Release != nil && i.Package.Policy.Mode == catalog.Pinned {
		return i.Package.Policy.Locked
	}
	return i.Market.Assets
}

func marketReleaseKey(policy catalog.Policy, c CatalogChoice) (string, bool) {
	if c.History != unsetID {
		return c.HistoryTag, false
	}
	if policy.Mode == catalog.Pinned {
		return policy.Tag, false
	}
	return emptyString, policy.Channel == catalog.Mixed
}

// Opening a market item never requires an initial upstream lookup. A prior
// official result takes precedence over the catalog's offline snapshot.
func (a *App) PreviewMarketDownload(ctx context.Context, c CatalogChoice) (CatalogPlan, error) {
	plan, err := a.localMarketDownload(ctx, c, false)
	if err != nil || plan.ReleaseID != unsetID {
		return plan, err
	}
	return a.PreviewCatalogDownload(ctx, c)
}

// A zero plan without an error requests an upstream check. Following a
// transient failure, read only local data and retain the original check time.
func (a *App) localMarketDownload(ctx context.Context, c CatalogChoice, allowExpired bool) (CatalogPlan, error) {
	a.catalog.mu.Lock()
	s, item, err := a.marketItem(ctx, c)
	a.catalog.mu.Unlock()
	if err != nil {
		return CatalogPlan{}, err
	}
	p := item.Package
	if c.History != unsetID && (p.Policy.Mode == catalog.Pinned || c.HistoryTag == emptyString) {
		return CatalogPlan{}, catalog.ErrChanged
	}
	repo := p.Repository
	tag, mixed := marketReleaseKey(p.Policy, c)
	if r, ok := a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag, mixed); ok {
		if !allowExpired && !a.GitHub.PreviewFresh(ctx, repo.Owner, repo.Name, r.FetchedAt) {
			return CatalogPlan{}, nil
		}
		if c.History != unsetID && r.ID != c.History || validatedMarketAssets(r) == nil {
			return CatalogPlan{}, catalog.ErrChanged
		}
		return a.officialCatalogPlan(s, p, c, r)
	}
	if err := ctx.Err(); err != nil {
		return CatalogPlan{}, err
	}
	if c.History != unsetID {
		return CatalogPlan{}, nil
	}
	plan, err := marketSnapshotPlan(s, item, c)
	if err != nil {
		return CatalogPlan{}, err
	}
	if err := a.checkMarketRelease(ctx, plan, p.Policy); err != nil {
		return CatalogPlan{}, err
	}
	return plan, nil
}

func (a *App) checkMarketRelease(ctx context.Context, plan CatalogPlan, policy catalog.Policy) error {
	tag, mixed := marketReleaseKey(policy, plan.Choice)
	r := github.Release{Owner: plan.Owner, Repo: plan.Repo, RepositoryID: plan.RepoID, Tag: plan.Tag, FetchedAt: plan.observed}
	return a.GitHub.CheckRepositoryRelease(ctx, r, tag, mixed)
}

// CheckMarketResume rechecks the open dialog against local data without
// changing the saved task or relying on an earlier UI snapshot.
func (a *App) CheckMarketResume(ctx context.Context, plan CatalogPlan, assetID int64, taskID string) error {
	if !plan.market || plan.fingerprint() != plan.seal {
		return catalog.ErrChanged
	}
	items, err := plan.selections([]int64{assetID})
	if err != nil {
		return err
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if err := a.validateCatalogSelection(ctx, plan, items); err != nil {
		return err
	}
	for _, task := range a.Downloads.Tasks() {
		if task.ID == taskID && (task.State == downloader.StatePaused || task.State == downloader.StateFailed) &&
			items[firstIndex].MatchesPending(task) {
			return nil
		}
	}
	return downloader.ErrAssetChanged
}

// An open plan can outlive a refresh in search, the library or the market.
// Look up the selected tag across both heads without requiring a network read.
func (a *App) checkMarketSelection(ctx context.Context, plan CatalogPlan, items []downloader.Selection) error {
	r, ok := a.GitHub.CachedRepositoryRelease(ctx, plan.Owner, plan.Repo, plan.RepoID, plan.Tag, false)
	if !ok || r.FetchedAt.Before(plan.observed) {
		return ctx.Err()
	}
	if r.ID != plan.ReleaseID || r.Prerelease != plan.Prerelease {
		return catalog.ErrChanged
	}
	byID := validatedMarketAssets(r)
	for i := range items {
		item := &items[i]
		asset := byID[item.Resource.AssetID]
		if asset == nil || asset.Name != item.Name {
			return catalog.ErrChanged
		}
		current := ReleaseResource(plan.RepoID, r, *asset)
		if !item.Resource.SameAsset(current) ||
			item.ExpectedSHA256 != emptyString && current.SHA256 != emptyString && !strings.EqualFold(item.ExpectedSHA256, current.SHA256) {
			return catalog.ErrChanged
		}
		// Only the locally verified GitHub response can supply official provenance.
		if current.SHA256 != emptyString && item.Resource.SHA256 == emptyString {
			item.Resource = current
		}
	}
	return nil
}

// Other entry points may have cached an embedded Release response. Apply
// the same file identity checks as the market's paginated asset scan.
func validatedMarketAssets(r github.Release) map[int64]*github.Asset {
	if r.PublishedAt.IsZero() {
		return nil
	}
	byID := make(map[int64]*github.Asset, len(r.Assets))
	for i := range r.Assets {
		file := &r.Assets[i]
		if file.ID <= unsetID || byID[file.ID] != nil || file.State != marketUploaded ||
			strings.TrimSpace(file.Name) == emptyString || strings.ContainsAny(file.Name, marketPathSeparators) {
			return nil
		}
		u, err := url.Parse(file.URL)
		if err != nil || !strings.HasSuffix(u.Path, slash+file.Name) {
			return nil
		}
		byID[file.ID] = file
	}
	return byID
}

func marketSnapshotPlan(s store.CatalogSource, item CatalogItem, c CatalogChoice) (CatalogPlan, error) {
	p, h := item.Package, item.Display.Release
	if item.assetConflict {
		return CatalogPlan{}, catalog.ErrChanged
	}
	if h == nil {
		return CatalogPlan{}, github.ErrReleaseWithdrawn
	}
	id, err := strconv.ParseInt(h.ID, catalogBase, catalogBits)
	if err != nil {
		return CatalogPlan{}, err
	}
	published, err := time.Parse(time.RFC3339, h.Published)
	if err != nil {
		return CatalogPlan{}, err
	}
	r := github.Release{ID: id, Tag: h.Tag, Owner: p.Repository.Owner, Repo: p.Repository.Name, Prerelease: h.Prerelease, Provider: marketProvider, PublishedAt: published}
	r.FetchedAt, err = time.Parse(time.RFC3339, item.Display.Observed)
	if err != nil {
		return CatalogPlan{}, err
	}
	entries := item.MarketAssets()
	if len(entries) == emptyCount {
		// Older catalogs provide bounded samples rather than the complete release.
		seen := map[string]bool{}
		for _, profile := range item.Display.Profiles {
			for _, sample := range profile.Assets {
				if !seen[sample.ID] {
					seen[sample.ID] = true
					entries = append(entries, catalog.Asset{ID: sample.ID, Name: sample.Name, Size: sample.Size})
				}
			}
		}
	}
	for _, asset := range entries {
		n, e := strconv.ParseInt(asset.ID, catalogBase, catalogBits)
		if e != nil {
			return CatalogPlan{}, e
		}
		r.Assets = append(r.Assets, github.Asset{ID: n, Name: asset.Name, Size: asset.Size})
	}
	r, err = github.CatalogRelease(r)
	if err != nil {
		return CatalogPlan{}, err
	}
	r, err = p.Policy.Restrict(r)
	if err != nil {
		return CatalogPlan{}, err
	}
	return catalogPlan(s, p, c, r, item.Market)
}
