package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

type latencyComparison struct {
	label, value string
	pairs        int
}

func comparison(items []network.Check) latencyComparison {
	var old, current time.Duration
	pairs := 0
	for _, c := range items {
		b := c.Baseline
		if b == nil || c.SyntheticDNS || b.SyntheticDNS || !passed(c) || !passed(*b) || b.Duration <= 0 || c.Duration <= 0 {
			continue
		}
		pairs++
		old += b.Duration
		current += c.Duration
	}
	if old == 0 {
		return latencyComparison{keyImprovement, emDash, 0}
	}
	delta := math.Round(100 * float64(old-current) / float64(old))
	if delta < 0 {
		return latencyComparison{keyLatencyIncrease, fmt.Sprintf(percentFormat, -delta), pairs}
	}
	if delta == 0 {
		return latencyComparison{keyLatencyChange, zeroPercent, pairs}
	}
	return latencyComparison{keyImprovement, fmt.Sprintf(percentFormat, delta), pairs}
}

func cdnRootResponse(c network.Check) bool {
	return c.Status == 404 && (c.Host == releaseAssetsHost || c.Host == objectsHost || c.Host == network.ArchiveHost)
}

// Only an independent system-DNS sample belongs in the comparison.
func baselineReason(c network.Check) string {
	switch {
	case c.Host == apiHost:
		return keyDiagApiOnce
	case c.Route == sourceSystemDNS:
		return keyDiagSameRoute
	case strings.Contains(c.Error, keyTimeout) || strings.Contains(c.Error, codeDeadline):
		return keyDiagExpired
	default:
		return keyDiagNoBaseline
	}
}

func (v *desktopShell) diagnosticSummaryText(c network.Check) string {
	if !slices.Contains(diagnosticTargets(), c.Host) {
		return ""
	}
	parts := []string{c.Host, checkLabel(v.language.Peek(), c), phase(c.Duration)}
	if c.Error != "" {
		parts = append(parts, v.failureReason(c.Error, keyNetworkFailed))
	}
	if c.Reused {
		parts = append(parts, v.tr(keyReused)())
	}
	for _, p := range []struct {
		label string
		d     time.Duration
	}{
		{keyDiagnosticDns, c.DNS}, {keyDiagnosticTcp, c.TCP}, {keyDiagnosticTls, c.TLS}, {keyDiagnosticFirst, c.TTFB},
	} {
		if p.d > 0 {
			parts = append(parts, v.tr(p.label)()+doubleSpace+phase(p.d))
		}
	}
	return strings.Join(parts, lineBreak)
}

