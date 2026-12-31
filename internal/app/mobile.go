package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	mobileFirstPage      = 1
	mobileAssetPages     = 12
	mobileMenuPages      = 2
	mobileDownloadPath   = "/releases/download/"
	mobileMetadataPrefix = "mobile-public-repository/"
)

// MobilePreview carries the evidence used to render and admit a single choice.
type MobilePreview struct {
	Repository github.Repository
	Release    github.Release
	Versions   []github.Release
	Complete   bool
	Stale      bool
	More       bool
	plan       *CatalogPlan
	tag        string
	confirmed  bool
}

// AndroidAPKCount counts distinct standalone APKs matched by Android profiles.
// The same file can match more than one profile.
// Unscoped release files may include Alpine or OpenWrt packages with the same suffix.
func (i *CatalogItem) AndroidAPKCount() int {
	if i.assetConflict || i.identityConflict || i.Display.Status != catalog.Ready || i.Display.Release == nil {
		return emptyCount
	}
	files := make(map[string]struct{})
	for _, profile := range i.Package.Profiles {
		if profile.OS != catalog.Android {
			continue
		}
		for _, result := range i.Display.Profiles {
			if result.ID != profile.ID || result.Status != catalog.Matched {
				continue
			}
			for _, file := range result.Assets {
				if assetmatch.StandaloneAPK(github.Asset{Name: file.Name}, i.Package.Repository.Name, i.Display.Release.Tag) {
					files[file.Name] = struct{}{}
				}
			}
		}
	}
	return len(files)
}

