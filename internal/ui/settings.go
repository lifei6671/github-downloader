package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	projectURL             = "https://github.com/lifei6671/github-downloader"
	keyTranslationSettings = "translation_settings"
	keyTranslationHint     = "translation_hint"
	keyIntroAuto           = "intro_auto"
	keyNotesAuto           = "notes_auto"
)

func preferenceSelect[T comparable](v *desktopShell, label string, options []T, text func(T) string, field func(*app.Preferences) *T) {
	read := func() T { p := v.prefs.Get(); return *field(&p) }
	selected := ui.NewSignal(read())
	ui.Watch(read, func(next, _ T) { selected.Set(next) })
	choiceSelect(v, selected, options, label, text).Style(s.Background(insetColor)).Disabled(v.saving).OnChange(func() {
		p := v.prefs.Peek()
		next := selected.Peek()
		selected.Set(*field(&p))
		*field(&p) = next
		v.savePreferences(p)
	})
}

func (v *desktopShell) watchAppearance(c *ui.Context) {
	type appearance struct {
		theme    string
		contrast bool
		scale    float32
	}
	ui.Watch(func() appearance {
		p := c.Preferences()
		return appearance{v.prefs.Get().Theme, p.HighContrast, p.TextScale}
	}, func(next, _ appearance) {
		// Keep the product accent and react to contrast and text size independently of the selected mode.
		light, dark := v.light, v.dark
		if next.contrast || next.scale > noScale && next.scale != nativeScale {
			p := ui.Preferences{HighContrast: next.contrast, TextScale: next.scale}
			light, dark = light.WithPreferences(p), dark.WithPreferences(p)
		}
		switch next.theme {
		case keyThemeLight:
			c.SetTheme(light)
		case keyThemeDark:
			c.SetTheme(dark)
		default:
			c.SetThemes(light, dark)
		}
	})
}
func (v *desktopShell) savePreferences(p app.Preferences) { v.savePreferencesThen(p, nil) }
func (v *desktopShell) savePreferencesThen(p app.Preferences, done func()) {
	if v.saving.Peek() {
		return
	}
	old := v.prefs.Peek()
	// If tray creation failed on startup, still allow unrelated edits.
	if p.CloseToTray && v.controls != nil && v.trayOn.Peek() {
		if err := v.controls.ensureTray(); err != nil {
			v.trayOn.Set(false)
			v.alert(v.tr(keyTrayFailed)())
			return
		}
	}
	if v.app == nil {
		v.applyPreferences(p, done)
		return
	}
	v.saving.Set(true)
	v.work(func() {
		err := v.app.Save(v.ctx, p)
		if err == nil && (old.Library != p.Library || old.Recommendations != p.Recommendations || old.Mapping != p.Mapping || old.RefreshMinutes != p.RefreshMinutes) {
			v.app.Wake()
		}
		v.post(func() {
			v.saving.Set(false)
			if err != nil {
				v.mapping.Set(old.Mapping && !v.proxyActive())
				v.trayOn.Set(v.controls != nil && v.controls.closeToTray)
				v.report(err)
				return
			}
			v.applyPreferences(p, done)
		})
	})
}

// Apply an already committed preference snapshot without writing it back.
func (v *desktopShell) applyPreferences(p app.Preferences, done func()) {
	old := v.prefs.Peek()
	v.prefs.Set(p)
	if done != nil {
		done()
	}
	if v.controls != nil {
		v.controls.applyTrayPreferences(p)
	}
	v.trayOn.Set(p.CloseToTray && (v.controls == nil || v.controls.closeToTray))
	v.language.Set(p.Language)
	if p.Language != old.Language && v.app != nil {
		mygo.App.SetLocale(p.Language)
		if v.app.Library != nil {
			v.app.Library.Notify()
		}
	}
	v.mapping.Set(p.Mapping && !v.proxyActive())
	if p.Mapping != old.Mapping {
		if !p.Mapping {
			v.localIPs.Set(nil)
			v.localResults.Set(nil)
		}
		v.clearChecks(nil)
	}
}

func (v *desktopShell) settingRow(key string, contents func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(dip12, dip18), s.MinHeight(dip56), s.Gap(dip8)).Children(func() {
		ui.Text(v.tr(key)).Style(s.Grow(flexUnit), s.MinWidth(dip0), bodyStyle, s.MaxLines(dip3)).TooltipTruncated()
		contents()
	})
}

