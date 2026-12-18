package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
)

type catalogFilter string

const (
	anyCatalogApp catalogFilter = catSeenApps
	downloadedApp catalogFilter = catHistoryApps
	collectedApp  catalogFilter = catLibraryApps
	missingApp    catalogFilter = catPendingApps
)

type catalogPage struct {
	filter                          catalogFilter
	query, category, platform, item string
	selected                        map[string]string
	first                           int
}

const shortDigest = 8
const catalogJSON = "json"

func (d *catalogUI) sourceMenu() {
	v := d.v
	v.categories.menuButton(v.tr(catSources), ui.NewSignal(false), func(m *ui.MenuParts) {
		menuAction(m, v.tr(catEditSource)(), iconEdit).OnClick(func() { d.editCatalog(nil) })
		menuAction(m, v.tr(catIntro)(), iconApps2).OnClick(func() { d.startAdd(unsetID) })
		if view := d.view.Peek(); view != nil && (view.Binding.Local || !view.Binding.Enabled) {
			menuAction(m, v.tr(catBindSource)(), iconBox3).OnClick(func() { d.startAdd(d.current) })
		}
		if view := d.view.Peek(); view != nil && !view.Binding.Local && view.Binding.Name != emptyString {
			menuAction(m, v.tr(catShareAddress)(), iconClipboard).OnClick(func() { v.window.WriteClipboard(sourceURL + view.Binding.Name) })
		}
		for _, b := range d.sources {
			name := b.Name
			if b.Local {
				name = fmt.Sprint(v.tr(catLocalCopy)(), tripleSpace, name, tripleSpace, b.Revision, tripleSpace, b.Hash[:min(len(b.Hash), shortDigest)])
			}
			menuAction(m, name, iconBox3).OnClick(func() { d.switchSource(b.ID) })
		}
	}).Disabled(d.busy)
}
func (d *catalogUI) remember() {
	if d.view.Peek() == nil {
		return
	}
	state := catalogPage{filter: d.filter.Peek(), query: d.query.Peek(), category: d.category.Peek(), platform: d.platform.Peek(), selected: d.selected.Peek()}
	if d.scroll != nil {
		state.first = d.scroll()
	}
	if i := d.item.Peek(); i != nil {
		state.item = i.Package.ID
	}
	d.states[d.current] = state
}
func (d *catalogUI) startAdd(id int64) {
	d.remember()
	d.bind = id
	d.adding = true
	d.batch.Set(nil)
	d.item.Set(nil)
	d.preview.Set(nil)
	d.view.Set(nil)
	d.address.Set(emptyString)
	d.problem.Set(emptyString)
	d.result.Set(emptyString)
}
func (d *catalogUI) switchSource(id int64) {
	d.remember()
	d.item.Set(nil)
	d.view.Set(nil)
	d.batch.Set(nil)
	d.preview.Set(nil)
	d.adding = false
	d.current = id
	d.result.Set(emptyString)
	d.reload(nil)
}
func (d *catalogUI) applyPage(id int64, view *app.CatalogView) {
	switchPage := id != d.current || d.view.Peek() == nil
	state := d.states[id]
	if !switchPage {
		state.selected = d.selected.Peek()
	} else {
		d.current = id
		d.item.Set(nil)
		d.query.Set(state.query)
		d.category.Set(state.category)
		d.platform.Set(state.platform)
		if state.filter == emptyString {
			state.filter = anyCatalogApp
		}
		d.filter.Set(state.filter)
	}
	picks := map[string]string{}
	for n, i := range view.Items {
		if h := state.selected[i.Package.ID]; h != emptyString && h == i.Package.Hash() {
			picks[i.Package.ID] = h
		}
		if switchPage && state.item == i.Package.ID {
			d.item.Set(&view.Items[n])
		}
	}
	d.selected.Set(picks)
	if switchPage {
		d.v.post(func() {
			if d.current == id && d.restore != nil {
				d.restore(state.first)
			}
		})
	}
}
func (d *catalogUI) openFile(id int64) {
	v := d.v
	title := v.tr(catLocalFile)()
	d.run(func(ctx context.Context) (func(), error) {
		paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: *v.win, Title: title, Filters: []mygo.FileFilter{{Name: catalogJSON, Extensions: []string{catalogJSON}}}})
		if e != nil || len(paths) == emptyCount {
			return nil, e
		}
		p, e := v.app.PreviewFile(ctx, paths[firstIndex], id)
		if e != nil {
			return nil, e
		}
		if p.ExistingID != unsetID {
			return func() { d.switchSource(p.ExistingID) }, app.ErrExistingCatalog
		}
		return func() { d.startAdd(unsetID); d.preview.Set(&p) }, nil
	})
}
func (d *catalogUI) toggle(p catalog.Package, on bool) {
	picks := maps.Clone(d.selected.Peek())
	if on {
		picks[p.ID] = p.Hash()
	} else {
		delete(picks, p.ID)
	}
	d.selected.Set(picks)
}
func (d *catalogUI) selectionBar(rows func() []*app.CatalogItem) {
	v := d.v
	line(func() {
		v.categories.menuButton(func() string { return v.tr(string(d.filter.Get()))() }, ui.NewSignal(false), func(m *ui.MenuParts) {
			for _, k := range []catalogFilter{anyCatalogApp, collectedApp, downloadedApp, missingApp} {
				menuAction(m, v.tr(string(k))(), iconApps2).OnClick(func() { d.filter.Set(k) })
			}
		}).Disabled(d.busy)
		ui.Button(v.tr(catPickAll)).Style(controlStyle).Disabled(d.busy).OnClick(func() {
			picks := maps.Clone(d.selected.Peek())
			for _, i := range rows() {
				picks[i.Package.ID] = i.Package.Hash()
			}
			d.selected.Set(picks)
		})
		ui.Button(v.tr(catPickNone)).Style(controlStyle).Disabled(d.busy).OnClick(func() { d.selected.Set(map[string]string{}) })
		space()
		v.categories.menuButton(func() string { return v.categories.name(d.target.Get()) }, ui.NewSignal(false), func(m *ui.MenuParts) {
			menuAction(m, v.categories.name(uncategorizedID), iconApps2).OnClick(func() { d.target.Set(uncategorizedID) })
			for _, c := range v.categories.list.Peek() {
				menuAction(m, c.Name, iconBox3).OnClick(func() { d.target.Set(c.ID) })
			}
		}).Style(s.MaxWidth(dip180)).Disabled(d.busy)
		ui.Button(func() string { return fmt.Sprintf(v.tr(catCollect)(), len(d.selected.Get())) }).Style(primaryStyle).Disabled(func() bool { return d.busy.Get() || len(d.selected.Get()) == emptyCount }).OnClick(func() {
			id, picks, category := d.current, d.selected.Peek(), d.target.Peek()
			d.run(func(ctx context.Context) (func(), error) {
				p, e := v.app.PreviewImport(ctx, id, picks, category)
				if e != nil {
					return nil, e
				}
				return func() { d.batch.Set(&p) }, nil
			})
		})
	})
}
func (d *catalogUI) review(p *app.CatalogImport) {
	v := d.v
	line(func() {
		ui.Text(v.categories.name(p.Category)).Style(headingStyle, flexible)
		ui.Button(v.tr(catConfirmBatch)).Style(primaryStyle).Disabled(func() bool { return d.busy.Get() || len(p.New)+len(p.Restore) == emptyCount }).OnClick(func() {
			d.run(func(ctx context.Context) (func(), error) {
				r, e := v.app.CommitImport(ctx, *p)
				return func() {
					d.batch.Set(nil)
					d.result.Set(fmt.Sprintf(v.tr(catBatchDone)(), r.Added, r.Skipped, r.Conflicts, r.Failed, r.Canceled))
					if e == nil {
						d.selected.Set(map[string]string{})
					}
				}, e
			})
		})
	})
	scrollView().Style(pageFill).Children(func() {
		for _, group := range []struct {
			key    string
			values []string
		}{{keyAddApp, p.New}, {catRestoring, p.Restore}, {catSkipping, p.Existing}, {catBlocked, p.Conflicts}, {catBlocked, p.Failed}} {
			if len(group.values) > emptyCount {
				ui.Text(v.tr(group.key)).Style(headingStyle)
				ui.Text(strings.Join(group.values, catalogSeparator)).Style(bodyStyle)
			}
		}
	})
}
func (d *catalogUI) compare(key string) {
	v := d.v
	rows := ui.NewSignal[*[]app.CatalogAlternative](nil)
	ui.Button(v.tr(catCompare)).Style(controlStyle).Disabled(d.busy).OnClick(func() {
		if rows.Peek() != nil {
			rows.Set(nil)
			return
		}
		d.run(func(ctx context.Context) (func(), error) {
			data, e := v.app.CompareCatalog(ctx, key)
			return func() { rows.Set(&data) }, e
		})
	})
	ui.DynamicOn(rows.Get, func(records *[]app.CatalogAlternative) {
		if records == nil {
			return
		}
		data := *records
		for _, r := range data {
			state := catDeclared
			if r.Item.Verified {
				state = catVerified
			}
			line(func() {
				ui.Text(r.Source.Name+tripleSpace+r.Publisher).Style(labelStyle, flexible).TooltipTruncated()
				ui.Text(v.tr(state)).Style(captionStyle)
				ui.Text(func() string { return d.version(r.Item.Display) }).Style(labelStyle)
			})
			ui.Text(fmt.Sprint(r.Source.Revision, tripleSpace, r.Item.Display.Observed)).Style(captionStyle)
			rules, _ := json.Marshal(r.Item.Package.Policy)
			ui.Text(string(rules)).Style(captionStyle)
			for _, profile := range r.Item.Package.Profiles {
				b, _ := json.Marshal(profile)
				ui.Text(string(b)).Style(captionStyle)
			}
			for _, result := range r.Item.Display.Profiles {
				ui.Text(result.ID + tripleSpace + d.status(result)).Style(labelStyle)
				for _, file := range result.Assets {
					ui.Text(file.Name).Style(captionStyle)
				}
			}
		}
	})
}