func (v *desktopShell) diagnostics() {
	expanded := ui.NewSignal(false)
	selected := ui.NewSignal(emptyString)
	current := ui.NewMemo(func() network.Check {
		items := v.checks.Get()
		if c, ok := latestCheck(items, selected.Get()); ok {
			return c
		}
		if selected.Get() != emptyString && v.checkTarget.Get() == selected.Get() {
			return network.Check{}
		}
		if len(items) > 0 {
			return items[0]
		}
		return network.Check{}
	})
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 2, 6), s.Gap(16)).Children(func() {
		v.diagnosticSummary()
		var details ui.Element
		show := func(host string) {
			selected.Set(host)
			if !expanded.Peek() {
				expanded.Set(true)
				return
			}
			details.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start, Animation: &ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}})
		}
		v.serviceTable(func() string {
			if expanded.Get() {
				return current.Get().Host
			}
			return emptyString
		}, show)
		ui.Row().Style(panelStyle, s.Padding(8, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(v.tr(keyDiagRelays)).Style(headingStyle)
			ui.Text(func() string {
				if v.fallback.Get() {
					return v.tr(keyDiagStandby)()
				}
				return v.tr(keyFallbackDisabled)()
			}).Style(s.Dynamic(func() s.Attr {
				if v.fallback.Get() {
					return badgeStyle(s.Palette.Success, pair(hexD8F5E5, hex123C31))
				}
				return badgeStyle(s.Palette.TextMuted, insetColor)
			}))
			ui.Text(func() string {
				if v.fallback.Get() {
					return v.tr(keyDiagnosticFallback)()
				}
				return v.tr(keyDiagnosticDirect)()
			}).Style(captionStyle, flexible, s.MaxLines(3)).TooltipTruncated()
			ui.Button(v.tr(keyDiagManage)).Style(controlStyle, s.Height(30), s.FontSize(12), hairline, s.TextColor(accentText)).OnClick(func() { v.openSettings(pageChannels) })
		})
		details = ui.Column().Style(panelStyle, s.Padding(16, 16), s.Gap(0))
		details.Children(func() {
			line(func() {
				ui.Column().Style(flexible, s.Gap(4)).Children(func() {
					ui.Text(v.tr(keyAdvanced)).Style(headingStyle)
					ui.Text(v.tr(keyDiagnosticDetailHint)).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
				})
				ui.Show(expanded, v.diagnosticTools)
				label := func() string {
					if expanded.Get() {
						return v.tr(keyCollapse)()
					}
					return v.tr(keyExpand)()
				}
				ui.Button(label).Expanded(expanded).Style(controlStyle, s.Height(36), s.Padding(0, 18), s.MinWidth(102), s.Dynamic(func() s.Attr {
					if expanded.Get() {
						return inverseStyle
					}
					return s.Of()
				}), pressOnlyTransition).OnClick(func() {
					if expanded.Peek() {
						expanded.Set(false)
					} else {
						show(current.Get().Host)
					}
				})
			})
			ui.Show(expanded, func() {
				// The scroll range grows with the disclosure. Follow only its
				// opening frames, leaving later manual scrolls and resizes alone.
				body := ui.Column().Style(foldMotion, s.Width(s.Fill), s.Gap(14), s.Padding(14, 0, 0))
				moving := body.Transitioning()
				size := details.Size()
				settled := false
				ui.Watch(size.Get, func(now, prev ui.Size) {
					if !settled && now.Height > prev.Height && v.page.Peek() == pageDiagnostics {
						details.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
						settled = !moving.Get() && prev.Height > 0
					}
				})
				body.Children(func() {
					ui.Show(func() bool { return current.Get().Host != emptyString }, func() {
						divider()
						ui.Row().Style(rowStyle, s.Wrap(true)).Children(func() {
							for _, host := range diagnosticTargets() {
								ui.Show(func() bool { _, ok := latestCheck(v.checks.Get(), host); return ok }, func() {
									ui.Button(host).AccessSelected(func() bool { return current.Get().Host == host }).Style(controlStyle, pressOnlyTransition, s.Height(28), s.Padding(0, 10), s.FontSize(12), s.Dynamic(func() s.Attr {
										if current.Get().Host == host {
											return s.Of(s.Background(accentFill), s.TextColor(white), s.Hover(s.Background(accentFill)), s.Pressed(s.Background(accentFill)))
										}
										return s.Of()
									})).OnClick(func() { selected.Set(host) })
								})
							}
						})
						v.timingDetail(current.Get)
						v.feedbackButton(v.tr(keyCopyDiagnosis), func(done func(string)) {
							summary := v.diagnosticSummaryText(current.Peek())
							if summary == "" {
								return
							}
							v.window.WriteClipboard(summary)
							done(keyCopied)
						}).Style(controlStyle, s.AlignSelf(s.End))
					}, func() {
						ui.Text(func() string {
							if v.checking.Get() {
								return v.tr(keyChecking)()
							}
							return v.tr(keyDiagnosticIdle)()
						}).Style(captionStyle)
					})
				})
			})
		})
	})
}

func restored(c network.Check) bool {
	return c.Baseline != nil && c.Baseline.Error != emptyString && passed(c)
}

