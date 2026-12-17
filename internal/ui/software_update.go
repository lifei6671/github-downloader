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
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyInstallUpdate     = "install_update"
	keyCheckingSelf      = "checking_self"
	keyUpdateVersion     = "update_version"
	keyUpdateHint        = "update_hint"
	keyViewUpdate        = "view_update"
	keyUpdateInstalling  = "update_installing"
	keyUpdateBackground  = "update_background"
	keyUpdateRetry       = "update_retry"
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
	offer                               *ui.Signal[*mygo.Update]
	open                                *ui.Signal[bool]
	checking, installing, ready, failed *ui.Signal[bool]
	percent                             *ui.Signal[int]
	cancelTimer                         func()
	check                               func(context.Context) (*mygo.Update, error)
	install                             func(*mygo.Update, context.Context, func(int64, int64)) error
}

func newSoftwareUpdates() softwareUpdates {
	return softwareUpdates{
		offer: ui.NewSignal[*mygo.Update](nil), open: ui.NewSignal(false),
		checking: ui.NewSignal(false), installing: ui.NewSignal(false), ready: ui.NewSignal(false),
		failed: ui.NewSignal(false), percent: ui.NewSignal(noProgress),
		check: mygo.Updater.Check, install: (*mygo.Update).Install,
	}
}

func (u *softwareUpdates) available() bool { return u.offer.Get() != nil }
func (u *softwareUpdates) busy() bool      { return u.checking.Get() || u.installing.Get() || u.ready.Get() }

