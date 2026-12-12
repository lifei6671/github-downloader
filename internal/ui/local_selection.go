package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

func (v *desktopShell) localSelectionCard() {
	ali := ui.NewSignal(v.prefs.Peek().UseAliDoH)
	ui.Watch(func() bool { return v.prefs.Get().UseAliDoH }, func(enabled, _ bool) { ali.Set(enabled) })
	startLabel := func() string {
		if ali.Get() {
			return v.tr(keyLocalStartDoh)()
		}
		return v.tr(keyLocalStart)()
	}
	// The stop button replaces Start while the operation is running.
	startResult, stopped := v.buttonResult()
	clearResult, cleared := v.buttonResult()
	ui.Column().Style(panelStyle, s.MinHeight(198), nightFill, s.Padding(16), s.Gap(9), s.Justify(s.SpaceBetween)).Children(func() {
		line(func() {
			ui.Text(v.tr(keyLocalSelect)).Style(headingStyle, s.TextColor(white), flexible)
			ui.Text(v.tr(keyShortMapping)).Style(s.FontSize(12), s.TextColor(white))
			ui.Switch(v.mapping, emptyString).Label(v.tr(keyMappingToggle)).Disabled(v.saving).OnChange(func() { v.setMapping(v.mapping.Peek()) })
		})
		ui.Text(func() string {
			if !v.mapping.Get() {
				return v.tr(keyLocalDisabled)()
			}
			return v.tr(keyLocalProvider)() + wideSlash + fmt.Sprintf(v.tr(keyLocalCount)(), len(network.CandidateHosts()))
		}).Style(s.FontSize(13), s.TextColor(white)).Tooltip(strings.Join(network.CandidateHosts(), lineBreak))
		line(func() {
			ui.Switch(ali, emptyString).Label(v.tr(keyLocalDoh)).Disabled(func() bool {
				return v.selecting.Get() || !v.mapping.Get() || v.saving.Get()
			}).OnChange(func() {
				p := v.prefs.Peek()
				next := ali.Peek()
				ali.Set(p.UseAliDoH)
				p.UseAliDoH = next
				v.savePreferences(p)
			})
			ui.Text(v.tr(keyLocalDoh)).Style(s.FontSize(13), s.TextColor(white))
		})
		disclosure(ali.Get, s.Gap(0), func() { ui.Text(v.tr(keyLocalScope)).Style(s.FontSize(12), s.TextColor(white)) })
		ui.Row().Style(rowStyle, s.Wrap(true)).Children(func() {
			ui.Show(v.selecting, func() {
				ui.Spinner().Label(v.tr(keyLocalWorking)).Style(s.Width(16), s.Height(16), s.TextColor(white))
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
					v.runSelection(v.prefs.Peek().UseAliDoH, stopped)
				}, startResult).Style(whiteButton).Disabled(func() bool { return !v.mapping.Get() || v.saving.Get() || v.busy.Get() })
				ui.Show(func() bool {
					return clearResult.Get() != emptyString || len(v.localIPs.Get()) > 0 || len(v.localResults.Get()) > 0
				}, func() {
					v.actionButton(emptyString, v.tr(keyLocalClear), func() { v.clearSelection(emptyString, cleared) }, clearResult).Style(controlStyle, s.FontSize(12), s.Padding(0, 10)).Disabled(func() bool { return v.busy.Get() || clearResult.Get() != emptyString })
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
	for _, host := range network.CandidateHosts() {
		if previous[host].IP != choices[host].IP && v.preferred.Peek()[host].ip == emptyString {
			v.clearChecks(nil)
			return
		}
	}
}

func (v *desktopShell) runSelection(ali bool, stopped func(string)) {
	if v.selecting.Peek() {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	v.stopSelection = cancel
	v.selecting.Set(true)
	prev := v.localResults.Peek()
	v.localResults.Set(map[string]network.LocalResult{})
	v.work(func() {
		defer cancel()
		var failed, unavailable bool
		err := v.app.Network.SelectLocal(ctx, ali, func(r network.LocalResult) {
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
		v.post(func() {
			v.selecting.Set(false)
			v.stopSelection = nil
			v.applyLocalChoices(choices)
			if !v.mapping.Peek() {
				v.localResults.Set(nil)
				return
			}
			switch {
			case errors.Is(err, context.Canceled):
				v.localResults.Set(prev)
				stopped(keyLocalPaused)
			case err != nil:
				v.report(err)
			case unavailable:
				v.alert(v.tr(keyLocalDohError)())
			case failed:
				v.alert(v.tr(keyLocalError)())
			default:
				v.window.AddToast(ui.Toast{ID: keyLocalFinish, Type: statusSuccess, Title: fmt.Sprintf(v.tr(keyLocalFinish)(), len(choices))})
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

func (v *desktopShell) localResultRow(host string) {
	ui.Show(func() bool {
		state := v.localResults.Get()[host].State
		return v.localIPs.Get()[host].IP != emptyString || state != emptyString && (state != keyLocalVerified || v.selecting.Get())
	}, func() {
		ui.Row().Style(rowStyle, s.Margin(0, 0, 10), s.Padding(8, 12), s.Background(insetColor), s.Radius(12)).Children(func() {
			ui.Text(func() string {
				p := v.localIPs.Get()[host]
				r := v.localResults.Get()[host]
				var parts []string
				if p.IP != emptyString {
					source := p.Source
					if source == sourceSystemDNS {
						source = v.tr(keyDiagnosticBefore)()
					}
					if v.preferred.Get()[host].ip != emptyString {
						parts = append(parts, v.tr(keyIpLocalAlternative)()+singleSpace+p.IP)
					}
					remaining := max(0, int(p.Until.Sub(v.clock.Get()).Seconds()))
					parts = append(parts, source, v.tr(keyLocalVerifiedAt)()+singleSpace+p.Checked.Local().Format(clockSecondsLayout), fmt.Sprintf(v.tr(keyLocalRemaining)(), remaining/60, remaining%60))
					if p.Level != emptyString && p.Level != textHttps {
						parts = append(parts, v.tr(p.Level)())
					}
				}
				if r.State != emptyString && r.State != keyLocalVerified {
					parts = append(parts, v.tr(r.State)())
				}
				if r.State == keyLocalUncached {
					parts = append(parts, r.Choice.IP)
				}
				if r.TUN {
					parts = append(parts, v.tr(keyLocalTun)())
				}
				if len(parts) == 0 {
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
				if r := v.localResults.Get()[host]; r.State == keyLocalUncached {
					return r.Choice.Median()
				}
				return 0
			}
			ui.Show(func() bool { return median() > 0 }, func() {
				ui.Text(func() string { return phase(median()) }).Style(captionStyle, s.FontWeight(s.Bold), s.SingleLine(true), s.Dynamic(func() s.Attr {
					return s.TextColor(latencyInk.color(median(), false))
				}))
			})
			ui.Show(func() bool { return v.localIPs.Get()[host].IP != emptyString }, func() {
				v.ioButton(v.tr(keyLocalAuto), func() { v.clearSelection(host, v.notice) }).Style(quietButtonStyle, s.Height(28), s.FontSize(12), s.TextColor(accentText)).Disabled(func() bool { return v.busy.Get() || v.selecting.Get() })
			})
		})
	})
}
