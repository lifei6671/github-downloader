package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

// All commands, including tray and batch actions, enter on the UI thread.
func (v *desktopShell) claimLaunch(id string) bool {
	if v.launching.PeekHas(id) || v.stopping.PeekHas(id) {
		return false
	}
	v.launching.Add(id)
	return true
}
func (v *desktopShell) stopTask(id string, run func() error) {
	if v.stopping.PeekHas(id) {
		return
	}
	v.stopping.Add(id)
	v.work(func() {
		err := run()
		v.post(func() { v.stopping.Delete(id) })
		v.report(err)
	})
}

func canPause(t downloader.Task) bool {
	return t.State == downloader.StateDownloading || t.State == downloader.StateQueued || t.State == downloader.StateResolving
}

// Share the same status colors between the queue and the overview.
func taskAppearance(state string) (string, s.Color, s.Color) {
	switch state {
	case downloader.StateFailed:
		return iconErrorWarning, s.Palette.Danger, pair(hexFDECE9, hex651A18)
	case downloader.StateCompleted:
		return iconCheckboxCircle, s.Palette.Success, pair(hexE8F5EB, hex123C31)
	case downloader.StateVerifying, downloader.StateFinalizing:
		return iconShieldCheck, pair(hex6D28D9, hexC4B5FD), pair(hexF1EBFF, hex3B2F5E)
	case downloader.StateCanceled:
		return iconClose, s.Palette.TextMuted, insetColor
	case downloader.StateQueued:
		return iconTime, s.Palette.TextMuted, insetColor
	case downloader.StatePaused:
		return keyPause, s.Palette.Warning, pair(hexFFF6DC, hex513917)
	}
	return keyDownload, accentText, pair(hexE9EFFF, hex11264D)
}

func (v *desktopShell) batchButton(tasks func() []downloader.Task, label string) {
	icon, enabled := keyPause, canPause
	run := func(id string) { v.pause(id) }
	switch label {
	case keyResumeAll:
		icon = iconPlay
		enabled = func(t downloader.Task) bool { return t.State == downloader.StatePaused }
		run = func(id string) { v.resume(id) }
	case keyRetryAll:
		icon = iconRestart
		enabled = func(t downloader.Task) bool {
			return t.State == downloader.StateFailed && t.Error != network.ErrNoRange.Error()
		}
		run = func(id string) { v.resume(id) }
	}
	iconControl(v.tr(label), func() {
		for _, task := range tasks() {
			if enabled(task) {
				run(task.ID)
			}
		}
	}).Tooltip(func() string {
		n := 0
		for _, t := range tasks() {
			if enabled(t) {
				n++
			}
		}
		return fmt.Sprintf(v.tr(keyBatchScope)(), v.tr(label)(), n)
	}).Disabled(func() bool { return !slices.ContainsFunc(tasks(), enabled) }).Children(func() {
		glyph := ui.Icon(icons.Must(icon)).Style(s.Width(16), s.Height(16))
		if label == keyRetryAll {
			glyph.Style(s.TextColor(accentText))
		}
	})
}

func (v *desktopShell) taskActions(filtered func() []downloader.Task) {
	ui.Row().Style(s.Align(s.Center), s.Shrink(0)).Children(func() {
		for _, label := range []string{keyPauseAll, keyResumeAll, keyRetryAll} {
			v.batchButton(filtered, label)
		}
		ui.Box().Style(s.Width(float32(.5)), s.Height(16), s.Background(separatorColor), s.Margin(0, 4))
		iconButton(keyRefresh, v.tr(keyRefreshPage), func() {
			if v.app != nil {
				v.refreshTasks(false)
			}
		})
	})
}

func transferSize(t downloader.Task) string {
	n := max(t.Committed, t.Transferred)
	if t.State == downloader.StateVerifying {
		n = t.VerifiedBytes
	}
	return size(n) + spacedSlash + size(t.Resource.Size)
}

func rateText(lang string, t downloader.Task) string {
	n := max(t.Committed, t.Transferred)
	text := emptyString
	if t.State == downloader.StateDownloading && t.BytesPerSecond > 0 {
		text = size(t.BytesPerSecond) + perSecondSuffix
		if left := t.Resource.Size - n; left > 0 {
			eta := time.Duration(1+(left-1)/t.BytesPerSecond) * time.Second
			if eta > 0 {
				text += tripleSpace + fmt.Sprintf(locales.T(lang, keyRemainingTime), eta)
			}
		}
	}
	return text
}

