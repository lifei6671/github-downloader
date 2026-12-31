package ui

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type assetStatus struct {
	id, state, path string
	bytes           int64
	completedAt     time.Time
	restart         bool
	digest          string
	copies          *assetMatches
}

type assetMatches []assetStatus

// The task controls retry and progress. Only a completed, present copy
// supplies the path for the file manager, even during a later attempt.
func (matches assetMatches) best(checks *assetFileChecks) assetStatus {
	pending, saved := matches.taskAndCopy(checks)
	if pending.state != emptyString {
		pending.path = saved.path
		return pending
	}
	return saved
}

func (matches assetMatches) taskAndCopy(checks *assetFileChecks) (pending, saved assetStatus) {
	var unreadable assetStatus
	var missing bool
	for _, st := range matches {
		if st.state != downloader.StateCompleted {
			if pending.state == emptyString {
				pending = st
			}
			continue
		}
		if checks != nil {
			if checks.unreadable.Has(st.id) {
				if unreadable.state == emptyString || st.completedAt.After(unreadable.completedAt) {
					unreadable = st
				}
				continue
			}
			if checks.missing.Has(st.id) {
				missing = true
				continue
			}
		}
		if saved.state == emptyString || st.completedAt.After(saved.completedAt) {
			saved = st
		}
	}
	// A sharing violation is not evidence that the file disappeared. Prefer
	// a readable copy, otherwise retain the download record until rechecked.
	if saved.state == emptyString {
		if unreadable.state != emptyString {
			saved = unreadable
		} else if missing {
			saved.state = keyAssetMissing
		}
	}
	return pending, saved
}

func historyDigest(h store.History) string {
	return cmp.Or(h.FinalSHA256, h.SHA256, h.ExpectedSHA256)
}

func historyResource(repoID int64, h store.History) downloader.Resource {
	source := h.DigestSource
	if h.FinalSHA256 == emptyString && h.SHA256 == emptyString {
		// A catalog checksum alone cannot prove an official metadata edit.
		source = emptyString
	}
	return downloader.Resource{
		RepositoryID: repoID, Tag: h.Tag, AssetID: h.AssetID, ReleaseID: h.ReleaseID, URL: h.OriginalURL,
		UpdatedAt: h.UpdatedAt, SHA256: historyDigest(h), DigestSource: source, Size: h.Size,
	}
}

func historyStatus(h store.History) assetStatus {
	return assetStatus{id: h.TaskID, state: downloader.StateCompleted, path: h.Path, bytes: h.Size, completedAt: h.CompletedAt, digest: historyDigest(h)}
}

// The recent version may differ from the displayed release. Only other
// copies of that exact attachment are eligible if the latest copy moved.
func recentCopies(c library.Card) assetMatches {
	last := c.Last()
	files := assetMatches{historyStatus(last)}
	if last.AssetID == unsetID && last.OriginalURL == emptyString {
		return files
	}
	want := historyResource(c.RepositoryID, last)
	for _, h := range c.History[singleItem:] {
		if h.Tag == last.Tag && want.SameAsset(historyResource(c.RepositoryID, h)) {
			files = append(files, historyStatus(h))
		}
	}
	return files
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
	repositoryID := releaseRepositoryID(r, cards)
	match := func(a github.Asset, res downloader.Resource, digest string) bool {
		if want := a.CatalogSHA256; want != emptyString && !strings.EqualFold(want, digest) {
			return false
		}
		return app.ReleaseResource(repositoryID, r, a).SameAsset(res)
	}
	for _, c := range cards {
		if !matchesReleasePath(&c, r.Owner+pathSlash+r.Repo, r.RepositoryID) {
			continue
		}
		for _, h := range c.History {
			a, ok := byID[h.AssetID]
			if !ok {
				a, ok = byURL[h.OriginalURL]
			}
			if !ok {
				continue
			}
			res := historyResource(c.RepositoryID, h)
			if match(a, res, res.SHA256) {
				saved := historyStatus(h)
				// A later official lookup can supply the checksum missing from
				// an old record. Use it for this attachment only.
				saved.digest = cmp.Or(saved.digest, a.SHA256())
				out[a] = append(out[a], saved)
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
		if !ok {
			continue
		}
		var digest string
		if t.State == downloader.StateCompleted {
			digest = t.FileDigest()
			if indexed[t.ID] || a.SHA256() != emptyString && !strings.EqualFold(a.SHA256(), digest) || !match(a, t.Resource, digest) {
				continue
			}
		} else {
			item := downloader.Selection{Resource: app.ReleaseResource(repositoryID, r, a), ExpectedSHA256: a.CatalogSHA256}
			if !item.MatchesPending(t) {
				continue
			}
		}
		out[a] = append(out[a], assetStatus{id: t.ID, state: t.State, path: t.Path, bytes: t.Resource.Size, completedAt: t.CompletedAt, restart: t.Error == network.ErrNoRange.Error(), digest: digest})
	}
	return out
}

func (v *desktopShell) observeAssetMatches(page string, release func() github.Release, assets func() []github.Asset) func() map[github.Asset]assetMatches {
	states := ui.NewMemoFunc(func() map[github.Asset]assetMatches {
		if v.page.Get() != page {
			return nil
		}
		files := assets()
		if len(files) == emptyCount {
			return nil
		}
		r, cards := release(), v.cards.Get()
		if page == pageMarket {
			if entry, ok := v.market.removedDownloads.Get()[r.RepositoryID]; ok && !slices.ContainsFunc(cards, func(c library.Card) bool { return c.RepositoryID == r.RepositoryID }) {
				cards = []library.Card{{Entry: entry}}
			}
		}
		return releaseStatuses(r, files, v.tasks.Get(), cards)
	}, func(a, b map[github.Asset]assetMatches) bool {
		return maps.EqualFunc(a, b, slices.Equal[assetMatches])
	})
	// A history record can outlive the task and the local file. Never stat paths
	// on the UI thread or on every progress update.
	if v.background != nil && v.post != nil {
		active := v.window.WindowActive()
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
			files := completed.Get()
			if len(files) == emptyCount || !active.Get() {
				return nil
			}
			return files
		}, func(files, _ []assetStatus) {
			if len(files) != emptyCount {
				v.inspectAssetFiles(files, false)
			}
		}, nil)
	}
	return states.Get
}