func (v *desktopShell) settings() {
	v.initBackup()
	tab := v.settingsTab
	ui.Row().Style(s.Width(s.Fill), s.Grow(flexUnit), s.MinHeight(dip0), s.Align(s.Start), s.Gap(settingsGap)).Children(func() {
		ui.Column().Role(ui.RoleTabList).FocusGroup(ui.Vertical).Style(surfaceStyle, s.Padding(dip12), s.Gap(dip5), s.Shrink(dip0), s.Dynamic(func() s.Attr {
			l := v.layout.Get()
			if l.height < dip550 {
				return s.Of(s.Width(l.sidebar), s.Gap(dip2), s.Padding(dip8))
			}
			return s.Width(l.sidebar)
		})).Children(func() {
			for _, item := range []struct{ group, key, icon string }{
				{keyPreferences, keyAppearance, iconSettings3}, {keyNetworkConfig, keyNetwork, iconRouter}, {emptyString, pageIPs, iconServer}, {emptyString, pageChannels, iconNodeTree},
				{keyLocal, keyDownloadPrefs, keyDownload}, {emptyString, accountTab, iconGitHub}, {emptyString, keyData, iconFolder}, {keySoftware, keyAbout, iconInformation},
			} {
				if item.group != emptyString {
					if item.key != keyAppearance {
						ui.Box().Style(s.Width(s.Fill), s.Padding(dip5, dip0, dip1)).Children(preferenceDivider)
					}
					ui.Text(v.tr(item.group)).Style(captionStyle, s.TextColor(pair(hex626779, hexB4BACB)), s.Padding(dip8, dip8, dip4))
				}
				ui.Button(emptyString).Label(v.tr(item.key)).Role(ui.RoleTab).Checked(func() bool { return tab.Get() == item.key }).Style(quietButtonStyle, s.Width(s.Fill), s.Height(dip36), s.Padding(dip0, dip10), s.Dynamic(func() s.Attr {
					if tab.Get() == item.key {
						return s.Of(s.Background(navSelectionColor), s.TextColor(accentText), s.FontWeight(s.Medium), s.Hover(s.Background(navSelectionColor)))
					}
					return s.Of()
				})).OnClick(func() { tab.Set(item.key) }).Children(func() {
					line(func() {
						ui.Icon(icons.Must(item.icon)).Style(s.Width(dip16), s.Height(dip16))
						ui.Text(v.tr(item.key)).Style(s.FontSize(fontSize14), flexible, s.SingleLine(true)).TooltipTruncated()
						if item.key == keyAbout {
							v.updateBadge(s.Of())
						}
					})
				})
			}
		})
		hints := map[string]string{keyAppearance: keyGeneralHint, keyNetwork: keyNetworkHint, keyDownloadPrefs: keyDownloadPrefsHint, keyData: keyDataHint, keyAbout: keyAboutHint}
		arrival := pageArrival(tab)
		ui.Column().Style(flexible, s.Height(s.Fill), s.Gap(dip14)).Children(func() {
			line(func() {
				ui.Column().Style(flexible, s.Gap(dip3), s.Padding(dip0, dip4)).Children(func() {
					ui.Text(func() string { return v.tr(tab.Get())() }).Style(pageTitleStyle)
					ui.Show(func() bool { return hints[tab.Get()] != emptyString }, func() {
						ui.Text(func() string {
							if key := hints[tab.Get()]; key != emptyString {
								return v.tr(key)()
							}
							return emptyString
						}).Style(captionStyle, s.Width(s.Fill))
					})
				})
				showSaving := func() bool { return tab.Get() != pageIPs && v.saving.Get() }
				ui.Show(func() bool {
					return showSaving() || v.computingUsage.Get() || v.loginBusy.Get() || v.busy.Get() || v.fallbackBusy.Get()
				}, func() { ui.Spinner().Label(v.tr(keyWaitingIo)) })
				ui.Show(showSaving, func() { ui.Text(v.tr(keySaving)).Style(captionStyle) })
				ui.Show(func() bool { return tab.Get() == pageChannels }, v.checkRelaysButton)
				ui.Show(func() bool { return tab.Get() == pageIPs }, func() {
					v.feedbackButton(v.tr(keyUpdateNow), v.refresh).Style(v.pageActionStyle()).Disabled(v.refreshDisabled)
				})
			})
			ui.Show(func() bool { return tab.Get() == pageChannels }, v.orderSettings)
			for _, section := range []struct {
				key  string
				view func()
			}{
				{keyAppearance, v.generalSettings}, {keyNetwork, v.networkSettings}, {pageIPs, v.ipDatabase}, {pageChannels, v.channels},
				{keyDownloadPrefs, v.downloadSettings}, {keyData, v.dataSettings}, {accountTab, v.accountSettings}, {keyAbout, v.aboutSettings},
			} {
				scrollView().Hidden(func() bool { return tab.Get() != section.key }).Style(v.scrollArea(true), arrival).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(dip2, dip2, dip16), s.Gap(dip16)).Children(section.view)
				})
			}
		})
	})
}

