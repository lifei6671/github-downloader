package ui

import (
	"fmt"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const marketWideToolbar = 1240

// Both filters must match the same file. Older sources may only have profiles.
func marketTarget(p catalog.Package, r *marketRelease, system, cpu string) bool {
	if r != nil && len(r.files) != emptyCount {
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

func marketArchKey(arch catalog.Architecture) string {
	switch key := prefixRelease + string(arch); key {
	case keyReleaseAmd64, keyReleaseArm64, keyReleaseX86, keyReleaseArmv7:
		return key
	}
	return keyReleaseOther
}

func marketSystemKey(platform catalog.Platform) string {
	switch platform {
	case catalog.Windows, catalog.Mac, catalog.Linux, catalog.Android, catalog.IOS:
		return prefixRelease + string(platform)
	}
	return keyReleaseOther
}

func marketTabMatch(platform catalog.Platform, arch catalog.Architecture, system, cpu string) bool {
	return (system == keyReleasePlatform || system == marketSystemKey(platform) || platform == catalog.AnyOS) &&
		(cpu == keyReleaseArch || cpu == marketArchKey(arch) || arch == catalog.AnyArch || arch == catalog.Universal)
}

// GridView compares pointer items even when keys match. Give each cell its own
// copy so keeping one unchanged card does not retain an entire old directory.
func (d *catalogUI) marketCells(previous map[string]*app.CatalogItem, old, view *app.CatalogView) map[string]*app.CatalogItem {
	cells := make(map[string]*app.CatalogItem, len(view.Items))
	for n := range view.Items {
		item := &view.Items[n]
		id, repo := item.Package.ID, item.Package.Repository.NumericID()
		cell := previous[id]
		if cell == nil || !reflect.DeepEqual(cell, item) || !reflect.DeepEqual(old.Repositories[repo], view.Repositories[repo]) {
			cell = new(*item)
		}
		if release := d.snapshots[item]; release != nil {
			d.snapshots[cell] = release
			delete(d.snapshots, item)
		}
		cells[id] = cell
	}
	return cells
}

func (d *catalogUI) browse() {
	v := d.v
	owned := ui.NewMemoFunc(func() map[int64]*library.Card {
		cards := v.cards.Get()
		index := make(map[int64]*library.Card, len(cards))
		for i := range cards {
			if cards[i].RepositoryID != unsetID {
				index[cards[i].RepositoryID] = &cards[i]
			}
		}
		return index
	}, nil)
	matchesTarget := func(item, cell *app.CatalogItem, system, cpu string) bool {
		card := owned.Get()[item.Package.Repository.NumericID()]
		if card == nil || d.marketCardData(cell, card).Latest.RepositoryID == unsetID {
			return marketTarget(cell.Package, d.releaseFor(cell), system, cpu)
		}
		if len(card.Latest.Assets) == emptyCount {
			return marketTarget(item.Package, nil, system, cpu)
		}
		if tracked := d.tracked[item]; tracked != nil {
			return marketTarget(item.Package, &tracked.matched, system, cpu)
		}
		return card.Supports(libraryTarget(system, cpu))
	}
	var cachedView *app.CatalogView
	var cells map[string]*app.CatalogItem
	var terms map[string][]string
	filtered := ui.NewMemoFunc(func() []*app.CatalogItem {
		var out []*app.CatalogItem
		filter := d.filter.Get()
		if view := d.view.Get(); view != nil {
			if cachedView != view {
				cells = d.marketCells(cells, cachedView, view)
				cachedView = view
				terms = view.MarketSearch()
			}
			system, cpu := d.platform.Get(), d.arch.Get()
			byTarget := system != keyReleasePlatform || cpu != keyReleaseArch
			if byTarget {
				d.refreshed.Get()
			}
			for j := range view.Items {
				i := cells[view.Items[j].Package.ID]
				if filter != anyCatalogApp && (filter == collectedApp) != (owned.Get()[i.Package.Repository.NumericID()] != nil) {
					continue
				}
				if !i.MatchesMarket(d.query.Get(), terms) {
					continue
				}
				if byTarget && !matchesTarget(&view.Items[j], i, system, cpu) {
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
		var out []*app.CatalogItem
		for _, i := range filtered.Get() {
			if id == emptyString || classFilterID(i.Package.Category) == id {
				out = append(out, i)
			}
		}
		if len(out) > singleItem {
			d.sortMarket(out, d.order.Get(), owned.Get())
		}
		return out
	}, slices.Equal[[]*app.CatalogItem])
	ui.Row().Style(pageFill, s.Gap(categoryRailGap)).Children(func() {
		ui.Show(func() bool { return !v.categories.narrow() }, func() {
			ui.Column().Style(surfaceStyle, s.Width(categoryRailWidth), s.Height(s.Fill), s.Padding(dip10), s.PaddingRight(scrollTrack), s.Shrink(dip0), s.Radius(dip18)).Children(func() {
				ui.Text(v.tr(keyMarketCategory)).Style(captionStyle, s.Margin(dip6, dip10, dip10))
				scrollView().Style(flexible, insetScrollStyle).Children(func() {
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
			d.marketGrid(rows.Get, owned.Get)
		})
	})
}
func (d *catalogUI) marketFilters(counts func() map[string]int) {
	v := d.v
	stack := func() bool {
		return v.categories.narrow() || v.appGridWidth() < dip1100 || v.language.Get() == languageEnglish && v.appGridWidth() < marketWideToolbar
	}
	tabs := func() { v.platformTabs(d.platform, d.arch, toolbarTabs, nil, false) }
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
