package ui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	accountTab          = "github_account"
	keyAccountConnect   = "account_connect"
	keyAccountReconnect = "account_reconnect"
	keyStarsImport      = "stars_import"
	accountNoID         = 0
)

type accountUI struct {
	state          *ui.Signal[auth.Snapshot]
	avatar         *ui.Signal[*ui.Bitmap]
	quota          *ui.Signal[network.Quota]
	busy           *ui.Signal[bool]
	source, dialog *ui.Signal[*starDialog]
	draft          string
}

func (v *desktopShell) initAccount() {
	v.account = accountUI{
		avatar: ui.NewSignal[*ui.Bitmap](nil),
		state:  ui.NewSignal(auth.Snapshot{Status: auth.Unconfigured}), quota: ui.NewSignal(network.Quota{}),
		busy:   ui.NewSignal(false),
		source: ui.NewSignal[*starDialog](nil), dialog: ui.NewSignal[*starDialog](nil),
	}
	a := &v.account
	v.syncAccount()
	ui.Watch(v.clock.Get, func(_, _ time.Time) { v.syncAccount() })
	ui.Watch(v.page.Get, func(_, _ string) { a.source.Set(nil) })
	ui.Watch(a.dialog.Get, func(next, old *starDialog) {
		if old == nil {
			return
		}
		old.stop()
		if next == nil && old.saving.Peek() {
			// Keep the preview open while Escape cancels the current batch.
			a.dialog.Set(old)
			return
		}
		if next == nil {
			old.restoreFocus()
		}
	})
	ui.DialogFor(a.dialog, func(d *starDialog, panel ui.Element) { d.render(panel) })
}

// Watch the cause, not the card snapshots. Closing a toast must silence the
// current outage even as the library refreshes or the user switches pages.
func (v *desktopShell) watchLibraryAuth() {
	ui.Watch(func() string {
		status := v.account.state.Get().Status
		if status == auth.ReauthRequired || status == auth.StorageError {
			return keyAccountPrefix + string(status)
		}
		if len(v.cards.Get()) != emptyCount && v.authPaused.Get() {
			return keyLibraryAuthRetry
		}
		return emptyString
	}, func(key, _ string) {
		if key == emptyString {
			v.window.CloseToast(libraryAuthEvent)
			return
		}
		toast := ui.Toast{ID: libraryAuthEvent, Type: fieldError, Title: v.tr(key)(), Timeout: accountToastTimeout}
		if key != keyLibraryAuthRetry && (v.page.Peek() != pageSettings || v.settingsTab.Peek() != accountTab) {
			toast.Action = v.tr(keyQuotaSettings)()
			toast.OnAction = func() { v.openSettings(accountTab) }
		}
		v.window.AddToast(toast)
	})
}

func (v *desktopShell) syncAccount() {
	if v.app == nil {
		return
	}
	a := &v.account
	now := v.app.Account.Snapshot()
	prev := a.state.Peek()
	if prev.ID != now.ID || prev.Active != now.Active || prev.Generation != now.Generation {
		a.avatar.Set(nil)
		if v.app.Library != nil {
			v.app.Library.Notify()
		}
		if v.window != nil {
			v.window.CloseToast(libraryQuotaEvent)
		}
	}
	a.state.Set(now)
	if now.Active && v.app.Network != nil {
		a.quota.Set(v.app.Network.Quota(now.ID))
	} else {
		a.quota.Set(network.Quota{})
	}
	d := a.dialog.Peek()
	if d == nil {
		d = a.source.Peek()
	}
	if d != nil {
		if d.personal && d.generation != now.Generation {
			d.invalidate()
		} else if !now.Active {
			d.mine.Set(false)
		}
	}
}

