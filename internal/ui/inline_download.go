package ui

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

const keyDownloadProgress = "download_progress"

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
		if t.State == downloader.StateQueued || taskMatches(t.State, keyActive) {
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
		if t.State == downloader.StateQueued || taskMatches(t.State, keyActive) || t.State == downloader.StateCompleted && seen[t.ID] && active[key(t)] {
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
		r := t.Resource
		if id != unsetID && r.RepositoryID != unsetID {
			if r.RepositoryID != id {
				return false
			}
		} else if !strings.EqualFold(repo, r.Owner+pathSlash+r.Repo) {
			return false
		}
		return r.Tag == tag && (releaseID == unsetID || r.ReleaseID == unsetID || r.ReleaseID == releaseID) && (file == nil || file(r))
	})
}

func (v *desktopShell) marketTransfer(i *app.CatalogItem, r *marketRelease, files []marketFile) progressSample {
	id := i.Package.Repository.NumericID()
	release := github.Release{Tag: r.tag}
	if r.plan != nil {
		release.ID, release.Provider = r.plan.ReleaseID, r.plan.Provider
	} else if snapshot := i.Display.Release; snapshot != nil {
		release.ID, _ = strconv.ParseInt(snapshot.ID, decimalBase, strconv.IntSize)
	}
	matched := emptyCount
	sample := v.releaseTransfer(id, marketRepo(i.Package), r.tag, release.ID, func(res downloader.Resource) bool {
		if files == nil {
			return true
		}
		for _, f := range files {
			if app.ReleaseResource(id, release, f.Asset).SameAsset(res) {
				matched++
				return true
			}
		}
		return false
	})
	// A new selection must remain actionable while earlier files download.
	if matched < len(files) {
		return progressSample{}
	}
	return sample
}

var (
	inlineAsset = s.Of(s.Height(dip26), s.MinWidth(dip94))
	inlineCard  = s.Of(s.Height(dip36), s.MinWidth(dip108))
)

// Keep the text and accessibility value at the last real snapshot. Only
// repaint the fill between samples so animation never relayouts the list.
func (v *desktopShell) inlineDownload(read func() progressSample, style s.Attr, open func(), idle func()) {
	current := ui.NewMemo(read).Get
	ui.Show(func() bool { return current().state != emptyString }, func() {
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
				ui.Text(label).Style(s.FontSize(fontSize12), s.FontWeight(s.Medium), s.TextColor(marketActionInk), s.SingleLine(true))
			})
			bar.Draw(func(p *ui.Painter, r ui.Rect) {
				if progress.Peek() <= noProgress {
					return
				}
				p.Clip(r, dip7, func() {
					r.W *= progress.Peek() / percentScale
					p.Fill(r, p.Theme().Resolve(marketActionInk.Alpha(ratio0p18)), dip0)
				})
			})
			ui.Watch(progress.Get, func(_, _ float32) { bar.Repaint() })
		})
	}, idle)
}