func (v *desktopShell) settingsHeading(key string) {
	ui.Text(v.tr(key)).Style(headingStyle, s.Padding(dip14, dip16))
}

// A half-DIP layout box can snap to zero at 100% scaling.
func preferenceDivider() {
	ui.Box().Style(s.Width(s.Fill), s.Height(dip1), s.Shrink(dip0)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.StrokePath(new(ui.Path).MoveTo(r.X, r.Y+hairlineWidth).LineTo(r.X+r.W, r.Y+hairlineWidth), hairlineWidth, p.Theme().Resolve(separatorColor))
	})
}

func preferenceContent(label, hint func() string, control func()) {
	ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
		ui.Text(label).Style(labelStyle, s.Width(s.Fill))
		if hint != nil {
			ui.Text(hint).Style(captionStyle, s.FontSize(fontSize13), s.TextColor(pair(hex626779, hexB4BACB)), s.Width(s.Fill), s.MaxLines(dip2)).TooltipTruncated()
		}
	})
	control()
}

var preferenceStyle = s.Of(rowStyle, s.MinHeight(dip66), s.Padding(dip12, dip16), s.Gap(dip16))

// A single focusable switch owns the text, whitespace and decorative track.
func (v *desktopShell) switchRow(key string, hint func() string, on *ui.Signal[bool]) ui.Element {
	preferenceDivider()
	return ui.SwitchBase(on).Label(v.tr(key)).FocusRingOffset(-dip4).Style(preferenceStyle, s.Cursor(s.CursorPointer), s.Radius(dip12), s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
		preferenceContent(v.tr(key), hint, func() {
			drawSwitch(ui.Box().IgnoreInput(true), on, pair(hex0E7951, hex18835E), pair(hexDFE2EC, hex51596E), white)
		})
	})
}

func (v *desktopShell) preferenceRow(key string, hint func() string, control func()) {
	preferenceDivider()
	ui.Row().Style(preferenceStyle).Children(func() { preferenceContent(v.tr(key), hint, control) })
}

func (v *desktopShell) shortcut(key, target string, hint func() string) {
	preferenceDivider()
	ui.ButtonBase().Label(v.tr(key)).FocusRingOffset(-dip4).Style(
		preferenceStyle, s.Radius(dip20), s.Cursor(s.CursorPointer),
		s.Hover(s.TextColor(accentText)), s.FocusVisible(s.TextColor(accentText)),
		s.Pressed(s.TextColor(pair(hex003794, hexCBDCFF))),
	).OnClick(func() { v.settingsTab.Set(target) }).Children(func() {
		preferenceContent(v.tr(key), hint, func() {
			ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip16), s.Height(dip16))
		})
	})
}

func (v *desktopShell) settingLink(key string, click func()) {
	ui.Button(emptyString).Label(v.tr(key)).Style(controlStyle, hairline, s.Gap(dip4)).OnClick(click).Children(func() {
		ui.Text(v.tr(key)).Style(s.FontSize(fontSize12))
		ui.Icon(icons.Must(iconArrowRightS)).Style(s.Width(dip14), s.Height(dip14))
	})
}