// Keep a stable set of candidate paths for a second check at click time.
func (matches assetMatches) status(checks *assetFileChecks) assetStatus {
	st := matches.best(checks)
	if st.state == downloader.StateCompleted || st.path != emptyString {
		st.copies = &matches
	}
	return st
}

func (v *desktopShell) observeAssets(page string, release func() github.Release, assets func() []github.Asset) func(github.Asset) assetStatus {
	states := v.observeAssetMatches(page, release, assets)
	current := ui.NewMemoFunc(func() map[github.Asset]assetStatus {
		statuses := make(map[github.Asset]assetStatus, len(states()))
		for a, matches := range states() {
			statuses[a] = matches.status(&v.assetFiles)
		}
		return statuses
	}, nil)
	return func(a github.Asset) assetStatus { return current.Get()[a] }
}

// Cards, details and the picker can observe the same completed task.
// A slow result must not overwrite a newer check from another view.
type assetFileChecks struct {
	missing, unreadable, rechecking *ui.Set[string]
	pending                         map[string]uint64
	digests                         map[string]string
	serial                          uint64
	copies                          downloader.LocalFiles
}

// Admission has just verified these exact completed tasks. Discard earlier
// outstanding results so a stale negative cannot hide a restored copy.
func (checks *assetFileChecks) restored(ids []string) {
	for _, id := range ids {
		delete(checks.pending, id)
		checks.rechecking.Delete(id)
		checks.missing.Delete(id)
		checks.unreadable.Delete(id)
	}
}

func (v *desktopShell) inspectAssetFiles(files assetMatches, reveal bool) {
	checks := &v.assetFiles
	checks.serial++
	current := checks.serial
	// A recent-download lookup may only have the size. Keep the digest
	// already observed for the same completed task in the attachment list.
	files = slices.Clone(files)
	for n, st := range files {
		if st.state == downloader.StateCompleted {
			if st.digest != emptyString {
				checks.digests[st.id] = st.digest
			} else {
				files[n].digest = checks.digests[st.id]
			}
			checks.pending[st.id] = current
			if checks.missing.PeekHas(st.id) {
				checks.rechecking.Add(st.id)
			}
		}
	}
	run := v.background
	copies := &checks.copies
	if v.app != nil && v.app.Downloads != nil {
		copies = &v.app.Downloads.Files
	}
	if reveal {
		run = v.work
	}
	run(func() {
		if reveal {
			slices.SortStableFunc(files, func(a, b assetStatus) int { return b.completedAt.Compare(a.completedAt) })
		}
		gone := make(map[string]bool)
		unreadable := make(map[string]bool)
		var newest assetStatus
		var failure error
		for _, st := range files {
			if st.state != downloader.StateCompleted {
				continue
			}
			ok, err := copies.Matches(v.ctx, st.path, st.bytes, st.digest)
			if err != nil {
				failure = err
				unreadable[st.id] = true
				continue
			}
			gone[st.id] = !ok
			if reveal && ok {
				newest = st
				break
			}
		}
		v.post(func() {
			for _, st := range files {
				if checks.pending[st.id] != current {
					continue
				}
				delete(checks.pending, st.id)
				checks.rechecking.Delete(st.id)
				if missing, ok := gone[st.id]; ok {
					checks.missing.Set(st.id, missing)
					checks.unreadable.Delete(st.id)
				} else if unreadable[st.id] {
					checks.missing.Delete(st.id)
					checks.unreadable.Add(st.id)
				}
			}
			if reveal && newest.path == emptyString {
				key := keyAssetMissing
				if failure != nil {
					key = keyFileFailed
				}
				v.toastError(key, v.tr(key)())
			}
		})
		if reveal && newest.path != emptyString {
			mygo.Shell.ShowItemInFolder(newest.path)
		}
	})
}

