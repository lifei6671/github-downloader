package ui

import (
	"fmt"
	"math"
	"net/http"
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
	pairs := emptyCount
	for _, c := range items {
		b := c.Baseline
		if b == nil || c.SyntheticDNS || b.SyntheticDNS || !passed(c) || !passed(*b) || b.Duration <= noLatency || c.Duration <= noLatency {
			continue
		}
		pairs++
		old += b.Duration
		current += c.Duration
	}
	if old == noLatency {
		return latencyComparison{keyImprovement, emDash, noChange}
	}
	delta := math.Round(percentScale * float64(old-current) / float64(old))
	if delta < noChange {
		return latencyComparison{keyLatencyIncrease, fmt.Sprintf(percentFormat, -delta), pairs}
	}
	if delta == noChange {
		return latencyComparison{keyLatencyChange, zeroPercent, pairs}
	}
	return latencyComparison{keyImprovement, fmt.Sprintf(percentFormat, delta), pairs}
}

func cdnRootResponse(c network.Check) bool {
	return c.Status == http.StatusNotFound && (c.Host == releaseAssetsHost || c.Host == objectsHost || c.Host == network.ArchiveHost)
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
		return emptyString
	}
	parts := []string{c.Host, checkLabel(v.language.Peek(), c), phase(c.Duration)}
	if c.Error != emptyString {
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
		if p.d > noLatency {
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
		if len(items) > emptyCount {
			return items[firstIndex]
		}
		return network.Check{}
	})
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip2, dip2, dip6), s.Gap(dip16)).Children(func() {
		v.diagnosticSummary()
		var details ui.Element
		show := func(host string) {
			selected.Set(host)
			if !expanded.Peek() {
				expanded.Set(true)
				return
			}
			details.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start, Animation: &ui.Animation{Duration: motionMillis180 * time.Millisecond, Ease: ui.EaseOut}})
		}
		v.serviceTable(func() string {
			if expanded.Get() {
				return current.Get().Host
			}
			return emptyString
		}, show)
		ui.Row().Style(panelStyle, s.Padding(dip8, dip16), s.Gap(dip12), s.Align(s.Center)).Children(func() {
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
			}).Style(captionStyle, flexible, s.MaxLines(dip3)).TooltipTruncated()
			ui.Button(v.tr(keyDiagManage)).Style(controlStyle, s.Height(dip30), s.FontSize(fontSize12), hairline, s.TextColor(accentText)).OnClick(func() { v.openSettings(pageChannels) })
		})
		details = ui.Column().Style(panelStyle, s.Padding(dip16, dip16), s.Gap(dip0))
		details.Children(func() {
			line(func() {
				ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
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
				ui.Button(label).Expanded(expanded).Style(controlStyle, s.Height(dip36), s.Padding(dip0, dip18), s.MinWidth(dip102), s.Dynamic(func() s.Attr {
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
				body := ui.Column().Style(foldMotion, s.Width(s.Fill), s.Gap(dip14), s.Padding(dip14, dip0, dip0))
				moving := body.Transitioning()
				size := details.Size()
				settled := false
				ui.Watch(size.Get, func(now, prev ui.Size) {
					if !settled && now.Height > prev.Height && v.page.Peek() == pageDiagnostics {
						details.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
						settled = !moving.Get() && prev.Height > dip0
					}
				})
				body.Children(func() {
					ui.Show(func() bool { return current.Get().Host != emptyString }, func() {
						divider()
						ui.Row().Style(rowStyle, s.Wrap(true)).Children(func() {
							for _, host := range diagnosticTargets() {
								ui.Show(func() bool { _, ok := latestCheck(v.checks.Get(), host); return ok }, func() {
									ui.Button(host).AccessSelected(func() bool { return current.Get().Host == host }).Style(controlStyle, pressOnlyTransition, s.Height(dip28), s.Padding(dip0, dip10), s.FontSize(fontSize12), s.Dynamic(func() s.Attr {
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
							if summary == emptyString {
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
		n := firstIndex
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
	compact := func() bool { return v.layout.Get().width < dip930 }
	ui.Row().Style(panelStyle, nightFill, s.Padding(dip22, dip24), s.MinHeight(dip142), s.Align(s.Center), s.Gap(dip16)).Children(func() {
		ui.Show(func() bool { return !compact() }, func() {
			ui.DynamicOn(ready, func(ok bool) {
				icon, ink, fill := iconFocus3, white, s.Hex(hexFFFFFF28)
				if ok {
					icon, ink, fill = iconShieldCheck, green, mint
				}
				ui.Box().Style(s.Width(dip56), s.Height(dip56), s.Radius(dip16), s.Padding(dip12), s.Background(fill)).Children(func() {
					ui.Icon(icons.Must(icon)).Style(s.Width(dip32), s.Height(dip32), s.TextColor(ink))
				})
			})
		})
		ui.Column().Style(flexible, s.Gap(dip10)).Children(func() {
			ui.Row().Style(rowStyle, s.Wrap(true)).Children(func() {
				ui.Text(func() string {
					if ready() {
						if recovered() > emptyCount {
							return v.tr(keyDiagOptimized)()
						}
						return v.tr(keyDiagnosticOk)()
					}
					return v.conclusion()
				}).Style(s.FontSize(fontSize24), s.FontWeight(s.Semibold), s.TextColor(white))
				ui.Show(ready, func() {
					ui.Row().Style(s.Padding(dip3, dip10), s.Radius(dip12), s.Align(s.Center), s.Background(mint), s.Gap(dip5)).Children(func() {
						statusDot(green)
						ui.Text(v.tr(keyDiagStatus)).Style(s.FontSize(fontSize12), s.TextColor(green))
					})
				})
			})
			ui.Text(func() string {
				items := v.checks.Get()
				if len(items) == emptyCount {
					if v.proxyActive() {
						return v.proxyName()
					}
					if v.mapping.Get() {
						return v.tr(keyMappingEnabled)()
					}
					return v.tr(keyMappingDisabled)()
				}
				if n := recovered(); n > firstIndex {
					return fmt.Sprintf(v.tr(keyDiagRecovery)(), n)
				}
				return fmt.Sprintf(v.tr(keyDiagSummary)(), len(items), countPassed(items, false))
			}).Style(bodyStyle, s.TextColor(s.Hex(hexC9CDDC)))
			small := s.Of(quietButtonStyle, s.Height(dip28), s.Padding(dip0, dip10), s.FontSize(fontSize12), s.Background(s.Hex(hexFFFFFF28)), s.TextColor(white), s.Hover(s.Background(s.Hex(hexFFFFFF40))), s.Pressed(s.Background(s.Hex(hexFFFFFF28))))
			ui.Row().Style(rowStyle, s.Gap(dip5), s.Wrap(true)).Children(func() {
				ui.Button(v.tr(keyDiagQuery)).Style(small, s.TextColor(green), s.Background(mint), s.Hover(s.Background(white)), s.Pressed(s.Background(mint))).OnClick(func() { v.page.Set(pageRelease) })
				v.feedbackButton(v.tr(keyDiagRefresh), v.refresh).Style(small).Disabled(v.refreshDisabled)

			})
		})
		ui.Box().Style(s.Width(float32(ratio0p5)), s.Height(dip52), s.Background(s.Hex(hexFFFFFF42)))
		change := ui.NewMemo(func() latencyComparison { return comparison(v.checks.Get()) })
		for _, k := range []string{keyDiagBase, keyDiagNow, keyImprovement} {
			ui.Column().Style(s.MinWidth(dip76), s.Gap(dip6), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if k == keyImprovement {
						c := change.Get()
						label := v.tr(c.label)()
						if c.pairs > emptyCount {
							return fmt.Sprintf(v.tr(keyPairedLatency)(), label, c.pairs)
						}
						return label
					}
					return v.tr(k)()
				}).Style(s.FontSize(fontSize12), s.TextColor(s.Hex(hexD2DAEB)))
				ui.Text(func() string {
					if k == keyImprovement {
						return change.Get().value
					}
					items := v.checks.Get()
					base := k == keyDiagBase
					total := len(items)
					if base {
						total = noLatency
						for _, c := range items {
							if c.Baseline != nil {
								total++
							}
						}
					}
					if total == noLatency {
						return emDash
					}
					return fmt.Sprintf(spacedCountFormat, countPassed(items, base), total)
				}).Style(s.FontSize(fontSize24), s.TextColor(white), s.FontWeight(s.Semibold))
			})
		}
	})
}

func diagnosticTargets() []string { return append(network.DiagnosticHosts(), network.ArchiveHost) }

func (v *desktopShell) serviceTable(selected func() string, show func(string)) {
	row := s.Of(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(columnWeight33), s.Fr(columnWeight22), s.Fr(columnWeight22), s.Fr(columnWeight23))), s.Align(s.Center))
	ui.Column().Style(panelStyle, s.Padding(dip14, dip16, dip12), s.Gap(dip0)).Children(func() {
		ui.Row().Style(rowStyle, s.Padding(dip0, dip0, dip8)).Children(func() {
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
		ui.Box().Style(row, s.Padding(dip13, dip12, dip10)).Children(func() {
			for _, key := range []string{keyDiagnosticService, keyDiagBefore, keyDiagAfter} {
				ui.Text(v.tr(key)).Style(captionStyle)
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() { ui.Text(v.tr(keyResult)).Style(captionStyle) })
		})
		names := []string{keyDiagnosticSite, keyDiagnosticApi, keyDiagnosticAssets, keyDiagnosticObjects, keyDiagSource}
		divider()
		for i, host := range diagnosticTargets() {
			// Keep the highlight clear of the header rule and adjacent rows.
			ui.Box().Style(s.Height(dip4), s.Shrink(dip0))
			check := func() network.Check { c, _ := latestCheck(v.checks.Get(), host); return c }
			running := func() bool {
				return v.checking.Get() && (v.checkTarget.Get() == host || v.checkTarget.Get() == emptyString && check().Host == emptyString)
			}
			ui.Button(emptyString).Label(v.tr(names[i])).Tooltip(host).Style(quietButtonStyle, row, s.Radius(dip10), s.Height(dip42), s.Padding(dip0, dip12), s.Hover(s.Background(pair(hexF2F5FF, hex252F44))), s.Dynamic(func() s.Attr {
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
						if c.Host == emptyString && c.Status == noHTTPStatus && c.Error == emptyString {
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
					}).Style(s.FontSize(fontSize13), s.FontWeight(s.Medium), s.SingleLine(true), s.Dynamic(func() s.Attr {
						return s.TextColor(checkColor(reading()))
					})).TooltipTruncated()
				}
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Padding(dip3, dip10), s.Gap(dip4), s.Radius(dip12), s.Align(s.Center), s.Dynamic(func() s.Attr {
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
						ui.Show(running, func() { ui.Spinner().Style(s.Width(dip13), s.Height(dip13)) }, func() {
							ui.Show(func() bool { return passed(check()) }, func() {
								ui.Show(func() bool { return restored(check()) }, func() { ui.Icon(icons.Must(iconShieldCheck)).Style(ink, s.Width(dip14), s.Height(dip14)) }, func() { ui.Icon(icons.Must(iconCheckboxCircle)).Style(ink, s.Width(dip14), s.Height(dip14)) })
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
						}).Style(ink, s.FontSize(fontSize12), s.SingleLine(true))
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
		ui.Text(func() string { return phase(check().Duration) }).Style(s.FontWeight(s.Semibold), s.FontSize(fontSize13), s.Dynamic(func() s.Attr { return s.TextColor(checkColor(check())) }))
		space()
		ui.Text(func() string {
			if total() == noLatency {
				return emDash
			}
			var parts []string
			for i, phase := range phases {
				parts = append(parts, fmt.Sprintf(progressFormat, []string{textDNS, textTCP, textTLS, textHTTP}[i], percentScale*float64(phase.duration(check()))/float64(total())))
			}
			return strings.Join(parts, fourSpaces)
		}).Style(captionStyle)
	})
	ui.Row().Style(s.Height(dip9), s.Width(s.Fill), s.Radius(dip5), s.Overflow(s.Clip), s.Background(insetColor)).Children(func() {
		for _, p := range phases {
			ui.Box().Style(s.Height(dip9), s.Background(p.color), s.Dynamic(func() s.Attr {
				if total() <= noLatency {
					return s.Grow(dip0)
				}
				return s.Grow(int(durationScale * float64(p.duration(check())) / float64(total())))
			}))
		}
	})
	grid := s.Of(s.Width(s.Fill), s.Gap(dip12), s.Dynamic(func() s.Attr {
		if v.layout.Get().width < dip940 {
			return s.Columns(s.Repeat(dip2, s.Fr(flexUnit)))
		}
		return s.Columns(s.Repeat(dip4, s.Fr(flexUnit)))
	}))
	ui.Box().Style(grid).Children(func() {
		for _, p := range phases {
			ui.Column().Style(s.Width(s.Fill), s.Background(insetColor), s.Padding(dip12), s.Radius(dip12), s.Gap(dip6)).Children(func() {
				line(func() {
					statusDot(p.color)
					ui.Text(v.tr(p.key)).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
					ui.Text(func() string { return phase(p.duration(check())) }).Style(s.FontSize(fontSize15), s.FontWeight(s.Semibold), s.Dynamic(func() s.Attr { return s.TextColor(latencyInk.color(p.duration(check()), false)) }))
				})
				note := func() (string, s.Color) {
					c := check()
					switch {
					case p.key == keyDiagnosticTls && c.TLSVersion != emptyString:
						return c.TLSVersion + tripleSpace + c.Issuer, s.Palette.TextMuted
					case p.key == keyDiagnosticFirst && c.Status > noHTTPStatus:
						if passed(c) && cdnRootResponse(c) {
							return v.tr(keyLocalCdn)(), s.Palette.TextMuted
						}
						return checkLabel(v.language.Get(), c), s.Palette.TextMuted
					case p.key == keyDiagnosticDns && c.Route == sourceOfficialMapping:
						return textHelloGitHub, s.Palette.TextMuted
					}
					b := c.Baseline
					label := v.tr(keySystemBase)() + tripleSpace
					if b == nil || p.duration(*b) <= noLatency {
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
	ui.Box().Style(grid, hairline, s.Radius(dip14), s.Padding(dip14, dip16), s.Gap(dip16), s.Background(pair(hexF8FAFF, hex202737))).Children(func() {
		field := func(k string, value func(network.Check) string) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(dip5)).Children(func() {
				ui.Text(v.tr(k)).Style(captionStyle, s.TextColor(pair(hex59647C, hexABB6CF)))
				ui.Text(func() string { return orDash(value(check())) }).Style(labelStyle, s.MaxLines(dip2), s.Dynamic(func() s.Attr {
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
			if v.proxyActive() {
				return v.proxyName()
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
			}).Style(captionStyle, s.SingleLine(true), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated().Selectable()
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
	ui.Row().Style(rowStyle, s.Background(insetColor), s.Radius(dip12), s.Padding(dip8, dip12)).Children(func() {
		ui.Text(func() string {
			label := v.tr(keyDiagIndependent)()
			for _, r := range v.prefs.Get().VisibleRelayStatuses(v.relays.Get()) {
				if r.RangeReadable || r.Error != emptyString || r.Status > noHTTPStatus {
					if r.ID == network.BuiltinRelayID {
						r.Name = v.tr(keyRelayBuiltin)()
					}
					return label + doubleSpace + r.Name + tripleSpace + v.relayStatusText(r.ID)
				}
			}
			return label + tripleSpace + v.tr(keyNotChecked)()
		}).Style(captionStyle, s.MinWidth(dip0), s.Shrink(flexUnit), s.MaxLines(dip2))
		ui.Text(v.tr(keyDiagNote)).Style(flexible, captionStyle)
		v.ioButton(v.tr(keyDiagCheckHost), func() { v.check(check().Host) }).Style(controlStyle, s.FontSize(fontSize12), s.TextColor(accentText), s.Background(panelColor)).Disabled(v.checking)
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

const (
	durationScale = 10000
	noChange      = 0
)
