package ui

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

func (v *desktopShell) downloadRelease(r github.Release, asset github.Asset) {
	v.download(v.releaseResource(r, asset), asset.Name)
}

func (v *desktopShell) releaseResource(r github.Release, asset github.Asset) downloader.Resource {
	resource := downloader.Resource{
		URL: asset.URL, Size: asset.Size, SHA256: asset.SHA256(), AssetID: asset.ID,
		UpdatedAt: asset.UpdatedAt, DigestSource: r.Provider, Owner: r.Owner, Repo: r.Repo,
		Tag: r.Tag, ReleaseID: r.ID, Prerelease: r.Prerelease,
	}
	matched := false
	for _, card := range v.cards.Peek() {
		if card.Problem == keyIdentityChanged || !strings.EqualFold(card.Repo, r.Owner+pathSlash+r.Repo) {
			continue
		}
		if matched && resource.RepositoryID != card.RepositoryID {
			// A recycled name alone cannot disambiguate repository IDs.
			resource.RepositoryID = 0
			break
		}
		matched = true
		resource.RepositoryID = card.RepositoryID
	}
	return resource
}

// Use the repository and tag selected by the user, never an arbitrary URL
// supplied by the release body or by the html_url field.
func releaseURL(r github.Release) string {
	if r.Tag == emptyString || strings.ContainsAny(r.Tag, invalidPathChars) {
		return emptyString
	}
	for _, p := range strings.Split(r.Tag, pathSlash) {
		if p == emptyString || p == dot || p == parentDir {
			return emptyString
		}
	}
	link := githubBaseURL + r.Owner + pathSlash + r.Repo + releaseTagPath + url.PathEscape(r.Tag)
	q, err := github.Parse(link)
	if err != nil || q.Owner != r.Owner || q.Repo != r.Repo || q.Tag != r.Tag {
		return emptyString
	}
	return link
}

func (v *desktopShell) beginQuery() bool {
	if v.querying.Peek() {
		return false
	}
	// Only Enter and the version picker need a header message. Buttons
	// already show their own progress while their work is pending.
	v.queryNotice.Set(v.actionPending == nil)
	v.querying.Set(true)
	return true
}

func (v *desktopShell) queryRelease(input string) {
	if v.querying.Peek() {
		return
	}
	v.input.Set(input)
	v.page.Set(pageRelease)
	v.query()
}

var releaseAction = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Shrink(0), s.Padding(0, 14), s.FontWeight(s.Medium))

func (v *desktopShell) releaseKind(r github.Release) string {
	if r.Provider != sourceOfficialAPI {
		return v.tr(keyTaskVersion)()
	}
	if assetmatch.IsPreview(r) {
		return v.tr(keyReleasePreview)()
	}
	return v.tr(keyReleaseStable)()
}

func (v *desktopShell) releaseSource(r github.Release) string {
	key := sourceOfficial
	switch r.Provider {
	case sourceOfficialWeb:
		key = keyOfficialWeb
	case sourceOfficialAPI:
		key = keyReleaseApi
	}
	label := v.tr(key)()
	if r.Cached {
		label += spacedSlash + v.tr(keyCached)()
		if !r.FetchedAt.IsZero() {
			label += spacedSlash + r.FetchedAt.Local().Format(monthTimeLayout)
		}
	}
	return label
}