// A compact version represents every attachment of the displayed release.
func (v *desktopShell) compactOpensDetails(matches map[github.Asset]assetMatches) bool {
	for _, copies := range matches {
		if !copies.best(&v.assetFiles).available() {
			return true
		}
		for _, candidate := range copies {
			if v.assetFiles.rechecking.Has(candidate.id) {
				return true
			}
		}
	}
	return false
}

func (st assetStatus) available() bool { return st.state == emptyString || st.state == keyAssetMissing }

func (v *desktopShell) withAdmission(status func(github.Asset) assetStatus) func(github.Asset) assetStatus {
	return func(file github.Asset) assetStatus {
		st := status(file)
		if v.admitting.Has(file.ID) && st.canStart() && st.state != downloader.StateCompleted {
			st.state = keyWaitingIo
		}
		return st
	}
}

func (st assetStatus) recommendedAction() (label, icon string) {
	switch st.state {
	case downloader.StateCompleted:
		return keyDownloadAgain, iconRestart
	case downloader.StateFailed:
		return st.resumeLabel(), iconRestart
	case downloader.StatePaused:
		return keyResume, keyDownload
	default:
		return keyMarketDownload, keyDownload
	}
}

func (st assetStatus) canEnqueue() bool {
	return st.available() || st.state == downloader.StateCompleted
}

func (st assetStatus) canStart() bool {
	return st.canEnqueue() || st.state == downloader.StateFailed || st.state == downloader.StatePaused
}

func (v *desktopShell) selectionBar(visible, selected func() []github.Asset, checks func() map[github.Asset]*ui.Signal[bool], status func(github.Asset) assetStatus, submit func([]github.Asset)) {
	secondary, primary := detailHeaderAction, detailPrimaryButton
	picked := ui.NewMemoFunc(selected, nil)
	// Queued files lose their checkmarks. Keep the submitted selection until
	// the user selects more files or this batch has no unfinished work.
	last := ui.NewSignalFunc([]github.Asset(nil), nil)
	batch := ui.NewMemoFunc(func() map[string]bool {
		if len(picked.Get()) != emptyCount || len(last.Get()) == emptyCount {
			return nil
		}
		ids := make(map[string]bool)
		active := false
		for _, a := range last.Get() {
			st := status(a)
			if st.state == downloader.StateQueued || taskMatches(st.state, keyActive) {
				active = true
			} else if st.state != downloader.StateCompleted {
				continue
			}
			ids[st.id] = true
		}
		if !active {
			return nil
		}
		return ids
	}, maps.Equal[map[string]bool, map[string]bool])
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
		}).Style(secondary).Disabled(func() bool { return len(visible()) == emptyCount }).OnClick(func() {
			value := !allChecked()
			for _, a := range visible() {
				checks()[a].Set(value)
			}
		})
		ui.Text(func() string {
			if n := len(batch.Get()); n > emptyCount {
				return fmt.Sprintf(v.tr(keyTotalTasks)(), n)
			}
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
		v.inlineDownload(func() progressSample {
			ids := batch.Get()
			if len(ids) == emptyCount {
				return progressSample{}
			}
			return transferSample(v.tasks.Get(), func(t downloader.Task) bool { return ids[t.ID] })
		}, inlineAsset, nil, func() {
			v.ioAction(keyDownload, v.tr(keyDownloadSelected), func() {
				last.Set(picked.Get())
				submit(picked.Get())
			}).Disabled(func() bool { return len(picked.Get()) == emptyCount }).Style(primary)
		})
	})
}

func (v *desktopShell) resumeReleaseAsset(r github.Release, asset github.Asset, st assetStatus) {
	pick := v.releaseSelection(r, asset)
	if !app.RequiresMarketValidation(pick.Resource) {
		v.resumeAsset(st)
		return
	}
	view := v.cardView
	if v.admitting.PeekHas(asset.ID) {
		return
	}
	v.admitting.Add(asset.ID)
	v.work(func() {
		err := v.app.CheckSnapshotResume(v.ctx, view, pick, st.id)
		v.post(func() {
			v.admitting.Delete(asset.ID)
			if err == nil {
				v.resumeAsset(st)
			}
		})
		if err != nil {
			v.report(err)
		}
	})
}

func (st assetStatus) resumeLabel() string {
	if st.state == downloader.StatePaused {
		return keyResume
	}
	if st.restart {
		return keyRestartDownload
	}
	return keyAssetRetry
}