func accountMessage(err error) string {
	switch {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, auth.ErrSwitch), errors.Is(err, auth.ErrStorage), errors.Is(err, auth.ErrChanged):
		return emptyString
	case errors.Is(err, auth.ErrCleanup):
		return keyAccountCleanup
	case errors.Is(err, auth.ErrClient):
		return keyOAuthClientRejected
	case errors.Is(err, auth.ErrBrowser):
		return keyAccountBrowser
	case errors.Is(err, auth.ErrCallback):
		return keyAccountCallback
	case errors.Is(err, auth.ErrDenied):
		return keyAccountDenied
	case errors.Is(err, context.DeadlineExceeded):
		return keyAccountTimeout
	case errors.Is(err, auth.ErrScope), errors.Is(err, auth.ErrToken), errors.Is(err, auth.ErrIdentity):
		return keyAccountInvalid
	case errors.Is(err, network.ErrBudget):
		return keyStarsLimit
	default:
		return keyAccountFailed
	}
}

func (v *desktopShell) accountFeedback(err error) {
	if key := accountMessage(err); key != emptyString {
		v.toastError(keyAccountFailed, v.tr(key)())
	} else if err == nil {
		v.window.CloseToast(keyAccountFailed)
	}
}

func (v *desktopShell) accountAction(action func(*auth.Service) error) {
	a := &v.account
	if v.app == nil || v.app.Account == nil || a.busy.Peek() {
		return
	}
	v.window.CloseToast(keyAccountFailed)
	a.busy.Set(true)
	v.work(func() {
		err := action(v.app.Account)
		if err == nil && v.app.Account.Snapshot().Active {
			v.app.Wake()
		}
		v.post(func() {
			a.busy.Set(false)
			v.syncAccount()
			v.accountFeedback(err)
		})
	})
}

