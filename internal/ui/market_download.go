package ui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

const (
	quickMinWidth  = 760
	quickMinHeight = 552
	quickMaxWidth  = dip1100
	quickMaxHeight = dip820
)

type marketDownload struct {
	d          *catalogUI
	item       *app.CatalogItem
	release    *ui.Signal[*marketRelease]
	loading    *ui.Signal[bool]
	assets     github.Release
	matches    map[int64]assetmatch.Match
	dir        *ui.Signal[string]
	selected   *ui.Set[int64]
	multi      *ui.Signal[bool]
	also       *ui.Signal[bool]
	requested  []marketFile
	previous   *app.CatalogPlan
	onRefresh  func(*marketRelease)
	filter     marketFilters
	changed    bool
	history    int64
	historyTag string
}

func (d *catalogUI) startQuick(i *app.CatalogItem, source *marketRelease, files []marketFile) *marketDownload {
	if d.busy.Peek() {
		return nil
	}
	q := &marketDownload{
		d: d, item: i, release: ui.NewSignal[*marketRelease](nil), loading: ui.NewSignal(false),
		dir: ui.NewSignal(d.v.prefs.Peek().Directory), selected: ui.NewSet[int64](),
		multi: ui.NewSignal(len(files) > singleItem), requested: files, also: ui.NewSignal(false), filter: newMarketFilters(),
	}
	if source != nil && source.plan != nil {
		q.history = source.plan.Choice.History
		q.historyTag = source.plan.Choice.HistoryTag
	} else if source != nil && source.tracked != nil {
		// A tracked release may be newer than the catalog snapshot. Resolve
		// that exact release before offering any of its files.
		q.history, q.historyTag = source.tracked.ID, source.tag
	}
	d.quick.Set(q)
	q.load(source, false)
	return q
}

func (q *marketDownload) load(source *marketRelease, retry bool) {
	d := q.d
	if d.busy.Peek() || d.v.app == nil {
		return
	}
	q.loading.Set(true)
	choice := d.choice(q.item)
	choice.History, choice.HistoryTag = q.history, q.historyTag
	if retry && source != nil {
		q.previous = source.plan
	}
	dir := q.dir.Peek()
	d.run(func(ctx context.Context) (func(), error) {
		if dir == emptyString {
			dir, _ = downloadDirectory(emptyString)
		}
		r := source
		refresh := retry || r == nil || r.plan == nil
		if refresh {
			var err error
			r, err = d.marketRelease(ctx, q.item, choice, retry)
			if err != nil {
				return func() {
					q.loading.Set(false)
					if marketReleaseRevoked(err) {
						q.release.Set(nil)
						d.rememberRelease(q.item, nil)
						if q.onRefresh != nil {
							q.onRefresh(nil)
						}
					}
				}, err
			}
		}
		assets, matches := r.quickAssets()
		return func() {
			q.loading.Set(false)
			if refresh {
				d.feedback(r.warning)
			}
			q.assets, q.matches = assets, matches
			q.dir.Set(dir)
			if q.history == unsetID && (retry || source == nil) {
				d.rememberRelease(q.item, r)
			}
			if retry && q.onRefresh != nil {
				q.onRefresh(r)
			}
			q.prepare(r, retry)
			q.release.Set(r)
		}, nil
	})
}

func sameMarketFile(old, next app.CatalogFile) bool {
	a, b := old.Asset, next.Asset
	if a.ID != b.ID || a.Name != b.Name || a.Size != b.Size {
		return false
	}
	if a.UpdatedAt != emptyString && a.UpdatedAt != b.UpdatedAt {
		return false
	}
	if sum := a.SHA256(); sum != emptyString {
		return strings.EqualFold(sum, b.SHA256())
	}
	return old.Expected == emptyString || strings.EqualFold(old.Expected, b.SHA256()) || strings.EqualFold(old.Expected, next.Expected)
}

