package ui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

func (v *desktopShell) localSelectionCard() {
	// Keep the clicked switch in place until the save completes. On failure
	// the committed preferences still contain the previous selection.
	var switches [len(network.DoHSelection{})]*ui.Signal[bool]
	for i, on := range v.prefs.Peek().DoHProviders {
		switches[i] = ui.NewSignal(on)
	}
	ui.Effect(func() {
		if !v.saving.Get() {
			for i, on := range v.prefs.Get().DoHProviders {
				if switches[i].Get() != on {
					switches[i].Set(on)
				}
			}
		}
	})
	selection := func() (selected network.DoHSelection) {
		for i, checked := range switches {
			selected[i] = checked.Get()
		}
		return selected
	}
	enabled := func() bool { return selection() != (network.DoHSelection{}) }
	disabled := func() bool { return v.selecting.Get() || !v.mapping.Get() }
	remaining := func() int {
		left := v.nextSelection.Get().Sub(v.clock.Get())
		if left <= noDelay {
			return noDelay
		}
		return int((left + time.Second - roundingTick) / time.Second)
	}
	startUnavailable := func() bool { return remaining() > noDelay || !v.mapping.Get() || v.busy.Get() }
	startLabel := func() string {
		if seconds := remaining(); seconds > noDelay {
			return fmt.Sprintf(v.tr(keyLocalCountdown)(), seconds)
		}
		if enabled() {
			return v.tr(keyLocalStartDoh)()
		}
		return v.tr(keyLocalStart)()
	}
	// The stop button replaces Start while the operation is running.
	startResult, stopped := v.buttonResult()
	clearResult, cleared := v.buttonResult()
	ui.Column().Style(panelStyle, nightFill, s.Dynamic(func() s.Attr {
		if v.layout.Get().settingsWidth < dip660 {
			return s.Of(s.Padding(dip12, dip16), s.Gap(dip6))
		}
		return s.Of(s.MinHeight(dip198), s.Padding(dip16), s.Gap(dip9))
	}), s.Justify(s.SpaceBetween)).Children(func() {
		line(func() {
			ui.Text(v.tr(keyLocalSelect)).Style(headingStyle, s.TextColor(white), flexible)
			ui.Text(v.tr(keyShortMapping)).Style(s.FontSize(fontSize12), s.TextColor(white))
			ui.Switch(v.mapping, emptyString).Label(v.tr(keyMappingToggle)).Disabled(v.mappingDisabled).DimDisabled(false).OnChange(func() { v.setMapping(v.mapping.Peek()) })
		})
		ui.Text(func() string {
			if v.proxyActive() {
				return v.tr(keyProxyActive)()
			}
			if !v.mapping.Get() {
				return v.tr(keyLocalDisabled)()
			}
			return v.tr(keyLocalProvider)() + wideSlash + fmt.Sprintf(v.tr(keyLocalCount)(), len(network.CandidateHosts()))
		}).Style(s.FontSize(fontSize13), s.TextColor(white)).Tooltip(strings.Join(network.CandidateHosts(), lineBreak))
		ui.Row().Label(v.tr(keyDohProvider)).Style(rowStyle, s.Wrap(true), s.Gap(dip16)).Disabled(v.saving).DimDisabled(false).Children(func() {
			for i, name := range network.DoHProviders() {
				checked := switches[i]
				ui.Switch(checked, name).Style(s.FontSize(fontSize13), s.TextColor(white), s.Gap(dip5)).Disabled(disabled).OnChange(func() {
					p := v.prefs.Peek()
					p.DoHProviders[i] = checked.Peek()
					v.savePreferences(p)
				})
			}
		})
		ui.Text(v.tr(keyLocalScope)).Style(s.FontSize(fontSize12), s.TextColor(white))
		ui.Row().Style(rowStyle, s.Wrap(true)).Children(func() {
			ui.Show(v.selecting, func() {
				ui.Spinner().Label(v.tr(keyLocalWorking)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(white))
				ui.Text(func() string {
					return fmt.Sprintf(spacedCountFormat, len(v.localResults.Get()), len(network.CandidateHosts()))
				}).Style(s.TextColor(white))
				ui.Button(v.tr(keyLocalStop)).Style(whiteButton).OnClick(func() {
					if v.stopSelection != nil {
						v.stopSelection()
					}
				})
			}, func() {
				v.actionButton(emptyString, startLabel, func() {
					stopped(emptyString)
					cleared(emptyString)
					v.runSelection(selection(), stopped)
				}, startResult).Style(whiteButton, s.Dynamic(func() s.Attr {
					if startUnavailable() {
						return s.Of(s.Background(s.Hex(hexFFFFFF28)), s.TextColor(white))
					}
					return s.Of()
				})).DimDisabled(false).Disabled(func() bool {
					return startUnavailable() || v.saving.Get()
				})
				ui.Show(func() bool {
					return clearResult.Get() != emptyString || len(v.localIPs.Get()) > emptyCount || len(v.localResults.Get()) > emptyCount
				}, func() {
					v.actionButton(emptyString, v.tr(keyLocalClear), func() { v.clearSelection(emptyString, cleared) }, clearResult).Style(controlStyle, s.FontSize(fontSize12), s.Padding(dip0, dip10)).Disabled(func() bool { return v.busy.Get() || clearResult.Get() != emptyString })
				})
			})
		})
	})
}

