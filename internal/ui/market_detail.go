package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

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
	selectDevice := func(r *marketRelease) {
		if platform, cpu := r.defaultTarget(); platform != catalog.AnyOS {
			system.Set(marketSystemKey(platform))
			arch.Set(marketArchKey(cpu))
		}
	}
	selectDevice(current.Peek())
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
					}
				}, err
			}

			return func() {
				if id == unsetID {
					d.rememberRelease(i, r)
					// The initial snapshot may omit packages in the full release.
					if !refresh && system.Peek() == keyReleasePlatform && arch.Peek() == keyReleaseArch {
						selectDevice(r)
					}
				}
				d.feedback(r.warning)
				showRelease(r)
			}, nil
		})
	}
	if view := d.view.Peek(); view != nil && view.Binding.IsMarket() {
		// Do not announce an empty file list before the official lookup finishes.
		if v.app != nil && current.Peek() == snapshot && len(snapshot.files) == emptyCount {
			current.Set(unavailable)
		}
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
	tab := ui.NewSignal(keyAppDetails)
	card := ui.NewMemo(func() *library.Card {
		c := d.marketCardData(i, owned())
		c.DisplayName = p.Name
		return &c
	})
	version := ui.NewMemo(func() detailVersion {
		r := current.Get()
		if r == unavailable || r.tag == emDash {
			return detailVersion{}
		}
		info := detailVersion{tag: r.tag, published: r.publishedAt, count: len(r.files), platforms: strings.Join(marketPlatforms(r.files), spacedSlash)}
		if len(r.files) > emptyCount && r.files[firstIndex].recommended {
			info.installer = r.files[firstIndex].Asset
		}
		return info
	})
	release := func() github.Release {
		return github.Release{Owner: p.Repository.Owner, Repo: p.Repository.Name, Tag: version.Get().tag}
	}
	past := func() bool { return state() == keyMarketPast }
	v.applicationDetail(appDetail{
		source: introMarket,
		tab:    tab, id: p.Repository.NumericID(), repo: repo, card: card.Get, version: version.Get,
		notes: func() string { return current.Get().body },
		art:   func() { ui.DynamicOn(owned, func(c *library.Card) { d.marketArt(i, c, dip56) }) },
		actions: func() {
			if p.Policy.Mode != catalog.Pinned {
				v.inspectorVersion(release, func() bool { return false }, func() bool { return false }).Label(v.tr(catHistory)).Style(detailAction, s.Reverse(true)).Disabled(d.busy).OnClick(func() {
					if history.Peek() != nil {
						history.Set(nil)
					} else {
						page(singleItem)
					}
				})
			} else {
				ui.Text(v.tr(keyMarketLocked)).Style(captionStyle)
			}
			v.inspectorLink(release, iconExternalLink)
			v.progressButton(iconRestart, func() string {
				if state() == keyMarketLive {
					return v.tr(keyMarketQuery)()
				}
				return v.tr(catLive)()
			}, d.busy.Get, nil).Style(detailAction).Disabled(d.busy).OnClick(func() { fetch(unsetID, emptyString, true) })
			ui.DynamicOn(owned, func(c *library.Card) {
				d.marketLibraryButton(i, c, detailOutline)
			})
			iconButton(iconClose, v.tr(keyMarketBack), func() { d.item.Set(nil) }).Style(detailOutline)
		},
		status: func() {
			space()
			ui.Text(func() string { return v.tr(state())() }).Hidden(blocked).Style(badgeStyle(accentText, insetColor), s.When(func() bool { return state() == keyMarketLive }, s.TextColor(s.Palette.Success)))
			ui.DynamicOn(current.Get, func(r *marketRelease) {
				if r == unavailable {
					return
				}
				v.marketCacheStatus(i, r, state() == keyCached)
				if r.plan != nil && r.plan.Choice.History == unsetID && differs(i.Display, *r.plan) {
					ui.Text(v.tr(catDifference)).Style(captionStyle, s.TextColor(accentText))
				}
			})
			ui.Show(past, func() {
				ui.Button(v.tr(keyMarketLatest)).Style(detailAction, s.TextColor(accentText)).Disabled(d.busy).OnClick(func() {
					if latest := d.live[p.ID]; latest != nil {
						current.Set(latest)
					} else {
						current.Set(snapshot)
					}
				})
			})
			ui.DynamicOn(history.Get, func(h *catalogHistory) {
				if h == nil {
					return
				}
				line(func() {
					ui.Button(v.tr(catPrevious)).Style(detailAction).Disabled(func() bool { return d.busy.Get() || h.page <= singleItem }).OnClick(func() { page(h.page - singleItem) })
					v.categories.menuButton(v.tr(keyMarketHistory), ui.NewSignal(false), func(m *ui.MenuParts) {
						for _, row := range h.rows {
							menuAction(m, row.Tag, iconBox3).OnClick(func() { fetch(row.ID, row.Tag, false) })
						}
					}).Style(flexible, detailOutline).Disabled(func() bool { return len(h.rows) == emptyCount || d.busy.Get() })
					ui.Button(v.tr(catNext)).Style(detailAction).Disabled(func() bool { return d.busy.Get() || !h.more }).OnClick(func() { page(h.page + singleItem) })
				})
				if len(h.rows) == emptyCount {
					ui.Text(v.tr(catHistoryEmpty)).Style(captionStyle)
				}
			})

		},
		download: func(_ github.Asset) {
			v.inlineDownload(func() progressSample { return v.marketTransfer(i, current.Get(), nil) }, inlineCard, nil, func() {
				v.ioAction(keyDownload, v.tr(keyMarketDownload), func() { download(nil) }).Style(detailPrimary).Disabled(func() bool { return d.busy.Get() || blocked() })
			})
		},
		extra: func() {
			ui.Dynamic(func() {
				v.detailValue(keyMarketCategory, d.marketCategory(p))
				if current.Get().plan == nil && !blocked() {
					v.detailValue(keyMarketOrigin, v.tr(keyMarketSource)())
				}
				verification := catDeclared
				if verified.Get() {
					verification = catVerified
				}
				v.detailValue(keyMarketVerified, v.tr(verification)())
				saved := catPendingApps
				if owned() != nil {
					saved = keyMarketSaved
				}
				v.detailValue(keyMarketSavedState, v.tr(saved)())
			})
		},
		files: func() {
			scrollView().Style(flexible, insetScrollStyle).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(dip12), s.Gap(dip12), detailPanel).Children(func() {
					ui.DynamicOn(current.Get, func(r *marketRelease) {
						if r != unavailable {
							d.marketFiles(i, r, download, system, arch)
						}
					})
				})
			})
		},
	})
}

