package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	keyRelayAdd          = "relay_add"
	keyRelayEdit         = "relay_edit"
	keyRelayModify       = "relay_modify"
	keyRelayDelete       = "relay_delete"
	keyRelayDeleteNow    = "relay_delete_now"
	keyRelayAddress      = "relay_address"
	keyRelayFormat       = "relay_format"
	keyRelayFull         = "relay_full"
	keyRelayPath         = "relay_path"
	keyRelayQuery        = "relay_query"
	keyRelayQueryHint    = "relay_query_hint"
	keyRelayQueryKey     = "relay_query_key"
	keyRelayQueryInvalid = "relay_query_invalid"
	relayTemplateEnd     = "}"
	keyRelayEnable       = "relay_enable"
	keyRelayNotice       = "relay_notice"
	keyRelayPreview      = "relay_preview"
	keyRelayInvalid      = "relay_invalid"
	keyRelayDuplicate    = "relay_duplicate"
	keyBuiltinDuplicate  = "relay_builtin_duplicate"
	keyRelayLabel        = "relay_label"
	keyRelayAutoName     = "relay_auto_name"
	keyRelayExample      = "relay_example"
	keyRelayWhenOn       = "relay_when_on"
	keyRelayAddressHint  = "relay_address_hint"
	keyRelayWrongURL     = "relay_wrong_url"
	keyRelayPassed       = "relay_passed"
	relayExample         = "https://mirror.example.com/"
	keyRelayUnsupported  = "relay_unsupported"
	keyRelayRemoved      = "relay_removed"
	keyRelaySave         = "relay_save"
	keyRelayTest         = "relay_test"
)