func (v *desktopShell) generalSettings() {
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyAppearanceTitle)
		v.preferenceRow(keyTheme, v.tr(keyThemeHint), func() {
			selected := ui.NewSignal(v.prefs.Peek().Theme)
			ui.Watch(func() string { return v.prefs.Get().Theme }, func(next, _ string) { selected.Set(next) })
			ui.Row().Style(s.Gap(dip2), s.Padding(dip2), s.Radius(dip9), recessed, s.Shrink(dip0)).Children(func() {
				keys := []string{keyThemeSystem, keyThemeLight, keyThemeDark}
				font := s.Of(s.FontSize(fontSize12), s.FontWeight(s.Medium))
				var widths []ui.Reader[ui.Size]
				for _, key := range keys {
					btn := ui.Button(v.tr(key)).Style(downloadTabStyle, font, s.Height(dip24), s.Radius(dip7), s.Padding(dip0, dip12)).Disabled(v.saving).OnClick(func() {
						p := v.prefs.Peek()
						if p.Theme != key {
							p.Theme = key
							v.savePreferences(p)
						}
					})
					widths = append(widths, btn.Size())
				}
				v.movingPill(keys, selected, widths, compactTabs, font, nil)
			})
		})
		v.preferenceRow(keyLanguageLabel, v.tr(keyLanguageHint), func() {
			preferenceSelect(v, keyLanguageLabel, []string{languageChinese, languageEnglish}, func(lang string) string { return locales.T(lang, keyLanguageName) }, func(p *app.Preferences) *string { return &p.Language })
		})
	})
	v.windowSettings()
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyTranslationSettings)
		v.preferenceRow(keyIntroEngine, v.tr(keyTranslationHint), func() {
			preferenceSelect(v, keyIntroEngine, translationServices(), v.translationName, func(p *app.Preferences) *network.Translator { return &p.Translator })
		})
		toggle := func(label string, field func(*app.Preferences) *bool) {
			read := func() bool { p := v.prefs.Get(); return *field(&p) }
			enabled := ui.NewSignal(read())
			ui.Watch(read, func(next, _ bool) { enabled.Set(next) })
			v.switchRow(label, nil, enabled).Disabled(v.saving).OnChange(func() {
				p := v.prefs.Peek()
				next := enabled.Peek()
				enabled.Set(*field(&p))
				*field(&p) = next
				v.savePreferences(p)
			})
		}
		toggle(keyIntroAuto, func(p *app.Preferences) *bool { return &p.AutoTranslateIntro })
		toggle(keyNotesAuto, func(p *app.Preferences) *bool { return &p.AutoTranslateNotes })
	})
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyShortcuts)
		v.shortcut(keyNetworkShortcut, keyNetwork, func() string { return v.downloadPath() + extraWideSlash + v.periodText(v.prefs.Get().RefreshMinutes) })
		v.shortcut(keyDownloadsShortcut, keyDownloadPrefs, func() string {
			p := v.prefs.Get()
			if p.MaxActive == emptyCount {
				return v.directoryLabel() + extraWideSlash + v.tr(keyUnlimitedSummary)()
			}
			return v.directoryLabel() + extraWideSlash + fmt.Sprintf(v.tr(keyDownloadSummary)(), p.MaxActive)
		})
	})
}

func (v *desktopShell) periodText(n int) string {
	if n == firstIndex {
		return v.tr(keyManualOnly)()
	}
	return fmt.Sprintf(v.tr(keySourcePeriod)(), n)
}

func (v *desktopShell) networkSettings() {
	ui.Column().Style(panelStyle, s.Background(accentFill), s.Padding(dip16), s.Gap(dip9)).Children(func() {
		line(func() {
			ui.Row().Style(s.Background(s.Hex(hexFFFFFF29)), s.Align(s.Center), s.Padding(dip3, dip10), s.Radius(dip12), s.Gap(dip6)).Children(func() {
				statusDot(s.Hex(hexD8F5E5))
				ui.Text(func() string {
					if v.proxyActive() {
						return v.proxyName()
					}
					if v.mapping.Get() || v.routeEnabled(network.ThirdParty) {
						return v.tr(keyNetworkActive)()
					}
					return v.tr(keyNetworkOff)()
				}).Style(s.FontSize(fontSize12), s.FontWeight(s.Medium), s.TextColor(white))
			})
			ui.Text(func() string {
				n := firstIndex
				if v.fallback.Get() {
					for _, r := range v.prefs.Get().VisibleRelays() {
						if r.Enabled {
							n++
						}
					}
				}
				return fmt.Sprintf(v.tr(keyNetworkSummary)(), v.mappingCount(), n)
			}).Style(s.FontSize(fontSize12), s.TextColor(white), flexible)
		})
		ui.Text(func() string { return v.tr(keyCurrentPath)() + fourSpaces + v.downloadPath() }).Style(s.FontSize(fontSize15), s.FontWeight(s.Semibold), s.TextColor(white), s.Width(s.Fill))
		line(func() {
			ui.Icon(icons.Must(iconShieldCheck)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(white))
			ui.Text(v.tr(keyNetworkScope)).Style(s.TextColor(white), s.FontSize(fontSize12), flexible)
		})
	})
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyNetworkStrategy)
		v.proxySettings()
		v.switchRow(keyNetworkUseIp, v.tr(keyNetworkIpHint), v.mapping).Disabled(v.mappingDisabled).OnChange(func() { v.setMapping(v.mapping.Peek()) })
		v.switchRow(keyFallbackToggle, v.tr(keyNetworkRelayHint), v.fallback).Disabled(v.fallbackBusy).OnChange(func() { v.setFallback(v.fallback.Peek()) })
		v.preferenceRow(keyMappingInterval, v.tr(keyNetworkPeriodHint), func() {
			preferenceSelect(v, keyMappingInterval, []int{app.DefaultRefreshMinutes, app.HourlyRefreshMinutes, app.SlowRefreshMinutes, app.ManualRefresh}, v.periodText, func(p *app.Preferences) *int { return &p.RefreshMinutes })
		})
	})
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyNetworkRelated)
		v.preferenceRow(pageIPs, func() string { return fmt.Sprintf(v.tr(keyNetworkIpsHint)(), v.mappingCount()) }, func() { v.settingLink(keyManageIps, func() { v.settingsTab.Set(pageIPs) }) })
		v.preferenceRow(pageChannels, func() string { return fmt.Sprintf(v.tr(keyNetworkRoutesHint)(), len(v.prefs.Get().VisibleRelays())) }, func() { v.settingLink(keyManageRoutes, func() { v.settingsTab.Set(pageChannels) }) })
	})
	open := ui.NewSignal(false)
	ui.Column().Style(panelStyle).Children(func() {
		ui.Row().Style(preferenceStyle, s.MinHeight(dip72)).Children(func() {
			preferenceContent(v.tr(keyNetworkAdvanced), v.tr(keyNetworkAdvancedHint), func() {
				label := func() string {
					if open.Get() {
						return v.tr(keyHideSettings)()
					}
					return v.tr(keyShowSettings)()
				}
				ui.Button(emptyString).Label(label).Expanded(open.Get).Style(controlStyle, hairline, s.Gap(dip5)).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
					ui.Text(label).Style(s.FontSize(fontSize12))
					ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip14), s.Height(dip14), s.Dynamic(func() s.Attr {
						if open.Get() {
							return s.Rotate(dip180)
						}
						return s.Rotate(dip0)
					}))
				})
			})
		})
		disclosure(open.Get, s.Gap(dip0), func() {
			divider()
			v.settingRow(keyHostsSource, func() { v.feedbackButton(v.tr(keyRefresh), v.refresh).Style(controlStyle).Disabled(v.refreshDisabled) })
			divider()
			v.settingRow(keyDiagnostics, func() { v.settingLink(keyOpenDiagnostics, func() { v.page.Set(pageDiagnostics) }) })
		})
	})
}

