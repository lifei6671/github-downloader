package ui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

func serviceKey(host string) string {
	switch host {
	case githubHost:
		return keyIpWeb
	case apiHost:
		return keyIpApi
	case releaseAssetsHost:
		return keyIpRelease
	case objectsHost:
		return keyIpObjects
	case rawHost:
		return keyIpIcons
	default:
		return keyDomain
	}
}

func (v *desktopShell) addressTable() {
	wide := func() bool { return v.layout.Get().settingsWidth >= dip790 }
	columns := s.Dynamic(func() s.Attr {
		if wide() {
			return s.Columns(s.Tracks(s.Fr(columnWeight1p4), s.Fr(flexUnit), s.Fr(columnWeight1p1), s.Fixed(dip108)))
		}
		return s.Columns(s.Tracks(s.Fr(columnWeight1p25), s.Fr(flexUnit), s.Fixed(dip108)))
	})
	row := s.Of(s.Width(s.Fill), columns, s.Gap(dip12), s.Align(s.Center))
	ui.Column().Style(panelStyle, s.Padding(dip16, dip18, dip8)).Children(func() {
		ui.Text(v.tr(keyIpList)).Style(headingStyle)
		ui.Text(func() string {
			if !v.mapping.Get() {
				return v.tr(keyIpOffHint)()
			}
			return v.tr(keyIpListHint)()
		}).Style(captionStyle, s.Width(s.Fill), s.Padding(dip5, dip0, dip16))
		ui.Box().Style(row, s.Padding(dip0, dip0, dip9)).Children(func() {
			ui.Text(v.tr(keyDomain)).Style(captionStyle)
			ui.Show(wide, func() { ui.Text(v.tr(keyIpAddress)).Style(captionStyle) })
			ui.Text(v.tr(keyPreferred)).Style(captionStyle)
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() { ui.Text(v.tr(keyActions)).Style(captionStyle) })
		})
		for _, host := range network.CandidateHosts() {
			editing := ui.NewSignal(false)
			draft := ui.NewSignal(emptyString)
			ips := ui.NewMemoFunc(func() []string {
				if v.sourceState() != keySourceValid {
					return nil
				}
				return v.hosts.Get().Entries[host]
			}, slices.Equal[[]string])
			preferenceDivider()
			ui.Box().Style(row, s.Padding(dip11, dip0)).Children(func() {
				ui.Column().Style(s.MinWidth(dip0), s.Width(s.Fill), s.Gap(dip3)).Children(func() {
					ui.Text(v.tr(serviceKey(host))).Style(labelStyle)
					ui.Text(host).Style(captionStyle, s.Font(monospaceFont), s.Width(s.Fill), s.MaxLines(dip2)).Tooltip(host)
				})
				ui.Show(wide, func() {
					ui.Text(func() string {
						if len(ips.Get()) == emptyCount {
							return v.noSuggestedIP()
						}
						return strings.Join(ips.Get(), lineBreak)
					}).Style(s.Width(s.Fill), s.Font(monospaceFont), s.FontSize(fontSize12), s.MaxLines(dip3), s.Dynamic(func() s.Attr {
						if len(ips.Get()) == emptyCount {
							return s.TextColor(s.Palette.TextMuted)
						}
						return s.TextColor(s.Palette.Text)
					})).TooltipTruncated()
				})
				v.addressPriority(host)
				action := func() string {
					if editing.Get() {
						return v.tr(keyCollapse)()
					}
					return v.tr(keyIpEdit)()
				}
				ui.Button(emptyString).Label(action).Expanded(editing).Disabled(func() bool { return !editing.Get() && !v.mapping.Get() && v.preferred.Get()[host].ip == emptyString }).Style(controlStyle, s.Direction(s.Horizontal), s.Padding(dip0, dip6), s.TextColor(accentText), s.Gap(dip2), s.Justify(s.Center), s.Align(s.Center)).OnClick(func() { editing.Set(!editing.Peek()) }).Children(func() {
					ui.Text(action).Style(s.FontSize(fontSize12), s.SingleLine(true))
					disclosureArrow(editing.Get)
				})
			})
			v.localResultRow(host)
			disclosure(editing.Get, s.Padding(dip0, dip0, dip10), func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(dip12), s.Background(insetColor), s.Radius(dip12), s.Gap(dip8)).Children(func() {
					v.addressOptions(host, ips.Get, draft)
				})
			})
		}
	})
}

