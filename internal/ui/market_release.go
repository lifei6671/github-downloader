package ui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/locales"
)

type marketFile struct {
	github.Asset
	platform    catalog.Platform
	arch        catalog.Architecture
	auxiliary   bool
	matched     bool
	recommended bool
}

type marketRelease struct {
	body                   string
	plan                   *app.CatalogPlan
	tag                    string
	warning                string
	publishedAt, checkedAt time.Time
	files                  []marketFile
}

const marketUniversal = "Universal"

func newMarketFile(a github.Asset, tag, repo string) marketFile {
	os, arch, auxiliary := assetmatch.DisplayTarget(a, tag, repo)
	return marketFile{Asset: a, platform: catalog.Platform(os), arch: catalog.Architecture(arch), auxiliary: auxiliary}
}

// A release can contain builds for more targets than the registry recommends.
func (f marketFile) recognized() bool {
	return !f.auxiliary && (f.matched || f.platform != emptyString)
}

func (f marketFile) macUniversal() bool {
	return f.platform == catalog.Mac && f.arch == catalog.Universal
}

func multipleMarketFiles(files []marketFile) bool {
	count := emptyCount
	for _, file := range files {
		if !file.auxiliary {
			count++
			if count > singleItem {
				return true
			}
		}
	}
	return false
}

func marketArch(language string, platform catalog.Platform, a catalog.Architecture) string {
	if key := marketArchKey(a); key != keyReleaseOther {
		return locales.T(language, architectureLabelKey(prefixRelease+string(platform), key))
	}
	switch a {
	case catalog.ARM:
		return strings.ToUpper(string(a))
	case catalog.Universal:
		return marketUniversal
	case catalog.AnyArch:
		return emptyString
	}
	return string(a)
}
func (f marketFile) label(language string) string {
	var labels []string
	if f.platform != emptyString && f.platform != catalog.AnyOS {
		labels = append(labels, platformLabel(f.platform))
	}
	if arch := marketArch(language, f.platform, f.arch); arch != emptyString {
		labels = append(labels, arch)
	}
	return strings.Join(labels, singleSpace)
}
func marketDeviceTarget(os catalog.Platform, arch catalog.Architecture) bool {
	return (os == emptyString || os == catalog.AnyOS || string(os) == runtime.GOOS) &&
		(arch == emptyString || arch == catalog.AnyArch || arch == catalog.Universal || string(arch) == runtime.GOARCH)
}

func deviceProfile(i *app.CatalogItem) string {
	var tag string
	if i.Display.Release != nil {
		tag = i.Display.Release.Tag
	}
	return releaseDeviceProfile(i.Package, tag, i.Display.Profiles)
}

func releaseDeviceProfile(pkg catalog.Package, tag string, results []catalog.Result) string {
	var candidates []string
	for _, profile := range pkg.Profiles {
		if !marketDeviceTarget(profile.OS, profile.Arch) {
			continue
		}
		candidates = append(candidates, profile.ID)
	}
	if len(candidates) == singleItem {
		return candidates[firstIndex]
	}
	if len(candidates) == emptyCount || tag == emptyString {
		return emptyString
	}
	// Prefer one installer to portable variants only when the source's unique
	// matches agree. The actual download still revalidates the same profile.
	var installers, universal []string
	var native bool
	for _, result := range results {
		if !slices.Contains(candidates, result.ID) || result.Status != catalog.Matched || result.Count != singleItem || len(result.Assets) != singleItem {
			continue
		}
		sample := result.Assets[firstIndex]
		release := github.Release{Repo: pkg.Repository.Name, Tag: tag, Assets: []github.Asset{{Name: sample.Name, Size: sample.Size}}}
		ranked := assetmatch.Rank(release, runtime.GOOS, runtime.GOARCH)
		if len(ranked) != singleItem || ranked[firstIndex].Kind != assetmatch.Installer {
			continue
		}
		if ranked[firstIndex].MacUniversal {
			universal = append(universal, result.ID)
		} else {
			installers = append(installers, result.ID)
			native = ranked[firstIndex].Recommended
		}
	}
	// A universal DMG is a fallback for both Mac CPUs. It must not tie
	// with the single installer built specifically for this device.
	if len(installers) == singleItem && (len(universal) == emptyCount || native) {
		return installers[firstIndex]
	}
	if len(installers) == emptyCount && len(universal) == singleItem {
		return universal[firstIndex]
	}
	return emptyString
}