func (q *marketDownload) prepare(r *marketRelease, refresh bool) {
	// Compare with the last displayed plan, including a historical release.
	// The initial picks no longer represent the user's choices after edits.
	if refresh && q.previous != nil {
		old, next := q.previous, r.plan
		q.previous = nil
		q.changed = old.RepoID != next.RepoID || old.ReleaseID != next.ReleaseID || old.Tag != next.Tag
		if q.changed {
			q.selected.Clear()
			return
		}
		files := make(map[int64]app.CatalogFile, len(next.Files))
		for _, file := range next.Files {
			files[file.Asset.ID] = file
		}
		for _, file := range old.Files {
			id := file.Asset.ID
			if q.selected.PeekHas(id) && !sameMarketFile(file, files[id]) {
				q.selected.Set(id, false)
				q.changed = true
			}
		}
		return
	}
	q.changed = refresh && differs(q.item.Display, *r.plan)
	if len(q.requested) != emptyCount {
		for _, f := range q.requested {
			if !slices.ContainsFunc(r.files, func(a marketFile) bool { return a.ID == f.ID && a.Name == f.Name && a.Size == f.Size }) {
				q.changed = true
				break
			}
		}
		if !q.changed {
			for _, f := range q.requested {
				q.selected.Set(f.ID, true)
			}
		}
		return
	}
	os, arch := r.defaultTarget()
	q.filter.os.Set(os)
	q.filter.arch.Set(arch)
}

func (q *marketDownload) chooseDir() {
	d := q.d
	title := d.v.tr(catDestination)()
	dir := q.dir.Peek()
	d.run(func(ctx context.Context) (func(), error) {
		dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{DefaultPath: pickerDirectory(dir, systemDownloads), Directory: true, CreateDirectories: true, Title: title, Parent: *d.v.win})
		if err != nil || len(dirs) == emptyCount || ctx.Err() != nil {
			return nil, err
		}
		return func() { q.dir.Set(dirs[firstIndex]) }, nil
	})
}

func (d *catalogUI) resumeMarket(plan app.CatalogPlan, assetID int64, st assetStatus) {
	v := d.v
	d.run(func(ctx context.Context) (func(), error) {
		if err := v.app.CheckMarketResume(ctx, plan, assetID, st.id); err != nil {
			return nil, err
		}
		return func() { v.resumeAsset(st) }, nil
	})
}

func (v *desktopShell) enqueueMarket(ctx context.Context, plan app.CatalogPlan, ids []int64, dir string, action app.MarketDownloadAction) (app.MarketDownloadResult, error) {
	result, err := v.app.EnqueueMarket(ctx, plan, ids, dir, action)
	// Admitted tasks must be dispatched even if the dialog has just closed.
	v.post(func() {
		v.assetFiles.restored(result.Reused)
		v.refreshTasks(false)
		for _, task := range result.Added {
			v.resume(task.ID)
		}
		if result.Skipped > emptyCount {
			v.notice(keyAlreadyQueued)
		}
	})
	return result, err
}

// The same attachment can be visible in the picker and the inspector
// before the engine has published a task. Exclude it from multi-select too.
func (d *catalogUI) attachmentStatus(release func() github.Release, files func() []github.Asset) func(github.Asset) assetStatus {
	return d.v.withAdmission(d.v.observeAssets(d.v.page.Peek(), release, files))
}

// A confirmed download belongs to the application. Closing the detail
// cancels its preview requests, but must not cancel admission or hide errors.
func (d *catalogUI) downloadRecommended(i *app.CatalogItem, shown *marketRelease, file github.Asset, st assetStatus) {
	v := d.v
	if v.app == nil || v.admitting.PeekHas(file.ID) {
		return
	}
	v.admitting.Add(file.ID)
	choice, directory := d.choice(i), v.prefs.Peek().Directory
	view, live := d.view.Peek(), d.live[i.Package.ID]
	v.window.CloseToast(keyMarketRefreshFailed)
	v.work(func() {
		resolved, err := d.resolveRecommendation(v.ctx, i, choice, shown, file)
		if err == nil && st.canEnqueue() {
			var dir string
			dir, err = downloadDirectory(directory)
			if err == nil {
				action := app.MarketDownload
				if st.state == downloader.StateCompleted {
					action = app.MarketDownloadAgain
				}
				_, err = v.enqueueMarket(v.ctx, *resolved.plan, []int64{file.ID}, dir, action)
			}
		} else if err == nil {
			err = v.app.CheckMarketResume(v.ctx, *resolved.plan, file.ID, st.id)
			if err == nil {
				v.post(func() { v.resumeAsset(st) })
			}
		}
		v.post(func() {
			// Publish a changed recommendation without starting a different
			// download or overwriting a newer refresh from another view.
			v.admitting.Delete(file.ID)
			if resolved != nil && resolved != shown && resolved.plan.Choice.History == unsetID && d.view.Peek() == view && d.live[i.Package.ID] == live {
				d.rememberRelease(i, resolved)
				if err == catalog.ErrChanged && !resolved.plan.MarketSnapshot() {
					d.feedback(keyMarketChanged)
					return
				}
			}
			d.reportError(err)
		})
	})
}

