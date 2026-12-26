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
	detailSidebarWidth = 340
	// Radix Slate, steps 2 and 6.
	detailBaseLight    = "#F9F9FB"
	detailBaseDark     = "#18191B"
	detailEdgeLight    = "#D9D9E0"
	detailEdgeDark     = "#363A3F"
	keyDetailRead      = "detail_read"
	keyDetailVersion   = "detail_version"
	keyDetailInstaller = "detail_installer"
	keyDetailFiles     = "detail_files"
	keyDetailStars     = "detail_stars"
	keyDetailLanguage  = "detail_language"
	keyDetailRetry     = "detail_retry"
)

var (
	detailBase    = pair(detailBaseLight, detailBaseDark)
	detailEdge    = pair(detailEdgeLight, detailEdgeDark)
	detailSurface = s.Of(hairline, s.BorderColor(detailEdge), s.Background(panelColor), s.Radius(dip16))
	detailPanel   = s.Of(detailSurface, s.Overflow(s.Clip))
	detailFlat    = s.Of(s.Shadow(s.BoxShadow{}), s.Pressed(s.Shadow(s.BoxShadow{})), s.FocusVisible(s.Shadow(s.BoxShadow{Inset: true, Spread: dip1, Color: s.Palette.Focus})))
	detailOutline = s.Of(detailFlat, hairline, s.BorderColor(detailEdge), s.Background(panelColor), s.Radius(dip6), s.Height(dip32))
	detailAction  = s.Of(controlStyle, detailOutline, s.FontSize(fontSize12), s.Padding(dip0, dip10), s.Gap(dip6))
	detailPrimary = s.Of(primaryStyle, detailFlat, s.Width(s.Fill), s.Height(dip40), s.Radius(dip10))
)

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
	notes                              func() string
	canSubscribe                       func() bool
	art, actions, status, files, extra func()
	download                           func(github.Asset)
}

func (v *desktopShell) applicationDetail(d appDetail) {
	wide := func() bool { return readingWidth(v.viewport.Get()) >= dip860 }
	v.detailHeader(d, wide)
	v.detailTabs(d)
	v.detailOverview(d, wide)
	v.inspectorNotes(d.tab, d.notes, func() string { return d.version().tag })
	ui.Show(func() bool { return d.version().tag != emptyString }, func() {
		ui.Column().Hidden(func() bool { return d.tab.Get() != keyReleaseAssets }).Style(pageFill, s.Gap(dip8)).Children(d.files)
	})
}

