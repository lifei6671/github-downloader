package ui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	detailSidebarWidth  = 340
	detailColumnGap     = dip16
	detailReadmeInset   = dip18
	detailMaxWidth      = introReadingWidth + detailSidebarWidth + detailColumnGap + dip2*(readingDialogInset+detailReadmeInset)
	detailBackdropLight = "#F0F3FA"
	detailControlDark   = "#282D3A"
	detailInstallerDark = "#222A40"
	detailBlueEdge      = "#8EC8F6"
	detailBlueFill      = "#F0F7FF"
	detailBaseLight     = "#F9F9FB"
	detailBaseDark      = "#18191B"
	detailEdgeLight     = "#D9D9E0"
	detailEdgeDark      = "#363A3F"
	keyDetailVersion    = "detail_version"
	keyDetailInstaller  = "detail_installer"
	keyDetailFiles      = "detail_files"
	keyDetailStars      = "detail_stars"
	keyDetailLanguage   = "detail_language"
	keyDetailTopics     = "detail_topics"
	keyDetailRetry      = "detail_retry"
)

var (
	detailBackdrop      = pair(detailBackdropLight, detailBaseDark)
	detailFrame         = s.Of(s.Background(detailBackdrop), s.BorderWidth(float32(dip0)), s.MaxWidth(detailMaxWidth))
	detailBase          = pair(detailBaseLight, detailBaseDark)
	detailEdge          = pair(detailEdgeLight, detailEdgeDark)
	detailBarFill       = pair(hexF8FAFF, hex202635)
	detailToolbar       = s.Of(s.Width(s.Fill), s.Shrink(dip0), s.Background(detailBarFill), s.Radius(dip16, dip16, dip0, dip0), s.Padding(dip14, dip20))
	detailCard          = s.Of(s.Background(panelColor), s.Radius(dip16))
	detailPanel         = s.Of(detailCard, s.Overflow(s.Clip))
	detailFlat          = s.Of(s.Shadow(s.BoxShadow{}), s.Pressed(s.Shadow(s.BoxShadow{})), s.FocusVisible(s.Shadow(s.BoxShadow{Inset: true, Spread: dip1, Color: s.Palette.Focus})))
	detailOutline       = s.Of(detailFlat, hairline, s.BorderColor(detailEdge), s.Background(panelColor), s.Radius(dip6), s.Height(dip32))
	detailButton        = s.Of(controlStyle, s.FontSize(fontSize12), s.Padding(dip0, dip10), s.Gap(dip6))
	detailAction        = s.Of(detailButton, detailOutline)
	detailSoftField     = s.Of(detailFlat, s.BorderWidth(float32(dip0)), s.Background(pair(detailBackdropLight, detailControlDark)), s.Radius(dip10))
	detailSoftControl   = s.Of(detailSoftField, s.Height(dip32))
	detailHeaderAction  = s.Of(detailButton, detailSoftControl)
	detailClose         = s.Of(detailSoftControl, s.Radius(dip16), s.Background(s.Transparent))
	detailLinkAction    = s.Of(detailButton, detailSoftControl, s.Background(s.Transparent), s.TextColor(accentText))
	detailPrimaryButton = s.Of(primaryStyle, detailFlat, s.BorderWidth(float32(dip0)), s.Radius(dip10))
	detailPrimary       = s.Of(detailPrimaryButton, s.Width(s.Fill), s.Height(dip40))
)

func detailBadgeStyle(ink, fill s.Color) s.Attr {
	return s.Of(badgeStyle(ink, fill), s.BorderWidth(float32(dip0)))
}

// Keep release selection, download authorization and task state with each caller.
type detailVersion struct {
	tag, platforms string
	published      time.Time
	count          int
	installer      github.Asset
}

