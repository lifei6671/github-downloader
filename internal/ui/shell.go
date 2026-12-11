package ui

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	pageOverview    = "overview"
	pageDiagnostics = "diagnostics"
	pageIPs         = "ip_database"
	pageChannels    = "channels"
	pageRelease     = "release"
	pageDownloads   = "downloads"
	pageSettings    = "settings"
)

type desktopShell struct {
	language, page, input, status, detail *ui.Signal[string]
	busy                                  *ui.Signal[bool]
	release                               *ui.Signal[github.Release]
	tasks                                 *ui.Signal[[]downloader.Task]
	light, dark                           *ui.Theme
	query, refresh                        func()
	download                              func(downloader.Resource, string)
	resume, pause, cancel                 func(string)
	clock                                 *ui.Signal[time.Time]
	hosts                                 *ui.Signal[network.HostsSnapshot]
	observations                          *ui.Signal[[]network.Observation]
	checks                                *ui.Signal[[]network.Check]
	checking, mapping                     *ui.Signal[bool]
	check                                 func(string)
	setMapping                            func(bool)
	fallback                              *ui.Signal[bool]
	setFallback                           func(bool)
	openPolicy                            func(string)
	relays                                *ui.Signal[[]network.RelayStatus]
	probing                               *ui.Signal[string]
	probeRelay                            func(string)
}

func (v *desktopShell) tr(key string) func() string {
	return func() string { return locales.T(v.language.Get(), key) }
}

func (v *desktopShell) render() {
	c := ui.Current()
	bar := c.TitleBar()
	width := ui.NewSignal(float32(208))
	filter := ui.NewSignal("all")
	theme := ui.NewSignal("theme_system")
	compact := func() bool { return width.Get() < 160 }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvasColor), s.FontWeight(s.Medium)).Children(func() {
		ui.Row().Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(s.Height(max(b.Height, 36)), s.Padding(0, b.Right+8, 0, b.Left+8), s.Align(s.Center), s.Shrink(0))
		})).Children(func() {
			iconButton("layout-left", v.tr("toggle_sidebar"), func() {
				if compact() {
					width.Set(208)
				} else {
					width.Set(64)
				}
			})
			ui.Box().DragWindow().Style(s.Grow(1), s.Height(s.Fill))
		})
		ui.Split(width, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(4, 8, 8), s.Gap(4), s.Background(shellColor)).Children(func() {
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 4), s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
							ui.Box().Style(s.Width(24), s.Height(24), s.Radius(8), s.Background(accentFill), s.Padding(4), s.Shrink(0)).Children(func() { ui.Icon(icons.Must("github")).Style(s.Width(16), s.Height(16), s.TextColor(accentForeground)) })
							ui.Show(func() bool { return !compact() }, func() {
								ui.Text("GitHub").Style(s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
							})
						})
						v.navGroup("workspace", compact)
						v.navigation(pageOverview, "apps-2", compact, nil)
						v.navigation(pageRelease, "folder", compact, nil)
						v.navigation(pageDownloads, "download", compact, func() int { return len(selectTasks(v.tasks.Get(), "all")) })
						v.navigation(pageDiagnostics, "router", compact, nil)
						ui.Box().Style(s.Height(8), s.Shrink(0))
						ui.Box().Style(s.Width(s.Fill), s.Height(float32(.5)), s.Background(separatorColor), s.Shrink(0))
						v.navGroup("network_config", compact)
						v.navigation(pageIPs, "node-tree", compact, nil)
						v.navigation(pageChannels, "server", compact, nil)
						v.navigation(pageSettings, "settings-3", compact, nil)
					})
				})
				ui.Row().Style(s.Gap(6), s.Padding(8, 4), s.Align(s.Center), s.Shrink(0)).Children(func() {
					statusDot(s.Palette.Success)
					ui.Show(func() bool { return !compact() }, func() { ui.Text(v.tr("engine_running")).Style(captionStyle, s.SingleLine(true)) })
				})
			})
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(4, 24, 20), s.Gap(16)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(48), s.Gap(12), s.Align(s.Center), s.Shrink(0)).Children(func() {
					ui.Text(func() string {
						key := v.page.Get()
						if key == pageDownloads {
							key = "download"
						}
						return locales.T(v.language.Get(), key)
					}).Style(s.FontSize(20), s.FontWeight(s.Bold), s.Shrink(0))
					ui.Show(func() bool { return v.page.Get() == pageDownloads }, func() { v.downloadTabs(filter) })
					ui.Box().Style(s.Grow(1))
					ui.Show(func() bool { return v.page.Get() != pageDownloads && (v.busy.Get() || v.checking.Get()) }, func() {
						ui.Text(func() string {
							if v.checking.Get() {
								return locales.T(v.language.Get(), "checking")
							}
							return locales.T(v.language.Get(), v.status.Get())
						}).Style(captionStyle)
					})
					ui.Button("").Label(v.tr("refresh_page")).Style(quietButtonStyle, s.Width(32), s.Height(32), s.Padding(8), s.Shrink(0)).Disabled(func() bool { return v.busy.Get() || v.checking.Get() }).OnClick(func() {
						if v.page.Peek() == pageOverview || v.page.Peek() == pageDiagnostics {
							v.check("")
						} else {
							v.refresh()
						}
					}).Children(func() { ui.Icon(icons.Must("refresh")).Style(s.Width(16), s.Height(16)) }).Tooltip(v.tr("refresh_page"))
				})
				ui.Show(func() bool { return v.detail.Get() != "" }, func() {
					ui.Row().Style(panelStyle, s.Padding(12, 16), s.Gap(12), s.Align(s.Center), s.Shrink(0)).Children(func() {
						ui.Text(v.detail).Style(captionStyle, s.Grow(1), s.MinWidth(0), s.MaxLines(2), s.TextColor(s.Palette.Danger)).Tooltip(v.detail)
						iconButton("close", v.tr("dismiss"), func() { v.detail.Set("") })
					})
				})
				ui.ScrollView().Hidden(func() bool { return v.page.Get() != pageOverview }).Style(s.Grow(1), s.Width(s.Fill)).Children(v.overview)
				ui.Column().Hidden(func() bool { return v.page.Get() != pageRelease }).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(panelStyle, s.Grow(1), s.MinHeight(0)).Children(v.releaseContent)
					v.composer()
				})
				ui.Column().Hidden(func() bool { return v.page.Get() != pageDownloads }).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(panelStyle, s.Grow(1), s.MinHeight(0)).Children(func() { v.taskContent(filter) })
				})
				ui.ScrollView().Hidden(func() bool { return v.page.Get() != pageDiagnostics }).Style(s.Grow(1), s.Width(s.Fill)).Children(v.diagnostics)
				ui.ScrollView().Hidden(func() bool { return v.page.Get() != pageIPs }).Style(s.Grow(1), s.Width(s.Fill)).Children(v.ipDatabase)
				ui.ScrollView().Hidden(func() bool { return v.page.Get() != pageChannels }).Style(s.Grow(1), s.Width(s.Fill)).Children(v.channels)
				ui.ScrollView().Hidden(func() bool { return v.page.Get() != pageSettings }).Style(s.Grow(1), s.Width(s.Fill)).Children(func() { v.settings(theme) })
			})
		}).Gap(0).Limits(ui.SplitLimits{FirstMin: 64, FirstMax: 280, SecondMin: 540}).Reset(208).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	})
}

