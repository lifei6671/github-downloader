package ui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type catalogUI struct {
	v                                           *desktopShell
	open, busy, remove                          *ui.Signal[bool]
	query, category, platform, address, problem *ui.Signal[string]
	view                                        *ui.Signal[*app.CatalogView]
	preview                                     *ui.Signal[*app.CatalogPreview]
	item                                        *ui.Signal[*app.CatalogItem]
	changes                                     uint64
	stop                                        context.CancelFunc
	serial                                      uint64
}

func (v *desktopShell) libraryViews() {
	d := &catalogUI{v: v, open: ui.NewSignal(false), busy: ui.NewSignal(false), remove: ui.NewSignal(false),
		query: ui.NewSignal(emptyString), category: ui.NewSignal(emptyString), platform: ui.NewSignal(emptyString), address: ui.NewSignal(emptyString), problem: ui.NewSignal(emptyString),
		view: ui.NewSignal[*app.CatalogView](nil), preview: ui.NewSignal[*app.CatalogPreview](nil), item: ui.NewSignal[*app.CatalogItem](nil)}
	v.catalog = d
	ui.Column().Style(pageFill, s.Gap(dip14)).Hidden(d.open).Children(v.applicationGrid)
	ui.Column().Style(pageFill, s.Gap(dip12)).Hidden(func() bool { return !d.open.Get() }).Children(d.body)
	ui.Watch(v.clock.Get, func(_, _ time.Time) {
		if d.open.Peek() && v.app != nil && !d.busy.Peek() && d.changes != v.app.CatalogChanges() {
			d.reload(nil)
		}
	})
}

func (d *catalogUI) enter() {
	d.open.Set(true)
	if d.v.app != nil {
		d.reload(nil)
	}
}
func (d *catalogUI) back() {
	if d.stop != nil {
		d.stop()
	}
	d.serial++
	d.busy.Set(false)
	d.problem.Set(emptyString)
	d.remove.Set(false)
	switch {
	case d.item.Peek() != nil:
		d.item.Set(nil)
	case d.preview.Peek() != nil:
		d.preview.Set(nil)
	default:
		d.open.Set(false)
	}
}
func catalogProblem(err error) string {
	switch {
	case err == nil:
		return emptyString
	case errors.Is(err, github.ErrCatalogIdentity), errors.Is(err, app.ErrCatalogPaused):
		return catIdentity
	case errors.Is(err, catalog.ErrVersion):
		return catUpgrade
	case errors.Is(err, store.ErrCatalogStale), errors.Is(err, catalog.ErrChanged), errors.Is(err, app.ErrCatalogRevision):
		return catStale
	case errors.Is(err, app.ErrCatalogWait), !network.RetryAt(err).IsZero():
		return catLimited
	case errors.Is(err, github.ErrSubscriptionIdentity):
		return catRepo
	case errors.Is(err, library.ErrAlreadyAdded):
		return catAdded
	case errors.Is(err, github.ErrReleaseWithdrawn):
		return catNoRelease
	default:
		return catInvalid
	}
}