func (r *marketRelease) identify(p catalog.Profile, result catalog.Result, device string, ids []int64, index map[int64]int) {
	for _, id := range ids {
		n, ok := index[id]
		if !ok {
			continue
		}
		f := &r.files[n]
		f.matched = true
		if f.auxiliary {
			continue
		}
		// A profile may fill in a missing dimension, never replace the
		// target of the file or use an unrestricted rule as a filename.
		if f.platform == emptyString && p.OS != catalog.AnyOS && p.OS != catalog.OtherOS {
			f.platform = p.OS
		}
		if f.arch == emptyString && p.Arch != catalog.AnyArch && p.Arch != catalog.OtherArch {
			f.arch = p.Arch
		}
		if p.ID == device && result.Status == catalog.Matched && result.Count == singleItem && marketDeviceTarget(f.platform, f.arch) {
			f.recommended = true
		}
	}
}

func snapshotPublished(i *app.CatalogItem) time.Time {
	if i.Display.Release == nil {
		return time.Time{}
	}
	at, _ := time.Parse(time.RFC3339, i.Display.Release.Published)
	return at
}

func marketProfileMatches(p catalog.Profile, release github.Release) (catalog.Result, []int64, error) {
	group, rules := p.SelectGroup(release.Tag, release.Prerelease)
	result, matches, err := catalog.MatchProfile(p.ID, group, rules, release, true)
	if err != nil {
		return catalog.Result{}, nil, err
	}
	var ids []int64
	for _, m := range matches.Matches {
		if len(m.Rules) != emptyCount && len(m.Conflicts) == emptyCount {
			ids = append(ids, m.Asset.ID)
		}
	}
	return result, ids, nil
}

func truncatedProfile(result catalog.Result) bool {
	return result.Count > len(result.Assets)
}

// Resolve truncated samples on the catalog worker. Other snapshots only need
// filename labels and can be built lazily when filtering or opening details.
func prepareMarketSnapshots(ctx context.Context, view *app.CatalogView) map[*app.CatalogItem]*marketRelease {
	snapshots := make(map[*app.CatalogItem]*marketRelease)
	for n := range view.Items {
		if ctx.Err() != nil {
			break
		}
		i := &view.Items[n]
		if len(i.MarketAssets()) != emptyCount && slices.ContainsFunc(i.Display.Profiles, truncatedProfile) {
			snapshots[i] = snapshotRelease(i)
		}
	}
	return snapshots
}

func (d *catalogUI) releaseFor(i *app.CatalogItem) *marketRelease {
	if live := d.live[i.Package.ID]; live != nil {
		return live
	}
	return d.marketSnapshot(i)
}

func (d *catalogUI) marketSnapshot(i *app.CatalogItem) *marketRelease {
	if d.snapshots == nil {
		d.snapshots = make(map[*app.CatalogItem]*marketRelease)
	}
	if d.snapshots[i] == nil {
		d.snapshots[i] = snapshotRelease(i)
	}
	return d.snapshots[i]
}