func (v *desktopShell) addressPriority(host string) {
	manual := func() manualIP { return v.preferred.Get()[host] }
	local := func() network.LocalChoice { return v.localIPs.Get()[host] }
	mode := func() string {
		switch {
		case !v.mapping.Get():
			return keyIpOff
		case manual().ip != emptyString:
			return keyIpManual
		case local().IP != emptyString:
			return keyIpLocal
		default:
			return keyIpAuto
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(dip0), s.Align(s.Start), s.Gap(dip3)).Children(func() {
		ui.Row().Style(rowStyle, s.Gap(dip5), s.Wrap(true)).Children(func() {
			ui.Text(func() string { return v.tr(mode())() }).Style(s.Dynamic(func() s.Attr {
				switch mode() {
				case keyIpManual:
					return badgeStyle(latencyInk.slow, latencyFill.slow)
				case keyIpLocal:
					return badgeStyle(latencyInk.fast, latencyFill.fast)
				case keyIpAuto:
					return badgeStyle(accentText, navSelectionColor)
				default:
					return badgeStyle(s.Palette.TextMuted, insetColor)
				}
			}))
			ui.Show(func() bool { return mode() == keyIpManual }, func() {
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyIpUntil)(), manual().until.Local().Format(clockLayout)) }).Style(captionStyle)
			})
		})
		ui.Show(func() bool { return mode() == keyIpManual || mode() == keyIpLocal }, func() {
			ui.Text(func() string {
				if ip := manual().ip; ip != emptyString {
					return ip
				}
				return local().IP
			}).Style(s.FontSize(fontSize12), s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
		})
	})
}

func (v *desktopShell) noSuggestedIP() string {
	if v.sourceState() == keySourceStale {
		return v.tr(keySourceStale)()
	}
	return v.tr(keyNoMapping)()
}

