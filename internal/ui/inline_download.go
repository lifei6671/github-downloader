package ui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	keyDownloadProgress  = "download_progress"
	keyCancelingDownload = "canceling_download"
	keyCancelDownload    = "cancel_download"
	cancelingMinDuration = delayMillis400 * time.Millisecond
	canceledDuration     = 2 * time.Second
)

// Keep finished members of an ongoing transfer in its byte total. Never
// import older downloads of the same release into a new batch.
func inlineTasks(tasks, previous []downloader.Task) []downloader.Task {
	type releaseKey struct {
		repo, release    int64
		owner, name, tag string
	}
	key := func(t downloader.Task) releaseKey {
		r := t.Resource
		return releaseKey{r.RepositoryID, r.ReleaseID, r.Owner, r.Repo, r.Tag}
	}
	active := make(map[releaseKey]bool)
	for _, t := range tasks {
		if t.InProgress() {
			active[key(t)] = true
		}
	}
	if len(active) == emptyCount {
		return nil
	}
	seen := make(map[string]bool, len(previous))
	for _, t := range previous {
		seen[t.ID] = true
	}
	var out []downloader.Task
	for _, t := range tasks {
		if t.InProgress() || t.State == downloader.StateCompleted && seen[t.ID] && active[key(t)] {
			out = append(out, t)
		}
	}
	return out
}

// A single file follows the queue's phase, including its separate verification
// counter. A batch measures bytes transferred, never the mean of percentages.
func transferSample(tasks []downloader.Task, match func(downloader.Task) bool) progressSample {
	var first downloader.Task
	var count, generation int
	var total, done float64
	known := true
	phase := emptyString
	for _, t := range tasks {
		if !match(t) {
			continue
		}
		if count == emptyCount {
			first = t
		}
		count++
		generation += t.Generation
		size := t.Resource.Size
		known = known && size > emptyBytes
		total += float64(size)
		if t.State == downloader.StateVerifying || t.State == downloader.StateFinalizing || t.State == downloader.StateCompleted {
			done += float64(size)
		} else {
			done += float64(min(size, max(t.Transferred, t.Committed)))
		}
		if t.State == downloader.StateCompleted {
			continue
		}
		if phase == emptyString || phase == downloader.StateQueued || t.State == downloader.StateDownloading {
			phase = t.State
		}
	}
	if phase == emptyString {
		return progressSample{}
	}
	if count == singleItem {
		return taskSample(first)
	}
	sample := progressSample{id: first.ID, state: phase, generation: generation}
	if known && phase == downloader.StateDownloading {
		sample.known = true
		sample.percent = done * percentScale / total
	}
	return sample
}

func (v *desktopShell) releaseTransfer(id int64, repo, tag string, releaseID int64, file func(downloader.Resource) bool) progressSample {
	return transferSample(v.transfers(), func(t downloader.Task) bool {
		return transferMatchesRelease(t.Resource, id, repo, tag, releaseID) && (file == nil || file(t.Resource))
	})
}

func transferMatchesRelease(r downloader.Resource, id int64, repo, tag string, releaseID int64) bool {
	if id != unsetID && r.RepositoryID != unsetID {
		if r.RepositoryID != id {
			return false
		}
	} else if !strings.EqualFold(repo, r.Owner+pathSlash+r.Repo) {
		return false
	}
	return r.Tag == tag && (releaseID == unsetID || r.ReleaseID == unsetID || r.ReleaseID == releaseID)
}

func (v *desktopShell) libraryTransfer(id int64, repo string, r github.Release) progressSample {
	return v.releaseTransfer(id, repo, r.Tag, r.ID, func(res downloader.Resource) bool {
		for _, file := range r.Assets {
			if app.ReleaseResource(id, r, file).SameAsset(res) {
				return true
			}
		}
		return false
	})
}