// The v1 display supplies matched examples. The full list may include other targets.
func snapshotRelease(i *app.CatalogItem) *marketRelease {
	r := &marketRelease{tag: emDash}
	if h := i.Display.Release; h != nil {
		r.tag = h.Tag
		r.publishedAt = snapshotPublished(i)
	}
	index := map[int64]int{}
	device := deviceProfile(i)
	samples := make([][]int64, len(i.Display.Profiles))
	for j, result := range i.Display.Profiles {
		for _, a := range result.Assets {
			id, err := strconv.ParseInt(a.ID, decimalBase, strconv.IntSize)
			if err != nil {
				continue
			}
			samples[j] = append(samples[j], id)
			if _, ok := index[id]; !ok {
				index[id] = len(r.files)
				r.files = append(r.files, newMarketFile(github.Asset{ID: id, Name: a.Name, Size: a.Size}, r.tag, i.Package.Repository.Name))
			}
		}
	}
	assets := i.MarketAssets()
	var locked map[string]bool
	if len(i.Market.Assets) != emptyCount && len(i.Package.Policy.Locked) != emptyCount {
		locked = make(map[string]bool, len(i.Package.Policy.Locked))
		for _, lock := range i.Package.Policy.Locked {
			locked[lock.ID] = true
		}
	}
	for _, a := range assets {
		if locked != nil && !locked[a.ID] {
			continue
		}
		id, err := strconv.ParseInt(a.ID, decimalBase, strconv.IntSize)
		if _, ok := index[id]; ok || err != nil {
			continue
		}
		index[id] = len(r.files)
		r.files = append(r.files, newMarketFile(github.Asset{ID: id, Name: a.Name, Size: a.Size}, r.tag, i.Package.Repository.Name))
	}
	var release github.Release
	for j, result := range i.Display.Profiles {
		n := slices.IndexFunc(i.Package.Profiles, func(p catalog.Profile) bool { return p.ID == result.ID })
		if n < firstIndex {
			continue
		}
		profile := i.Package.Profiles[n]
		ids := samples[j]
		// Only truncated profiles need a new match. Keep the original samples
		// when the full release is unavailable or cannot be matched.
		if truncatedProfile(result) && len(assets) > emptyCount && i.Display.Release != nil {
			if release.Assets == nil {
				release = github.Release{Tag: r.tag, Prerelease: i.Display.Release.Prerelease, Repo: i.Package.Repository.Name}
				for _, file := range r.files {
					release.Assets = append(release.Assets, file.Asset)
				}
			}
			if _, matches, err := marketProfileMatches(profile, release); err == nil {
				ids = matches
			}
		}
		r.identify(profile, result, device, ids, index)
	}
	slices.SortStableFunc(r.files, marketRecommendedFirst)
	return r
}

// Preserve the original error for cache invalidation. The same missing
// release has different recovery actions in the store and on GitHub.
type missingMarketRelease struct {
	error
	name, message string
}

func (e *missingMarketRelease) Unwrap() error { return e.error }

func missingVersionKey(i *app.CatalogItem, choice app.CatalogChoice) string {
	switch {
	case choice.History != unsetID:
		return keyMarketNoHistory
	case i.Package.Policy.Mode == catalog.Pinned:
		return keyMarketNoPinned
	case i.Package.Policy.Channel == catalog.Mixed:
		return keyMarketNoPublic
	default:
		return keyMarketNoStable
	}
}

// Match every profile against the same verified release, including non-native
// platforms. This happens on the background worker, never during list layout.
func (d *catalogUI) marketRelease(ctx context.Context, i *app.CatalogItem, choice app.CatalogChoice, refresh bool) (*marketRelease, error) {
	choice.Profile = deviceProfile(i)
	preview := d.v.app.PreviewMarketDownload
	if refresh {
		preview = d.v.app.PreviewCatalogDownload
	}
	plan, err := preview(ctx, choice)
	if err != nil && plan.ReleaseID == unsetID {
		if errors.Is(err, github.ErrReleaseWithdrawn) {
			err = &missingMarketRelease{err, i.Package.Name, missingVersionKey(i, choice)}
		}
		return nil, err
	}
	r := &marketRelease{plan: &plan, tag: plan.Tag, publishedAt: plan.PublishedAt, checkedAt: plan.CheckedAt}
	samples := plan.CheckedAt.IsZero() && len(i.MarketAssets()) == emptyCount
	if samples {
		r = snapshotRelease(i)
		r.plan = &plan
	}
	if err != nil {
		r.warning = catalogProblem(err)
		if r.warning == catInvalid {
			r.warning = keyMarketRetained
		}
	}
	if samples {
		return r, nil
	}
	release := github.Release{ID: plan.ReleaseID, Tag: plan.Tag, Prerelease: plan.Prerelease, Owner: plan.Owner, Repo: plan.Repo,Body:plan.ReleaseNotes()}
	for _, file := range plan.Files {
		release.Assets = append(release.Assets, file.Asset)
	}
	if err := r.matchFiles(ctx, i.Package, release); err != nil {
		return nil, err
	}
	slices.SortStableFunc(r.files, marketRecommendedFirst)
	return r, nil
}

