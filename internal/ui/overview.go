package ui

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

const recentHeader, recentRow = 68, 72
const routeHeight = 432

func (v *desktopShell) conclusion() string {
	key := keyConnectionUnchecked
	if v.checking.Get() {
		key = keyChecking
	} else if items := v.checks.Get(); len(items) > emptyCount {
		key = keyConnectionChecked
		if countPassed(items, false) < len(items) {
			key = keyConnectionAttention
		}
	}
	return v.tr(key)()
}

func (v *desktopShell) checkHeader(key string) {
	v.pageHeader(key, func() string {
		if key == pageDiagnostics {
			return v.tr(keyHttpsCheckNote)()
		}
		if v.proxyActive() {
			return v.conclusion() + fourSpaces + v.proxyName()
		}
		path := keyMappingEnabled
		if !v.mapping.Get() {
			path = keyMappingDisabled
		}
		return v.conclusion() + fourSpaces + v.tr(path)()
	}, func() {
		if key == pageDiagnostics {
			v.ioAction(iconPlay, func() string {
				if len(v.checks.Get()) > emptyCount {
					return v.tr(keyDiagRetry)()
				}
				return v.tr(keyDiagStart)()
			}, func() { v.check(emptyString) }).Style(v.pageActionStyle()).Disabled(v.checking)
			return
		}
		v.ioAction(iconFocus3, v.tr(keyCheckAll), func() { v.check(emptyString) }).Style(v.pageActionStyle()).Disabled(v.checking)
	})
}

func dashboardGrid(twoColumns func() bool, twoColumnGap float32) ui.Element {
	return ui.Box().Style(s.Width(s.Fill), s.Gap(dip16), s.Shrink(dip0), s.Dynamic(func() s.Attr {
		if twoColumns() {
			return s.Of(s.Columns(s.Repeat(dip2, s.Fr(flexUnit))), s.Gap(twoColumnGap))
		}
		return s.Columns(s.Tracks(s.Fr(columnWeight5), s.Fr(columnWeight4), s.Fr(columnWeight3)))
	}))
}

func (v *desktopShell) overviewDashboard(height func() float32, stack func() bool) {
	dashboardGrid(stack, dip16).Children(func() {
		card := func(chart bool, fill s.Attr, body func()) {
			ui.Column().Style(panelStyle, s.MinWidth(dip0), s.Gap(dip8), s.Padding(dip18), fill, s.Dynamic(func() s.Attr {
				if chart && stack() {
					return s.Of(s.ColumnSpan(dip2), s.Height(height()-dip96))
				}
				return s.Height(height())
			})).Children(body)
		}
		card(true, nightFill, v.latencyPanel)
		card(false, s.Of(), v.checkPanel)
		card(false, s.Of(blueFill, s.Gap(dip11)), v.sourcePanel)
	})
}

func (v *desktopShell) overview() {
	scroll := scrollView().Style(v.scrollArea(false))
	area := scroll.Size()
	stack := func() bool { return v.layout.Get().stackOverview() }
	// Exclude the heading using the actual scroll viewport. The cards
	// themselves never decide the size of this viewport.
	available := func() float32 { return max(dip0, area.Get().Height-dip18-dip16) }
	height := func() float32 { return min(dip360, max(dip286, available()*ratio0p46)) }
	lower := func() float32 {
		if stack() {
			return dip0
		}
		return max(dip0, available()-height())
	}
	// Budget the heading and insets once, then whole task rows including gaps.
	recentLimit := ui.NewMemo(func() int { return min(dip10, max(dip3, int((lower()-recentHeader)/recentRow))) })
	// Four aligned endpoint rows stay together even on tall windows.
	lowerHeight := ui.NewMemo(func() float32 {
		rows := min(len(v.tasks.Get()), recentLimit.Get())
		return min(lower(), max(routeHeight, recentHeader+recentRow*float32(rows)))
	})
	lowerMin := s.Dynamic(func() s.Attr { return s.MinHeight(lowerHeight.Get()) })
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(dip2, dip2, dip16), s.Gap(dip16)).Children(func() {
			v.overviewDashboard(height, stack)
			ui.Box().Style(s.Width(s.Fill), s.Gap(dip16), s.Dynamic(func() s.Attr {
				if stack() {
					return s.Columns(s.Tracks(s.Fr(flexUnit)))
				}
				return s.Columns(s.Tracks(s.Fr(columnWeight2), s.Fr(flexUnit)))
			})).Children(func() {
				ui.Column().Style(panelStyle, s.Padding(dip18), s.Gap(dip14), lowerMin).Children(v.routeGroups)
				ui.Column().Style(panelStyle, s.Padding(dip18), s.Gap(dip8), lowerMin).Children(func() { v.recentDownloads(recentLimit.Get) })
			})
		})
	})
}

