package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

type catalogHistory struct {
	rows []github.Release
	page int
	more bool
}

const catalogSeparator = ", "

func (d *catalogUI) status(result catalog.Result) string {
	switch result.Status {
	case catalog.Ambiguous:
		return d.v.tr(catAmbiguous)()
	case catalog.NoMatch:
		return d.v.tr(catNoMatch)()
	case catalog.NoRule:
		return d.v.tr(catNoRule)()
	}
	return fmt.Sprintf(d.v.tr(catCount)(), result.Count)
}
func (d *catalogUI) detail(i *app.CatalogItem) {
	v := d.v
	p := i.Package
	c := app.CatalogChoice{SourceID: d.view.Peek().Binding.ID, PackageID: p.ID, Hash: p.Hash()}
	verified := ui.NewSignal(i.Verified)
	added := ui.NewSignal(false)
	plan := ui.NewSignal[*app.CatalogPlan](nil)
	history := ui.NewSignal[*catalogHistory](nil)
	load := func(choice app.CatalogChoice) {
		plan.Set(nil)
		history.Set(nil)
		d.run(func(ctx context.Context) (func(), error) {
			data, err := v.app.PreviewCatalogDownload(ctx, choice)
			if err != nil {
				return nil, err
			}
			return func() { verified.Set(true); plan.Set(&data) }, nil
		})
	}
	page := func(n int) {
		plan.Set(nil)
		d.run(func(ctx context.Context) (func(), error) {
			rows, more, e := v.app.CatalogHistory(ctx, c, n)
			if e != nil {
				return nil, e
			}
			return func() { verified.Set(true); history.Set(&catalogHistory{rows, n, more}) }, nil
		})
	}
	scrollView().Style(pageFill).Children(func() {
		ui.Column().Style(panelStyle, s.Padding(dip16), s.Gap(dip12)).Children(func() {
			line(func() {
				ui.Text(p.Name).Style(dialogTitleStyle, flexible, s.SingleLine(true)).TooltipTruncated()
				ui.Text(func() string {
					if verified.Get() {
						return v.tr(catVerified)()
					}
					return v.tr(catDeclared)()
				}).Style(captionStyle)
				inLibrary := func() bool {
					if added.Get() {
						return true
					}
					if !verified.Get() {
						return false
					}
					return slices.ContainsFunc(v.cards.Get(), func(card library.Card) bool { return fmt.Sprint(card.RepositoryID) == p.Repository.ID })
				}
				ui.Button(func() string {
					if inLibrary() {
						return v.tr(catAdded)()
					}
					return v.tr(keyAddApp)()
				}).Style(controlStyle).Disabled(func() bool { return d.busy.Get() || inLibrary() }).OnClick(func() {
					d.run(func(ctx context.Context) (func(), error) {
						err := v.app.AddCatalogApp(ctx, c, uncategorizedID)
						if err != nil && !errors.Is(err, library.ErrAlreadyAdded) {
							return nil, err
						}
						return func() { added.Set(true); verified.Set(true) }, nil
					})
				})
			})
			ui.Text(p.Repository.Owner+pathSlash+p.Repository.Name+tripleSpace+strings.Join(p.Tags, catalogSeparator)).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			if p.Description != emptyString {
				ui.Text(p.Description).Style(bodyStyle)
			}
			ui.DynamicOn(d.view.Get, func(view *app.CatalogView) {
				if view == nil {
					return
				}
				current := i
				for j := range view.Items {
					if view.Items[j].Package.ID == p.ID {
						current = &view.Items[j]
						break
					}
				}
				line(func() {
					ui.Text(func() string { return d.version(current.Display) }).Style(headingStyle, flexible).TooltipTruncated()
					ui.Text(func() string { return fmt.Sprintf(v.tr(catObserved)(), current.Display.Observed) }).Style(captionStyle)
				})
				if p.Policy.Mode == catalog.Pinned {
					ui.Text(func() string { return fmt.Sprintf(v.tr(catPinned)(), p.Policy.Tag) }).Style(labelStyle)
				}
				for _, r := range current.Display.Profiles {
					name := r.ID
					for _, profile := range p.Profiles {
						if profile.ID == r.ID {
							name = profile.Name
							break
						}
					}
					line(func() {
						ui.Text(name).Style(labelStyle, flexible, s.SingleLine(true)).TooltipTruncated()
						ui.Text(func() string { return d.status(r) + tripleSpace + r.Group }).Style(captionStyle, s.SingleLine(true), s.MaxWidth(dip300)).TooltipTruncated()
					})
					for _, file := range r.Assets {
						ui.Text(file.Name+tripleSpace+size(file.Size)).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
					}
				}
				ui.Button(v.tr(catExportOne)).Style(controlStyle).Disabled(d.busy).OnClick(func() { d.editCatalog(i) })
				d.compare(p.ID)
			})
			preferenceDivider()
			recommended := emptyString
			for _, candidate := range p.Profiles {
				if candidate.OS != catalog.AnyOS && string(candidate.OS) != runtime.GOOS {
					continue
				}
				if candidate.Arch != catalog.AnyArch && candidate.Arch != catalog.Universal && string(candidate.Arch) != runtime.GOARCH {
					continue
				}
				if recommended != emptyString {
					recommended = emptyString
					break
				}
				recommended = candidate.ID
			}
			profile := ui.NewSignal(recommended)
			line(func() {
				v.categories.menuButton(func() string {
					for _, p := range p.Profiles {
						if p.ID == profile.Get() {
							return p.Name
						}
					}
					return v.tr(catAll)()
				}, ui.NewSignal(false), func(m *ui.MenuParts) {
					choose := func(id string) { profile.Set(id); plan.Set(nil); history.Set(nil) }
					menuAction(m, v.tr(catAll)(), iconApps2).OnClick(func() { choose(emptyString) })
					for _, f := range p.Profiles {
						menuAction(m, f.Name, iconBox3).OnClick(func() { choose(f.ID) })
					}
				}).Style(s.Width(dip205)).Disabled(d.busy)
				space()
				if p.Policy.Mode != catalog.Pinned {
					ui.Button(v.tr(catHistory)).Style(controlStyle).Disabled(d.busy).OnClick(func() { page(singleItem) })
				}
				ui.Button(v.tr(catLive)).Style(primaryStyle).Disabled(d.busy).OnClick(func() { choice := c; choice.Profile = profile.Peek(); load(choice) })
			})
			ui.DynamicOn(history.Get, func(h *catalogHistory) {
				if h == nil {
					return
				}
				for _, r := range h.rows {
					ui.Button(r.Tag).Style(controlStyle, s.Width(s.Fill)).Disabled(d.busy).OnClick(func() { choice := c; choice.History = r.ID; choice.Profile = profile.Peek(); load(choice) })
				}
				line(func() {
					ui.Button(v.tr(catPrevious)).Style(controlStyle).Disabled(func() bool { return d.busy.Get() || h.page <= singleItem }).OnClick(func() { page(h.page - singleItem) })
					if len(h.rows) == emptyCount {
						ui.Text(v.tr(catNoRelease)).Style(captionStyle)
					}
					space()
					ui.Button(v.tr(catNext)).Style(controlStyle).Disabled(func() bool { return d.busy.Get() || !h.more }).OnClick(func() { page(h.page + singleItem) })
				})
			})
			ui.DynamicOn(plan.Get, func(data *app.CatalogPlan) {
				if data != nil {
					d.files(i, *data, func() { plan.Set(nil) })
				}
			})
		})
	})
}
func differs(display catalog.Display, plan app.CatalogPlan) bool {
	if display.Release == nil || display.Release.Tag != plan.Tag || display.Release.ID != fmt.Sprint(plan.ReleaseID) {
		return true
	}
	if plan.Choice.Profile == emptyString {
		return false
	}
	for _, r := range display.Profiles {
		if r.ID != plan.Choice.Profile {
			continue
		}
		if r.Group != plan.Result.Group || r.Count != plan.Result.Count || r.Status != plan.Result.Status {
			return true
		}
		for _, sample := range r.Assets {
			if !slices.ContainsFunc(plan.Files, func(f app.CatalogFile) bool {
				return len(f.Rules) != emptyCount && fmt.Sprint(f.Asset.ID) == sample.ID && f.Asset.Name == sample.Name && f.Asset.Size == sample.Size
			}) {
				return true
			}
		}
		return false
	}
	return true
}