// An unverified snapshot may require a lookup. Never silently switch the
// clicked file to a newer recommendation.
func (d *catalogUI) resolveRecommendation(ctx context.Context, i *app.CatalogItem, choice app.CatalogChoice, shown *marketRelease, file github.Asset) (*marketRelease, error) {
	resolved := shown
	if shown.plan == nil {
		r, err := d.marketRelease(ctx, i, choice, false)
		if err == nil && shown.tracked != nil && r.plan.MarketSnapshot() && (r.plan.ReleaseID != shown.tracked.ID || r.tag != shown.tag) {
			choice.History, choice.HistoryTag = shown.tracked.ID, shown.tag
			r, err = d.marketRelease(ctx, i, choice, false)
		}
		if err != nil {
			return nil, err
		}
		resolved = r
	}
	// A tag lookup from another view can have newer assets than either
	// the cached head or the plan held by an already open detail.
	next, err := d.v.app.UpdatedMarketPlan(ctx, *resolved.plan)
	if err != nil {
		return nil, err
	}
	if next != nil {
		resolved, err = prepareMarketRelease(ctx, i, next.Choice, *next, nil)
		if err != nil {
			return nil, err
		}
	}
	plan := resolved.plan
	release := shown.identity(i)
	selected := app.CatalogFile{Asset: file, Expected: file.CatalogSHA256}
	if plan.RepoID != release.RepositoryID || plan.ReleaseID != release.ID || plan.Tag != release.Tag ||
		resolved.installer().ID != file.ID ||
		!slices.ContainsFunc(plan.Files, func(next app.CatalogFile) bool { return sameMarketFile(selected, next) }) {
		return resolved, catalog.ErrChanged
	}
	return resolved, nil
}

func (q *marketDownload) enqueue(ids []int64) {
	d, v := q.d, q.d.v
	dir, plan := q.dir.Peek(), *q.release.Peek().plan
	action := app.MarketDownload
	if q.also.Peek() && d.owned(q.item) == nil {
		action = app.MarketDownloadAndBookmark
	}
	d.run(func(ctx context.Context) (func(), error) {
		result, err := v.enqueueMarket(ctx, plan, ids, dir, action)
		addErr := result.BookmarkErr
		if err != nil {
			if len(result.Failed) == emptyCount {
				return nil, err
			}
			return func() {
				var names []string
				for _, failed := range result.Failed {
					names = append(names, failed.Name)
				}
				v.alert(fmt.Sprintf(v.tr(catFailed)(), strings.Join(names, catalogSeparator)) + lineBreak + errorText(v.language.Get(), err, false))
			}, nil
		}
		return func() {
			if addErr != nil && !errors.Is(addErr, library.ErrAlreadyAdded) {
				d.feedback(keyMarketAddFailed)
			}
			if action == app.MarketDownloadAndBookmark && addErr == nil && len(result.Added) > emptyCount {
				q.also.Set(false)
			}
			if q.selected.PeekLen() == emptyCount {
				q.multi.Set(false)
			}
		}, nil
	})
}

func quickDialogSize(window ui.Size) ui.Size {
	return ui.Size{
		Width:  min(window.Width-dip48, quickMaxWidth, max(quickMinWidth, window.Width*ratio0p74)),
		Height: min(window.Height-dip48, quickMaxHeight, max(quickMinHeight, window.Height*ratio0p8)),
	}
}