func (v *desktopShell) diagnosticSummary() {
	recovered := func() int {
		n := 0
		for _, c := range v.checks.Get() {
			if restored(c) {
				n++
			}
		}
		return n
	}
	ready := func() bool {
		items := v.checks.Get()
		if v.checking.Get() || countPassed(items, false) != len(items) {
			return false
		}
		for _, host := range diagnosticTargets() {
			if _, ok := latestCheck(items, host); !ok {
				return false
			}
		}
		return true
	}
	mint := s.Hex(hexD8F5E5)
	green := s.Hex(hex075534)
	compact := func() bool { return v.layout.Get().width < 930 }
	ui.Row().Style(panelStyle, nightFill, s.Padding(22, 24), s.MinHeight(142), s.Align(s.Center), s.Gap(16)).Children(func() {
		ui.Show(func() bool { return !compact() }, func() {
			ui.DynamicOn(ready, func(ok bool) {
				icon, ink, fill := iconFocus3, white, s.Hex(hexFFFFFF28)
				if ok {
					icon, ink, fill = iconShieldCheck, green, mint
				}
				ui.Box().Style(s.Width(56), s.Height(56), s.Radius(16), s.Padding(12), s.Background(fill)).Children(func() {
					ui.Icon(icons.Must(icon)).Style(s.Width(32), s.Height(32), s.TextColor(ink))
				})
			})
		})
		ui.Column().Style(flexible, s.Gap(10)).Children(func() {
			ui.Row().Style(rowStyle, s.Wrap(true)).Children(func() {
				ui.Text(func() string {
					if ready() {
						if recovered() > 0 {
							return v.tr(keyDiagOptimized)()
						}
						return v.tr(keyDiagnosticOk)()
					}
					return v.conclusion()
				}).Style(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(white))
				ui.Show(ready, func() {
					ui.Row().Style(s.Padding(3, 10), s.Radius(12), s.Align(s.Center), s.Background(mint), s.Gap(5)).Children(func() {
						statusDot(green)
						ui.Text(v.tr(keyDiagStatus)).Style(s.FontSize(12), s.TextColor(green))
					})
				})
			})
			ui.Text(func() string {
				items := v.checks.Get()
				if len(items) == 0 {
					if v.mapping.Get() {
						return v.tr(keyMappingEnabled)()
					}
					return v.tr(keyMappingDisabled)()
				}
				if n := recovered(); n > 0 {
					return fmt.Sprintf(v.tr(keyDiagRecovery)(), n)
				}
				return fmt.Sprintf(v.tr(keyDiagSummary)(), len(items), countPassed(items, false))
			}).Style(bodyStyle, s.TextColor(s.Hex(hexC9CDDC)))
			small := s.Of(quietButtonStyle, s.Height(28), s.Padding(0, 10), s.FontSize(12), s.Background(s.Hex(hexFFFFFF28)), s.TextColor(white), s.Hover(s.Background(s.Hex(hexFFFFFF40))), s.Pressed(s.Background(s.Hex(hexFFFFFF28))))
			ui.Row().Style(rowStyle, s.Gap(5), s.Wrap(true)).Children(func() {
				ui.Button(v.tr(keyDiagQuery)).Style(small, s.TextColor(green), s.Background(mint), s.Hover(s.Background(white)), s.Pressed(s.Background(mint))).OnClick(func() { v.page.Set(pageRelease) })
				v.feedbackButton(v.tr(keyDiagRefresh), v.refresh).Style(small).Disabled(v.busy)

			})
		})
		ui.Box().Style(s.Width(float32(.5)), s.Height(52), s.Background(s.Hex(hexFFFFFF42)))
		change := ui.NewMemo(func() latencyComparison { return comparison(v.checks.Get()) })
		for _, k := range []string{keyDiagBase, keyDiagNow, keyImprovement} {
			ui.Column().Style(s.MinWidth(76), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if k == keyImprovement {
						c := change.Get()
						label := v.tr(c.label)()
						if c.pairs > 0 {
							return fmt.Sprintf(v.tr(keyPairedLatency)(), label, c.pairs)
						}
						return label
					}
					return v.tr(k)()
				}).Style(s.FontSize(12), s.TextColor(s.Hex(hexD2DAEB)))
				ui.Text(func() string {
					if k == keyImprovement {
						return change.Get().value
					}
					items := v.checks.Get()
					base := k == keyDiagBase
					total := len(items)
					if base {
						total = 0
						for _, c := range items {
							if c.Baseline != nil {
								total++
							}
						}
					}
					if total == 0 {
						return emDash
					}
					return fmt.Sprintf(spacedCountFormat, countPassed(items, base), total)
				}).Style(s.FontSize(24), s.TextColor(white), s.FontWeight(s.Semibold))
			})
		}
	})
}

func diagnosticTargets() []string { return append(network.DiagnosticHosts(), network.ArchiveHost) }