// MobileUpdatePreview opens the checked APK, never the store's display snapshot.
// Only an explicit refresh or a missing/changed target needs a network lookup.
func (a *App) MobileUpdatePreview(ctx context.Context, e MobileEntry, choice *CatalogChoice, refresh bool) (MobilePreview, error) {
	if choice != nil && e.Tag != e.Latest {
		c := *choice
		c.History, c.HistoryTag = e.ReleaseID, e.Tag
		choice = &c
	}
	if !refresh {
		if cached, ok := a.cachedMobileUpdate(ctx, e, choice, false); ok {
			return cached, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return MobilePreview{}, err
	}
	var v MobilePreview
	var err error
	if choice != nil {
		v, err = a.MobileMarketPreview(ctx, *choice, true)
	} else {
		owner, repo, _ := strings.Cut(e.Repo, slash)
		v, err = a.MobileRepository(ctx, github.Query{Owner: owner, Repo: repo, Tag: e.Tag}, e.RepositoryID, true)
	}
	// A checked tag can exist without a matching cached head. Never
	// substitute the store snapshot or another release for the update.
	if github.CanReuseRelease(ctx, err) || v.Stale && !e.matchesUpdate(v.Release) {
		if cached, ok := a.cachedMobileUpdate(ctx, e, choice, true); ok {
			return cached, nil
		}
	}
	if err != nil {
		return MobilePreview{}, err
	}
	if !v.Complete {
		return MobilePreview{}, ErrSelectAsset
	}
	if !e.matchesUpdate(v.Release) {
		return MobilePreview{}, downloader.ErrAssetChanged
	}
	return v, nil
}

func (e MobileEntry) matchesUpdate(r github.Release) bool {
	if r.RepositoryID != e.RepositoryID || r.ID != e.ReleaseID || r.Tag != e.Tag || r.Draft || r.Prerelease && !e.Target.Mixed {
		return false
	}
	return slices.ContainsFunc(r.Assets, func(f github.Asset) bool {
		return f.ID == e.AssetID && assetmatch.AndroidCandidate(f, r.Repo, r.Tag, e.Target.ABIs, e.Target.API).Rank >= firstIndex
	})
}

// Library checks publish by exact tag. Reading that key also considers both
// verified heads without promoting the tag to latest or extending its lifetime.
func (a *App) cachedMobileUpdate(ctx context.Context, e MobileEntry, choice *CatalogChoice, stale bool) (MobilePreview, bool) {
	owner, repo, _ := strings.Cut(e.Repo, slash)
	r, ok := a.GitHub.CachedRepositoryRelease(ctx, owner, repo, e.RepositoryID, e.Tag, false)
	if !ok || !r.AssetsScanned || !stale && !a.GitHub.MobilePreviewFresh(ctx, owner, repo, r.FetchedAt) || validatedMarketAssets(r) == nil {
		return MobilePreview{}, false
	}
	r.Fallback = stale
	v := MobilePreview{Release: r, Complete: true, Stale: r.Fallback, tag: e.Tag}
	if choice != nil {
		a.catalog.mu.Lock()
		selected, item, err := a.marketItem(ctx, *choice)
		a.catalog.mu.Unlock()
		pkg := item.Package
		if err != nil || pkg.Repository.NumericID() != e.RepositoryID || choice.History != unsetID && pkg.Policy.Mode == catalog.Pinned {
			return MobilePreview{}, false
		}
		plan, err := a.officialCatalogPlan(selected, pkg, *choice, r)
		if err != nil || a.checkMarketRelease(ctx, plan, pkg.Policy) != nil {
			return MobilePreview{}, false
		}
		v.plan = &plan
		// A locked catalog can expose fewer files than the verified release.
		v.Release.Assets = nil
		for _, file := range plan.Files {
			v.Release.Assets = append(v.Release.Assets, file.Asset)
		}
	} else if a.GitHub.CheckRepositoryIdentity(ctx, owner, repo, e.RepositoryID) != nil {
		return MobilePreview{}, false
	}
	if !e.matchesUpdate(v.Release) {
		return MobilePreview{}, false
	}
	var meta github.Repository
	if a.Store.Get(ctx, store.RepositoryMetadataKey(e.ID), &meta) == nil && meta.ID == e.RepositoryID {
		v.Repository = meta
	}
	return v, true
}

// Resolve the source and its current policy locally, even on a cache hit.
func (a *App) mobileCatalogTarget(ctx context.Context, c CatalogChoice) (selectedCatalog, catalog.Package, error) {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	selected, row, p, err := a.catalogTarget(ctx, c)
	s := selected.binding
	// A background sync can replace the built-in catalog while a search
	// row is open. Re-resolve only the same package and policy hash.
	if errors.Is(err, store.ErrCatalogStale) && s.IsMarket() && s.Name == github.ProjectCatalog &&
		(s.Hash != c.Snapshot || s.Commit != c.Commit) {
		c.Snapshot, c.Commit = s.Hash, s.Commit
		selected, row, p, err = a.catalogTarget(ctx, c)
		s = selected.binding
	}
	if err != nil {
		return selected, p, err
	}
	if a.catalog.closed || !s.Enabled || s.IsMarket() && s.Name != github.ProjectCatalog {
		return selected, p, store.ErrCatalogStale
	}
	if s.IsMarket() {
		err = a.checkMarketIdentity(ctx, row, p)
	} else {
		err = a.GitHub.CheckRepositoryIdentity(ctx, p.Repository.Owner, p.Repository.Name, p.Repository.NumericID())
	}
	return selected, p, err
}

// MobileHistory caches unfiltered pages by repository. A change of channel
// only changes which rows we display, never the user's tracking head.
func (a *App) MobileHistory(ctx context.Context, q github.Query, id int64, choice *CatalogChoice, page, size int, refresh bool) (github.ReleaseListPage, error) {
	mixed := true
	if choice != nil {
		_, pkg, err := a.mobileCatalogTarget(ctx, *choice)
		if err != nil {
			return github.ReleaseListPage{}, err
		}
		if pkg.Policy.Mode == catalog.Pinned {
			return github.ReleaseListPage{}, catalog.ErrChanged
		}
		q.Owner, q.Repo, id = pkg.Repository.Owner, pkg.Repository.Name, pkg.Repository.NumericID()
		mixed = pkg.Policy.Channel == catalog.Mixed
	}
	list, err := a.GitHub.RepositoryHistory(ctx, q.Owner, q.Repo, id, page, size, refresh)
	if err != nil {
		return github.ReleaseListPage{}, err
	}
	list.Items = slices.DeleteFunc(list.Items, func(r github.Release) bool { return r.Draft || r.Prerelease && !mixed })
	list.More = list.More && list.Number < github.MaxPickerPage
	return list, nil
}

// Resolve again after a failed request so a concurrent revocation, policy
// change or replacement cannot resurrect an obsolete set of files.
func (a *App) cachedMobileMarket(ctx context.Context, c *CatalogChoice, stale bool) (CatalogPlan, error) {
	selected, pkg, err := a.mobileCatalogTarget(ctx, *c)
	s := selected.binding
	if err != nil {
		return CatalogPlan{}, err
	}
	if s.IsMarket() {
		c.Snapshot, c.Commit = s.Hash, s.Commit
	}
	if c.History != unsetID && (pkg.Policy.Mode == catalog.Pinned || c.HistoryTag == emptyString) {
		return CatalogPlan{}, catalog.ErrChanged
	}
	repo := pkg.Repository
	tag, mixed := marketReleaseKey(pkg.Policy, *c)
	r, ok := a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag, mixed)
	if !ok && !stale && s.IsMarket() && c.History == unsetID {
		// Keep the offline store's manual selection path on first open.
		return a.localMarketDownload(ctx, *c, true)
	}
	if !ok || !r.AssetsScanned || c.History != unsetID && c.History != r.ID || validatedMarketAssets(r) == nil {
		return CatalogPlan{}, ctx.Err()
	}
	if !stale && !a.GitHub.MobilePreviewFresh(ctx, r.Owner, r.Repo, r.FetchedAt) {
		return CatalogPlan{}, nil
	}
	return a.officialCatalogPlan(selected, pkg, *c, r)
}