type appDetail struct {
	source                             introEntry
	tab                                *ui.Signal[string]
	id                                 int64
	repo                               string
	card                               func() *library.Card
	version                            func() detailVersion
	release                            func() github.Release
	chooseTab                          func(string)
	selection                          *ui.Signal[*github.SearchSelection]
	refreshNotes                       func()
	canSubscribe                       func() bool
	loadingAssets                      func() bool
	art, actions, status, files, extra func()
	download                           func(github.Asset)
}

func (v *desktopShell) wideDetail() bool { return readingWidth(v.viewport.Get()) >= dip860 }

func (v *desktopShell) applicationDetail(d appDetail) {
	if d.chooseTab == nil {
		d.chooseTab = d.tab.Set
	}
	wide := v.wideDetail
	ui.Column().Style(detailPanel, s.Width(s.Fill), s.Shrink(dip0)).Children(func() {
		v.detailHeader(d, func() bool {
			// Search has both refresh and save actions next to the version picker.
			return wide() && (d.source != introSearch || readingWidth(v.viewport.Get()) >= dip1000)
		})
		v.detailTabs(d)
	})
	v.detailOverview(d, wide)
	if d.source == introSearch || d.loadingAssets != nil {
		ui.Show(func() bool {
			return d.tab.Get() != keyAppDetails && d.version().tag == emptyString
		}, func() {
			ui.Row().Style(pageFill, detailPanel, s.Align(s.Center), s.Justify(s.Center), s.Gap(dip12)).Children(func() {
				ui.Text(v.tr(keyProjectLoading)).Style(captionStyle)
				ui.Show(func() bool { return !v.window.Preferences().ReduceMotion }, projectLoadingWave)
			})
		})
	}
	v.detailNotes(d)
	ui.Show(func() bool { return d.version().tag != emptyString }, func() {
		// The asset scrollbar extends into the dialog padding. Clipping the card blocks dragging it.
		ui.Column().Hidden(func() bool { return d.tab.Get() != keyReleaseAssets }).Style(pageFill, detailCard).Children(d.files)
	})
}

func (v *desktopShell) detailHeader(d appDetail, wide func() bool) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip14, dip18, dip12, dip18), s.Shrink(dip0), s.Gap(dip10),
		s.When(wide, s.Direction(s.Horizontal), s.Align(s.Center))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(dip16), s.When(wide, flexible)).Children(func() {
			d.art()
			ui.Column().Style(flexible, s.Gap(dip5)).Children(func() {
				title := ui.Text(func() string {
					if c := d.card(); c != nil {
						return c.Name()
					}
					return d.repo
				}).Selectable().Style(dialogTitleStyle, s.FontSize(fontSize20), s.SingleLine(true)).TooltipTruncated()
				v.detailRepoMenu(title, d.repo)
				ui.Row().Style(s.Align(s.Center), s.Gap(dip8)).Children(func() {
					v.detailRepo(d.repo)
					ui.Text(func() string {
						r := d.version()
						if r.tag == emptyString {
							return emptyString
						}
						var parts []string
						if !r.published.IsZero() {
							parts = append(parts, fmt.Sprintf(v.tr(keyMarketPublished)(), date(r.published)))
						}
						if d.tab.Get() != keyAppDetails {
							parts = append(parts, v.assetCountLabel(r.count))
						}
						return strings.Join(parts, tripleSpace)
					}).Style(captionStyle, s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
				})
			})
		})
		ui.Row().Style(s.Gap(dip8), s.Align(s.Center), s.Shrink(dip0), s.Wrap(true)).Children(d.actions)
	})
}

