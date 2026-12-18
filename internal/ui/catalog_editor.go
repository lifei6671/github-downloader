package ui

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

type catalogEditor struct {
	d           *catalogUI
	draft       *app.AuthorDraft
	listing     []store.Draft
	version     *ui.Signal[int]
	active      string
	plan        *app.ExportPlan
	written     bool
	refresh     *ui.Signal[bool]
	address     *ui.Signal[string]
	samples     *catalog.Samples
	suggestion  *catalog.Profile
	sampleIndex int
	picked      map[int64]bool
	choices     []sourcePick
	stars       *library.StarPreview
	more        bool
	dirty       bool
	selected    map[string]bool
	issues      []string
}
type sourcePick struct {
	id             int64
	repo, category string
	selected       *ui.Signal[bool]
}

const (
	editorDecimal  = 10
	draftDirectory = "registry"
	sourceURL      = "https://github.com/"
)

func (d *catalogUI) editCatalog(item *app.CatalogItem) {
	e := &catalogEditor{d: d, version: ui.NewSignal(emptyCount), refresh: ui.NewSignal(false), address: ui.NewSignal(emptyString)}
	d.result.Set(emptyString)
	d.problem.Set(emptyString)
	d.author.Set(e)
	if item == nil {
		e.list()
		return
	}
	tree := catalog.Tree{Source: d.view.Peek().Source, Packages: []catalog.Package{item.Package}}
	copy := app.NewDraft(tree).Subset(map[string]bool{item.Package.ID: true})
	copy.Tree.Name = item.Package.Name
	copy.Tree.Publisher = emptyString
	copy.Tree.Description = emptyString
	e.draft = &copy
	e.issues = nil
	e.dirty = true
	e.redraw()
}
func (e *catalogEditor) redraw() { e.version.Set(e.version.Peek() + singleItem) }
func (e *catalogEditor) changed() {
	e.issues = nil
	e.dirty = true
	e.d.result.Set(emptyString)
	e.plan = nil
	e.suggestion = nil
	if e.samples != nil {
		e.resetSamples()
		e.redraw()
	}
}
func (e *catalogEditor) resetSamples() {
	e.samples = nil
	e.suggestion = nil
	e.sampleIndex = firstIndex
	e.picked = map[int64]bool{}
}
func (e *catalogEditor) fork(next app.AuthorDraft) {
	if !e.dirty {
		e.set(next)
		return
	}
	original := *e.draft
	e.d.run(func(ctx context.Context) (func(), error) {
		if _, err := e.d.v.app.SaveDraft(ctx, original); err != nil {
			return nil, err
		}
		return func() { e.set(next) }, nil
	})
}
func (e *catalogEditor) set(d app.AuthorDraft) {
	e.issues = nil
	e.selected = nil
	e.draft = &d
	e.active = emptyString
	e.choices = nil
	e.plan = nil
	e.dirty = d.Record.ID == unsetID
	e.resetSamples()
	e.redraw()
}
func (e *catalogEditor) list() {
	d := e.d
	e.draft = nil
	e.active = emptyString
	e.plan = nil
	e.choices = nil
	e.resetSamples()
	d.run(func(ctx context.Context) (func(), error) {
		rows, err := d.v.app.Store.Drafts(ctx)
		return func() { e.listing = rows; e.redraw() }, err
	})
}
func (e *catalogEditor) back() {
	d := e.d
	if d.busy.Peek() {
		if d.stop != nil {
			d.stop()
		}
		return
	}
	d.problem.Set(emptyString)
	d.result.Set(emptyString)
	switch {
	case e.plan != nil:
		e.plan = nil
	case e.choices != nil:
		e.choices = nil
	case e.active != emptyString:
		e.active = emptyString
		e.resetSamples()
	case e.draft != nil:
		if e.dirty {
			e.save(true)
			return
		}
		e.list()
		return
	default:
		d.author.Set(nil)
		return
	}
	e.redraw()
}
func (e *catalogEditor) save(leave bool) {
	d := e.d
	draft := *e.draft
	d.run(func(ctx context.Context) (func(), error) {
		saved, err := d.v.app.SaveDraft(ctx, draft)
		if err != nil {
			return nil, err
		}
		return func() {
			e.draft.Record = saved.Record
			e.dirty = false
			if leave {
				e.list()
				return
			}
			d.result.Set(d.v.tr(catSaved)())
			e.redraw()
		}, nil
	})
}
func (e *catalogEditor) button(key string, action func()) {
	ui.Button(e.d.v.tr(key)).Style(controlStyle).Disabled(e.d.busy).OnClick(action)
}
func (e *catalogEditor) field(key string, value *string) {
	f := ui.NewSignal(*value)
	ui.TextInput(f).Placeholder(e.d.v.tr(key)).Label(e.d.v.tr(key)).Style(searchStyle, flexible).Disabled(e.d.busy).OnChange(func() { *value = f.Peek(); e.changed() })
}
func (e *catalogEditor) render() {
	d := e.d
	v := d.v
	line(func() {
		ui.Button(v.tr(catBack)).Style(controlStyle).OnClick(e.back)
		ui.Text(v.tr(catEditSource)).Style(pageTitleStyle, flexible)
		ui.Show(d.busy, func() { ui.Spinner().Label(v.tr(catLoading)) })
		ui.DynamicOn(e.version.Get, func(_ int) {
			if e.draft != nil && e.plan == nil && e.choices == nil && len(e.draft.Record.Pending) == emptyCount {
				e.button(catSaveDraft, func() { e.save(false) })
			}
		})
	})
	ui.Show(func() bool { return d.problem.Get() != emptyString }, func() {
		ui.Text(func() string { return v.tr(d.problem.Get())() }).Style(captionStyle, s.TextColor(s.Palette.Danger))
	})
	ui.Show(func() bool { return d.result.Get() != emptyString }, func() { ui.Text(d.result.Get).Style(captionStyle, s.SingleLine(true)).TooltipTruncated() })
	scrollView().Style(pageFill).Children(func() {
		ui.Column().Style(panelStyle, s.Padding(dip16), s.Gap(dip12)).Children(func() {
			ui.DynamicOn(e.version.Get, func(_ int) {
				switch {
				case e.draft == nil:
					e.home()
				case e.choices != nil:
					e.pick()
				case e.plan != nil:
					e.confirm()
				case len(e.draft.Record.Pending) > emptyCount:
					ui.Text(e.draft.Tree.Name).Style(labelStyle)
					ui.Text(v.tr(catRestoreWrite)).Style(captionStyle)
					e.button(catExportFull, func() { e.export(app.Complete, emptyString) })
				case e.active != emptyString:
					for i, p := range e.draft.Tree.Packages {
						if p.ID == e.active {
							e.packageFields(&e.draft.Tree.Packages[i])
							break
						}
					}
				default:
					e.overview()
				}
			})
		})
	})
}
func (e *catalogEditor) home() {
	d := e.d
	v := d.v
	line(func() {
		e.button(catNewDraft, func() { e.set(app.NewDraft(catalog.Tree{})) })
		e.button(catLocalFile, func() { e.fromFile(unsetID) })
	})
	for _, draft := range e.listing {
		line(func() {
			label := draft.Name
			if label == emptyString {
				label = draft.UUID
			}
			ui.Button(label).Style(quietButtonStyle, flexible).Disabled(d.busy).OnClick(func() {
				d.run(func(ctx context.Context) (func(), error) {
					next, err := v.app.OpenDraft(ctx, draft.ID)
					if err != nil {
						return nil, err
					}
					return func() { e.set(next) }, nil
				})
			})
			if draft.Revision > emptyCount {
				e.button(catResumeDraft, func() { e.fromFile(draft.ID) })
			}
			confirm := ui.NewSignal(false)
			ui.Button(func() string {
				if confirm.Get() {
					return v.tr(catConfirmDelete)()
				}
				return v.tr(catDeleteDraft)()
			}).Style(controlStyle).Disabled(d.busy).OnClick(func() {
				if !confirm.Peek() {
					confirm.Set(true)
					return
				}
				d.run(func(ctx context.Context) (func(), error) {
					if err := v.app.Store.DeleteDraft(ctx, draft); err != nil {
						return nil, err
					}
					return e.list, nil
				})
			})
		})
	}
}
func (e *catalogEditor) fromFile(resume int64) {
	v := e.d.v
	title := v.tr(catLocalFile)()
	e.d.run(func(ctx context.Context) (func(), error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: *v.win, Title: title})
		if err != nil || len(paths) == emptyCount {
			return nil, err
		}
		d, err := v.app.DraftFromFile(ctx, paths[firstIndex], resume)
		if err != nil {
			return nil, err
		}
		return func() { e.set(d) }, nil
	})
}
func (e *catalogEditor) overview() {
	t := &e.draft.Tree
	v := e.d.v
	if e.selected == nil {
		e.selected = map[string]bool{}
	}
	if len(e.issues) > emptyCount {
		ui.Text(v.tr(catVerifyItems)).Style(labelStyle, s.TextColor(s.Palette.Danger))
		ui.Text(strings.Join(e.issues, catalogSeparator)).Style(captionStyle)
	}
	line(func() {
		e.field(catNameField, &t.Name)
		e.field(catPublisher, &t.Publisher)
		e.field(catDescription, &t.Description)
		e.button(catCopyDraft, func() { e.fork(app.NewDraft(*t)) })
	})
	line(func() {
		e.button(catExportFull, func() { e.export(app.Complete, emptyString) })
		e.button(catExportTree, func() { e.export(app.Directory, emptyString) })
		e.button(catShareSelected, func() {
			next := e.draft.Subset(e.selected)
			if len(next.Tree.Packages) == emptyCount {
				e.d.problem.Set(catSelection)
				return
			}
			e.fork(next)
		})
		ui.Checkbox(e.refresh, emptyString).Label(v.tr(catRefreshFacts)).Disabled(e.d.busy).Children(func() { ui.Text(v.tr(catRefreshFacts)).Style(captionStyle) })
	})
	for n := range t.Categories {
		line(func() {
			e.field(catFieldId, &t.Categories[n].ID)
			e.field(catNameField, &t.Categories[n].Name)
			e.button(catRemoveCategory, func() {
				if slices.ContainsFunc(t.Packages, func(p catalog.Package) bool { return p.Category == t.Categories[n].ID }) {
					e.d.problem.Set(catIncomplete)
					return
				}
				t.Categories = slices.Delete(t.Categories, n, n+singleItem)
				e.changed()
				e.redraw()
			})
		})
	}
	line(func() {
		e.button(catNewCategory, func() {
			t.Categories = append(t.Categories, catalog.Category{ID: rand.Text()})
			e.changed()
			e.redraw()
		})
		e.button(catChooseApps, func() {
			e.choices = []sourcePick{}
			e.stars = nil
			e.more = false
			for _, c := range v.cards.Peek() {
				name := emptyString
				if c.CategoryID != uncategorizedID {
					name = v.categories.name(c.CategoryID)
				}
				e.choices = append(e.choices, sourcePick{c.RepositoryID, c.Repo, name, ui.NewSignal(false)})
			}
			e.redraw()
		})
		e.button(catStarList, func() { e.stars = nil; e.nextStars() })
	})
	line(func() {
		ui.TextInput(e.address).Placeholder(v.tr(catHint)).Label(v.tr(catHint)).Style(searchStyle, flexible).Disabled(e.d.busy)
		e.button(catAddPackage, func() { e.add([]sourcePick{{repo: e.address.Peek()}}) })
	})
	for n, item := range t.Packages {
		line(func() {
			pick := ui.NewSignal(e.selected[item.ID])
			ui.Checkbox(pick, emptyString).Label(item.ID).Disabled(e.d.busy).OnChange(func() { e.selected[item.ID] = pick.Peek() })
			repo := item.Repository.Owner + pathSlash + item.Repository.Name
			ui.Button(emptyString).Label(item.Name+tripleSpace+repo).Style(quietButtonStyle, flexible, s.MinWidth(dip0)).Disabled(e.d.busy).OnClick(func() { e.active = item.ID; e.resetSamples(); e.redraw() }).Children(func() {
				ui.Column().Style(flexible, s.Gap(dip2), s.Align(s.Start)).Children(func() {
					ui.Text(item.Name).Style(labelStyle, s.SingleLine(true)).TooltipTruncated()
					ui.Text(repo).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
				})
			})
			e.button(catExportOne, func() {
				copy := e.draft.Subset(map[string]bool{item.ID: true})
				copy.Tree.Name = item.Name
				e.fork(copy)
			})
			e.button(catExportPost, func() { e.export(app.Submission, item.ID) })
			e.button(catExclude, func() { t.Packages = slices.Delete(t.Packages, n, n+singleItem); e.changed(); e.redraw() })
		})
	}
}
func (e *catalogEditor) nextStars() {
	preview := e.stars
	e.d.run(func(ctx context.Context) (func(), error) {
		var err error
		first := preview == nil
		if first {
			preview, err = e.d.v.app.PreviewStars(ctx, emptyString, true)
			if err != nil {
				return nil, err
			}
		}
		rows, more, err := preview.Next(ctx)
		if err != nil {
			return nil, err
		}
		return func() {
			if first {
				e.choices = []sourcePick{}
			}
			e.stars = preview
			e.more = more
			for _, row := range rows {
				e.choices = append(e.choices, sourcePick{id: row.ID, repo: row.Name, selected: ui.NewSignal(false)})
			}
			e.redraw()
		}, nil
	})
}
func (e *catalogEditor) pick() {
	copyCategory := ui.NewSignal(false)
	if e.stars == nil {
		ui.Checkbox(copyCategory, emptyString).Label(e.d.v.tr(catCopyCategory)).Disabled(e.d.busy).Children(func() { ui.Text(e.d.v.tr(catCopyCategory)).Style(labelStyle) })
	}
	line(func() {
		e.button(catAddChecked, func() {
			var selected []sourcePick
			for _, c := range e.choices {
				if c.selected.Peek() {
					if !copyCategory.Peek() {
						c.category = emptyString
					}
					selected = append(selected, c)
				}
			}
			e.add(selected)
		})
		if e.more {
			e.button(catNext, e.nextStars)
		}
		e.button(catPickAll, func() {
			for _, c := range e.choices {
				c.selected.Set(true)
			}
		})
	})
	cats := map[string]bool{}
	for _, c := range e.choices {
		if c.category != emptyString && !cats[c.category] {
			cats[c.category] = true
			ui.Button(c.category).Style(controlStyle).Disabled(e.d.busy).OnClick(func() {
				for _, x := range e.choices {
					if x.category == c.category {
						x.selected.Set(true)
					}
				}
			})
		}
		ui.Checkbox(c.selected, emptyString).Label(c.repo).Disabled(e.d.busy).Children(func() { ui.Text(c.repo + tripleSpace + c.category).Style(labelStyle) })
	}
}
func (e *catalogEditor) add(selected []sourcePick) {
	e.d.run(func(ctx context.Context) (func(), error) {
		var items []catalog.Package
		for _, c := range selected {
			p, err := e.d.v.app.DraftPackage(ctx, c.repo)
			if err != nil {
				return nil, err
			}
			if c.id != unsetID && p.Repository.ID != strconv.FormatInt(c.id, editorDecimal) {
				return nil, github.ErrSubscriptionIdentity
			}
			items = append(items, p)
		}
		return func() {
			t := &e.draft.Tree
			for i, p := range items {
				if slices.ContainsFunc(t.Packages, func(x catalog.Package) bool { return x.ID == p.ID }) {
					continue
				}
				if name := selected[i].category; name != emptyString {
					for _, cat := range t.Categories {
						if cat.Name == name {
							p.Category = cat.ID
						}
					}
					if p.Category == emptyString {
						p.Category = rand.Text()
						t.Categories = append(t.Categories, catalog.Category{ID: p.Category, Name: name})
					}
				}
				t.Packages = append(t.Packages, p)
			}
			e.choices = nil
			e.address.Set(emptyString)
			e.changed()
			e.redraw()
		}, nil
	})
}

