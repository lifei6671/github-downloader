package ui

import (
	"fmt"
	"net/url"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

func sourceArchives(r github.Release) []assetmatch.Match {
	if releaseURL(r) == emptyString || r.Draft {
		return nil
	}
	base := githubBaseURL + r.Owner + pathSlash + r.Repo + archiveTagPath + url.PathEscape(r.Tag)
	stem := r.Repo + hyphen + strings.Map(func(c rune) rune {
		if strings.ContainsRune(invalidFilenameChars, c) || c < 32 {
			return '-'
		}
		return c
	}, r.Tag)
	var rows []assetmatch.Match
	for _, ext := range []string{zipFormat, pathTarGz} {
		rows = append(rows, assetmatch.Match{Asset: github.Asset{Name: stem + dot + ext, URL: base + dot + ext, Size: -1}, Kind: assetmatch.Kind(ext)})
	}
	return rows
}

func nativeFilters(rows []assetmatch.Match) (string, string) {
	if len(rows) > 0 && rows[0].Candidate {
		return keyReleaseWindows, keyReleaseArch
	}
	if len(rows) > 0 && rows[0].Recommended {
		return prefixRelease + rows[0].System, prefixRelease + rows[0].Arch
	}
	return keyReleasePlatform, keyReleaseArch
}

func assetGroup(m assetmatch.Match) string {
	switch {
	case m.AliasOf != "":
		return keyReleaseAliases
	case m.Recommended:
		return keyReleaseSuggested
	case m.Program():
		return keyReleasePackages
	}
	switch m.Kind {
	case assetmatch.Delta, assetmatch.Component, assetmatch.Container, assetmatch.Debug:
		return keyReleaseComponents
	case assetmatch.Checksum, assetmatch.Signature:
		return keyReleaseChecks
	case assetmatch.Source:
		return keyReleaseSourceGroup
	default:
		return keyReleaseExtras
	}
}

func (v *desktopShell) releaseAssets(release func() github.Release, showHeading bool) {
	system, arch := ui.NewSignal(keyReleasePlatform), ui.NewSignal(keyReleaseArch)
	all := ui.NewMemoFunc(func() []assetmatch.Match {
		return assetmatch.RankForLanguage(release(), runtime.GOOS, runtime.GOARCH, v.language.Get())
	}, nil)
	sources := ui.NewMemoFunc(func() []assetmatch.Match { return sourceArchives(release()) }, nil)
	ui.WatchFunc(release, func(_, _ github.Release) {
		osKey, cpuKey := nativeFilters(all.Get())
		system.Set(osKey)
		arch.Set(cpuKey)
	}, nil)
	groups := ui.NewMemoFunc(func() map[string][]assetmatch.Match {
		osKey, cpuKey := system.Get(), arch.Get()
		out := make(map[string][]assetmatch.Match)
		for _, row := range all.Get() {
			if osKey != keyReleasePlatform && osKey != prefixRelease+row.System || cpuKey != keyReleaseArch && cpuKey != prefixRelease+row.Arch {
				continue
			}
			key := assetGroup(row)
			out[key] = append(out[key], row)
		}
		if osKey == keyReleasePlatform && cpuKey == keyReleaseArch {
			out[keyReleaseSources] = sources.Get()
		}
		return out
	}, nil)
	count := func() int {
		n := 0
		for _, group := range groups.Get() {
			n += len(group)
		}
		return n
	}
	tabs := func(selection *ui.Signal[string], keys ...string) {
		ui.Row().Style(s.Gap(2), s.Padding(2), s.Height(28), s.Radius(14), s.Background(insetColor), hairline, s.Shrink(0)).Children(func() { v.tabStrip(keys, selection, true) })
	}
	ui.Row().Style(rowStyle, s.Padding(0, 10, 0, 0), s.Shrink(0), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			if showHeading {
				ui.Text(v.tr(keyReleaseAssets)).Style(headingStyle)
			}
			ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseCount)(), count(), len(all.Get())+len(sources.Get())) }).Style(badgeStyle(accentText, insetColor))
		})
		ui.Row().Style(s.Gap(10), s.Shrink(0)).Children(func() {
			tabs(system, keyReleasePlatform, keyReleaseWindows, keyReleaseDarwin, keyReleaseLinux, keyReleaseOther)
			tabs(arch, keyReleaseArch, keyReleaseAmd64, keyReleaseArm64, keyReleaseOther)
		})
	})
	ui.Show(func() bool { return count() == 0 }, func() {
		emptyState(iconSearch, func() string {
			if len(all.Get())+len(sources.Get()) == 0 {
				return v.tr(keyNoAssets)()
			}
			return v.tr(keyReleaseNoMatches)()
		})
	})
	list := ui.ScrollView().Hidden(func() bool { return count() == 0 }).Style(pageFill, s.Padding(0, 10, 0, 0))
	ui.Watch(func() string { return system.Get() + pathSlash + arch.Get() + pathSlash + releaseURL(release()) }, func(_, _ string) { list.ScrollTo(0, 0) })
	list.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for _, key := range []string{keyReleaseSuggested, keyReleasePackages, keyReleaseAliases, keyReleaseComponents, keyReleaseChecks, keyReleaseExtras, keyReleaseSourceGroup, keyReleaseSources} {
				rows := func() []assetmatch.Match { return groups.Get()[key] }
				ui.Show(func() bool { return len(rows()) > 0 }, func() {
					content := func() {
						ui.For(rows, func(row assetmatch.Match) assetmatch.Match { return row }, func(row assetmatch.Match) {
							v.assetRow(row, key == keyReleaseSources, func() { v.downloadRelease(release(), row.Asset) })
						})
					}
					if key == keyReleaseSuggested || key == keyReleasePackages {
						ui.Row().Style(rowStyle, s.Padding(2, 4)).Children(func() {
							ui.Text(func() string {
								if key == keyReleasePackages && len(groups.Get()[keyReleaseSuggested]) > 0 {
									return v.tr(keyReleaseOthers)()
								}
								return v.tr(key)()
							}).Style(captionStyle, s.FontWeight(s.Medium))
							space()
							ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseItems)(), len(rows())) }).Style(captionStyle)
						})
						content()
						return
					}
					open := ui.NewSignal(false)
					ui.Watch(func() string { r := release(); return r.Owner + pathSlash + r.Repo + pathSlash + r.Tag }, func(_, _ string) { open.Set(key == keyReleaseSources && len(release().Assets) == 0) })
					ui.Button(emptyString).Label(v.tr(key)).Expanded(open.Get).Style(quietButtonStyle, rowStyle, s.Height(32), s.Radius(12), s.Padding(0, 12), s.Background(pair(hexF6F7FF, hex202635))).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
						ui.Text(v.tr(key)).Style(captionStyle, s.FontWeight(s.Medium))
						space()
						ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseItems)(), len(rows())) }).Style(captionStyle)
						disclosureArrow(open.Get)
					})
					disclosure(open.Get, s.Gap(6), content)
				})
			}
		})
	})
}