func transferText(lang string, t downloader.Task) string {
	text := transferSize(t)
	if rate := rateText(lang, t); rate != emptyString {
		text += tripleSpace + rate
	}
	return text
}

// Keep progress live but sample rates only on the dashboard's one-second tick.
// The engine owns its snapshots. These rates apply only to the UI's copy.
type transferRate struct {
	generation  int
	at          time.Time
	offset, bps int64
	idle        bool
}

func (r *transferRate) update(t downloader.Task, now time.Time, tick bool) int64 {
	offset := max(t.Committed, t.Transferred)
	if r.at.IsZero() || r.generation != t.Generation || offset < r.offset {
		*r = transferRate{generation: t.Generation, at: now, offset: offset}
	} else if tick && now.After(r.at) {
		rate := int64(float64(offset-r.offset) / now.Sub(r.at).Seconds())
		// Dampen one uneven sample, but never leave a stalled transfer
		// displaying a nonzero speed indefinitely.
		idle := rate == 0
		if r.bps > 0 && !(idle && r.idle) {
			rate = r.bps + (rate-r.bps)/2
		}
		r.at, r.offset, r.bps, r.idle = now, offset, rate, idle
	}
	return r.bps
}

func (v *desktopShell) refreshTasks(tick bool) {
	tasks := v.app.Downloads.Tasks()
	now := time.Now()
	if v.rates == nil {
		v.rates = make(map[string]transferRate)
	}
	for i, t := range tasks {
		if t.State != downloader.StateDownloading {
			delete(v.rates, t.ID)
			continue
		}
		r := v.rates[t.ID]
		tasks[i].BytesPerSecond = r.update(t, now, tick)
		v.rates[t.ID] = r
	}
	v.tasks.Set(tasks)
}

func speed(tasks []downloader.Task) int64 {
	var bps int64
	for _, t := range tasks {
		if t.State == downloader.StateDownloading {
			bps += t.BytesPerSecond
		}
	}
	return bps
}

func (v *desktopShell) taskDashboard() {
	history := ui.NewSignalFunc([]sample{}, nil)
	v.speedHistory = history
	ui.Watch(v.clock.Get, func(now, _ time.Time) {
		xs := history.Peek()
		for len(xs) > 0 && now.Sub(xs[0].at) > time.Minute {
			xs = xs[1:]
		}
		if len(xs) > 0 && !now.After(xs[len(xs)-1].at) {
			xs = nil
		}
		history.Set(append(slices.Clone(xs), sample{now, float64(speed(v.tasks.Peek()))}))
	})
	rate := func() string { return size(speed(v.tasks.Get())) + perSecondSuffix }
	compact := ui.NewMemo(func() bool { return v.layout.Get().height < 640 || len(v.tasks.Get()) == 0 }).Get
	card := s.Of(panelStyle, s.MinWidth(0), s.Dynamic(func() s.Attr {
		if compact() {
			return s.Of(s.Height(88), s.Padding(10, 14), s.Gap(8))
		}
		return s.Of(s.Height(v.layout.Get().summaryHeight()), s.Padding(14), s.Gap(6))
	}))
	dashboardGrid(compact, 14).Children(func() {
		ui.Show(compact, func() {
			ui.Row().Style(card, nightFill, s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(5), s.MinWidth(0), s.MaxWidth(155), s.Shrink(1)).Children(func() {
					ui.Text(v.tr(keyTaskStatus)).Style(captionStyle, s.TextColor(s.Hex(hexC3C6D7)))
					ui.Text(rate).Style(metricStyle, s.Font(monospaceFont), s.FontSize(18)).TooltipTruncated()
				})
				ui.Box().Style(flexible, s.Height(s.Fill)).Children(func() { v.trend(v.clock, time.Minute, history.Get) })
			})
		}, func() {
			ui.Column().Style(card, nightFill).Children(func() {
				line(func() {
					ui.Text(v.tr(keyTaskStatus)).Style(headingStyle, s.TextColor(white))
					space()
					taskChip(func() string {
						n := taskCount(v.tasks.Get(), keyActive)
						if n == 0 {
							return v.tr(keyTaskIdle)()
						}
						return fmt.Sprintf(v.tr(keyTaskRunning)(), n)
					})
				})
				line(func() {
					ui.Text(rate).Style(metricStyle, s.Font(monospaceFont), s.FontSize(24), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
					ui.Show(func() bool { return v.layout.Get().width >= 1090 }, func() {
						ui.Text(v.tr(keyTaskRate)).Style(captionStyle, s.TextColor(s.Hex(hexC3C6D7)))
					})
					space()
					ui.Text(v.tr(keyTaskPeriod)).Style(captionStyle, s.SingleLine(true), s.TextColor(s.Hex(hexC3C6D7)))
				})
				v.trend(v.clock, time.Minute, history.Get)
			})
			ui.Column().Style(card).Children(v.taskSummary)
		})
		// Keep the directory buttons mounted across resizes and queue changes.
		ui.Column().Style(card, s.Dynamic(func() s.Attr {
			if compact() {
				return s.Justify(s.Center)
			}
			return blueFill
		})).Children(func() {
			ui.Show(compact, func() {
				line(func() {
					v.storageDirectory(false)
					ui.Text(v.freeSpace).Style(captionStyle)
				})
			}, v.storageSummary)
			v.directoryButtons()
		})
	})
}

