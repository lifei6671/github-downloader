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
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

func marketReleaseRevoked(err error) bool {
	return errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrReleaseWithdrawn) || github.ReleaseAccessDenied(err)
}

func (d *catalogUI) refreshMenuHead(i *app.CatalogItem, choice app.CatalogChoice, page app.CatalogHistoryPage, card func() *library.Card) {
	original := card()
	head, checked := original.Latest, original.Checked
	// Snapshot cards omit the ID for progress matching, but the menu needs
	// it to distinguish a new release published under the same tag.
	known := head
	if known.ID == unsetID && i.Display.Release != nil && i.Display.Release.Tag == head.Tag {
		known.ID = d.marketSnapshot(i).identity(i).ID
	}
	if !slices.ContainsFunc(page.Items, func(row github.Release) bool {
		return app.NewerMenuRelease(row, known)
	}) {
		return
	}
	d.run(func(ctx context.Context) (func(), error) {
		plan, err := page.RefreshLatest(ctx)
		if err != nil {
			return nil, err
		}
		next, err := prepareMarketRelease(ctx, i, choice, plan, nil)
		if err != nil {
			return nil, err
		}
		return func() {
			view := d.view.Peek()
			current := card()
			if view != nil && view.Binding.ID == choice.SourceID && view.Binding.Commit == choice.Commit &&
				view.Binding.Hash == choice.Snapshot && current.Latest.ID == head.ID && current.Latest.Tag == head.Tag &&
				!current.Checked.After(checked) {
				d.rememberRelease(i, next)
			}
		}, nil
	})
}

