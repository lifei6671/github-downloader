package ui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

func (v *desktopShell) overview() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 2, 16), s.Gap(20)).Children(func() {
		ui.Column().Style(panelStyle, s.Padding(22, 24), s.Gap(20)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(48), s.Height(48), s.Radius(16), s.Background(navSelectionColor), s.Padding(12), s.Shrink(0)).Children(func() {
					ui.Icon(icons.Must("shield-check")).Style(s.Width(24), s.Height(24), s.TextColor(accentText))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
					ui.Text(func() string {
						key := "connection_unchecked"
						if v.checking.Get() {
							key = "checking"
						} else if len(v.checks.Get()) > 0 {
							key = "connection_checked"
							for _, c := range v.checks.Get() {
								if c.Error != "" || c.Status >= 400 {
									key = "connection_attention"
									break
								}
							}
						}
						return locales.T(v.language.Get(), key)
					}).Style(s.FontSize(20), s.FontWeight(s.Medium))
					ui.Text(func() string {
						key := "mapping_enabled"
						if !v.mapping.Get() {
							key = "mapping_disabled"
						}
						return locales.T(v.language.Get(), key)
					}).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
				})
				ui.Switch(v.mapping, "").Label(v.tr("mapping_toggle")).Disabled(v.checking).OnChange(func() { v.setMapping(v.mapping.Peek()) }).Tooltip(v.tr("mapping_toggle"))
			})
			divider()
			ui.Row().Style(s.Width(s.Fill), s.Gap(24)).Children(func() {
				v.metric("average_response", func() string {
					stats := requestStats(v.observations.Get())
					if stats.responded == 0 {
						return "—"
					}
					return fmt.Sprintf("%d ms", stats.average.Milliseconds())
				}, false)
				v.metric("official_success", func() string {
					stats := requestStats(v.observations.Get())
					if stats.total == 0 {
						return "—"
					}
					return fmt.Sprintf("%.1f%%", 100*float64(stats.success)/float64(stats.total))
				}, true)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(v.tr("domain_connections")).Style(s.FontSize(14), s.FontWeight(s.Medium), s.Grow(1))
			ui.Button(v.tr("check_all")).Style(quietButtonStyle, s.TextColor(accentText), s.FontSize(14), s.Padding(4, 0)).Disabled(v.checking).OnClick(func() { v.check("") })
		})
		ui.Column().Style(panelStyle, s.Padding(0, 18)).Children(func() {
			for i, host := range network.DiagnosticHosts() {
				if i > 0 {
					divider()
				}
				v.domainRow(host)
			}
			divider()
			ui.Button("").Label(v.tr("channels")).Style(quietButtonStyle, s.Width(s.Fill), s.Padding(16, 0)).OnClick(func() { v.page.Set(pageChannels) }).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
					statusDot(s.Palette.TextMuted)
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text(v.tr("third_party")).Style(s.FontSize(14))
						ui.Text(v.tr("relay_order")).Style(captionStyle)
					})
					ui.Text(func() string {
						key := "fallback_disabled"
						if v.fallback.Get() {
							key = "fallback_enabled"
						}
						return locales.T(v.language.Get(), key)
					}).Style(captionStyle)
					ui.Icon(icons.Must("arrow-right-s")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
		v.sourcePanel()
	})
}