func mobileMetadataKey(owner, repo string) string {
	return mobileMetadataPrefix + strings.ToLower(owner+slash+repo)
}

func (a *App) mobileMetadata(ctx context.Context, owner, repo string, id int64) github.Repository {
	var meta github.Repository
	if a.Store.Get(ctx, mobileMetadataKey(owner, repo), &meta) == nil && meta.ID > unsetID &&
		(id == unsetID || meta.ID == id) && strings.EqualFold(meta.FullName, owner+slash+repo) {
		return meta
	}
	return github.Repository{}
}

func (a *App) MobileMarketPreview(ctx context.Context, c CatalogChoice, refresh bool) (MobilePreview, error) {
	var p CatalogPlan
	var err error
	if !refresh {
		p, err = a.cachedMobileMarket(ctx, &c, false)
		if err != nil {
			return MobilePreview{}, err
		}
	}
	if p.ReleaseID == unsetID {
		p, err = a.previewCatalogDownload(ctx, c, true)
		if github.CanReuseRelease(ctx, err) {
			local, readErr := a.cachedMobileMarket(ctx, &c, true)
			if readErr != nil {
				return MobilePreview{}, readErr
			}
			if local.ReleaseID != unsetID {
				p, err = local, nil
				p.fallback = true
			}
		}
	}
	complete := err == nil && !p.MarketSnapshot()
	if p.ReleaseID == unsetID || err != nil && !p.MarketSnapshot() {
		return MobilePreview{}, err
	}
	// Market-only apps need the public header even before they join the library.
	if p.Cached && err == nil {
		p.meta = a.mobileMetadata(ctx, p.Owner, p.Repo, p.RepoID)
		if p.meta.ID == unsetID {
			if cached, readErr := a.repositoryCache(ctx, []int64{p.RepoID}); readErr == nil {
				p.meta = cached[p.RepoID].Metadata
			}
		}
	} else if complete && p.meta.ID == p.RepoID {
		if err := a.Store.Put(ctx, mobileMetadataKey(p.Owner, p.Repo), p.meta); err != nil {
			return MobilePreview{}, err
		}
	}
	r := p.PreviewRelease()
	if r.Body == emptyString {
		if current, ok := a.GitHub.CachedRepositoryRelease(ctx, p.Owner, p.Repo, p.RepoID, p.Tag, false); ok && current.ID == p.ReleaseID {
			r.Body = current.Body
			if r.PublishedAt.IsZero() {
				r.PublishedAt = current.PublishedAt
			}
		}
	}
	for _, f := range p.Files {
		r.Assets = append(r.Assets, f.Asset)
	}
	return MobilePreview{Repository: p.meta, Release: r, plan: &p, Complete: complete, Stale: r.Fallback}, err
}

// Only transient transport failures permit an explicit, official-only URL.
func DirectAvailable(ctx context.Context, err error) bool {
	var status *network.StatusError
	if errors.As(err, &status) && status.Status < http.StatusInternalServerError {
		return false
	}
	return !errors.Is(err, network.ErrBudget) && github.CanReuseRelease(ctx, err)
}