func (q *marketDownload) dialog(panel ui.Element) {
	d, i := q.d, q.item
	v := d.v
	closeDialog := func() { d.quick.Set(nil) }
	motion := detailMotion
	if v.window.Preferences().ReduceMotion {
		motion = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: disableAnimation}, ExitDuration: disableAnimation})
	}
	panel.Style(motion, hairline, s.Background(s.Palette.Surface), s.Radius(dip16), s.Padding(dip0), s.Gap(dip0), s.Dynamic(func() s.Attr {
		size := quickDialogSize(v.viewport.Get())
		return s.Of(s.Width(size.Width), s.MaxWidth(size.Width), s.Height(size.Height))
	}))
	ui.Row().Style(rowStyle, s.Gap(dip12), s.Padding(dip16, dip20), s.Shrink(dip0)).Children(func() {
		d.marketArt(i, d.owned(i), dip48)
		ui.Column().Style(flexible, s.Gap(dip5)).Children(func() {
			line(func() {
				ui.Text(i.Package.Name).Style(headingStyle, s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
				ui.Show(func() bool { return q.release.Get() != nil }, func() {
					ui.Text(func() string {
						if r := q.release.Get(); r != nil {
							return r.tag
						}
						return emptyString
					}).Style(badgeStyle(s.Palette.Success, insetColor), s.MaxWidth(dip130), s.SingleLine(true)).TooltipTruncated()
				})
			})
			ui.Text(marketRepo(i.Package)).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true)).TooltipTruncated()
		})
		iconControl(v.tr(catLive), func() { q.load(q.release.Peek(), true) }).Disabled(d.busy).Busy(q.loading).Children(func() {
			ui.DynamicOn(q.loading.Get, v.marketRefreshIcon)
		})
		iconButton(iconClose, v.tr(keyDismiss), closeDialog)
	})
	preferenceDivider()
	ui.Column().Style(pageFill, s.Padding(dip16, dip20), s.Gap(dip12)).Children(func() {
		ui.DynamicOn(q.release.Get, func(r *marketRelease) {
			if r == nil {
				ui.Show(q.loading.Get, func() {
					ui.Box().Style(pageFill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(v.tr(catLoading)).Style(captionStyle)
					})
				}, func() {
					ui.Box().Style(pageFill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Button(v.tr(keyAssetRetry)).Style(controlStyle).OnClick(func() { q.load(nil, true) })
					})
				})
				return
			}
			v.marketCacheStatus(i, r, false)
			q.filePicker(r)
		})
	})
	preferenceDivider()
	ui.Column().Style(s.Padding(dip14, dip20), s.Gap(dip8), s.Shrink(dip0)).Children(func() {
		line(func() {
			ui.Text(v.tr(keyMarketPath)).Style(labelStyle)
			ui.Text(func() string {
				if q.dir.Get() == emptyString {
					return v.tr(keyDirectoryMissing)()
				}
				return q.dir.Get()
			}).Style(captionStyle, flexible, s.Font(monospaceFont), hairline, s.Radius(dip7), s.Background(insetColor), s.Padding(dip10), s.SingleLine(true)).TooltipTruncated()
			ui.Button(v.tr(keyTaskChangeDir)).Style(controlStyle, hairline, s.Height(dip36)).Disabled(d.busy).OnClick(q.chooseDir)
		})
		ui.Show(func() bool { return d.owned(i) == nil }, func() {
			ui.Checkbox(q.also, emptyString).Label(v.tr(keyMarketAlso)).Children(func() { ui.Text(v.tr(keyMarketAlso)).Style(labelStyle) }).Tooltip(v.tr(keyMarketAlsoHint))
		})
	})
}

// Keep the catalog's extra digest separate from the official asset metadata.
// Ranking supplies display metadata only. The catalog owns recommendations,
// ordering, and the set of files that can be enqueued.
func (r *marketRelease) quickAssets() (github.Release, map[int64]assetmatch.Match) {
	p := r.plan
	release := github.Release{RepositoryID: p.RepoID, ID: p.ReleaseID, Provider: p.Provider, Owner: p.Owner, Repo: p.Repo, Tag: p.Tag, Prerelease: p.Prerelease}
	for _, file := range p.Files {
		file.Asset.CatalogSHA256 = file.Expected
		release.Assets = append(release.Assets, file.Asset)
	}
	rows := make(map[int64]assetmatch.Match, len(release.Assets))
	for _, row := range assetmatch.Rank(release, runtime.GOOS, runtime.GOARCH) {
		rows[row.ID] = row
	}
	return release, rows
}

