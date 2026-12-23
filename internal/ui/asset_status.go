package ui

import (
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
)

type assetStatus struct {
	id, state, path string
	bytes           int64
	completedAt     time.Time
	restart         bool
}

type assetMatches []assetStatus

func (matches assetMatches) best(missing map[string]bool) assetStatus {
	var best assetStatus
	for _, st := range matches {
		if st.state != downloader.StateCompleted {
			return st
		}
		if !missing[st.id] && (best.state == emptyString || st.completedAt.After(best.completedAt)) {
			best = st
		}
	}
	if best.state == emptyString && len(matches) != emptyCount {
		best.state = keyAssetMissing
	}
	return best
}

func releaseStatuses(r github.Release, assets []github.Asset, tasks []downloader.Task, cards []library.Card) map[github.Asset]assetMatches {
	byID := make(map[int64]github.Asset)
	byURL := make(map[string]github.Asset)
	for _, a := range assets {
		if a.ID != unsetID {
			byID[a.ID] = a
		}
		if a.URL != emptyString {
			byURL[a.URL] = a
		}
	}
	out := make(map[github.Asset]assetMatches)
	indexed := make(map[string]bool)
	match := func(a github.Asset, res downloader.Resource) bool {
		return app.ReleaseResource(r.RepositoryID, r, a).SameAsset(res)
	}
	for _, c := range cards {
		if c.Problem == keyIdentityChanged || !strings.EqualFold(c.Repo, r.Owner+pathSlash+r.Repo) {
			continue
		}
		for _, h := range c.History {
			a, ok := byID[h.AssetID]
			if !ok {
				continue
			}
			if match(a, downloader.Resource{RepositoryID: c.RepositoryID, Tag: h.Tag, AssetID: h.AssetID, ReleaseID: h.ReleaseID, UpdatedAt: h.UpdatedAt, SHA256: h.FinalSHA256, DigestSource: h.DigestSource, Size: h.Size}) {
				out[a] = append(out[a], assetStatus{h.TaskID, downloader.StateCompleted, h.Path, h.Size, h.CompletedAt, false})
				indexed[h.TaskID] = true
			}
		}
	}
	for _, t := range tasks {
		if t.State == downloader.StateCanceled {
			continue
		}
		a, ok := byID[t.Resource.AssetID]
		if !ok {
			a, ok = byURL[t.Resource.URL]
		}
		if !ok || !match(a, t.Resource) {
			continue
		}
		if t.State == downloader.StateCompleted {
			if indexed[t.ID] || a.SHA256() != emptyString && a.SHA256() != t.FinalSHA256 {
				continue
			}
		}
		out[a] = append(out[a], assetStatus{t.ID, t.State, t.Path, t.Resource.Size, t.CompletedAt, t.Error == network.ErrNoRange.Error()})
	}
	return out
}

func (v *desktopShell) observeAssets(page string, release func() github.Release, assets func() []github.Asset) func(github.Asset) assetStatus {
	states := ui.NewMemoFunc(func() map[github.Asset]assetMatches {
		if v.page.Get() != page {
			return nil
		}
		return releaseStatuses(release(), assets(), v.tasks.Get(), v.cards.Get())
	}, func(a, b map[github.Asset]assetMatches) bool {
		return maps.EqualFunc(a, b, slices.Equal[assetMatches])
	})
	missing := ui.NewSignalFunc(map[string]bool{}, maps.Equal[map[string]bool, map[string]bool])
	// A history record can outlive the task and the local file. Never stat paths
	// on the UI thread or on every progress update.
	if v.background != nil && v.post != nil {
		var revision int
		ui.OnCleanup(func() { revision++ })
		completed := ui.NewMemoFunc(func() []assetStatus {
			if v.page.Get() != page {
				return nil
			}
			var files []assetStatus
			for _, a := range assets() {
				for _, st := range states.Get()[a] {
					if st.state == downloader.StateCompleted {
						files = append(files, st)
					}
				}
			}
			return files
		}, slices.Equal[[]assetStatus])
		ui.WatchFunc(func() []assetStatus {
			// A reload can return identical metadata after a local file changed.
			if v.page.Get() != page {
				return nil
			}
			release()
			return completed.Get()
		}, func(files, _ []assetStatus) {
			revision++
			current := revision
			if len(files) == emptyCount {
				missing.Set(nil)
				return
			}
			v.background(func() {
				gone := make(map[string]bool)
				for _, st := range files {
					info, err := os.Stat(st.path)
					if os.IsNotExist(err) || err == nil && (!info.Mode().IsRegular() || st.bytes >= emptyBytes && info.Size() != st.bytes) {
						gone[st.id] = true
					}
				}
				v.post(func() {
					if revision == current {
						missing.Set(gone)
					}
				})
			})
		}, nil)
	}
	return func(a github.Asset) assetStatus {
		return states.Get()[a].best(missing.Get())
	}
}