func (v *desktopShell) downloadTabs(filter *ui.Signal[string]) {
	ui.Row().Style(downloadTabsStyle).Children(func() {
		for _, key := range []string{"all", "active", "failed", "completed"} {
			ui.Button("").Label(v.tr(key)).Style(downloadTabStyle, s.Dynamic(func() s.Attr {
				if filter.Get() == key {
					return s.Of(s.Background(downloadTabChosen), s.BorderColor(separatorColor), s.TextColor(s.Palette.Text), s.FontWeight(s.Bold), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.Hex("#0000000d")}), s.Hover(s.Background(downloadTabChosen)))
				}
				return s.Of()
			})).OnClick(func() { filter.Set(key) }).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(v.tr(key)).Style(s.SingleLine(true))
					ui.Box().Style(downloadBadgeStyle).Children(func() {
						ui.Text(func() string { return fmt.Sprint(len(selectTasks(v.tasks.Get(), key))) }).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
					})
				})
			})
		}
	})
}

func (v *desktopShell) navGroup(key string, compact func() bool) {
	ui.Show(func() bool { return !compact() }, func() { ui.Text(v.tr(key)).Style(captionStyle, s.Padding(8, 8, 4), s.Shrink(0)) })
}

func (v *desktopShell) navigation(page, icon string, compact func() bool, count func() int) {
	ui.Button("").Label(v.tr(page)).Style(sidebarItemStyle, s.Dynamic(func() s.Attr {
		if v.page.Get() == page {
			return s.Of(s.Background(sidebarChosenColor), s.Hover(s.Background(sidebarChosenColor)))
		}
		return s.Of(s.Background(s.Transparent), s.Hover(s.Background(sidebarHoverColor)))
	})).OnClick(func() { v.page.Set(page) }).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Must(icon)).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.Shrink(0))
			ui.Show(func() bool { return !compact() }, func() {
				ui.Text(v.tr(page)).Style(s.Grow(1), s.FontSize(14), s.SingleLine(true))
				if count != nil {
					ui.Text(func() string {
						n := count()
						if n == 0 {
							return ""
						}
						return fmt.Sprint(n)
					}).Style(captionStyle)
				}
			})
		})
	}).Tooltip(v.tr(page))
}

