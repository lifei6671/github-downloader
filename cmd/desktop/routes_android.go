package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	prefixExample        = "https://example.com/"
	proxyExample         = "https://proxy.example.com:8443"
	officialDomain       = "github.com"
	addressRadius        = 10
	channelAddressHeight = 32
	channelDotSize       = 6
)

func channelMode(pref app.Preferences) app.MobileChannel {
	for _, r := range pref.Relays {
		if r.Enabled {
			if network.IsCustomRelay(r.ID) {
				return app.PrefixChannel
			}
			return app.BuiltinChannels
		}
	}
	return app.DirectChannel
}

func (p *phone) channelOptions() (func() string, func()) {
	pref := p.app.Preferences()
	enabled := ui.NewSignal(p.app.Network.FallbackEnabled())
	selected := ui.NewSignal(channelMode(pref))
	summary := func() string {
		if !enabled.Get() {
			return p.tr(labelDirectChoice)
		}
		switch selected.Get() {
		case app.PrefixChannel:
			return p.tr(labelPrefix)
		case app.BuiltinChannels:
			return p.tr(labelBuiltins)
		default:
			return p.tr(labelDirectChoice)
		}
	}
	open := func() {
		p.pushSettings(labelChannels, func(ctx context.Context, w *mygo.Window) {
			on := ui.NewSignal(enabled.Get())
			official := ui.NewSignal(pref.AssetOrder[first] != network.ThirdParty)
			mode := ui.NewSignal(selected.Get())
			input := ui.NewSignal(emptyString)
			saving := ui.NewSignal(false)
			for _, r := range pref.Relays {
				if network.IsCustomRelay(r.ID) {
					input.Set(r.Endpoint.Base())
				}
			}
			dirty := false
			var writes settingWrites
			var restore func()
			save := func() {
				dirty = false
				active, kind := on.Get(), mode.Get()
				draft := pref
				if active {
					draft.AssetOrder = network.DefaultAssetOrder()
					if official.Get() {
						draft.AssetOrder = network.AssetOrder{network.PreferredIP, network.SystemDNS, network.ThirdParty}
					}
					if err := draft.SetMobileChannel(kind, input.Get()); err != nil {
						if writes.reject() {
							restore()
						}
						if errors.Is(err, network.ErrDuplicateRelay) {
							p.actionError(p.tr(labelBuiltinDuplicate))
						} else {
							p.actionError(p.tr(labelBadPrefix))
						}
						return
					}
				}
				writes.start()
				saving.Set(true)
				p.saveSetting(labelChannels, func(d *app.Preferences, m *app.MobileSettings) {
					m.Fallback = active
					if active {
						d.CopyRelaySettings(draft)
						d.AssetOrder = draft.AssetOrder
					}
				}, func(ok bool) {
					if ok {
						if active {
							pref = draft
							selected.Set(kind)
						}
						enabled.Set(active)
					}
					if writes.finish(ok) && ctx.Err() == nil && !dirty {
						restore()
					}
					saving.Set(writes.pending != first)
				})
			}
			resetOn := watchChange(on, save)
			resetMode := watchChange(mode, func() {
				if mode.Get() == app.PrefixChannel && input.Get() == emptyString {
					dirty = true
					return
				}
				save()
			})
			resetOfficial := watchChange(official, save)
			resetInput := watchChange(input, func() { dirty = true })
			restore = func() {
				resetOn(enabled.Get())
				resetMode(selected.Get())
				resetOfficial(pref.AssetOrder[first] != network.ThirdParty)
				prefix := emptyString
				for _, r := range pref.Relays {
					if network.IsCustomRelay(r.ID) {
						prefix = r.Endpoint.Base()
					}
				}
				resetInput(prefix)
				dirty = false
			}
			finish := func() {
				if dirty {
					dirty = false
					save()
				}
			}
			w.OnClosed(finish)
			settingsTopRule()
			ui.CheckboxBase(on).Label(p.tr(labelRelay)).Style(line, settingPanel, panelPress, s.PaddingY(pad), s.MarginBottom(gap)).Children(func() {
				ui.Column().Style(flex).Children(func() {
					ui.Text(p.tr(labelRelay)).Style(settingTitle, s.FontWeight(s.Semibold))
					ui.Text(p.tr(labelRelayHint)).Style(settingHint)
				})
				settingCheck(on)
			})
			p.channelPicker(on, mode, input, finish)
			p.relayRefreshButton(ctx, saving)
			ui.Show(func() bool { return on.Get() && mode.Get() != app.DirectChannel }, func() {
				ui.Show(func() bool { return mode.Get() == app.BuiltinChannels }, func() {
					testing := ui.NewSignal(false)
					probe, passed := p.checkButton(labelProbeChannel, testing)
					probe.Disabled(func() bool { return testing.Get() || saving.Get() }).OnClick(func() {
						testing.Set(true)
						go func() {
							err := p.app.Network.ProbeRelay(ctx, network.BuiltinRelayID)
							mygo.RunOnMain(func() {
								if ctx.Err() != nil {
									return
								}
								testing.Set(false)
								if !on.Get() || mode.Get() != app.BuiltinChannels {
									return
								}
								if err != nil {
									p.actionError(p.failureMessage(err, labelProbeFailed))
								} else {
									passed()
								}
							})
						}()
					})
				}, func() {
					testing := ui.NewSignal(false)
					probe, passed := p.checkButton(labelProbeChannel, testing)
					probe.Disabled(func() bool { return testing.Get() || strings.TrimSpace(input.Get()) == emptyString }).OnClick(func() {
						address := input.Get()
						ep, err := network.ParseRelayEndpoint(address, network.RelayURL)
						if err != nil || ep.Format != network.RelayURL {
							p.actionError(p.tr(labelBadPrefix))
							return
						}
						if network.IsFixedRelayEndpoint(ep) {
							p.actionError(p.tr(labelBuiltinDuplicate))
							return
						}
						testing.Set(true)
						go func() {
							err := p.app.Network.ProbeRelayDraft(ctx, ep)
							mygo.RunOnMain(func() {
								if ctx.Err() != nil {
									return
								}
								testing.Set(false)
								if address != input.Get() || !on.Get() || mode.Get() != app.PrefixChannel {
									return
								}
								if err != nil {
									p.actionError(p.failureMessage(err, labelProbeFailed))
								} else {
									passed()
								}
							})
						}()
					})
				})
				ui.CheckboxBase(official).Label(p.tr(labelFirst)).Style(line, settingPanel, panelPress, s.PaddingY(pad)).Children(func() { ui.Text(p.tr(labelFirst)).Style(settingTitle, flex); settingCheck(official) })
				ui.Text(p.tr(labelRelayPrivacy)).Style(settingHint)

			})
		})
	}
	return summary, open
}