func taskChip(label func() string) ui.Element {
	return ui.Row().Style(badgeStyle(s.Hex(hex075438), s.Hex(hexD8F5E5)), s.Align(s.Center), s.Gap(5)).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Hex(hex087249)))
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	})
}

func (v *desktopShell) taskSummary() {
	line(func() {
		ui.Text(v.tr(keyTaskSummary)).Style(headingStyle)
		space()
		ui.Text(func() string { return fmt.Sprintf(v.tr(keyTotalTasks)(), len(v.tasks.Get())) }).Style(captionStyle)
	})
	space()
	ui.Box().Style(s.Width(s.Fill), pairedColumns(true), s.Gap(8)).Children(func() {
		for i, item := range []struct{ state, filter, label string }{
			{downloader.StateDownloading, statusTransferring, keyTaskTransfers},
			{downloader.StateQueued, keyWaiting, keyTaskPending},
			{downloader.StateVerifying, keyChecking, downloader.StateVerifying},
			{downloader.StateCompleted, keyCompleted, keyTaskFinished},
			{downloader.StateFailed, keyFailed, keyTaskFailed},
			{downloader.StateCanceled, codeCanceled, downloader.StateCanceled},
		} {
			cell := func() {
				_, ink, _ := taskAppearance(item.state)
				ui.Row().Style(rowStyle, s.Height(27), s.MinWidth(0), s.Gap(5)).Children(func() {
					statusDot(ink)
					ui.Text(v.tr(item.label)).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
					ui.Text(func() string {
						return fmt.Sprint(taskCount(v.tasks.Get(), item.filter))
					}).Style(s.Font(monospaceFont), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(ink))
				})
				if i < 4 {
					divider()
				}
			}
			inset := s.Dynamic(func() s.Attr {
				if v.layout.Get().width < 960 {
					return s.Padding(0)
				}
				if i%2 == 1 {
					return s.Padding(0, 0, 0, 5)
				}
				return s.Padding(0, 5, 0, 0)
			})
			ui.Column().Style(s.MinWidth(0), inset).Children(func() {
				if item.state == downloader.StateCanceled {
					ui.Show(func() bool {
						return taskCount(v.tasks.Get(), item.filter) > 0
					}, cell)
				} else {
					cell()
				}
			})
		}
	})
}

func (v *desktopShell) taskFooter() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 22, 0), s.BorderWidth(float32(.5), 0, 0, 0), s.BorderColor(separatorColor), s.Shrink(0)).Children(func() {
		line(func() {
			ui.Text(func() string {
				limit := v.prefs.Get().MaxBytesPerSecond
				value := v.tr(keyUnlimited)()
				if limit > 0 {
					value = speedValue(limit) + singleSpace + v.tr(keySpeedUnit)()
				}
				return v.tr(keySpeedLimit)() + doubleSpace + value
			}).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
			ui.Text(func() string {
				tasks := v.tasks.Get()
				if v.prefs.Get().MaxActive == 0 {
					return fmt.Sprintf(v.tr(keyTaskSlotsUnlimited)(), taskCount(tasks, keyActive))
				}
				return fmt.Sprintf(v.tr(keyTaskSlots)(), taskCount(tasks, keyActive), v.prefs.Get().MaxActive)
			}).Style(captionStyle, s.SingleLine(true))
		})
	})
}