func (v *desktopShell) accountSettings() {
	a := &v.account
	type session struct {
		id         int64
		generation uint64
	}
	ui.DynamicOn(func() session {
		state := a.state.Get()
		if state.Active && v.page.Get() == pageSettings && v.settingsTab.Get() == accountTab {
			return session{state.ID, state.Generation}
		}
		return session{}
	}, func(target session) {
		if target.id == unsetID || v.app == nil || v.app.Network == nil || a.avatar.Peek() != nil {
			return
		}
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		v.background(func() {
			data, err := v.app.AccountAvatar(ctx, target.id)
			if err != nil || ctx.Err() != nil {
				return
			}
			pic, err := ui.DecodeBitmap(data)
			if err != nil {
				return
			}
			v.post(func() {
				state := a.state.Peek()
				if ctx.Err() == nil && state.Active && state.ID == target.id && state.Generation == target.generation {
					a.avatar.Set(pic)
				}
			})
		})
	})
	// Do not rebuild the controls when only the remaining quota changes.
	ui.DynamicOn(a.state.Get, func(state auth.Snapshot) {
		pending := state.PendingLogin != emptyString && state.Status != auth.Exchanging
		waiting := state.Status == auth.Authorizing || state.Status == auth.Exchanging
		status := keyAccountPrefix + string(state.Status)
		switch state.Status {
		case auth.ReauthRequired:
			status = keyAccountNeedsReconnect
		case auth.StorageError:
			status = keyAccountStorageUnavailable
		}
		ui.Column().Style(panelStyle, s.Padding(dip18), s.Gap(dip16)).Children(func() {
			line(func() {
				if state.Login != emptyString {
					ui.DynamicOn(a.avatar.Get, func(pic *ui.Bitmap) {
						ui.Avatar(state.Login, pic).Style(s.Width(dip40), s.Height(dip40), s.Radius(dip20), s.Background(navSelectionColor), s.TextColor(accentText))
					})
				} else {
					ui.Box().Style(s.Width(dip40), s.Height(dip40), s.Radius(dip20), s.Background(navSelectionColor), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(icons.Must(iconGitHub)).Style(s.Width(dip24), s.Height(dip24))
					})
				}
				ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
					title := func() string {
						if state.Login != emptyString {
							return atSign + state.Login
						}
						return githubName
					}
					ui.Text(title).Style(headingStyle, s.SingleLine(true)).TooltipTruncated()
					ui.Text(v.tr(status)).Style(captionStyle, s.Width(s.Fill))
				})
				if waiting || state.Status == auth.Refreshing {
					ui.Spinner().Label(v.tr(status))
				} else if state.Active && !pending {
					ui.Button(v.tr(keyAccountSwitch)).Style(controlStyle).Disabled(a.busy).OnClick(v.connectGitHub)
				}
			})
			if state.Active {
				preferenceDivider()
				line(func() {
					ui.Text(v.tr(keyAccountQuota)).Style(labelStyle)
					space()
					ui.Text(func() string {
						q := a.quota.Get()
						if q.Reset.IsZero() {
							return v.tr(keyAccountUnknown)()
						}
						return fmt.Sprintf(v.tr(keyAccountBalance)(), q.Remaining, q.Limit, q.Reset.Local().Format(clockLayout))
					}).Style(bodyStyle)
				})
			}
			if state.Status == auth.Disconnected || state.Status == auth.ReauthRequired {
				ui.Text(v.tr(keyAccountPrivacy)).Style(captionStyle, s.Width(s.Fill))
			}
			if pending {
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyAccountCandidate)(), state.PendingLogin) }).Style(bodyStyle, s.Width(s.Fill))
			}
			if state.CleanupFailed {
				ui.Text(v.tr(keyAccountCleanupPending)).Style(captionStyle, s.Width(s.Fill), s.TextColor(s.Palette.Warning)).Tooltip(v.tr(keyAccountCleanup))
			}
			if state.Active && !waiting && !pending && state.Status != auth.SessionOnly {
				return
			}
			ui.Row().Style(rowStyle).Children(func() {
				accept := func(session bool) {
					v.accountAction(func(service *auth.Service) error { return service.Accept(v.ctx, session) })
				}
				cancel := func() {
					if v.app != nil {
						v.app.Account.Cancel()
						v.syncAccount()
					}
				}
				switch {
				case waiting:
					if state.CanReopen {
						ui.Button(v.tr(keyAccountReopen)).Style(controlStyle).OnClick(func() { v.accountFeedback(v.app.Account.Reopen(mygo.Shell.OpenExternal)) })
					}
					ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(cancel)
				case pending:
					key := keyAccountSwitch
					if state.Status == auth.StorageError {
						key = keyAccountSave
					}
					ui.Button(v.tr(key)).Style(primaryStyle).Disabled(a.busy).OnClick(func() { accept(false) })
					if state.Status == auth.StorageError {
						ui.Button(v.tr(keyAccountOnce)).Style(controlStyle).Disabled(a.busy).OnClick(func() { accept(true) })
					}
					ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(a.busy).OnClick(cancel)
				default:
					if !state.Active {
						key := keyAccountConnect
						if state.ID != accountNoID {
							key = keyAccountReconnect
						}
						v.ioButton(v.tr(key), v.connectGitHub).Style(primaryStyle).Disabled(func() bool {
							return a.busy.Get() || state.Status == auth.Unconfigured
						})
					}
					if state.Status == auth.SessionOnly {
						ui.Button(v.tr(keyAccountSave)).Style(controlStyle).Disabled(a.busy).OnClick(func() { accept(false) })
					}
				}
			})
		})
		if state.ID != unsetID && !waiting && !pending {
			ui.Column().Style(panelStyle).Children(func() {
				v.settingRow(keyAccountRemote, func() {
					v.ioButton(v.tr(keyAccountManage), func() {
						v.accountAction(func(service *auth.Service) error { return service.Manage(mygo.Shell.OpenExternal) })
					}).Style(controlStyle).Disabled(a.busy)
				})
				preferenceDivider()
				v.settingRow(keyAccountLocal, func() {
					v.ioButton(v.tr(keyAccountDisconnect), func() { v.accountAction(func(service *auth.Service) error { return service.Disconnect(v.ctx) }) }).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(a.busy)
				})
			})
		}
	})
}

func (v *desktopShell) connectGitHub() {
	lang := v.language.Peek()
	v.accountAction(func(service *auth.Service) error { return service.Connect(v.ctx, lang, mygo.Shell.OpenExternal) })
}

const (
	atSign     = "@"
	githubName = "GitHub"
	iconGitHub = "github"
)
