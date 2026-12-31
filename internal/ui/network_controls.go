package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

// The overview metric always sits on a dark gradient, including in light mode.
type latencyPalette struct {
	unknown, fast, moderate, slow, failed s.Color
}

var (
	latencyInk      = latencyPalette{s.Palette.TextMuted, s.Palette.Success, accentText, pair(hexB84B00, hexFFAC73), s.Palette.Danger}
	latencyFill     = latencyPalette{insetColor, pair(hexD8F5E5, hex123C31), navSelectionColor, pair(hexFFEAD8, hex492B1D), pair(hexFFDAD6, hex651A18)}
	nightLatencyInk = latencyPalette{white, s.Hex(hex8CEAC0), s.Hex(hex94CAFF), s.Hex(hexFFAE76), s.Hex(hexFFAAA4)}
)

const (
	greenLimit = 250 * time.Millisecond
	blueLimit  = 400 * time.Millisecond
)

func (p latencyPalette) color(d time.Duration, failed bool) s.Color {
	switch {
	case failed:
		return p.failed
	case d <= noDelay:
		return p.unknown
	case d <= greenLimit:
		return p.fast
	case d <= blueLimit:
		return p.moderate
	default:
		return p.slow
	}
}

func checkColor(c network.Check) s.Color {
	return latencyInk.color(c.Duration, c.Error != emptyString || c.Status != noHTTPStatus && !passed(c))
}

func phase(t time.Duration) string {
	if t <= noDelay {
		return emDash
	}
	return fmt.Sprintf(preciseMillisecondFormat, float64(t)/float64(time.Millisecond))
}
func checkDetails(lang string, c network.Check) string {
	result := fmt.Sprintf(formatCheckDetails, orDash(c.IP), orDash(c.Route), c.TLSVersion, c.Issuer, phase(c.DNS), phase(c.TCP), phase(c.TLS), phase(c.TTFB))
	if c.Reused {
		result += lineBreak + locales.T(lang, keyReused)
	}
	if b := c.Baseline; b != nil {
		if b.SyntheticDNS {
			result += fakeIPDetailLine
		}
		result += lineBreak + locales.T(lang, keySystemBase) + tripleSpace + checkLabel(lang, *b) + tripleSpace + phase(b.Duration)
	}
	return result
}

func withCheck(items []network.Check, result network.Check) []network.Check {
	next := slices.Clone(items)
	for i := range next {
		if next[i].Host == result.Host {
			next[i] = result
			return next
		}
	}
	return append(next, result)
}

func (v *desktopShell) runChecks(host string) {
	if v.checking.Peek() || v.clearingChecks {
		return
	}
	ctx, stop := context.WithCancel(v.ctx)
	v.stopCheck = stop
	v.checkTarget.Set(host)
	v.checking.Set(true)
	targets := diagnosticTargets()
	items := v.checks.Peek()
	if host != emptyString {
		targets = []string{host}
	} else {
		items = nil
		v.checks.Set(nil)
	}
	v.work(func() {
		defer v.post(func() {
			if ctx.Err() == nil {
				v.checking.Set(false)
				v.checkTarget.Set(emptyString)
				v.stopCheck = nil
			}
			stop()
		})
		for i, target := range targets {
			if ctx.Err() != nil {
				return
			}
			result := v.app.Network.CompareEndpoint(ctx, target)
			if ctx.Err() != nil {
				return
			}
			next := withCheck(items, result)
			items = next
			// Show progress, but never replace a complete report with a partial run.
			if i == len(targets)-lastIndexOffset {
				if err := v.app.SaveChecks(ctx, next); err != nil && ctx.Err() == nil {
					v.report(err)
				}
			}
			v.post(func() {
				if ctx.Err() == nil {
					v.checks.Set(next)
				}
			})
		}
	})
}

