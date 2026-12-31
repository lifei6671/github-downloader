package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyProjectView      = keySeeVersions
	keyProjectMarket    = "project_market"
	keyProjectPushed    = "project_pushed"
	keyProjectPlatforms = "project_platforms"
	projectRowHeight    = dip98
	projectInset        = dip20
	projectIconSide     = dip42
	projectIconRadius   = dip12
	projectTitleGap     = dip14
	// Repository keys are positive, provisional library keys are negative.
	projectPagerKey          int64 = unsetID
	projectPlatformSeparator       = ", "
)

func projectActionWidth(language string) float32 {
	if language == languageEnglish {
		return dip130
	}
	return dip94
}

func projectKey(p app.Project) int64 {
	if p.ID > unsetID {
		return p.ID
	}
	return -p.EntryID
}

// The idle download button can be remounted as a transfer starts or ends.
type projectButtons struct {
	ui.Element      // Versions is the default keyboard action.
	about, download ui.Element
}

func (b *projectButtons) action(a projectAction) ui.Element {
	if b == nil {
		return ui.Element{}
	}
	switch a {
	case projectAbout:
		return b.about
	case projectDownload:
		if b.download.Valid() {
			return b.download
		}
	}
	return b.Element
}

type projectList struct {
	returnAction, focusedAction, pressedAction projectAction
	scroll                                     *ui.ScrollState
	buttons                                    map[int64]*projectButtons
	pressed, focused, returnTo                 int64
	resetting                                  bool
}

type projectRows struct {
	items     []app.Project
	keys      []int64
	positions map[int64]int
}

func (rows projectRows) item(id int64) app.Project {
	if i, ok := rows.positions[id]; ok {
		return rows.items[i]
	}
	return app.Project{}
}

// Bind the virtual list to identities alone. An online description or market
// badge arriving under the pointer must not replace the pressed action.
func (v *desktopShell) projectList(items func() []app.Project, busy func() int64, choose func(app.Project, projectAction)) *projectList {
	l := &projectList{scroll: ui.NewScrollState(), buttons: map[int64]*projectButtons{}}
	rows := ui.NewMemoFunc(func() projectRows {
		all := items()
		out := projectRows{all, make([]int64, len(all)), make(map[int64]int, len(all))}
		for i, p := range all {
			id := projectKey(p)
			out.keys[i] = id
			out.positions[id] = i
		}
		return out
	}, nil)
	ids := ui.NewMemoFunc(func() []int64 {
		keys := rows.Get().keys
		if len(keys) != emptyCount && v.projects != nil && v.projects.hasMoreProjects() {
			return append(keys, projectPagerKey)
		}
		return keys
	}, slices.Equal[[]int64])
	ui.WatchFunc(rows.Get, l.rebase, func(a, b projectRows) bool { return slices.Equal(a.keys, b.keys) })
	list := ui.List(ids.Get, func(id int64) int64 { return id }, func(id int64, _ ui.ListRow) {
		if id == projectPagerKey {
			v.projects.pageFooter()
			return
		}
		current := func() app.Project { return rows.Get().item(id) }
		button := v.projectRow(current, func() { v.projectMetadata(current) }, func() bool { return busy() == id }, func(action projectAction) {
			if p := current(); projectKey(p) == id && busy() != id {
				choose(p, action)
			}
		}, func(el ui.Element, action projectAction) {
			l.trackAction(id, action, el)
		})
		l.buttons[id] = button
		ui.OnCleanup(func() { delete(l.buttons, id) })
	}).EstimatedRowHeight(projectRowHeight).RowStyle(s.Of(s.Padding(dip0), s.Background(s.Transparent))).Style(pageFill, s.Padding(dip0), s.Background(s.Transparent))
	verticalScroll(list.Element).TrackScroll(l.scroll)
	ui.AfterFrame(func() {
		l.resetting = false
		if l.returnTo == unsetID || list.Shown().Empty() {
			return
		}
		if button, ok := l.buttons[l.returnTo]; ok {
			button.action(l.returnAction).Focus(ui.FocusOptions{PreventScroll: true})
		}
		l.returnTo, l.returnAction = unsetID, projectVersions
	})
	return l
}

// Each action owns its callbacks, including the download button that
// remounts when inline progress ends.
func (l *projectList) trackAction(id int64, action projectAction, el ui.Element) {
	press := func(down bool) {
		if down {
			l.pressed, l.pressedAction = id, action
		} else if l.pressed == id && l.pressedAction == action {
			l.pressed = unsetID
		}
	}
	focus := func(on bool) {
		if on {
			l.focused, l.focusedAction = id, action
		} else if l.focused == id && l.focusedAction == action {
			l.focused = unsetID
		}
	}
	el.OnPress(press).OnFocus(focus)
	ui.OnCleanup(func() { press(false); focus(false) })
}

func (l *projectList) reset() {
	l.resetting = true
	l.returnTo, l.focused, l.pressed = unsetID, unsetID, unsetID
	l.scroll.ScrollTo(dip0, dip0)
}

