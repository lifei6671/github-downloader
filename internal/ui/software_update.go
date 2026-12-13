package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	keyInstallUpdate     = "install_update"
	keyInstallingUpdate  = "installing_update"
	keyRestartUpdate     = "restart_update"
	keyRestartAfterTasks = "restart_after_tasks"
	keyUpdateReady       = "update_ready"
	keyUpdatesDisabled   = "updates_disabled"
	keyUpdateFailed      = "update_failed"
	keyInstallFailed     = "install_failed"
	keyUpdateRollback    = "update_rollback"
	keyUpdateBadge       = "update_badge"
	keyNoUpdateNotes     = "no_update_notes"
	keyUpdateLater       = "update_later"
)

type softwareUpdates struct {
	offer                       *ui.Signal[*mygo.Update]
	open                        *ui.Signal[bool]
	checking, installing, ready *ui.Signal[bool]
	percent                     *ui.Signal[int]
	cancelTimer                 func()
	check                       func(context.Context) (*mygo.Update, error)
	install                     func(*mygo.Update, context.Context, func(int64, int64)) error
}

func newSoftwareUpdates() softwareUpdates {
	return softwareUpdates{
		offer: ui.NewSignal[*mygo.Update](nil), open: ui.NewSignal(false),
		checking: ui.NewSignal(false), installing: ui.NewSignal(false), ready: ui.NewSignal(false), percent: ui.NewSignal(0),
		check: mygo.Updater.Check, install: (*mygo.Update).Install,
	}
}

func (u *softwareUpdates) available() bool { return u.offer.Get() != nil }
func (u *softwareUpdates) busy() bool      { return u.checking.Get() || u.installing.Get() || u.ready.Get() }

func (v *desktopShell) startSoftwareUpdates() {
	if version := mygo.Updater.RolledBack(); version != emptyString {
		v.toastError(updateResultEvent, fmt.Sprintf(v.tr(keyUpdateRollback)(), version))
	}
	v.scheduleSoftwareCheck(8 * time.Second)
}

func (v *desktopShell) scheduleSoftwareCheck(delay time.Duration) {
	v.updates.cancelTimer = v.window.After(delay, func() { v.checkSoftware(nil) })
}

// Manual checks bypass the daily cache and share one in-flight operation
// with scheduled checks. A failed refresh leaves the last offer visible.
func (v *desktopShell) checkSoftware(done func(string)) {
	u := &v.updates
	// Don't change the version being reviewed under an open dialog.
	if u.busy() || u.open.Peek() {
		if done == nil && !u.ready.Peek() {
			v.scheduleSoftwareCheck(time.Hour)
		}
		return
	}
	if u.cancelTimer != nil {
		u.cancelTimer()
		u.cancelTimer = nil
	}
	automatic := done == nil
	if !automatic {
		v.window.CloseToast(updateResultEvent)
	}
	u.checking.Set(true)
	v.work(func() {
		ctx, cancel := context.WithTimeout(v.ctx, 25*time.Second)
		defer cancel()
		var offer *mygo.Update
		delay, err := v.app.CheckSoftware(ctx, automatic, func(ctx context.Context) error {
			var err error
			offer, err = u.check(ctx)
			return err
		})
		v.app.RecordEvent(eventCheckUpdate, err)
		v.post(func() {
			u.checking.Set(false)
			v.scheduleSoftwareCheck(delay)
			if err != nil {
				if !automatic {
					v.toastError(updateResultEvent, v.updateError(err))
				}
				return
			}
			u.offer.Set(offer)
			if !automatic && offer == nil {
				done(keyUpToDate)
			}
		})
	})
}

// Never put a signed redirect URL or an internal installer error in a toast.
func (v *desktopShell) updateError(err error) string {
	var status *network.StatusError
	var transport *url.Error
	switch {
	case errors.Is(err, mygo.ErrUpdatesDisabled):
		return v.tr(keyUpdatesDisabled)()
	case errors.As(err, &status), errors.As(err, &transport), errors.Is(err, network.ErrBudget), errors.Is(err, context.DeadlineExceeded):
		return errorText(v.language.Get(), err, true)
	default:
		return v.tr(keyUpdateFailed)()
	}
}