func (v *desktopShell) clearChecks(done func(string)) {
	if v.clearingChecks {
		return
	}
	if v.stopCheck != nil {
		v.checking.Set(false)
		v.stopCheck()
		v.stopCheck = nil
		v.checkTarget.Set(emptyString)
	}
	finish := func() {
		v.checks.Set(nil)
		if done != nil {
			done(keyCleared)
		}
	}
	if v.app == nil {
		finish()
		return
	}
	if done == nil {
		v.checks.Set(nil)
	}
	v.clearingChecks = true
	v.work(func() {
		// Shutdown waits for this local write, even if the window closes first.
		err := v.app.SaveChecks(context.WithoutCancel(v.ctx), nil)
		v.post(func() {
			v.clearingChecks = false
			if err != nil {
				v.report(err)
				return
			}
			finish()
		})
	})
}

func (v *desktopShell) diagnosticTools() {
	ui.Row().Style(s.Gap(dip8), s.Align(s.Center), s.Shrink(dip0),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: motionMillis160 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: motionMillis100 * time.Millisecond}),
		s.Enter(s.Opacity(dip0), s.X(dip5)), s.Exit(s.Opacity(dip0), s.X(dip5))).Children(func() {
		v.feedbackButton(v.tr(keyClearResults), v.clearChecks).Style(controlStyle, s.FontSize(fontSize12), s.Padding(dip0, dip10), s.Height(dip28)).Disabled(v.checking)
		v.feedbackButton(v.tr(keyCopyReport), func(done func(string)) {
			var out []byte
			lang := v.language.Peek()
			for _, c := range v.checks.Peek() {
				out = fmt.Appendf(out, formatDiagnosticTools, c.Host, date(c.At), checkLabel(lang, c), phase(c.Duration), checkDetails(lang, c))
				if c.SyntheticDNS {
					out = fmt.Appendln(out, textTUNFakeIP)
				}
			}
			v.window.WriteClipboard(string(out))
			done(keyCopied)
		}).Style(controlStyle, s.TextColor(accentText), s.FontSize(fontSize12), s.Padding(dip0, dip10), s.Height(dip28)).Disabled(func() bool { return len(v.checks.Get()) == emptyCount })
	})
}
func (v *desktopShell) candidateInput(host string, value *ui.Signal[string]) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(dip8)).Children(func() {
		ui.TextInput(value).Placeholder(v.tr(keyPublicIp)).Label(host).Style(s.Grow(flexUnit), s.MinWidth(dip0), s.Height(dip32), s.Font(monospaceFont), s.FontSize(fontSize13))
		v.ioButton(v.tr(keyUseIpHour), func() {
			v.setCandidate(host, strings.TrimSpace(value.Peek()), false, func() { value.Set(emptyString) })
		}).Style(primaryStyle, s.FontSize(fontSize12)).Disabled(func() bool {
			return v.busy.Get() || v.saving.Get() || v.selecting.Get() || !v.mapping.Get() || strings.TrimSpace(value.Get()) == emptyString
		})
	})
}
func (v *desktopShell) setCandidate(host, ip string, clear bool, done func()) {
	v.status.Set(keySaving)
	v.busy.Set(true)
	v.work(func() {
		var err error
		if clear {
			err = v.app.Hosts.ClearOverride(v.ctx, host)
		} else {
			err = v.app.Hosts.Override(v.ctx, host, []string{ip})
		}
		if err == nil {
			v.app.Network.RefreshRoutes()
		}
		choices := v.preferredHosts()
		v.post(func() {
			v.preferred.Set(choices)
			v.busy.Set(false)
			if err == nil {
				v.clearChecks(nil)
				if done != nil {
					done()
				}
			}
			if err == network.ErrInvalidIP {
				v.alert(v.tr(keyInvalidIp)())
				return
			}
			v.report(err)
		})
	})
}

type manualIP struct {
	ip    string
	until time.Time
}

func (v *desktopShell) preferredHosts() map[string]manualIP {
	out := map[string]manualIP{}
	for _, host := range network.CandidateHosts() {
		if ip, until := v.app.Hosts.PreferredUntil(host); ip != emptyString {
			out[host] = manualIP{ip, until}
		}
	}
	return out
}

