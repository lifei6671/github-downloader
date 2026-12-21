package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// Both filters must match the same file. Older sources may only have profiles.
func marketTarget(p catalog.Package, r *marketRelease, system, cpu string) bool {
	if len(r.files) != emptyCount {
		for _, file := range r.files {
			if file.recognized() && marketTabMatch(file.platform, file.arch, system, cpu) {
				return true
			}
		}
		return false
	}
	for _, f := range p.Profiles {
		if marketTabMatch(f.OS, f.Arch, system, cpu) {
			return true
		}
	}
	return false
}

func marketTabMatch(platform catalog.Platform, arch catalog.Architecture, system, cpu string) bool {
	osKey, archKey := keyReleaseOther, keyReleaseOther
	switch platform {
	case catalog.Windows, catalog.Mac, catalog.Linux:
		osKey = prefixRelease + string(platform)
	}
	if arch == catalog.X64 || arch == catalog.ARM64 {
		archKey = prefixRelease + string(arch)
	}
	return (system == keyReleasePlatform || system == osKey || platform == catalog.AnyOS) &&
		(cpu == keyReleaseArch || cpu == archKey || arch == catalog.AnyArch || arch == catalog.Universal)
}

func (d *catalogUI) gridWidth() float32 {
	w := d.v.layout.Get().width
	if !d.v.categories.narrow() {
		w -= categoryRailWidth + categoryRailGap
	}
	return w
}
func (d *catalogUI) browse() {
	v := d.v
	var cachedView *app.CatalogView
	var terms map[string][]string
	filtered := ui.NewMemoFunc(func() []*app.CatalogItem {
		var out []*app.CatalogItem
		filter := d.filter.Get()
		owned := map[int64]bool{}
		if filter != anyCatalogApp {
			for _, card := range v.cards.Get() {
				owned[card.RepositoryID] = true
			}
		}
		if view := d.view.Get(); view != nil {
			if cachedView != view {
				cachedView = view
				terms = view.MarketSearch()
			}
			system, cpu := d.platform.Get(), d.arch.Get()
			byTarget := system != keyReleasePlatform || cpu != keyReleaseArch
			if byTarget {
				d.refreshed.Get()
			}
			for j := range view.Items {
				i := &view.Items[j]
				if filter != anyCatalogApp && (filter == collectedApp) != owned[i.Package.Repository.NumericID()] {
					continue
				}
				if !i.MatchesMarket(d.query.Get(), terms) {
					continue
				}
				if byTarget && !marketTarget(i.Package, d.releaseFor(i), system, cpu) {
					continue
				}
				out = append(out, i)
			}
		}
		return out
	}, nil)
	counts := ui.NewMemoFunc(func() map[string]int { return marketCounts(filtered.Get()) }, nil)
	rows := ui.NewMemoFunc(func() []*app.CatalogItem {
		id := d.category.Get()
		if id == emptyString {
			return filtered.Get()
		}
		var out []*app.CatalogItem
		for _, i := range filtered.Get() {
			if classFilterID(i.Package.Category) == id {
				out = append(out, i)
			}
		}
		return out
	}, nil)
	ui.Row().Style(pageFill, s.Gap(categoryRailGap)).Children(func() {
		ui.Show(func() bool { return !v.categories.narrow() }, func() {
			ui.Column().Style(surfaceStyle, s.Width(categoryRailWidth), s.Height(s.Fill), s.Padding(dip10), s.Shrink(dip0), s.Radius(dip18)).Children(func() {
				ui.Text(v.tr(keyMarketCategory)).Style(captionStyle, s.Margin(dip6, dip10, dip10))
				scrollView().Style(pageFill).Children(func() {
					item := func(id string, mark marketSymbol) {
						name := mark.name
						active := func() bool { return d.category.Get() == id }
						ui.Button(emptyString).Label(name).Style(quietButtonStyle, rowStyle, s.Height(categoryItemHeight), s.Padding(dip0, dip10), s.Margin(dip1, dip0), s.Gap(dip8), s.Radius(dip10), s.Shrink(dip0), s.When(active, s.Background(navSelectionColor), s.TextColor(accentText))).OnClick(func() { d.category.Set(id) }).Children(func() {
							ui.Icon(icons.Must(mark.icon)).Style(s.Width(dip16), s.Height(dip16), s.Shrink(dip0), s.TextColor(mark.ink), s.When(active, s.TextColor(accentText)))
							ui.Text(name).Style(bodyStyle, flexible, s.SingleLine(true), s.When(active, s.TextColor(accentText))).TooltipTruncated()
							ui.Text(func() string { return fmt.Sprint(counts.Get()[id]) }).Style(captionStyle, s.Font(monospaceFont), s.Shrink(dip0), s.When(active, s.TextColor(accentText)))
						})
					}
					item(emptyString, marketSymbol{iconApps2, s.Palette.TextMuted, v.tr(keyAll)})
					ui.DynamicOn(d.view.Get, func(view *app.CatalogView) {
						if view != nil {
							for _, c := range marketClasses(view) {
								item(classFilterID(c.ID), v.marketSymbol(view, c))
							}
						}
					})
				})
			})
		})
		ui.Column().Style(flexible, s.Height(s.Fill), s.Gap(dip10)).Children(func() {
			d.marketFilters(counts.Get)
			ui.Show(func() bool { return len(rows.Get()) == emptyCount }, func() {
				ui.Text(func() string {
					if view := d.view.Get(); view != nil && len(view.Items) == emptyCount {
						return v.tr(catEmpty)()
					}
					return v.tr(catNone)()
				}).Style(captionStyle)
			})
			d.marketGrid(rows.Get)
		})
	})
}
func (d *catalogUI) marketFilters(counts func() map[string]int) {
	v := d.v
	stack := func() bool {
		return v.categories.narrow() || d.gridWidth() < dip960 || v.language.Get() == languageEnglish && d.gridWidth() < dip1100
	}
	tabs := func() { v.platformTabs(d.platform, d.arch, toolbarTabs) }
	ui.Show(stack, func() { ui.Row().Style(s.Padding(dip0, dip4), s.Shrink(dip0)).Children(tabs) })
	ui.Row().Style(rowStyle, s.Shrink(dip0), s.Padding(dip0, dip4)).Children(func() {
		ui.Show(func() bool { return !stack() }, tabs)
		ui.Show(v.categories.narrow, func() {
			v.categories.menuButton(func() string {
				if id := d.category.Get(); id != emptyString {
					return d.marketCategory(catalog.Package{Category: id})
				}
				return v.tr(catCategories)()
			}, ui.NewSignal(false), func(m *ui.MenuParts) {
				entry := func(id string, mark marketSymbol) {
					selected := id == d.category.Peek()
					if selected {
						mark.ink = accentText
					}
					name := mark.name()
					m.Item().Label(name).Style(menuItemStyle).OnClick(func() { d.category.Set(id) }).Children(func() {
						ui.Icon(icons.Must(mark.icon)).Style(s.Width(dip16), s.Height(dip16), s.Shrink(dip0), s.TextColor(mark.ink))
						ui.Text(name).Style(flexible, s.SingleLine(true)).TooltipTruncated()
						if selected {
							menuCheck()
						}
						ui.Text(fmt.Sprint(counts()[id])).Style(captionStyle, s.Font(monospaceFont), s.Shrink(dip0))
					})
				}
				entry(emptyString, marketSymbol{iconApps2, s.Palette.TextMuted, v.tr(keyAll)})
				view := d.view.Peek()
				for _, c := range marketClasses(view) {
					entry(classFilterID(c.ID), v.marketSymbol(view, c))
				}
			}).Style(s.MaxWidth(dip180))
		})
		ui.Row().Style(searchStyle, flexible, s.Height(dip36), s.Align(s.Center), s.Padding(dip0, dip10), s.Background(panelColor), s.FocusWithin(s.BorderColor(s.Palette.Focus))).Children(func() {
			ui.Icon(icons.Must(iconSearch)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(s.Palette.TextMuted))
			field := ui.TextInput(d.query)
			field.Placeholder(v.tr(keyMarketSearch)).Label(v.tr(keyMarketSearch)).Style(bodyStyle, flexible, s.Height(dip32), s.Background(s.Transparent), s.BorderWidth(float32(dip0)), s.Padding(dip0, dip8))
			v.find[pageMarket] = func() {
				if d.item.Peek() == nil && d.quick.Peek() == nil {
					field.Focus()
					field.SetTextSelection(firstIndex, len([]rune(d.query.Peek())))
				}
			}
			ui.OnCleanup(func() { delete(v.find, pageMarket) })
		})
		ui.Row().Style(hairline, s.Background(panelColor), s.Height(dip36), s.Radius(dip8), s.Padding(dip3), s.Align(s.Center), s.Shrink(dip0)).Children(func() {
			for _, f := range []catalogFilter{anyCatalogApp, missingApp, collectedApp} {
				key := string(f)
				if f == anyCatalogApp {
					key = keyAll
				}
				marketTab(v.tr(key), func() bool { return d.filter.Get() == f }, func() { d.filter.Set(f) })
			}
		})
	})
}

// A whitespace-only ID is invalid in v1. Empty string still means all apps.
const uncategorizedFilter = " "

func classFilterID(id string) string {
	if id == emptyString {
		return uncategorizedFilter
	}
	return id
}

func marketClasses(view *app.CatalogView) []catalog.Category {
	if view == nil {
		return nil
	}
	present := make(map[string]bool)
	for _, item := range view.Items {
		present[item.Package.Category] = true
	}
	var result []catalog.Category
	for _, c := range view.Source.Categories {
		if present[c.ID] {
			result = append(result, c)
		}
	}
	if present[emptyString] {
		result = append(result, catalog.Category{})
	}
	return result
}

func marketCounts(items []*app.CatalogItem) map[string]int {
	counts := map[string]int{emptyString: len(items)}
	for _, item := range items {
		counts[classFilterID(item.Package.Category)]++
	}
	return counts
}