var settingsAction = s.Of(controlStyle, hairline, s.FontSize(fontSize12), s.FontWeight(s.Medium), s.Shrink(dip0))

func (v *desktopShell) aboutSettings() {
	ui.Column().Style(panelStyle, s.Padding(dip24)).Children(v.selfUpdate)
	link := func(key, action, path string, hint func() string) {
		v.preferenceRow(key, hint, func() {
			v.ioAction(iconExternalLink, v.tr(action), func() { v.openPolicy(projectURL + path) }).Style(quietButtonStyle, releaseAction, s.Cursor(s.CursorPointer), s.TextColor(accentText), s.Height(dip32), s.FontSize(fontSize13))
		})
	}
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keySupport)
		link(keyProjectHome, keyVisitHome, emptyString, func() string { return projectURL })
		link(keyFeedback, keyVisitFeedback, pathIssues, v.tr(keyFeedbackHint))
		link(keyReleasesPage, keyVisitReleases, pathReleases, v.tr(keyReleasesHint))
	})
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyLegal)
		v.preferenceRow(keyLicense, v.tr(keyLicenseHint), func() { ui.Text(v.tr(keyLicenseName)).Style(badgeStyle(s.Palette.Text, insetColor), hairline) })
		link(keyLicenses, keyVisitLicenses, pathBlobHEADThirdPartyNoticesMd, v.tr(keyLicensesHint))
	})
}