func (v *desktopShell) metric(key string, value func() string, success bool) {
	ui.Column().Style(s.Grow(1), s.Gap(12)).Children(func() {
		ui.Text(v.tr(key)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		style := s.Of(s.FontSize(20), s.FontWeight(s.Bold))
		if success {
			style = s.Of(style, s.Dynamic(func() s.Attr {
				stats := requestStats(v.observations.Get())
				if stats.total == 0 {
					return s.TextColor(s.Palette.TextMuted)
				}
				if stats.success == 0 {
					return s.TextColor(s.Palette.Danger)
				}
				if stats.success < stats.total {
					return s.TextColor(s.Palette.Warning)
				}
				return s.TextColor(s.Palette.Success)
			}))
		}
		ui.Text(value).Style(style)
	})
}

func (v *desktopShell) domainRow(host string) {
	ui.Button("").Label(func() string { return host + " " + locales.T(v.language.Get(), "diagnostics") }).Style(quietButtonStyle, s.Width(s.Fill), s.Padding(16, 0)).OnClick(func() { v.page.Set(pageDiagnostics) }).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Dynamic(func() s.Attr {
				c, ok := latestCheck(v.checks.Get(), host)
				if !ok {
					return s.Background(s.Palette.TextMuted)
				}
				if c.Error != "" {
					return s.Background(s.Palette.Danger)
				}
				if c.Status >= 400 {
					return s.Background(s.Palette.Warning)
				}
				return s.Background(s.Palette.Success)
			})).Style(s.Shrink(0))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(host).Style(s.FontSize(14), s.SingleLine(true)).Tooltip(host)
				ui.Text(func() string {
					if c, ok := latestCheck(v.checks.Get(), host); ok {
						return checkLabel(v.language.Get(), c)
					}
					return locales.T(v.language.Get(), "not_checked")
				}).Style(captionStyle)
			})
			ui.Text(func() string {
				if c, ok := latestCheck(v.checks.Get(), host); ok && c.Error == "" {
					return fmt.Sprintf("%d ms", c.Duration.Milliseconds())
				}
				return "—"
			}).Style(captionStyle, s.Shrink(0))
			ui.Icon(icons.Must("arrow-right-s")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.Shrink(0))
		})
	})
}

func (v *desktopShell) sourcePanel() {
	ui.Column().Style(panelStyle, s.Padding(20, 24), s.Gap(12)).Children(func() {
		ui.Text(v.tr("hosts_source")).Style(s.FontSize(14), s.FontWeight(s.Medium))
		ui.Text(func() string {
			at := v.hosts.Get().ConfirmedAt
			if at.IsZero() {
				return "hosts.json"
			}
			return "hosts.json / " + at.Local().Format("01-02 15:04")
		}).Style(captionStyle)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Text(func() string {
				key := "source_missing"
				at := v.hosts.Get().ConfirmedAt
				if !at.IsZero() {
					key = "source_valid"
					if v.clock.Get().Sub(at) > 2*time.Hour {
						key = "source_stale"
					}
				}
				return locales.T(v.language.Get(), key)
			}).Style(s.FontSize(12), s.Grow(1), s.TextColor(s.Palette.TextMuted))
			ui.Button(v.tr("update_now")).Style(controlStyle, s.Background(navSelectionColor), s.TextColor(accentText)).Disabled(v.busy).OnClick(v.refresh)
		})
	})
}

func (v *desktopShell) diagnostics() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 2, 16), s.Gap(20)).Children(func() {
		ui.Row().Style(panelStyle, s.Padding(20, 24), s.Align(s.Center), s.Gap(16)).Children(func() {
			ui.Text(v.tr("https_checks")).Style(s.FontSize(14), s.FontWeight(s.Medium), s.Grow(1))
			ui.Button(v.tr("check_all")).Style(controlStyle).Disabled(v.checking).OnClick(func() { v.check("") })
		})
		for _, host := range network.DiagnosticHosts() {
			ui.Column().Style(panelStyle, s.Padding(20, 24), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(host).Style(s.FontSize(14), s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					ui.Button(v.tr("check")).Label(func() string { return locales.T(v.language.Get(), "check") + " " + host }).Style(controlStyle).Disabled(v.checking).OnClick(func() { v.check(host) })
				})
				ui.Text(func() string {
					if c, ok := latestCheck(v.checks.Get(), host); ok {
						return checkLabel(v.language.Get(), c) + " / " + fmt.Sprint(c.Duration.Milliseconds()) + " ms / " + c.At.Local().Format("15:04:05")
					}
					return locales.T(v.language.Get(), "not_checked")
				}).Style(captionStyle)
				ui.Text(func() string {
					if c, ok := latestCheck(v.checks.Get(), host); ok {
						return c.Error
					}
					return ""
				}).Style(captionStyle, s.MaxLines(3)).TooltipTruncated()
			})
		}
		ui.Text(v.tr("https_check_note")).Style(captionStyle)
	})
}

