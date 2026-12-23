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
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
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
	dir        *ui.Signal[string]
	selected   *ui.Set[int64]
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
	q := &marketDownload{d: d, item: i, release: ui.NewSignal[*marketRelease](nil), dir: ui.NewSignal(d.v.prefs.Peek().Directory), selected: ui.NewSet[int64](), requested: files, also: ui.NewSignal(false), filter: newMarketFilters()}
	if source != nil && source.plan != nil {
		q.history = source.plan.Choice.History
		q.historyTag = source.plan.Choice.HistoryTag
	}
	d.problem.Set(emptyString)
	d.quick.Set(q)
	q.load(source, false)
	return q
}

func (q *marketDownload) load(source *marketRelease, retry bool) {
	d := q.d
	choice := d.choice(q.item)
	if retry {
		choice.History, choice.HistoryTag = q.history, q.historyTag
		if source != nil {
			q.previous = source.plan
		}
		q.filter = newMarketFilters()
		q.release.Set(nil)
	}
	dir := q.dir.Peek()
	d.run(func(ctx context.Context) (func(), error) {
		if dir == emptyString {
			dir, _ = downloadDirectory(emptyString)
		}
		r := source
		if retry || r == nil || r.plan == nil {
			var err error
			r, err = d.marketRelease(ctx, q.item, choice, retry)
			if err != nil {
				if marketReleaseRevoked(err) {
					return func() {
						d.rememberRelease(q.item, nil)
						if q.onRefresh != nil {
							q.onRefresh(nil)
						}
					}, err
				}
				return nil, err
			}
		}
		return func() {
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
	if len(r.files) > emptyCount && r.files[firstIndex].recommended && !q.changed {
		f := r.files[firstIndex]
		q.selected.Set(f.ID, true)
		if string(f.platform) == runtime.GOOS {
			q.filter.os.Set(f.platform)
		}
		if string(f.arch) == runtime.GOARCH {
			q.filter.arch.Set(f.arch)
		}
	}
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

func (q *marketDownload) enqueue() {
	d, v := q.d, q.d.v
	ids, dir, plan := q.selected.PeekKeys(), q.dir.Peek(), *q.release.Peek().plan
	also := q.also.Peek() && d.owned(q.item) == nil
	origin := v.navigation
	d.run(func(ctx context.Context) (func(), error) {
		result, err := v.app.EnqueueCatalog(ctx, plan, ids, dir)
		// Admitted tasks must be dispatched even if the dialog has just closed.
		v.post(func() {
			v.refreshTasks(false)
			for _, task := range result.Added {
				v.resume(task.ID)
			}
			if result.Skipped > emptyCount {
				v.notice(keyAlreadyQueued)
			}
		})
		var addErr error
		if also && len(result.Added) > emptyCount {
			addErr = v.app.AddMarketApp(ctx, plan.Choice)
		}
		return func() {
			if err != nil {
				if len(result.Failed) > emptyCount {
					var names []string
					for _, failed := range result.Failed {
						names = append(names, failed.Name)
					}
					v.alert(fmt.Sprintf(v.tr(catFailed)(), strings.Join(names, catalogSeparator)) + lineBreak + errorText(v.language.Get(), err, false))
				}
				return
			}
			if addErr != nil && !errors.Is(addErr, library.ErrAlreadyAdded) {
				v.notice(keyMarketAddFailed)
			}
			d.quick.Set(nil)
			if len(result.Added) > emptyCount && origin == v.navigation {
				d.item.Set(nil)
				v.showDownloads()
			}
		}, err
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
		ui.Show(d.busy, func() { ui.Spinner().Label(v.tr(catLoading)) })
		iconButton(keyRefresh, v.tr(catLive), func() { q.load(q.release.Peek(), true) }).Disabled(d.busy)
		iconButton(iconClose, v.tr(keyDismiss), closeDialog)
	})
	preferenceDivider()
	body := scrollView().Style(pageFill)
	bodySize := body.Size()
	body.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinHeight(func() float32 { return bodySize.Get().Height }), s.Padding(dip16, dip20), s.Gap(dip12)).Children(func() {
			ui.Show(func() bool { return d.problem.Get() != emptyString }, func() {
				line(func() {
					ui.Text(func() string { return v.tr(d.problem.Get())() }).Style(labelStyle, flexible, s.TextColor(s.Palette.Danger))
				})
			})
			ui.DynamicOn(q.release.Get, func(r *marketRelease) {
				if r == nil {
					return
				}
				v.marketCacheStatus(i, r, false)
				q.filePicker(r)
				ui.Text(v.tr(keyMarketPath)).Style(labelStyle)
				line(func() {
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
		})
	})
	preferenceDivider()
	ui.Row().Style(rowStyle, s.Background(insetColor), s.Radius(dip0, dip0, dip16, dip16), s.Padding(dip14, dip20), s.Shrink(dip0)).Children(func() {
		space()
		ui.Button(v.tr(keyCancel)).Style(controlStyle, hairline, s.Height(dip36)).OnClick(closeDialog)
		v.ioAction(keyDownload, v.tr(keyMarketStart), q.enqueue).Style(primaryStyle, s.Height(dip36)).Disabled(func() bool {
			return d.busy.Get() || q.release.Get() == nil || q.dir.Get() == emptyString || q.selected.Len() == emptyCount
		})
	})
}

func (q *marketDownload) filePicker(r *marketRelease) {
	v := q.d.v
	multi := len(q.requested) > singleItem
	if !multi {
		q.filter.controls(v, r.files)
	}
	rows := ui.NewMemoFunc(func() []marketFile {
		var files []marketFile
		for _, a := range r.files {
			if q.filter.matches(a) {
				files = append(files, a)
			}
		}
		return files
	}, nil)
	ui.WatchFunc(rows.Get, func(files, previous []marketFile) {
		if previous == nil {
			return
		}
		for _, id := range q.selected.PeekKeys() {
			if !slices.ContainsFunc(files, func(a marketFile) bool { return a.ID == id }) {
				q.selected.Set(id, false)
			}
		}
	}, nil)
	if q.changed {
		ui.Text(v.tr(keyMarketChanged)).Style(labelStyle, s.TextColor(accentText))
	}
	if !multi && !q.changed && len(r.files) != emptyCount {
		f := r.files[firstIndex]
		if f.recommended {
			ui.Show(func() bool { return q.filter.matches(f) }, func() {
				ui.Text(v.tr(keyMarketRecommended)).Style(labelStyle)
				q.fileRow(f, true, false)
			})
		} else {
			ui.Text(v.tr(keyMarketManual)).Style(captionStyle)
		}
	}
	ui.Text(func() string {
		if multi {
			var total int64
			for _, f := range r.files {
				if q.selected.Has(f.ID) {
					total += f.Size
				}
			}
			return fmt.Sprintf(v.tr(keyMarketSelected)(), q.selected.Len(), size(total))
		}
		return fmt.Sprintf(v.tr(keyMarketAvailable)(), len(rows.Get()))
	}).Style(labelStyle)
	ui.Show(func() bool { return len(rows.Get()) > emptyCount }, func() {
		list := ui.List(rows.Get, func(f marketFile) int64 { return f.ID }, func(f marketFile, _ ui.ListRow) { q.fileRow(f, false, multi) }).
			EstimatedRowHeight(dip36).RowStyle(s.Of(s.Padding(dip0), s.Background(s.Transparent), s.TextColor(s.Palette.Text))).
			Style(hairline, s.Radius(dip9), s.Padding(dip0), s.Width(s.Fill), s.Grow(flexUnit), s.Height(dip80),
				s.MaxHeight(func() float32 { return float32(len(rows.Get()))*dip36 + dip4 }))
		verticalScroll(list.Element)
	}, func() { ui.Text(v.tr(catNoFiles)).Style(captionStyle) })
}
func (q *marketDownload) fileRow(f marketFile, featured, multi bool) {
	v := q.d.v
	selected := func() bool { return q.selected.Has(f.ID) }
	role, radius := ui.RoleRadio, float32(dip8)
	if multi {
		role, radius = ui.RoleCheckBox, dip4
	}
	// Keep the size column aligned and outside the overlay scrollbar's hit area.
	button := ui.Button(emptyString).Label(f.Name).Role(role).Checked(selected).Style(
		quietButtonStyle, rowStyle, listRowStyle, s.Height(dip36), s.Radius(dip0),
		s.Padding(dip0, dip10+scrollTrack, dip0, dip10), s.When(selected, s.Background(insetColor)),
	).OnClick(func() {
		if multi {
			q.selected.Set(f.ID, !selected())
			return
		}
		q.selected.Clear()
		q.selected.Set(f.ID, true)
	})
	if featured {
		button.Style(hairline, s.When(selected, s.BorderColor(accentText)), s.Height(dip60), s.Radius(dip10))
	}
	button.Children(func() {
		target := f.label()
		ui.Box().Style(s.Width(dip16), s.Height(dip16), s.Shrink(dip0), s.Radius(radius),
			s.Align(s.Center), s.Justify(s.Center), hairline, s.BorderColor(s.Palette.TextMuted),
			s.When(selected, s.Background(accentFill), s.BorderColor(accentFill))).Children(func() {
			ui.Show(selected, func() {
				ui.Icon(icons.Must(iconCheck)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(white))
			})
		})
		ui.Column().Style(flexible, s.Gap(dip3)).Children(func() {
			ui.Text(f.Name).Style(versionStyle, s.FontSize(fontSize12)).TooltipTruncated()
			if featured && target != emptyString {
				ui.Text(target).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			}
		})
		if featured {
			ui.Text(v.tr(keyMarketRuleMatch)).Style(badgeStyle(accentText, insetColor))
		} else if target != emptyString {
			ui.Text(target).Style(captionStyle, s.SingleLine(true), s.MaxWidth(dip164)).TooltipTruncated()
		}
		ui.Text(size(f.Size)).Style(versionStyle, s.FontSize(fontSize12), s.Shrink(dip0))
	})
}