// Each opening owns one draft. Closing discards edits and test feedback.
func (v *desktopShell) relayEditor() func(network.RelayChoice) {
	open := ui.NewSignal(false)
	var original network.RelayChoice

	ui.Dialog(open, func(panel ui.Element) {
		item := original
		name := ui.NewSignal(item.Name)
		address := ui.NewSignal(emptyString)
		mode := ui.NewSignal(network.RelayURL)
		query := ui.NewSignal(network.DefaultRelayQueryKey)
		setEndpoint := func(ep network.RelayEndpoint) {
			address.Set(ep.Base())
			mode.Set(ep.Format)
			if ep.Format == network.RelayQuery {
				query.Set(ep.Query)
			}
		}
		enabled := ui.NewSignal(item.Enabled)
		editing := item.ID != emptyString
		title := keyRelayAdd
		if editing {
			title = keyRelayEdit
			setEndpoint(item.Endpoint)
			if item.Name == item.Endpoint.Host {
				name.Set(emptyString)
			}
		}
		removing := ui.NewSignal(false)
		busy := ui.NewSignal(false)
		message := ui.NewSignal(emptyString)
		disabled := func() bool { return busy.Get() || v.saving.Get() }
		type parsedAddress struct {
			network.RelayEndpoint
			issue string
		}
		draft := ui.NewMemo(func() parsedAddress {
			raw := strings.TrimSpace(address.Get())
			if raw == emptyString {
				raw = relayExample
			}
			ep, err := network.ParseRelayEndpoint(raw, mode.Get())
			switch {
			case ep.Host == githubHost || strings.Contains(raw, githubBaseURL):
				return parsedAddress{issue: keyRelayWrongURL}
			case err != nil:
				return parsedAddress{issue: keyRelayInvalid}
			case network.IsFixedRelayEndpoint(ep):
				return parsedAddress{issue: keyBuiltinDuplicate}
			case ep.Format == network.RelayQuery:
				ep.Query = strings.TrimSpace(query.Get())
				if !network.ValidRelayQueryKey(ep.Query) {
					return parsedAddress{issue: keyRelayQueryInvalid}
				}
			}
			return parsedAddress{RelayEndpoint: ep}
		})
		hasAddress := func() bool { return strings.TrimSpace(address.Get()) != emptyString }
		unavailable := func() bool { return disabled() || !hasAddress() || draft.Get().issue != emptyString }
		changed := func() {
			v.window.CloseToast(keyRelayInvalid)
			v.window.CloseToast(keyCheckFailed)
			message.Set(emptyString)
			removing.Set(false)
			if editing && enabled.Peek() && (!hasAddress() || draft.Get().RelayEndpoint != item.Endpoint) {
				enabled.Set(false)
			}
		}
		closeForm := func() { open.Set(false) }
		save := func(remove bool) {
			p := v.prefs.Peek()
			p.Relays = slices.Clone(p.Relays)
			pos := slices.IndexFunc(p.Relays, func(c network.RelayChoice) bool { return c.ID == item.ID })
			if editing && pos < firstIndex {
				return
			}
			if remove {
				p.Relays = slices.Delete(p.Relays, pos, pos+indexStep)
			} else {
				ep := draft.Get().RelayEndpoint
				label := strings.TrimSpace(name.Peek())
				if label == emptyString {
					label = ep.Host
				}
				next := item.Edit(label, ep, enabled.Peek())
				if editing {
					p.Relays[pos] = next
				} else {
					p.Relays = append(p.Relays, next)
				}
				if err := network.ValidateRelays(p.Relays); err != nil {
					if errors.Is(err, network.ErrDuplicateRelay) {
						v.toastError(keyRelayInvalid, v.tr(keyRelayDuplicate)())
					} else {
						v.toastError(keyRelayInvalid, v.tr(keyRelayInvalid)())
					}
					return
				}
			}
			v.savePreferencesThen(p, closeForm)
		}
		test := func() {
			ep := draft.Get().RelayEndpoint
			busy.Set(true)
			v.window.CloseToast(keyCheckFailed)
			v.work(func() {
				err := v.app.Network.ProbeRelayDraft(v.ctx, ep)
				v.post(func() {
					busy.Set(false)
					switch {
					case err == nil:
						message.Set(keyRelayPassed)
					case errors.Is(err, network.ErrRelayRange):
						message.Set(keyRelayUnsupported)
					case network.IsProxyFailure(err), network.TLSReason(err) != emptyString:
						v.toastError(keyCheckFailed, errorText(v.language.Peek(), err, false))
					default:
						v.toastError(keyCheckFailed, v.tr(keyRelayTestFailed)())
					}
				})
			})
		}
		panel.Style(s.Width(dip680), s.MaxWidth(dip680), s.Padding(dip28), s.Gap(dip16), hairline, s.Background(s.Palette.Surface), s.Radius(dip20))
		if !v.window.Preferences().ReduceMotion {
			panel.Style(detailMotion)
		}
		line(func() {
			ui.Text(v.tr(title)).Style(dialogTitleStyle, flexible)
			iconButton(iconClose, v.tr(keyCancel), closeForm)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(dip16), s.Align(s.Start)).Children(func() {
			ui.Column().Style(flexible, s.Gap(dip8)).Children(func() {
				ui.Text(v.tr(keyRelayAddress)).Style(labelStyle)
				ui.TextInput(address).Placeholder(func() string { return fmt.Sprintf(v.tr(keyRelayExample)(), relayExample) }).Label(v.tr(keyRelayAddress)).Style(searchStyle, s.Width(s.Fill)).Disabled(disabled).OnChange(func() {
					raw := strings.TrimSpace(address.Peek())
					if strings.HasSuffix(raw, relayTemplateEnd) {
						if ep, err := network.ParseRelayEndpoint(raw, mode.Peek()); err == nil {
							setEndpoint(ep)
						}
					}
					changed()
				})
				ui.Text(v.tr(keyRelayAddressHint)).Style(captionStyle, s.Width(s.Fill))
			})
			ui.Column().Style(s.Width(dip200), s.Gap(dip8)).Children(func() {
				ui.Text(v.tr(keyRelayLabel)).Style(labelStyle)
				ui.TextInput(name).Placeholder(func() string {
					if ep := draft.Get(); hasAddress() && ep.issue == emptyString {
						return ep.Host
					}
					return v.tr(keyRelayAutoName)()
				}).Label(v.tr(keyRelayLabel)).Style(searchStyle, s.Width(s.Fill)).Disabled(disabled)
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(dip8)).Children(func() {
			ui.Text(v.tr(keyRelayFormat)).Style(labelStyle)
			ui.Row().Role(ui.RoleTabList).Label(v.tr(keyRelayFormat)).FocusGroup(ui.Horizontal).Style(recessed, s.Width(s.Fill), s.Padding(dip4), s.Gap(dip4), s.Radius(dip12)).Children(func() {
				tab := func(format network.RelayFormat, key string) {
					selected := func() bool { return mode.Get() == format }
					ui.Button(v.tr(key)).Role(ui.RoleTab).AccessSelected(selected).Style(downloadTabStyle, flexible, s.Radius(dip8), selectedPill(selected)).Disabled(disabled).OnClick(func() {
						if mode.Peek() != format {
							mode.Set(format)
							changed()
						}
					})
				}
				tab(network.RelayURL, keyRelayFull)
				tab(network.RelayPath, keyRelayPath)
				tab(network.RelayQuery, keyRelayQuery)
			})
			disclosure(func() bool { return mode.Get() == network.RelayQuery }, s.Gap(dip0), func() {
				line(func() {
					ui.Text(v.tr(keyRelayQueryKey)).Style(labelStyle)
					ui.TextInput(query).Label(v.tr(keyRelayQueryKey)).Style(searchStyle, s.Width(dip200)).Disabled(disabled).OnChange(changed)
					ui.Text(v.tr(keyRelayQueryHint)).Style(captionStyle, flexible)
				})
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(dip16), s.Gap(dip8), s.Radius(dip12), s.Background(s.Palette.SurfaceHover)).Children(func() {
			ui.Text(v.tr(keyRelayPreview)).Style(labelStyle)
			ui.Text(func() string {
				ep := draft.Get()
				if ep.issue != emptyString {
					return v.tr(ep.issue)()
				}
				return ep.Preview()
			}).Style(captionStyle, s.Width(s.Fill), s.MaxLines(dip3), s.Dynamic(func() s.Attr {
				if draft.Get().issue != emptyString {
					return s.TextColor(s.Palette.Danger)
				}
				return s.TextColor(s.Palette.Text)
			})).Selectable().TooltipTruncated()
		})
		line(func() {
			enableLabel := func() string {
				if !v.fallback.Get() {
					return v.tr(keyRelayWhenOn)()
				}
				return v.tr(keyRelayEnable)()
			}
			preferenceSwitch(enabled).Label(enableLabel).Disabled(disabled)
			ui.Column().Style(flexible, s.Gap(dip2)).Children(func() {
				ui.Text(enableLabel).Style(bodyStyle)
				ui.Text(v.tr(keyRelayNotice)).Style(captionStyle, s.Width(s.Fill))
			})
		})
		ui.Show(func() bool { return message.Get() != emptyString }, func() {
			ui.Text(func() string { return v.tr(message.Get())() }).Style(captionStyle, s.Dynamic(func() s.Attr {
				if message.Get() == keyRelayPassed {
					return s.TextColor(s.Palette.Success)
				}
				return s.TextColor(s.Palette.Danger)
			}))
		})
		line(func() {
			if editing {
				ui.Button(func() string {
					if removing.Get() {
						return v.tr(keyRelayDeleteNow)()
					}
					return v.tr(keyRelayDelete)()
				}).Style(settingsAction, s.TextColor(s.Palette.Danger)).Disabled(disabled).OnClick(func() {
					if removing.Peek() {
						save(true)
					} else {
						removing.Set(true)
					}
				})
			}
			space()
			v.ioButton(func() string {
				if busy.Get() {
					return v.tr(keyChecking)()
				}
				return v.tr(keyRelayTest)()
			}, test).Style(settingsAction).Disabled(unavailable)
			v.ioButton(v.tr(keyRelaySave), func() { save(false) }).Style(primaryStyle, s.Height(dip32), s.FontSize(fontSize13)).Disabled(unavailable)
		})
	})
	return func(item network.RelayChoice) { original = item; open.Set(true) }
}