func (v *desktopShell) startSoftwareUpdates() {
	if version := mygo.Updater.RolledBack(); version != emptyString {
		v.toastError(updateResultEvent, fmt.Sprintf(v.tr(keyUpdateRollback)(), version))
	}
	v.scheduleSoftwareCheck(softwareUpdateSeconds8 * time.Second)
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
		ctx, cancel := context.WithTimeout(v.ctx, softwareUpdateSeconds25*time.Second)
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
			if old := u.offer.Peek(); old == nil || offer == nil || old.Version != offer.Version {
				u.failed.Set(false)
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
	v.window.CloseToast(updateResultEvent)
	u.percent.Set(noProgress)
	u.failed.Set(false)
	u.installing.Set(true)
	v.work(func() {
		ctx, cancel := context.WithTimeout(v.ctx, softwareUpdateMinutes30*time.Minute)
		defer cancel()
		var last time.Time
		var lastTotal int64
		err := u.install(offer, ctx, func(n, total int64) {
			// MyGo starts a new download if a delta cannot be applied. Don't
			// leave the completed patch's percentage on the full archive.
			if total <= emptyBytes || total == lastTotal && n != total && time.Since(last) < delayMillis250*time.Millisecond {
				return
			}
			last, lastTotal = time.Now(), total
			percent := min(percentScale, int(float64(n)/float64(total)*percentScale))
			v.post(func() { u.percent.Set(percent) })
		})
		v.app.RecordEvent(keyInstallUpdate, err)
		v.post(func() {
			u.installing.Set(false)
			if err != nil {
				u.failed.Set(true)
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

func (v *desktopShell) softwareCheckButton() {
	u := &v.updates
	v.feedbackButton(func() string {
		if u.checking.Get() {
			return v.tr(keyCheckingSelf)()
		}
		return v.tr(keyCheckSelf)()
	}, v.checkSoftware).Style(primaryStyle, s.Height(dip36), s.Radius(dip10), s.FontSize(fontSize12), s.Shrink(dip0), s.Dynamic(func() s.Attr {
		if v.language.Get() == languageEnglish {
			return s.Width(dip170)
		}
		return s.Width(dip118)
	})).Disabled(u.checking)
}

func updateVersion(offer *mygo.Update) string {
	return versionPrefix + strings.TrimPrefix(offer.Version, versionPrefix)
}

func (v *desktopShell) softwareUpdateRow() {
	u := &v.updates
	ui.Row().Style(rowStyle, s.MinHeight(dip64), s.Padding(dip12, dip14), s.Radius(dip12), s.Background(navSelectionColor)).Children(func() {
		icon := s.Of(s.Width(dip20), s.Height(dip20), s.TextColor(accentText))
		ui.Show(u.ready.Get, func() { ui.Icon(icons.Must(iconCheckboxCircle)).Style(icon) },
			func() { ui.Icon(icons.Must(keyDownload)).Style(icon) })
		ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
			ui.Text(func() string {
				if offer := u.offer.Get(); offer != nil {
					return fmt.Sprintf(v.tr(keyUpdateVersion)(), updateVersion(offer))
				}
				return emptyString
			}).Style(labelStyle, s.FontWeight(s.Semibold), s.TextColor(accentText), s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			ui.Show(u.installing.Get, func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(dip4), s.Radius(dip2), s.Background(separatorColor)).Children(func() {
					ui.Box().Style(s.Height(dip4), s.Radius(dip2), s.Background(accentText), s.Dynamic(func() s.Attr {
						return s.Width(s.Percent(float32(u.percent.Get())))
					}))
				})
			}, func() {
				ui.Text(func() string {
					switch {
					case u.ready.Get():
						return v.tr(keyUpdateReady)()
					case u.failed.Get():
						return v.tr(keyUpdateRetry)()
					default:
						return v.tr(keyUpdateHint)()
					}
				}).Style(captionStyle, s.Width(s.Fill), s.MaxLines(dip2)).TooltipTruncated()
			})
		})
		ui.Button(v.tr(keyViewUpdate)).Style(quietButtonStyle, s.TextColor(accentText), s.FontSize(fontSize13), s.Height(dip36), s.Padding(dip0, dip10), s.Shrink(dip0)).
			Disabled(u.checking).OnClick(func() { u.open.Set(true) })
		v.updateAction()
	})
}

func (v *desktopShell) updateAction() {
	u := &v.updates
	ui.Button(func() string {
		switch {
		case u.ready.Get():
			return v.tr(keyRestartUpdate)()
		case u.installing.Get():
			if u.percent.Get() >= percentScale {
				return v.tr(keyUpdateInstalling)()
			}
			return fmt.Sprintf(v.tr(keyInstallingUpdate)(), u.percent.Get())
		case u.failed.Get():
			return v.tr(keyAssetRetry)()
		default:
			return v.tr(keyInstallUpdate)()
		}
	}).Style(primaryStyle, s.Height(dip36), s.FontSize(fontSize13), s.Shrink(dip0), s.Dynamic(func() s.Attr {
		if v.language.Get() == languageEnglish {
			return s.Width(dip146)
		}
		return s.Width(dip112)
	})).
		Disabled(func() bool { return u.installing.Get() || u.checking.Get() }).OnClick(func() {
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
}

func (v *desktopShell) updateDialog() {
	u := &v.updates
	closeDialog := func() { u.open.Set(false) }
	ui.Dialog(u.open, func(panel ui.Element) {
		offer := u.offer.Peek()
		panel.Style(v.readingDialog(detailMotion))
		line(func() {
			ui.Text(v.tr(keyReleaseNotes)).Style(dialogTitleStyle)
			ui.Text(updateVersion(offer)).Style(badgeStyle(accentText, navSelectionColor), s.MinWidth(dip0)).TooltipTruncated()
			space()
			iconButton(iconClose, v.tr(keyReleaseClose), closeDialog)
		})
		scrollView().Style(v.readingBody(dip136)).Children(func() {
			if strings.TrimSpace(offer.Notes) == emptyString {
				ui.Text(v.tr(keyNoUpdateNotes)).Style(captionStyle)
			} else {
				v.markdownNotes(func() string { return offer.Notes })
			}
		})
		line(func() {
			space()
			dialogActions(func() {
				ui.Button(func() string {
					if u.installing.Get() {
						return v.tr(keyUpdateBackground)()
					}
					return v.tr(keyUpdateLater)()
				}).Style(controlStyle).OnClick(closeDialog).AutoFocus()
			}, v.updateAction)
		})
	})
}

const (
	softwareUpdateMinutes30 = 30
	softwareUpdateSeconds8  = 8
	softwareUpdateSeconds25 = 25
)