func (v *desktopShell) downloadSettings() {
	number := func(key, format string, options []int, field func(*app.Preferences) *int) {
		v.preferenceRow(key, v.tr(key+suffixHint), func() {
			preferenceSelect(v, key, options, func(n int) string {
				if n == firstIndex {
					return v.tr(keyUnlimited)()
				}
				return fmt.Sprintf(v.tr(format)(), n)
			}, field)
		})
	}
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyDownloadOptions)
		v.preferenceRow(keyDirectory, v.directoryLabel, func() {
			ui.Show(func() bool { return v.prefs.Get().Directory != emptyString }, func() {
				v.ioButton(v.tr(keyResetDir), func() { p := v.prefs.Peek(); p.Directory = emptyString; v.savePreferences(p) }).Style(settingsAction).Disabled(v.saving)
			})
			v.ioButton(v.tr(keyTaskChangeDir), v.chooseDirectory).Style(settingsAction, s.TextColor(accentText)).Disabled(v.saving)
		})
		number(keyConcurrency, keyTaskCount, []int{app.MinActive, app.DefaultMaxActive, app.UnlimitedActive}, func(p *app.Preferences) *int { return &p.MaxActive })
		v.speedLimitRow()
		preferenceDivider()
		ui.Row().Style(preferenceStyle, s.Background(pair(hexF7F8FF, hex191B23)), s.Radius(dip0, dip0, dip20, dip20), s.Gap(dip8)).Children(func() {
			ui.Icon(icons.Must(iconShieldCheck)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(s.Palette.Success))
			preferenceContent(v.tr(keyIntegrity), v.tr(keyIntegrityHint), func() {
				ui.Text(v.tr(keySecurityPolicy)).Style(captionStyle, s.TextColor(s.Palette.Success))
			})
		})
	})
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyLibraryOptions)
		recommend := ui.NewSignal(v.prefs.Peek().Recommendations)
		ui.Watch(func() bool { return v.prefs.Get().Recommendations }, func(on, _ bool) { recommend.Set(on) })
		v.switchRow(keyRecommendations, v.tr(keyRecommendationsHint), recommend).Disabled(v.saving).OnChange(func() {
			p := v.prefs.Peek()
			next := recommend.Peek()
			recommend.Set(p.Recommendations)
			p.Recommendations = next
			v.savePreferences(p)
		})
		allow := ui.NewSignal(!v.prefs.Peek().PauseSubscriptions)
		ui.Watch(func() bool { return v.prefs.Get().PauseSubscriptions }, func(paused, _ bool) { allow.Set(!paused) })
		v.switchRow(subTab, v.tr(keySubGlobalHint), allow).Disabled(v.saving).OnChange(func() {
			p := v.prefs.Peek()
			next := allow.Peek()
			allow.Set(!p.PauseSubscriptions)
			p.PauseSubscriptions = !next
			v.savePreferences(p)
		})
		auto := ui.NewSignal(v.prefs.Peek().Library.Auto)
		ui.Watch(func() bool { return v.prefs.Get().Library.Auto }, func(enabled, _ bool) { auto.Set(enabled) })
		v.switchRow(keyAutoCheck, v.tr(keyAutoCheckHint), auto).Disabled(v.saving).OnChange(func() {
			p := v.prefs.Peek()
			next := auto.Peek()
			auto.Set(p.Library.Auto)
			p.Library.Auto = next
			v.savePreferences(p)
		})
		disclosure(auto.Get, s.Gap(dip0), func() {
			number(keyVersionInterval, keyIntervalHours, []int{app.FastCheckHours, app.DefaultCheckHours, app.SlowCheckHours}, func(p *app.Preferences) *int { return &p.Library.CheckHours })
			number(keyMetadataInterval, keyIntervalDays, []int{app.FastMetadataDays, app.DefaultMetadataDays, app.SlowMetadataDays}, func(p *app.Preferences) *int { return &p.Library.MetadataDays })
		})
		v.preferenceRow(keyChannel, v.tr(keyChannelHint), func() {
			preferenceSelect(v, keyChannel, []bool{false, true}, func(include bool) string {
				if include {
					return v.tr(keyIncludePrereleases)()
				}
				return v.tr(keyStableOnly)()
			}, func(p *app.Preferences) *bool { return &p.Library.IncludePrereleases })
		})
	})
}