func (v *desktopShell) checkRelaysButton() {
	v.ioButton(v.tr(keyCheckRelays), func() {
		choices := slices.DeleteFunc(v.prefs.Peek().VisibleRelays(), func(c network.RelayChoice) bool { return !c.Enabled })
		if !v.fallback.Peek() || len(choices) == emptyCount {
			return
		}
		v.probing.Set(choices[firstIndex].ID)
		v.work(func() {
			for _, choice := range choices {
				if v.ctx.Err() != nil {
					break
				}
				v.post(func() { v.probing.Set(choice.ID) })
				// The group reports a single result, like each custom route.
				if err := v.app.Network.ProbeEnabledRelay(v.ctx, choice.ID); err != nil {
					v.app.RecordEvent(eventProbeRelay, err)
					if network.IsProxyFailure(err) {
						v.post(func() { v.alert(errorText(v.language.Peek(), err, false)) })
						break
					}
				}
			}
			items := v.app.Network.RelayStatuses()
			v.post(func() { v.relays.Set(items); v.probing.Set(emptyString) })
		})
	}).Style(v.pageActionStyle()).Disabled(func() bool {
		return v.probing.Get() != emptyString || !v.routeEnabled(network.ThirdParty) || v.saving.Get() || v.fallbackBusy.Get()
	})
}

func (v *desktopShell) relaySource(choice network.RelayChoice) network.RelaySource {
	if choice.ID == network.BuiltinRelayID {
		return network.RelaySource{ID: choice.ID, Name: v.tr(keyRelayBuiltin)()}
	}
	return choice.Source()
}

func (v *desktopShell) refreshBuiltinRelays(done func(string)) {
	v.work(func() {
		err := v.app.RefreshRelays(v.ctx)
		status := v.app.RelayUpdateStatus()
		items := v.app.Network.RelayStatuses()
		v.post(func() {
			v.relays.Set(items)
			if err != nil {
				v.alert(v.tr(string(status.Result(err)))())
				return
			}
			done(string(status.Result(nil)))
		})
	})
}