func (a *App) MobileRepository(ctx context.Context, q github.Query, id int64, refresh bool) (MobilePreview, error) {
	var v MobilePreview
	if q.AssetURL != emptyString {
		u, err := url.Parse(q.AssetURL)
		if err != nil {
			return v, err
		}
		_, tail, ok := strings.Cut(u.Path, mobileDownloadPath)
		end := strings.LastIndex(tail, slash)
		if !ok || end <= emptyCount {
			return v, ErrSelectAsset
		}
		// Use the path as a lookup key only. Never save it without a matching asset.
		q.Tag = tail[:end]
	}
	if id == unsetID {
		id = a.GitHub.PreviewRepositoryID(q.Owner, q.Repo)
	}
	cached := func(stale bool) (MobilePreview, bool) {
		// A pasted link has no numeric ID after restart. Use the last
		// public parent only to locate a verified local release. Network
		// reads still verify the path independently.
		meta := a.mobileMetadata(ctx, q.Owner, q.Repo, id)
		cacheID := id
		if cacheID == unsetID {
			cacheID = meta.ID
		}
		r, ok := a.GitHub.CachedRepositoryRelease(ctx, q.Owner, q.Repo, cacheID, q.Tag, false)
		// A rejected summary or different asset must bypass the shared lookup.
		refresh = refresh || ok
		if !ok || !r.AssetsScanned || validatedMarketAssets(r) == nil || a.GitHub.CheckRepositoryIdentity(ctx, q.Owner, q.Repo, cacheID) != nil {
			return MobilePreview{}, false
		}
		if !stale && !a.GitHub.MobilePreviewFresh(ctx, q.Owner, q.Repo, r.FetchedAt) ||
			q.AssetURL != emptyString && !slices.ContainsFunc(r.Assets, func(f github.Asset) bool { return f.URL == q.AssetURL }) {
			return MobilePreview{}, false
		}
		r.Fallback = stale
		return MobilePreview{Repository: meta, Release: r, Complete: true, Stale: r.Fallback, tag: q.Tag}, true
	}
	if !refresh {
		if hit, ok := cached(false); ok {
			return hit, nil
		}
	}
	failed := func(err error) (MobilePreview, error) {
		if github.CanReuseRelease(ctx, err) {
			if hit, ok := cached(true); ok {
				return hit, nil
			}
		}
		return v, err
	}
	// Online results matching a market entry use ordinary GitHub release
	// selection, but share verified repository observations with that entry.
	if report, ok := ctx.Value(marketStatsObserver{}).(func(string, MarketStats)); ok && id != unsetID {
		parentCtx := ctx
		ctx = github.WithSearchParent(ctx, func(meta github.Repository) error {
			key := catalog.Prefix + strconv.FormatInt(meta.ID, catalogBase)
			a.catalog.mu.Lock()
			stats, err := a.saveMarketStats(parentCtx, key, meta)
			a.catalog.mu.Unlock()
			if err == nil {
				report(key, stats)
			}
			return err
		})
	}
	s, err := a.SelectRepository(ctx, q.Owner, q.Repo, id)
	if err != nil {
		return failed(err)
	}
	id = s.ID
	r, err := s.Release(ctx, q.Tag, refresh)
	if errors.Is(err, github.ErrReleaseWithdrawn) && q.Tag == emptyString {
		for page := mobileFirstPage; page <= mobileMenuPages; page++ {
			list, e := s.HistoryPage(ctx, page, github.ReleasesPageSize, false)
			if e != nil {
				return failed(e)
			}
			v.Release.RepositoryID = s.ID
			v.Versions = append(v.Versions, list.Items...)
			v.More = list.More
			if !list.More || len(v.Versions) > emptyCount {
				break
			}
		}
		return v, nil
	}
	if err != nil {
		return failed(err)
	}
	v.Release, v.tag = r, q.Tag
	src, err := a.GitHub.HistoryPreviewSource(ctx, r.Owner, r.Repo, s.ID)
	if err != nil {
		return failed(err)
	}
	scan := src.NewAssetScan(r, network.SubscriptionAssetPageSize)
	for page := firstIndex; page < mobileAssetPages; page++ {
		more, e := src.ReadAssets(ctx, &scan)
		if e != nil {
			if !github.CanReuseRelease(ctx, e) {
				return MobilePreview{}, e
			}
			if hit, ok := cached(true); ok {
				return hit, nil
			}
			if q.AssetURL != emptyString && len(scan.Assets) == emptyCount && DirectAvailable(ctx, e) {
				return MobilePreview{}, e
			}
			break
		}
		v.Release.Assets = scan.Assets
		if more {
			continue
		}
		if page > firstIndex {
			latest, e := s.Release(ctx, q.Tag, true)
			if e != nil {
				return failed(e)
			}
			if latest.ID != r.ID || !sameMobileFiles(r.Assets, latest.Assets) {
				return MobilePreview{}, downloader.ErrAssetChanged
			}
		}
		v.Complete = scan.Status == github.AssetsComplete
		break
	}
	if v.Complete && !r.Cached {
		v.Release.AssetsScanned = true
		if err = s.Publish(ctx, v.Release); err != nil {
			return MobilePreview{}, err
		}
		if src.Parent.ID == s.ID {
			v.Repository = src.Parent
			if err := a.Store.Put(ctx, mobileMetadataKey(s.Owner, s.Repo), v.Repository); err != nil {
				return MobilePreview{}, err
			}
		} else {
			v.Repository = a.mobileMetadata(ctx, s.Owner, s.Repo, s.ID)
		}
	}
	if q.AssetURL != emptyString {
		for _, asset := range v.Release.Assets {
			if asset.URL == q.AssetURL {
				return v, nil
			}
		}
		return MobilePreview{}, github.ErrReleaseWithdrawn
	}
	return v, nil
}