func (v *desktopShell) dataSettings() {
	v.backup.settings()
	confirming := ui.NewSignal(emptyString)
	ui.Watch(func() bool { return v.page.Get() == pageSettings && v.settingsTab.Get() == keyData }, func(visible, _ bool) {
		if !visible {
			confirming.Set(emptyString)
		}
	})
	ui.Column().Style(panelStyle, s.Padding(dip16), s.Gap(dip14)).Children(func() {
		line(func() {
			ui.Text(v.tr(keyLocalData)).Style(headingStyle)
			ui.Box().Style(flexible)
			ui.Text(v.tr(keyRetentionHint)).Style(captionStyle, s.MinWidth(dip0), s.MaxLines(dip2)).TooltipTruncated()
		})
		ui.Box().Style(s.Width(s.Fill), s.Gap(dip12), s.Dynamic(func() s.Attr {
			if v.layout.Get().settingsWidth < dip860 {
				return s.Columns(s.Repeat(dip2, s.Fr(flexUnit)))
			}
			return s.Columns(s.Repeat(dip4, s.Fr(flexUnit)))
		})).Children(func() {
			metric := func(key string, value, hint func() string) {
				ui.Column().Style(s.Width(s.Fill), s.MinWidth(dip0), s.Background(insetColor), hairline, s.Radius(dip16), s.Padding(dip12), s.Gap(dip5)).Children(func() {
					ui.Text(v.tr(key)).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
					ui.Text(value).Style(headingStyle, s.Width(s.Fill)).TooltipTruncated()
					ui.Text(hint).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
				})
			}
			metric(keyMappingCache, func() string {
				if v.computingUsage.Get() {
					return emDash
				}
				return size(v.usage.Get().Mapping)
			}, v.tr(keyMappingCaption))
			metric(keyLibraryRecords, func() string { return fmt.Sprintf(v.tr(keyAppsTotal)(), len(v.cards.Get())) }, v.tr(keyLibraryCaption))
			metric(keyDownloadHistory, func() string {
				n := firstIndex
				for _, c := range v.cards.Get() {
					n += len(c.History)
				}
				return fmt.Sprintf(v.tr(keyRecordsTotal)(), n)
			}, v.tr(keyHistoryCaption))
			metric(keyDownloadFootprint, func() string {
				if v.computingUsage.Get() {
					return emDash
				}
				return size(v.usage.Get().Files)
			}, func() string {
				if v.usage.Get().Missing > emptyCount && !v.computingUsage.Get() {
					return fmt.Sprintf(v.tr(keyMissingFiles)(), v.usage.Get().Missing)
				}
				return v.tr(keyFilesCaption)()
			})
		})
	})
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyLogs)
		v.logSettings()
		v.cleanupRow(confirming, keyClearMapping)
		v.cleanupRow(confirming, keyClearIntro)
		v.cleanupRow(confirming, keyClearCompleted)
	})
	ui.Column().Style(panelStyle).Children(func() {
		v.settingsHeading(keyResetSettings)
		v.cleanupRow(confirming, keyRestoreDefaults)
	})
}

func (v *desktopShell) cleanupRow(confirming *ui.Signal[string], key string) {
	open := func() bool { return confirming.Get() == key }
	running := ui.NewSignal(false)
	result, done := v.buttonResult()
	disabled := func() bool {
		return running.Get() || v.saving.Get() || v.loginBusy.Get() || v.busy.Get() || v.fallbackBusy.Get() || key == keyRestoreDefaults && v.proxyBusy.Get()
	}
	label, action := s.Of(), settingsAction
	confirm := primaryStyle
	if key == keyRestoreDefaults {
		label = s.TextColor(s.Palette.Danger)
		action = s.Of(settingsAction, label, s.Background(pair(hexFFDAD6, hex561A1E)))
		confirm = s.Of(controlStyle, s.TextColor(white), s.Background(s.Hex(hexCE2C31)), s.Hover(s.Background(s.Hex(hexBB252B))), s.Pressed(s.Background(s.Hex(hex8C2025))))
		// These network and system settings are persisted independently.
		ui.Watch(func() bool {
			return running.Get() && !v.saving.Get() && !v.loginBusy.Get() && !v.busy.Get() && !v.fallbackBusy.Get() && !v.proxyBusy.Get()
		}, func(finished, _ bool) {
			if finished {
				running.Set(false)
				// A hidden form can have an unsaved opt-in even when the exit was off.
				if !v.proxyActive() {
					v.proxyDraftEnabled.Set(false)
				}
				if reflect.DeepEqual(v.prefs.Peek(), v.defaultSettings()) && !v.login.Peek() && !v.fallback.Peek() && !v.proxyActive() {
					done(keyDefaultsRestored)
				}
			}
		})
	}
	preferenceDivider()
	ui.Row().Style(preferenceStyle, label).Children(func() {
		hint := v.tr(key + suffixHint)
		if key == keyClearIntro {
			hint = func() string { return fmt.Sprintf(v.tr(key+suffixHint)(), size(v.usage.Get().Introductions)) }
		}
		preferenceContent(v.tr(key), hint, func() {
			trigger := v.progressButton(emptyString, v.tr(key+suffixAction), running.Get, result).OnClick(func() {
				done(emptyString)
				confirming.Set(key)
			}).Style(action, s.MinWidth(dip76)).Disabled(disabled).Hidden(open)
			ui.Show(open, func() {
				cancel := func() { confirming.Set(emptyString); trigger.Focus() }
				ui.Shortcut(noModifiers, ui.KeyEscape, cancel)
				ui.Row().Style(s.Gap(dip6), s.Align(s.Center), s.Shrink(dip0)).Children(func() {
					// Leave Cancel under the original pointer to make a double click safe.
					ui.Button(v.tr(key+suffixConfirm)).Style(confirm, s.FontSize(fontSize12), s.FontWeight(s.Medium)).Disabled(disabled).OnClick(func() {
						if confirming.Peek() != key || disabled() {
							return
						}
						confirming.Set(emptyString)
						running.Set(true)
						v.runCleanup(key, running, done)
					})
					ui.Button(v.tr(keyCancel)).Style(settingsAction, s.TextColor(s.Palette.Text), s.MinWidth(dip76)).OnClick(cancel).Focus()
				})
			})
		})
	})
}