// A round can commit some hosts before timing out. Compare the published
// addresses, ignoring renewed leases and choices hidden by manual overrides.
func (v *desktopShell) applyLocalChoices(choices map[string]network.LocalChoice) {
	previous := v.localIPs.Peek()
	v.localIPs.Set(choices)
	// The service revokes its routes on network changes. Do not leave
	// addresses from that network available for a manual override.
	if !v.selecting.Peek() {
		var updated map[string]network.LocalResult
		for host, r := range v.localResults.Peek() {
			if len(r.Verified) == emptyCount {
				continue
			}
			now := v.clock.Peek()
			if choices == nil {
				r.Verified = nil
			} else if slices.ContainsFunc(r.Verified, func(p network.LocalChoice) bool { return !now.Before(p.Until) }) {
				r.Verified = slices.DeleteFunc(slices.Clone(r.Verified), func(p network.LocalChoice) bool { return !now.Before(p.Until) })
			} else {
				continue
			}
			if !now.Before(r.Choice.Until) || len(r.Verified) == emptyCount {
				r.Choice = network.LocalChoice{}
			}
			if updated == nil {
				updated = maps.Clone(v.localResults.Peek())
			}
			updated[host] = r
		}
		if updated != nil {
			v.localResults.Set(updated)
		}
	}
	for _, host := range network.CandidateHosts() {
		if previous[host].IP != choices[host].IP && v.preferred.Peek()[host].ip == emptyString {
			v.clearChecks(nil)
			return
		}
	}
}

const (
	localNoticeKey    = "network.auto_doh_notice.v1"
	localRefreshEvent = "auto_select_ips"
	localPartialEvent = "auto_select_ips_partial"
	localNoticeEvent  = "auto_doh_notice"
	keyLocalAutoDoh   = "local_auto_doh"
)

func (v *desktopShell) refreshLocalIfDue(now time.Time) {
	if !v.mapping.Peek() || v.saving.Peek() || v.busy.Peek() || v.selecting.Peek() || v.checking.Peek() ||
		!v.app.Network.LocalSelectionDue(now) {
		return
	}
	v.runSelection(v.prefs.Peek().DoHProviders, nil)
}

// The provider switches were originally used for manual checks only.
func (v *desktopShell) notifyAutoDoH(ctx context.Context, selected network.DoHSelection) error {
	if selected == (network.DoHSelection{}) {
		return nil
	}
	var notified network.DoHSelection
	err := v.app.Store.Get(ctx, localNoticeKey, &notified)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if notified == selected {
		return nil
	}
	var names []string
	for i, name := range network.DoHProviders() {
		if selected[i] {
			names = append(names, name)
		}
	}
	v.post(func() {
		v.window.AddToast(ui.Toast{ID: keyLocalAutoDoh, Title: fmt.Sprintf(v.tr(keyLocalAutoDoh)(), strings.Join(names, wideSlash)),
			Action: v.tr(pageIPs)(), OnAction: func() { v.openSettings(pageIPs) }, Timeout: toastSeconds6 * time.Second})
	})
	return v.app.Store.Put(ctx, localNoticeKey, selected)
}