func (v *desktopShell) taskContent(filter *ui.Signal[string]) {
	search := ui.NewSignal(emptyString)
	expanded := ui.NewSignal(emptyString)
	v.showDownloads = func() {
		filter.Set(keyAll)
		search.Set(emptyString)
		v.page.Set(pageDownloads)
	}
	filtered := ui.NewMemoFunc(func() []downloader.Task {
		items := selectTasks(v.tasks.Get(), filter.Get())
		q := strings.ToLower(strings.TrimSpace(search.Get()))
		if q != emptyString {
			items = slices.DeleteFunc(items, func(t downloader.Task) bool {
				return !strings.Contains(strings.ToLower(filepath.Base(t.Path)), q) && !strings.Contains(strings.ToLower(t.Resource.Owner+pathSlash+t.Resource.Repo), q) && !strings.Contains(strings.ToLower(t.Resource.Tag), q)
			})
		}
		slices.SortStableFunc(items, func(a, b downloader.Task) int { return b.CreatedAt.Compare(a.CreatedAt) })
		return items
	}, nil).Get
	v.pageHeader(pageDownloads, v.tr(keyTaskSubtitle), func() {
		v.ioAction(iconAdd, v.tr(keyNewDownload), func() { v.page.Set(pageRelease) }).Style(v.pageActionStyle())
	})
	v.taskDashboard()
	empty := func() bool { return len(v.tasks.Get()) == 0 && filter.Get() == keyAll && search.Get() == emptyString }
	ui.Column().Style(panelStyle, pageFill, s.Padding(12, 0, 10)).Children(func() {
		ui.Column().Hidden(empty).Style(s.Width(s.Fill), s.Padding(0, 20, 6), s.Shrink(0)).Children(func() {
			line(func() {
				v.downloadTabs(filter)
				space()
				v.taskActions(filtered)
				ui.Row().Style(searchStyle, s.Height(28), s.Padding(0, 10), s.Gap(4), s.Align(s.Center), s.Dynamic(func() s.Attr {
					return s.Width(min(198, max(134, v.layout.Get().width*.16)))
				})).Children(func() {
					ui.Icon(icons.Must(iconSearch)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					field := ui.TextInput(search)
					v.find[pageDownloads] = func() { field.Focus(); field.SetTextSelection(0, len([]rune(search.Peek()))) }
					field.Placeholder(v.tr(keySearchTasks)).Label(v.tr(keySearchTasks)).KeyShortcuts(ui.Cmd, ui.KeyF).Style(flexible, s.Height(26), s.FontSize(12), s.Background(s.Transparent), s.BorderWidth(float32(0)), s.Padding(0))
				})
			})
		})
		ui.Show(func() bool { return len(filtered()) == 0 }, func() {
			ui.Show(empty, func() {
				emptyState(keyDownload, v.tr(keyEmpty))
			}, func() {
				emptyStateWithAction(iconSearch, func() string {
					if search.Get() != emptyString {
						return v.tr(keyNoTasksFound)()
					}
					if filter.Get() == keyCompleted {
						return v.tr(keyEmptyCompleted)()
					}
					return v.tr(keyEmpty)()
				}, func() {
					ui.Button(v.tr(keyResetSearch)).Style(controlStyle).OnClick(func() { search.Set(""); filter.Set(keyAll) })
				})
			})
		})
		// Preserve the store (and the mounted row's focus) across progress ticks.
		type taskStore = *ui.Store[downloader.Task]
		rows := ui.NewSignalFunc([]taskStore(nil), slices.Equal[[]taskStore])
		var existing map[string]taskStore
		ui.WatchFunc(filtered, func(tasks, _ []downloader.Task) {
			next := make(map[string]taskStore, len(tasks))
			list := make([]taskStore, 0, len(tasks))
			for _, t := range tasks {
				row := existing[t.ID]
				if row == nil {
					row = ui.NewStore(t)
				} else if row.Peek() != t {
					row.Set(t)
				}
				next[t.ID] = row
				list = append(list, row)
			}
			existing = next
			rows.Set(list)
		}, nil)
		taskList := ui.List(rows.Get, func(row taskStore) string { return row.Peek().ID }, func(row taskStore, _ ui.ListRow) {
			v.taskRow(row, expanded)
		}).EstimatedRowHeight(68).RowStyle(s.Of(s.Padding(0, 22), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Style(v.scrollArea(false)).Hidden(func() bool { return len(rows.Get()) == 0 })
		scroll := ui.NewScrollState()
		taskList.TrackScroll(scroll)
		offsets := make(map[string]float32)
		ui.Watch(func() string {
			if strings.TrimSpace(search.Get()) != "" {
				return ""
			}
			return filter.Get()
		}, func(next, prev string) {
			if prev != "" {
				offsets[prev] = scroll.Y()
			}
			scroll.ScrollTo(0, offsets[next])
		})
		v.taskFooter()
	})
}

func (v *desktopShell) taskRow(item *ui.Store[downloader.Task], expanded *ui.Signal[string]) {
	id := item.Peek().ID
	state := item.Select(func(t *downloader.Task) string { return t.State })
	confirm := ui.NewSignal(false)
	ui.Watch(func() bool { return v.page.Get() == pageDownloads }, func(_, _ bool) { confirm.Set(false) })
	ui.Watch(func() int { return item.Get().Generation }, func(_, _ int) { confirm.Set(false) })
	ui.Watch(state.Get, func(_, _ string) { confirm.Set(false) })
	path := item.Select(func(t *downloader.Task) string { return t.Path })
	open := func() bool { return expanded.Get() == id }
	toggle := func() {
		if expanded.Peek() == id {
			expanded.Set(emptyString)
		} else {
			expanded.Set(id)
		}
	}
	ui.Column().Style(listRowStyle, s.Padding(0), s.Shrink(0)).Children(func() {
		ui.Row().Style(rowStyle, s.Padding(10, 4), s.Cursor(s.CursorPointer)).OnClick(toggle).Children(func() {
			ui.DynamicOn(state.Get, func(status string) {
				icon, ink, fill := taskAppearance(status)
				ui.Box().Style(s.Width(32), s.Height(32), s.Background(fill), s.Radius(9), s.Padding(7), s.Shrink(0)).Children(func() { ui.Icon(icons.Must(icon)).Style(s.Width(18), s.Height(18), s.TextColor(ink)) })
			})
			ui.Column().Style(flexible, s.Gap(5)).Children(func() {
				line(func() {
					ui.Text(func() string { return filepath.Base(path.Get()) }).TruncateMiddle().Style(labelStyle, s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).Tooltip(path.Get)
					ui.Show(func() bool {
						status := state.Get()
						return status == downloader.StateResolving || status == downloader.StateVerifying || status == downloader.StateFinalizing
					}, func() {
						ui.Spinner().AccessHidden(true).Style(s.Width(15), s.Height(15))
					})
					ui.Text(func() string {
						task := item.Get()
						if task.Verified() {
							return v.tr(keyVerified)()
						}
						label := v.tr(task.State)()
						if percent, ok := taskProgress(task); ok {
							label += fmt.Sprintf(paddedPercentFormat, int(percent))
						}
						return label
					}).Style(s.Dynamic(func() s.Attr {
						_, ink, fill := taskAppearance(state.Get())
						return badgeStyle(ink, fill)
					}))
					v.taskSourceBadge(item, false)
				})
				ui.DynamicOn(state.Get, func(string) { v.taskMetadata(item) })
				ui.Show(func() bool {
					return state.Get() == downloader.StateFailed && item.Get().Error == network.ErrNoRange.Error()
				}, func() {
					ui.Button(v.tr(keyRestartDownload)).Style(controlStyle, s.Height(28), s.AlignSelf(s.Start)).OnClick(func() { v.restartDownload(id) })
				})
				taskBar(item.Get)
			})
			ui.Row().Style(s.Width(136), s.Gap(6), s.Justify(s.End), s.Shrink(0)).Children(func() {
				type actions struct {
					state   string
					restart bool
				}
				ui.DynamicOn(func() actions { return actions{state.Get(), item.Get().Error == network.ErrNoRange.Error()} }, func(action actions) {
					status := action.state
					if status == downloader.StateCompleted {
						iconButton(iconFolder, v.tr(keyShowFile), func() { v.showFile(item.Peek().Path) })
					}
					if canPause(item.Peek()) {
						iconButton(keyPause, v.tr(keyPause), func() { v.pause(id) }).Disabled(func() bool { return v.stopping.Has(id) })
					}
					if status == downloader.StatePaused || (status == downloader.StateFailed && !action.restart) || status == downloader.StateFinalizing {
						icon := keyRefresh
						if status == downloader.StatePaused {
							icon = iconPlay
						}
						label := keyResume
						if status == downloader.StateFailed {
							label = keyAssetRetry
						}
						iconButton(icon, v.tr(label), func() { v.resume(id) }).Disabled(func() bool { return v.stopping.Has(id) || v.launching.Has(id) })
					}
					if status != downloader.StateCompleted && status != downloader.StateCanceled {
						ui.Button(v.tr(keyCancel)).Style(quietButtonStyle, s.Height(32), s.Width(60), s.Padding(0, 4), s.FontSize(12), s.Shrink(0),
							s.Hover(s.TextColor(s.Palette.Danger)), s.FocusVisible(s.TextColor(s.Palette.Danger)),
							s.Dynamic(func() s.Attr {
								if confirm.Get() {
									return s.TextColor(s.Palette.Danger)
								}
								return s.Of()
							})).OnClick(func() {
							t := item.Peek()
							if confirm.Peek() {
								confirm.Set(false)
								return
							}
							if t.RequiresCancelConfirmation() {
								confirm.Set(true)
								return
							}
							v.cancel(id)
						}).Disabled(func() bool { return v.stopping.Has(id) })
					}
				})
				disclosureButton(v.tr(keyTaskDetails), open, toggle)
			})
		})
		ui.Show(confirm.Get, func() {
			keep := func() { confirm.Set(false) }
			ui.Shortcut(0, ui.KeyEscape, keep)
			ui.Row().Style(rowStyle, s.Padding(4, 14, 10, 44), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					t := item.Get()
					if n := max(t.Committed, t.Transferred); n > 0 {
						return filepath.Base(t.Path) + doubleSpace + fmt.Sprintf(v.tr(keyDiscardTransfer)(), size(n))
					}
					return filepath.Base(t.Path) + doubleSpace + v.tr(keyDiscardInProgress)()
				}).Style(flexible, captionStyle, s.SingleLine(true), s.TextColor(s.Palette.Danger)).TruncateMiddle().TooltipTruncated()
				ui.Button(v.tr(keyCancelTaskNow)).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(func() bool { return v.stopping.Has(id) }).OnClick(func() {
					if confirm.Peek() {
						keep()
						v.cancel(id)
					}
				})
				ui.Button(v.tr(keyKeepTask)).Style(controlStyle).AutoFocus().OnClick(keep)
			})
		})
		disclosure(open, s.Padding(0, 4, 12, 44), func() { v.taskDetails(item) })
	})
}