func (e *catalogEditor) packageFields(p *catalog.Package) {
	v := e.d.v
	line(func() {
		e.field(catNameField, &p.Name)
		e.field(catDescription, &p.Description)
		tags := ui.NewSignal(strings.Join(p.Tags, catalogSeparator))
		ui.TextInput(tags).Placeholder(v.tr(catTags)).Label(v.tr(catTags)).Style(searchStyle, flexible).Disabled(e.d.busy).OnChange(func() { p.Tags = assetmatch.Keywords(tags.Peek()); e.changed() })
		v.categories.menuButton(func() string {
			for _, c := range e.draft.Tree.Categories {
				if c.ID == p.Category {
					return c.Name
				}
			}
			return v.tr(catCategories)()
		}, ui.NewSignal(false), func(m *ui.MenuParts) {
			choose := func(id string) { p.Category = id; e.changed(); e.redraw() }
			menuAction(m, v.tr(catCategories)(), iconApps2).OnClick(func() { choose(emptyString) })
			for _, c := range e.draft.Tree.Categories {
				menuAction(m, c.Name, iconBox3).OnClick(func() { choose(c.ID) })
			}
		}).Disabled(e.d.busy)
	})
	line(func() {
		for _, opt := range []struct {
			key    string
			policy catalog.Policy
		}{{catLatestStable, catalog.Policy{Mode: catalog.Latest, Channel: catalog.Stable}}, {catLatestMixed, catalog.Policy{Mode: catalog.Latest, Channel: catalog.Mixed}}, {catPinVersion, catalog.Policy{Mode: catalog.Pinned}}} {
			on := func() bool { return opt.policy.Channel == p.Policy.Channel && opt.policy.Mode == p.Policy.Mode }
			ui.Button(v.tr(opt.key)).Style(controlStyle, selectedPill(on)).Disabled(e.d.busy).OnClick(func() {
				if !on() {
					p.Policy = opt.policy
					e.resetSamples()
					e.changed()
					e.redraw()
				}
			})
		}
		e.button(catTestRules, func() {
			definition := *p
			e.d.run(func(ctx context.Context) (func(), error) {
				samples, err := definition.Samples(ctx, v.app.GitHub)
				if err != nil {
					return nil, err
				}
				return func() { e.resetSamples(); e.samples = &samples; e.redraw() }, nil
			})
		})
	})
	if p.Policy.Mode == catalog.Pinned {
		line(func() { e.field(catReleaseId, &p.Policy.ID); e.field(catTagExact, &p.Policy.Tag) })
		for n, a := range p.Policy.Locked {
			line(func() {
				ui.Text(a.Name+tripleSpace+a.SHA).Style(captionStyle, flexible)
				e.button(catRemoveRule, func() { p.Policy.Locked = slices.Delete(p.Policy.Locked, n, n+singleItem); e.changed(); e.redraw() })
			})
		}
	}
	if e.samples != nil {
		e.showSamples(p)
	}
	for i := range p.Profiles {
		f := &p.Profiles[i]
		preferenceDivider()
		line(func() {
			e.field(catFieldId, &f.ID)
			e.field(catNameField, &f.Name)
			e.field(catProduct, &f.Product)
			e.field(catBuildType, &f.Build)
			e.button(catRemoveRule, func() { p.Profiles = slices.Delete(p.Profiles, i, i+singleItem); e.changed(); e.redraw() })
		})
		line(func() {
			v.categories.menuButton(func() string { return platformLabel(f.OS) }, ui.NewSignal(false), func(m *ui.MenuParts) {
				for _, os := range []catalog.Platform{catalog.AnyOS, catalog.Windows, catalog.Mac, catalog.Linux, catalog.Android, catalog.IOS, catalog.OtherOS} {
					menuAction(m, platformLabel(os), iconBox3).OnClick(func() { f.OS = os; e.changed(); e.redraw() })
				}
			}).Disabled(e.d.busy)
			v.categories.menuButton(func() string { return string(f.Arch) }, ui.NewSignal(false), func(m *ui.MenuParts) {
				for _, arch := range []catalog.Architecture{catalog.AnyArch, catalog.X64, catalog.X86, catalog.ARM64, catalog.ARM, catalog.RISCV, catalog.Universal, catalog.OtherArch} {
					menuAction(m, string(arch), iconBox3).OnClick(func() { f.Arch = arch; e.changed(); e.redraw() })
				}
			}).Disabled(e.d.busy)
			e.button(catAddGroup, func() { f.Groups = append(f.Groups, catalog.Group{ID: rand.Text()}); e.changed(); e.redraw() })
		})
		ui.Text(v.tr(catRuleDefault)).Style(labelStyle)
		e.rules(&f.Rules)
		for j := range f.Groups {
			g := &f.Groups[j]
			line(func() {
				e.field(catFieldId, &g.ID)
				e.field(catTagExact, &g.Selector.Tag)
				e.field(catMinVersion, &g.Selector.Min)
				e.field(catMaxVersion, &g.Selector.Max)
				e.button(catRemoveRule, func() { f.Groups = slices.Delete(f.Groups, j, j+singleItem); e.changed(); e.redraw() })
			})
			e.rules(&g.Rules)
		}
	}
	e.button(catNewProfile, func() {
		p.Profiles = append(p.Profiles, catalog.Profile{ID: rand.Text(), OS: catalog.AnyOS, Arch: catalog.AnyArch})
		e.changed()
		e.redraw()
	})
}
func (e *catalogEditor) rules(rules *[]assetmatch.Rule) {
	for n, r := range *rules {
		f := editRule(r)
		line(func() {
			ui.Checkbox(f.enabled, emptyString).Label(f.id).Disabled(e.d.busy).OnChange(func() { (*rules)[n].Enabled = f.enabled.Peek(); e.changed() })
			ui.Text(f.id).Style(captionStyle, flexible)
			e.button(catRemoveRule, func() { *rules = slices.Delete(*rules, n, n+singleItem); e.changed(); e.redraw() })
		})
		e.d.v.ruleInputs(f, e.d.v.tr(keySubName), true, e.d.busy.Get, func() { (*rules)[n] = f.value(); e.changed() })
	}
	e.button(catAddRule, func() {
		*rules = append(*rules, assetmatch.Rule{ID: rand.Text(), Enabled: true, Policy: assetmatch.All})
		e.changed()
		e.redraw()
	})
}
func (e *catalogEditor) showSamples(p *catalog.Package) {
	v := e.d.v
	samples := *e.samples
	if len(samples.Releases) == emptyCount {
		ui.Text(v.tr(catNoRelease)).Style(labelStyle)
		return
	}
	if samples.Partial {
		ui.Text(v.tr(catHistoryGap)).Style(captionStyle)
	}
	r := samples.Releases[e.sampleIndex]
	line(func() {
		v.categories.menuButton(func() string { return r.Tag }, ui.NewSignal(false), func(m *ui.MenuParts) {
			for n, item := range samples.Releases {
				menuAction(m, item.Tag, iconBox3).OnClick(func() { e.sampleIndex = n; e.suggestion = nil; e.picked = map[int64]bool{}; e.redraw() })
			}
		}).Disabled(e.d.busy)
		e.button(catSuggest, func() {
			suggest, err := samples.Suggest(e.sampleIndex, e.picked)
			if err != nil {
				e.d.problem.Set(catSampleMissing)
				return
			}
			suggest.ID = rand.Text()
			e.suggestion = &suggest
			e.redraw()
		})
		e.button(catPinVersion, func() {
			if p.Policy.Mode == catalog.Pinned {
				return
			}
			p.Policy = catalog.Policy{Mode: catalog.Pinned, ID: strconv.FormatInt(r.ID, editorDecimal), Tag: r.Tag}
			e.resetSamples()
			e.changed()
			e.samples = &catalog.Samples{Releases: []github.Release{r}}
			e.redraw()
		})
	})
	for _, a := range r.Assets {
		line(func() {
			selected := ui.NewSignal(e.picked[a.ID])
			ui.Checkbox(selected, emptyString).Label(a.Name).Disabled(e.d.busy).OnChange(func() {
				e.picked[a.ID] = selected.Peek()
				if e.suggestion != nil {
					e.suggestion = nil
					e.redraw()
				}
			}).Children(func() { ui.Text(a.Name).Style(labelStyle) })
			if p.Policy.Mode == catalog.Pinned {
				e.button(catLockAsset, func() {
					lock := catalog.Asset{ID: strconv.FormatInt(a.ID, editorDecimal), Name: a.Name, Size: a.Size, SHA: a.SHA256()}
					if !slices.Contains(p.Policy.Locked, lock) {
						p.Policy.Locked = append(p.Policy.Locked, lock)
						e.changed()
						e.redraw()
					}
				})
			}
		})
	}
	profiles := slices.Clone(p.Profiles)
	if e.suggestion != nil {
		suggested := *e.suggestion
		profiles = append(profiles, suggested)
		raw, _ := json.Marshal(suggested.Rules)
		ui.Text(string(raw)).Style(captionStyle)
		e.button(catAdoptRules, func() { p.Profiles = append(p.Profiles, suggested); e.changed(); e.redraw() })
	}
	for _, f := range profiles {
		group, rules := f.SelectGroup(r.Tag, r.Prerelease)
		result, matches, err := catalog.MatchProfile(f.ID, group, rules, r, true)
		if err != nil {
			ui.Text(v.tr(catIncomplete)).Style(captionStyle)
			continue
		}
		ui.Text(f.Name + tripleSpace + group + tripleSpace + e.d.status(result)).Style(labelStyle)
		for _, m := range matches.Matches {
			if len(m.Rules)+len(m.Conflicts) > emptyCount {
				ui.Text(fmt.Sprint(m.Asset.ID, tripleSpace, m.Asset.Name, tripleSpace, strings.Join(m.Rules, catalogSeparator), tripleSpace, strings.Join(m.Conflicts, catalogSeparator))).Style(captionStyle)
			}
		}
	}
}
func (e *catalogEditor) export(kind app.ExportKind, pkg string) {
	d := e.d
	v := d.v
	draft := *e.draft
	dirty := e.dirty
	refresh := e.refresh.Peek()
	title, targetTitle := v.tr(catPickDir)(), v.tr(catChooseTarget)()
	if kind == app.Complete {
		title = v.tr(catExportFull)()
	}
	if kind == app.Submission {
		title = v.tr(catExportPost)()
	}
	d.run(func(ctx context.Context) (func(), error) {
		folder := func(label string) (string, error) {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: *v.win, Title: label, Directory: true, CreateDirectories: true})
			if err != nil || len(paths) == emptyCount {
				return emptyString, err
			}
			return paths[firstIndex], nil
		}
		var path, target string
		var err error
		name := string(app.Complete)
		if kind == app.Submission {
			target, err = folder(targetTitle)
			if err != nil || target == emptyString {
				return nil, err
			}
			for _, p := range draft.Tree.Packages {
				if p.ID == pkg {
					name = filepath.Base(p.SubmissionPath())
				}
			}
		}
		if kind == app.Directory {
			path, err = folder(title)
			if err != nil || path == emptyString {
				return nil, err
			}
			path = filepath.Join(path, draftDirectory)
		} else {
			path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: *v.win, Title: title, DefaultPath: name, Filters: []mygo.FileFilter{{Name: catalogJSON, Extensions: []string{catalogJSON}}}})
			if err != nil || path == emptyString {
				return nil, err
			}
		}
		if dirty || draft.Record.ID == unsetID {
			draft, err = v.app.SaveDraft(ctx, draft)
			if err != nil {
				return nil, err
			}
		}
		plan, err := v.app.PlanExport(ctx, draft.Record, kind, path, target, pkg, refresh)
		return func() {
			e.draft.Record = draft.Record
			e.dirty = false
			if err != nil {
				var issues *catalog.DraftProblems
				if errors.As(err, &issues) {
					e.issues = issues.IDs
					e.redraw()
				}
				if draft.Tree.Validate() != nil {
					d.problem.Set(catIncomplete)
				}
				return
			}
			e.address.Set(emptyString)
			e.written = false
			e.plan = &plan
			e.redraw()
		}, err
	})
}
func (e *catalogEditor) confirm() {
	d := e.d
	v := d.v
	p := *e.plan
	pRecord := e.draft.Record
	ui.Text(p.Path).Style(headingStyle)
	if p.Kind == app.Complete {
		ui.Text(fmt.Sprintf(v.tr(catSummary)(), p.Revision, p.Count)).Style(captionStyle)
	}
	ui.Text(p.Digest).Style(captionStyle).TooltipTruncated()
	if p.Relative != emptyString {
		ui.Text(p.Relative).Style(labelStyle)
	}
	if p.Warning {
		ui.Text(v.tr(catWarningSize)).Style(labelStyle, s.TextColor(s.Palette.Danger))
	}
	if !e.written {
		key := catConfirmExport
		if p.Overwrite() {
			key = catOverwrite
		}
		line(func() {
			ui.Text(v.tr(catPublicFields)).Style(headingStyle, flexible)
			e.button(key, func() {
				d.run(func(ctx context.Context) (func(), error) {
					err := v.app.PublishDraft(ctx, p)
					updated, loadErr := v.app.OpenDraft(context.WithoutCancel(ctx), pRecord.ID)
					if loadErr != nil {
						return nil, loadErr
					}
					return func() {
						e.draft = &updated
						e.written = err == nil
						if err != nil {
							e.plan = nil
						} else {
							d.result.Set(fmt.Sprintf(v.tr(catExported)(), p.Path))
						}
						e.redraw()
					}, err
				})
			})
		})
		if p.Kind == app.Complete {
			var full catalog.Catalog
			if json.Unmarshal([]byte(p.Content()), &full) == nil {
				for _, display := range full.Display {
					ui.Text(display.ID + tripleSpace + d.version(display)).Style(labelStyle)
					for _, profile := range display.Profiles {
						ui.Text(profile.ID + tripleSpace + profile.Group + tripleSpace + d.status(profile)).Style(captionStyle)
					}
				}
			}
		}
		if p.Kind == app.Submission {
			ui.Text(p.Content()).Style(bodyStyle)
			return
		}
		t := e.draft.Tree
		source, _ := json.Marshal(t.Source)
		ui.Text(string(source)).Style(captionStyle)
		for _, pkg := range t.Packages {
			raw, _ := json.Marshal(pkg)
			ui.Text(pkg.Name).Style(labelStyle)
			ui.Text(string(raw)).Style(captionStyle)
		}
		return
	}
	steps := catCopyManual
	if p.Kind == app.Directory {
		steps = catCopyTree
	} else if p.Kind == app.Submission {
		steps = catCopyPR
	}
	line(func() {
		e.button(catReveal, func() { mygo.Shell.ShowItemInFolder(p.Path) })
		e.button(catCopySteps, func() { v.window.WriteClipboard(v.tr(steps)()) })
		if p.Relative != emptyString {
			e.button(catCopyPath, func() { v.window.WriteClipboard(p.Relative) })
		}
	})
	verified := ui.NewSignal(emptyString)
	line(func() {
		ui.TextInput(e.address).Placeholder(v.tr(catHint)).Label(v.tr(catHint)).Style(searchStyle, flexible).Disabled(d.busy).OnChange(func() { d.result.Set(emptyString); verified.Set(emptyString) })
		e.button(catVerifyRemote, func() {
			d.result.Set(emptyString)
			verified.Set(emptyString)
			name := e.address.Peek()
			d.run(func(ctx context.Context) (func(), error) {
				result, err := v.app.CheckPublication(ctx, name, p)
				if err != nil {
					return nil, err
				}
				return func() {
					d.result.Set(fmt.Sprintf(v.tr(catPublished)(), result.Revision))
					e.address.Set(result.Repository())
					verified.Set(result.Repository())
				}, nil
			})
		})
		ui.Button(v.tr(catCopySource)).Style(controlStyle).Disabled(func() bool { return d.busy.Get() || verified.Get() == emptyString }).OnClick(func() { v.window.WriteClipboard(sourceURL + verified.Peek()) })
	})
}
