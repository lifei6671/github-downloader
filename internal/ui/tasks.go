package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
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
		// Publish the final task snapshot before signaling the end of the operation.
		v.report(err)
		v.post(func() { v.stopping.Delete(id) })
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
	v.batchControl(tasks, label, icon, enabled, func() {
		for _, task := range tasks() {
			if enabled(task) {
				run(task.ID)
			}
		}
	})
}

func (v *desktopShell) batchControl(tasks func() []downloader.Task, label, icon string, enabled func(downloader.Task) bool, run func()) ui.Element {
	control := taskIconControl
	if ui.Current() != v.window {
		control = iconControl
	}
	return control(v.tr(label), run).Tooltip(func() string {
		n := firstIndex
		for _, t := range tasks() {
			if enabled(t) {
				n++
			}
		}
		return fmt.Sprintf(v.tr(keyBatchScope)(), v.tr(label)(), n)
	}).Disabled(func() bool { return !slices.ContainsFunc(tasks(), enabled) }).Children(func() {
		glyph := ui.Icon(icons.Must(icon)).Style(s.Width(dip16), s.Height(dip16))
		if label == keyRetryAll {
			glyph.Style(s.TextColor(accentText))
		}
	})
}

func (v *desktopShell) taskActions(filtered func() []downloader.Task, filter, search *ui.Signal[string]) {
	ui.Row().Style(s.Align(s.Center), s.Shrink(dip0)).Children(func() {
		for _, label := range []string{keyPauseAll, keyResumeAll, keyRetryAll} {
			v.batchButton(filtered, label)
		}
		open := ui.NewSignal(false)
		dismiss := func(_, _ string) { open.Set(false) }
		ui.Watch(filter.Get, dismiss)
		ui.Watch(search.Get, dismiss)
		ui.Watch(v.page.Get, dismiss)
		trigger := v.batchControl(filtered, keyClearRecords, iconDeleteBin, v.canClearRecord, func() {
			open.Set(!open.Peek())
		})
		ui.Popover(trigger, open, func(panel ui.Element) {
			var selection []downloader.Task
			hint := keyClearRecordsHint
			for _, task := range filtered() {
				if v.canClearRecord(task) {
					selection = append(selection, task)
					if task.State == downloader.StateFailed {
						hint = keyClearFailedHint
					}
				}
			}
			glassMenuPanel(panel).Style(s.Width(dip300), s.Padding(dip14), s.Gap(dip12))
			ui.Text(func() string { return fmt.Sprintf(v.tr(hint)(), len(selection)) }).Style(bodyStyle)
			line(func() {
				space()
				ui.Button(v.tr(keyCancel)).Style(controlStyle).AutoFocus().OnClick(func() { open.Set(false) })
				ui.Button(v.tr(keyConfirmClearRecords)).Style(controlStyle, s.TextColor(s.Palette.Danger)).OnClick(func() {
					open.Set(false)
					v.clearRecords(selection)
				})
			})
		})
		ui.Box().Style(s.Width(float32(ratio0p5)), s.Height(dip16), s.Background(separatorColor), s.Margin(dip0, dip4))
		taskIconButton(keyRefresh, v.tr(keyRefreshPage), func() {
			if v.app != nil {
				v.refreshTasks(false)
			}
		})
	})
}

func (v *desktopShell) canClearRecord(t downloader.Task) bool {
	return t.CanClearRecord() && !v.stopping.Has(t.ID) && !v.launching.Has(t.ID)
}

func (v *desktopShell) clearRecords(records []downloader.Task) {
	for _, t := range records {
		if !v.canClearRecord(t) {
			v.alert(v.tr(keyClearRecordsFailed)())
			return
		}
	}
	for _, t := range records {
		v.stopping.Add(t.ID)
	}
	v.work(func() {
		removed, err := v.app.ClearDownloadRecords(v.ctx, records)
		v.post(func() {
			for _, t := range records {
				v.stopping.Delete(t.ID)
			}
			v.refreshTasks(false)
			if errors.Is(err, downloader.ErrCancelCleanup) {
				v.alert(v.tr(keyCancelCleanupFailed)())
			} else if err != nil || removed != len(records) {
				v.alert(v.tr(keyClearRecordsFailed)())
			}
		})
	})
}

// Keep the click visible after pointer release, including keyboard activation.
func taskIconControl(label func() string, run func()) ui.Element {
	window := ui.Current()
	active := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return iconControl(label, func() {
		if cancel != nil {
			cancel()
		}
		active.Set(true)
		cancel = window.After(delayMillis400*time.Millisecond, func() { active.Set(false); cancel = nil })
		run()
	}).Style(s.When(active.Get, s.Background(navSelectionColor), s.TextColor(accentText)))
}

func taskIconButton(icon string, label func() string, run func()) ui.Element {
	return taskIconControl(label, run).Children(func() {
		ui.Icon(icons.Must(icon)).Style(s.Width(dip16), s.Height(dip16))
	})
}

func (v *desktopShell) fileActionResult(err error, done func(string)) {
	switch {
	case err == nil:
		done(keyDownloadOpened)
	case errors.Is(err, os.ErrNotExist):
		v.alert(v.tr(keyDownloadGone)())
	case errors.Is(err, app.ErrDownloadChanged):
		v.alert(v.tr(keyAssetMissing)())
	default:
		v.alert(v.tr(keyOpenDownloadFailed)())
	}
}