func (v *desktopShell) taskDetails(item *ui.Store[downloader.Task]) {
	t := item.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(7), s.Radius(14), s.Background(insetColor)).Children(func() {
		field := func(key string, body func()) {
			ui.Row().Style(rowStyle, s.Gap(10)).Children(func() {
				ui.Text(v.tr(key)).Style(captionStyle, s.Width(90), s.Shrink(0), s.FontWeight(s.Medium))
				body()
			})
		}
		copyValue := func(key string, value func() string) {
			v.feedbackButton(v.tr(key), func(done func(string)) {
				v.window.WriteClipboard(value())
				done(keyCopied)
			}).Style(quietButtonStyle, s.Height(26), s.Padding(0, 10), s.FontSize(12), s.TextColor(accentText), s.Background(s.Palette.Surface), s.Shrink(0))
		}
		field(keyTaskPath, func() {
			v.ioAction(iconFolder, func() string { return item.Get().Path }, func() {
				t := item.Peek()
				path := t.Path
				if t.State != downloader.StateCompleted && t.TempPath != emptyString {
					path = t.TempPath
				}
				v.showFile(path)
			}).Style(quietButtonStyle, s.Direction(s.Horizontal), s.Justify(s.Start), s.Align(s.Center), s.Gap(6), s.Padding(0), s.Height(26), bodyStyle, s.TextColor(accentText), s.MinWidth(0), s.Shrink(1)).Tooltip(func() string { return v.tr(keyTaskLocate)() + lineBreak + item.Get().Path })
			space()
			copyValue(keyTaskCopyPath, func() string { return item.Peek().Path })
		})
		if t.Resource.Tag != emptyString || t.Resource.Repo != emptyString {
			field(keyTaskVersion, func() {
				if t.Resource.Tag != emptyString {
					ui.Text(t.Resource.Tag).Style(badgeStyle(accentText, navSelectionColor), s.MaxWidth(205), s.Shrink(1), s.MinWidth(0), s.Font(monospaceFont)).TooltipTruncated()
				}
				if t.Resource.Repo != emptyString {
					ui.Text(t.Resource.Owner+pathSlash+t.Resource.Repo).Style(bodyStyle, s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
				}
				space()
				if t.Resource.Tag != "" {
					copyValue(keyCopyVersion, func() string { return item.Peek().Resource.Tag })
				}
			})
		}
		field(keyTaskOrigin, func() {
			v.taskSourceBadge(item, true)
		})
		ui.Show(func() bool { return item.Get().FinalSHA256 != emptyString }, func() {
			field(keyTaskSha, func() {
				ui.Text(func() string { return item.Get().FinalSHA256 }).Style(flexible, s.Font(monospaceFont), s.FontSize(12), s.SingleLine(true)).Selectable().TooltipTruncated()
				copyValue(keyTaskCopyHash, func() string { return item.Peek().FinalSHA256 })
			})
		})
		ui.Show(func() bool { return item.Get().Error != emptyString }, func() {
			reason := func() string { return v.taskError(item.Get().Error) }
			line(func() {
				ui.Text(reason).Style(flexible, captionStyle, s.TextColor(s.Palette.Danger)).Selectable()
				copyValue(keyCopyReason, reason)
			})
		})
	})
}

