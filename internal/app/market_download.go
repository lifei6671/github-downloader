package app

import (
	"context"
	"errors"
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
	MarketSnapshotProvider = "catalog_snapshot"
	marketUploaded         = "uploaded"
	marketPathSeparators   = "/\\"
)

func (p CatalogPlan) MarketSnapshot() bool { return p.Provider == MarketSnapshotProvider }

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
func (a *App) marketItem(ctx context.Context, c CatalogChoice) (selectedCatalog, CatalogItem, error) {
	selected, row, p, err := a.catalogTarget(ctx, c)
	s := selected.binding
	if err != nil {
		return selected, CatalogItem{}, err
	}
	if a.catalog.closed || !s.IsMarket() || s.Name != github.ProjectCatalog {
		return selected, CatalogItem{}, store.ErrCatalogStale
	}
	if err := a.checkMarketIdentity(ctx, row, p); err != nil {
		return selected, CatalogItem{}, err
	}
	item, err := decodeCatalogItem(row)
	if err != nil || item.Display.Hash() != row.DisplayHash {
		return selected, CatalogItem{}, ErrCatalogRevision
	}
	record := a.marketRecord(s, p.ID)
	item.Market, item.assetConflict = record.info, record.assetConflict
	return selected, item, nil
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
	return a.addMarketAppLocked(ctx, c)
}