// ConfirmMobileSource revalidates non-market releases off the transfer event loop.
// The sealed choice binds the source snapshot, package hash and selected files.
func (a *App) ConfirmMobileSource(ctx context.Context, v MobilePreview) (MobilePreview, error) {
	plan := v.plan
	if plan == nil || plan.market {
		return v, nil
	}
	if plan.Choice.Snapshot == emptyString || plan.fingerprint() != plan.seal {
		return MobilePreview{}, catalog.ErrChanged
	}
	current, err := a.PreviewCatalogDownload(ctx, plan.Choice)
	if err != nil {
		return MobilePreview{}, err
	}
	if current.Cached || current.seal != plan.seal {
		return MobilePreview{}, catalog.ErrChanged
	}
	v.confirmed = true
	return v, nil
}

// AdmitMobile rechecks revocations and the exact catalog revision at confirmation.
func (a *App) AdmitMobile(ctx context.Context, v MobilePreview, id int64, start func(downloader.Selection) error) error {
	if p := v.plan; p != nil {
		if !a.Preferences().Recommendations {
			return ErrMarketDisabled
		}
		if !p.market && !v.confirmed || p.fingerprint() != p.seal {
			return catalog.ErrChanged
		}
		a.catalog.mu.Lock()
		defer a.catalog.mu.Unlock()
		if !p.market {
			source, err := a.Store.CatalogSource(ctx, p.Origin.SourceID)
			if err != nil {
				return err
			}
			if source.IsMarket() || !source.Enabled || source.UUID != p.Origin.UUID {
				return store.ErrCatalogStale
			}
		}
		if p.market && p.Choice.History != unsetID {
			current, ok := a.GitHub.CachedRepositoryRelease(ctx, p.Owner, p.Repo, p.RepoID, p.Tag, false)
			if !v.Complete || !ok || current.FetchedAt.Before(p.observed) || current.ID != p.Choice.History || current.Tag != p.Choice.HistoryTag || !current.AssetsScanned || !v.Stale && !a.GitHub.MobilePreviewFresh(ctx, p.Owner, p.Repo, current.FetchedAt) {
				return catalog.ErrChanged
			}
		}
		items, err := a.validatedCatalogSelections(ctx, *p, []int64{id})
		if err != nil {
			return err
		}
		return start(items[firstIndex])
	}
	r := v.Release
	if err := a.GitHub.CheckRepositoryIdentity(ctx, r.Owner, r.Repo, r.RepositoryID); err != nil {
		return err
	}
	if current, ok := a.GitHub.CachedRepositoryRelease(ctx, r.Owner, r.Repo, r.RepositoryID, r.Tag, false); ok && current.FetchedAt.After(r.FetchedAt) && (current.ID != r.ID || !sameMobileFiles(current.Assets, r.Assets)) {
		return downloader.ErrAssetChanged
	}
	if err := a.GitHub.CheckRepositoryRelease(ctx, r, v.tag, false); err != nil {
		return err
	}
	if current, ok := a.GitHub.CachedRepositoryRelease(ctx, r.Owner, r.Repo, r.RepositoryID, v.tag, false); ok && current.FetchedAt.After(r.FetchedAt) && (current.ID != r.ID || !sameMobileFiles(current.Assets, r.Assets)) {
		return downloader.ErrAssetChanged
	}
	for _, asset := range r.Assets {
		if asset.ID == id {
			return start(downloader.Selection{Resource: ReleaseResource(r.RepositoryID, r, asset), Name: asset.Name})
		}
	}
	return ErrSelectAsset
}

func sameMobileFiles(a, b []github.Asset) bool {
	if len(a) != len(b) {
		return false
	}
	for i, x := range a {
		y := b[i]
		if x.ID != y.ID || x.Name != y.Name || x.URL != y.URL || x.Size != y.Size || x.Digest != y.Digest || x.UpdatedAt != y.UpdatedAt {
			return false
		}
	}
	return true
}