func (v *desktopShell) releaseContent() {
	ui.Show(func() bool { return v.release.Get().Tag == "" }, func() { emptyState("search", v.tr("query_empty")) }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(20, 24, 12), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return v.release.Get().Tag }).Style(s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			ui.Text(func() string {
				r := v.release.Get()
				key := "official"
				if r.Provider == "official-web" {
					key = "official_web"
				}
				label := locales.T(v.language.Get(), key)
				if r.Cached {
					label += " / " + locales.T(v.language.Get(), "cached")
					if !r.FetchedAt.IsZero() {
						label += " / " + r.FetchedAt.Local().Format("01-02 15:04")
					}
				}
				return label
			}).Style(captionStyle)
		})
		ui.Show(func() bool { return len(v.release.Get().Assets) == 0 }, func() { emptyState("folder", v.tr("no_assets")) })
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 24)).Children(func() {
				ui.For(func() []github.Asset { return v.release.Get().Assets }, func(a github.Asset) string { return fmt.Sprintf("%s/%d/%s/%s", a.URL, a.Size, a.Digest, a.UpdatedAt) }, func(asset github.Asset) {
					ui.Row().Style(listRowStyle, s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.Icon(icons.Must("folder")).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.TextMuted), s.Shrink(0))
						ui.Text(asset.Name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14), s.SingleLine(true)).Tooltip(asset.Name)
						ui.Text(size(asset.Size)).Style(captionStyle, s.Shrink(0))
						iconButton("download", v.tr("download"), func() {
							v.download(downloader.Resource{URL: asset.URL, Size: asset.Size, SHA256: asset.SHA256(), AssetID: asset.ID, UpdatedAt: asset.UpdatedAt, DigestSource: v.release.Peek().Provider}, asset.Name)
						})
					})
				})
			})
		})
	})
}

func (v *desktopShell) taskContent(filter *ui.Signal[string]) {
	filtered := func() []downloader.Task { return selectTasks(v.tasks.Get(), filter.Get()) }
	ui.Show(func() bool { return len(filtered()) == 0 }, func() {
		key := "empty"
		icon := "download"
		if filter.Get() == "completed" {
			key = "empty_completed"
			icon = "checkbox-circle"
		}
		emptyState(icon, v.tr(key))
	}, func() {
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 24)).Children(func() {
				ui.For(filtered, func(t downloader.Task) string {
					return fmt.Sprintf("%s/%s/%d/%s/%s", t.ID, t.State, t.Committed, t.Error, t.Source)
				}, func(task downloader.Task) {
					ui.Row().Style(listRowStyle, s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.Icon(icons.Must("download")).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted), s.Shrink(0))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
							ui.Text(filepath.Base(task.Path)).Style(s.FontSize(14), s.SingleLine(true)).Tooltip(task.Path)
							ui.Text(func() string {
								label := locales.T(v.language.Get(), task.State)
								if task.State == "Completed" {
									key := "unverified"
									if task.Resource.SHA256 != "" && (task.Resource.AssetID > 0 || task.Resource.DigestSource == "official-web") {
										key = "verified"
									}
									label += " / " + locales.T(v.language.Get(), key)
								}
								if name := network.RelayName(task.Source); name != "" {
									label += " / " + name
								}
								return label + "   " + size(task.Committed) + " / " + size(task.Resource.Size)
							}).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
							if task.Error != "" {
								ui.Text(task.Error).Style(captionStyle, s.TextColor(s.Palette.Danger), s.MaxLines(2)).Tooltip(task.Error)
							}
						})
						if task.State == "Downloading" {
							iconButton("pause", v.tr("pause"), func() { v.pause(task.ID) })
						}
						if task.State == "Paused" || task.State == "Failed" || task.State == "Queued" {
							iconButton("refresh", v.tr("resume"), func() { v.resume(task.ID) })
						}
						if task.State != "Completed" && task.State != "Canceled" {
							iconButton("close", v.tr("cancel"), func() { v.cancel(task.ID) })
						}
					})
				})
			})
		})
	})
}