func (l *projectList) restore(id int64) { l.restoreAction(id, projectVersions) }
func (l *projectList) restoreAction(id int64, action projectAction) {
	l.returnTo, l.returnAction = id, action
}

func (l *projectList) rebase(next, oldRows projectRows) {
	if len(next.keys) == emptyCount {
		l.reset()
		return
	}
	before := oldRows.keys
	if len(before) == emptyCount || l.resetting {
		return
	}
	y := l.scroll.Y()
	anchor := l.pressed
	if anchor == unsetID {
		anchor = l.focused
	}
	if anchor == unsetID {
		anchor = l.returnTo
	}
	from := slices.Index(before, anchor)
	if from < firstIndex {
		if y <= dip0 {
			return
		}
		from = min(len(before)-lastIndexOffset, int(y/projectRowHeight))
	}
	// If a source vanished, anchor the nearest surviving neighbor in its slot.
	for distance := emptyCount; distance < len(before); distance++ {
		for _, old := range []int{from + distance, from - distance} {
			if old < firstIndex || old >= len(before) {
				continue
			}
			at, ok := next.positions[before[old]]
			if !ok {
				continue
			}
			if l.returnTo != unsetID {
				l.returnTo = before[old]
			} else if l.focused == anchor && anchor != unsetID {
				l.restoreAction(before[old], l.focusedAction)
			}
			if at != from {
				l.scroll.ScrollTo(dip0, max(dip0, y+float32(at-from)*projectRowHeight))
			}
			return
		}
	}
	l.reset()
}

// Keep the bitmap when local results gain online metadata. Only an identity
// or membership change needs a new artwork binding.
func (v *desktopShell) projectIcon(current func() app.Project) {
	type binding struct {
		entry, repository int64
		path              string
	}
	ui.Box().AccessHidden(true).IgnoreInput(true).Style(s.Width(projectIconSide), s.Height(projectIconSide),
		s.AlignSelf(s.Start), s.MarginTop(dip14), s.Shrink(dip0), s.Radius(projectIconRadius), s.Align(s.Center), s.Justify(s.Center),
		hairline, s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			return s.Background(projectMonogram(current()).fill)
		})).Children(func() {
		ui.DynamicOn(func() binding {
			row := current()
			return binding{row.EntryID, row.ID, row.Owner + pathSlash + row.Repo}
		}, func(b binding) {
			card := library.Card{Entry: store.Entry{ID: b.entry, RepositoryID: b.repository, Repo: b.path}}
			art := v.watchArt(card, func() bool { return v.page.Get() == pageRelease })
			ui.Show(func() bool { return art() != nil }, func() {
				ui.Image(func() ui.ImageSource { return art() }).Style(s.Width(projectIconSide-dip6), s.Height(projectIconSide-dip6))
			}, func() {
				ui.Text(func() string {
					row := current()
					name := row.Name
					if name == emptyString {
						name = row.Repo
					}
					return strings.ToUpper(string([]rune(name + questionMark)[firstIndex]))
				}).Style(s.Font(monospaceFont), s.FontSize(fontSize16Project), s.FontWeight(s.Semibold), s.Dynamic(func() s.Attr {
					return s.TextColor(projectMonogram(current()).ink)
				}))
			})
		})
	})
}

