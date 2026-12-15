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

const accountTab = "github_account"

type accountUI struct {
	state          *ui.Signal[auth.Snapshot]
	avatar         *ui.Signal[*ui.Bitmap]
	quota          *ui.Signal[network.Quota]
	message        *ui.Signal[string]
	busy           *ui.Signal[bool]
	source, dialog *ui.Signal[*starDialog]
	draft          string
}

func (v *desktopShell) initAccount() {
	v.account = accountUI{
		avatar: ui.NewSignal[*ui.Bitmap](nil),
		state:  ui.NewSignal(auth.Snapshot{Status: auth.Unconfigured}), quota: ui.NewSignal(network.Quota{}),
		message: ui.NewSignal(""), busy: ui.NewSignal(false),
		source: ui.NewSignal[*starDialog](nil), dialog: ui.NewSignal[*starDialog](nil),
	}
	a := &v.account
	v.syncAccount()
	ui.Watch(v.clock.Get, func(_, _ time.Time) { v.syncAccount() })
	ui.Watch(v.page.Get, func(_, _ string) { a.source.Set(nil) })
	ui.Watch(v.settingsTab.Get, func(_, _ string) {
		if a.choosing(pageSettings) {
			a.source.Set(nil)
		}
	})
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
		return ""
	case errors.Is(err, auth.ErrCleanup):
		return "account_cleanup"
	case errors.Is(err, auth.ErrClient):
		return "oauth_client_rejected"
	case errors.Is(err, auth.ErrBrowser):
		return "account_browser"
	case errors.Is(err, auth.ErrCallback):
		return "account_callback"
	case errors.Is(err, auth.ErrDenied):
		return "account_denied"
	case errors.Is(err, context.DeadlineExceeded):
		return "account_timeout"
	case errors.Is(err, auth.ErrScope), errors.Is(err, auth.ErrToken), errors.Is(err, auth.ErrIdentity):
		return "account_invalid"
	case errors.Is(err, network.ErrBudget):
		return "stars_limit"
	default:
		return "account_failed"
	}
}

func (v *desktopShell) accountAction(action func(*auth.Service) error) {
	a := &v.account
	if v.app == nil || v.app.Account == nil || a.busy.Peek() {
		return
	}
	a.message.Set("")
	a.busy.Set(true)
	v.work(func() {
		err := action(v.app.Account)
		if err == nil && v.app.Account.Snapshot().Active {
			v.app.Wake()
		}
		v.post(func() {
			a.busy.Set(false)
			v.syncAccount()
			a.message.Set(accountMessage(err))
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
		if target.id == 0 || v.app == nil || v.app.Network == nil || a.avatar.Peek() != nil {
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
		pending := state.PendingLogin != "" && state.Status != auth.Exchanging
		waiting := state.Status == auth.Authorizing || state.Status == auth.Exchanging
		status := "account_" + string(state.Status)
		ui.Column().Style(panelStyle, s.Padding(18), s.Gap(16)).Children(func() {
			line(func() {
				if state.Login != "" {
					ui.DynamicOn(a.avatar.Get, func(pic *ui.Bitmap) {
						ui.Avatar(state.Login, pic).Style(s.Width(40), s.Height(40), s.Radius(20), s.Background(navSelectionColor), s.TextColor(accentText))
					})
				} else {
					ui.Box().Style(s.Width(40), s.Height(40), s.Radius(20), s.Background(navSelectionColor), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(icons.Must("github")).Style(s.Width(24), s.Height(24))
					})
				}
				ui.Column().Style(flexible, s.Gap(4)).Children(func() {
					title := func() string {
						if state.Login != "" {
							return "@" + state.Login
						}
						return "GitHub"
					}
					ui.Text(title).Style(headingStyle, s.SingleLine(true)).TooltipTruncated()
					ui.Text(v.tr(status)).Style(captionStyle, s.Width(s.Fill))
				})
				if waiting || state.Status == auth.Refreshing {
					ui.Spinner().Label(v.tr(status))
				} else if state.Active && !pending {
					ui.Button(v.tr("account_switch")).Style(controlStyle).Disabled(a.busy).OnClick(v.connectGitHub)
				}
			})
			if state.Active {
				preferenceDivider()
				line(func() {
					ui.Text(v.tr("account_quota")).Style(labelStyle)
					space()
					ui.Text(func() string {
						q := a.quota.Get()
						if q.Reset.IsZero() {
							return v.tr("account_unknown")()
						}
						return fmt.Sprintf(v.tr("account_balance")(), q.Remaining, q.Limit, q.Reset.Local().Format("15:04"))
					}).Style(bodyStyle)
				})
			}
			if state.Status == auth.Disconnected || state.Status == auth.ReauthRequired {
				ui.Text(v.tr("account_privacy")).Style(captionStyle, s.Width(s.Fill))
			}
			if pending {
				ui.Text(func() string { return fmt.Sprintf(v.tr("account_candidate")(), state.PendingLogin) }).Style(bodyStyle, s.Width(s.Fill))
			}
			ui.Show(func() bool { return a.message.Get() != "" || state.CleanupFailed }, func() {
				ui.Text(func() string {
					if state.CleanupFailed {
						return v.tr("account_cleanup")()
					}
					return v.tr(a.message.Get())()
				}).Style(captionStyle, s.Width(s.Fill), s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(rowStyle).Hidden(func() bool { return a.choosing(pageSettings) }).Children(func() {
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
						ui.Button(v.tr("account_reopen")).Style(controlStyle).OnClick(func() { a.message.Set(accountMessage(v.app.Account.Reopen(mygo.Shell.OpenExternal))) })
					}
					ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(cancel)
				case pending:
					key := "account_switch"
					if state.Status == auth.StorageError {
						key = "account_save"
					}
					ui.Button(v.tr(key)).Style(primaryStyle).Disabled(a.busy).OnClick(func() { accept(false) })
					if state.Status == auth.StorageError {
						ui.Button(v.tr("account_once")).Style(controlStyle).Disabled(a.busy).OnClick(func() { accept(true) })
					}
					ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(a.busy).OnClick(cancel)
				default:
					if !state.Active && state.Status != auth.Unconfigured {
						key := "account_connect"
						if state.ID != 0 {
							key = "account_reconnect"
						}
						v.ioButton(v.tr(key), v.connectGitHub).Style(primaryStyle).Disabled(a.busy)
					}
					var importButton ui.Element
					importButton = v.ioAction(iconStar, v.tr("stars_import"), func() { v.openStars(importButton) }).Style(controlStyle)
					if state.Status == auth.SessionOnly {
						ui.Button(v.tr("account_save")).Style(controlStyle).Disabled(a.busy).OnClick(func() { accept(false) })
					}
				}
			})
			v.starSourceForm(pageSettings)
		})
		if state.ID != 0 && !waiting && !pending {
			ui.Column().Style(panelStyle).Children(func() {
				v.settingRow("account_remote", func() {
					v.ioButton(v.tr("account_manage"), func() {
						v.accountAction(func(service *auth.Service) error { return service.Manage(mygo.Shell.OpenExternal) })
					}).Style(controlStyle).Disabled(a.busy)
				})
				preferenceDivider()
				v.settingRow("account_local", func() {
					v.ioButton(v.tr("account_disconnect"), func() { v.accountAction(func(service *auth.Service) error { return service.Disconnect(v.ctx) }) }).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(a.busy)
				})
			})
		}
	})
}

func (v *desktopShell) connectGitHub() {
	lang := v.language.Peek()
	v.accountAction(func(service *auth.Service) error { return service.Connect(v.ctx, lang, mygo.Shell.OpenExternal) })
}