func (v *desktopShell) marketTransfer(i *app.CatalogItem, r *marketRelease, files []marketFile) progressSample {
	if r == nil {
		return progressSample{}
	}
	// A release can keep its ID and tag while its attachments change.
	// Only explicit multi-selection requires every file to be in flight.
	required := len(files)
	if files == nil {
		files = r.files
	}
	id := i.Package.Repository.NumericID()
	release := r.identity(i)
	matched := emptyCount
	sample := v.releaseTransfer(id, marketRepo(i.Package), r.tag, release.ID, func(res downloader.Resource) bool {
		for _, f := range files {
			if app.ReleaseResource(id, release, f.Asset).SameAsset(res) {
				matched++
				return true
			}
		}
		return false
	})
	// A new selection must remain actionable while earlier files download.
	if matched < required {
		return progressSample{}
	}
	return sample
}

const (
	redownloadHoverDark   = "#174933"
	redownloadPressedDark = "#205E3D"
	redownloadInkDark     = "#B1F1CB"
)

var (
	inlineAsset      = s.Of(s.Height(dip26), s.MinWidth(dip94))
	inlineCard       = s.Of(s.Height(dip36), s.MinWidth(dip108))
	redownloadActive = s.Of(s.Background(pair(greenLightHex, redownloadHoverDark)), s.TextColor(pair(whiteHex, redownloadInkDark)))
	redownloadStyle  = s.Of(
		s.Background(pair(projectMintLight, projectMintDark)), s.TextColor(pair(projectMintInk, projectMintBright)),
		s.Hover(redownloadActive), s.FocusVisible(redownloadActive),
		s.Pressed(s.Background(pair(projectMintInk, redownloadPressedDark)), s.TextColor(pair(whiteHex, redownloadInkDark))),
	)
)

func (v *desktopShell) recommendedButton(file github.Asset, icon, label string, busy func() bool, start func()) ui.Element {
	waiting := func() bool { return v.admitting.Has(file.ID) }
	return v.progressButton(icon, v.tr(label), waiting, nil).OnClick(start).
		Style(s.When(waiting, s.Disabled(s.Opacity(dip1)))).
		Disabled(func() bool { return waiting() || busy != nil && busy() })
}

func (v *desktopShell) detailRecommended(file github.Asset, status func() assetStatus, busy func() bool, start func(assetStatus)) {
	size := s.Of(s.Width(s.Fill), s.Height(dip40), s.Radius(dip10))
	v.detailTransfer(func(t downloader.Task) bool { return t.ID == status().id }, func() {
		v.recommendedDownload(status, size, nil, func(st assetStatus, icon, label string) ui.Element {
			if st.state == downloader.StateCompleted && st.copies != nil {
				var retry ui.Element
				ui.Row().Style(rowStyle, size, s.Gap(dip8)).Children(func() {
					v.openAttachment(*st.copies, s.Of(detailPrimaryButton, flexible, s.Height(dip40), s.Padding(dip0, dip6), s.Gap(dip4), s.FontSize(fontSize12)))
					retry = v.recommendedButton(file, icon, label, busy, func() { start(st) }).Style(detailButton, detailFlat, s.Height(dip40), s.Radius(dip10), s.Padding(dip0, dip8))
				})
				return retry
			}
			return v.recommendedButton(file, icon, label, busy, func() { start(st) }).Style(detailPrimary)
		})
	})
}