func (a *App) addMarketAppLocked(ctx context.Context, c CatalogChoice) error {
	selected, item, err := a.marketItem(ctx, c)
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
	meta = marketMetadata(meta, info, checked)
	entry := store.StarEntry{ID: id, Repo: name, Metadata: meta, Fetched: meta.FetchedAt}
	category := selected.bookmarkCategory(p.Category, a.Preferences().Language)
	result, err := a.Store.ImportMarket(ctx, entry, category)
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

func (i *CatalogItem) MarketChecked() time.Time {
	stamp := i.Market.Checked
	if stamp == emptyString {
		stamp = i.Display.Observed
	}
	checked, _ := time.Parse(time.RFC3339, stamp)
	return checked
}

// The catalog supplies the localized product copy. Keep repository data
// intact when the publisher omits a field.
func (i *CatalogItem) SharedCard(c library.Card) library.Card {
	c.DisplayName = i.Package.Name
	c.Metadata = marketMetadata(c.Metadata, i.Market, i.MarketChecked())
	if i.Package.Description != emptyString {
		c.Metadata.Description = i.Package.Description
	}
	return c
}

// marketMetadata combines display fields without advancing the freshness of
// the GitHub API cache. A missing field is not a zero star count.
func marketMetadata(meta github.Repository, info catalog.MarketApp, checked time.Time) github.Repository {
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

// Use a verified release or the offline snapshot first. A cache miss requests
// one official lookup, shared by the details and quick download dialogs.
func (a *App) PreviewMarketDownload(ctx context.Context, c CatalogChoice) (CatalogPlan, error) {
	plan, err := a.localMarketDownload(ctx, c, false)
	if err != nil || plan.ReleaseID != unsetID {
		return plan, err
	}
	return a.PreviewCatalogDownload(ctx, c)
}

// EnqueueRelease keeps the library's direct download action. A catalog release
// must still match the displayed revision, selected files and current repository.
func (a *App) EnqueueRelease(ctx context.Context, dir string, items []downloader.Selection, view *CatalogView) (downloader.BatchResult, error) {
	if len(items) == emptyCount || items[firstIndex].Resource.DigestSource != MarketSnapshotProvider {
		return a.Downloads.EnqueueBatch(ctx, dir, items)
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	checked, err := a.librarySnapshotSelections(ctx, view, items)
	if err != nil {
		return downloader.BatchResult{Failed: items}, err
	}
	result, err := a.Downloads.EnqueueBatch(ctx, dir, checked)
	if len(result.Failed) != emptyCount {
		// Validation may have upgraded an attachment to an official digest.
		// Retry the original snapshot picks, even if validation reordered them.
		// Generated archives pass through unchanged and share the zero ID.
		original := make(map[int64]int, len(items))
		for i, pick := range items {
			if pick.Resource.AssetID != unsetID {
				original[pick.Resource.AssetID] = i
			}
		}
		for i, failed := range result.Failed {
			if n, ok := original[failed.Resource.AssetID]; ok {
				result.Failed[i] = items[n]
			}
		}
	}
	return result, err
}

// CheckSnapshotResume validates the same selection as a new library download.
func (a *App) CheckSnapshotResume(ctx context.Context, view *CatalogView, pick downloader.Selection, taskID string) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	items, err := a.librarySnapshotSelections(ctx, view, []downloader.Selection{pick})
	if err != nil {
		return err
	}
	return a.checkPendingResume(items[firstIndex], taskID)
}

// Caller holds catalog.mu. Rebuild the plan from the displayed revision.
func (a *App) librarySnapshotSelections(ctx context.Context, view *CatalogView, items []downloader.Selection) ([]downloader.Selection, error) {
	if !view.OfficialMarket() {
		return nil, store.ErrCatalogStale
	}
	repoID := items[firstIndex].Resource.RepositoryID
	var choice CatalogChoice
	for _, item := range view.Items {
		if item.Package.Repository.NumericID() == repoID {
			s := view.Binding
			choice = CatalogChoice{SourceID: s.ID, Snapshot: s.Hash, Commit: s.Commit, PackageID: item.Package.ID, Hash: item.Package.Hash()}
			break
		}
	}
	if choice.PackageID == emptyString {
		return nil, store.ErrCatalogStale
	}
	selected, item, err := a.marketItem(ctx, choice)
	s := selected.binding
	if err != nil {
		return nil, err
	}
	plan, err := marketSnapshotPlan(s, item, choice)
	if err != nil {
		return nil, err
	}
	files := make(map[int64]github.Asset, len(plan.Files))
	for _, f := range plan.Files {
		files[f.Asset.ID] = f.Asset
	}
	var ids []int64
	var archives []downloader.Selection
	for _, pick := range items {
		r := pick.Resource
		if r.RepositoryID != plan.RepoID || r.ReleaseID != plan.ReleaseID || r.Tag != plan.Tag || r.Prerelease != plan.Prerelease {
			return nil, catalog.ErrChanged
		}
		// The standard release list also offers GitHub's generated source archives.
		if r.AssetID == unsetID {
			archives = append(archives, pick)
			continue
		}
		file, ok := files[r.AssetID]
		if !ok || pick.Name != file.Name || r.URL != file.URL || r.Size != file.Size {
			return nil, catalog.ErrChanged
		}
		ids = append(ids, r.AssetID)
	}
	checked, err := a.validatedCatalogSelections(ctx, plan, ids)
	if err != nil {
		return nil, err
	}
	return append(checked, archives...), nil
}

// A zero plan without an error requests an upstream check. Following a
// transient failure, read only local data and retain the original check time.
func (a *App) localMarketDownload(ctx context.Context, c CatalogChoice, allowExpired bool) (CatalogPlan, error) {
	a.catalog.mu.Lock()
	selected, item, err := a.marketItem(ctx, c)
	s := selected.binding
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
	if err == nil {
		err = a.checkMarketRelease(ctx, plan, p.Policy)
	}
	// A catalog observation may lack the entire release or all its files.
	// Only the initial preview can go online, never a fallback after failure.
	if !allowExpired && (errors.Is(err, github.ErrReleaseWithdrawn) || err == nil && len(plan.Files) == emptyCount) {
		if !a.GitHub.RecentlyMissingRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag, mixed) {
			return CatalogPlan{}, nil
		}
	}
	if err != nil {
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
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	items, err := a.validatedCatalogSelections(ctx, plan, []int64{assetID})
	if err != nil {
		return err
	}
	return a.checkPendingResume(items[firstIndex], taskID)
}

func (a *App) checkPendingResume(item downloader.Selection, taskID string) error {
	for _, task := range a.Downloads.Tasks() {
		if task.ID == taskID && (task.State == downloader.StatePaused || task.State == downloader.StateFailed) &&
			item.MatchesPending(task) {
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

// Use the same policy and attachment set for library display and download planning.
func marketSnapshotRelease(item CatalogItem) (github.Release, error) {
	p, h := item.Package, item.Display.Release
	if item.assetConflict {
		return github.Release{}, catalog.ErrChanged
	}
	if h == nil {
		return github.Release{}, github.ErrReleaseWithdrawn
	}
	id, err := strconv.ParseInt(h.ID, catalogBase, catalogBits)
	if err != nil {
		return github.Release{}, err
	}
	published, err := time.Parse(time.RFC3339, h.Published)
	if err != nil {
		return github.Release{}, err
	}
	r := github.Release{ID: id, Tag: h.Tag, Owner: p.Repository.Owner, Repo: p.Repository.Name, Prerelease: h.Prerelease, Provider: MarketSnapshotProvider, PublishedAt: published}
	r.FetchedAt, err = time.Parse(time.RFC3339, item.Display.Observed)
	if err != nil {
		return github.Release{}, err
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
			return github.Release{}, e
		}
		r.Assets = append(r.Assets, github.Asset{ID: n, Name: asset.Name, Size: asset.Size, CatalogSHA256: asset.SHA})
	}
	r, err = github.CatalogRelease(r)
	if err != nil {
		return github.Release{}, err
	}
	return p.Policy.Restrict(r)
}

func marketSnapshotPlan(s store.CatalogSource, item CatalogItem, c CatalogChoice) (CatalogPlan, error) {
	p := item.Package
	r, err := marketSnapshotRelease(item)
	if err != nil {
		return CatalogPlan{}, err
	}
	return catalogPlan(s, p, c, r, item.Market)
}

// MatchesCard excludes provisional entries and stale paths after a repository move.
func (i *CatalogItem) MatchesCard(c library.Card) bool {
	p := i.Package.Repository
	return !i.identityConflict && c.Problem != library.IdentityChanged && c.RepositoryID > unsetID &&
		c.RepositoryID == p.NumericID() && strings.EqualFold(c.Repo, p.Owner+slash+p.Name)
}

func (i *CatalogItem) MatchesTracking(mixed bool) bool {
	p := i.Package.Policy
	return p.Mode == catalog.Latest && (p.Channel == catalog.Mixed) == mixed
}

// Check every displayed attachment, including the bounded samples in older
// catalogs. Keep any official digest upgrades local to this comparison.
func (a *App) checkSnapshotAssets(ctx context.Context, r github.Release) error {
	plan := CatalogPlan{Owner: r.Owner, Repo: r.Repo, RepoID: r.RepositoryID,
		Tag: r.Tag, ReleaseID: r.ID, Prerelease: r.Prerelease, observed: r.FetchedAt}
	items := make([]downloader.Selection, len(r.Assets))
	for n, file := range r.Assets {
		items[n] = downloader.Selection{Resource: ReleaseResource(r.RepositoryID, r, file),
			Name: file.Name, ExpectedSHA256: file.CatalogSHA256}
	}
	return a.checkMarketSelection(ctx, plan, items)
}

// ShareMarketSnapshots runs on the library observer, never the scheduler. It
// reads local cache and revocations without fetching or writing a GitHub release.
func (a *App) ShareMarketSnapshots(ctx context.Context, view *CatalogView, cards []library.Card, mixed bool) error {
	if !view.OfficialMarket() || view.Binding.Reason == github.ErrCatalogIdentity.Error() || view.Binding.Reason == catalog.ErrVersion.Error() {
		return nil
	}
	byID := make(map[int64]*library.Card, len(cards))
	for n := range cards {
		c := &cards[n]
		if c.Latest.Tag == emptyString && c.Candidate == emptyString && !c.SharedPath {
			byID[c.RepositoryID] = c
		}
	}
	for n := range view.Items {
		i := &view.Items[n]
		c := byID[i.Package.Repository.NumericID()]
		if c == nil || !i.MatchesCard(*c) || !i.MatchesTracking(mixed) || i.Display.Release == nil {
			continue
		}
		r, err := marketSnapshotRelease(*i)
		if err != nil {
			continue
		}
		r.RepositoryID = c.RepositoryID
		err = a.GitHub.CheckRepositoryIdentity(ctx, r.Owner, r.Repo, r.RepositoryID)
		if err == nil {
			err = a.GitHub.CheckRepositoryRelease(ctx, r, emptyString, mixed)
		}
		if err == nil {
			err = a.checkSnapshotAssets(ctx, r)
		}
		if errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrReleaseWithdrawn) || errors.Is(err, catalog.ErrChanged) {
			continue
		}
		if err != nil {
			return err
		}
		c.Snapshot = &r
		if len(c.History) != emptyCount {
			comparison := r
			if len(i.MarketAssets()) == emptyCount {
				// A sample cannot prove that a previously downloaded asset was removed.
				comparison.Assets = nil
			}
			policy := library.Schedule{IncludePrereleases: mixed}
			c.State = policy.Version(comparison, c.History)
		}
	}
	return nil
}