func (v *desktopShell) detailTabs(d appDetail) {
	type options struct{ notes, assets, sub bool }
	ui.Row().Style(rowStyle, s.Shrink(dip0), s.Wrap(true), s.Background(detailBarFill), s.Padding(dip8, dip18)).Children(func() {
		ui.DynamicOn(func() options {
			if d.source == introSearch {
				return options{notes: true, assets: true}
			}
			assets := d.version().tag != emptyString || d.loadingAssets != nil && d.loadingAssets()
			return options{strings.TrimSpace(d.release().Body) != emptyString, assets, d.canSubscribe != nil && d.canSubscribe()}
		}, func(o options) {
			keys := []string{keyAppDetails}
			if o.notes {
				keys = append(keys, keyReleaseNotes)
			} else if d.tab.Peek() == keyReleaseNotes {
				d.tab.Set(keyReleaseAssets)
			}
			if o.assets {
				keys = append(keys, keyReleaseAssets)
			} else if d.tab.Peek() == keyReleaseAssets {
				d.tab.Set(keyAppDetails)
			}
			if o.sub {
				keys = append(keys, subTab)
			} else if d.tab.Peek() == subTab {
				d.tab.Set(keyAppDetails)
			}
			metrics := tabMetrics{choose: d.chooseTab, height: dip32, radius: dip16, gap: dip4, fontSize: fontSize13, inset: func() float32 { return dip16 }}
			ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(s.Align(s.Center), s.Height(dip36), s.Gap(metrics.gap), s.Shrink(dip0)).Children(func() { v.tabStrip(keys, d.tab, metrics) })
		})
		d.status()
	})
}

type detailScrollPosition struct{ y, limit float32 }

func detailPosition(scroll *ui.ScrollState) detailScrollPosition {
	return detailScrollPosition{scroll.Y(), scroll.MaxY()}
}

// A larger viewport can clamp the offset for a single layout pass or
// until the window is restored. User scrolling supersedes that offset.
func (now detailScrollPosition) restore(scroll *ui.ScrollState, prev detailScrollPosition, clipped *float32) {
	switch {
	case now.limit < prev.y && now.y == now.limit:
		*clipped = max(*clipped, prev.y)
	case now.limit > prev.limit && *clipped > prev.limit && prev.y == prev.limit:
		scroll.ScrollTo(dip0, *clipped)
		if now.limit >= *clipped {
			*clipped = dip0
		}
	case now.y < now.limit:
		*clipped = dip0
	}
}

func trackDetailScroll() *ui.ScrollState {
	scroll := ui.NewScrollState()
	var clipped float32
	ui.Watch(func() detailScrollPosition { return detailPosition(scroll) }, func(now, prev detailScrollPosition) {
		now.restore(scroll, prev, &clipped)
	})
	return scroll
}

func (v *desktopShell) detailOverview(d appDetail, wide func() bool) {
	// Both children stay mounted during resizing. Only the visual order changes.
	scroll := trackDetailScroll()
	history := trackDetailScroll()
	body := scrollView().TrackScroll(scroll).Hidden(func() bool { return d.tab.Get() != keyAppDetails }).Style(flexible, insetScrollStyle)
	// The wide layout clamps the outer offset to zero. Keep the stacked
	// position separately from the two inner scroll views.
	var stackedY float32
	ui.Watch(func() bool { return d.tab.Get() == keyAppDetails && !wide() }, func(stacked, wasStacked bool) {
		if wasStacked {
			stackedY = scroll.Y()
		} else if stacked {
			scroll.ScrollTo(dip0, stackedY)
		}
	})
	bounds := body.Size()
	body.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(detailColumnGap), s.Align(s.Start), s.When(wide, s.Direction(s.Horizontal), s.Reverse(true))).Children(func() {
			ui.Column().Style(detailCard, s.Shrink(dip0), s.Padding(dip12, dip0), s.Dynamic(func() s.Attr {
				if wide() {
					return s.Of(s.Width(detailSidebarWidth), s.MaxHeight(bounds.Get().Height))
				}
				return s.Of(s.Width(s.Fill), s.MaxHeight(dip260))
			})).Children(func() {
				// In stacked mode the outer overview already uses the track in the dialog padding.
				scrollView().TrackScroll(history).Style(s.AlignSelf(s.Stretch), s.When(wide, insetScrollStyle), s.MinHeight(dip0), s.Shrink(flexUnit)).Children(func() {
					v.detailSummary(d, wide)
				})
			})
			ui.Column().Style(detailPanel, s.Dynamic(func() s.Attr {
				height := bounds.Get().Height
				if wide() {
					return s.Of(flexible, s.Height(height))
				}
				// Keep the toolbar reachable when the outer overview scrolls to the bottom.
				return s.Of(s.Width(s.Fill), s.Height(height), s.Shrink(dip0))
			})).Children(func() {
				description := func() string {
					if c := d.card(); c != nil {
						return renderEmoji(c.Metadata.Description)
					}
					return emptyString
				}
				if v.app != nil && v.app.Introductions != nil && d.repo != emptyString {
					v.introduction(d, description)
				} else {
					ui.Column().Style(s.Padding(dip16), s.Gap(dip12)).Children(func() {
						ui.Text(v.tr(keyIntro)).Style(headingStyle)
						ui.Text(description).Style(bodyStyle)
					})
				}
			})
		})
	})
}