func (q *marketDownload) filePicker(r *marketRelease) {
	v := q.d.v
	release, matches := q.assets, q.matches
	status := q.d.attachmentStatus(func() github.Release { return release }, func() []github.Asset { return release.Assets })
	disabled := func() bool { return q.d.busy.Get() || q.dir.Get() == emptyString }
	multi := q.multi
	canSelect := multipleMarketFiles(r.files)
	if !canSelect {
		multi.Set(false)
	}
	q.filter.controls(v, r.files)
	if q.changed {
		ui.Text(v.tr(keyMarketChanged)).Style(labelStyle, s.TextColor(accentText))
	}
	rows := ui.NewMemoFunc(func() []marketFile {
		var files []marketFile
		for _, f := range r.files {
			if _, ok := matches[f.ID]; ok && q.filter.matches(f) {
				files = append(files, f)
			}
		}
		return files
	}, nil)
	ui.WatchFunc(func() []int64 {
		var remove []int64
		for _, id := range q.selected.Keys() {
			row, ok := matches[id]
			if !ok || !status(row.Asset).available() || !slices.ContainsFunc(rows.Get(), func(f marketFile) bool { return f.ID == id }) {
				remove = append(remove, id)
			}
		}
		return remove
	}, func(ids, _ []int64) {
		for _, id := range ids {
			q.selected.Delete(id)
		}
	}, nil)
	line(func() {
		ui.Text(func() string { return fmt.Sprintf(v.tr(keyMarketAvailable)(), len(rows.Get())) }).Style(labelStyle)
		if !canSelect {
			return
		}
		space()
		ui.Show(multi.Get, func() {
			ui.Text(func() string {
				var total int64
				for _, f := range rows.Get() {
					if q.selected.Has(f.ID) {
						total += f.Size
					}
				}
				return fmt.Sprintf(v.tr(keyMarketSelected)(), q.selected.Len(), size(total))
			}).Style(captionStyle, s.MinWidth(dip0), s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
			ui.Button(v.tr(keyCancel)).Style(assetSecondary, assetActionStyle).OnClick(func() { q.selected.Clear(); multi.Set(false) })
			v.ioAction(keyDownload, v.tr(keyDownloadSelected), func() { q.enqueue(q.selected.PeekKeys()) }).Style(primaryStyle, assetActionStyle).Disabled(func() bool { return disabled() || q.selected.Len() == emptyCount })
		}, func() {
			ui.Button(v.tr(keyMultiSelect)).Style(assetSecondary, assetActionStyle).Disabled(func() bool { return len(rows.Get()) == emptyCount }).OnClick(func() { q.selected.Clear(); multi.Set(true) })
		})
	})
	ui.Show(func() bool { return len(rows.Get()) > emptyCount }, func() {
		list := ui.List(rows.Get, func(f marketFile) int64 { return f.ID }, func(f marketFile, _ ui.ListRow) {
			row := matches[f.ID]
			row.Recommended, row.Candidate = f.recommended, false
			state := func() assetStatus { return status(row.Asset) }
			selectable := func() bool { return multi.Get() && state().available() }
			toggle := func() {
				if selectable() {
					q.selected.Set(f.ID, !q.selected.PeekHas(f.ID))
				}
			}
			v.assetRow(row, false, toggle, func(button s.Attr) {
				ui.Show(selectable, func() {
					checked := ui.NewSignal(q.selected.PeekHas(f.ID))
					ui.Watch(func() bool { return q.selected.Has(f.ID) }, func(on, _ bool) { checked.Set(on) })
					ui.Checkbox(checked, emptyString).Label(func() string { return fmt.Sprintf(v.tr(keySelectAsset)(), f.Name) }).Style(s.Padding(dip8)).OnChange(func() { q.selected.Set(f.ID, checked.Peek()) })
				}, func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(dip8), s.Shrink(dip0)).Disabled(func() bool { return state().available() && disabled() }).Children(func() {
						v.assetAction(state, func() { q.enqueue([]int64{f.ID}) }, func(st assetStatus) { q.d.resumeMarket(*r.plan, f.ID, st) }, button, assetQuick)
					})
				})
			})
		}).EstimatedRowHeight(dip68).RowStyle(s.Of(s.Padding(dip0, scrollTrack, dip6, dip0), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Style(pageFill, s.Padding(dip0))
		verticalScroll(list.Element)
		if !q.changed && len(q.requested) == singleItem {
			id := q.requested[firstIndex].ID
			if n := slices.IndexFunc(rows.Get(), func(f marketFile) bool { return f.ID == id }); n >= firstIndex {
				list.ScrollTo(n, s.Start)
			}
		}
	}, func() {
		key := keyMarketNoFiles
		if slices.ContainsFunc(r.files, func(f marketFile) bool {
			_, ok := matches[f.ID]
			return ok
		}) {
			key = keyMarketNoFilter
		}
		ui.Text(v.tr(key)).Style(captionStyle)
	})
}