func (v *desktopShell) ipDatabase() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 2, 16), s.Gap(20)).Children(func() {
		v.sourcePanel()
		for _, host := range network.DiagnosticHosts() {
			ui.Column().Style(panelStyle, s.Padding(20, 24), s.Gap(12)).Children(func() {
				ui.Text(host).Style(s.FontSize(14), s.FontWeight(s.Medium))
				ui.Text(func() string {
					ips := v.hosts.Get().Entries[host]
					if len(ips) == 0 {
						return locales.T(v.language.Get(), "no_mapping")
					}
					return strings.Join(ips, "\n")
				}).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			})
		}
	})
}

func (v *desktopShell) channels() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 2, 16), s.Gap(20)).Children(func() {
		ui.Column().Style(panelStyle, s.Padding(24), s.Gap(16)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.Must("server")).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.TextMuted))
				ui.Text(v.tr("relay_title")).Style(s.FontSize(20), s.FontWeight(s.Medium), s.Grow(1))
				ui.Switch(v.fallback, "").Label(v.tr("fallback_toggle")).Disabled(v.busy).OnChange(func() { v.setFallback(v.fallback.Peek()) }).Tooltip(v.tr("fallback_toggle"))
			})
			ui.Text(v.tr("channels_note")).Style(captionStyle)
		})
		ui.Column().Style(panelStyle, s.Padding(0, 24)).Children(func() {
			for i, source := range network.RelaySources() {
				if i > 0 {
					divider()
				}
				ui.Row().Style(s.Width(s.Fill), s.Padding(16, 0), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
						ui.Text(source.Name).Style(s.FontSize(14), s.FontWeight(s.Medium))
						ui.Text(source.Host).Style(captionStyle, s.SingleLine(true)).Tooltip(source.Host)
					})
					ui.Text(func() string { return v.relayStatusText(source.ID) }).Style(captionStyle, s.SingleLine(true))
					ui.Button(v.tr("check")).Label(func() string { return locales.T(v.language.Get(), "check") + " " + source.Name }).Style(quietButtonStyle, s.FontSize(12), s.TextColor(accentText)).Disabled(func() bool { return v.probing.Get() != "" }).OnClick(func() { v.probeRelay(source.ID) })
					ui.Button(v.tr("service_policy")).Label(func() string { return locales.T(v.language.Get(), "service_policy") + " " + source.Name }).Style(quietButtonStyle, s.FontSize(12), s.TextColor(accentText)).OnClick(func() { v.openPolicy(source.PolicyURL) })
				})
			}
		})
	})
}

func (v *desktopShell) relayStatusText(id string) string {
	if v.probing.Get() == id {
		return locales.T(v.language.Get(), "checking")
	}
	for _, item := range v.relays.Get() {
		if item.ID == id {
			if item.CoolingUntil.After(v.clock.Get()) {
				return locales.T(v.language.Get(), "relay_cooling") + " / " + item.CoolingUntil.Local().Format("15:04:05")
			}
			if item.Error != "" {
				return locales.T(v.language.Get(), "check_failed")
			}
			if item.RangeReadable {
				return locales.T(v.language.Get(), "relay_range_readable")
			}
			if item.Status > 0 {
				return fmt.Sprintf("HTTP %d", item.Status)
			}
		}
	}
	return locales.T(v.language.Get(), "not_checked")
}

func divider() {
	ui.Box().Style(s.Width(s.Fill), s.Height(float32(.5)), s.Background(separatorColor), s.Shrink(0))
}
func statusDot[C s.ColorValue](color C) {
	ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(color), s.Shrink(0))
}

func latestCheck(items []network.Check, host string) (network.Check, bool) {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Host == host {
			return items[i], true
		}
	}
	return network.Check{}, false
}
func checkLabel(lang string, c network.Check) string {
	if c.Error != "" {
		return locales.T(lang, "check_failed")
	}
	return fmt.Sprintf("HTTPS / HTTP %d", c.Status)
}

type requestSummary struct {
	total, success, responded int
	average                   time.Duration
}

func requestStats(items []network.Observation) requestSummary {
	var out requestSummary
	for _, o := range items {
		if o.Route != "official-mapping" && o.Route != "system-dns" {
			continue
		}
		out.total++
		if o.Status > 0 {
			out.responded++
			out.average += o.Duration
		}
		if o.Error == "" && o.Status >= 200 && o.Status < 400 {
			out.success++
		}
	}
	if out.responded > 0 {
		out.average /= time.Duration(out.responded)
	}
	return out
}
