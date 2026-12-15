package ui

import (
	"fmt"
	"net/url"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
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

var (
	assetSecondary   = s.Of(controlStyle, hairline, s.Background(s.Palette.Surface), s.TextColor(accentText))
	assetActionStyle = s.Of(releaseAction, s.Height(26), s.Radius(7), s.FontSize(12), s.Gap(4), s.Padding(0, 10))
)

// releaseRanking caches lowercase names alongside immutable ranked rows.
// Search only scans this index, without running the classifier on each key.
type releaseRanking struct {
	rows  []assetmatch.Match
	names []string
}

const largeRelease = 64

func (v *desktopShell) rankAssets(release func() github.Release, system, arch *ui.Signal[string]) *ui.Signal[*releaseRanking] {
	type request struct {
		r    github.Release
		lang string
	}
	result := ui.NewSignal[*releaseRanking](nil)
	sameRelease := func(a, b github.Release) bool {
		return a.ID == b.ID && a.Owner == b.Owner && a.Repo == b.Repo && a.Tag == b.Tag
	}
	ui.WatchFunc(func() request { return request{release(), v.language.Get()} }, func(next, prev request) {
		r := next.r
		reset := result.Peek() == nil || !sameRelease(r, prev.r)
		if reset {
			system.Set(keyReleasePlatform)
			arch.Set(keyReleaseArch)
		}
		beforeOS, beforeArch := system.Peek(), arch.Peek()
		rank := func() *releaseRanking {
			rows := assetmatch.RankForLanguage(r, runtime.GOOS, runtime.GOARCH, next.lang)
			names := make([]string, len(rows))
			for i, row := range rows {
				names[i] = strings.ToLower(row.Name)
			}
			return &releaseRanking{rows, names}
		}
		apply := func(index *releaseRanking) {
			// Preserve a manual choice on refresh if it is still available.
			// A filter picked while ranking was in flight wins over automatic defaults.
			unchanged := system.Peek() == beforeOS && arch.Peek() == beforeArch
			if unchanged && (reset || !slices.ContainsFunc(index.rows, func(row assetmatch.Match) bool {
				return (system.Peek() == keyReleasePlatform || system.Peek() == prefixRelease+row.System) && (arch.Peek() == keyReleaseArch || arch.Peek() == prefixRelease+row.Arch)
			})) {
				osKey, cpuKey := nativeFilters(index.rows)
				system.Set(osKey)
				arch.Set(cpuKey)
			}
			result.Set(index)
		}
		if len(r.Assets) <= largeRelease && len(r.Body) <= 64<<10 {
			apply(rank())
			return
		}
		// Never let an earlier release's rows dispatch downloads on a new one.
		result.Set(nil)
		active := true
		ui.OnCleanup(func() { active = false })
		v.background(func() {
			index := rank()
			v.post(func() {
				if active {
					apply(index)
				}
			})
		})
	}, func(a, b request) bool {
		return sameRelease(a.r, b.r) && a.lang == b.lang && a.r.Body == b.r.Body && a.r.Prerelease == b.r.Prerelease && slices.Equal(a.r.Assets, b.r.Assets)
	})
	return result
}

func (v *desktopShell) releaseAssets(release func() github.Release, activeTab *ui.Signal[string]) {
	showHeading := activeTab == nil
	system, arch := ui.NewSignal(keyReleasePlatform), ui.NewSignal(keyReleaseArch)
	ranking := v.rankAssets(release, system, arch)
	sources := ui.NewMemoFunc(func() []assetmatch.Match { return sourceArchives(release()) }, nil)
	assets := ui.NewMemoFunc(func() []github.Asset {
		files := append([]github.Asset(nil), release().Assets...)
		for _, row := range sources.Get() {
			files = append(files, row.Asset)
		}
		return files
	}, nil)
	page := pageRelease
	if !showHeading {
		page = pageLibrary
	}
	status := v.observeAssets(page, release, assets.Get)
	multi := ui.NewSignal(false)
	search, searchOpen := ui.NewSignal(""), ui.NewSignal(false)
	var field *ui.TextInputElement
	find := func() {
		if showHeading && !v.resultMatchesInput() {
			return
		}
		if searchOpen.Peek() && field != nil {
			field.Focus()
			field.SetTextSelection(0, len([]rune(search.Peek())))
			return
		}
		searchOpen.Set(true)
	}
	if showHeading {
		v.find[pageRelease] = find
	} else {
		ui.Show(func() bool { return activeTab.Get() == keyReleaseAssets }, func() { ui.Shortcut(ui.Cmd, ui.KeyF, find) })
	}
	// Keep only unchanged resources from the same release. Asset includes URL,
	// size, update time and digest, including for web releases without IDs.
	type releaseKey struct {
		owner, repo, tag string
		id               int64
	}
	identity := func() releaseKey { r := release(); return releaseKey{r.Owner, r.Repo, r.Tag, r.ID} }
	var previous releaseKey
	var picks map[github.Asset]*ui.Signal[bool]
	checked := ui.NewMemoFunc(func() map[github.Asset]*ui.Signal[bool] {
		key := identity()
		items := make(map[github.Asset]*ui.Signal[bool])
		for _, asset := range assets.Get() {
			if key == previous && picks[asset] != nil {
				items[asset] = picks[asset]
			} else {
				items[asset] = ui.NewSignal(false)
			}
		}
		previous, picks = key, items
		return items
	}, nil)
	ui.WatchFunc(func() []github.Asset {
		var unavailable []github.Asset
		for a, pick := range checked.Get() {
			if pick.Get() && !status(a).available() {
				unavailable = append(unavailable, a)
			}
		}
		return unavailable
	}, func(items, _ []github.Asset) {
		for _, a := range items {
			if pick := checked.Get()[a]; pick != nil {
				pick.Set(false)
			}
		}
	}, nil)
	expanded := make(map[string]*ui.Signal[bool])
	for _, key := range []string{keyReleaseAliases, keyReleaseComponents, keyReleaseChecks, keyReleaseExtras, keyReleaseSourceGroup, keyReleaseSources} {
		expanded[key] = ui.NewSignal(false)
	}
	ui.Watch(identity, func(_, _ releaseKey) {
		for k, open := range expanded {
			open.Set(k == keyReleaseSources && len(release().Assets) == 0)
		}
		multi.Set(false)
		search.Set("")
		searchOpen.Set(false)
	})
	groups := ui.NewMemoFunc(func() map[string][]assetmatch.Match {
		osKey, cpuKey := system.Get(), arch.Get()
		query := strings.ToLower(strings.TrimSpace(search.Get()))
		out := make(map[string][]assetmatch.Match)
		index := ranking.Get()
		if index == nil {
			return out
		}
		for i, row := range index.rows {
			if osKey != keyReleasePlatform && osKey != prefixRelease+row.System || cpuKey != keyReleaseArch && cpuKey != prefixRelease+row.Arch {
				continue
			}
			if query != "" && !strings.Contains(index.names[i], query) {
				continue
			}
			key := assetGroup(row)
			out[key] = append(out[key], row)
		}
		if osKey == keyReleasePlatform && cpuKey == keyReleaseArch {
			for _, row := range sources.Get() {
				if query == "" || strings.Contains(strings.ToLower(row.Name), query) {
					out[keyReleaseSources] = append(out[keyReleaseSources], row)
				}
			}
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
		ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(s.Gap(2), s.Padding(2), s.Height(28), s.Radius(9), recessed, s.Shrink(0)).Children(func() { v.tabStrip(keys, selection, true) })
	}
	var trigger ui.Element
	ui.Row().Style(rowStyle, s.Padding(0, 10, 0, 0), s.Shrink(0), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			if showHeading {
				ui.Text(v.tr(keyReleaseAssets)).Style(headingStyle)
			}
			ui.Show(func() bool {
				return strings.TrimSpace(search.Get()) != "" || system.Get() != keyReleasePlatform || arch.Get() != keyReleaseArch
			}, func() {
				ui.Button(func() string { return fmt.Sprintf(v.tr(keyShowAllAssets)(), len(assets.Get())) }).Style(quietButtonStyle, s.Height(26), s.FontSize(12), s.Padding(0, 6), s.TextColor(accentText)).OnClick(func() {
					search.Set("")
					system.Set(keyReleasePlatform)
					arch.Set(keyReleaseArch)
				})
			}, func() {
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseCount)(), count(), len(assets.Get())) }).Style(captionStyle)
			})
			modeLabel := func() string {
				if multi.Get() {
					return v.tr(keyCancel)()
				}
				return v.tr(keyMultiSelect)()
			}
			ui.Button(emptyString).Label(modeLabel).Style(assetSecondary, assetActionStyle).OnClick(func() {
				if multi.Peek() {
					for _, pick := range checked.Get() {
						pick.Set(false)
					}
				}
				multi.Set(!multi.Peek())
			}).Disabled(func() bool { return len(assets.Get()) == 0 }).Children(func() {
				ui.DynamicOn(multi.Get, func(active bool) {
					icon := iconCheckboxCircle
					if active {
						icon = iconClose
					}
					ui.Icon(icons.Must(icon)).Style(s.Width(14), s.Height(14))
				})
				ui.Text(modeLabel).Style(s.SingleLine(true))
			})
			trigger = iconButton(iconSearch, v.tr(keyFindAsset), find).KeyShortcuts(ui.Cmd, ui.KeyF).Disabled(func() bool { return len(assets.Get()) == 0 })
		})
		ui.Row().Style(s.Gap(10), s.Shrink(0)).Children(func() {
			tabs(system, keyReleasePlatform, keyReleaseWindows, keyReleaseDarwin, keyReleaseLinux, keyReleaseOther)
			tabs(arch, keyReleaseArch, keyReleaseAmd64, keyReleaseArm64, keyReleaseOther)
		})
	})
	ui.Show(searchOpen.Get, func() {
		closeSearch := func() { search.Set(""); searchOpen.Set(false); trigger.Focus(ui.FocusOptions{PreventScroll: true}) }
		ui.Row().Style(rowStyle, searchStyle, s.Height(32), s.Padding(0, 4, 0, 10), s.Shrink(0)).Children(func() {
			field = ui.TextInput(search).Placeholder(v.tr(keyFindAsset)).OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					closeSearch()
					return true
				}
				return false
			})
			field.Label(v.tr(keyFindAsset)).Style(flexible, s.Height(28), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(float32(0))).AutoFocus()
			iconButton(iconClose, v.tr(keyCloseSearch), closeSearch)
		})
	})
	ui.Show(multi.Get, func() {
		v.selectionBar(func() []github.Asset {
			var rows []github.Asset
			for key, group := range groups.Get() {
				if open := expanded[key]; open != nil && !open.Get() {
					continue
				}
				for _, row := range group {
					if status(row.Asset).available() {
						rows = append(rows, row.Asset)
					}
				}
			}
			return rows
		}, func() []github.Asset {
			var picked []github.Asset
			for _, a := range assets.Get() {
				if checked.Get()[a].Get() && status(a).available() {
					picked = append(picked, a)
				}
			}
			return picked
		}, checked.Get, func(picked []github.Asset) {
			items := make([]downloader.Selection, 0, len(picked))
			for _, a := range picked {
				items = append(items, downloader.Selection{Resource: v.releaseResource(release(), a), Name: a.Name})
			}
			v.downloadBatch(items)
		})
	})
	ui.Show(func() bool { return count() == 0 }, func() {
		emptyState(iconSearch, func() string {
			if ranking.Get() == nil {
				return v.tr(keyWorking)()
			}
			if len(assets.Get()) == 0 {
				return v.tr(keyNoAssets)()
			}
			return v.tr(keyReleaseNoMatches)()
		})
	})
	insets := s.Padding(0, 10, 0, 0)
	if showHeading {
		// Main release panel: 20 DIP on the left, 10 on the right plus 10 inside the list.
		insets = s.Dynamic(func() s.Attr {
			l := v.layout.Get()
			return l.edgeScroll(l.width-40, 20, 0)
		})
	}

	scroll := ui.NewScrollState()

	type filterKey struct{ system, arch string }
	offsets := map[filterKey]float32{}
	ui.Watch(identity, func(_, _ releaseKey) { clear(offsets); scroll.ScrollTo(0, 0) })
	ui.Watch(func() filterKey {
		if strings.TrimSpace(search.Get()) != "" {
			return filterKey{}
		}
		return filterKey{system.Get(), arch.Get()}
	}, func(next, prev filterKey) {
		if prev.system != "" {
			offsets[prev] = scroll.Y()
		}
		scroll.ScrollTo(0, offsets[next])
	})
	keys := []string{keyReleaseSuggested, keyReleasePackages, keyReleaseAliases, keyReleaseComponents, keyReleaseChecks, keyReleaseExtras, keyReleaseSourceGroup, keyReleaseSources}
	drawAsset := func(key string, row assetmatch.Match) {
		state := func() assetStatus { return status(row.Asset) }
		v.assetRow(row, key == keyReleaseSources, func() {
			if multi.Peek() && state().available() {
				pick := checked.Get()[row.Asset]
				pick.Set(!pick.Peek())
			}
		}, func(button s.Attr) {
			ui.Show(func() bool { return multi.Get() && state().available() }, func() {
				ui.Checkbox(checked.Get()[row.Asset], emptyString).Label(func() string { return fmt.Sprintf(v.tr(keySelectAsset)(), row.Name) }).Style(s.Padding(8))
			}, func() {
				v.assetAction(state, func() { v.downloadRelease(release(), row.Asset) }, button)
			})
		})
	}
	heading := func(key string) {
		rows := func() []assetmatch.Match { return groups.Get()[key] }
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
			return
		}
		open := expanded[key]
		ui.Button(emptyString).Label(v.tr(key)).Expanded(open.Get).Style(quietButtonStyle, rowStyle, s.Height(32), s.Radius(12), s.Padding(0, 12), s.Background(pair(hexF6F7FF, hex202635))).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			ui.Text(v.tr(key)).Style(captionStyle, s.FontWeight(s.Medium))
			space()
			ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseItems)(), len(rows())) }).Style(captionStyle)
			disclosureArrow(open.Get)
		})
	}
	// Use the same headers, actions and selection model for long releases.
	// Base the choice on the full release so typing never switches list types.
	ui.Show(func() bool { return len(assets.Get()) > largeRelease }, func() {
		type entry struct {
			group  string
			header bool
			row    assetmatch.Match
		}
		rows := ui.NewMemoFunc(func() []entry {
			groups := groups.Get()
			out := make([]entry, 0, count()+len(keys))
			for _, key := range keys {
				if len(groups[key]) == 0 {
					continue
				}
				out = append(out, entry{group: key, header: true})
				if open := expanded[key]; open != nil && !open.Get() {
					continue
				}
				for _, row := range groups[key] {
					out = append(out, entry{group: key, row: row})
				}
			}
			return out
		}, slices.Equal[[]entry])
		list := ui.List(rows.Get, func(e entry) entry { return e }, func(e entry, _ ui.ListRow) {
			if e.header {
				heading(e.group)
			} else {
				drawAsset(e.group, e.row)
			}
		}).EstimatedRowHeight(68).RowStyle(s.Of(s.Padding(0, 0, 6, 0), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Style(pageFill, insets).Hidden(func() bool { return count() == 0 })
		list.TrackScroll(scroll)
	}, func() {
		list := ui.ScrollView().Hidden(func() bool { return count() == 0 }).Style(pageFill, insets)
		list.TrackScroll(scroll)
		list.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, key := range keys {
					rows := func() []assetmatch.Match { return groups.Get()[key] }
					ui.Show(func() bool { return len(rows()) > 0 }, func() {
						heading(key)
						content := func() {
							ui.For(rows, func(row assetmatch.Match) assetmatch.Match { return row }, func(row assetmatch.Match) { drawAsset(key, row) })
						}
						if open := expanded[key]; open != nil {
							disclosure(open.Get, s.Gap(6), content)
						} else {
							content()
						}
					})
				}
			})
		})
	})
}

func (v *desktopShell) assetRow(row assetmatch.Match, source bool, toggle func(), action func(s.Attr)) {
	fill, border := pair(hexF6F7FF, hex202635), separatorColor
	button := assetSecondary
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
	ui.Row().Style(rowStyle, hairline, s.BorderColor(border), s.Background(fill), s.Padding(9, 10), s.Radius(12)).Children(func() {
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
				}).Style(s.MinWidth(0), s.Shrink(1), labelStyle, s.SingleLine(true)).Tooltip(row.Name).OnClick(toggle)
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
		action(button)
	})
}
