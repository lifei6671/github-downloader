package ui

import (
	"context"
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
	plan                   *app.CatalogPlan
	tag                    string
	warning                string
	publishedAt, checkedAt time.Time
	files                  []marketFile
	results                []catalog.Result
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
	var candidates []string
	for _, profile := range i.Package.Profiles {
		if !marketDeviceTarget(profile.OS, profile.Arch) {
			continue
		}
		candidates = append(candidates, profile.ID)
	}
	if len(candidates) == singleItem {
		return candidates[firstIndex]
	}
	if len(candidates) == emptyCount || i.Display.Release == nil {
		return emptyString
	}
	// Prefer one installer to portable variants only when the source's unique
	// matches agree. The actual download still revalidates the same profile.
	installer := emptyString
	for _, result := range i.Display.Profiles {
		if !slices.Contains(candidates, result.ID) || result.Status != catalog.Matched || result.Count != singleItem || len(result.Assets) != singleItem {
			continue
		}
		sample := result.Assets[firstIndex]
		release := github.Release{Repo: i.Package.Repository.Name, Tag: i.Display.Release.Tag, Assets: []github.Asset{{Name: sample.Name, Size: sample.Size}}}
		ranked := assetmatch.Rank(release, runtime.GOOS, runtime.GOARCH)
		if len(ranked) == singleItem && ranked[firstIndex].Kind == assetmatch.Installer {
			if installer != emptyString {
				return emptyString
			}
			installer = result.ID
		}
	}
	return installer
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
	r := &marketRelease{tag: emDash, results: i.Display.Profiles}
	if h := i.Display.Release; h != nil {
		r.tag = h.Tag
		r.publishedAt = snapshotPublished(i)
	}
	index := map[int64]int{}
	device := deviceProfile(i)
	samples := make([][]int64, len(r.results))
	for j, result := range r.results {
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
	for j, result := range r.results {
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

// Match every profile against the same verified release, including non-native
// platforms. This happens on the background worker, never during list layout.
func (d *catalogUI) marketRelease(ctx context.Context, i *app.CatalogItem, choice app.CatalogChoice, refresh bool) (*marketRelease, error) {
	device := deviceProfile(i)
	choice.Profile = device
	preview := d.v.app.PreviewMarketDownload
	if refresh {
		preview = d.v.app.PreviewCatalogDownload
	}
	plan, err := preview(ctx, choice)
	if err != nil && plan.ReleaseID == unsetID {
		return nil, err
	}
	r := &marketRelease{plan: &plan, tag: plan.Tag, publishedAt: plan.PublishedAt, checkedAt: plan.CheckedAt}
	samples := plan.CheckedAt.IsZero() && len(i.MarketAssets()) == emptyCount
	if samples {
		r = snapshotRelease(i)
		r.plan = &plan
	}
	if err != nil {
		r.warning = keyMarketRefreshFailed
		if quotaLimited(err) || catalogProblem(err) == catLimited {
			r.warning = catLimited
		}
	}
	if samples {
		return r, nil
	}
	release := github.Release{ID: plan.ReleaseID, Tag: plan.Tag, Prerelease: plan.Prerelease, Owner: plan.Owner, Repo: plan.Repo}
	index := map[int64]int{}
	for n, file := range plan.Files {
		a := file.Asset
		index[a.ID] = n
		r.files = append(r.files, newMarketFile(a, plan.Tag, plan.Repo))
		release.Assets = append(release.Assets, a)
	}
	for _, profile := range i.Package.Profiles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, ids, err := marketProfileMatches(profile, release)
		if err != nil {
			return nil, err
		}
		r.results = append(r.results, result)
		r.identify(profile, result, device, ids, index)
	}
	slices.SortStableFunc(r.files, marketRecommendedFirst)
	return r, nil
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