func (p *phone) relayRefreshButton(ctx context.Context, saving *ui.Signal[bool]) {
	busy := ui.NewSignal(false)
	disabled := func() bool { return busy.Get() || saving.Get() }
	confirmed, done := confirmation(busy)
	result := ui.NewSignal(emptyString)
	title := func() string {
		if busy.Get() {
			return p.tr(labelChecking)
		}
		if confirmed() {
			return p.tr(result.Get())
		}
		return p.tr(labelRelayRefresh)
	}
	ui.Column().Style(settingPanel).Children(func() {
		button(emptyString).Label(title).Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Disabled(disabled).OnClick(func() {
			busy.Set(true)
			go func() {
				err := p.app.RefreshRelays(ctx)
				status := p.app.RelayUpdateStatus()
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					if err != nil {
						p.actionError(p.tr(string(status.Result(err))))
						return
					}
					result.Set(string(status.Result(nil)))
					done()
				})
			}()
		}).Children(func() {
			ui.Text(title).ContentTransition(resultChange).Style(settingTitle, iconMotion)
		})
	})
}

func (p *phone) channelPicker(on *ui.Signal[bool], mode *ui.Signal[app.MobileChannel], input *ui.Signal[string], finish func()) {
	option := func(kind app.MobileChannel, key, hint string) {
		selected := func() bool { return mode.Get() == kind }
		ui.RadioBase(mode, kind).Label(p.tr(key)).Disabled(func() bool { return !on.Get() }).DimDisabled(false).Style(settingRow).Children(func() {
			ui.Column().Style(flex).Children(func() {
				ui.Text(p.tr(key)).Style(settingTitle)
				ui.Text(hint).Style(apkMetadata, s.SingleLine(false), s.TextColor(settingInk))
			})
			ui.Row().Style(s.Width(settingMarkSize), s.Height(settingMarkSize), s.Radius(pill), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
				if selected() {
					return s.Background(blue)
				}
				return s.Of(s.Background(canvas), s.BorderColor(settingOutline), s.BorderWidth(hairline))
			})).Children(func() {
				ui.Show(selected, func() {
					ui.Row().Style(s.Width(channelDotSize), s.Height(channelDotSize), s.Radius(pill), s.Background(onBlue))
				})
			})
		})
	}
	p.group(labelPickChannel, func() {
		ui.RadioGroup(func() {
			option(app.DirectChannel, labelDirectChoice, officialDomain)
			settingDivider()
			option(app.PrefixChannel, labelPrefix, p.tr(labelPrefixHint))
			settingDivider()
			option(app.BuiltinChannels, labelBuiltins, p.tr(labelBuiltinHint))
		}).Label(p.tr(labelPickChannel)).Style(s.Width(s.Fill), s.Gap(first))
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(segmentInset), s.MarginTop(segmentInset)).Children(func() {
		ui.Text(p.tr(labelPrefixAddress)).Style(settingHint, s.FontWeight(s.Medium), s.LineHeight(apkMonoLine), s.PaddingX(segmentInset))
		ui.TextInput(input).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).OnSubmit(finish).Label(p.tr(labelPrefixAddress)).Placeholder(prefixExample).
			ReadOnly(func() bool { return !on.Get() || mode.Get() != app.PrefixChannel }).
			Style(s.Width(s.Fill), s.MinHeight(channelAddressHeight), s.HitSlopY((touch-channelAddressHeight)/twoLines),
				s.PaddingY(smallGap), s.PaddingX(gap), s.Radius(gap), s.Background(panel),
				s.BorderColor(rule), s.BorderWidth(one), s.Focused(s.BorderColor(blue)),
				s.Font(apkMono), scaledFont(captionSize), s.TextColor(ink)).OnFocusLeave(finish)
	})

}