func (v *desktopShell) resumeAsset(st assetStatus) {
	if st.state == downloader.StateFailed && st.restart {
		v.restartDownload(st.id)
	} else {
		v.resume(st.id)
	}
}

type assetSurface uint8

const (
	assetQuery assetSurface = iota
	assetDetail
	assetQuick
)

func (v *desktopShell) assetAction(status func() assetStatus, download func(), resume func(assetStatus), button s.Attr, surface assetSurface) {
	detail := surface != assetQuick
	secondary := s.Of(assetSecondary, assetActionStyle)
	if detail {
		secondary = detailHeaderAction
	}
	ui.DynamicOn(status, func(st assetStatus) {
		if st.state == keyWaitingIo {
			ui.Row().Style(inlineAsset, s.Align(s.Center), s.Justify(s.Center), s.Gap(dip6)).Busy(true).Children(func() {
				ui.Spinner().Style(s.Width(dip16), s.Height(dip16)).Label(v.tr(keyWaitingIo))
				ui.Text(v.tr(keyWaitingIo)).Style(captionStyle)
			})
			return
		}
		if detail && st.copies != nil && (st.state == downloader.StateQueued || taskMatches(st.state, keyActive)) {
			v.openAttachment(*st.copies, secondary)
		}
		if st.state == downloader.StateResolving {
			ui.Text(func() string {
				for _, t := range v.transfers() {
					if t.ID == st.id {
						return v.resolvingStep(t)
					}
				}
				return emptyString
			}).Style(captionStyle, s.MaxWidth(dip164), s.SingleLine(true)).TooltipTruncated()
		}
		if taskMatches(st.state, keyActive) {
			v.inlineDownload(func() progressSample {
				return transferSample(v.transfers(), func(t downloader.Task) bool { return t.ID == st.id })
			}, inlineAsset, nil, nil)
			return
		}
		badge := func(state string) s.Attr {
			_, ink, fill := taskAppearance(state)
			return s.Of(badgeStyle(ink, fill), s.When(func() bool { return detail }, s.BorderWidth(float32(dip0))))
		}
		if st.copies != nil && (st.state == downloader.StateCompleted || st.state == downloader.StateFailed || st.state == downloader.StatePaused) {
			if surface == assetQuery {
				ui.Text(v.tr(keyAssetDownloaded)).Style(badge(downloader.StateCompleted))
			} else {
				v.ioButton(v.tr(keyAssetDownloaded), func() { v.inspectAssetFiles(*st.copies, true) }).Tooltip(v.tr(keyShowFile)).Style(quietButtonStyle, badge(downloader.StateCompleted))
			}
			if surface != assetQuick {
				v.openAttachment(*st.copies, secondary)
			}
		}
		if st.state != emptyString && st.state != downloader.StateCompleted {
			ui.Text(func() string {
				text := v.tr(st.state)()
				if st.state == downloader.StatePaused {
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
			}).Style(badge(st.state))
		}
		switch st.state {
		case downloader.StateCompleted:
			v.ioAction(iconFolder, v.tr(keyOpenDir), func() { v.inspectAssetFiles(*st.copies, true) }).Style(secondary)
		case downloader.StateFailed, downloader.StatePaused:
			v.ioButton(v.tr(st.resumeLabel()), func() { resume(st) }).Style(secondary)
		case emptyString, keyAssetMissing:
			v.ioAction(keyDownload, v.tr(keyDownload), download).Style(button)
		default:
			ui.Button(v.tr(keyViewTask)).Style(secondary).OnClick(func() { v.showDownloads() })
		}
	})
}

func (saved assetStatus) openTask(tasks []downloader.Task) downloader.Task {
	for _, t := range tasks {
		if t.ID == saved.id && t.Path == saved.path && t.State == downloader.StateCompleted {
			if t.FileDigest() == emptyString {
				t.FinalSHA256 = saved.digest
			}
			return t
		}
	}
	return downloader.Task{ID: saved.id, State: saved.state, Path: saved.path, Committed: saved.bytes, FinalSHA256: saved.digest}
}

func (v *desktopShell) openAttachment(copies assetMatches, secondary s.Attr) {
	v.feedbackAction(iconExternalLink, v.tr(keyOpenDownload), func(done func(string)) {
		// A retry may own the progress while an earlier copy is still usable.
		_, saved := copies.taskAndCopy(&v.assetFiles)
		task := saved.openTask(v.tasks.Peek())
		v.work(func() {
			err := v.openDownload(task)
			v.post(func() {
				if errors.Is(err, os.ErrNotExist) || errors.Is(err, app.ErrDownloadChanged) {
					v.inspectAssetFiles(copies, false)
				}
				v.fileActionResult(err, done)
			})
		})
	}).Style(secondary)
}