func (v *desktopShell) detailSummary(d appDetail, wide func() bool) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip4, dip18), s.Gap(dip14), s.Shrink(dip0), s.When(func() bool { return !wide() }, s.Direction(s.Horizontal))).Children(func() {
		column := s.Dynamic(func() s.Attr {
			if wide() {
				return s.Width(s.Fill)
			}
			return flexible
		})
		showPublished := func(r detailVersion) bool {
			return r.tag != emptyString && !r.published.IsZero()
		}
		compact := func() bool { return !wide() && showPublished(d.version()) }
		ui.Column().Style(column, s.Gap(dip12), s.When(compact, s.Gap(dip6))).Children(func() {
			ui.DynamicOn(d.version, func(r detailVersion) {
				line(func() {
					ui.Text(v.tr(keyDetailVersion)).Style(captionStyle)
					ui.Text(orDash(r.tag)).Style(headingStyle, flexible, s.Font(monospaceFont), s.TextAlign(s.End), s.SingleLine(true)).TooltipTruncated()
				})
				if r.tag == emptyString {
					return
				}
				if showPublished(r) {
					v.detailValue(keyMarketPublishedTime, date(r.published))
				}
				if r.installer.Name != emptyString {
					ui.Column().Style(s.Width(s.Fill), s.Padding(dip10, dip12), s.Gap(dip4), s.Radius(dip10), s.Background(pair(hexF2F5FF, detailInstallerDark))).Children(func() {
						v.detailValue(keyDetailInstaller, size(r.installer.Size))
						ui.Text(r.installer.Name).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true)).TooltipTruncated()
					})
				}
				d.download(r.installer)
				ui.Button(func() string { return fmt.Sprintf(v.tr(keyDetailFiles)(), r.count) }).Style(detailLinkAction, s.Width(s.Fill)).OnClick(func() { d.chooseTab(keyReleaseAssets) })
			})
		})
		ui.Column().Style(column, s.Gap(dip5), s.When(wide, s.Gap(dip8))).Children(func() {
			v.detailMetadata(d)
		})
	})
}