func (p *phone) proxyPage() {
	p.pushSettings(labelProxy, func(ctx context.Context, w *mygo.Window) {
		old, locked := p.app.ProxySettings()
		formatAddress := func() string {
			if old.Endpoint.Host == emptyString {
				return emptyString
			}
			return string(old.Endpoint.Scheme) + network.ProxyDelimiter + net.JoinHostPort(old.Endpoint.Host, old.Endpoint.Port)
		}
		address, username, password := ui.NewSignal(formatAddress()), ui.NewSignal(emptyString), ui.NewSignal(emptyString)
		enabled, auth := ui.NewSignal(old.Enabled), ui.NewSignal(old.Authenticate)
		busy, warning := ui.NewSignal(false), ui.NewSignal(locked)
		var passed func()
		revision := first
		dirty := false
		var writes settingWrites
		var restore func()
		reject := func(key string) {
			if writes.reject() && ctx.Err() == nil {
				restore()
			}
			p.actionError(p.tr(key))
		}
		changed := func() {
			dirty = true
			warning.Set(false)
			revision++
		}
		resetAddress := watchChange(address, changed)
		resetUser := watchChange(username, changed)
		resetPassword := watchChange(password, changed)
		run := func(save bool) {
			raw := strings.TrimSpace(address.Get())
			options := app.ProxySettings{Enabled: enabled.Get(), Authenticate: auth.Get()}
			var login network.ProxyLogin
			if save && raw == emptyString && !options.Enabled && !options.Authenticate {
				options = app.ProxySettings{}
			} else {
				ep, err := network.ParseProxy(raw)
				if err != nil {
					reject(labelProxyInvalid)
					return
				}
				options.Endpoint = ep
				if options.Authenticate {
					login = network.ProxyLogin{Username: username.Get(), Password: password.Get()}
					if login == (network.ProxyLogin{}) && (!old.Authenticate || ep != old.Endpoint) {
						reject(labelProxyCredentials)
						return
					}
				}
				if ep.Validate(login) != nil {
					reject(labelProxyCredentials)
					return
				}
			}
			if save {
				dirty = false
				if writes.pending == first && options == old && login == (network.ProxyLogin{}) {
					return
				}
				writes.start()
				p.post(func() {
					err := p.app.SaveProxy(context.Background(), options, login)
					p.configure()
					actual, unavailable := p.app.ProxySettings()
					mygo.RunOnMain(func() {
						old, locked = actual, unavailable
						p.proxyEnabled.Set(actual.Enabled)
						rollback := writes.finish(err == nil)
						if err != nil {
							p.actionError(p.tr(labelProxySaveFailed))
						}
						if ctx.Err() != nil || writes.pending != first || dirty {
							return
						}
						if rollback {
							restore()
						} else {
							resetUser(emptyString)
							resetPassword(emptyString)
							warning.Set(locked)
						}
					})
				})
				return
			}
			busy.Set(true)
			tested := revision
			go func() {
				err := p.app.TestProxy(ctx, options, login)
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					if tested != revision {
						return
					}
					if err != nil {
						p.actionError(p.failureMessage(err, labelProxyError))
					} else {
						passed()
					}
				})
			}()
		}
		finish := func() {
			if dirty {
				dirty = false
				run(true)
			}
		}
		resetEnabled := watchChange(enabled, func() {
			changed()
			finish()
		})
		resetAuth := watchChange(auth, func() {
			changed()
			if auth.Get() {
				// Credentials are a pair. Do not apply an empty pair while
				// the user is still filling the newly revealed fields.
				if !old.Authenticate {
					return
				}
			} else {
				resetUser(emptyString)
				resetPassword(emptyString)
			}
			finish()
		})
		restore = func() {
			resetEnabled(old.Enabled)
			resetAuth(old.Authenticate)
			resetAddress(formatAddress())
			resetUser(emptyString)
			resetPassword(emptyString)
			warning.Set(locked)
			dirty = false
		}
		w.OnClosed(finish)
		p.group(labelProxy, func() {
			p.setting(diagnosticIcon, labelEnableProxy, nil, nil, enabled)
			settingDivider()
			ui.TextInput(address).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).OnSubmit(finish).ReadOnly(busy.Get).Label(p.tr(labelProxy)).Placeholder(proxyExample).Style(s.Width(s.Fill), s.MinHeight(touch), s.Radius(addressRadius)).OnFocusLeave(finish)
			ui.Text(p.tr(labelProxyHint)).Style(muted, s.PaddingY(gap))
			settingDivider()
			p.setting(shieldIcon, labelAuthenticate, nil, nil, auth)
			ui.Show(auth.Get, func() {
				ui.Column().Style(s.Width(s.Fill)).OnFocusLeave(finish).Children(func() {
					ui.TextInput(username).Capitalize(ui.CapitalizeNone).Autocorrect(false).ReadOnly(busy.Get).Label(p.tr(labelUser)).Placeholder(p.tr(labelUser)).Style(s.Width(s.Fill), s.MinHeight(touch))
					ui.TextInput(password).OnSubmit(finish).Password(true).ReadOnly(busy.Get).Label(p.tr(labelPassword)).Placeholder(p.tr(labelPassword)).Style(s.Width(s.Fill), s.MinHeight(touch))
				})
				ui.Text(p.tr(labelAuthHint)).Style(muted, s.PaddingY(gap))
			})
		})
		reportLocked := func() {
			if warning.Peek() {
				p.actionError(p.tr(labelProxyLocked))
			}
		}
		reportLocked()
		ui.Watch(warning.Get, func(bool, bool) { reportLocked() })
		var test ui.Element
		test, passed = p.checkButton(labelTestProxy, busy)
		test.Disabled(busy.Get).OnClick(func() { run(false) })
	})
}