// The recommendation owns the full button slot throughout the transfer.
// Match by task ID so a different file in the same release cannot take it over.
func (v *desktopShell) recommendedDownload(status func() assetStatus, size s.Attr, open func(), button func(assetStatus, string, string) ui.Element) {
	slot := s.Of(size, s.Align(s.Center), s.Justify(s.Center), s.Gap(dip6), s.Shrink(dip0))
	ui.DynamicOn(status, func(st assetStatus) {
		switch {
		case st.state == downloader.StateQueued || taskMatches(st.state, keyActive):
			v.inlineDownload(func() progressSample {
				p := transferSample(v.transfers(), func(t downloader.Task) bool { return t.ID == st.id })
				if !p.known {
					return progressSample{}
				}
				return p
			}, slot, open, func() {
				label := st.state
				if label == downloader.StateDownloading {
					label = keyDownloadProgress
				}
				ui.Row().Style(slot, s.Background(marketActionFill), s.TextColor(marketActionInk)).Busy(true).Children(func() {
					ui.Spinner().Style(s.Width(dip16), s.Height(dip16)).Label(v.tr(label))
					ui.Text(v.tr(label)).Style(labelStyle)
				})
			})
		default:
			label, icon := st.recommendedAction()
			action := button(st, icon, label).Style(s.Pressed(s.Scale(ratio0p985)))
			if st.state == downloader.StateCompleted {
				action.Style(redownloadStyle)
			}
		}
	})
}

// Keep the text and accessibility value at the last real snapshot. Only
// repaint the fill between samples so animation never relayouts the list.
func (v *desktopShell) inlineDownload(read func() progressSample, style s.Attr, open func(), idle func()) {
	current := ui.NewMemo(read).Get
	ui.Show(func() bool { return current().state != emptyString }, func() {
		v.inlineProgress(current, style, open, false)
	}, idle)
}

func (v *desktopShell) inlineProgress(current func() progressSample, style s.Attr, open func(), spinner bool) {
	ui.DynamicOn(func() bool { return current().known }, func(known bool) {
		label := func() string {
			p := current()
			key := p.state
			if key == downloader.StateDownloading {
				key = keyDownloadProgress
			}
			text := v.tr(key)()
			if p.known {
				text += fmt.Sprintf(paddedPercentFormat, int(p.percent))
			}
			return text
		}
		progress := animateProgress(current)
		var bar ui.Element
		if open == nil {
			bar = ui.Box()
		} else {
			bar = ui.Button(emptyString).Style(quietButtonStyle).OnClick(open)
		}
		bar.Style(s.Align(s.Center), s.Justify(s.Center), s.Shrink(dip0), s.Padding(dip0, dip6), s.Radius(dip7), s.Background(marketActionFill), style)
		if known && open == nil {
			bar.Role(ui.RoleProgress).Range(noProgress, percentScale, func() float64 { return current().percent })
		}
		bar.Label(label).Children(func() {
			if spinner && !known {
				ui.Spinner().Style(s.Width(dip16), s.Height(dip16), s.TextColor(marketActionInk)).Label(label)
			}
			ui.Text(label).Style(s.FontSize(fontSize12), s.FontWeight(s.Medium), s.TextColor(marketActionInk), s.SingleLine(true))
		})
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			if progress.Peek() <= noProgress {
				return
			}
			p.Clip(r, dip7, func() {
				paintDownloadProgress(p, r, progress.Peek(), dip0, marketActionInk.Alpha(ratio0p18), current().state)
			})
		})
		ui.Watch(progress.Get, func(_, _ float32) { bar.Repaint() })
	})
}

// Without a recommendation the button represents only the visible release's
// attachments. Use the same predicate for progress and for cancellation.
func (v *desktopShell) detailReleaseTransfer(release func() github.Release, files func() []github.Asset, idle func()) {
	v.detailTransfer(func(t downloader.Task) bool {
		r := release()
		if !transferMatchesRelease(t.Resource, r.RepositoryID, r.Owner+pathSlash+r.Repo, r.Tag, r.ID) {
			return false
		}
		for _, a := range files() {
			if app.ReleaseResource(r.RepositoryID, r, a).SameAsset(t.Resource) {
				return true
			}
		}
		return false
	}, idle)
}