func (v *desktopShell) runSelection(selected network.DoHSelection, stopped func(string)) {
	if v.selecting.Peek() {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	automatic := stopped == nil
	if automatic {
		ctx = network.Background(ctx)
	}
	v.stopSelection = cancel
	v.selecting.Set(true)
	prev := v.localResults.Peek()
	v.localResults.Set(map[string]network.LocalResult{})
	v.work(func() {
		defer cancel()
		if automatic {
			if err := v.notifyAutoDoH(ctx, selected); err != nil {
				v.app.RecordEvent(localNoticeEvent, err)
				selected = network.DoHSelection{}
			}
		}
		var failed, unavailable bool
		err := v.app.Network.SelectLocal(ctx, selected, func(r network.LocalResult) {
			failed = failed || r.State == keyLocalNone && !r.TUN || r.State == keyLocalFailed || r.State == keyLocalLimited
			unavailable = unavailable || r.DoHFailed
			v.post(func() {
				if !v.mapping.Peek() {
					return
				}
				results := maps.Clone(v.localResults.Peek())
				if results == nil {
					results = map[string]network.LocalResult{}
				}
				results[r.Host] = r
				v.localResults.Set(results)
			})
		})
		choices := v.app.Network.LocalChoices()
		next := v.app.Network.NextSelectionStart()
		if automatic && !errors.Is(err, context.Canceled) {
			event := localRefreshEvent
			if err == nil && (failed || unavailable) {
				event = localPartialEvent
				if len(choices) == emptyCount {
					err = errors.New(keyLocalError)
				}
			}
			v.app.RecordEvent(event, err)
		}
		v.post(func() {
			v.nextSelection.Set(next)
			v.selecting.Set(false)
			v.stopSelection = nil
			if errors.Is(err, network.ErrSelectionCooldown) || errors.Is(err, context.Canceled) {
				v.localResults.Set(prev)
			}
			v.applyLocalChoices(choices)
			if !v.mapping.Peek() {
				v.localResults.Set(nil)
				return
			}
			if automatic {
				return
			}
			switch {
			case errors.Is(err, network.ErrSelectionCooldown):
				return
			case errors.Is(err, context.Canceled):
				stopped(keyLocalPaused)
			case err != nil:
				v.report(err)
			case unavailable:
				v.alert(v.tr(keyLocalDohError)())
			case failed:
				v.alert(v.tr(keyLocalError)())
			default:
				v.window.AddToast(ui.Toast{ID: keyLocalFinish, Type: statusSuccess, Title: fmt.Sprintf(v.tr(keyLocalFinish)(), len(choices)), Timeout: noticeToastTimeout})
			}
		})
	})
}

func (v *desktopShell) clearSelection(host string, done func(string)) {
	v.busy.Set(true)
	v.status.Set(keySaving)
	v.work(func() {
		err := v.app.Network.ClearLocal(v.ctx, host)
		choices := v.app.Network.LocalChoices()
		v.post(func() {
			v.busy.Set(false)
			v.applyLocalChoices(choices)
			if err != nil {
				v.report(err)
				return
			}
			if host == emptyString {
				v.localResults.Set(nil)
				done(keyCleared)
			} else {
				results := maps.Clone(v.localResults.Peek())
				delete(results, host)
				v.localResults.Set(results)
				done(keyLocalReset)
			}
		})
	})
}

func (v *desktopShell) localSources(p network.LocalChoice) string {
	names := slices.Clone(p.Sources)
	if len(names) == emptyCount {
		names = []string{p.Source}
	}
	for i, name := range names {
		if name == sourceSystemDNS {
			names[i] = v.tr(keyDiagnosticBefore)()
		}
	}
	return strings.Join(names, wideSlash)
}

func (v *desktopShell) localResultRow(host string) {
	ui.Show(func() bool {
		state := v.localResults.Get()[host].State
		return v.localIPs.Get()[host].IP != emptyString || state != emptyString && (state != keyLocalVerified || v.selecting.Get())
	}, func() {
		ui.Row().Style(rowStyle, s.Margin(dip0, dip0, dip10), s.Padding(dip8, dip12), s.Background(insetColor), s.Radius(dip12)).Children(func() {
			ui.Text(func() string {
				p := v.localIPs.Get()[host]
				r := v.localResults.Get()[host]
				var parts []string
				if p.IP != emptyString {
					source := v.localSources(p)
					if v.preferred.Get()[host].ip != emptyString {
						parts = append(parts, v.tr(keyIpLocalAlternative)()+singleSpace+p.IP)
					}
					remaining := max(noDelay, int(p.Until.Sub(v.clock.Get()).Seconds()))
					parts = append(parts, source, v.tr(keyLocalVerifiedAt)()+singleSpace+p.Checked.Local().Format(clockSecondsLayout), fmt.Sprintf(v.tr(keyLocalRemaining)(), remaining/secondsPerMinute, remaining%secondsPerMinute))
					if p.Level != emptyString && p.Level != textHttps {
						parts = append(parts, v.tr(p.Level)())
					}
				}
				if r.State != emptyString && r.State != keyLocalVerified {
					message := v.tr(r.State)()
					if r.Reason != emptyString {
						message = v.tr(string(r.Reason))()
						if r.Status != noHTTPStatus {
							message = fmt.Sprintf(message, r.Status)
						}
					}
					parts = append(parts, message)
				}
				if r.TUN {
					parts = append(parts, v.tr(keyLocalTun)())
				}
				if len(parts) == emptyCount {
					return v.tr(keyLocalVerified)()
				}
				return strings.Join(parts, fourSpaces)
			}).Style(captionStyle, flexible, s.Dynamic(func() s.Attr {
				if v.localResults.Get()[host].State == keyLocalFailed {
					return s.TextColor(s.Palette.Danger)
				}
				return s.TextColor(accentText)
			}))
			median := func() time.Duration {
				if p := v.localIPs.Get()[host]; p.IP != emptyString {
					return p.Median()
				}
				return noLatency
			}
			ui.Show(func() bool { return median() > noLatency }, func() {
				ui.Text(func() string { return phase(median()) }).Style(captionStyle, s.FontWeight(s.Semibold), s.SingleLine(true), s.Dynamic(func() s.Attr {
					return s.TextColor(latencyInk.color(median(), false))
				}))
			})
			ui.Show(func() bool { return v.localIPs.Get()[host].IP != emptyString }, func() {
				v.ioButton(v.tr(keyLocalAuto), func() { v.clearSelection(host, v.notice) }).Style(quietButtonStyle, s.Height(dip28), s.FontSize(fontSize12), s.TextColor(accentText)).Disabled(func() bool { return v.busy.Get() || v.selecting.Get() })
			})
		})
	})
}

const (
	roundingTick     = 1
	secondsPerMinute = 60
)