func (v *desktopShell) taskError(reason string) string {
	return v.failureReason(reason, keyTaskRecovery)
}

func (v *desktopShell) failureReason(reason, fallback string) string {
	if reason == network.ErrNoRange.Error() {
		return v.tr(keyNoRange)()
	}
	if reason == downloader.ErrDiskSpace.Error() {
		return v.tr(keyNoSpace)()
	}
	if reason == network.ErrBudget.Error() {
		return v.tr(keyCheckLimited)()
	}
	if reason == network.ErrSyntheticDNS.Error() {
		return v.tr(keySyntheticDns)()
	}
	switch reason {
	case downloader.ReasonFile:
		return v.tr(keyFileFailed)()
	case downloader.ReasonNetwork:
		return v.tr(keyNetworkFailed)()
	case downloader.ReasonDNS:
		return v.tr(keyCheckDns)()
	case downloader.ReasonCertificate:
		return v.tr(keyCheckCertificate)()
	case "resource length changed", "resource validator changed":
		return v.tr(keyResourceChanged)()
	case "pending publication file failed verification":
		return v.tr(keyDigestMismatch)()
	}
	switch {
	case reason == "temporary_cleanup_failed":
		return v.tr(keyCleanupRetry)()
	case reason == "resource length mismatch" || reason == "range response length mismatch":
		return v.tr(keyResourceChanged)()
	case strings.Contains(reason, "no such host"):
		return v.tr(keyCheckDns)()
	case strings.Contains(reason, "x509:"):
		return v.tr(keyCheckCertificate)()
	case strings.Contains(reason, "unexpected EOF") || reason == "EOF":
		return v.tr(keyTransferInterrupted)()
	case strings.Contains(reason, "timeout") || strings.Contains(reason, context.DeadlineExceeded.Error()):
		return v.tr(keyTimeout)()
	}
	var code int
	if _, err := fmt.Sscanf(reason, "HTTP %d", &code); err == nil && code >= 400 && code <= 599 && reason == fmt.Sprintf("HTTP %d", code) {
		return errorText(v.language.Get(), &network.StatusError{Status: code}, false)
	}
	if reason == "SHA-256 mismatch" {
		return v.tr(keyDigestMismatch)()
	}
	return v.tr(fallback)()
}