// Resetting application settings turns off the master switch. It must not
// silently expand the set of endpoints permitted on the next enable.
func (v *desktopShell) defaultSettings() app.Preferences {
	p := app.Defaults()
	p.CopyRelaySettings(v.prefs.Peek())
	return p
}

func (v *desktopShell) runCleanup(key string, running *ui.Signal[bool], done func(string)) {
	if key == keyRestoreDefaults {
		v.savePreferencesThen(v.defaultSettings(), func() {
			v.projects.filter.tab.Set(keyFilterAssets)
		})
		if v.login.Peek() {
			v.setLogin(false)
		}
		if v.fallback.Peek() {
			v.fallback.Set(false)
			v.setFallback(false)
		}
		if v.proxyActive() {
			settings := v.proxy.Peek()
			settings.Enabled = false
			v.proxyBusy.Set(true)
			v.work(func() {
				err := v.app.SaveProxy(v.ctx, settings, network.ProxyLogin{})
				v.post(func() {
					defer v.proxyBusy.Set(false)
					if err != nil {
						v.report(err)
						return
					}
					v.applyProxy(settings, false)
				})
			})
		}
		return
	}
	v.work(func() {
		var err error
		switch key {
		case keyClearMapping:
			err = v.app.Network.ClearLocal(v.ctx, emptyString)
			if err == nil {
				err = v.app.Hosts.ClearCache(v.ctx)
			}
		case keyClearIntro:
			err = v.app.Introductions.Clear()
		case keyClearCompleted:
			err = v.app.ClearCompleted(v.ctx)
		}
		v.post(func() {
			running.Set(false)
			if err != nil {
				return
			}
			if key == keyClearMapping {
				v.localIPs.Set(nil)
				v.localResults.Set(nil)
				v.hosts.Set(network.HostsSnapshot{})
				v.clearChecks(done)
			} else {
				done(keyCleared)
			}
			v.readUsage()
		})
		v.report(err)
	})
}

func buildVersion() string {
	current := mygo.App.Version()
	if current == emptyString {
		return orDash(current)
	}
	return versionPrefix + strings.TrimPrefix(current, versionPrefix)
}

func (v *desktopShell) selfUpdate() {
	ui.Row().Style(rowStyle, s.Gap(dip16)).Children(func() {
		brandIcon(dip56)
		ui.Column().Style(flexible, s.Gap(dip6)).Children(func() {
			line(func() {
				ui.Text(v.tr(keyTitle)).Style(headingStyle, s.MinWidth(dip0)).TooltipTruncated()
				ui.Text(buildVersion()).Label(v.tr(keyCurrentBuild)).Style(badgeStyle(white, accentFill)).Tooltip(v.tr(keyCurrentBuild))
			})
			ui.Text(v.tr(keyProductDescription)).Style(captionStyle, s.Width(s.Fill), s.MaxLines(dip2)).TooltipTruncated()
		})
		ui.Show(func() bool { return !v.updates.available() }, v.softwareCheckButton)
	})
	disclosure(v.updates.available, s.Padding(dip16, dip0, dip0), v.softwareUpdateRow)
	v.updateDialog()
}

func pickerDirectory(preferred string, downloads func() (string, error)) string {
	valid := func(path string) bool {
		if !filepath.IsAbs(path) {
			return false
		}
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	}
	if valid(preferred) {
		return filepath.Clean(preferred)
	}
	base, err := downloads()
	if err == nil && filepath.IsAbs(base) {
		if dir := filepath.Join(base, downloadFolder); valid(dir) {
			return dir
		}
		if valid(base) {
			return base
		}
	}
	return emptyString
}

func (v *desktopShell) chooseDirectory() {
	title := v.tr(keyDirectory)()
	preferred := v.prefs.Peek().Directory
	v.work(func() {
		initial := pickerDirectory(preferred, systemDownloads)
		dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{DefaultPath: initial, Directory: true, CreateDirectories: true, Title: title, Parent: *v.win})
		if err != nil {
			v.report(err)
			return
		}
		if len(dirs) > emptyCount {
			dir, err := prepareDownloadDirectory(dirs[firstIndex])
			if err != nil {
				v.report(err)
				return
			}
			v.post(func() { p := v.prefs.Peek(); p.Directory = dir; v.savePreferences(p) })
		}
	})
}

const (
	noScale = 0
)