func (p *phone) diagnosticRow(ctx context.Context) func() {
	var stop context.CancelFunc
	checks := ui.NewSignalFunc([]network.Check{}, nil)
	busy := ui.NewSignal(false)
	check := func() {
		if busy.Get() {
			return
		}
		busy.Set(true)
		checks.Set(nil)
		req, cancel := context.WithTimeout(ctx, timeout)
		stop = cancel
		go func() {
			var results []network.Check
			for _, host := range network.DiagnosticHosts() {
				if req.Err() != nil {
					break
				}
				c := p.app.Network.CompareEndpoint(req, host)
				results = append(results, c)
			}
			mygo.RunOnMain(func() {
				defer cancel()
				if ctx.Err() != nil || req.Err() == context.Canceled {
					return
				}
				busy.Set(false)
				if len(results) != len(network.DiagnosticHosts()) || slices.ContainsFunc(results, func(c network.Check) bool { return !c.Reachable() }) {
					key := labelDiagnosticFailed
					for _, c := range results {
						if strings.Contains(c.Error, network.ErrProxyCredentials.Error()) {
							key = labelProxyLocked
							break
						}
						if strings.Contains(c.Error, network.ErrProxyAuth.Error()) || strings.Contains(c.Error, network.ErrProxyConnect.Error()) || strings.Contains(c.Error, network.ErrProxyTunnel.Error()) {
							key = labelProxyError
						}
					}
					p.actionError(p.tr(key))
					return
				}
				checks.Set(results)
			})
		}()
	}
	status := func() string {
		if busy.Get() {
			return p.tr(labelChecking)
		}
		if len(checks.Get()) == first {
			return p.tr(labelTapCheck)
		}
		return fmt.Sprintf(p.tr(labelHealthy), checks.Get()[first].Duration.Milliseconds())
	}
	ui.Row().Style(settingRow).Role(ui.RoleButton).Label(p.settingText(labelDiagnostics)).Disabled(busy.Get).OnClick(check).Children(func() {
		ui.Icon(icons.Must(diagnosticIcon)).Style(settingGlyph)
		ui.Text(p.settingText(labelDiagnostics)).Style(flex, settingTitle)
		ui.Text(status).ContentTransition(resultChange).Style(settingHint, s.FontWeight(s.Medium), s.LineHeight(apkMonoLine), s.TextColor(func() s.Color {
			if busy.Get() || len(checks.Get()) == first {
				return secondary
			}
			return successInk
		}))
	})
	ui.Show(func() bool { return len(checks.Get()) > first }, func() {
		settingDivider()
		p.setting(diagnosticIcon, labelAdvanced, nil, func() {
			p.push(p.tr(labelAdvanced), func(context.Context, *mygo.Window) {
				for _, c := range checks.Get() {
					ui.Column().Style(card).Children(func() {
						ui.Text(c.Host).Style(appName)
						ui.Text(fmt.Sprintf(p.tr(labelEndpoint), c.Route, c.Status, c.Duration.Milliseconds())).Style(muted)
						if c.Reused {
							ui.Text(p.tr(labelReused)).Style(muted)
						} else {
							ui.Text(fmt.Sprintf(p.tr(labelTimings), c.DNS.Milliseconds(), c.TCP.Milliseconds(), c.TLS.Milliseconds(), c.TTFB.Milliseconds())).Style(muted)
						}
						if c.TLSVersion != emptyString {
							ui.Text(c.TLSVersion + space + c.Issuer).Style(muted)
						}
						if b := c.Baseline; b != nil && b.Reachable() {
							ui.Text(fmt.Sprintf(p.tr(labelBaseline), b.Duration.Milliseconds())).Style(muted)
						}
					})
				}
				ui.Text(p.tr(labelCheckHint)).Style(muted)
			})
		}, nil)
	})
	return func() {
		if stop != nil {
			stop()
		}
		busy.Set(false)
		checks.Set(nil)
	}
}