// Each operation captures its inputs on the UI thread and publishes a single
// snapshot. Leaving a view invalidates callbacks even if cancellation was late.
func (d *catalogUI) run(fn func(context.Context) (func(), error)) {
	if d.busy.Peek() || d.v.app == nil {
		return
	}
	d.serial++
	serial := d.serial
	d.busy.Set(true)
	d.problem.Set(emptyString)
	ctx, cancel := context.WithCancel(d.v.ctx)
	d.stop = cancel
	d.v.work(func() {
		defer cancel()
		done, err := fn(ctx)
		d.v.post(func() {
			if serial != d.serial {
				return
			}
			d.stop = nil
			d.busy.Set(false)
			d.problem.Set(catalogProblem(err))
			if done != nil {
				done()
			}
		})
	})
}
func (d *catalogUI) reload(action func(context.Context) error) {
	a := d.v.app
	previous := d.problem.Peek()
	d.run(func(ctx context.Context) (func(), error) {
		var err error
		if action != nil {
			err = action(ctx)
		}
		revision := a.CatalogChanges()
		view, readErr := a.CatalogView(ctx)
		if readErr != nil && !errors.Is(readErr, sql.ErrNoRows) {
			return nil, readErr
		}
		return func() {
			if action == nil {
				d.problem.Set(previous)
			}
			d.changes = revision
			d.remove.Set(false)
			if view.Binding.ID == unsetID {
				d.view.Set(nil)
				d.item.Set(nil)
				d.query.Set(emptyString)
				d.category.Set(emptyString)
				d.platform.Set(emptyString)
			} else {
				d.preview.Set(nil)
				d.update(&view)
			}
		}, err
	})
}
func (d *catalogUI) update(view *app.CatalogView) {
	if !slices.ContainsFunc(view.Source.Categories, func(c catalog.Category) bool { return c.ID == d.category.Peek() }) {
		d.category.Set(emptyString)
	}
	d.view.Set(view)
	if prev := d.item.Peek(); prev != nil {
		j := slices.IndexFunc(view.Items, func(i app.CatalogItem) bool { return i.Package.ID == prev.Package.ID })
		switch {
		case j < emptyCount:
			d.item.Set(nil)
			d.problem.Set(catStale)
		case view.Items[j].Package.Hash() != prev.Package.Hash():
			d.item.Set(&view.Items[j])
			d.problem.Set(catStale)
		}
	}
}
func (d *catalogUI) body() {
	v := d.v
	line(func() {
		ui.Button(v.tr(catBack)).Style(controlStyle).OnClick(d.back)
		ui.Text(v.tr(catTitle)).Style(pageTitleStyle)
		space()
		ui.Show(d.busy, func() { ui.Spinner().Label(v.tr(catLoading)) })
		ui.Show(func() bool { return d.view.Get() != nil && d.item.Get() == nil }, d.actions)
	})
	ui.Show(func() bool { return d.problem.Get() != emptyString }, func() {
		ui.Text(func() string { return v.tr(d.problem.Get())() }).Style(labelStyle, s.TextColor(s.Palette.Danger))
	})
	ui.Show(func() bool { return d.view.Get() == nil }, d.add, d.browse)
}
func (d *catalogUI) actions() {
	v := d.v
	ui.Show(d.remove, func() {
		ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { d.remove.Set(false) })
		ui.Button(v.tr(catConfirmRemove)).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(d.busy).OnClick(func() {
			b := d.view.Peek().Binding
			d.reload(func(ctx context.Context) error { return v.app.ChangeCatalog(ctx, b, true) })
		})
	}, func() {
		ui.Button(v.tr(catRemove)).Style(controlStyle).Disabled(d.busy).OnClick(func() { d.remove.Set(true) })
		ui.Button(func() string {
			if d.view.Get().Binding.Enabled {
				return v.tr(catPause)()
			}
			return v.tr(catResume)()
		}).Style(controlStyle).Disabled(d.busy).OnClick(func() {
			b := d.view.Peek().Binding
			d.reload(func(ctx context.Context) error { return v.app.ChangeCatalog(ctx, b, false) })
		})
		ui.Button(v.tr(keyRefreshPage)).Style(primaryStyle).Disabled(d.busy).OnClick(func() { d.reload(func(ctx context.Context) error { return v.app.RefreshCatalog(ctx, true) }) })
	})
}
func (d *catalogUI) add() {
	v := d.v
	ui.Column().Style(panelStyle, s.Padding(dip20), s.Gap(dip14)).Children(func() {
		ui.Text(v.tr(catIntro)).Style(headingStyle)
		ui.DynamicOn(d.preview.Get, func(preview *app.CatalogPreview) {
			if preview == nil {
				submit := func() {
					input := d.address.Peek()
					d.run(func(ctx context.Context) (func(), error) {
						p, e := v.app.PreviewCatalog(ctx, input)
						if e != nil {
							return nil, e
						}
						return func() { d.preview.Set(&p) }, nil
					})
				}
				line(func() {
					ui.TextInput(d.address).Placeholder(v.tr(catHint)).OnTextKey(formKeys(submit, nil)).Label(v.tr(catHint)).Style(searchStyle, flexible).Disabled(d.busy)
					ui.Button(v.tr(catProject)).Style(controlStyle).Disabled(d.busy).OnClick(func() { d.address.Set(github.ProjectCatalog); submit() })
					ui.Button(v.tr(catPreview)).Style(primaryStyle).Disabled(func() bool { return d.busy.Get() || strings.TrimSpace(d.address.Get()) == emptyString }).OnClick(submit)
				})
				return
			}
			ui.Text(preview.Source.Name + tripleSpace + preview.Repository()).Style(headingStyle).TooltipTruncated()
			ui.Text(preview.Source.Description).Style(bodyStyle)
			line(func() {
				ui.Text(func() string { return fmt.Sprintf(v.tr(catSummary)(), preview.Revision, len(preview.Packages)) }).Style(captionStyle, flexible)
				ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(d.back)
				ui.Button(v.tr(catSubscribe)).Style(primaryStyle).Disabled(d.busy).OnClick(func() { d.reload(func(ctx context.Context) error { return v.app.ConfirmCatalog(ctx, *preview) }) })
			})
		})
	})
}
func (d *catalogUI) browse() {
	v := d.v
	ui.Column().Style(pageFill, s.Gap(dip10)).Hidden(func() bool { return d.item.Get() != nil }).Children(func() {
		ui.DynamicOn(d.view.Get, func(view *app.CatalogView) {
			if view == nil {
				return
			}
			b := view.Binding
			ui.Row().Style(panelStyle, s.Padding(dip12, dip16), s.Align(s.Center), s.Gap(dip10)).Children(func() {
				ui.Text(view.Source.Name).Style(headingStyle, flexible).Tooltip(b.Name)
				ui.Text(func() string { return fmt.Sprintf(v.tr(catSummary)(), b.Revision, len(view.Items)) }).Style(labelStyle)
				state := catCheck
				switch b.Reason {
				case github.ErrCatalogIdentity.Error():
					state = catIdentity
				case catalog.ErrVersion.Error():
					state = catUpgrade
				case emptyString:
				default:
					state = catRetained
				}
				ui.Text(func() string {
					if state != catCheck {
						return v.tr(state)()
					}
					return fmt.Sprintf(v.tr(state)(), date(b.Success))
				}).Style(captionStyle, s.SingleLine(true), s.Shrink(flexUnit)).TooltipTruncated()
			})
		})
		line(func() {
			ui.TextInput(d.query).Placeholder(v.tr(catSearch)).Label(v.tr(catSearch)).Style(searchStyle, flexible)
			v.categories.menuButton(func() string {
				if x := d.view.Get(); x != nil {
					for _, c := range x.Source.Categories {
						if c.ID == d.category.Get() {
							return c.Name
						}
					}
				}
				return v.tr(catCategories)()
			}, ui.NewSignal(false), func(m *ui.MenuParts) {
				menuAction(m, v.tr(catCategories)(), iconApps2).OnClick(func() { d.category.Set(emptyString) })
				for _, c := range d.view.Peek().Source.Categories {
					menuAction(m, c.Name, iconBox3).OnClick(func() { d.category.Set(c.ID) })
				}
			}).Style(s.Width(dip180))
			v.categories.menuButton(func() string {
				if d.platform.Get() == emptyString {
					return v.tr(catPlatforms)()
				}
				return platformLabel(catalog.Platform(d.platform.Get()))
			}, ui.NewSignal(false), func(m *ui.MenuParts) {
				menuAction(m, v.tr(catPlatforms)(), iconApps2).OnClick(func() { d.platform.Set(emptyString) })
				for _, os := range []catalog.Platform{catalog.Windows, catalog.Mac, catalog.Linux, catalog.Android, catalog.IOS, catalog.OtherOS} {
					menuAction(m, platformLabel(os), iconBox3).OnClick(func() { d.platform.Set(string(os)) })
				}
			}).Style(s.Width(dip130))
		})
		rows := ui.NewMemoFunc(func() []*app.CatalogItem {
			var items []*app.CatalogItem
			if view := d.view.Get(); view != nil {
				for i := range view.Items {
					item := &view.Items[i]
					if item.Matches(d.query.Get(), d.category.Get(), catalog.Platform(d.platform.Get())) {
						items = append(items, item)
					}
				}
			}
			return items
		}, nil)
		ui.Show(func() bool { return len(rows.Get()) == emptyCount }, func() {
			ui.Text(func() string {
				if view := d.view.Get(); view != nil && len(view.Items) == emptyCount {
					return v.tr(catEmpty)()
				}
				return v.tr(catNone)()
			}).Style(captionStyle)
		})
		list := ui.List(rows.Get, func(i *app.CatalogItem) *app.CatalogItem { return i }, func(i *app.CatalogItem, _ ui.ListRow) {
			p := i.Package
			ui.Button(emptyString).Label(p.Name).Style(quietButtonStyle, rowStyle, s.Height(dip72), s.Padding(dip8, dip16)).OnClick(func() { d.item.Set(i) }).Children(func() {
				ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
					ui.Text(p.Name).Style(headingStyle).TooltipTruncated()
					ui.Text(p.Repository.Owner+pathSlash+p.Repository.Name+tripleSpace+p.Description).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
				})
				ui.Text(func() string { return d.version(i.Display) }).Style(labelStyle, s.TextColor(accentText), s.SingleLine(true), s.MaxWidth(dip205)).TooltipTruncated()
			})
		}).EstimatedRowHeight(dip72).RowStyle(s.Of(s.Padding(dip0), s.Background(s.Transparent), s.TextColor(s.Palette.Text))).Style(panelStyle, pageFill, s.Padding(dip6))
		verticalScroll(list.Element)
	})
	ui.DynamicOn(d.item.Get, func(i *app.CatalogItem) {
		if i != nil {
			d.detail(i)
		}
	})
}
func (d *catalogUI) version(display catalog.Display) string {
	if display.Release != nil {
		return fmt.Sprintf(d.v.tr(catVersion)(), display.Release.Tag)
	}
	if display.Status == catalog.NoRelease {
		return d.v.tr(catNoRelease)()
	}
	return d.v.tr(catUnavailable)()
}

const (
	catalogWindows = "Windows"
	catalogMac     = "macOS"
	catalogLinux   = "Linux"
	catalogAndroid = "Android"
	catalogIOS     = "iOS"
)

func platformLabel(p catalog.Platform) string {
	switch p {
	case catalog.Windows:
		return catalogWindows
	case catalog.Mac:
		return catalogMac
	case catalog.Linux:
		return catalogLinux
	case catalog.Android:
		return catalogAndroid
	case catalog.IOS:
		return catalogIOS
	}
	return string(p)
}
