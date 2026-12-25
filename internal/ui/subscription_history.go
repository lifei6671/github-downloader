package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	historyStatusPrefix = "sub_status_"
	historyNotQueuedKey = "sub_not_queued"
	historyDefaultCount = "5"
	historyScopeKey     = "sub_scope"
	historyKeyPrefix    = "sub_"
	historyNextKey      = "sub_next"
	historyCoveredKey   = "sub_covered"
	historyVerifyKey    = "sub_history_verify"
	historyRetryKey     = "sub_history_retry"
	historyNoPages      = 0
)

func (v *desktopShell) historyForm(ctx context.Context, e *subEditor, release func() github.Release) {
	kind, count := ui.NewSignal(app.HistoryRecent), ui.NewSignal(historyDefaultCount)
	retryAt := ui.NewSignal(time.Time{})
	retryGeneration := ui.NewSignal(v.account.state.Peek().Generation)
	waiting := func() bool {
		return !retryAt.Get().IsZero() && v.account.state.Get().Generation == retryGeneration.Get() && v.clock.Get().Before(retryAt.Get())
	}
	start, end := ui.NewSignal(emptyString), ui.NewSignal(emptyString)
	run := func(action func() (app.HistoryBatch, error)) {
		if e.busy.Peek() {
			return
		}
		e.busy.Set(true)
		e.message.Set(emptyString)
		generation := v.account.state.Peek().Generation
		v.work(func() {
			batch, err := action()
			v.post(func() {
				if ctx.Err() != nil {
					return
				}
				e.busy.Set(false)
				if batch.ID != emptyString {
					e.history.Set(&batch)
				}
				if retry := network.RetryAt(err); !retry.IsZero() && batch.Status == app.HistoryPreview {
					retryGeneration.Set(generation)
					retryAt.Set(retry)
				} else if err != nil {
					e.message.Set(keySubError)
					v.report(err)
				}
			})
		})
	}
	create := func() {
		scope := app.HistoryScope{Kind: kind.Peek(), ReleaseID: release().ID}
		switch scope.Kind {
		case app.HistoryRecent:
			n, err := strconv.Atoi(count.Peek())
			if err != nil || n <= firstIndex {
				e.message.Set(keyInvalidSelection)
				return
			}
			scope.Count = n
		case app.HistoryDates:
			a, err1 := time.ParseInLocation(time.DateOnly, start.Peek(), time.Local)
			b, err2 := time.ParseInLocation(time.DateOnly, end.Peek(), time.Local)
			if err1 != nil || err2 != nil || b.Before(a) {
				e.message.Set(keyInvalidSelection)
				return
			}
			scope.From = a.UTC()
			scope.Until = b.AddDate(unchangedYear, unchangedMonth, nextDay).UTC()
		}
		cfg := e.config
		cfg.Directory = strings.TrimSpace(e.dir.Peek())
		cfg.Layout = e.layout.Peek()
		cfg.Channel = e.channel.Peek()
		rules := e.rules()
		run(func() (app.HistoryBatch, error) {
			var err error
			if cfg.Directory == emptyString {
				cfg.Directory, err = downloadDirectory(v.app.Preferences().Directory)
				if err != nil {
					return app.HistoryBatch{}, err
				}
			}
			return v.app.CreateHistory(ctx, cfg, rules, scope)
		})
	}
	ui.Show(func() bool { return e.message.Get() != emptyString }, func() {
		ui.Text(func() string { return v.tr(e.message.Get())() }).Style(captionStyle, s.TextColor(s.Palette.Danger))
	})
	ui.Show(e.busy.Get, func() { ui.Text(v.tr(keySubScanning)).Style(captionStyle) })
	// A refresh rebuilds the rows. Keep choices only for the same job and
	// exact asset snapshot, independent of the item's position in the list.
	type choiceKey struct {
		releaseID        int64
		asset            github.Asset
		reason           app.SubscriptionReason
		redownload, link string
	}
	var job string
	var choices map[choiceKey]*ui.Signal[bool]
	ui.DynamicOn(e.history.Get, func(b *app.HistoryBatch) {
		selecting := b != nil && (b.Status == app.HistoryReady || b.Status == app.HistoryPreview)
		if !selecting || b.ID != job || len(b.Items) == emptyCount {
			choices = nil
		}
		button := func(key string, click func()) {
			ui.Button(v.tr(key)).Style(controlStyle).Disabled(e.busy.Get).OnClick(click)
		}
		if b == nil {
			ui.Row().Style(rowStyle).Children(func() {
				choiceSelect(v, kind, []app.HistoryScopeKind{app.HistoryRecent, app.HistorySince, app.HistoryDates, app.HistoryEverything}, historyScopeKey, func(k app.HistoryScopeKind) string { return v.tr(historyKeyPrefix + string(k))() }).Disabled(e.busy.Get)
				ui.Show(func() bool { return kind.Get() == app.HistoryRecent }, func() {
					ui.TextInput(count).Label(v.tr(keySubCount)).Style(s.Width(dip70), s.Height(dip32), bodyStyle).Disabled(e.busy.Get)
				})
				ui.Show(func() bool { return kind.Get() == app.HistorySince }, func() {
					ui.Text(func() string { return release().Tag }).Style(flexible, bodyStyle, s.SingleLine(true)).TooltipTruncated()
				})
				space()
				button(keySubCreate, create)
			})
			ui.Show(func() bool { return kind.Get() == app.HistoryDates }, func() {
				ui.Row().Style(rowStyle).Children(func() {
					for i, field := range []*ui.Signal[string]{start, end} {
						label := v.tr([]string{keySubFromDate, keySubEndDate}[i])
						ui.Text(label).Style(captionStyle)
						ui.TextInput(field).Placeholder(v.tr(keySubDateFormat)).Label(label).Disabled(e.busy.Get).Style(flexible, s.Height(dip32), bodyStyle)
					}
				})
			})
			return
		}
		update := func(action app.HistoryAction, ids []int) {
			run(func() (app.HistoryBatch, error) { return v.app.UpdateHistory(ctx, *b, action, ids) })
		}
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(v.tr(historyStatusPrefix + string(b.Status))).Style(badgeStyle(accentText, navSelectionColor))
			ui.Text(func() string {
				var names []string
				for _, rule := range b.Config.Rules() {
					if rule.Enabled && rule.Name != emptyString {
						names = append(names, rule.Name)
					}
				}
				return strings.Join(names, ruleValueSeparator)
			}).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
			if b.Status == app.HistoryFinished || b.Status == app.HistoryStopped {
				button(keySubAgain, func() { e.history.Set(nil) })
			} else {
				switch b.Status {
				case app.HistoryPreview:
					ui.Button(v.tr(historyNextKey)).Style(controlStyle).Disabled(func() bool { return e.busy.Get() || waiting() }).OnClick(func() {
						run(func() (app.HistoryBatch, error) { return v.app.PreviewHistory(ctx, b.ID) })
					})
				case app.HistoryWaiting:
					button(keyPause, func() { update(app.HistoryPause, nil) })
				case app.HistoryPaused:
					button(keyResume, func() { update(app.HistoryResume, nil) })
				case app.HistoryConflict:
					button(keySubChoose, func() { update(app.HistoryChoose, nil) })
				}
				button(keySubStop, func() { update(app.HistoryStop, nil) })
			}
			button(keySubRefresh, func() { run(func() (app.HistoryBatch, error) { return v.app.History(ctx, b.RepositoryID) }) })
		})
		if b.Reason != app.SubscriptionNoReason {
			ui.Text(v.tr(string(b.Reason))).Style(captionStyle)
		}
		if b.Status == app.HistoryPreview {
			ui.Show(waiting, func() {
				ui.Text(func() string {
					return fmt.Sprintf(v.tr(historyRetryKey)(), retryAt.Get().Local().Format(clockSecondsLayout))
				}).Style(captionStyle, s.TextColor(s.Palette.Warning))
			})
		}
		if b.Status == app.HistoryPreview && len(b.Releases) == historyNoPages {
			if len(b.Page.Rows) == historyNoPages {
				return
			}
			ui.Text(func() string {
				if b.Page.Verify > historyNoPages {
					return fmt.Sprintf(v.tr(historyVerifyKey)(), len(b.Page.Rows), b.Page.Verify)
				}
				return fmt.Sprintf(v.tr(historyCoveredKey)(), len(b.Page.Rows))
			}).Style(captionStyle)
			return
		}
		if b.Status != app.HistoryReady || len(b.Items) == emptyCount {
			ui.Text(func() string {
				covered := b.Index
				if b.Status != app.HistoryPreview && b.Status != app.HistoryReady {
					covered = len(b.Releases)
				}
				summary := fmt.Sprintf(v.tr(keySubPreviewProgress)(), covered, len(b.Releases), len(b.Items), size(b.Bytes))
				if covered == singleItem {
					summary += spacedSlash + b.Releases[firstIndex].Tag
				} else if covered > singleItem {
					summary += spacedSlash + b.Releases[firstIndex].Tag + dateRangeSeparator + b.Releases[covered-lastIndexOffset].Tag
				}
				return summary
			}).Style(bodyStyle, s.SingleLine(true)).TooltipTruncated()
		}
		if b.Handled+b.Conflicts > emptyCount {
			ui.Text(func() string { return fmt.Sprintf(v.tr(keySubTally)(), b.Handled, b.Conflicts) }).Style(captionStyle)
		}
		selected := make([]*ui.Signal[bool], len(b.Items))
		if selecting {
			next := make(map[choiceKey]*ui.Signal[bool], len(b.Items))
			for i, item := range b.Items {
				p := item.Planned
				key := choiceKey{p.Resource.ReleaseID, p.Asset, p.Reason, p.RedownloadTaskID, p.LinkTaskID}
				prev := choices[key]
				selected[i] = ui.NewSignal(prev != nil && prev.Peek())
				next[key] = selected[i]
			}
			job, choices = b.ID, next
		}

		if selecting && len(b.Items) > emptyCount {
			ui.Row().Style(rowStyle, subDivider).Children(func() {
				ui.Text(v.tr(keySubBatchSelect)).Style(labelStyle, flexible)
				ui.Button(v.tr(keySubAllSafe)).Style(subLink).Disabled(e.busy.Get).OnClick(func() {
					for i, item := range b.Items {
						if item.Planned.Reason == app.SubscriptionNoReason {
							selected[i].Set(true)
						}
					}
				})
				ui.Button(v.tr(keySubClear)).Style(subLink).Disabled(e.busy.Get).OnClick(func() {
					for _, flag := range selected {
						flag.Set(false)
					}
				})
			})
		}
		// Both slices follow approval order. Reverse the groups for display only,
		// keeping each checkbox bound to the original approval index.
		scrollView().Style(flexible, insetScrollStyle).Children(func() {
			ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(dip10)).Children(func() {
				end := len(b.Items)
				covered := len(b.Releases)
				if selecting {
					covered = b.Index
				}
				for i := covered - lastIndexOffset; i >= firstIndex; i-- {
					r := b.Releases[i]
					date := b.Scope.ReleaseTime(r).Local().Format(time.DateOnly)
					start := end
					for start > firstIndex && b.Items[start-indexStep].Planned.Resource.ReleaseID == r.ID {
						start--
					}
					if start == end {
						ui.Row().Style(rowStyle, listRowStyle, s.Padding(dip10, dip14)).Children(func() {
							ui.Text(r.Tag).Style(flexible, bodyStyle, s.SingleLine(true)).TooltipTruncated()
							ui.Text(date).Style(captionStyle)
							ui.Text(v.tr(keySubNone)).Style(captionStyle)
						})
						continue
					}
					v.historyGroup(date, i == len(b.Releases)-lastIndexOffset && b.Scope.Kind == app.HistoryRecent, b.Items[start:end], selected[start:end], selecting, b.Status == app.HistoryStopped, e.busy.Get)
					end = start
				}
			})
		})
		if selecting && len(b.Items) > emptyCount {
			ui.Text(func() string {
				versions := map[int64]bool{}
				count := emptyCount
				var bytes int64
				for i, item := range b.Items {
					if selected[i].Get() {
						versions[item.Planned.Resource.ReleaseID] = true
						count++
						bytes += item.Planned.Asset.Size
					}
				}
				return fmt.Sprintf(v.tr(keySubBatchTotal)(), len(versions), count, size(bytes))
			}).Style(labelStyle, s.TextColor(accentText), s.Width(s.Fill), s.Padding(dip8, dip10), s.Background(navSelectionColor), s.Radius(dip9))
			dir := b.Items[firstIndex].Planned.Directory
			if b.Config.Layout == app.LayoutRepositoryRelease {
				dir = filepath.Join(filepath.Dir(dir), v.tr(keySubVersionDir)())
			}
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(v.tr(keySubSavePath)).Style(captionStyle)
				ui.Text(dir).Style(captionStyle, flexible).Tooltip(dir)
			})
			ui.Row().Style(rowStyle, subDivider).Children(func() {
				space()
				button(keyCancel, func() { e.showHistory.Set(false) })
				key := keySubApprove
				if b.Status == app.HistoryPreview {
					key = keySubPartialApprove
				}
				ui.Button(func() string {
					if key == keySubPartialApprove {
						return v.tr(key)()
					}
					count := emptyCount
					for _, f := range selected {
						if f.Get() {
							count++
						}
					}
					return fmt.Sprintf(v.tr(keySubBatchStart)(), count)
				}).Label(v.tr(key)).Style(primaryStyle).Disabled(func() bool {
					if e.busy.Get() {
						return true
					}
					for _, f := range selected {
						if f.Get() {
							return false
						}
					}
					return true
				}).OnClick(func() {
					var ids []int
					for i, f := range selected {
						if f.Peek() {
							ids = append(ids, i)
						}
					}
					update(app.HistoryApprove, ids)
				})
			})
		}
	})
}