func (v *desktopShell) openDownload(t downloader.Task) error {
	return app.OpenDownload(v.ctx, t, func(path string) error {
		return mygo.Shell.LaunchExecutable(path, mygo.LaunchOptions{})
	}, openLocalPath)
}

func (v *desktopShell) taskFileButton(icon, label string, run func() error) {
	waiting := ui.NewSignal(false)
	result, done := v.buttonResult()
	taskIconControl(v.tr(label), func() {
		done(emptyString)
		waiting.Set(true)
		v.work(func() {
			err := run()
			v.post(func() {
				waiting.Set(false)
				v.fileActionResult(err, done)
			})
		})
	}).Busy(waiting.Get).Disabled(waiting.Get).Children(func() {
		ui.Show(waiting.Get, func() {
			ui.Spinner().Style(s.Width(dip16), s.Height(dip16), s.TextColor(accentText)).Label(v.tr(keyWaitingIo))
		}, func() {
			ui.Show(func() bool { return result.Get() != emptyString }, func() {
				ui.Icon(icons.Must(iconCheck)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(s.Palette.Success))
			}, func() {
				ui.Icon(icons.Must(icon)).Style(s.Width(dip16), s.Height(dip16))
			})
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
	if t.State == downloader.StateDownloading && t.BytesPerSecond > noRate {
		text = size(t.BytesPerSecond) + perSecondSuffix
		if left := t.Resource.Size - n; left > emptyBytes {
			eta := time.Duration(roundingByte+(left-roundingByte)/t.BytesPerSecond) * time.Second
			if eta > noDelay {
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
		idle := rate == noRate
		if r.bps > noRate && !(idle && r.idle) {
			rate = r.bps + (rate-r.bps)/centerDivisor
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

func (v *desktopShell) taskDashboard(leaving *ui.Set[string]) {
	history := ui.NewSignalFunc([]sample{}, nil)
	v.speedHistory = history
	ui.Watch(v.clock.Get, func(now, _ time.Time) {
		xs := history.Peek()
		for len(xs) > emptyCount && now.Sub(xs[firstIndex].at) > time.Minute {
			xs = xs[secondIndex:]
		}
		if len(xs) > emptyCount && !now.After(xs[len(xs)-lastIndexOffset].at) {
			xs = nil
		}
		history.Set(append(slices.Clone(xs), sample{now, float64(speed(v.tasks.Peek()))}))
	})
	rate := func() string { return size(speed(v.tasks.Get())) + perSecondSuffix }
	compact := ui.NewMemo(func() bool {
		return v.layout.Get().height < dip640 || len(v.tasks.Get()) == emptyCount && leaving.Len() == emptyCount
	}).Get
	card := s.Of(panelStyle, s.MinWidth(dip0), s.Dynamic(func() s.Attr {
		if compact() {
			return s.Of(s.Height(dip88), s.Padding(dip10, dip14), s.Gap(dip8))
		}
		return s.Of(s.Height(v.layout.Get().summaryHeight()), s.Padding(dip14), s.Gap(dip6))
	}))
	dashboardGrid(compact, dip14).Children(func() {
		ui.Show(compact, func() {
			ui.Row().Style(card, nightFill, s.Gap(dip12), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(dip5), s.MinWidth(dip0), s.MaxWidth(dip155), s.Shrink(flexUnit)).Children(func() {
					ui.Text(v.tr(keyTaskStatus)).Style(captionStyle, s.TextColor(s.Hex(hexC3C6D7)))
					ui.Text(rate).Style(metricStyle, s.Font(monospaceFont), s.FontSize(fontSize18)).TooltipTruncated()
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
						if n == firstIndex {
							return v.tr(keyTaskIdle)()
						}
						return fmt.Sprintf(v.tr(keyTaskRunning)(), n)
					})
				})
				line(func() {
					ui.Text(rate).Style(metricStyle, s.Font(monospaceFont), s.FontSize(fontSize24), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
					ui.Show(func() bool { return v.layout.Get().width >= dip1090 }, func() {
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
	return ui.Row().Style(badgeStyle(s.Hex(hex075438), s.Hex(hexD8F5E5)), s.Align(s.Center), s.Gap(dip5)).Children(func() {
		ui.Box().Style(s.Width(dip6), s.Height(dip6), s.Radius(dip3), s.Background(s.Hex(hex087249)))
		ui.Text(label).Style(s.FontSize(fontSize12), s.FontWeight(s.Medium), s.SingleLine(true))
	})
}

func (v *desktopShell) taskSummary() {
	line(func() {
		ui.Text(v.tr(keyTaskSummary)).Style(headingStyle)
		space()
		ui.Text(func() string { return fmt.Sprintf(v.tr(keyTotalTasks)(), len(v.tasks.Get())) }).Style(captionStyle)
	})
	space()
	ui.Box().Style(s.Width(s.Fill), pairedColumns(true), s.Gap(dip8)).Children(func() {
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
				ui.Row().Style(rowStyle, s.Height(dip27), s.MinWidth(dip0), s.Gap(dip5)).Children(func() {
					statusDot(ink)
					ui.Text(v.tr(item.label)).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
					ui.Text(func() string {
						return fmt.Sprint(taskCount(v.tasks.Get(), item.filter))
					}).Style(s.Font(monospaceFont), s.FontSize(fontSize13), s.FontWeight(s.Medium), s.TextColor(ink))
				})
				if i < taskSummaryLimit {
					divider()
				}
			}
			inset := s.Dynamic(func() s.Attr {
				if v.layout.Get().width < dip960 {
					return s.Padding(dip0)
				}
				if i%rowParityDivisor == oddRow {
					return s.Padding(dip0, dip0, dip0, dip5)
				}
				return s.Padding(dip0, dip5, dip0, dip0)
			})
			ui.Column().Style(s.MinWidth(dip0), inset).Children(func() {
				if item.state == downloader.StateCanceled {
					ui.Show(func() bool {
						return taskCount(v.tasks.Get(), item.filter) > emptyCount
					}, cell)
				} else {
					cell()
				}
			})
		}
	})
}

func (v *desktopShell) taskFooter() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip10, dip22, dip0), s.BorderWidth(float32(hairlineWidth), dip0, dip0, dip0), s.BorderColor(separatorColor), s.Shrink(dip0)).Children(func() {
		line(func() {
			ui.Text(func() string {
				limit := v.prefs.Get().MaxBytesPerSecond
				value := v.tr(keyUnlimited)()
				if limit > unlimitedSpeed {
					value = speedValue(limit) + singleSpace + v.tr(keySpeedUnit)()
				}
				return v.tr(keySpeedLimit)() + doubleSpace + value
			}).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
			ui.Text(func() string {
				tasks := v.tasks.Get()
				if v.prefs.Get().MaxActive == emptyCount {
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
	leaving := ui.NewSet[string]()
	v.taskDashboard(leaving)
	empty := func() bool {
		return len(v.tasks.Get()) == emptyCount && leaving.Len() == emptyCount && filter.Get() == keyAll && search.Get() == emptyString
	}
	ui.Column().Style(panelStyle, pageFill, s.Padding(dip12, dip0, dip10)).Children(func() {
		ui.Column().Hidden(empty).Style(s.Width(s.Fill), s.Padding(dip0, dip20, dip6), s.Shrink(dip0)).Children(func() {
			line(func() {
				v.downloadTabs(filter)
				space()
				v.taskActions(filtered, filter, search)
				ui.Row().Style(searchStyle, s.Height(dip28), s.Padding(dip0, dip10), s.Gap(dip4), s.Align(s.Center), s.Dynamic(func() s.Attr {
					return s.Width(min(dip198, max(dip134, v.layout.Get().width*ratio0p16)))
				})).Children(func() {
					ui.Icon(icons.Must(iconSearch)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(s.Palette.TextMuted))
					field := ui.TextInput(search)
					v.find[pageDownloads] = func() { field.Focus(); field.SetTextSelection(firstIndex, len([]rune(search.Peek()))) }
					field.Placeholder(v.tr(keySearchTasks)).Label(v.tr(keySearchTasks)).KeyShortcuts(ui.Cmd, ui.KeyF).Style(flexible, s.Height(dip26), s.FontSize(fontSize12), s.Background(s.Transparent), s.BorderWidth(float32(dip0)), s.Padding(dip0))
				})
			})
		})
		ui.Show(func() bool { return len(filtered()) == emptyCount && leaving.Len() == emptyCount }, func() {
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
					ui.Button(v.tr(keyResetSearch)).Style(controlStyle).OnClick(func() { search.Set(emptyString); filter.Set(keyAll) })
				})
			})
		})
		// Preserve the store (and the mounted row's focus) across progress ticks.
		type taskStore = *ui.Store[downloader.Task]
		rows := ui.NewSignalFunc([]taskStore(nil), slices.Equal[[]taskStore])
		mounted := make(map[string]bool)
		var existing map[string]taskStore
		// Only retain mounted rows that actually left the engine. Filtering,
		// scrolling and changes of state must never look like a deletion.
		var lastFilter, lastSearch string
		ui.WatchFunc(filtered, func(tasks, _ []downloader.Task) {
			next := make(map[string]taskStore, len(tasks))
			list := make([]taskStore, emptyCount, len(tasks))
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
			missing := false
			for id := range mounted {
				if next[id] == nil {
					missing = true
					break
				}
			}
			if missing && v.page.Peek() == pageDownloads && filter.Peek() == lastFilter &&
				search.Peek() == lastSearch && !v.window.Preferences().ReduceMotion {
				current := make(map[string]bool, len(v.tasks.Peek()))
				for _, t := range v.tasks.Peek() {
					current[t.ID] = true
				}
				var removed []string
				for i, row := range rows.Peek() {
					id := row.Peek().ID
					if !mounted[id] || current[id] {
						continue
					}
					if !leaving.PeekHas(id) {
						leaving.Add(id)
						removed = append(removed, id)
					}
					next[id] = row
					list = slices.Insert(list, min(i, len(list)), row)
				}
				if len(removed) != emptyCount {
					v.window.After(taskExitDuration, func() {
						for _, id := range removed {
							delete(existing, id)
							leaving.Delete(id)
						}
						rows.Set(slices.DeleteFunc(slices.Clone(rows.Peek()), func(row taskStore) bool {
							return existing[row.Peek().ID] == nil
						}))
					})
				}
			}
			lastFilter, lastSearch = filter.Peek(), search.Peek()
			existing = next
			rows.Set(list)
		}, nil)
		taskList := ui.List(rows.Get, func(row taskStore) string { return row.Peek().ID }, func(row taskStore, _ ui.ListRow) {
			id := row.Peek().ID
			mounted[id] = true
			ui.OnCleanup(func() { delete(mounted, id) })
			ui.Show(func() bool { return !leaving.Has(id) }, func() { v.taskRow(row, expanded) })
		}).EstimatedRowHeight(dip68).RowStyle(s.Of(s.Padding(dip0, dip22), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Style(v.scrollArea(false)).Hidden(func() bool { return len(rows.Get()) == emptyCount })
		scroll := ui.NewScrollState()
		verticalScroll(taskList.TrackScroll(scroll))
		offsets := make(map[string]float32)
		ui.Watch(func() string {
			if strings.TrimSpace(search.Get()) != emptyString {
				return emptyString
			}
			return filter.Get()
		}, func(next, prev string) {
			if prev != emptyString {
				offsets[prev] = scroll.Y()
			}
			scroll.ScrollTo(dip0, offsets[next])
		})
		v.taskFooter()
	})
}

const taskExitDuration = motionMillis220 * time.Millisecond

var taskExitMotion = s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: taskExitDuration, Ease: ui.EaseOut}}),
	s.Exit(s.Collapse(true), s.Opacity(dip0)))

func (v *desktopShell) taskRow(item *ui.Store[downloader.Task], expanded *ui.Signal[string]) {
	id := item.Peek().ID
	state := item.Select(func(t *downloader.Task) string { return t.State })
	confirmDelete := ui.NewSignal(false)
	menuOpen := ui.NewSignal(false)
	keep := func() {
		confirmDelete.Set(false)
		menuOpen.Set(false)
	}
	ui.Watch(func() bool { return v.page.Get() == pageDownloads }, func(_, _ bool) { keep() })
	ui.Watch(func() int { return item.Get().Generation }, func(_, _ int) { keep() })
	ui.Watch(state.Get, func(_, _ string) { keep() })
	path := item.Select(func(t *downloader.Task) string { return t.Path })
	open := func() bool { return expanded.Get() == id }
	toggle := func() {
		if expanded.Peek() == id {
			expanded.Set(emptyString)
		} else {
			expanded.Set(id)
		}
	}
	row := ui.Column().Style(listRowStyle, taskExitMotion, s.Padding(dip0), s.Shrink(dip0))
	libraryMenu(ui.ContextMenuBase(row, menuOpen), func(m *ui.MenuParts) {
		v.taskMenu(m, item.Peek())
	})
	row.Children(func() {
		ui.Row().Style(rowStyle, s.Padding(dip10, dip4), s.Cursor(s.CursorPointer)).OnClick(toggle).Children(func() {
			ui.DynamicOn(state.Get, func(status string) {
				icon, ink, fill := taskAppearance(status)
				ui.Box().Style(s.Width(dip32), s.Height(dip32), s.Background(fill), s.Radius(dip9), s.Padding(dip7), s.Shrink(dip0)).Children(func() { ui.Icon(icons.Must(icon)).Style(s.Width(dip18), s.Height(dip18), s.TextColor(ink)) })
			})
			ui.Column().Style(flexible, s.Gap(dip5)).Children(func() {
				line(func() {
					ui.Text(func() string { return filepath.Base(path.Get()) }).TruncateMiddle().Style(labelStyle, s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).Tooltip(path.Get)
					if origin := item.Peek().Origin; origin != emptyString {
						ui.Text(v.tr(historyKeyPrefix+origin)).Style(captionStyle, s.Shrink(dip0))
					}
					ui.Show(func() bool {
						status := state.Get()
						return status == downloader.StateResolving || status == downloader.StateVerifying || status == downloader.StateFinalizing
					}, func() {
						ui.Spinner().AccessHidden(true).Style(s.Width(dip15), s.Height(dip15))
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
					ui.Button(v.tr(keyRestartDownload)).Style(controlStyle, s.Height(dip28), s.AlignSelf(s.Start)).OnClick(func() { v.restartDownload(id) })
				})
				taskBar(item.Get)
			})
			ui.Row().Style(s.Width(dip140), s.Gap(dip4), s.Justify(s.End), s.Shrink(dip0)).Children(func() {
				type actions struct {
					state   string
					restart bool
				}
				ui.DynamicOn(func() actions { return actions{state.Get(), item.Get().Error == network.ErrNoRange.Error()} }, func(action actions) {
					status := action.state
					if status == downloader.StateCompleted {
						completed := item.Peek()
						v.taskFileButton(iconExternalLink, keyOpenDownload, func() error {
							return v.openDownload(completed)
						})
						v.taskFileButton(iconFolder, keyShowFile, func() error {
							err := mygo.Shell.RevealItem(completed.Path)
							if errors.Is(err, os.ErrNotExist) {
								return openLocalPath(filepath.Dir(completed.Path))
							}
							return err
						})
					}
					v.taskTransferControl(item.Peek(), func(key, icon string, run func()) ui.Element {
						return taskIconButton(icon, v.tr(key), run)
					})
					if status != downloader.StateCompleted && status != downloader.StateCanceled {
						taskIconButton(iconClose, v.tr(keyCancel), func() {
							keep()
							v.cancel(id)
						}).Disabled(func() bool { return v.stopping.Has(id) }).Style(
							s.Hover(s.TextColor(s.Palette.Danger)), s.FocusVisible(s.TextColor(s.Palette.Danger)))
					}
					if item.Peek().CanClearRecord() {
						taskIconButton(iconDeleteBin, v.tr(keyRemoveRecord), func() {
							t := item.Peek()
							if t.State == downloader.StateFailed && t.RequiresCancelConfirmation() {
								confirmDelete.Set(true)
								return
							}
							v.clearRecords([]downloader.Task{t})
						}).Disabled(func() bool { return !v.canClearRecord(item.Get()) }).Style(s.Hover(s.TextColor(s.Palette.Danger)))
					}
				})
				taskIconControl(v.tr(keyTaskDetails), toggle).Expanded(open).Children(func() { disclosureArrow(open) })
			})
		})
		ui.Show(confirmDelete.Get, func() {
			ui.Shortcut(noModifiers, ui.KeyEscape, keep)
			ui.Row().Style(rowStyle, s.Padding(dip4, dip14, dip10, dip44), s.Gap(dip8)).Children(func() {
				ui.Text(func() string {
					t := item.Get()
					return filepath.Base(t.Path) + doubleSpace + fmt.Sprintf(v.tr(keyDiscardFailedRecord)(), size(max(t.Committed, t.Transferred)))
				}).Style(flexible, captionStyle, s.SingleLine(true), s.TextColor(s.Palette.Danger)).TruncateMiddle().TooltipTruncated()
				ui.Button(v.tr(keyConfirmClearRecords)).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(func() bool { return v.stopping.Has(id) }).OnClick(func() {
					if confirmDelete.Peek() {
						keep()
						v.clearRecords([]downloader.Task{item.Peek()})
					}
				})
				ui.Button(v.tr(keyKeepTask)).Style(controlStyle).AutoFocus().OnClick(keep)
			})
		})
		disclosure(open, s.Padding(dip0, dip4, dip12, dip44), func() { v.taskDetails(item) })
	})
}

const (
	keyTaskOpenDir     = "task_open_dir"
	keyTaskCopyRelease = "task_copy_release"
	keyTaskCopyLink    = "task_copy_link"
)

func (v *desktopShell) locateTask(t downloader.Task) {
	path := t.Path
	if t.State != downloader.StateCompleted && t.TempPath != emptyString {
		path = t.TempPath
	}
	v.showFile(path)
}

// Keep retry, pause and resume consistent between the row and its menu.
func (v *desktopShell) taskTransferControl(t downloader.Task, button func(key, icon string, run func()) ui.Element) {
	id := t.ID
	if canPause(t) {
		button(keyPause, keyPause, func() { v.pause(id) }).Disabled(func() bool { return v.stopping.Has(id) })
		return
	}
	key, icon := keyResume, keyRefresh
	switch t.State {
	case downloader.StatePaused:
		icon = iconPlay
	case downloader.StateFailed:
		if t.Error == network.ErrNoRange.Error() {
			return // Starting over is a separate, explicit action.
		}
		key = keyAssetRetry
	case downloader.StateFinalizing:
		// Retry the pending file publication.
	default:
		return
	}
	button(key, icon, func() { v.resume(id) }).Disabled(func() bool { return v.stopping.Has(id) || v.launching.Has(id) })
}

func (v *desktopShell) taskMenu(m *ui.MenuParts, t downloader.Task) {
	action := func(key, icon string) ui.Element {
		// Keep all nine commands visible at the minimum desktop height.
		return menuAction(m, v.tr(key)(), icon).Style(s.MinHeight(dip30))
	}
	id := t.ID
	busy := func() bool { return v.stopping.Has(id) || v.launching.Has(id) }
	link, repo := taskDownloadLink(t.Resource.URL)
	if t.Resource.Owner != emptyString && t.Resource.Repo != emptyString {
		repo = t.Resource.Owner + pathSlash + t.Resource.Repo
	}
	if t.State == downloader.StateCompleted {
		action(keyOpenDownload, iconExternalLink).OnClick(func() {
			v.work(func() {
				err := v.openDownload(t)
				v.post(func() { v.fileActionResult(err, v.notice) })
			})
		})
	}
	action(keyTaskOpenDir, iconFolder).OnClick(func() { v.locateTask(t) })
	switch t.State {
	case downloader.StateCompleted, downloader.StateCanceled:
		if link != emptyString {
			action(keyDownloadAgain, iconRestart).OnClick(func() {
				v.downloadBatch([]downloader.Selection{{
					Resource: t.Resource, Name: filepath.Base(t.Path), Redownload: true,
					ExpectedSHA256: t.ExpectedSHA256, CatalogOrigin: t.CatalogOrigin,
				}})
			}).Disabled(busy)
		}
	case downloader.StateFailed:
		if t.Error == network.ErrNoRange.Error() {
			action(keyDownloadAgain, iconRestart).OnClick(func() { v.restartDownload(id) }).Disabled(busy)
		}
	}
	v.taskTransferControl(t, func(key, icon string, run func()) ui.Element {
		return action(key, icon).OnClick(run)
	})
	q, err := github.Parse(repo)
	hasRepo := err == nil && q.Owner+pathSlash+q.Repo == repo
	if hasRepo {
		action(keyOpenGithubRepo, iconGitHub).OnClick(func() { v.openPolicy(githubBaseURL + repo) })
	}
	menuDivider(m)
	action(keyTaskCopyPath, iconFolder).OnClick(v.menuCopy(t.Path))
	if t.Resource.Tag != emptyString {
		action(keyCopyVersion, iconClipboard).OnClick(v.menuCopy(t.Resource.Tag))
	}
	if hasRepo {
		action(keyCopyRepoName, iconGitHub).OnClick(v.menuCopy(repo))
	}
	if t.FinalSHA256 != emptyString {
		action(keyTaskCopyHash, iconShieldCheck).OnClick(v.menuCopy(t.FinalSHA256))
	}
	if link != emptyString {
		action(keyTaskCopyLink, keyDownload).OnClick(v.menuCopy(link))
	}
	if t.Error != emptyString {
		action(keyCopyReason, iconErrorWarning).OnClick(v.menuCopy(v.taskError(t.Error)))
	}
}

// Only expose stable, public GitHub entry points. Source records the actual
// transport and must never be used to construct a URL for the clipboard.
func taskDownloadLink(raw string) (link, repository string) {
	u, err := url.Parse(raw)
	if err != nil || u.ForceQuery || strings.ContainsAny(u.Path, invalidPathChars) || path.Clean(u.Path) != u.Path {
		return emptyString, emptyString
	}
	if repo, _, _ := network.SourceArchive(u); repo != emptyString {
		return u.String(), repo
	}
	q, err := github.Parse(raw)
	if err != nil || q.AssetURL == emptyString {
		return emptyString, emptyString
	}
	return q.AssetURL, q.Owner + pathSlash + q.Repo
}

func (v *desktopShell) taskDetails(item *ui.Store[downloader.Task]) {
	t := item.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip10, dip14), s.Gap(dip7), s.Radius(dip14), s.Background(insetColor)).Children(func() {
		field := func(key string, body func()) {
			ui.Row().Style(rowStyle, s.Gap(dip10)).Children(func() {
				ui.Text(v.tr(key)).Style(captionStyle, s.Width(dip90), s.Shrink(dip0), s.FontWeight(s.Medium))
				body()
			})
		}
		copyValue := func(key string, value func() string) {
			v.feedbackButton(v.tr(key), func(done func(string)) {
				v.window.WriteClipboard(value())
				done(keyCopied)
			}).Style(quietButtonStyle, s.Height(dip26), s.Padding(dip0, dip10), s.FontSize(fontSize12), s.TextColor(accentText), s.Background(s.Palette.Surface), s.Shrink(dip0))
		}
		if t.CatalogOrigin != emptyString {
			ui.Text(func() string { return v.catalogLabel(t.CatalogOrigin, item.Get().CatalogVerified()) }).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
		}
		field(keyTaskPath, func() {
			v.ioAction(iconFolder, func() string { return item.Get().Path }, func() {
				v.locateTask(item.Peek())
			}).Style(quietButtonStyle, s.Direction(s.Horizontal), s.Justify(s.Start), s.Align(s.Center), s.Gap(dip6), s.Padding(dip0), s.Height(dip26), bodyStyle, s.TextColor(accentText), s.MinWidth(dip0), s.Shrink(flexUnit)).Tooltip(func() string { return v.tr(keyTaskLocate)() + lineBreak + item.Get().Path })
			space()
			copyValue(keyTaskCopyPath, func() string { return item.Peek().Path })
		})
		if t.Resource.Tag != emptyString || t.Resource.Repo != emptyString {
			field(keyTaskVersion, func() {
				if t.Resource.Tag != emptyString {
					ui.Text(t.Resource.Tag).Style(badgeStyle(accentText, navSelectionColor), s.MaxWidth(dip205), s.Shrink(flexUnit), s.MinWidth(dip0), s.Font(monospaceFont)).TooltipTruncated()
				}
				if t.Resource.Repo != emptyString {
					ui.Text(t.Resource.Owner+pathSlash+t.Resource.Repo).Style(bodyStyle, s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
				}
				release := github.Release{Owner: t.Resource.Owner, Repo: t.Resource.Repo, Tag: t.Resource.Tag}
				page := releaseURL(release)
				if page != emptyString {
					taskIconButton(iconGitHub, v.tr(keyReleaseGithub), func() { v.openPolicy(page) }).Style(s.Width(dip26), s.Height(dip26), s.Padding(dip5))
					space()
					copyValue(keyTaskCopyRelease, func() string {
						return release.Owner + pathSlash + release.Repo + singleSpace + release.Tag
					})
				}
			})
		}
		field(keyTaskOrigin, func() {
			v.taskSourceBadge(item, true)
			if link, _ := taskDownloadLink(t.Resource.URL); link != emptyString {
				space()
				copyValue(keyTaskCopyLink, func() string { return link })
			}
		})
		ui.Show(func() bool { return item.Get().FinalSHA256 != emptyString }, func() {
			field(keyTaskSha, func() {
				ui.Text(func() string { return item.Get().FinalSHA256 }).Style(flexible, s.Font(monospaceFont), s.FontSize(fontSize12), s.SingleLine(true)).Selectable().TooltipTruncated()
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
	switch network.TLSFailure(reason) {
	case network.TLSTimeout, network.TLSInterrupted, network.TLSHostname, network.TLSValidity,
		network.TLSAuthority, network.TLSCertificate, network.TLSProtocol, network.TLSHandshake:
		return v.tr(reason)()
	}
	if reason == network.ErrNoRange.Error() {
		return v.tr(keyNoRange)()
	}
	if reason == downloader.ErrDiskSpace.Error() {
		return v.tr(keyNoSpace)()
	}
	if reason == network.ErrBudget.Error() {
		return v.tr(keyQuotaExhausted)()
	}
	if reason == network.ErrSyntheticDNS.Error() {
		return v.tr(keySyntheticDns)()
	}
	switch reason {
	case network.AddressCooling, network.NoAddress:
		return v.tr(reason)()
	case downloader.ReasonFile:
		return v.tr(keyFileFailed)()
	case downloader.ReasonNetwork:
		return v.tr(keyNetworkFailed)()
	case downloader.ReasonDNS:
		return v.tr(keyCheckDns)()
	case downloader.ReasonCertificate:
		return v.tr(keyCheckCertificate)()
	case reasonLengthChanged, reasonValidatorChanged:
		return v.tr(keyResourceChanged)()
	case reasonPendingVerification:
		return v.tr(keyDigestMismatch)()
	}
	switch {
	case reason == reasonCleanup:
		return v.tr(keyCleanupRetry)()
	case reason == reasonLengthMismatch || reason == reasonRangeMismatch:
		return v.tr(keyResourceChanged)()
	case strings.Contains(reason, reasonNoHost):
		return v.tr(keyCheckDns)()
	case strings.Contains(reason, reasonCertificate):
		return v.tr(keyCheckCertificate)()
	case strings.Contains(reason, reasonUnexpectedEOF) || reason == reasonEOF:
		return v.tr(keyTransferInterrupted)()
	case strings.Contains(reason, keyTimeout) || strings.Contains(reason, context.DeadlineExceeded.Error()):
		return v.tr(keyTimeout)()
	}
	var code int
	if _, err := fmt.Sscanf(reason, httpStatusFormat, &code); err == nil && code >= http.StatusBadRequest && code <= maxHTTPErrorStatus && reason == fmt.Sprintf(httpStatusFormat, code) {
		if fallback == keyTaskRecovery && code == http.StatusNotFound {
			return v.tr(keyTaskMissing)()
		}
		return errorText(v.language.Get(), &network.StatusError{Status: code}, false)
	}
	if reason == reasonHashMismatch {
		return v.tr(keyDigestMismatch)()
	}
	return v.tr(fallback)()
}

func (v *desktopShell) taskSourceBadge(item *ui.Store[downloader.Task], showUnknown bool) {
	ui.DynamicOn(func() string { return item.Get().Source }, func(source string) {
		if source != sourceOfficial && !network.IsRelay(source) {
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

func (v *desktopShell) resolvingStep(t downloader.Task) string {
	switch t.Step {
	case downloader.CheckingPrefix:
		return v.tr(keyCheckingPrefix)()
	case downloader.Resuming:
		return fmt.Sprintf(v.tr(keyResumingAt)(), size(t.Committed))
	case downloader.Reconnecting:
		return v.tr(keyReconnecting)()
	case downloader.SwitchingRoute:
		return v.tr(keySwitchRoute)()
	}
	return emptyString
}

func (v *desktopShell) taskMetadata(item *ui.Store[downloader.Task]) {
	t := item.Peek()
	ui.Row().Style(rowStyle).Children(func() {
		if t.Resource.Repo != emptyString {
			ui.Text(t.Resource.Owner+pathSlash+t.Resource.Repo).Style(captionStyle, s.SingleLine(true), s.MaxWidth(dip190), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
		}
		if t.State == downloader.StateCompleted {
			ui.Text(size(t.Committed)).Style(captionStyle, s.Font(monospaceFont))
			if !t.CompletedAt.IsZero() {
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyTaskDoneTime)(), t.CompletedAt.Local().Format(clockLayout)) }).Style(captionStyle)
			}
		} else if t.State != downloader.StateFailed {
			ui.Text(func() string { return transferSize(item.Get()) }).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
		}
		if t.State == downloader.StateDownloading {
			ui.Text(func() string { return rateText(v.language.Get(), item.Get()) }).Hidden(func() bool { return item.Get().BytesPerSecond <= noRate }).Style(captionStyle, s.Font(monospaceFont), s.TextColor(accentText), s.SingleLine(true))
		}
		if t.State == downloader.StateFailed {
			ui.Text(func() string { return v.taskError(item.Get().Error) }).Style(captionStyle, s.TextColor(s.Palette.Danger), s.Shrink(flexUnit), s.MinWidth(dip0), s.SingleLine(true)).TooltipTruncated()
		}
		ui.Text(func() string {
			switch t.State {
			case downloader.StateResolving:
				return v.resolvingStep(item.Get())
			case downloader.StateQueued:
				return v.tr(keyTaskQueued)()
			case downloader.StatePaused:
				if item.Get().Committed > emptyBytes {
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
		}).Style(captionStyle, s.MinWidth(dip0), s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
	})
}

func (v *desktopShell) taskSource(source string) string {
	if source == sourceOfficial {
		return v.tr(sourceOfficial)()
	}
	if network.IsCustomRelay(source) {
		for _, c := range v.prefs.Get().Relays {
			if c.ID == source {
				return fmt.Sprintf(v.tr(keyTaskRelay)(), c.Name)
			}
		}
		return fmt.Sprintf(v.tr(keyTaskRelay)(), v.tr(keyRelayRemoved)())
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
	if t.Resource.Size <= emptyBytes || t.State != downloader.StateDownloading && t.State != downloader.StatePaused && t.State != downloader.StateVerifying {
		return noProgress, false
	}
	n := max(t.Committed, t.Transferred)
	if t.State == downloader.StateVerifying {
		n = t.VerifiedBytes
	}
	return min(percentScale, max(noProgress, float64(n)*percentScale/float64(t.Resource.Size))), true
}

// Only interpolate between observed values within one phase. A pause,
// restart, rollback or switch to verification must be accurate immediately.
func displayedProgress(current func() downloader.Task) *ui.Animated {
	return animateProgress(func() progressSample { return taskSample(current()) })
}

type progressSample struct {
	id, state  string
	generation int
	percent    float64
	known      bool
}

func taskSample(t downloader.Task) progressSample {
	p, known := taskProgress(t)
	return progressSample{t.ID, t.State, t.Generation, p, known}
}

func animateProgress(current func() progressSample) *ui.Animated {
	progress := ui.NewAnimated(noProgress, ui.Animation{Duration: motionMillis190 * time.Millisecond, Ease: ui.EaseOut})
	ui.Watch(current, func(next, prev progressSample) {
		if next.id != prev.id || next.known != prev.known || next.generation != prev.generation || next.state != prev.state || next.state == downloader.StatePaused || next.percent < prev.percent {
			progress.Jump(float32(next.percent))
		} else {
			progress.Set(float32(next.percent))
		}
	})
	return progress
}

const (
	downloadShinePeriod = 1800 * time.Millisecond
	downloadShineFPS    = 30
	downloadShineAngle  = 105
)

// Keep the moving highlight inside the measured fill. Only the visible
// drawing requests another frame, without updating the task or its layout.
func paintDownloadProgress(p *ui.Painter, r ui.Rect, percent, radius float32, ink s.Color, state string) {
	r.W *= percent / percentScale
	if r.W <= dip0 {
		return
	}
	radius = min(radius, r.W/centerDivisor)
	p.Fill(r, p.Theme().Resolve(ink), radius)
	if state != downloader.StateDownloading || percent >= percentScale {
		return
	}
	if pref := p.Preferences(); pref.ReduceMotion || pref.HighContrast {
		return
	}
	p.AnimationFrameRate(downloadShineFPS)
	now := p.Now()
	phase := float32(now.Sub(now.Truncate(downloadShinePeriod))) / float32(downloadShinePeriod)
	band := r
	band.W = min(dip96, max(dip24, r.W*ratio0p5))
	band.X += (r.W+band.W)*phase - band.W
	peak := white.Alpha(ratio0p4)
	if p.Theme().Dark {
		peak = white.Alpha(ratio0p18)
	}
	p.Clip(r, radius, func() {
		p.FillGradient(band, ui.LinearGradient{Angle: downloadShineAngle, Stops: []ui.GradientStop{
			{Color: white.Alpha(dip0)},
			{At: ratio0p5, Color: peak},
			{At: gradientEnd, Color: white.Alpha(dip0)},
		}}, dip0)
	})
}

func taskBar(current func() downloader.Task) {
	ui.Show(func() bool { _, ok := taskProgress(current()); return ok }, func() {
		progress := displayedProgress(current)
		// UI Automation queries RangeValue separately from the spoken text.
		// Publish the measured progress, never the interpolated paint value.
		bar := ui.Box().Role(ui.RoleProgress).Range(noProgress, percentScale, func() float64 { p, _ := taskProgress(current()); return p }).Label(func() string { return filepath.Base(current().Path) }).Value(func() string {
			p, ok := taskProgress(current())
			if !ok {
				return emptyString
			}
			return fmt.Sprintf(paddedPercentFormat, int(p))
		}).Style(s.Width(s.Fill), s.Height(dip4), s.Shrink(dip0), s.Radius(dip2), s.Background(separatorColor))
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			state := current().State
			_, ink, _ := taskAppearance(state)
			paintDownloadProgress(p, r, progress.Peek(), dip2, ink, state)
		})
		ui.Watch(progress.Get, func(_, _ float32) { bar.Repaint() })
		ui.Watch(func() string { return current().State }, func(_, _ string) { bar.Repaint() })
	})
}

const (
	maxHTTPErrorStatus        = 599
	noRate                    = 0
	oddRow                    = 1
	reasonCertificate         = "x509:"
	reasonCleanup             = "temporary_cleanup_failed"
	reasonEOF                 = "EOF"
	reasonHashMismatch        = "SHA-256 mismatch"
	reasonLengthChanged       = "resource length changed"
	reasonLengthMismatch      = "resource length mismatch"
	reasonNoHost              = "no such host"
	reasonPendingVerification = "pending publication file failed verification"
	reasonRangeMismatch       = "range response length mismatch"
	reasonUnexpectedEOF       = "unexpected EOF"
	reasonValidatorChanged    = "resource validator changed"
	roundingByte              = 1
	rowParityDivisor          = 2
	taskSummaryLimit          = 4
)