func (r *marketRelease) matchFiles(ctx context.Context, p catalog.Package, release github.Release) error {
	r.body = release.Body
	index := make(map[int64]int, len(release.Assets))
	r.files = make([]marketFile, len(release.Assets))
	for n, a := range release.Assets {
		index[a.ID] = n
		r.files[n] = newMarketFile(a, release.Tag, release.Repo)
	}
	results := make([]catalog.Result, len(p.Profiles))
	matches := make([][]int64, len(p.Profiles))
	for n, profile := range p.Profiles {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, ids, err := marketProfileMatches(profile, release)
		if err != nil {
			return err
		}
		results[n], matches[n] = result, ids
	}
	// Tracked cards only need target labels. Detail and quick download must
	// recommend and record the same profile for the selected release.
	var device string
	if r.plan != nil {
		device = releaseDeviceProfile(p, release.Tag, results)
		if device != r.plan.Choice.Profile {
			plan, err := r.plan.WithMarketProfile(p, device)
			if err != nil {
				return err
			}
			r.plan = &plan
		}
	}
	for n, profile := range p.Profiles {
		r.identify(profile, results[n], device, matches[n], index)
	}
	return nil
}

type trackedMarketRelease struct {
	release github.Release
	matched marketRelease
}

// Run on the library observer. Reuse matches across history and category
// changes, but rematch edited attachments or a new catalog revision.
func prepareTrackedMarketReleases(ctx context.Context, view *app.CatalogView, cards []library.Card, mixed bool, previous map[*app.CatalogItem]*trackedMarketRelease) map[*app.CatalogItem]*trackedMarketRelease {
	if view == nil {
		return nil
	}
	byID := make(map[int64]*library.Card, len(cards))
	for n := range cards {
		c := &cards[n]
		if len(c.Latest.Assets) != emptyCount && c.Latest.RepositoryID == c.RepositoryID && c.Latest.Tag != emptyString && !c.Latest.LegacyOrder {
			byID[c.RepositoryID] = c
		}
	}
	next := make(map[*app.CatalogItem]*trackedMarketRelease)
	for n := range view.Items {
		if ctx.Err() != nil {
			break
		}
		i := &view.Items[n]
		c := byID[i.Package.Repository.NumericID()]
		if c == nil || !i.MatchesCard(*c) || !i.MatchesTracking(mixed) {
			continue
		}
		r := c.Latest
		if old := previous[i]; old != nil && old.release.ID == r.ID && old.release.Repo == r.Repo &&
			old.release.Tag == r.Tag && old.release.Prerelease == r.Prerelease && slices.Equal(old.release.Assets, r.Assets) {
			next[i] = old
			continue
		}
		entry := &trackedMarketRelease{release: r}
		if err := entry.matched.matchFiles(ctx, i.Package, r); err == nil {
			next[i] = entry
		}
	}
	return next
}

func marketRecommendedFirst(a, b marketFile) int {
	if a.recommended == b.recommended {
		return emptyCount
	}
	if a.recommended {
		return -singleItem
	}
	return singleItem
}

// Default filters require a single compatible target, even when several
// packages for that target make an installer recommendation ambiguous.
func (r *marketRelease) defaultTarget() (catalog.Platform, catalog.Architecture) {
	os, arch := catalog.Platform(runtime.GOOS), catalog.Architecture(runtime.GOARCH)
	for _, file := range r.files {
		if !file.auxiliary && file.platform == os && (file.arch == arch || file.macUniversal()) {
			return os, arch
		}
	}
	return catalog.AnyOS, catalog.AnyArch
}

type marketFilters struct {
	os   *ui.Signal[catalog.Platform]
	arch *ui.Signal[catalog.Architecture]
}

func newMarketFilters() marketFilters {
	return marketFilters{ui.NewSignal(catalog.AnyOS), ui.NewSignal(catalog.AnyArch)}
}

func (f marketFilters) matches(a marketFile) bool {
	os, arch := f.os.Get(), f.arch.Get()
	return (os == catalog.AnyOS || os == a.platform || a.platform == catalog.AnyOS) && (arch == catalog.AnyArch || arch == a.arch || a.arch == catalog.Universal || a.arch == catalog.AnyArch)
}