func (d *catalogUI) marketDetail(i *app.CatalogItem) {
	initialTab := d.initialTab
	d.initialTab = emptyString
	if initialTab == emptyString {
		initialTab = keyAppDetails
	}
	v, p := d.v, i.Package
	owned := func() *library.Card { return d.owned(i) }
	// AwaitMarketArtwork clones the mounted view. Use its complete file list
	// without replacing the dialog or mutating an item held by a worker.
	source := ui.NewMemo(func() *app.CatalogItem {
		if ready := d.artwork.Get(); ready != nil {
			for n := range ready.Items {
				item := &ready.Items[n]
				if item.Package.ID == p.ID && len(item.MarketAssets()) != emptyCount {
					return item
				}
			}
		}
		return i
	})
	snapshot := d.marketSnapshot(source.Get())
	unavailable := &marketRelease{tag: emDash}
	card := ui.NewMemo(func() *library.Card {
		c := d.marketCardData(source.Get(), owned())
		c.DisplayName = p.Name
		return &c
	})
	latestRelease := func() *marketRelease {
		r := card.Get().Latest
		if match := d.cardRelease(source.Get(), r); match != nil {
			return match
		}
		return d.releaseFor(source.Get())
	}
	current := ui.NewSignal(latestRelease())
	system, arch := ui.NewSignal(keyReleasePlatform), ui.NewSignal(keyReleaseArch)
	selectDevice := func(r *marketRelease) {
		if platform, cpu := r.defaultTarget(); platform != catalog.AnyOS {
			system.Set(marketSystemKey(platform))
			arch.Set(marketArchKey(cpu))
		}
	}
	selectDevice(current.Peek())
	blocked := func() bool { return current.Get() == unavailable }
	loadingHistory := ui.NewSignal(false)
	// The shared busy flag clears before the result reaches current. Keep
	// the requested tab available until the initial lookup is applied.
	loadingAssets := ui.NewSignal(false)
	verified := ui.NewSignal(i.Verified)
	showRelease := func(r *marketRelease) {
		if r == nil {
			r = unavailable
		}
		verified.Set(r != unavailable && (i.Verified || !r.checkedAt.IsZero()))
		current.Set(r)
	}
	// Follow the same head as the card, including updates from download
	// validation. Never replace an explicit history selection or a revocation.
	ui.Watch(latestRelease, func(next, previous *marketRelease) {
		r := current.Peek()
		if previous == nil || r == unavailable || r.plan != nil && r.plan.Choice.History != unsetID {
			return
		}
		showRelease(next)
	})
	download := func(files []marketFile) {
		if q := d.startQuick(source.Get(), current.Peek(), files); q != nil {
			q.onRefresh = showRelease
		}
	}
	state := func() string {
		r := current.Get()
		if r.tracked != nil {
			return keyCached
		}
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
		item := source.Get()
		choice := d.choice(i)
		choice.History, choice.HistoryTag = id, tag
		loadingHistory.Set(id != unsetID)
		d.run(func(ctx context.Context) (func(), error) {
			r, err := d.marketRelease(ctx, item, choice, refresh)
			if err != nil {
				return func() {
					loadingHistory.Set(false)
					loadingAssets.Set(false)
					if marketReleaseRevoked(err) && (id == unsetID || tag == current.Peek().tag || !errors.Is(err, github.ErrReleaseWithdrawn)) {
						d.rememberRelease(i, nil)
						showRelease(nil)
					}
				}, err
			}

			return func() {
				loadingHistory.Set(false)
				d.feedback(r.warning)
				if id == unsetID {
					d.rememberRelease(i, r)
					// An automatic lookup may only have the older catalog
					// snapshot. Apply the same freshness decision as the card.
					if latest := latestRelease(); latest.tracked != nil || r.plan.MarketSnapshot() && item != source.Get() {
						r = latest
					}
					if !refresh && system.Peek() == keyReleasePlatform && arch.Peek() == keyReleaseArch {
						selectDevice(r)
					}
				}
				showRelease(r)
				loadingAssets.Set(false)
			}, nil
		})
	}
	if view := d.view.Peek(); view != nil && view.Binding.IsMarket() {
		// Do not announce an empty file list before the official lookup finishes.
		if v.app != nil && current.Peek() == snapshot && len(snapshot.files) == emptyCount {
			current.Set(unavailable)
			loadingAssets.Set(initialTab == keyReleaseAssets)
		}
		fetch(unsetID, emptyString, false)
	}
	repo := marketRepo(p)
	tab := ui.NewSignal(initialTab)
	version := ui.NewMemo(func() detailVersion {
		r := current.Get()
		if r == unavailable || r.tag == emDash {
			return detailVersion{}
		}
		info := detailVersion{tag: r.tag, published: r.publishedAt, count: len(r.files), platforms: strings.Join(marketPlatforms(r.files), spacedSlash)}
		info.installer = r.installer()
		return info
	})
	release := func() github.Release {
		r := current.Get()
		result := r.identity(i)
		result.Tag = version.Get().tag
		result.Body, result.PublishedAt, result.FetchedAt = r.body, r.publishedAt, r.checkedAt
		return result
	}
	past := func() bool { return state() == keyMarketPast }
	v.applicationDetail(appDetail{
		source:        introMarket,
		loadingAssets: loadingAssets.Get,
		tab:           tab, id: p.Repository.NumericID(), repo: repo, card: card.Get, version: version.Get,
		release: release,
		refreshNotes: func() {
			v.progressButton(iconRestart, v.tr(keyRefreshPage), d.busy.Get, nil).Style(detailLinkAction).Disabled(d.busy).OnClick(func() {
				if past() {
					r := current.Peek()
					fetch(r.plan.Choice.History, r.tag, true)
					return
				}
				fetch(unsetID, emptyString, true)
			})
		},
		art: func() {
			ui.DynamicOn(owned, func(c *library.Card) { detailArtwork(i.Package.Name, d.marketBitmap(i, c)) })
		},
		actions: func() {
			if p.Policy.Mode != catalog.Pinned {
				trigger := v.inspectorVersion(release, loadingHistory.Get, func() bool { return false }).Style(detailHeaderAction, s.Reverse(true))
				choice := d.choice(i)
				choice.Profile = deviceProfile(i)
				load := func(ctx context.Context, _ github.Release, n, _ int) (github.ReleaseListPage, error) {
					page, err := v.app.CatalogHistory(d.observeMarketStats(ctx), choice, n)
					if err == nil && page.RefreshLatest != nil {
						v.post(func() {
							if ctx.Err() == nil {
								d.refreshMenuHead(i, choice, page, card.Get)
							}
						})
					}
					return page.ReleaseListPage, err
				}
				accept := func(_ github.ReleaseListPage, err error) bool {
					if err != nil {
						d.reportError(err)
						return false
					}
					verified.Set(true)
					return true
				}
				v.releasePopover(trigger, release, d.busy.Get, func(row github.Release) {
					latest := latestRelease()
					if row.ID != unsetID && row.ID == latest.identity(i).ID && row.Tag == latest.tag {
						current.Set(latest)
						return
					}
					fetch(row.ID, row.Tag, false)
				}, load, accept, v.wideDetail)
			} else {
				ui.Text(v.tr(keyMarketLocked)).Style(captionStyle)
			}
			v.inspectorLink(release)
			v.progressButton(iconRestart, func() string {
				if state() == keyMarketLive {
					return v.tr(keyMarketQuery)()
				}
				return v.tr(catLive)()
			}, func() bool { return d.busy.Get() && !loadingHistory.Get() }, nil).Style(detailHeaderAction).Disabled(d.busy).OnClick(func() { fetch(unsetID, emptyString, true) })
			ui.DynamicOn(owned, func(c *library.Card) {
				d.marketLibraryButton(i, c, detailSoftControl)
			})
			iconButton(iconClose, v.tr(keyMarketBack), func() { d.item.Set(nil) }).Style(detailClose)
		},
		status: func() {
			space()
			ui.Text(func() string { return v.tr(state())() }).Hidden(blocked).Style(detailBadgeStyle(accentText, insetColor), s.When(func() bool { return state() == keyMarketLive }, s.TextColor(s.Palette.Success)))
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
				ui.Button(v.tr(keyMarketLatest)).Style(detailHeaderAction, s.TextColor(accentText)).Disabled(d.busy).OnClick(func() {
					current.Set(latestRelease())
				})
			})
		},
		download: func(file github.Asset) {
			if current.Get().noFiles() {
				ui.Text(v.tr(keyMarketNoFiles)).Style(captionStyle)
				return
			}
			if file.Name != emptyString {
				status := v.observeAssets(pageMarket, release, func() []github.Asset { return []github.Asset{file} })
				v.detailRecommended(file, func() assetStatus { return status(file) }, d.busy.Get, func(st assetStatus) {
					d.downloadRecommended(source.Get(), current.Peek(), file, st)
				})
				return
			}
			files := ui.NewMemoFunc(func() []github.Asset { return current.Get().displayAssets() }, nil)
			v.detailReleaseTransfer(release, files.Get, func() {
				v.ioAction(keyDownload, v.tr(keyMarketDownload), func() { download(nil) }).Style(detailPrimary).Disabled(func() bool { return d.busy.Get() || blocked() })
			})
		},
		extra: func() {
			ui.Dynamic(func() {
				v.detailValue(keyMarketCategory, d.marketCategory(p))
				if current.Get().plan == nil && current.Get().tracked == nil && !blocked() {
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
			// Keep the list, scroll and selection mounted on metadata-only
			// refreshes. Actions still read the latest validated plan.
			list := ui.NewMemoFunc(current.Get, func(a, b *marketRelease) bool {
				return a == b || a != nil && b != nil && a != unavailable && b != unavailable &&
					a.tag == b.tag && a.identity(i).ID == b.identity(i).ID &&
					slices.Equal(a.files, b.files) && slices.Equal(a.displayAssets(), b.displayAssets())
			})
			ui.DynamicOn(list.Get, func(r *marketRelease) {
				if r == unavailable {
					return
				}
				d.marketFiles(i, r, current, download, system, arch, tab)
			})
		},
	})
}

// The catalog owns profile matching and download confirmation. Only the
// presentation and user selection are shared with the library inspector.
type marketAssetActions struct {
	files     map[github.Asset]marketFile
	action    func(marketFile, func() assetStatus, s.Attr)
	selection func(visible, selected func() []github.Asset, checks func() map[github.Asset]*ui.Signal[bool], clear func())
}

func (d *catalogUI) marketFiles(i *app.CatalogItem, r *marketRelease, latest *ui.Signal[*marketRelease], download func([]marketFile), system, arch, tab *ui.Signal[string]) {
	v := d.v
	release := r.identity(i)
	index := &releaseRanking{targets: make(platformTargets)}
	actions := &marketAssetActions{files: make(map[github.Asset]marketFile, len(r.files))}
	release.Assets = r.displayAssets()
	for n, file := range r.files {
		asset := release.Assets[n]
		actions.files[asset] = file
		index.rows = append(index.rows, assetmatch.Match{Asset: asset, Recommended: file.recommended})
		index.names = append(index.names, strings.ToLower(file.Name))
		if file.auxiliary {
			continue
		}
		index.fileCount++
		if file.macUniversal() {
			index.targets.add(keyReleaseDarwin, keyReleaseAmd64)
			index.targets.add(keyReleaseDarwin, keyReleaseArm64)
		} else {
			index.targets.add(marketSystemKey(file.platform), marketArchKey(file.arch))
		}
	}
	// A hidden filter must let companion files through. Keep the dialog's
	// compatible choice for the next version, using "all" only in this list.
	const allAndOnePlatform = 2
	if len(index.targets) == allAndOnePlatform && index.targets[system.Peek()] != nil {
		system = ui.NewSignal(keyReleasePlatform)
	}
	if cpus := index.targets[keyReleasePlatform]; len(cpus) == singleItem && cpus[arch.Peek()] {
		arch = ui.NewSignal(keyReleaseArch)
	}
	actions.action = func(a marketFile, status func() assetStatus, button s.Attr) {
		open := func() { download([]marketFile{a}) }
		ui.Row().Style(s.Align(s.Center), s.Gap(dip8), s.Shrink(dip0)).Disabled(d.busy).Children(func() {
			v.assetAction(status, open, func(st assetStatus) {
				plan := latest.Peek().plan
				if plan == nil {
					open()
					return
				}
				d.resumeMarket(*plan, a.ID, st)
			}, s.Of(button, s.Height(dip32)), assetDetail)
		})
	}
	actions.selection = func(visible, selected func() []github.Asset, checks func() map[github.Asset]*ui.Signal[bool], clear func()) {
		picked := func() []marketFile {
			var out []marketFile
			for _, a := range selected() {
				out = append(out, actions.files[a])
			}
			return out
		}
		ui.Row().Style(rowStyle).Children(func() {
			ui.Button(v.tr(keySelectVisible)).Style(detailHeaderAction).OnClick(func() {
				for _, a := range visible() {
					checks()[a].Set(true)
				}
			})
			ui.Text(func() string {
				var total int64
				files := picked()
				for _, f := range files {
					total += f.Size
				}
				return fmt.Sprintf(v.tr(keyMarketSelected)(), len(files), size(total))
			}).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
			ui.Button(v.tr(catPickNone)).Style(detailHeaderAction).OnClick(clear)
			v.inlineDownload(func() progressSample {
				files := picked()
				if len(files) == emptyCount {
					return progressSample{}
				}
				return v.marketTransfer(i, r, files)
			}, inlineCard, nil, func() {
				ui.Button(func() string { return fmt.Sprintf(v.tr(keyMarketBulk)(), len(selected())) }).Style(detailPrimaryButton).Disabled(func() bool { return d.busy.Get() || len(selected()) == emptyCount }).OnClick(func() { download(picked()) })
			})
		})
	}
	current := func() github.Release {
		value := latest.Get().identity(i)
		value.Assets = release.Assets
		return value
	}
	files := func() []github.Asset { return release.Assets }
	list := inspectorAssets{system: system, arch: arch, ranking: ui.NewSignal(index), files: files, status: d.attachmentStatus(current, files)}
	v.releaseAssets(current, tab, list, assetDetail, actions)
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
