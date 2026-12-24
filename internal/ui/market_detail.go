package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

var marketPanel = s.Of(panelStyle, s.Radius(dip13), s.Padding(dip20), s.Gap(dip14))
var marketSmall = s.Of(controlStyle, hairline, s.FontSize(fontSize12), s.Padding(dip0, dip10), s.Radius(dip7), s.Height(dip30))

const (
	marketTabsCompactWidth = 750
	marketTabsMediumWidth  = 810
	marketTabsFullWidth    = 860
)

func marketReleaseRevoked(err error) bool {
	return errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrReleaseWithdrawn) || github.ReleaseAccessDenied(err)
}

func (d *catalogUI) marketDetail(i *app.CatalogItem) {
	v, p := d.v, i.Package
	owned := func() *library.Card { return d.owned(i) }
	snapshot := d.marketSnapshot(i)
	unavailable := &marketRelease{tag: emDash}
	current := ui.NewSignal(d.releaseFor(i))
	system, arch := ui.NewSignal(keyReleasePlatform), ui.NewSignal(keyReleaseArch)
	scope := ui.NewSignal(keyMarketMatches)
	blocked := func() bool { return current.Get() == unavailable }
	history := ui.NewSignal[*catalogHistory](nil)
	verified := ui.NewSignal(i.Verified)
	showRelease := func(r *marketRelease) {
		if r == nil {
			r = unavailable
		}
		verified.Set(r != unavailable && (i.Verified || !r.checkedAt.IsZero()))
		history.Set(nil)
		current.Set(r)
	}
	download := func(files []marketFile) {
		if q := d.startQuick(i, current.Peek(), files); q != nil {
			q.onRefresh = showRelease
		}
	}
	state := func() string {
		r := current.Get()
		if r.plan == nil || r.checkedAt.IsZero() {
			return keyMarketSnapshot
		}
		if r.plan.Choice.History != unsetID {
			return keyMarketPast
		}
		if r.plan.Cached {
			return keyCached
		}
		return keyMarketLive
	}
	fetch := func(id int64, tag string, refresh bool) {
		choice := d.choice(i)
		choice.History, choice.HistoryTag = id, tag
		d.run(func(ctx context.Context) (func(), error) {
			r, err := d.marketRelease(ctx, i, choice, refresh)
			if err != nil {
				return func() {
					if marketReleaseRevoked(err) && (id == unsetID || tag == current.Peek().tag || !errors.Is(err, github.ErrReleaseWithdrawn)) {
						d.rememberRelease(i, nil)
						showRelease(nil)
					} else if id == unsetID && !blocked() {
						d.rememberRelease(i, nil)
						verified.Set(false)
						current.Set(snapshot)
					}
				}, err
			}

			return func() {
				if id == unsetID {
					d.rememberRelease(i, r)
				}
				showRelease(r)
			}, nil
		})
	}
	if view := d.view.Peek(); view != nil && view.Binding.IsMarket() {
		fetch(unsetID, emptyString, false)
	}
	page := func(n int) {
		choice := d.choice(i)
		d.run(func(ctx context.Context) (func(), error) {
			rows, more, err := v.app.CatalogHistory(ctx, choice, n)
			if err != nil {
				return nil, err
			}
			return func() { verified.Set(true); history.Set(&catalogHistory{rows, n, more}) }, nil
		})
	}
	repo := marketRepo(p)
	line(func() {
		ui.Text(v.tr(keyAppDetails)).Style(dialogTitleStyle, flexible)
		ui.Show(d.busy, func() { ui.Spinner().Label(v.tr(catLoading)) })
		iconButton(iconClose, v.tr(keyMarketBack), func() { d.item.Set(nil) })
	})
	ui.Show(func() bool { return d.problem.Get() != emptyString && d.quick.Get() == nil }, func() {
		ui.Text(func() string { return v.tr(d.problem.Get())() }).Style(labelStyle, s.TextColor(s.Palette.Danger))
	})
	scrollView().Style(pageFill).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(dip16), s.Padding(dip1, dip3, dip16)).Children(func() {
			ui.Row().Style(marketPanel, s.Align(s.Start), s.Gap(dip18)).Children(func() {
				ui.DynamicOn(owned, func(card *library.Card) { d.marketArt(i, card, dip88) })
				ui.Column().Style(flexible, s.Gap(dip7)).Children(func() {
					ui.Row().Style(rowStyle, s.Gap(dip12)).Children(func() {
						ui.Column().Style(flexible, s.Gap(dip3)).Children(func() {
							line(func() {
								ui.Text(p.Name).Style(dialogTitleStyle, s.SingleLine(true), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
								ui.Show(verified, func() { ui.Text(v.tr(catVerified)).Style(badgeStyle(s.Palette.Success, insetColor)) })
							})
							ui.Text(repo).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true)).TooltipTruncated()
						})
						actions := s.Of(s.Width(dip36), s.Height(dip36), s.Radius(dip9), s.Padding(dip9), hairline, s.Background(panelColor))
						ui.Row().Style(s.Align(s.Center), s.Gap(dip8), s.Shrink(dip0)).Children(func() {
							v.inlineDownload(func() progressSample { return v.marketTransfer(i, current.Get(), nil) }, inlineCard, nil, func() {
								v.ioAction(keyDownload, v.tr(keyMarketDownload), func() { download(nil) }).Style(primaryStyle, s.Height(dip36)).Disabled(func() bool { return d.busy.Get() || blocked() })
							})
							ui.DynamicOn(owned, func(card *library.Card) { d.marketBookmark(i, card, actions) })
							iconButton(iconExternalLink, v.tr(keyMarketRepo), func() { v.openPolicy(githubBaseURL + repo) }).Style(actions, s.TextColor(s.Palette.TextMuted))
						})
					})
					ui.Text(renderEmoji(p.Description)).Style(bodyStyle, s.TextColor(s.Palette.TextMuted), s.MaxLines(dip2)).TooltipTruncated()
					ui.DynamicOn(d.refreshed.Get, func(_ int) { d.marketMetadata(i, d.currentCard(i, d.marketCardData(i, owned())), true) })
				})
			})
			wide := func() bool { return readingWidth(v.viewport.Get()) >= dip1100 }
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(dip16), s.Dynamic(func() s.Attr {
				if !wide() {
					return s.Direction(s.Vertical)
				}
				return s.Direction(s.Horizontal)
			})).Children(func() {
				ui.Column().Style(marketPanel, s.Dynamic(func() s.Attr {
					if wide() {
						return flexible
					}
					return s.Width(s.Fill)
				})).Children(func() {
					line(func() {
						ui.Text(v.tr(keyMarketReleases)).Style(dialogTitleStyle)
						ui.Text(func() string { return v.tr(state())() }).Hidden(blocked).Style(badgeStyle(accentText, insetColor), s.When(func() bool { return state() == keyMarketLive }, s.TextColor(s.Palette.Success)))
						space()
						if p.Policy.Mode != catalog.Pinned {
							ui.Button(v.tr(catHistory)).Style(marketSmall).Disabled(d.busy).OnClick(func() {
								if history.Peek() != nil {
									history.Set(nil)
								} else {
									page(singleItem)
								}
							})
						}
						v.ioAction(keyRefresh, func() string {
							if state() == keyMarketLive {
								return v.tr(keyMarketQuery)()
							}
							return v.tr(catLive)()
						}, func() {
							fetch(unsetID, emptyString, true)
						}).Style(marketSmall, s.TextColor(accentText), s.When(func() bool { return state() == keyMarketLive }, s.Background(accentFill), s.TextColor(white), s.Hover(s.Background(accentFill), s.TextColor(white)), s.Pressed(s.Background(accentFill), s.TextColor(white)))).Disabled(d.busy)
					})
					ui.DynamicOn(history.Get, func(h *catalogHistory) {
						if h == nil {
							return
						}
						line(func() {
							ui.Button(v.tr(catPrevious)).Style(marketSmall).Disabled(func() bool { return d.busy.Get() || h.page <= singleItem }).OnClick(func() { page(h.page - singleItem) })
							v.categories.menuButton(v.tr(keyMarketHistory), ui.NewSignal(false), func(m *ui.MenuParts) {
								for _, row := range h.rows {
									menuAction(m, row.Tag, iconBox3).OnClick(func() { fetch(row.ID, row.Tag, false) })
								}
							}).Style(flexible).Disabled(func() bool { return len(h.rows) == emptyCount || d.busy.Get() })
							ui.Button(v.tr(catNext)).Style(marketSmall).Disabled(func() bool { return d.busy.Get() || !h.more }).OnClick(func() { page(h.page + singleItem) })
						})
						if len(h.rows) == emptyCount {
							ui.Text(v.tr(catNoRelease)).Style(captionStyle)
						}
					})
					ui.DynamicOn(current.Get, func(r *marketRelease) {
						if r == unavailable {
							return
						}
						v.marketCacheStatus(i, r, state() == keyCached)
						ui.Row().Style(rowStyle, hairline, s.Background(insetColor), s.Radius(dip8), s.Padding(dip12, dip14)).Children(func() {
							ui.Text(r.tag).Style(versionStyle, s.FontSize(fontSize20), s.FontWeight(s.Semibold), flexible).TooltipTruncated()
							if p.Policy.Mode == catalog.Pinned {
								ui.Text(v.tr(keyMarketLocked)).Style(captionStyle)
							}
							if !r.publishedAt.IsZero() {
								ui.Text(func() string { return fmt.Sprintf(v.tr(keyMarketPublished)(), date(r.publishedAt)) }).Style(captionStyle, s.SingleLine(true))
							}
							ui.DynamicOn(owned, func(c *library.Card) {
								if c != nil && c.Last().Tag != emptyString {
									ui.Text(func() string { return fmt.Sprintf(v.tr(keyMarketLast)(), c.Last().Tag) }).Style(captionStyle, s.TextColor(accentText), s.MaxWidth(dip136), s.SingleLine(true)).TooltipTruncated()
								}
							})
							if r.plan != nil && r.plan.Choice.History != unsetID {
								ui.Button(v.tr(keyMarketLatest)).Style(quietButtonStyle, s.TextColor(accentText), s.FontSize(fontSize12)).Disabled(d.busy).OnClick(func() {
									if latest := d.live[p.ID]; latest != nil {
										current.Set(latest)
									} else {
										current.Set(snapshot)
									}
								})
							}
						})
						if r.plan != nil && r.plan.Choice.History == unsetID && differs(i.Display, *r.plan) {
							ui.Text(v.tr(catDifference)).Style(captionStyle, s.TextColor(accentText))
						}
						d.marketFiles(i, r, download, system, arch, scope)
					})
				})
				ui.Column().Style(marketPanel, s.Gap(dip2), s.Padding(dip16), s.Dynamic(func() s.Attr {
					if wide() {
						return s.Of(s.Width(dip300), s.Shrink(dip0))
					}
					return s.Width(s.Fill)
				})).Children(func() {
					ui.Text(v.tr(keyMarketInfo)).Style(headingStyle, s.Margin(dip0, dip0, dip8))
					info := func(k string, value func() string) {
						ui.Row().Style(rowStyle, listRowStyle, s.Padding(dip0), s.Height(dip36)).Children(func() {
							ui.Text(v.tr(k)).Style(captionStyle)
							ui.Text(value).Style(labelStyle, s.FontSize(fontSize12), flexible, s.SingleLine(true), s.TextAlign(s.End)).TooltipTruncated()
						})
					}
					info(keyMarketCategory, func() string { return d.marketCategory(p) })
					ui.Row().Style(rowStyle, listRowStyle, s.MinHeight(dip36), s.Padding(dip8, dip0)).Children(func() {
						ui.Text(v.tr(keyMarketPlatforms)).Style(captionStyle)
						ui.Row().Style(flexible, s.Wrap(true), s.Justify(s.End), s.Gap(dip8)).Children(func() {
							ui.DynamicOn(current.Get, func(r *marketRelease) {
								for _, name := range marketPlatforms(r.files) {
									ui.Text(name).Style(labelStyle, s.FontSize(fontSize12), s.SingleLine(true), s.Shrink(dip0))
								}
							})
						})
					})
					info(keyOpenRepo, func() string { return repo })
					info(keyMarketOrigin, func() string {
						if current.Get().plan == nil {
							return v.tr(keyMarketSource)()
						}
						return v.tr(state())()
					})
					info(keyMarketVerified, func() string {
						if verified.Get() {
							return v.tr(catVerified)()
						}
						return v.tr(catDeclared)()
					})
					info(keyMarketCurrent, func() string { return current.Get().tag })
					info(keyMarketSavedState, func() string {
						if owned() != nil {
							return v.tr(keyMarketSaved)()
						}
						return v.tr(catPendingApps)()
					})
				})
			})
		})
	})
}