func (v *desktopShell) taskSourceBadge(item *ui.Store[downloader.Task], showUnknown bool) {
	ui.DynamicOn(func() string { return item.Get().Source }, func(source string) {
		if source != sourceOfficial && network.RelayName(source) == emptyString {
			if showUnknown {
				ui.Text(v.tr(keyTaskUnknownSource)).Style(captionStyle)
			}
			return
		}
		ink, fill := accentText, navSelectionColor
		if source != sourceOfficial {
			ink, fill = pair(hex6D28D9, hexC4B5FD), pair(hexF1EBFF, hex3B2F5E)
		}
		ui.Text(func() string { return v.taskSource(source) }).Style(badgeStyle(ink, fill), s.FontWeight(s.Medium))
	})
}

func (v *desktopShell) taskMetadata(item *ui.Store[downloader.Task]) {
	t := item.Peek()
	ui.Row().Style(rowStyle).Children(func() {
		if t.Resource.Repo != emptyString {
			ui.Text(t.Resource.Owner+pathSlash+t.Resource.Repo).Style(captionStyle, s.SingleLine(true), s.MaxWidth(190), s.Shrink(1), s.MinWidth(0)).TooltipTruncated()
		}
		if t.State == downloader.StateCompleted {
			ui.Text(size(t.Committed)).Style(captionStyle, s.Font(monospaceFont))
			if !t.CompletedAt.IsZero() {
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyTaskDoneTime)(), t.CompletedAt.Local().Format(clockLayout)) }).Style(captionStyle)
			}
		} else if t.State != downloader.StateFailed {
			ui.Text(func() string { return transferSize(item.Get()) }).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
		}
		if t.State == downloader.StateDownloading {
			ui.Text(func() string { return rateText(v.language.Get(), item.Get()) }).Hidden(func() bool { return item.Get().BytesPerSecond <= 0 }).Style(captionStyle, s.Font(monospaceFont), s.TextColor(accentText), s.SingleLine(true))
		}
		if t.State == downloader.StateFailed {
			ui.Text(func() string { return v.taskError(item.Get().Error) }).Style(captionStyle, s.TextColor(s.Palette.Danger), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
		}
		ui.Text(func() string {
			switch t.State {
			case downloader.StateResolving:
				switch item.Get().Step {
				case downloader.CheckingPrefix:
					return v.tr(keyCheckingPrefix)()
				case downloader.Resuming:
					return fmt.Sprintf(v.tr(keyResumingAt)(), size(item.Get().Committed))
				case downloader.Reconnecting:
					return v.tr(keyReconnecting)()
				case downloader.SwitchingRoute:
					return v.tr(keySwitchRoute)()
				}
			case downloader.StateQueued:
				return v.tr(keyTaskQueued)()
			case downloader.StatePaused:
				if item.Get().Committed > 0 {
					return v.tr(keyTaskPaused)()
				}
			case downloader.StateVerifying:
				return v.tr(keyTaskHashing)()
			case downloader.StateCompleted:
				if !t.Verified() {
					return v.tr(keyUnverified)()
				}
			}
			return emptyString
		}).Style(captionStyle, s.MinWidth(0), s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
	})
}