func (v *desktopShell) serviceTable(selected func() string, show func(string)) {
	row := s.Of(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(33), s.Fr(22), s.Fr(22), s.Fr(23))), s.Align(s.Center))
	ui.Column().Style(panelStyle, s.Padding(14, 16, 12), s.Gap(0)).Children(func() {
		ui.Row().Style(rowStyle, s.Padding(0, 0, 8)).Children(func() {
			ui.Text(v.tr(keyServiceComparison)).Style(headingStyle)
			ui.Text(v.tr(keyDiagnosticPick)).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
			ui.Text(func() string {
				last := v.latestCheckTime()
				if last == emptyString {
					return emptyString
				}
				return v.tr(keyDiagnosticTime)() + doubleSpace + last
			}).Style(captionStyle)
		})
		divider()
		ui.Box().Style(row, s.Padding(13, 12, 10)).Children(func() {
			for _, key := range []string{keyDiagnosticService, keyDiagBefore, keyDiagAfter} {
				ui.Text(v.tr(key)).Style(captionStyle)
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() { ui.Text(v.tr(keyResult)).Style(captionStyle) })
		})
		names := []string{keyDiagnosticSite, keyDiagnosticApi, keyDiagnosticAssets, keyDiagnosticObjects, keyDiagSource}
		divider()
		for i, host := range diagnosticTargets() {
			// Keep the highlight clear of the header rule and adjacent rows.
			ui.Box().Style(s.Height(4), s.Shrink(0))
			check := func() network.Check { c, _ := latestCheck(v.checks.Get(), host); return c }
			running := func() bool {
				return v.checking.Get() && (v.checkTarget.Get() == host || v.checkTarget.Get() == emptyString && check().Host == emptyString)
			}
			ui.Button(emptyString).Label(v.tr(names[i])).Tooltip(host).Style(quietButtonStyle, row, s.Radius(10), s.Height(42), s.Padding(0, 12), s.Hover(s.Background(pair(hexF2F5FF, hex252F44))), s.Dynamic(func() s.Attr {
				if selected() == host {
					return s.Of(s.Background(pair(hexEAF0FF, hex233355)), s.Hover(s.Background(navSelectionColor)))
				}
				return s.Of()
			})).OnClick(func() {
				if check().Host == emptyString {
					if v.checking.Peek() {
						return
					}
					v.check(host)
				}
				show(host)
			}).Children(func() {
				ui.Text(v.tr(names[i])).Style(bodyStyle, s.SingleLine(true), s.Dynamic(func() s.Attr {
					if selected() == host {
						return s.TextColor(accentText)
					}
					return s.TextColor(s.Palette.Text)
				}))
				for _, base := range []bool{true, false} {
					reading := func() network.Check {
						c := check()
						if !base {
							return c
						}
						if c.Baseline != nil {
							return *c.Baseline
						}
						return network.Check{}
					}
					ui.Text(func() string {
						c := reading()
						if c.Host == emptyString && c.Status == 0 && c.Error == emptyString {
							if base && check().Host != emptyString {
								return v.tr(baselineReason(check()))()
							}
							return emDash
						}
						value := phase(c.Duration)
						if c.Error != emptyString {
							value = v.tr(keyCheckFailed)()
							if strings.Contains(c.Error, keyTimeout) || strings.Contains(c.Error, codeDeadline) {
								value = v.tr(keyDiagTimedOut)()
							}
						}
						if c.SyntheticDNS {
							return textFakeIP + value
						}
						return value
					}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.Dynamic(func() s.Attr {
						return s.TextColor(checkColor(reading()))
					})).TooltipTruncated()
				}
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Padding(3, 10), s.Gap(4), s.Radius(12), s.Align(s.Center), s.Dynamic(func() s.Attr {
						c := check()
						if running() || c.Host == emptyString {
							return s.Background(insetColor)
						}
						return s.Background(latencyFill.color(c.Duration, !passed(c)))
					})).Children(func() {
						ink := s.Dynamic(func() s.Attr {
							c := check()
							if running() || c.Host == emptyString {
								return s.TextColor(s.Palette.TextMuted)
							}
							return s.TextColor(checkColor(c))
						})
						ui.Show(running, func() { ui.Spinner().Style(s.Width(13), s.Height(13)) }, func() {
							ui.Show(func() bool { return passed(check()) }, func() {
								ui.Show(func() bool { return restored(check()) }, func() { ui.Icon(icons.Must(iconShieldCheck)).Style(ink, s.Width(14), s.Height(14)) }, func() { ui.Icon(icons.Must(iconCheckboxCircle)).Style(ink, s.Width(14), s.Height(14)) })
							})
						})
						ui.Text(func() string {
							c := check()
							if running() {
								return v.tr(keyChecking)()
							}
							if c.Host == emptyString {
								return v.tr(keyNotChecked)()
							}
							if restored(c) {
								return v.tr(keyDiagRecovered)()
							}
							if passed(c) {
								if cdnRootResponse(c) {
									return v.tr(keyDiagnosticReachable)()
								}
								if c.Duration > blueLimit {
									return v.tr(keyDiagSlow)()
								}
								return v.tr(keyDiagNormal)()
							}
							return checkLabel(v.language.Get(), c)
						}).Style(ink, s.FontSize(12), s.SingleLine(true))
					})
				})
			})
		}
	})
}