func (d *catalogUI) marketFiles(i *app.CatalogItem, r *marketRelease, download func([]marketFile), system, arch, scope *ui.Signal[string]) {
	v := d.v
	canSelect := multipleMarketFiles(r.files)
	recognized := slices.DeleteFunc(slices.Clone(r.files), func(a marketFile) bool { return !a.recognized() })
	selected := ui.NewSet[int64]()
	scopedFiles := func() []marketFile {
		if len(recognized) == emptyCount || scope.Get() == keyMarketAllFiles {
			return r.files
		}
		return recognized
	}
	targets := ui.NewMemoFunc(func() platformTargets {
		options := make(platformTargets)
		for _, file := range scopedFiles() {
			if file.auxiliary {
				continue
			}
			options.add(marketSystemKey(file.platform), marketArchKey(file.arch))
		}
		return options
	}, nil)
	rows := ui.NewMemoFunc(func() []marketFile {
		source := scopedFiles()
		osKey, archKey := system.Get(), arch.Get()
		out := make([]marketFile, emptyCount, len(source))
		for _, a := range source {
			if marketTabMatch(a.platform, a.arch, osKey, archKey) {
				out = append(out, a)
			}
		}
		return out
	}, nil)
	ui.WatchFunc(rows.Get, func(_, _ []marketFile) { selected.Clear() }, nil)
	picked := func() []marketFile {
		var files []marketFile
		for _, f := range rows.Get() {
			if selected.Has(f.ID) {
				files = append(files, f)
			}
		}
		return files
	}
	batch := func() { download(picked()) }
	showScope := len(recognized) > emptyCount && len(recognized) < len(r.files)
	bar := ui.Row().Hidden(func() bool {
		options := targets.Get()
		// The all-systems entry holds the union of available architectures.
		return !showScope && len(options)-singleItem <= singleItem && len(options[keyReleasePlatform]) <= singleItem
	}).Style(s.Width(s.Fill), s.Shrink(dip0), s.Wrap(true))
	width := bar.Size()
	bar.Style(s.Dynamic(func() s.Attr {
		if width.Get().Width < marketTabsCompactWidth {
			return s.Gap(dip4)
		}
		return s.Gap(dip10)
	}))
	bar.Children(func() {
		size := compactTabs
		size.inset = func() float32 {
			switch w := width.Get().Width; {
			case w < marketTabsCompactWidth:
				return dip3
			case w < marketTabsMediumWidth:
				return dip4
			case w < marketTabsFullWidth:
				return dip6
			default:
				return dip8
			}
		}
		scopeSize := size
		scopeSize.label = func(key string) string {
			if key == keyMarketMatches {
				return fmt.Sprintf(v.tr(key)(), len(recognized))
			}
			return fmt.Sprintf(v.tr(key)(), len(r.files))
		}
		if showScope {
			v.filterTabs(scope, scopeSize, keyMarketMatches, keyMarketAllFiles)
		}
		v.platformTabs(system, arch, size, targets.Get, true)
	})
	ui.Show(func() bool { return len(rows.Get()) == emptyCount }, func() {
		key := keyReleaseNoMatches
		if len(r.files) == emptyCount {
			key = catNoFiles
		}
		ui.Text(v.tr(key)).Style(captionStyle)
	}, func() {
		list := ui.List(rows.Get, func(a marketFile) int64 { return a.ID }, func(a marketFile, _ ui.ListRow) {
			checked := ui.NewSignal(selected.Has(a.ID))
			ui.Watch(func() bool { return selected.Has(a.ID) }, func(on, _ bool) { checked.Set(on) })
			ui.Row().Style(rowStyle, listRowStyle, s.Height(dip60), s.Padding(dip0, dip12), s.When(checked.Get, s.Background(insetColor))).Children(func() {
				content := func() {
					ui.Icon(icons.Must(iconFileText)).Style(s.Width(dip18), s.Height(dip18), s.TextColor(accentText))
					ui.Column().Style(flexible, s.Gap(dip3)).Children(func() {
						if title := a.label(v.language.Get()); title != emptyString {
							ui.Text(title).Style(labelStyle, s.SingleLine(true)).TooltipTruncated()
						}
						ui.Text(a.Name).Style(captionStyle, s.SingleLine(true), s.Font(monospaceFont)).TooltipTruncated()
					})
				}
				if canSelect {
					ui.Checkbox(checked, emptyString).Label(a.Name).Style(rowStyle, flexible, s.Padding(dip0)).OnChange(func() { selected.Set(a.ID, checked.Peek()) }).Children(content)
				} else {
					ui.Row().Style(rowStyle, flexible).Children(content)
				}
				if a.recommended {
					ui.Text(v.tr(keyMarketRuleMatch)).Style(badgeStyle(accentText, insetColor))
				}
				ui.Text(size(a.Size)).Style(versionStyle, s.FontSize(fontSize12))
				v.inlineDownload(func() progressSample { return v.marketTransfer(i, r, []marketFile{a}) }, inlineAsset, nil, func() {
					v.ioAction(keyDownload, v.tr(keyDownload), func() { download([]marketFile{a}) }).Style(marketSmall, assetActionStyle, s.When(func() bool { return a.recommended && r.plan != nil && r.plan.Choice.History == unsetID }, primaryStyle, assetActionStyle)).Disabled(d.busy)
				})
			})
		}).EstimatedRowHeight(dip60).RowStyle(s.Of(s.Padding(dip0), s.Background(s.Transparent), s.TextColor(s.Palette.Text))).Style(s.Width(s.Fill), hairline, s.Radius(dip8), s.Padding(dip0), s.Dynamic(func() s.Attr { return s.Height(min(dip360, float32(len(rows.Get()))*dip60+dip4)) }))
		verticalScroll(list.Element)
	})
	ui.Show(func() bool { return selected.Len() > emptyCount }, func() {
		ui.Row().Style(rowStyle, hairline, s.Background(insetColor), s.Radius(dip8), s.Padding(dip8, dip12)).Children(func() {
			ui.Text(func() string {
				var total int64
				for _, f := range picked() {
					total += f.Size
				}
				return fmt.Sprintf(v.tr(keyMarketSelected)(), selected.Len(), size(total))
			}).Style(labelStyle, flexible, s.SingleLine(true)).TooltipTruncated()
			ui.Button(v.tr(catPickNone)).Style(marketSmall).OnClick(func() { selected.Clear() })
			v.inlineDownload(func() progressSample {
				files := picked()
				if len(files) == emptyCount {
					return progressSample{}
				}
				return v.marketTransfer(i, r, files)
			}, inlineCard, nil, func() {
				ui.Button(func() string { return fmt.Sprintf(v.tr(keyMarketBulk)(), selected.Len()) }).Style(primaryStyle).Disabled(d.busy).OnClick(batch)
			})
		})
	})
	open := ui.NewSignal(false)
	v.ioAction(iconArrowDownS, v.tr(keyMarketRules), func() { open.Set(!open.Peek()) }).Style(quietButtonStyle, captionStyle, s.AlignSelf(s.Start), s.Padding(dip0, dip4))
	disclosure(open.Get, s.Gap(dip6), func() {
		for _, result := range r.results {
			name := result.ID
			for _, p := range i.Package.Profiles {
				if p.ID == result.ID {
					name = p.Name
					break
				}
			}
			ui.Text(func() string {
				return strings.Join([]string{name, orDash(result.Group), d.status(result)}, tripleSpace)
			}).Style(captionStyle)
		}
		if r.plan != nil {
			for _, file := range r.plan.Files {
				if len(file.Conflicts) != emptyCount {
					ui.Text(file.Asset.Name+tripleSpace+strings.Join(file.Conflicts, catalogSeparator)).Style(captionStyle, s.TextColor(s.Palette.Danger))
				}
			}
		}
	})
}

func (d *catalogUI) rememberRelease(i *app.CatalogItem, r *marketRelease) {
	if r == nil || r.plan != nil && r.plan.MarketSnapshot() {
		if d.live[i.Package.ID] != nil {
			delete(d.live, i.Package.ID)
			d.refreshed.Set(d.refreshed.Peek() + singleItem)
		}
		return
	}
	d.live[i.Package.ID] = r
	d.refreshed.Set(d.refreshed.Peek() + singleItem)
}

func (v *desktopShell) marketCacheStatus(i *app.CatalogItem, r *marketRelease, hasBadge bool) {
	if r.warning == emptyString && (r.plan == nil || !r.plan.Cached) {
		return
	}
	line(func() {
		if r.warning != emptyString {
			ui.Text(v.tr(r.warning)).Style(captionStyle, s.TextColor(s.Palette.Danger))
		}
		at := r.checkedAt
		if at.IsZero() {
			at = marketChecked(i)
		} else if !hasBadge {
			ui.Text(v.tr(keyCached)).Style(captionStyle)
		}
		ui.Text(func() string { return v.tr(keyLastChecked)() + tripleSpace + date(at) }).Style(captionStyle)
	})
}