func (v *desktopShell) detailTransfer(match func(downloader.Task) bool, idle func()) {
	pending := ui.NewSignalFunc(map[string]int(nil), nil)
	result, done := v.buttonResultFor(canceledDuration)
	cancel := func() {
		if len(pending.Peek()) != emptyCount || result.Peek() != emptyString {
			return
		}
		targets := make(map[string]int)
		for _, t := range v.transfers() {
			if t.InProgress() && match(t) && !v.stopping.PeekHas(t.ID) {
				targets[t.ID] = t.Generation
			}
		}
		if len(targets) == emptyCount {
			return
		}
		pending.Set(targets)
		for id := range targets {
			v.cancel(id)
		}
	}
	ui.Show(func() bool { return len(pending.Get()) != emptyCount }, func() {
		// Only the feedback has a minimum duration. Cancellation is already in flight.
		ready := ui.NewSignal(false)
		ui.OnCleanup(v.window.After(cancelingMinDuration, func() { ready.Set(true) }))
		ui.Watch(func() bool {
			for id := range pending.Get() {
				if v.stopping.Has(id) {
					return false
				}
			}
			return ready.Get() && len(pending.Get()) != emptyCount
		}, func(finished, _ bool) {
			if !finished {
				return
			}
			targets := pending.Peek()
			canceled := emptyCount
			for _, t := range v.tasks.Peek() {
				if generation, ok := targets[t.ID]; ok && generation == t.Generation && t.State == downloader.StateCanceled {
					canceled++
				}
			}
			if canceled == len(targets) {
				done(downloader.StateCanceled)
			}
			pending.Set(nil)
		})
	})
	feedback := func() string {
		if len(pending.Get()) != emptyCount {
			return keyCancelingDownload
		}
		return result.Get()
	}
	current := ui.NewMemo(func() progressSample { return transferSample(v.transfers(), match) }).Get
	active := func() bool { return feedback() == emptyString && current().state != emptyString }
	// Keep the row and the cancel target stable across phase and byte updates.
	// Only the right-hand slot moves when a transfer starts or ends.
	const side, gap = dip40, dip8
	reveal := ui.NewAnimated(noProgress, ui.Animation{Duration: motionMillis180 * time.Millisecond, Ease: ui.EaseOut})
	ui.Watch(active, func(show, _ bool) {
		if show {
			reveal.Set(fullProgress)
		} else {
			reveal.Set(noProgress)
		}
	})
	style := s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(side), s.Radius(dip10), s.Gap(dip6))
	ui.Row().Style(s.Width(s.Fill), s.Height(side), s.Shrink(dip0), s.Align(s.Center)).Children(func() {
		ui.Box().Style(flexible, s.Height(side)).Children(func() {
			ui.Show(func() bool { return feedback() != emptyString }, func() {
				ui.Row().Style(style, s.Align(s.Center), s.Justify(s.Center), s.Background(pair(hexFDECE9, hex651A18))).
					Busy(func() bool { return len(pending.Get()) != emptyCount }).Children(func() {
					ui.DynamicOn(feedback, func(key string) {
						if key != emptyString {
							ui.Text(v.tr(key)).Style(labelStyle, s.TextColor(s.Palette.Danger), s.Enter(s.Opacity(dip0)),
								ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: motionMillis200 * time.Millisecond, Ease: ui.EaseOut}}))
						}
					})
				})
			}, func() {
				ui.Show(active, func() { v.inlineProgress(current, style, nil, true) }, idle)
			})
		})
		ui.Show(func() bool { return reveal.Get() > noProgress }, func() {
			ui.Row().Style(s.Width(func() float32 { return (side + gap) * reveal.Get() }), s.Height(side),
				s.Shrink(dip0), s.Overflow(s.Clip), s.Align(s.Center), ui.LiveOpacity(reveal)).Children(func() {
				iconButton(iconClose, v.tr(keyCancelDownload), cancel).
					Disabled(func() bool { return !active() }).
					Style(detailSoftControl, s.Width(side), s.Height(side), s.Margin(dip0, dip0, dip0, gap),
						s.Hover(s.TextColor(s.Palette.Danger)), s.FocusVisible(s.TextColor(s.Palette.Danger)))
			})
		})
	})
}