func (v *desktopShell) detailHeader(d appDetail, wide func() bool) {
	ui.Column().Style(detailPanel, s.Width(s.Fill), s.Padding(dip16, dip20), s.Shrink(dip0), s.Gap(dip10),
		s.When(wide, s.Direction(s.Horizontal), s.Align(s.Center))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(dip16), s.When(wide, flexible)).Children(func() {
			d.art()
			ui.Column().Style(flexible, s.Gap(dip5)).Children(func() {
				ui.Text(func() string {
					if c := d.card(); c != nil {
						return c.Name()
					}
					return d.repo
				}).Style(dialogTitleStyle, s.FontSize(fontSize20), s.SingleLine(true)).TooltipTruncated()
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
	ui.Row().Style(rowStyle, s.Shrink(dip0), s.Wrap(true)).Children(func() {
		ui.DynamicOn(func() options {
			return options{strings.TrimSpace(d.notes()) != emptyString, d.version().tag != emptyString, d.canSubscribe != nil && d.canSubscribe()}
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
			metrics := tabMetrics{height: dip32, radius: dip16, gap: dip4, fontSize: fontSize13, inset: func() float32 { return dip16 }}
			ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(hairline, s.BorderColor(detailEdge), s.Align(s.Center), s.Background(panelColor), s.Height(dip42), s.Gap(metrics.gap), s.Padding(metrics.gap), s.Radius(dip22), s.Shrink(dip0)).Children(func() { v.tabStrip(keys, d.tab, metrics) })
		})
		d.status()
	})
}

func (v *desktopShell) detailOverview(d appDetail, wide func() bool) {
	// Both children stay mounted during resizing. Only the visual order changes.
	body := scrollView().Hidden(func() bool { return d.tab.Get() != keyAppDetails }).Style(flexible, insetScrollStyle)
	bounds := body.Size()
	body.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(dip16), s.Align(s.Start), s.When(wide, s.Direction(s.Horizontal), s.Reverse(true))).Children(func() {
			ui.Column().Style(detailSurface, s.Shrink(dip0), s.Padding(dip12, dip0), s.Dynamic(func() s.Attr {
				if wide() {
					return s.Of(s.Width(detailSidebarWidth), s.MaxHeight(bounds.Get().Height))
				}
				return s.Of(s.Width(s.Fill), s.MaxHeight(dip260))
			})).Children(func() {
				scrollView().Style(insetScrollStyle, s.MinHeight(dip0), s.Shrink(flexUnit)).Children(func() {
					v.detailSummary(d, wide)
				})
			})
			ui.Column().Style(detailPanel, s.Dynamic(func() s.Attr {
				height := bounds.Get().Height
				if wide() {
					return s.Of(flexible, s.Height(height))
				}
				return s.Of(s.Width(s.Fill), s.Height(max(height, dip320)), s.Shrink(dip0))
			})).Children(func() {
				description := func() string {
					if c := d.card(); c != nil {
						return renderEmoji(c.Metadata.Description)
					}
					return emptyString
				}
				if v.app != nil && v.app.Introductions != nil && d.repo != emptyString {
					v.introduction(d.tab, d.id, d.repo, d.source, description)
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
		ui.Column().Style(column, s.Gap(dip12)).Children(func() {
			ui.DynamicOn(d.version, func(r detailVersion) {
				line(func() {
					ui.Text(v.tr(keyDetailVersion)).Style(captionStyle)
					ui.Text(orDash(r.tag)).Style(headingStyle, flexible, s.Font(monospaceFont), s.TextAlign(s.End), s.SingleLine(true)).TooltipTruncated()
				})
				if r.tag == emptyString {
					return
				}
				if r.installer.Name != emptyString {
					ui.Column().Style(s.Width(s.Fill), s.Padding(dip10, dip12), s.Gap(dip4), s.Radius(dip10), hairline, s.BorderColor(detailEdge), s.Background(detailBase)).Children(func() {
						v.detailValue(keyDetailInstaller, size(r.installer.Size))
						ui.Text(r.installer.Name).Style(captionStyle, s.Font(monospaceFont), s.SingleLine(true)).TooltipTruncated()
					})
				}
				d.download(r.installer)
				ui.Button(func() string { return fmt.Sprintf(v.tr(keyDetailFiles)(), r.count) }).Style(detailAction, s.Width(s.Fill)).OnClick(func() { d.tab.Set(keyReleaseAssets) })
			})
		})
		ui.Box().Style(s.Background(detailEdge), s.Dynamic(func() s.Attr {
			if wide() {
				return s.Of(s.Width(s.Fill), s.Height(hairlineWidth))
			}
			return s.Of(s.Width(hairlineWidth), s.AlignSelf(s.Stretch))
		})).Style(s.Shrink(dip0))
		ui.Column().Style(column, s.Gap(dip6)).Children(func() {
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
		v.detailValue(keyLibraryDownloaded, last)
		if c.Metadata.Stars != nil || c.Metadata.Language != emptyString || d.repo != emptyString {
			detailDivider()
		}
		if c.Metadata.Stars != nil {
			v.detailValue(keyDetailStars, starCount(c.Metadata.Stars))
		}
		if c.Metadata.Language != emptyString {
			v.detailValue(keyDetailLanguage, c.Metadata.Language)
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

func detailDivider() {
	ui.Box().Style(s.Width(s.Fill), s.Height(hairlineWidth), s.Shrink(dip0), s.Background(detailEdge), s.Margin(dip4, dip0))
}

func (v *desktopShell) detailValue(key, value string) {
	ui.Row().Style(rowStyle, s.Shrink(dip0)).Children(func() {
		ui.Text(v.tr(key)).Style(captionStyle, s.Shrink(dip0))
		ui.Text(value).Style(labelStyle, s.FontSize(fontSize12), flexible, s.SingleLine(true), s.TextAlign(s.End)).TooltipTruncated()
	})
}

func (v *desktopShell) detailRepo(repo string) {
	ui.Button(emptyString).Label(v.tr(keyOpenRepo)).Style(quietButtonStyle, s.Padding(dip0), s.MinWidth(dip0), s.Shrink(flexUnit), s.Height(dip20), s.Overflow(s.Clip)).Disabled(repo == emptyString).Tooltip(repo).OnClick(func() { v.openPolicy(githubBaseURL + repo) }).Children(func() {
		ui.Text(repo).Style(s.Font(monospaceFont), s.FontSize(fontSize12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit))
	})
}