func (v *desktopShell) projectRow(current func() app.Project, metadata func(), waiting func() bool, choose func(projectAction), track func(ui.Element, projectAction)) *projectButtons {
	path := func() string { p := current(); return p.Owner + pathSlash + p.Repo }
	open := func() { choose(projectAbout) }
	active := func(action projectAction) func() bool {
		return func() bool {
			if v.projects == nil {
				return waiting() && action == projectVersions
			}
			return waiting() && v.projects.action == action
		}
	}
	buttons := &projectButtons{}
	row := ui.Row().Role(ui.RoleGroup).Focusable().Label(func() string { return v.tr(keyIntro)() + fourSpaces + path() }).
		OnClick(open).Style(rowStyle, projectDivider,
		s.Height(projectRowHeight), s.Direction(s.Horizontal), s.Padding(dip0, projectInset), s.Gap(projectTitleGap),
		s.Radius(dip0), s.Background(s.Transparent), s.TextColor(s.Palette.Text),
		s.Hover(s.Background(projectHeaderFill)), s.Pressed(s.Background(insetColor)), s.FocusVisible(s.Background(projectBadgeFill)))
	copyMenu := func(target ui.Element) {
		libraryMenu(ui.ContextMenuBase(target, ui.NewSignal(false)), func(m *ui.MenuParts) {
			p := current()
			v.copyAppMenu(m, cmp.Or(p.Name, p.Repo), path())
		})
	}
	copyMenu(row)
	buttons.about = row
	if track != nil {
		track(row, projectAbout)
	}
	row.Children(func() {
		v.projectIcon(current)
		ui.Column().Style(flexible, s.Gap(dip8), s.Align(s.Start)).Children(func() {
			line(func() {
				copyMenu(selectableTitle(path, open).
					Style(s.Cursor(s.CursorPointer),
						s.Font(monospaceFont), s.FontSize(fontSize16Project), s.FontWeight(s.Semibold),
						s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated())
				ui.Show(func() bool { p := current(); return p.Name != emptyString && !strings.EqualFold(p.Name, p.Repo) }, func() {
					copyMenu(selectableTitle(func() string { return current().Name }, open).Style(captionStyle, s.SingleLine(true), s.MaxWidth(dip180), s.Shrink(flexUnit)).TooltipTruncated())
				})
				badge := func(show func() bool, key string) {
					ui.Show(show, func() {
						ui.Text(v.tr(key)).Style(captionStyle, s.Background(insetColor), hairline, s.Padding(dip2, dip6), s.Shrink(dip0), s.SingleLine(true))
					})
				}
				badge(func() bool { return current().Archived }, keyStarsArchived)
				badge(func() bool { return current().Fork }, keyStarsFork)
				badge(func() bool { return current().Owned }, catLibraryApps)
				badge(func() bool { return current().Market }, keyProjectMarket)
			})
			ui.Show(func() bool { return current().Description != emptyString }, func() {
				ui.Text(func() string { return current().Description }).Style(bodyStyle, s.TextColor(s.Palette.TextMuted), s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			})
			metadata()
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(dip8), s.Shrink(dip0)).Children(func() {
			iconButton(iconGitHub, func() string { return v.tr(keyOpenRepo)() + singleSpace + path() }, func() { v.openPolicy(githubBaseURL + path()) })
			style := s.Of(controlStyle, s.Height(dip33), s.Radius(dip6), s.FontSize(fontSize12), s.Padding(dip0, dip10), s.Shrink(dip0), s.Gap(dip6))
			width := s.Dynamic(func() s.Attr { return s.Width(projectActionWidth(v.language.Get())) })
			buttons.Element = v.progressButton(iconArrowRightS, v.tr(keyProjectView), active(projectVersions), nil).
				Style(style, s.Reverse(true), width).
				OnClick(func() { choose(projectVersions) })
			if track != nil {
				track(buttons.Element, projectVersions)
			}
			v.inlineDownload(func() progressSample {
				if p := v.projects; p != nil {
					if res, ok := p.quick.Get()[projectKey(current())]; ok {
						return v.releaseTransfer(res.RepositoryID, path(), res.Tag, res.ReleaseID, res.SameAsset)
					}
				}
				return progressSample{}
			}, s.Of(width, s.Height(dip33)), func() { v.showDownloads() }, func() {
				buttons.download = v.progressButton(keyDownload, v.tr(keyMarketDownload), active(projectDownload), nil).
					Style(style, width, s.TextColor(marketActionInk), s.Background(marketActionFill)).
					OnClick(func() { choose(projectDownload) })
				if track != nil {
					track(buttons.download, projectDownload)
				}
			})
		})
	})
	return buttons
}

func (v *desktopShell) projectMetadata(current func() app.Project) {
	meta := s.Of(captionStyle, s.SingleLine(true), s.Shrink(dip0))
	ui.Row().Style(rowStyle, s.Gap(dip14)).Children(func() {
		ui.Show(func() bool {
			item := current()
			if v.projects == nil {
				return false
			}
			f := &v.projects.filter
			return f.scope() == scopeReleases && f.unknown.Get() && !f.busy.Get() && f.match(item, scopeReleases) == matchUnverified
		}, func() {
			ui.Text(v.tr(keyFilterUnverified)).Style(meta)
		})
		ui.Show(func() bool { return current().Stars != github.SearchStarsUnknown }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(dip5), s.Shrink(dip0)).Children(func() {
				ui.Icon(icons.Filled(iconStar)).Style(s.Width(dip12), s.Height(dip12), s.TextColor(s.Hex(projectGold)))
				ui.Text(func() string { n := int64(current().Stars); return starCount(&n) }).Style(meta)
			})
		})
		ui.Show(func() bool { return current().Language != emptyString }, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(dip6), s.Shrink(dip0)).Children(func() {
				ui.Box().Style(s.Width(dip8), s.Height(dip8), s.Radius(dip4), s.Dynamic(func() s.Attr {
					color, ok := projectLanguageColors[current().Language]
					if !ok {
						color = s.Palette.TextMuted
					}
					return s.Background(color)
				}))
				ui.Text(func() string { return current().Language }).Style(meta, s.MaxWidth(dip110)).TooltipTruncated()
			})
		})
		ui.Show(func() bool { return !current().PushedAt.IsZero() }, func() {
			ui.Text(func() string {
				return fmt.Sprintf(v.tr(keyProjectPushed)(), current().PushedAt.Local().Format(dateLayout))
			}).Style(meta)
		})
		ui.Show(func() bool { return len(current().Platforms) != emptyCount }, func() {
			ui.Text(func() string {
				var names []string
				for _, os := range current().Platforms {
					names = append(names, platformLabel(os))
				}
				return fmt.Sprintf(v.tr(keyProjectPlatforms)(), strings.Join(names, projectPlatformSeparator))
			}).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
		})
	})
}