func (st assetStatus) available() bool { return st.state == emptyString || st.state == keyAssetMissing }

func (v *desktopShell) selectionBar(visible, selected func() []github.Asset, checks func() map[github.Asset]*ui.Signal[bool], submit func([]github.Asset)) {
	picked := ui.NewMemoFunc(selected, nil)
	allChecked := func() bool {
		rows := visible()
		return len(rows) > emptyCount && !slices.ContainsFunc(rows, func(a github.Asset) bool { return !checks()[a].Get() })
	}
	ui.Row().Style(rowStyle, s.Padding(dip0, dip10, dip0, dip0), s.Shrink(dip0)).Children(func() {
		ui.Button(func() string {
			if allChecked() {
				return v.tr(keyClearVisible)()
			}
			return v.tr(keySelectVisible)()
		}).Style(assetSecondary, assetActionStyle).Disabled(func() bool { return len(visible()) == emptyCount }).OnClick(func() {
			value := !allChecked()
			for _, a := range visible() {
				checks()[a].Set(value)
			}
		})
		ui.Text(func() string {
			var total int64
			key := keySelectionSize
			for _, a := range picked.Get() {
				if a.Size < emptyBytes || a.Size > math.MaxInt64-total {
					key = keySelectionUnknown
					continue
				}
				total += a.Size
			}
			return fmt.Sprintf(v.tr(key)(), len(picked.Get()), size(total))
		}).Style(captionStyle, s.FontWeight(s.Medium), s.MinWidth(dip0), s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
		hidden := func() int {
			n := len(picked.Get())
			for _, a := range visible() {
				if checks()[a].Get() {
					n--
				}
			}
			return n
		}
		ui.Text(func() string { return fmt.Sprintf(v.tr(keyHiddenPicked)(), hidden()) }).Hidden(func() bool { return hidden() <= emptyCount }).Style(captionStyle, s.TextColor(accentText), s.SingleLine(true), s.Shrink(flexUnit)).TooltipTruncated()
		space()
		ui.Text(func() string { return fmt.Sprintf(v.tr(keyTaskFree)(), size(int64(v.volume.Get().Available))) }).Hidden(func() bool { return v.volume.Get().Total == emptyBytes }).Style(captionStyle, s.SingleLine(true), s.Shrink(dip0))
		v.ioAction(keyDownload, v.tr(keyDownloadSelected), func() { submit(picked.Get()) }).Disabled(func() bool { return len(picked.Get()) == emptyCount }).Style(primaryStyle, assetActionStyle)
	})
}

func (v *desktopShell) assetAction(status func() assetStatus, download func(), button s.Attr) {
	ui.DynamicOn(status, func(st assetStatus) {
		if st.state != emptyString {
			label := st.state
			if label == downloader.StateCompleted {
				label = keyAssetDownloaded
			}
			_, ink, fill := taskAppearance(st.state)
			ui.Text(func() string {
				text := v.tr(label)()
				if st.state == downloader.StateDownloading || st.state == downloader.StatePaused || st.state == downloader.StateVerifying {
					for _, t := range v.tasks.Get() {
						if t.ID == st.id {
							if percent, ok := taskProgress(t); ok {
								return text + fmt.Sprintf(paddedPercentFormat, int(percent))
							}
							break
						}
					}
				}
				return text
			}).Style(badgeStyle(ink, fill), s.Shrink(dip0))
		}
		switch st.state {
		case downloader.StateCompleted:
			v.ioAction(iconFolder, v.tr(keyOpenDir), func() { v.showFile(st.path) }).Style(assetSecondary, assetActionStyle)
		case downloader.StateFailed, downloader.StatePaused:
			label := keyResume
			if st.state == downloader.StateFailed {
				label = keyAssetRetry
				if st.restart {
					label = keyRestartDownload
				}
			}
			v.ioButton(v.tr(label), func() {
				v.showDownloads()
				if label == keyRestartDownload {
					v.restartDownload(st.id)
				} else {
					v.resume(st.id)
				}
			}).Style(assetSecondary, assetActionStyle)
		case emptyString, keyAssetMissing:
			v.ioAction(keyDownload, v.tr(keyDownload), download).Style(button, assetActionStyle)
		default:
			ui.Button(v.tr(keyViewTask)).Style(assetSecondary, assetActionStyle).OnClick(func() { v.showDownloads() })
		}
	})
}