func (d *catalogUI) files(i *app.CatalogItem, p app.CatalogPlan, closePlan func()) {
	v := d.v
	selected := ui.NewSet[int64]()
	line(func() {
		ui.Text(func() string { return fmt.Sprintf(v.tr(catOfficial)(), p.Tag) }).Style(headingStyle, flexible).TooltipTruncated()
		ui.Text(func() string { return fmt.Sprintf(v.tr(catFiles)(), len(p.Files)) }).Style(labelStyle)
		ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(d.busy).OnClick(closePlan)
	})
	if differs(i.Display, p) {
		ui.Text(v.tr(catDifference)).Style(labelStyle, s.TextColor(accentText))
	}
	if p.Choice.Profile != emptyString {
		ui.Text(func() string {
			return fmt.Sprintf(v.tr(catGroup)(), orDash(p.Origin.Group)) + tripleSpace + d.status(p.Result)
		}).Style(captionStyle)
	}
	if len(p.Files) == emptyCount {
		ui.Text(v.tr(catNoFiles)).Style(bodyStyle)
		return
	}
	files := slices.Clone(p.Files)
	slices.SortStableFunc(files, func(x, y app.CatalogFile) int { return len(y.Rules) - len(x.Rules) })
	list := ui.List(func() []app.CatalogFile { return files }, func(f app.CatalogFile) int64 { return f.Asset.ID }, func(f app.CatalogFile, _ ui.ListRow) {
		id := f.Asset.ID
		checked := ui.NewSignal(selected.Has(id))
		ui.Checkbox(checked, emptyString).Label(f.Asset.Name).Disabled(d.busy).OnChange(func() { selected.Set(id, checked.Peek()) }).Style(rowStyle, s.Padding(dip8), s.Height(dip72)).Children(func() {
			ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
				ui.Text(f.Asset.Name).Style(labelStyle, s.SingleLine(true)).TooltipTruncated()
				ui.Text(func() string {
					reason := v.tr(catManual)()
					if len(f.Rules) > emptyCount {
						reason = fmt.Sprintf(v.tr(catMatch)(), strings.Join(f.Rules, catalogSeparator))
					} else if len(f.Conflicts) > emptyCount {
						reason = v.tr(catAmbiguous)()
					}
					digest := v.tr(catNoDigest)()
					if f.Asset.SHA256() != emptyString {
						digest = v.tr(catDigest)()
					}
					if f.Expected != emptyString {
						digest += tripleSpace + v.tr(catLock)()
					}
					return reason + tripleSpace + digest
				}).Style(captionStyle, s.SingleLine(true)).Tooltip(f.Asset.SHA256() + lineBreak + f.Expected)
			})
			ui.Text(size(f.Asset.Size)).Style(labelStyle)
		})
	}).EstimatedRowHeight(dip72).Style(s.Width(s.Fill), s.Height(min(dip300, float32(len(files))*dip72+dip12)), s.Padding(dip0))
	verticalScroll(list.Element)
	line(func() {
		ui.Text(func() string {
			var total int64
			for _, file := range p.Files {
				if selected.Has(file.Asset.ID) {
					total += file.Asset.Size
				}
			}
			return fmt.Sprintf(v.tr(catSelection)(), selected.Len(), size(total))
		}).Style(labelStyle, flexible)
		ui.Button(v.tr(keyDownload)).Style(primaryStyle).Disabled(func() bool { return selected.Len() == emptyCount || d.busy.Get() }).OnClick(func() {
			ids := selected.PeekKeys()
			title := v.tr(catDestination)()
			preferred := v.prefs.Peek().Directory
			origin := v.navigation
			d.run(func(ctx context.Context) (func(), error) {
				dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{DefaultPath: pickerDirectory(preferred, systemDownloads), Directory: true, CreateDirectories: true, Title: title, Parent: *v.win})
				if err != nil || len(dirs) == emptyCount || ctx.Err() != nil {
					return nil, err
				}
				result, err := v.app.EnqueueCatalog(ctx, p, ids, dirs[firstIndex])
				// Admitted tasks survive a view change and must always be dispatched.
				v.post(func() {
					v.refreshTasks(false)
					for _, task := range result.Added {
						v.resume(task.ID)
					}
					if len(result.Added) > emptyCount && err == nil && origin == v.navigation && d.open.Peek() && d.item.Peek() == i {
						v.showDownloads()
					}
					if result.Skipped > emptyCount {
						v.notice(keyAlreadyQueued)
					}
				})
				return func() {
					if err == nil {
						closePlan()
						return
					}
					if len(result.Failed) > emptyCount {
						var names []string
						for _, item := range result.Failed {
							names = append(names, item.Name)
						}
						v.alert(fmt.Sprintf(v.tr(catFailed)(), strings.Join(names, catalogSeparator)) + lineBreak + errorText(v.language.Get(), err, false))
						d.problem.Set(emptyString)
					} else if errors.Is(err, catalog.ErrChanged) || errors.Is(err, github.ErrSubscriptionIdentity) {
						closePlan()
					}
				}, err
			})
		})
	})
}
func (v *desktopShell) catalogLabel(data string, locked bool) string {
	var o app.CatalogOrigin
	if data == emptyString || json.Unmarshal([]byte(data), &o) != nil {
		return emptyString
	}
	label := fmt.Sprintf(v.tr(catSource)(), o.Source, o.Revision)
	if locked {
		label += tripleSpace + v.tr(catLocked)()
	}
	return label
}