func (v *desktopShell) taskSource(source string) string {
	if source == sourceOfficial {
		return v.tr(sourceOfficial)()
	}
	if name := network.RelayName(source); name != emptyString {
		return fmt.Sprintf(v.tr(keyTaskRelay)(), name)
	}
	return emptyString
}

func (v *desktopShell) taskLabel(t downloader.Task) string {
	text := transferText(v.language.Get(), t)
	if name := v.taskSource(t.Source); name != emptyString {
		text += tripleSpace + name
	}
	if t.State == downloader.StateCompleted {
		key := keyUnverified
		if t.Verified() {
			key = keyVerified
		}
		text += tripleSpace + v.tr(key)()
	}
	return text
}

func taskProgress(t downloader.Task) (float64, bool) {
	if t.Resource.Size <= 0 || t.State != downloader.StateDownloading && t.State != downloader.StatePaused && t.State != downloader.StateVerifying {
		return 0, false
	}
	n := max(t.Committed, t.Transferred)
	if t.State == downloader.StateVerifying {
		n = t.VerifiedBytes
	}
	return min(100, max(0, float64(n)*100/float64(t.Resource.Size))), true
}

// Only interpolate between observed values within one phase. A pause,
// restart, rollback or switch to verification must be accurate immediately.
func displayedProgress(current func() downloader.Task) *ui.Animated {
	type sample struct {
		generation int
		state      string
		percent    float32
	}
	progress := ui.NewAnimated(0, ui.Animation{Duration: 190 * time.Millisecond, Ease: ui.EaseOut})
	ui.Watch(func() sample {
		t := current()
		p, _ := taskProgress(t)
		return sample{t.Generation, t.State, float32(p)}
	}, func(next, prev sample) {
		if next.generation != prev.generation || next.state != prev.state || next.state == downloader.StatePaused || next.percent < prev.percent {
			progress.Jump(next.percent)
		} else {
			progress.Set(next.percent)
		}
	})
	return progress
}

func taskBar(current func() downloader.Task) {
	ui.Show(func() bool { _, ok := taskProgress(current()); return ok }, func() {
		progress := displayedProgress(current)
		// UI Automation queries RangeValue separately from the spoken text.
		// Publish the measured progress, never the interpolated paint value.
		bar := ui.Box().Role(ui.RoleProgress).Range(0, 100, func() float64 { p, _ := taskProgress(current()); return p }).Label(func() string { return filepath.Base(current().Path) }).Value(func() string {
			p, ok := taskProgress(current())
			if !ok {
				return ""
			}
			return fmt.Sprintf(paddedPercentFormat, int(p))
		}).Style(s.Width(s.Fill), s.Height(4), s.Shrink(0), s.Radius(2), s.Background(separatorColor))
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			_, ink, _ := taskAppearance(current().State)
			r.W *= progress.Peek() / 100
			if r.W > 0 {
				p.Fill(r, p.Theme().Resolve(ink), min(2, r.W/2))
			}
		})
		ui.Watch(progress.Get, func(_, _ float32) { bar.Repaint() })
		ui.Watch(func() string { return current().State }, func(_, _ string) { bar.Repaint() })
	})
}