func marketFilterTabs[T ~string](v *desktopShell, field *ui.Signal[T], title, allKey string, all, device T, label func(T) string, values []T, disabled func(T) bool) {
	keys := []string{allKey}
	for _, value := range values {
		keys = append(keys, string(value))
	}
	selected := ui.NewSignal(allKey)
	ui.Watch(field.Get, func(value, _ T) {
		if value == all {
			selected.Set(allKey)
		} else {
			selected.Set(string(value))
		}
	})
	ui.Watch(selected.Get, func(key, _ string) {
		if key == allKey {
			field.Set(all)
		} else {
			field.Set(T(key))
		}
	})
	size := compactTabs
	if disabled != nil {
		size.disabled = func(key string) bool { return key != allKey && disabled(T(key)) }
	}
	size.label = func(key string) string {
		if key == allKey {
			return v.tr(allKey)()
		}
		name := label(T(key))
		if T(key) == device {
			return fmt.Sprintf(v.tr(keyMarketDevice)(), name)
		}
		return name
	}
	group := ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Label(v.tr(title)).Style(
		s.MaxWidth(s.Fill), s.Wrap(true), s.Shrink(dip0), s.Gap(size.gap), s.Padding(size.gap),
		s.Radius(size.radius+size.gap), recessed)
	bounds := group.Size()
	size.wrapped = func() bool { return bounds.Get().Height > size.height+dip2*size.gap+dip1 }
	group.Children(func() { v.tabStrip(keys, selected, size) })
}

func (f marketFilters) controls(v *desktopShell, files []marketFile) {
	var systems []catalog.Platform
	var arches []catalog.Architecture
	available := make(map[catalog.Platform]map[catalog.Architecture]bool)
	for _, file := range files {
		if file.auxiliary {
			continue
		}
		if file.platform != emptyString && file.platform != catalog.AnyOS && !slices.Contains(systems, file.platform) {
			systems = append(systems, file.platform)
		}
		if file.arch == emptyString || file.arch == catalog.AnyArch {
			continue
		}
		if !slices.Contains(arches, file.arch) {
			arches = append(arches, file.arch)
		}
		if available[file.platform] == nil {
			available[file.platform] = make(map[catalog.Architecture]bool)
		}
		available[file.platform][file.arch] = true
	}
	if mac := available[catalog.Mac]; mac[catalog.Universal] {
		// A Universal build is available to both Mac CPUs. Keep its own
		// filter when the release also contains architecture-specific builds.
		if len(arches) == singleItem {
			arches = nil
		}
		for _, cpu := range []catalog.Architecture{catalog.X64, catalog.ARM64} {
			mac[cpu] = true
			if !slices.Contains(arches, cpu) {
				arches = append(arches, cpu)
			}
		}
	}
	if len(systems) <= singleItem || !slices.Contains(systems, f.os.Peek()) {
		f.os.Set(catalog.AnyOS)
	}
	disabled := func(arch catalog.Architecture) bool {
		os := f.os.Get()
		return os != catalog.AnyOS && !available[os][arch] && !available[catalog.AnyOS][arch]
	}
	ui.Watch(f.os.Get, func(os, previous catalog.Platform) {
		current := f.arch.Peek()
		if os == catalog.Android && previous == catalog.Platform(runtime.GOOS) && current == catalog.Architecture(runtime.GOARCH) ||
			len(arches) <= singleItem || !slices.Contains(arches, current) || disabled(current) {
			f.arch.Set(catalog.AnyArch)
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Start), s.Gap(dip10), s.Shrink(dip0)).Children(func() {
		if len(systems) > singleItem {
			marketFilterTabs(v, f.os, keyMarketOS, keyReleasePlatform, catalog.AnyOS, catalog.Platform(runtime.GOOS), platformLabel, systems, nil)
		}
		if len(arches) > singleItem {
			marketFilterTabs(v, f.arch, keyMarketCPU, keyReleaseArch, catalog.AnyArch, catalog.Architecture(runtime.GOARCH), func(a catalog.Architecture) string {
				return marketArch(v.language.Get(), f.os.Get(), a)
			}, arches, disabled)
		}
	})
}