func (v *desktopShell) composer() {
	showRecent := ui.NewSignal(false)
	hasResult := func() bool { return v.release.Get().Tag != emptyString }
	ui.Column().Style(panelStyle, s.Padding(16), s.Gap(8), s.Shrink(0)).Children(func() {
		line(func() {
			ui.Row().Style(flexible, recessed, s.Height(38), s.Radius(11), s.Padding(0, 10, 0, 16), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Icon(icons.Must(iconSearch)).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(v.input).Placeholder(v.tr(keyPlaceholder)).OnTextKey(formKeys(func() { v.queryRelease(v.input.Peek()) }, nil)).Style(flexible, s.Height(34), bodyStyle, s.BorderWidth(float32(0)), s.Background(s.Transparent), s.Padding(0, 4))
				ui.Show(func() bool { return hasResult() && len(v.recent.Get()) > 0 }, func() {
					iconButton(iconTime, v.tr(keyReleaseRecent), func() { showRecent.Set(!showRecent.Peek()) }).Expanded(showRecent.Get)
				})
				iconButton(iconClipboard, v.tr(keyPaste), func() { v.input.Set(strings.TrimSpace(v.window.Clipboard().Text())) })
				ui.Show(func() bool { return v.input.Get() != emptyString }, func() { iconButton(iconClose, v.tr(keyReleaseClear), func() { v.input.Set(emptyString) }) })
			})
			v.ioAction(iconSearch, v.tr(keyQuery), func() { v.queryRelease(v.input.Peek()) }).Style(primaryStyle, releaseAction, s.Height(38), s.Radius(11), s.Padding(0, 22)).Disabled(v.querying)
		})
		disclosure(func() bool { return len(v.recent.Get()) > 0 && (!hasResult() || showRecent.Get()) }, s.Gap(0), func() {
			line(func() {
				ui.Text(v.tr(keyReleaseRecent)).Style(captionStyle, s.Shrink(0))
				ui.Row().Style(flexible, s.Height(30), s.Align(s.Center), s.Gap(5), s.Overflow(s.ScrollX)).Children(func() {
					ui.For(v.recent, func(repo string) string { return repo }, func(repo string) {
						v.ioButton(func() string { return repo }, func() { v.queryRelease(repo) }).Style(quietButtonStyle, s.Background(insetColor), s.FontSize(12), s.Height(26), s.Padding(0, 9), s.Shrink(0), s.Dynamic(func() s.Attr {
							if r := v.release.Get(); strings.EqualFold(r.Owner+pathSlash+r.Repo, repo) {
								return s.TextColor(accentText)
							}
							return s.TextColor(s.Palette.TextMuted)
						})).Disabled(v.querying)
					})
				})
				ui.Show(func() bool { return !hasResult() && v.layout.Get().width >= 960 }, func() {
					ui.Text(func() string {
						return fmt.Sprintf(v.tr(keyReleasePolicy)(), v.downloadPath())
					}).Style(captionStyle, s.Shrink(0))
				})
			})
		})
	})
}

func (v *desktopShell) publishRelease(input string, r github.Release) {
	v.resultInput.Set(input)
	v.release.Set(r)
}
func (v *desktopShell) resultMatchesInput() bool {
	original := v.resultInput.Get()
	if original == "" {
		return true
	}
	a, err := github.Parse(original)
	if err != nil {
		return false
	}
	b, err := github.Parse(v.input.Get())
	return err == nil && b.AssetURL == "" && strings.EqualFold(a.Owner, b.Owner) && strings.EqualFold(a.Repo, b.Repo) && a.Tag == b.Tag
}

func (v *desktopShell) releaseContent() {
	ui.Show(func() bool { return v.release.Get().Tag == emptyString }, func() { emptyState(iconSearch, v.tr(keyQueryEmpty)) }, func() {
		ui.Row().Style(panelStyle, blueFill, s.Padding(12, 20), s.Align(s.Center), s.Gap(10), s.Shrink(0)).Children(func() {
			ui.Box().Style(s.Width(36), s.Height(36), s.Radius(18), s.Background(s.Hex(accentBlueHex)), s.Padding(9)).Children(func() {
				ui.Icon(icons.Must(iconBox3)).Style(s.Width(18), s.Height(18), s.TextColor(white))
			})
			ui.Column().Style(s.MinWidth(0), s.Shrink(1), s.MaxWidth(520), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						r := v.release.Get()
						if r.Repo == emptyString {
							return r.Tag
						}
						return r.Owner + spacedSlash + r.Repo
					}).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(white), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					ui.Show(func() bool {
						return !v.release.Get().Draft && v.release.Get().Provider == sourceOfficialAPI && v.layout.Get().width > 870
					}, func() {
						ui.Text(func() string { return v.releaseKind(v.release.Get()) }).Style(badgeStyle(s.Hex(hex005236), s.Hex(hexD7F6E6)))
					})
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return !v.release.Get().PublishedAt.IsZero() }, func() {
						ui.Text(func() string {
							return v.tr(keyReleaseDate)() + singleSpace + v.release.Get().PublishedAt.Local().Format(dateLayout)
						}).Style(captionStyle, s.TextColor(white), s.SingleLine(true))
					})
					ui.Text(func() string { return v.releaseSource(v.release.Get()) }).Style(captionStyle, s.TextColor(white), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				})
			})
			v.releasePicker()
			space()
			v.releaseNotes()
			ui.Show(func() bool { return releaseURL(v.release.Get()) != emptyString }, func() {
				v.ioAction(iconExternalLink, v.tr(keyReleaseGithub), func() {
					if link := releaseURL(v.release.Peek()); link != emptyString {
						v.openPolicy(link)
					}
				}).Style(whiteButton, releaseAction)
			})
		})
		ui.Column().Style(panelStyle, pageFill, s.Padding(16, 10, 12, 20), s.Gap(8)).Children(func() {
			ui.Column().Hidden(func() bool { return !v.resultMatchesInput() }).Style(pageFill, s.Gap(8)).Children(func() { v.releaseAssets(v.release.Get, nil) })
			ui.Show(func() bool { return !v.resultMatchesInput() }, func() {
				ui.Button(func() string {
					r := v.release.Get()
					return fmt.Sprintf(v.tr(keyPreviousRelease)(), r.Owner+pathSlash+r.Repo)
				}).Style(controlStyle, s.AlignSelf(s.Center)).OnClick(func() { v.input.Set(v.resultInput.Peek()) })
			})
		})
	})
}