func (v *desktopShell) latencyPanel() {
	type measurements struct {
		points []sample
		stats  requestSummary
	}
	readings := ui.NewMemoFunc(func() measurements {
		pts, stats := latencySeries(v.clock.Get(), v.observations.Get())
		return measurements{pts, stats}
	}, nil)
	line(func() {
		ui.Text(v.tr(keyAverageResponse)).Style(headingStyle, s.TextColor(white), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
		space()
		ui.Text(func() string {
			now := v.clock.Get().Local()
			return v.tr(keyLastHalfHour)() + doubleSpace + now.Add(-trendMinutes*time.Minute).Format(clockLayout) + enDash + now.Format(clockLayout)
		}).Style(s.FontSize(fontSize12), s.TextColor(s.Hex(hexD5E2DF)), s.SingleLine(true))
	})
	line(func() {
		ui.Text(func() string {
			st := readings.Get().stats
			if st.responded == emptyCount {
				return emDash
			}
			return fmt.Sprintf(millisecondFormat, float64(st.average)/float64(time.Millisecond))
		}).Style(metricStyle, s.Font(monospaceFont), s.FontSize(fontSize34), s.MinWidth(dip0), s.Shrink(flexUnit), s.Dynamic(func() s.Attr {
			st := readings.Get().stats
			return s.TextColor(nightLatencyInk.color(st.average, st.total > emptyCount && st.responded == emptyCount))
		})).TooltipTruncated()
		ui.Show(func() bool { return readings.Get().stats.responded > emptyCount }, func() {
			ui.Text(func() string {
				st := readings.Get().stats
				if v.proxyActive() {
					return v.proxyName()
				}
				if st.preferred == emptyCount {
					return v.tr(keyRouteDns)()
				}
				if st.preferred == st.responded {
					return v.tr(keyShortMapping)()
				}
				return v.tr(keyRouteMixed)()
			}).Style(badgeStyle(s.Hex(hex074F30), s.Hex(hexD8F5E5)))
		})
		space()
		ui.Text(func() string {
			st := readings.Get().stats
			if st.total == emptyCount {
				return v.tr(keyNoSamples)()
			}
			if st.total > st.responded {
				return fmt.Sprintf(v.tr(keyRouteUnanswered)(), st.total-st.responded)
			}
			return v.tr(keyRouteAvg)()
		}).Style(s.FontSize(fontSize12), s.TextColor(white), s.SingleLine(true), s.Dynamic(func() s.Attr {
			if st := readings.Get().stats; st.total > st.responded {
				return s.TextColor(nightLatencyInk.failed)
			}
			return s.Of()
		})).Tooltip(func() string {
			st := readings.Get().stats
			if st.total == emptyCount {
				return v.tr(keyNoSamples)()
			}
			return fmt.Sprintf(shareCountFormat, v.tr(keyOfficialSuccess)(), percentScale*float64(st.success)/float64(st.total), st.total)
		})
	})
	ui.Show(func() bool { return readings.Get().stats.total == emptyCount }, func() {
		ui.Column().Style(pageFill, s.Justify(s.Center), s.Align(s.Center), s.Gap(dip8)).Children(func() {
			ui.Icon(icons.Must(iconFocus3)).Style(s.Width(dip24), s.Height(dip24), s.TextColor(s.Hex(hex9CF2CF)))
			ui.Text(v.tr(keyTrendHint)).Style(captionStyle, s.TextColor(s.Hex(hexE3F5F1)))
		})
	}, func() {
		v.trend(v.clock, time.Minute*trendMinutes, func() []sample { return readings.Get().points })
	})
}

func shortHost(host string) string { return strings.TrimSuffix(host, githubContentSuffix) }
func (v *desktopShell) latestCheckTime() string {
	var last time.Time
	for _, c := range v.checks.Get() {
		if c.At.After(last) {
			last = c.At
		}
	}
	if last.IsZero() {
		return emptyString
	}
	if last.Local().Format(time.DateOnly) != v.clock.Get().Local().Format(time.DateOnly) {
		return date(last)
	}
	return last.Local().Format(clockLayout)
}

func (v *desktopShell) checkPanel() {
	line(func() {
		ui.Text(v.tr(keyHttpsChecks)).Style(headingStyle)
		space()
		ui.Text(v.latestCheckTime).Style(captionStyle)
	})
	v.checkRing()
	divider()
	for _, host := range network.DiagnosticHosts() {
		line(func() {
			color := func() s.Color {
				c, _ := latestCheck(v.checks.Get(), host)
				return checkColor(c)
			}
			ui.Box().Style(s.Width(dip7), s.Height(dip7), s.Radius(dip4), s.Dynamic(func() s.Attr { return s.Background(color()) }))
			ui.Text(shortHost(host)).Style(s.Font(monospaceFont), s.FontSize(fontSize13), flexible, s.SingleLine(true)).Tooltip(host)
			ui.Text(func() string {
				c, ok := latestCheck(v.checks.Get(), host)
				if !ok {
					return emDash
				}
				if !passed(c) {
					return checkLabel(v.language.Get(), c)
				}
				return phase(c.Duration)
			}).Style(captionStyle, s.Dynamic(func() s.Attr { return s.TextColor(color()) }))
		})
	}
}

func (v *desktopShell) sourceState() string {
	at := v.hosts.Get().ConfirmedAt
	if at.IsZero() {
		return keySourceMissing
	}
	if v.clock.Get().Sub(at) > overviewHours2*time.Hour {
		return keySourceStale
	}
	return keySourceValid
}

func (v *desktopShell) mappingCount() int {
	if v.sourceState() != keySourceValid {
		return noProgress
	}
	n := firstIndex
	for _, ips := range v.hosts.Get().Entries {
		n += len(ips)
	}
	return n
}

func (v *desktopShell) mappingTime() string {
	at := v.hosts.Get().ConfirmedAt
	if at.IsZero() {
		return emDash
	}
	if at.Local().Format(dateLayout) == v.clock.Get().Local().Format(dateLayout) {
		return at.Local().Format(clockLayout)
	}
	return at.Local().Format(monthTimeLayout)
}

func (v *desktopShell) sourceSummary(showSwitch bool) {
	label := s.Of(s.TextColor(white), s.FontSize(fontSize12), s.FontWeight(s.Medium), s.SingleLine(true))
	line(func() {
		ui.Text(v.tr(keyHostsSource)).Style(headingStyle, s.TextColor(white), flexible).TooltipTruncated()
		ui.Show(func() bool { return v.sourceState() == keySourceValid }, func() {
			ui.Row().Style(s.Align(s.Center), s.Background(s.Hex(hexD8F5E5)), s.Radius(dip10), s.Gap(dip5), s.Padding(dip3, dip8)).Children(func() {
				statusDot(s.Hex(hex08784E))
				ui.Text(v.tr(keySourceValid)).Style(s.TextColor(s.Hex(hex074F30)), s.FontSize(fontSize12), s.SingleLine(true))
			})
		})
	})
	ui.Row().Style(rowStyle, s.Grow(flexUnit), s.Gap(dip6)).Children(func() {
		ui.Text(func() string {
			if v.sourceState() != keySourceValid {
				return emDash
			}
			return fmt.Sprint(v.mappingCount())
		}).Style(metricStyle, s.FontSize(fontSize38))
		ui.Text(func() string {
			if v.sourceState() == keySourceValid {
				return v.tr(keyMappingCount)()
			}
			return v.tr(v.sourceState())()
		}).Style(label, s.FontWeight(s.Medium), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
	})
	ui.Box().Style(s.Width(s.Fill), s.Height(float32(ratio0p5)), s.Shrink(dip0), s.Background(s.Hex(hexFFFFFF66)))
	info := func(key string, value func() string) {
		line(func() {
			ui.Text(v.tr(key)).Style(label, flexible).TooltipTruncated()
			ui.Text(value).Style(label, s.FontWeight(s.Medium))
		})
	}
	info(keyLastRefresh, v.mappingTime)
	info(keySourceAuto, func() string { return v.periodText(v.prefs.Get().RefreshMinutes) })
	if !showSwitch {
		return
	}
	line(func() {
		ui.Text(func() string {
			if v.proxyActive() {
				return v.tr(keyProxyActive)()
			}
			if v.mapping.Get() {
				return v.tr(keySourceOn)()
			}
			return v.tr(keySourceOff)()
		}).Style(label, flexible).TooltipTruncated()
		pillSwitch(v.mapping, white, s.Hex(hexFFFFFF66), accentFill).Label(v.tr(keyMappingToggle)).Disabled(func() bool { return v.checking.Get() || v.mappingDisabled() }).OnChange(func() { v.setMapping(v.mapping.Peek()) }).Tooltip(v.tr(keyMappingToggle))
	})
}

func (v *desktopShell) sourcePanel() {
	v.sourceSummary(true)
	ui.Box().Style(s.Height(dip3))
	v.feedbackButton(v.tr(keyUpdateNow), v.refresh).Style(whiteButton, s.Width(s.Fill), s.FontWeight(s.Medium), s.Height(dip34), s.Radius(dip9)).Disabled(v.refreshDisabled)
}

// Keep candidate addresses separate from measured route results.
type routeRow struct {
	id, host, value, origin, status string
	color                           s.Color
}

func (row *routeRow) measured(lang string, c network.Check) {
	row.color = checkColor(c)
	if c.SyntheticDNS {
		row.value = textTUNFakeIP
	}
	if passed(c) {
		row.status = phase(c.Duration)
	} else {
		row.status = checkLabel(lang, c)
	}
}

func (v *desktopShell) domainRows(dns bool) []routeRow {
	var rows []routeRow
	for _, host := range network.DiagnosticHosts() {
		c, checked := latestCheck(v.checks.Get(), host)
		row := routeRow{host: host, value: emDash, status: emDash, color: s.Palette.TextMuted}
		if v.proxyActive() {
			row.origin = v.proxyName()
			if checked {
				row.measured(v.language.Get(), c)
			}
		} else if dns {
			row.origin = v.tr(keyRouteDns)()
			if checked && c.Route == sourceSystemDNS {
				row.value = orDash(c.IP)
				row.measured(v.language.Get(), c)
			} else if b := c.Baseline; b != nil {
				row.origin = v.tr(keyRouteBaseline)()
				row.value = orDash(b.IP)
				row.measured(v.language.Get(), *b)
			}
		} else {
			row.origin = textHelloGitHub
			manual := v.preferred.Get()[host].ip
			if checked && (c.Route == sourceOfficialMapping || c.Route == sourceLocalPreference) {
				row.value = orDash(c.IP)
				if c.Route == sourceLocalPreference {
					row.origin = v.tr(keyLocalLive)()
				} else if manual != emptyString && manual == c.IP {
					row.origin = v.tr(keyIpManual)()
				}
				row.measured(v.language.Get(), c)
			} else if v.mapping.Get() {
				if manual != emptyString {
					row.value, row.origin = manual, v.tr(keyIpManual)()
				} else if local := v.localIPs.Get()[host].IP; local != emptyString {
					row.value, row.origin = local, v.tr(keyLocalLive)()
				} else if entries := v.hosts.Get().Entries[host]; v.sourceState() == keySourceValid && len(entries) > emptyCount {
					row.value = entries[firstIndex]
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (v *desktopShell) relayRows() []routeRow {
	var rows []routeRow
	for _, choice := range v.prefs.Get().VisibleRelays() {
		src := v.relaySource(choice)
		if src.ID == network.BuiltinRelayID {
			src.Host, src.Name = src.Name, emptyString
		}
		result := v.relayResult(src.ID)
		if !v.fallback.Get() || !choice.Enabled {
			result.text, result.ink = v.tr(keyFallbackDisabled)(), s.Palette.TextMuted
		}
		rows = append(rows, routeRow{id: src.ID, host: src.Host, value: src.Name, origin: v.tr(keyRouteSha)(), status: result.text, color: result.ink})
	}
	return rows
}

func (v *desktopShell) routeGroups() {
	ui.Show(v.proxyActive, func() {
		ui.Text(v.tr(keyDomainConnections)).Style(headingStyle)
		ui.Text(v.downloadPath).Style(labelStyle)
		ui.For(func() []routeRow { return v.domainRows(false) }, func(r routeRow) routeRow { return r }, func(r routeRow) { routeButton(r, func() { v.page.Set(pageDiagnostics) }) })
	})
	ui.Show(func() bool { return !v.proxyActive() }, v.directRouteGroups)
}
func (v *desktopShell) directRouteGroups() {
	primary := ui.NewMemoFunc(func() []routeRow { return v.domainRows(false) }, slices.Equal[[]routeRow])
	dns := ui.NewMemoFunc(func() []routeRow { return v.domainRows(true) }, slices.Equal[[]routeRow])
	relays := ui.NewMemoFunc(v.relayRows, slices.Equal[[]routeRow])
	columns := map[network.AssetRoute]struct {
		key  string
		ink  s.Color
		rows func() []routeRow
	}{
		network.PreferredIP: {keyRoutePreferred, s.Palette.Success, primary.Get},
		network.SystemDNS:   {keyRouteDirect, accentText, dns.Get},
		network.ThirdParty:  {keyDiagRelays, s.Palette.TextMuted, relays.Get},
	}
	open := func() { v.openSettings(pageChannels) }
	heading := func(preview func() network.AssetOrder) {
		line(func() {
			ui.Text(v.tr(keyDomainConnections)).Style(headingStyle)
			space()
			ui.Button(emptyString).Label(v.tr(keyRouteOrder)).Tooltip(v.tr(keyRouteOrder)).Style(controlStyle, hairline, s.Height(dip28), s.Radius(dip8), s.Padding(dip0, dip10), s.Gap(dip5)).OnClick(open).Children(func() {
				routeSteps(preview, func(step routeStep) {
					if step.pos > firstIndex {
						ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(s.Palette.TextMuted))
					}
					ui.Text(v.tr(routeKey(step.route))).Style(s.FontSize(fontSize12), s.FontWeight(s.Medium), s.TextColor(columns[step.route].ink), s.SingleLine(true))
				})
			})
		})
	}
	v.routeGrid(dip14, heading, func(step routeStep, role func() string, grip func()) {
		column := columns[step.route]
		key, rows := column.key, column.rows
		card := ui.Column().Style(s.Width(s.Fill), s.MinWidth(dip0), s.Gap(dip6), s.Grow(flexUnit))
		card.Children(func() {
			ui.Row().Style(rowStyle, s.Gap(dip1)).Children(func() {
				ui.Button(emptyString).Label(v.tr(key)).OnClick(open).Style(titleButtonStyle, flexible, s.Padding(dip0, dip1, dip0, dip5), s.Height(dip26), s.Gap(dip6)).Children(func() {
					statusDot(column.ink)
					ui.Text(v.tr(key)).Style(s.FontSize(fontSize12), s.FontWeight(s.Medium), flexible, s.SingleLine(true)).TooltipTruncated()
					v.routeBadge(role)
				})
				grip()
			})
			ui.Column().Style(s.Width(s.Fill), s.Radius(dip16), s.Background(insetColor), hairline, s.Grow(flexUnit), s.Padding(dip2)).Children(func() {
				ui.For(rows, func(row routeRow) routeRow { return row }, func(row routeRow) {
					ui.Column().Style(s.Width(s.Fill), s.Grow(flexUnit)).Children(func() {
						ui.Show(func() bool { list := rows(); return len(list) > emptyCount && list[firstIndex] != row }, divider)
						routeButton(row, open)
					})
				})
			})
		})
	})
}

func routeButton(row routeRow, open func()) {
	ui.Button(emptyString).Label(row.host).Style(quietButtonStyle, s.Hover(s.Background(navSelectionColor)), s.Radius(dip13), s.Width(s.Fill), s.MinHeight(dip56), s.Grow(flexUnit), s.Justify(s.Center), s.Padding(dip7, dip8), s.Direction(s.Vertical), s.Gap(dip4)).OnClick(open).Children(func() {
		ui.Row().Style(rowStyle, s.Gap(dip4)).Children(func() {
			ui.Text(shortHost(row.host)).Style(flexible, s.Font(monospaceFont), s.FontSize(fontSize13), s.FontWeight(s.Medium), s.SingleLine(true)).Tooltip(row.host)
			ui.Text(row.status).Style(captionStyle, s.TextColor(row.color), s.MaxWidth(dip88), s.SingleLine(true)).TooltipTruncated()
		})
		ui.Row().Style(rowStyle, s.Gap(dip4)).Children(func() {
			ui.Text(row.value).Style(flexible, captionStyle, s.Font(monospaceFont), s.SingleLine(true)).TooltipTruncated()
			ui.Text(row.origin).Style(captionStyle, s.SingleLine(true))
		})
	})
}

func (v *desktopShell) recentDownloads(limit func() int) {
	line(func() {
		ui.Text(v.tr(keyDownloads)).Style(headingStyle)
		space()
		ui.Button(v.tr(keyViewAll)).Style(controlStyle, s.FontSize(fontSize12), s.TextColor(accentText)).OnClick(func() { v.page.Set(pageDownloads) })
	})
	ui.Show(func() bool { return len(v.tasks.Get()) == emptyCount }, func() { emptyState(keyDownload, v.tr(keyEmpty)) })
	ui.ForStore(func() []downloader.Task {
		// Live progress changes should not sort or copy the whole history.
		n := limit()
		recent := make([]downloader.Task, emptyCount, n+indexStep)
		for _, task := range v.tasks.Get() {
			at := firstIndex
			for at < len(recent) && !task.CreatedAt.After(recent[at].CreatedAt) {
				at++
			}
			if at < n {
				recent = slices.Insert(recent, at, task)
				recent = recent[:min(len(recent), n)]
			}
		}
		return recent
	}, func(t downloader.Task) string { return t.ID }, func(item *ui.Store[downloader.Task]) {
		state := item.Select(func(t *downloader.Task) string { return t.State })
		path := item.Select(func(t *downloader.Task) string { return t.Path })
		ui.Column().Style(s.Width(s.Fill), s.Background(insetColor), s.Padding(dip8, dip10), s.Radius(dip12), s.Gap(dip4)).Children(func() {
			line(func() {
				ui.Text(func() string { return filepath.Base(path.Get()) }).Style(s.FontSize(fontSize13), flexible, s.SingleLine(true)).Tooltip(path.Get)
				ui.DynamicOn(state.Get, func(status string) {
					_, ink, fill := taskAppearance(status)
					ui.Text(v.tr(status)).Style(badgeStyle(ink, fill))
				})
			})
			ui.Text(func() string { return v.taskLabel(item.Get()) }).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
			taskBar(item.Get)
		})
	})
}

func (v *desktopShell) ipDatabase() {
	ui.Box().Style(s.Width(s.Fill), s.Gap(dip14), s.Dynamic(func() s.Attr {
		return pairedColumns(v.layout.Get().settingsWidth >= dip660)
	})).Children(func() {
		ui.Show(func() bool { return v.layout.Get().settingsWidth < dip660 }, func() {
			ui.Row().Style(panelStyle, rowStyle, s.Padding(dip12, dip16), s.Radius(dip14)).Children(func() {
				ui.Text(v.tr(keyHostsSource)).Style(headingStyle)
				ui.Text(func() string { return v.tr(v.sourceState())() }).Style(badgeStyle(accentText, navSelectionColor))
				ui.Show(func() bool { return v.sourceState() == keySourceValid }, func() {
					ui.Text(func() string { return fmt.Sprint(v.mappingCount()) + singleSpace + v.tr(keyMappingCount)() }).Style(captionStyle)
				})
				space()
				ui.Text(func() string { return v.tr(keyLastRefresh)() + doubleSpace + v.mappingTime() }).Style(captionStyle, s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
			})
		}, func() {
			ui.Column().Style(panelStyle, s.MinHeight(dip198), blueFill, s.Padding(dip16), s.Gap(dip6)).Children(func() { v.sourceSummary(false) })
		})
		v.localSelectionCard()
	})
	v.addressTable()
}

func (v *desktopShell) channels() {
	edit := v.relayEditor()
	ui.Column().Style(panelStyle, s.Padding(dip18), s.Gap(dip8)).Children(func() {
		line(func() {
			ui.Icon(icons.Must(iconServer)).Style(s.Width(dip20), s.Height(dip20), s.TextColor(accentText))
			ui.Text(v.tr(keyRelayTitle)).Style(headingStyle, flexible)
			ui.Button(v.tr(keyRelayAdd)).Style(settingsAction, s.TextColor(accentText)).Disabled(v.saving).OnClick(func() { edit(network.RelayChoice{}) })
			ui.Show(func() bool { return !v.fallback.Get() }, func() {
				ui.Text(func() string {
					n := firstIndex
					for _, relay := range v.prefs.Get().VisibleRelays() {
						if relay.Enabled {
							n++
						}
					}
					return fmt.Sprintf(v.tr(keyRelaySaved)(), n)
				}).Style(badgeStyle(s.Palette.TextMuted, insetColor))
			})
			preferenceSwitch(v.fallback).Label(v.tr(keyFallbackToggle)).Disabled(v.fallbackBusy).OnChange(func() { v.setFallback(v.fallback.Peek()) }).Tooltip(v.tr(keyFallbackToggle))
		})
		ui.Text(v.tr(keyChannelsNote)).Style(captionStyle, s.Width(s.Fill))
	})
	ui.DynamicOn(func() int { return len(v.prefs.Get().VisibleRelays()) }, func(count int) { v.relayList(count, edit) })
}

type relayPresentation struct {
	text, hint string
	ink, fill  s.Color
}

func (v *desktopShell) relayStatusText(id string) string { return v.relayResult(id).text }

func (v *desktopShell) relayResult(id string) relayPresentation {
	if v.probing.Get() == id {
		return relayPresentation{text: v.tr(keyChecking)(), ink: latencyInk.moderate, fill: latencyFill.moderate}
	}
	for _, item := range v.prefs.Get().VisibleRelayStatuses(v.relays.Get()) {
		if item.ID != id {
			continue
		}
		status := fmt.Sprintf(httpStatusFormat, item.Status)
		if item.CoolingUntil.After(v.clock.Get()) {
			hint := v.tr(keyRelayPauseHint)()
			if item.Status >= http.StatusBadRequest {
				hint = status + lineBreak + hint
			}
			return relayPresentation{fmt.Sprintf(v.tr(keyRelayCooling)(), item.CoolingUntil.Local().Format(clockSecondsLayout)), hint, latencyInk.slow, latencyFill.slow}
		}
		if item.Error != emptyString || item.Status >= http.StatusBadRequest {
			if item.Status < http.StatusBadRequest {
				status = v.tr(keyCheckFailed)()
			}
			return relayPresentation{text: status, ink: latencyInk.failed, fill: latencyFill.failed}
		}
		if item.RangeReadable {
			return relayPresentation{text: v.tr(keyRelayRangeReadable)(), ink: latencyInk.fast, fill: latencyFill.fast}
		}
		if item.Status > noHTTPStatus {
			return relayPresentation{text: status, ink: latencyInk.moderate, fill: latencyFill.moderate}
		}
	}
	return relayPresentation{text: v.tr(keyNotChecked)(), ink: latencyInk.unknown, fill: latencyFill.unknown}
}

func divider() {
	ui.Box().Style(s.Width(s.Fill), s.Height(float32(ratio0p5)), s.Background(separatorColor), s.Shrink(dip0))
}

func statusDot[C s.ColorValue](color C) {
	ui.Box().Style(s.Width(dip8), s.Height(dip8), s.Radius(dip4), s.Background(color), s.Shrink(dip0))
}

func latestCheck(items []network.Check, host string) (network.Check, bool) {
	for i := len(items) - lastIndexOffset; i >= firstIndex; i-- {
		if items[i].Host == host {
			return items[i], true
		}
	}
	return network.Check{}, false
}

func checkLabel(lang string, c network.Check) string {
	if c.Error != emptyString {
		return locales.T(lang, keyCheckFailed)
	}
	return fmt.Sprintf(httpsStatusFormat, c.Status)
}

type requestSummary struct {
	total, success, responded, preferred int
	average                              time.Duration
}

func requestStats(items []network.Observation) requestSummary {
	var out requestSummary
	for _, o := range items {
		if !o.IsOfficialRequest() {
			continue
		}
		out.total++
		if o.Status > noHTTPStatus {
			out.responded++
			if o.Route == sourceOfficialMapping || o.Route == sourceLocalPreference {
				out.preferred++
			}
			out.average += o.Duration
		}
		if o.Error == emptyString && o.Status >= http.StatusOK && o.Status < http.StatusBadRequest {
			out.success++
		}
	}
	if out.responded > emptyCount {
		out.average /= time.Duration(out.responded)
	}
	return out
}

const (
	overviewHours2 = 2

	trendMinutes = 30
)