func (v *desktopShell) historyGroup(date string, latest bool, items []app.HistoryItem, selected []*ui.Signal[bool], selecting, stopped bool, busy func() bool) {
	first := items[firstIndex].Planned
	open := ui.NewSignal(!selecting || slices.ContainsFunc(items, func(it app.HistoryItem) bool { return it.Planned.Reason != app.SubscriptionNoReason }))
	group := ui.NewSignal(false)
	var bytes int64
	for _, item := range items {
		bytes += item.Planned.Asset.Size
	}
	ui.Column().Style(listRowStyle, s.Padding(dip4, dip12), s.When(group.Get, s.Background(navSelectionColor))).Children(func() {
		ui.Row().Style(rowStyle).Children(func() {
			if selecting {
				ui.Watch(func() bool {
					any := false
					for i, item := range items {
						if item.Planned.Reason == app.SubscriptionNoReason {
							any = true
							if !selected[i].Get() {
								return false
							}
						}
					}
					return any
				}, func(all, _ bool) { group.Set(all) })
				ui.Checkbox(group, emptyString).Label(v.tr(keySubBatchSafe)).Disabled(func() bool {
					return busy() || !slices.ContainsFunc(items, func(item app.HistoryItem) bool { return item.Planned.Reason == app.SubscriptionNoReason })
				}).OnChange(func() {
					for i, item := range items {
						if item.Planned.Reason == app.SubscriptionNoReason {
							selected[i].Set(group.Peek())
						}
					}
				})
			}
			ui.Text(first.Resource.Tag).Style(labelStyle, s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
			if latest {
				ui.Text(v.tr(keyLatestTag)).Style(subSuccess)
			}
			ui.Text(date).Style(captionStyle)
			space()
			ui.Text(fmt.Sprintf(v.tr(keySubResult)(), len(items), size(bytes))).Style(captionStyle, s.When(group.Get, s.TextColor(s.Palette.Success)))
			disclosureButton(func() string { return first.Resource.Tag }, open.Get, func() { open.Set(!open.Peek()) })
		})
		disclosure(open.Get, s.Gap(dip4), func() {
			ui.Text(first.Directory).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			for i, item := range items {
				p := item.Planned
				ui.Row().Style(rowStyle, s.Padding(dip4, dip0)).Children(func() {
					if selecting {
						ui.Checkbox(selected[i], emptyString).Label(p.Asset.Name).Disabled(busy)
					}
					ui.Text(p.Asset.Name).Style(flexible, bodyStyle, s.SingleLine(true)).TooltipTruncated()
					ui.Text(size(p.Asset.Size)).Style(captionStyle)
					key := string(item.State)
					if selecting {
						key = string(p.Reason)
					}
					if stopped && item.State == app.HistoryItemApproved {
						key = historyNotQueuedKey
					}
					if key != emptyString {
						ui.Text(v.tr(key)).Style(captionStyle, s.TextColor(s.Palette.Warning))
					}
				})
			}
		})
	})
}

const (
	dateRangeSeparator = " – "
	nextDay            = 1
	unchangedMonth     = 0
	unchangedYear      = 0
)