func (v *desktopShell) addressOptions(host string, ips func() []string, draft *ui.Signal[string]) {
	busy := func() bool { return v.busy.Get() || v.saving.Get() || v.selecting.Get() }
	ui.Show(func() bool { return v.preferred.Get()[host].ip != emptyString }, func() {
		line(func() {
			ui.Text(func() string { return v.tr(keyIpManual)() + doubleSpace + v.preferred.Get()[host].ip }).Style(flexible, s.FontSize(fontSize12), s.SingleLine(true)).TooltipTruncated()
			v.ioButton(v.tr(keyAutoIp), func() { v.setCandidate(host, emptyString, true, nil) }).Style(settingsAction, s.Background(panelColor)).Disabled(busy)
		})
	})
	ui.Show(v.mapping, func() {
		result := func() network.LocalResult { return v.localResults.Get()[host] }
		tested := func() bool { return result().State != emptyString }
		options := func() []network.LocalChoice {
			if !tested() {
				var raw []network.LocalChoice
				for _, ip := range ips() {
					raw = append(raw, network.LocalChoice{IP: ip})
				}
				return raw
			}
			now := v.clock.Get()
			var verified []network.LocalChoice
			for _, p := range result().Verified {
				if now.Before(p.Until) {
					verified = append(verified, p)
				}
			}
			return verified
		}
		ui.Text(func() string {
			if tested() {
				return v.tr(keyLocalUsable)()
			}
			return v.tr(keyIpAddress)()
		}).Style(captionStyle)
		ui.Show(func() bool { return len(options()) == emptyCount }, func() {
			ui.Text(func() string {
				if tested() {
					return v.tr(keyLocalNoVerified)()
				}
				return v.noSuggestedIP()
			}).Style(captionStyle)
		})
		ui.For(options, func(p network.LocalChoice) string { return p.IP }, func(p network.LocalChoice) {
			ip := p.IP
			line(func() {
				ui.Column().Style(flexible, s.Gap(dip3)).Children(func() {
					ui.Text(ip).Style(s.Width(s.Fill), s.Font(monospaceFont), s.FontSize(fontSize12), s.SingleLine(true)).Tooltip(ip)
					if !p.Until.IsZero() {
						ui.Text(func() string { return v.localSources(p) }).Style(captionStyle, s.Width(s.Fill))
					}
				})
				if !p.Until.IsZero() {
					ui.Text(textHttps+singleSpace+phase(p.Median())).Style(captionStyle, s.SingleLine(true), s.TextColor(latencyInk.color(p.Median(), false)))
				}
				ui.Show(func() bool { return v.preferred.Get()[host].ip != ip }, func() {
					v.ioButton(v.tr(keyPrefer), func() { v.setCandidate(host, ip, false, nil) }).Style(settingsAction, s.TextColor(accentText), s.Background(panelColor)).Disabled(busy)
				}, func() { ui.Text(v.tr(keyIpManual)).Style(captionStyle) })
			})
		})
		v.lookupDetails(result)
		preferenceDivider()
		ui.Text(v.tr(keyIpCustom)).Style(captionStyle)
		v.candidateInput(host, draft)
	}, func() { ui.Text(v.tr(keyLocalDisabled)).Style(captionStyle) })
}

func (v *desktopShell) lookupDetails(result func() network.LocalResult) {
	ui.Show(func() bool { return len(result().Checks) > emptyCount }, func() {
		preferenceDivider()
		ui.Text(v.tr(keyLocalChecks)).Style(captionStyle)
		for _, family := range []network.AddressFamily{network.FamilyIPv4, network.FamilyIPv6} {
			summary := func() string {
				var parts []string
				for _, check := range result().Checks {
					if check.Family != family {
						continue
					}
					label := v.tr(string(check.Reason))()
					if check.Status != noHTTPStatus {
						label = fmt.Sprintf(label, check.Status)
					}
					parts = append(parts, fmt.Sprintf(checkCountFormat, label, check.Count))
				}
				return strings.Join(parts, wideSlash)
			}
			ui.Show(func() bool { return summary() != emptyString }, func() {
				line(func() {
					ui.Text(string(family)).Style(s.FontSize(fontSize12), s.Width(dip128))
					ui.Text(summary).Style(captionStyle, flexible)
				})
			})
		}
	})
	queries := func() []network.DoHLookup { return result().Lookups }
	ui.Show(func() bool { return len(queries()) > emptyCount }, func() {
		preferenceDivider()
		ui.Text(v.tr(keyLocalLookups)).Style(captionStyle)
		ui.For(queries, func(q network.DoHLookup) string { return q.Provider + string(q.Family) }, func(q network.DoHLookup) {
			line(func() {
				ui.Text(q.Provider+doubleSpace+string(q.Family)).Style(s.FontSize(fontSize12), s.Width(dip128))
				ui.Text(func() string {
					if q.Status != noHTTPStatus {
						return fmt.Sprintf(v.tr(string(q.Reason))(), q.Status)
					}
					if q.Reason != emptyString {
						return v.tr(string(q.Reason))()
					}
					if q.Answers == emptyCount {
						return v.tr(keyLocalNoAnswer)()
					}
					return fmt.Sprintf(v.tr(keyLocalAnswers)(), q.Answers)
				}).Style(captionStyle, flexible)
				ui.Text(phase(q.Duration)).Style(captionStyle, s.SingleLine(true))
			})
		})
	})
}

const (
	checkCountFormat = "%s × %d"
)