func (d *catalogUI) marketFiles(i *app.CatalogItem, r *marketRelease, download func([]marketFile), system, arch *ui.Signal[string]) {
	v := d.v
	canSelect := multipleMarketFiles(r.files)
	selected := ui.NewSet[int64]()
	targets := make(platformTargets)
	for _, file := range r.files {
		if file.auxiliary {
			continue
		}
		if file.macUniversal() {
			targets.add(keyReleaseDarwin, keyReleaseAmd64)
			targets.add(keyReleaseDarwin, keyReleaseArm64)
		} else {
			targets.add(marketSystemKey(file.platform), marketArchKey(file.arch))
		}
	}
	rows := ui.NewMemoFunc(func() []marketFile {
		osKey, archKey := system.Get(), arch.Get()
		out := make([]marketFile, emptyCount, len(r.files))
		for _, a := range r.files {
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
	bar := ui.Row().Hidden(func() bool {
		// The all-systems entry holds the union of available architectures.
		return len(targets)-singleItem <= singleItem && len(targets[keyReleasePlatform]) <= singleItem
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
		v.platformTabs(system, arch, size, func() platformTargets { return targets }, true)
	})
	ui.Show(func() bool { return len(rows.Get()) == emptyCount }, func() {
		key := keyReleaseNoMatches
		if len(r.files) == emptyCount {
			key = catNoFiles
		}
		ui.Text(v.tr(key)).Style(captionStyle)
	}, func() {
		drawFile := func(a marketFile) {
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
		}
		ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(dip8)).Children(func() {
			ui.For(rows.Get, func(a marketFile) int64 { return a.ID }, drawFile)
		})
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
	if r.plan == nil || !r.plan.Cached {
		return
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(dip6)).Children(func() {
		at := r.checkedAt
		if at.IsZero() {
			at = i.MarketChecked()
		} else if !hasBadge {
			ui.Text(v.tr(keyCached)).Style(captionStyle)
		}
		ui.Text(func() string { return v.tr(keyLastChecked)() + tripleSpace + date(at) }).Style(captionStyle)
	})
}