func (v *desktopShell) detailMetadata(d appDetail) {
	ui.DynamicOn(d.version, func(r detailVersion) {
		if r.platforms != emptyString && r.platforms != emDash {
			v.detailValue(keyMarketPlatforms, r.platforms)
		}
	})
	ui.DynamicOn(d.card, func(c *library.Card) {
		if c == nil {
			return
		}
		last := c.Last().Tag
		if len(c.History) == emptyCount {
			last = v.tr(keyNotDownloaded)()
		} else if last == emptyString {
			last = v.tr(keyUnknownVersion)()
		}
		if c.Last().Path != emptyString {
			v.downloadLocation(*c).Style(rowStyle, s.Shrink(dip0)).Children(func() {
				ui.Text(v.tr(keyLibraryDownloaded)).Style(captionStyle, s.Shrink(dip0))
				ui.Text(last).Style(labelStyle, s.FontSize(fontSize12), flexible, s.SingleLine(true), s.TextAlign(s.End)).TooltipTruncated()
			})
		} else {
			v.detailValue(keyLibraryDownloaded, last)
		}
		if c.Metadata.Stars != nil || c.Metadata.Language != emptyString || len(c.Metadata.Topics) != emptyCount || d.repo != emptyString {
			detailSectionGap()
		}
		if c.Metadata.Stars != nil {
			v.detailValue(keyDetailStars, starCount(c.Metadata.Stars))
		}
		if c.Metadata.Language != emptyString {
			v.detailValue(keyDetailLanguage, c.Metadata.Language)
		}
		if len(c.Metadata.Topics) != emptyCount {
			ui.Text(v.tr(keyDetailTopics)).Style(captionStyle, s.Shrink(dip0))
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Start), s.Gap(dip6), s.Shrink(dip0)).Children(func() {
				for _, topic := range c.Metadata.Topics {
					ui.Text(topic).Style(detailBadgeStyle(accentText, navSelectionColor), s.MaxWidth(s.Fill), s.SingleLine(false))
				}
			})
		}
	})
	if d.repo != emptyString {
		ui.Button(emptyString).Label(v.tr(keyMarketRepo)).Style(quietButtonStyle, s.AlignSelf(s.Start), s.Gap(dip5), s.Padding(dip0), s.Height(dip22), s.TextColor(accentText)).Tooltip(d.repo).OnClick(func() { v.openPolicy(githubBaseURL + d.repo) }).Children(func() {
			ui.Text(v.tr(keyMarketRepo)).Style(s.FontSize(fontSize12))
			ui.Icon(icons.Must(iconExternalLink)).Style(s.Width(dip14), s.Height(dip14))
		})
	}
	d.extra()
}

func detailSectionGap() {
	ui.Box().Style(s.Height(dip6), s.Shrink(dip0))
}

func (v *desktopShell) downloadLocation(c library.Card) ui.Element {
	return ui.Button(emptyString).Label(v.tr(keyShowFile)).Tooltip(v.tr(keyShowFile)).
		Style(quietButtonStyle, s.Padding(dip0), s.Hover(s.TextColor(accentText))).
		OnClick(func() { v.inspectAssetFiles(recentCopies(c), true) })
}

func (v *desktopShell) detailValue(key, value string) {
	ui.Row().Style(rowStyle, s.Shrink(dip0)).Children(func() {
		ui.Text(v.tr(key)).Style(captionStyle, s.Shrink(dip0))
		ui.Text(value).Style(labelStyle, s.FontSize(fontSize12), flexible, s.SingleLine(true), s.TextAlign(s.End)).TooltipTruncated()
	})
}

func (v *desktopShell) detailRepo(repo string) {
	link := selectableLink(func() string { return repo }, func() { v.openPolicy(githubBaseURL + repo) }, s.Palette.TextMuted).
		Label(v.tr(keyOpenRepo)).Disabled(repo == emptyString).Tooltip(repo).
		Style(s.Font(monospaceFont), s.FontSize(fontSize12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit))
	v.detailRepoMenu(link, repo)
}

func (v *desktopShell) detailRepoMenu(target ui.Element, repo string) {
	if repo == emptyString {
		return
	}
	libraryMenu(ui.ContextMenuBase(target, ui.NewSignal(false)), func(m *ui.MenuParts) {
		menuAction(m, v.tr(keyCopyRepoName)(), iconClipboard).OnClick(v.menuCopy(repo))
		menuAction(m, v.tr(keyOpenGithubRepo)(), iconGitHub).OnClick(func() { v.openPolicy(githubBaseURL + repo) })
		menuAction(m, v.tr(keyOpenGithubReleases)(), iconExternalLink).OnClick(func() { v.openPolicy(githubBaseURL + repo + pathReleases) })
	})
}