// RefreshMobileMarket only refreshes an existing due binding. The caller
// should reload an accepted repair even when discovering a new head failed.
func (a *App) RefreshMobileMarket(ctx context.Context, s store.CatalogSource) (bool, error) {
	if !a.Preferences().Recommendations || !s.IsMarket() {
		return false, nil
	}
	if !catalogRefreshDue(s, a.catalogNow()) {
		if s.Enabled && a.relayRepairDue(ctx) {
			return false, a.repairRelays(ctx)
		}
		return false, nil
	}
	updatedCommit, err := a.refreshCatalog(ctx, false, s.ID)
	if err == nil {
		return true, nil
	}
	current, readErr := a.Store.CatalogSource(ctx, s.ID)
	if readErr != nil {
		return false, errors.Join(err, readErr)
	}
	// A signed metadata repair can change the list without advancing its
	// commit. Other file errors still need to reach the caller.
	reload := current.Enabled && current.IsMarket() && (current.Commit != s.Commit ||
		updatedCommit != emptyString && updatedCommit == current.Commit ||
		errors.Is(err, github.ErrMarketDiscovery) && a.marketRepairAccepted(current.Commit))
	return reload, err
}

// CheckMobileTransfer checks local evidence only. Publication of a complete
// private copy must still work offline, including after a catalog is disabled.
func (a *App) CheckMobileTransfer(ctx context.Context, t downloader.Task) error {
	if t.State == downloader.StateFinalizing {
		return nil
	}
	r := t.Resource
	if t.CatalogOrigin != emptyString {
		if !a.Preferences().Recommendations {
			return ErrMarketDisabled
		}
		var o CatalogOrigin
		if err := json.Unmarshal([]byte(t.CatalogOrigin), &o); err != nil {
			return err
		}
		c := CatalogChoice{SourceID: o.SourceID, PackageID: o.PackageID, Hash: o.Hash, Commit: o.Commit, Snapshot: o.Snapshot, Profile: o.Profile}
		if o.History != unsetID {
			c.History, c.HistoryTag = o.History, r.Tag
		}
		source, err := a.Store.CatalogSource(ctx, o.SourceID)
		if err != nil {
			return err
		}
		if !source.IsMarket() {
			if !source.Enabled || source.UUID != o.UUID || source.Hash != o.Snapshot || source.Commit != o.Commit {
				return store.ErrCatalogStale
			}
			if _, _, _, err = a.catalogTarget(ctx, c); err != nil {
				return err
			}
			return a.checkMobileResource(ctx, t)
		}
		// Rebuild the exact selection without the desktop preview TTL. AdmitMobile
		// checks the Android lifetime, identity and scan for historical releases.
		if err := a.restoreLocalArtwork(ctx, source); err != nil {
			return err
		}
		v, err := a.localMarketDownload(ctx, c, true)
		preview := MobilePreview{plan: &v, Complete: !v.MarketSnapshot() && v.ReleaseID != unsetID}
		if err != nil {
			return err
		}
		return a.AdmitMobile(ctx, preview, r.AssetID, func(s downloader.Selection) error {
			if !s.MatchesPending(t) {
				return downloader.ErrAssetChanged
			}
			return nil
		})
	}
	return a.checkMobileResource(ctx, t)
}

func (a *App) checkMobileResource(ctx context.Context, t downloader.Task) error {
	r := t.Resource
	if r.RepositoryID == unsetID {
		return nil
	}
	if err := a.GitHub.CheckRepositoryIdentity(ctx, r.Owner, r.Repo, r.RepositoryID); err != nil {
		return err
	}
	rel := github.Release{RepositoryID: r.RepositoryID, Owner: r.Owner, Repo: r.Repo, Tag: r.Tag, FetchedAt: t.CreatedAt}
	if err := a.GitHub.CheckRepositoryRelease(ctx, rel, r.Tag, false); err != nil {
		return err
	}
	if current, ok := a.GitHub.CachedRepositoryRelease(ctx, r.Owner, r.Repo, r.RepositoryID, r.Tag, false); ok && current.FetchedAt.After(t.CreatedAt) {
		for _, asset := range current.Assets {
			if r.SameAsset(ReleaseResource(r.RepositoryID, current, asset)) {
				return nil
			}
		}
		return downloader.ErrAssetChanged
	}
	return nil
}