func (v *desktopShell) installSoftware() {
	u := &v.updates
	offer := u.offer.Peek()
	if offer == nil || u.busy() {
		return
	}
	u.percent.Set(0)
	u.installing.Set(true)
	v.work(func() {
		ctx, cancel := context.WithTimeout(v.ctx, 30*time.Minute)
		defer cancel()
		var last time.Time
		var lastTotal int64
		err := u.install(offer, ctx, func(n, total int64) {
			// MyGo starts a new download if a delta cannot be applied. Don't
			// leave the completed patch's percentage on the full archive.
			if total <= 0 || total == lastTotal && n != total && time.Since(last) < 250*time.Millisecond {
				return
			}
			last, lastTotal = time.Now(), total
			percent := min(100, int(float64(n)/float64(total)*100))
			v.post(func() { u.percent.Set(percent) })
		})
		v.app.RecordEvent(keyInstallUpdate, err)
		v.post(func() {
			u.installing.Set(false)
			if err != nil {
				v.toastError(updateResultEvent, v.tr(keyInstallFailed)())
				return
			}
			u.ready.Set(true)
			if u.cancelTimer != nil {
				u.cancelTimer()
				u.cancelTimer = nil
			}
		})
	})
}

func (v *desktopShell) softwareUpdateButton() {
	u := &v.updates
	label := func() string {
		switch {
		case u.ready.Get():
			return v.tr(keyUpdateReady)()
		case u.installing.Get():
			return v.updateProgress()
		case u.available():
			return v.tr(keyUpdateAvailable)()
		default:
			return v.tr(keyCheckSelf)()
		}
	}
	v.feedbackButton(label, func(done func(string)) {
		if u.available() {
			u.open.Set(true)
			return
		}
		v.checkSoftware(done)
	}).Style(primaryStyle, s.Height(36), s.Radius(10), s.FontSize(12), s.Shrink(0), s.Dynamic(func() s.Attr {
		if v.language.Get() == languageEnglish {
			return s.Width(170)
		}
		return s.Width(118)
	})).Disabled(u.checking)
}

func (v *desktopShell) updateProgress() string {
	return fmt.Sprintf(v.tr(keyInstallingUpdate)(), v.updates.percent.Get())
}

func (v *desktopShell) updateDialog() {
	u := &v.updates
	closeDialog := func() { u.open.Set(false) }
	ui.Dialog(u.open, func(panel ui.Element) {
		offer := u.offer.Peek()
		panel.Style(v.readingDialog(detailMotion))
		line(func() {
			ui.Text(v.tr(keyReleaseNotes)).Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.Text(versionPrefix+strings.TrimPrefix(offer.Version, versionPrefix)).Style(badgeStyle(accentText, navSelectionColor), s.MinWidth(0)).TooltipTruncated()
			space()
			iconButton(iconClose, v.tr(keyReleaseClose), closeDialog)
		})
		ui.ScrollView().Style(v.readingBody(136)).Children(func() {
			if strings.TrimSpace(offer.Notes) == emptyString {
				ui.Text(v.tr(keyNoUpdateNotes)).Style(captionStyle)
			} else {
				v.markdownNotes(func() string { return offer.Notes })
			}
		})
		line(func() {
			space()
			ui.Button(v.tr(keyUpdateLater)).Style(controlStyle).OnClick(closeDialog)
			ui.Button(func() string {
				if u.ready.Get() {
					return v.tr(keyRestartUpdate)()
				}
				if u.installing.Get() {
					return v.updateProgress()
				}
				return v.tr(keyInstallUpdate)()
			}).Style(primaryStyle, s.MinWidth(120)).Disabled(u.installing).OnClick(func() {
				if !u.ready.Peek() {
					v.installSoftware()
					return
				}
				if v.app.Downloads.HasWork() {
					v.toastError(updateResultEvent, v.tr(keyRestartAfterTasks)())
					return
				}
				mygo.App.Relaunch()
			})
		})
	})
}