func (v *desktopShell) markdownNotes(body func() string) {
	markdown.View(body, &markdown.Options{WrapCode: true, PreserveLineBreaks: true, CodeBlock: v.notesCode,
		Block: func(d *parser.Document, i int) bool {
			// Release authors often separate translations with invisible HTML comments.
			if d.Block(i).Kind != parser.HTMLBlock {
				return false
			}
			raw := strings.TrimSpace(d.Lines(i))
			return strings.HasPrefix(raw, commentStart) && strings.HasSuffix(raw, commentEnd)
		},
		OnLink: func(raw string) {
			if u, err := url.Parse(raw); err == nil && u.Scheme == httpsScheme && u.Hostname() != emptyString && u.User == nil {
				v.openPolicy(u.String())
			}
		}}).Style(s.Width(s.Fill), bodyStyle)
}

func (v *desktopShell) notesCode(block *markdown.CodeBlockView) {
	ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(12), s.Background(insetColor)).Children(func() {
		ui.Row().Style(rowStyle, s.Padding(6, 8, 0, 12)).Children(func() {
			ui.Text(block.Language).Style(captionStyle, flexible, s.SingleLine(true)).Unselectable()
			v.feedbackButton(v.tr(keyReleaseCopyCode), func(done func(string)) {
				v.window.WriteClipboard(block.Code())
				done(keyCopied)
			}).Style(quietButtonStyle, s.Height(26), s.Padding(0, 10), s.FontSize(12), s.TextColor(accentText)).Disabled(block.Open)
		})
		block.Body()
	})
}

func (v *desktopShell) releaseNotes() {
	open := ui.NewSignal(false)
	ui.Show(func() bool { return strings.TrimSpace(v.release.Get().Body) != emptyString }, func() {
		v.ioAction(iconFileText, v.tr(keyReleaseNotes), func() { open.Set(true) }).Style(primaryStyle, releaseAction, hairline)
	})
	ui.Dialog(open, func(panel ui.Element) {
		panel.Style(v.readingDialog(detailMotion))
		line(func() {
			ui.Text(v.tr(keyReleaseNotes)).Style(s.Grow(1), dialogTitleStyle)
			iconButton(iconClose, v.tr(keyReleaseClose), func() { open.Set(false) })
		})
		ui.ScrollView().Style(v.readingBody(84)).Children(func() {
			v.markdownNotes(func() string { return v.release.Get().Body })
		})
	})
}

func (v *desktopShell) releasePicker() {
	trigger := ui.Button(emptyString).Label(v.tr(keyReleaseVersions)).Style(quietButtonStyle, s.Height(32), s.Background(s.Hex(hex00379499)), s.TextColor(white), s.Hover(s.Background(accentFill)), s.Pressed(s.Background(s.Hex(hex003794))), hairline, s.MinWidth(90), s.MaxWidth(230), s.Shrink(1), s.Padding(0, 14), s.Gap(8), s.Dynamic(func() s.Attr {
		if v.layout.Get().width < 960 {
			return s.Width(136)
		}
		return s.Width(214)
	}))
	trigger.Children(func() {
		ui.Text(func() string {
			return v.release.Get().Tag
		}).Style(versionStyle, s.MinWidth(0), s.Shrink(1)).TooltipTruncated()
		space()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(16), s.Height(16), s.TextColor(white))
	})
	v.releaseMenu(trigger, v.release.Get, func() bool {
		return !v.resultMatchesInput() || v.querying.Get() || releaseURL(v.release.Get()) == emptyString
	}, func(item github.Release) { v.queryRelease(releaseURL(item)) })
}