func (v *desktopShell) assetRow(row assetmatch.Match, source bool, download func()) {
	fill, border := pair(hexF6F7FF, hex202635), separatorColor
	button := s.Of(controlStyle, hairline, s.Background(s.Palette.Surface), s.TextColor(accentText))
	icon, ink, bg := iconFolder, s.Palette.TextMuted, panelColor
	switch {
	case row.Recommended:
		fill, border = pair(borderLightHex, navSelectionDarkHex), pair(focusedBorderDarkHex, borderHoverDarkHex)
		icon, ink, bg = iconBox3, white, accentFill
		button = primaryStyle
	case source:
		icon = iconCodeSSlash
	case row.Kind == assetmatch.Checksum || row.Kind == assetmatch.Signature:
		icon = iconShieldCheck
	case row.CLI || row.System == systemLinux:
		icon = iconTerminal
	}
	ui.Row().Style(rowStyle, hairline, s.BorderColor(border), s.Background(fill), s.Padding(9, 10), s.Radius(20)).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Padding(8), s.Radius(16), s.Background(bg)).Children(func() {
			ui.Icon(icons.Must(icon)).Style(s.Width(16), s.Height(16), s.TextColor(ink))
		})
		ui.Column().Style(flexible, s.Gap(4)).Children(func() {
			line(func() {
				ui.Text(func() string {
					if source {
						return fmt.Sprintf(v.tr(keyReleaseSourceFile)(), row.Kind)
					}
					return row.Name
				}).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(14), s.FontWeight(s.Medium), s.SingleLine(true)).Tooltip(row.Name)
				if row.Preview && row.Program() {
					ui.Text(v.tr(keyReleasePreview)).Style(badgeStyle(s.Palette.Warning, pair(hexFFEFD2, hex513917)))
				}
				if row.Recommended {
					ui.Text(v.tr(keyReleaseRecommended)).Style(badgeStyle(accentText, pair(hexC8D8FF, hex11264D))).Tooltip(v.tr(keyReleaseRecommendedHint))
				} else if row.Candidate {
					ui.Text(v.tr(keyReleaseUnknownArch)).Style(badgeStyle(s.Palette.Warning, pair(hexFFEFD2, hex513917)))
				}
			})
			line(func() {
				ui.Text(func() string {
					if source {
						return v.tr(keyReleaseGenerated)()
					}
					var parts []string
					if row.Size >= 0 {
						parts = append(parts, size(row.Size))
					}
					for _, k := range []string{row.System, row.Arch} {
						if k != emptyString && k != systemOther {
							parts = append(parts, v.tr(prefixRelease+k)())
						}
					}
					if row.Locale != emptyString {
						parts = append(parts, row.Locale)
					}
					if row.CLI && row.Program() {
						parts = append(parts, v.tr(keyReleaseCli)())
					}
					parts = append(parts, v.tr(prefixRelease+string(row.Kind))())
					if row.LinuxFormat != "" {
						parts = append(parts, v.tr(prefixRelease+row.LinuxFormat)())
					}
					if row.AliasOf != "" {
						parts = append(parts, fmt.Sprintf(v.tr(keyReleaseAliasOf)(), row.AliasOf))
					}
					if row.Inferred {
						parts = append(parts, v.tr(keyReleaseInferred)())
					}
					return strings.Join(parts, paddedSlash)
				}).Style(captionStyle, s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
				status, mark, color := keyReleaseUnverified, iconErrorWarning, pair(hex955300, hexFFBD77)
				if row.Companion != emptyString {
					status, mark, color = keyReleaseCompanion, iconShieldCheck, s.Palette.TextMuted
				}
				if row.SHA256() != emptyString {
					status, mark, color = keyReleaseDigest, iconShieldCheck, s.Palette.TextMuted
				}
				ui.Icon(icons.Must(mark)).Style(s.Width(14), s.Height(14), s.TextColor(color))
				label := ui.Text(v.tr(status)).Style(captionStyle, s.TextColor(color), s.SingleLine(true))
				if row.Companion != emptyString {
					label.Tooltip(row.Companion)
				}
			})
		})
		v.ioAction(keyDownload, v.tr(keyDownload), download).Style(button, releaseAction)
	})
}