func (v *desktopShell) composer() {
	ui.Column().Style(s.Width(s.Fill), s.Padding(16, 0, 0), s.Shrink(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(12), panelStyle).Children(func() {
			ui.TextInput(v.input).Placeholder(v.tr("placeholder")).OnSubmit(func() { v.page.Set(pageRelease); v.query() }).Style(s.Width(s.Fill), s.Height(36), s.FontSize(14), s.BorderWidth(float32(0)), s.Background(s.Palette.Surface))
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.Must("search")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
				ui.Text(v.tr("release_assets")).Style(captionStyle, s.Grow(1))
				ui.PrimaryButton(v.tr("query")).Style(primaryStyle, s.Height(32), s.FontSize(14), s.Padding(0, 16), s.BorderWidth(float32(0))).Disabled(v.busy).OnClick(func() { v.page.Set(pageRelease); v.query() })
			})
		})
	})
}

func (v *desktopShell) settings(theme *ui.Signal[string]) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 2, 16), s.Gap(20)).Children(func() {
		ui.Text(v.tr("appearance")).Style(s.FontSize(14), s.FontWeight(s.Bold))
		ui.Column().Style(settingsGroupStyle).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
				ui.Text(v.tr("theme")).Style(s.FontSize(14))
				ui.Row().Style(s.Gap(8)).Children(func() {
					for _, key := range []string{"theme_system", "theme_light", "theme_dark"} {
						ui.Button(v.tr(key)).Style(controlStyle, s.Dynamic(func() s.Attr {
							if theme.Get() == key {
								return s.Background(selectedColor)
							}
							return s.Background(s.Palette.SurfaceHover)
						})).OnClick(func() {
							theme.Set(key)
							c := ui.Current()
							switch key {
							case "theme_light":
								mygo.Theme.SetSource(mygo.ThemeLight)
								c.SetTheme(v.light)
							case "theme_dark":
								mygo.Theme.SetSource(mygo.ThemeDark)
								c.SetTheme(v.dark)
							default:
								mygo.Theme.SetSource(mygo.ThemeSystem)
								c.SetThemes(v.light, v.dark)
							}
						})
					}
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Padding(16), s.Gap(16), s.Align(s.Center), s.BorderWidth(float32(.5), 0, 0, 0), s.BorderColor(separatorColor)).Children(func() {
				ui.Text(v.tr("language_label")).Style(s.FontSize(14), s.Grow(1))
				for _, lang := range []string{"zh-Hans", "en"} {
					label := "简体中文"
					if lang == "en" {
						label = "English"
					}
					ui.Button(label).Style(controlStyle, s.Dynamic(func() s.Attr {
						if v.language.Get() == lang {
							return s.Background(selectedColor)
						}
						return s.Background(s.Palette.SurfaceHover)
					})).OnClick(func() { v.language.Set(lang) })
				}
			})
		})
		ui.Text(v.tr("network")).Style(s.FontSize(14), s.FontWeight(s.Bold))
		ui.Row().Style(settingsGroupStyle, s.Padding(16), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Text("HelloGitHub Hosts").Style(s.FontSize(14), s.Grow(1))
			ui.Button(v.tr("refresh")).Style(controlStyle).Disabled(v.busy).OnClick(v.refresh)
		})
		ui.Show(func() bool { return v.status.Get() == "mapping_ok" }, func() { ui.Text(v.tr("mapping_ok")).Style(captionStyle) })
	})
}

func iconButton(name string, label func() string, onClick func()) {
	ui.Button("").Label(label).Style(quietButtonStyle, s.Width(32), s.Height(32), s.Padding(8), s.Shrink(0)).OnClick(onClick).Children(func() { ui.Icon(icons.Must(name)).Style(s.Width(16), s.Height(16)) }).Tooltip(label)
}

func emptyState(icon string, text func() string) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(80), s.Justify(s.Center), s.Align(s.Center), s.Gap(16), s.Padding(24)).Children(func() {
		ui.Box().Style(s.Width(44), s.Height(44), s.Radius(10), s.Background(s.Palette.SurfaceHover), s.Padding(12)).Children(func() { ui.Icon(icons.Must(icon)).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted)) })
		ui.Text(text).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
	})
}

func selectTasks(tasks []downloader.Task, filter string) []downloader.Task {
	var result []downloader.Task
	for _, t := range tasks {
		switch filter {
		case "completed":
			if t.State != "Completed" {
				continue
			}
		case "failed":
			if t.State != "Failed" {
				continue
			}
		case "active":
			if t.State != "Queued" && t.State != "Resolving" && t.State != "Downloading" && t.State != "Verifying" && t.State != "Finalizing" {
				continue
			}
		}
		result = append(result, t)
	}
	return result
}

func size(n int64) string {
	if n < 0 {
		return "?"
	}
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	}
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f KiB", float64(n)/1024)
}