func (v *desktopShell) relayList(count int, edit func(network.RelayChoice)) {
	wide := func() bool { return v.layout.Get().settingsWidth >= dip840 }
	columns := s.Columns(s.Tracks(s.Fixed(dip94), s.Fr(columnWeight3), s.Fr(columnWeight2), s.Fixed(dip68), s.Fixed(dip198)))
	ui.Column().Style(panelStyle, s.Padding(dip4, dip8)).Children(func() {
		ui.Show(wide, func() {
			ui.Box().Style(s.Width(s.Fill), columns, s.Gap(dip10), s.Padding(dip12, dip10)).Children(func() {
				for _, key := range []string{keyRelayPriority, keyRelayName, keyResult, keyRelayEnabled, keyActions} {
					ui.Text(func() string {
						if key == keyRelayEnabled && !v.fallback.Get() {
							return v.tr(keyRelayPreset)()
						}
						return v.tr(key)()
					}).Style(captionStyle)
				}
			})
			divider()
		})
		type row struct {
			network.RelayChoice
			Pos int
		}
		list := ui.Column().Style(s.Width(s.Fill))
		d := v.orderDrag(true, count, firstIndex, func(from, to int) {
			p := v.prefs.Peek()
			p.MoveRelay(from, to)
			v.savePreferences(p)
		})
		d.bind(list)
		list.Children(func() {
			ui.For(func() []row {
				list := []row{}
				for i, c := range v.prefs.Get().VisibleRelays() {
					list = append(list, row{c, i})
				}
				return list
			}, func(r row) row { return r }, func(r row) {
				source := v.relaySource(r.RelayChoice)
				name := func() string { return source.Name }
				if r.ID == network.BuiltinRelayID {
					name = v.tr(keyRelayBuiltin)
				}
				ui.Box().Style(s.Width(s.Fill), d.style(r.Pos), s.Gap(dip10), s.Align(s.Center), s.Padding(dip10), s.BorderWidth(float32(hairlineWidth), dip0, dip0, dip0), s.BorderColor(separatorColor), s.Dynamic(func() s.Attr {
					if wide() {
						return s.Of(columns, s.Height(dip62))
					}
					return s.Of(s.Height(dip98), s.Columns(s.Tracks(s.Fixed(dip150), s.Fr(flexUnit), s.Fixed(dip48))))
				})).Children(func() {
					ui.Row().Style(s.Gap(dip6), s.Align(s.Center)).Children(func() {
						d.grip(r.Pos, name)
						ui.Text(func() string { return fmt.Sprint(d.position(r.Pos) + indexStep) }).Style(captionStyle, s.Width(dip18))
					})
					ui.Column().Style(s.Width(s.Fill), s.Gap(dip3)).Children(func() {
						ui.Text(name).Style(labelStyle, s.SingleLine(true)).TooltipTruncated()
						if source.Host != emptyString && source.Name != source.Host {
							ui.Text(source.Host).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true)).Tooltip(source.Host)
						}
					})
					result := ui.NewMemo(func() relayPresentation { return v.relayResult(r.ID) })
					ui.Row().Style(s.Align(s.Center), s.MinWidth(dip0), s.Dynamic(func() s.Attr {
						if !wide() {
							return s.Of(s.ColumnStart(dip1), s.RowStart(dip2))
						}
						return s.Of()
					})).Children(func() {
						ui.Text(func() string { return result.Get().text }).Style(s.Dynamic(func() s.Attr { r := result.Get(); return badgeStyle(r.ink, r.fill) }), s.Shrink(flexUnit), s.MinWidth(dip0)).Tooltip(func() string {
							r := result.Get()
							if r.hint != emptyString {
								return r.text + lineBreak + r.hint
							}
							return r.text
						})
					})
					on := ui.NewSignal(r.Enabled)
					pillSwitch(on, accentFill, pair(hexDFE2EC, hex51596E), white).Style(s.Dynamic(func() s.Attr {
						if on.Get() && !v.fallback.Get() {
							return s.Background(pair(hex848DA2, hex6E778D))
						}
						return s.Of()
					})).Label(name).Disabled(v.saving).OnChange(func() {
						p := v.prefs.Peek()
						p.SetRelayEnabled(r.ID, on.Peek())
						on.Set(r.Enabled)
						v.savePreferences(p)
					})
					ui.Row().Style(s.Gap(dip4), s.Align(s.Center), s.Dynamic(func() s.Attr {
						if !wide() {
							return s.Of(s.ColumnStart(dip2), s.ColumnSpan(dip2), s.RowStart(dip2), s.Justify(s.End))
						}
						return s.Of()
					})).Children(func() {
						action := s.Of(quietButtonStyle, s.Height(dip30), s.Padding(dip0, dip6), s.FontSize(fontSize13), s.TextColor(accentText))
						v.ioButton(v.tr(keyCheck), func() { v.probeRelay(r.ID) }).Label(func() string { return v.tr(keyCheck)() + singleSpace + name() }).Style(action).Disabled(func() bool {
							return v.probing.Get() != emptyString || v.saving.Get() || r.ID == network.BuiltinRelayID && (!r.Enabled || !v.fallback.Get() || v.fallbackBusy.Get())
						})
						if r.ID == network.BuiltinRelayID {
							v.feedbackButton(v.tr(keyRelayRefresh), v.refreshBuiltinRelays).Style(action, s.Width(dip130)).Disabled(func() bool {
								return v.saving.Get() || v.fallbackBusy.Get()
							})
						} else if network.IsCustomRelay(r.ID) {
							ui.Button(v.tr(keyRelayModify)).Label(func() string { return v.tr(keyRelayModify)() + singleSpace + source.Name }).Style(action).Disabled(v.saving).OnClick(func() { edit(r.RelayChoice) })
						}
					})
				})
			})
		})
	})
}