func (v *desktopShell) releaseMenu(trigger ui.Element, current func() github.Release, disabled func() bool, choose func(github.Release), placement ...ui.Placement) {
	open := ui.NewSignal(false)
	trigger.Disabled(func() bool { return v.app == nil || disabled() }).OnClick(func() { open.Set(!open.Peek()) })
	ui.Watch(func() string { return v.page.Get() + singleSpace + releaseURL(current()) }, func(_, _ string) { open.Set(false) })
	ui.Popover(trigger, open, func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.Width(300))
		r := current()
		page := ui.NewSignal(1)
		loading := ui.NewSignal(true)
		items := ui.NewSignalFunc([]github.Release{}, nil)
		ui.Watch(page.Get, func(n, _ int) {
			ctx, cancel := context.WithCancel(v.ctx)
			ui.OnCleanup(cancel)
			loading.Set(true)
			v.work(func() {
				list, err := v.app.GitHub.ListReleases(ctx, r.Owner, r.Repo, n)
				v.post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						open.Set(false)
						v.report(err)
						return
					}
					// Reorder only this response page, keeping the selected version visible.
					order := func(item github.Release) int {
						if item.Tag == r.Tag {
							return 0
						}
						if assetmatch.IsPreview(item) {
							return 2
						}
						return 1
					}
					slices.SortStableFunc(list, func(a, b github.Release) int { return order(a) - order(b) })
					items.Set(list)
					loading.Set(false)
				})
			})
		})
		ui.Show(loading, func() {
			line(func() {
				ui.Spinner().Label(v.tr(keyWaitingIo))
				ui.Text(v.tr(keyWorking)).Style(captionStyle, s.Padding(12))
			})
		}, func() {
			ui.Show(func() bool { return len(items.Get()) == 0 }, func() { ui.Text(v.tr(keyReleaseNoVersions)).Style(captionStyle, s.Padding(12)) }, func() {
				count := len(items.Peek())
				scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(float32(min(count, 7)*34)))
				if count > 7 {
					scroll.Style(s.Padding(0, 12, 0, 0))
				}
				scroll.Children(func() {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.For(items, func(item github.Release) string { return item.Tag }, func(item github.Release) {
							current := item.Tag == r.Tag
							ui.Button(emptyString).Label(item.Tag).AccessSelected(func() bool { return current }).
								Style(menuItemStyle, s.Width(s.Fill), s.Height(34), s.Background(s.Transparent), s.BorderWidth(0), s.Hover(menuHighlight)).
								Disabled(func() bool { return disabled() || releaseURL(item) == emptyString }).OnClick(func() {
								open.Set(false)
								if item.Tag != r.Tag {
									choose(item)
								}
							}).Children(func() {
								ui.Text(item.Tag).Style(versionStyle, s.MinWidth(0), s.Grow(1)).TooltipTruncated()
								if assetmatch.IsPreview(item) {
									ui.Text(v.tr(keyReleasePreview)).Style(captionStyle, s.Shrink(0))
								}
								if current {
									menuCheck()
								}
							})
						})
					})
				})
			})
			ui.Show(func() bool { return page.Get() > 1 || len(items.Get()) == github.ReleasesPageSize }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Button(v.tr(keyReleasePrevious)).Style(controlStyle).Disabled(func() bool { return page.Get() == 1 }).OnClick(func() { page.Set(page.Peek() - 1) })
					ui.Text(func() string { return fmt.Sprint(page.Get()) }).Style(captionStyle)
					ui.Button(v.tr(keyReleaseNext)).Style(controlStyle).Disabled(func() bool { return len(items.Get()) < github.ReleasesPageSize || page.Get() >= 100 }).OnClick(func() { page.Set(page.Peek() + 1) })
				})
			})
		})
	}, placement...)
}