func (v *desktopShell) timingDetail(check func() network.Check) {
	phases := []struct {
		key      string
		duration func(network.Check) time.Duration
		color    s.Color
	}{
		{keyDiagnosticDns, func(c network.Check) time.Duration { return c.DNS }, s.Palette.TextMuted},
		{keyDiagnosticTcp, func(c network.Check) time.Duration { return c.TCP }, accentText},
		{keyDiagnosticTls, func(c network.Check) time.Duration { return c.TLS }, pair(hex7837CE, hexC5A5FF)},
		{keyDiagnosticFirst, func(c network.Check) time.Duration { return c.TTFB }, s.Palette.Success},
	}
	total := func() time.Duration { c := check(); return c.DNS + c.TCP + c.TLS + c.TTFB }
	line(func() {
		ui.Text(v.tr(keyDiagStage)).Style(captionStyle)
		ui.Text(v.tr(keyDiagnosticTotal)).Style(captionStyle)
		ui.Text(func() string { return phase(check().Duration) }).Style(s.FontWeight(s.Semibold), s.FontSize(13), s.Dynamic(func() s.Attr { return s.TextColor(checkColor(check())) }))
		space()
		ui.Text(func() string {
			if total() == 0 {
				return emDash
			}
			var parts []string
			for i, phase := range phases {
				parts = append(parts, fmt.Sprintf(progressFormat, []string{textDNS, textTCP, textTLS, textHTTP}[i], 100*float64(phase.duration(check()))/float64(total())))
			}
			return strings.Join(parts, fourSpaces)
		}).Style(captionStyle)
	})
	ui.Row().Style(s.Height(9), s.Width(s.Fill), s.Radius(5), s.Overflow(s.Clip), s.Background(insetColor)).Children(func() {
		for _, p := range phases {
			ui.Box().Style(s.Height(9), s.Background(p.color), s.Dynamic(func() s.Attr {
				if total() <= 0 {
					return s.Grow(0)
				}
				return s.Grow(int(10000 * float64(p.duration(check())) / float64(total())))
			}))
		}
	})
	grid := s.Of(s.Width(s.Fill), s.Gap(12), s.Dynamic(func() s.Attr {
		if v.layout.Get().width < 940 {
			return s.Columns(s.Repeat(2, s.Fr(1)))
		}
		return s.Columns(s.Repeat(4, s.Fr(1)))
	}))
	ui.Box().Style(grid).Children(func() {
		for _, p := range phases {
			ui.Column().Style(s.Width(s.Fill), s.Background(insetColor), s.Padding(12), s.Radius(12), s.Gap(6)).Children(func() {
				line(func() {
					statusDot(p.color)
					ui.Text(v.tr(p.key)).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
					ui.Text(func() string { return phase(p.duration(check())) }).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.Dynamic(func() s.Attr { return s.TextColor(latencyInk.color(p.duration(check()), false)) }))
				})
				note := func() (string, s.Color) {
					c := check()
					switch {
					case p.key == keyDiagnosticTls && c.TLSVersion != emptyString:
						return c.TLSVersion + tripleSpace + c.Issuer, s.Palette.TextMuted
					case p.key == keyDiagnosticFirst && c.Status > 0:
						if passed(c) && cdnRootResponse(c) {
							return v.tr(keyLocalCdn)(), s.Palette.TextMuted
						}
						return checkLabel(v.language.Get(), c), s.Palette.TextMuted
					case p.key == keyDiagnosticDns && c.Route == sourceOfficialMapping:
						return textHelloGitHub, s.Palette.TextMuted
					}
					b := c.Baseline
					label := v.tr(keySystemBase)() + tripleSpace
					if b == nil || p.duration(*b) <= 0 {
						return label + emDash, s.Palette.TextMuted
					}
					label += phase(p.duration(*b))
					if b.Error != emptyString {
						label += tripleSpace + v.tr(keyCheckFailed)()
					}
					return label, latencyInk.color(p.duration(*b), b.Error != emptyString)
				}
				ui.Text(func() string { text, _ := note(); return text }).Style(captionStyle, s.SingleLine(true), s.Dynamic(func() s.Attr {
					_, ink := note()
					return s.TextColor(ink)
				})).TooltipTruncated()
			})
		}
	})
	ui.Box().Style(grid, hairline, s.Radius(14), s.Padding(14, 16), s.Gap(16), s.Background(pair(hexF8FAFF, hex202737))).Children(func() {
		field := func(k string, value func(network.Check) string) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Text(v.tr(k)).Style(captionStyle, s.TextColor(pair(hex59647C, hexABB6CF)))
				ui.Text(func() string { return orDash(value(check())) }).Style(labelStyle, s.MaxLines(2), s.Dynamic(func() s.Attr {
					if k == keyDiagnosticIp {
						return s.Font(monospaceFont)
					}
					if k == keyDiagnosticTotal {
						return s.TextColor(checkColor(check()))
					}
					return s.TextColor(s.Palette.Text)
				})).TooltipTruncated().Selectable()
			})
		}
		field(keyDiagOriginal, func(c network.Check) string { return c.Host })
		field(keyDiagnosticIp, func(c network.Check) string { return c.IP })
		field(keyDiagnosticRoute, func(c network.Check) string {
			if c.SyntheticDNS {
				return textTUNFakeIP
			}
			if c.Route == sourceLocalPreference {
				return v.tr(keyLocalLive)()
			}
			if c.Route == sourceOfficialMapping {
				return v.tr(keyShortMapping)()
			}
			if c.Route == sourceSystemDNS {
				return v.tr(keyDiagnosticBefore)()
			}
			return c.Route
		})
		field(keyDiagVerify, func(c network.Check) string {
			if c.Issuer == emptyString {
				return c.TLSVersion
			}
			return c.TLSVersion + doubleSpace + c.Issuer
		})
		field(keyDiagnosticStatus, func(c network.Check) string {
			if passed(c) && cdnRootResponse(c) {
				return textHTTP404 + v.tr(keyLocalCdn)()
			}
			return checkLabel(v.language.Get(), c)
		})
		field(keyDiagnosticTotal, func(c network.Check) string { return phase(c.Duration) })
		field(keyDiagTestTime, func(c network.Check) string { return c.At.Local().Format(timestampLayout) })
		field(keyDiagReuse, func(c network.Check) string {
			if c.IP == emptyString {
				return emDash
			}
			if c.Reused {
				return v.tr(keyReused)()
			}
			return v.tr(keyDiagFresh)()
		})
	})
	ui.Show(func() bool { b := check().Baseline; return b != nil && (b.IP != emptyString || b.SyntheticDNS) }, func() {
		line(func() {
			ui.Text(func() string {
				b := check().Baseline
				if b == nil {
					return emptyString
				}
				label := v.tr(keySystemBase)()
				if b.SyntheticDNS {
					label += paddedFakeIPLabel
				}
				status := checkLabel(v.language.Get(), *b)
				if passed(*b) && cdnRootResponse(*b) {
					status = v.tr(keyDiagnosticReachable)()
				}
				return label + tripleSpace + orDash(b.IP) + tripleSpace + status
			}).Style(captionStyle, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).TooltipTruncated().Selectable()
			ui.Text(func() string {
				if b := check().Baseline; b != nil {
					return phase(b.Duration)
				}
				return emDash
			}).Style(captionStyle, s.FontWeight(s.Semibold), s.Dynamic(func() s.Attr {
				if b := check().Baseline; b != nil {
					return s.TextColor(checkColor(*b))
				}
				return s.Of()
			}))
		})
	})
	ui.Row().Style(rowStyle, s.Background(insetColor), s.Radius(12), s.Padding(8, 12)).Children(func() {
		ui.Text(func() string {
			label := v.tr(keyDiagIndependent)()
			for _, r := range v.relays.Get() {
				if r.RangeReadable || r.Error != emptyString || r.Status > 0 {
					return label + doubleSpace + r.ID + tripleSpace + v.relayStatusText(r.ID)
				}
			}
			return label + tripleSpace + v.tr(keyNotChecked)()
		}).Style(captionStyle, s.MinWidth(0), s.Shrink(1), s.MaxLines(2))
		ui.Text(v.tr(keyDiagNote)).Style(flexible, captionStyle)
		v.ioButton(v.tr(keyDiagCheckHost), func() { v.check(check().Host) }).Style(controlStyle, s.FontSize(12), s.TextColor(accentText), s.Background(panelColor)).Disabled(v.checking)
	})
	ui.Show(func() bool { return check().Error != emptyString }, func() {
		ui.Text(func() string {
			switch message := check().Error; message {
			case keyTimeout:
				return v.tr(keyDiagTimedOut)()
			case codeConnectionFailed:
				return v.tr(keyCheckFailed)()
			default:
				return v.failureReason(message, keyNetworkFailed)
			}
		}).Style(captionStyle).Selectable()
	})
}
