package ui

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

func (v *desktopShell) downloadRelease(r github.Release, asset github.Asset) {
	v.download(v.releaseResource(r, asset), asset.Name)
}

func (v *desktopShell) releaseResource(r github.Release, asset github.Asset) downloader.Resource {
	if r.RepositoryID != unsetID {
		return app.ReleaseResource(r.RepositoryID, r, asset)
	}
	resource := app.ReleaseResource(firstIndex, r, asset)
	matched := false
	for _, card := range v.cards.Peek() {
		if card.Problem == keyIdentityChanged || !strings.EqualFold(card.Repo, r.Owner+pathSlash+r.Repo) {
			continue
		}
		if matched && resource.RepositoryID != card.RepositoryID {
			// A recycled name alone cannot disambiguate repository IDs.
			resource.RepositoryID = unsetID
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
	if v.querying.Peek() || (v.projects.choosing.Peek() != unsetID && v.input.Peek() == input) {
		return
	}
	v.projects.edit(input)
	v.input.Set(input)
	v.page.Set(pageRelease)
	switch app.ClassifySearch(input).Kind {
	case app.SearchKeyword:
		v.projects.submit(false)
	case app.SearchExact:
		v.query()
	}
}

var releaseAction = s.Of(s.Direction(s.Horizontal), s.Gap(dip6), s.Shrink(dip0), s.Padding(dip0, dip14), s.FontWeight(s.Medium))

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
	ui.Watch(v.input.Get, func(_, _ string) { showRecent.Set(false) })
	ui.Show(func() bool {
		return v.page.Get() == pageRelease && v.projects.detail.Get() == nil && v.projects.picker.Get() == nil
	}, func() {
		ui.Shortcut(ui.Cmd, ui.KeyK, v.projects.focusAndSelectAll)
	})
	ui.Column().Style(s.Width(s.Fill), s.Shrink(dip0)).Children(func() {
		ui.Row().Style(rowStyle, projectPanel, s.Height(dip48), s.Padding(dip0, dip8, dip0, dip16), s.Gap(dip4),
			s.When(v.projects.showSearchMotion, s.BorderColor(accentText.Alpha(ratio0p55)),
				s.Shadow(s.BoxShadow{Spread: dip2, Color: accentText.Alpha(ratio0p08)}))).Children(func() {
			ui.Icon(icons.Must(iconSearch)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(accentText))
			v.projects.field = ui.TextInput(v.input)
			v.projects.field.Placeholder(v.tr(keyPlaceholder)).OnTextKey(formKeys(func() { v.queryRelease(v.input.Peek()) }, v.projects.cancel)).Label(v.tr(keyPlaceholder)).Style(flexible, s.Height(dip34), s.FontSize(fontSize14), s.BorderWidth(float32(dip0)), s.Background(s.Transparent), s.Padding(dip0, dip4))
			v.projects.field.KeyShortcuts(ui.Cmd, ui.KeyK)
			ui.Show(func() bool { return v.input.Get() != emptyString }, func() { iconButton(iconClose, v.tr(keyReleaseClear), func() { v.input.Set(emptyString) }) })
			iconButton(iconTime, v.tr(keyReleaseRecent), func() { showRecent.Set(!showRecent.Peek()) }).Expanded(showRecent.Get).Disabled(func() bool { return len(v.recent.Get()) == emptyCount })
			iconButton(iconClipboard, v.tr(keyPaste), func() { v.input.Set(strings.TrimSpace(v.window.Clipboard().Text())) })
			ui.Box().Style(s.Width(hairlineWidth), s.Height(dip20), s.Margin(dip0, dip4), s.Background(separatorColor))
			// Reserve the same space for search, exact lookups and their spinner.
			actionStyle := s.Of(primaryStyle, releaseAction, s.Height(dip33), s.Radius(dip7), s.FontWeight(s.Semibold),
				s.Dynamic(func() s.Attr { return s.Width(projectActionWidth(v.language.Get())) }))
			submit := func() { v.queryRelease(v.input.Peek()) }
			disabled := func() bool {
				kind := app.ClassifySearch(v.input.Get()).Kind
				return v.querying.Get() || kind == app.SearchEmpty || kind == app.SearchInvalid || v.projects.loading.Get() != emptyCount || v.projects.choosing.Get() != unsetID
			}
			ui.Show(func() bool { return app.ClassifySearch(v.input.Get()).Kind == app.SearchExact }, func() {
				v.ioButton(v.tr(keyQuery), submit).Style(actionStyle).Disabled(disabled)
			}, func() {
				// Keyword searches own their cancellation and the 200 ms reveal timer.
				search := v.renderProgress(emptyString, v.tr(keyCatSearch), v.projects.showSearchMotion, nil, noDelay).
					Style(actionStyle).Disabled(disabled).OnClick(submit)
				ui.Watch(func() bool {
					return app.ClassifySearch(v.input.Get()).Kind == app.SearchEmpty || v.projects.loading.Get() == firstMenuPage && v.projects.phase.Get() == searchQuiet
				}, func(quiet, _ bool) { search.DimDisabled(!quiet) })
			})
		})
		disclosure(func() bool { return len(v.recent.Get()) > emptyCount && showRecent.Get() }, s.Padding(dip12, dip0, dip0), func() {
			ui.Row().Style(rowStyle, hairline, s.Radius(dip16), s.Background(panelColor), s.Padding(dip8, dip16)).Children(func() {
				ui.Text(v.tr(keyReleaseRecent)).Style(captionStyle, s.Shrink(dip0))
				horizontalScroll(ui.Row()).Style(flexible, s.Height(dip30), s.Align(s.Center), s.Gap(dip5)).Children(func() {
					ui.For(v.recent, func(repo string) string { return repo }, func(repo string) {
						v.ioButton(func() string { return repo }, func() {
							v.queryRelease(repo)
						}).Style(quietButtonStyle, s.Background(insetColor), s.FontSize(fontSize12), s.Height(dip26), s.Padding(dip0, dip9), s.Shrink(dip0), s.Dynamic(func() s.Attr {
							if r := v.release.Get(); strings.EqualFold(r.Owner+pathSlash+r.Repo, repo) {
								return s.TextColor(accentText)
							}
							return s.TextColor(s.Palette.TextMuted)
						})).Disabled(v.querying)
					})
				})
				ui.Show(func() bool {
					kind := app.ClassifySearch(v.input.Get()).Kind
					return v.layout.Get().width >= dip960 && (kind == app.SearchEmpty || kind == app.SearchExact && v.release.Get().Tag == emptyString)
				}, func() {
					ui.Text(func() string {
						return fmt.Sprintf(v.tr(keyReleasePolicy)(), v.downloadPath())
					}).Style(captionStyle, s.Shrink(dip0))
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
	if original == emptyString {
		return true
	}
	a, err := github.Parse(original)
	if err != nil {
		return false
	}
	b, err := github.Parse(v.input.Get())
	return err == nil && b.AssetURL == emptyString && strings.EqualFold(a.Owner, b.Owner) && strings.EqualFold(a.Repo, b.Repo) && a.Tag == b.Tag
}

func (v *desktopShell) releaseContent() {
	ui.Show(func() bool { return v.release.Get().Tag == emptyString }, func() {
		ui.Column().Style(projectPanel, pageFill).Children(v.projects.startPanel)
	}, func() {
		ui.Row().Style(panelStyle, blueFill, s.Padding(dip12, dip20), s.Align(s.Center), s.Gap(dip10), s.Shrink(dip0)).Children(func() {
			ui.Box().Style(s.Width(dip36), s.Height(dip36), s.Radius(dip18), s.Background(s.Hex(accentBlueHex)), s.Padding(dip9)).Children(func() {
				ui.Icon(icons.Must(iconBox3)).Style(s.Width(dip18), s.Height(dip18), s.TextColor(white))
			})
			ui.Column().Style(s.MinWidth(dip0), s.Shrink(flexUnit), s.MaxWidth(dip520), s.Gap(dip3)).Children(func() {
				ui.Row().Style(s.Gap(dip6), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						r := v.release.Get()
						if r.Repo == emptyString {
							return r.Tag
						}
						return r.Owner + spacedSlash + r.Repo
					}).Style(s.FontSize(fontSize17), s.FontWeight(s.Semibold), s.TextColor(white), s.Shrink(flexUnit), s.MinWidth(dip0), s.SingleLine(true)).TooltipTruncated()
					ui.Show(func() bool {
						return !v.release.Get().Draft && v.release.Get().Provider == sourceOfficialAPI && v.layout.Get().width > dip870
					}, func() {
						ui.Text(func() string { return v.releaseKind(v.release.Get()) }).Style(badgeStyle(s.Hex(hex005236), s.Hex(hexD7F6E6)))
					})
				})
				ui.Row().Style(s.Gap(dip8), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return !v.release.Get().PublishedAt.IsZero() }, func() {
						ui.Text(func() string {
							return v.tr(keyReleaseDate)() + singleSpace + v.release.Get().PublishedAt.Local().Format(dateLayout)
						}).Style(captionStyle, s.TextColor(white), s.SingleLine(true))
					})
					ui.Text(func() string { return v.releaseSource(v.release.Get()) }).Style(captionStyle, s.TextColor(white), s.Shrink(flexUnit), s.MinWidth(dip0), s.SingleLine(true)).TooltipTruncated()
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
		ui.Column().Style(panelStyle, pageFill, s.Padding(dip16, dip10, dip12, dip20), s.Gap(dip8)).Children(func() {
			ui.Column().Hidden(func() bool { return !v.resultMatchesInput() }).Style(pageFill, s.Gap(dip8)).Children(func() { v.releaseAssets(v.release.Get, nil, v.subscriptionFromAsset()) })
			ui.Show(func() bool { return !v.resultMatchesInput() }, func() {
				ui.Button(func() string {
					r := v.release.Get()
					return fmt.Sprintf(v.tr(keyPreviousRelease)(), r.Owner+pathSlash+r.Repo)
				}).Style(controlStyle, s.AlignSelf(s.Center)).OnClick(func() { v.input.Set(v.resultInput.Peek()) })
			})
		})
	})
}

const markdownReferenceEnd = "]"

// A nested view can only parse a standalone block. Leave tables relying
// on list/quote prefixes or external definitions in the parent document.
func standaloneNotesBlock(d *parser.Document, i int) bool {
	b := d.Block(i)
	if (b.Kind != parser.Table && b.Kind != parser.MathBlock) || d.Block(b.Parent).Kind != parser.Root {
		return false
	}
	for row := range d.Children(i) {
		for cell := range d.Children(row) {
			for _, in := range d.Inlines(cell) {
				if in.Kind == parser.FootnoteRef || (in.Kind == parser.Link || in.Kind == parser.Image) && strings.HasSuffix(d.Source()[in.Start:in.End], markdownReferenceEnd) {
					return false
				}
			}
		}
	}
	return true
}

func (v *desktopShell) markdownNotes(body func() string) {
	notes := ui.NewMemo(func() string { return renderEmoji(body()) })
	openLink := func(raw string) bool {
		if u, err := url.Parse(raw); err == nil && u.Scheme == httpsScheme && u.Hostname() != emptyString && u.User == nil {
			v.openPolicy(u.String())
		}
		// Suppress MyGo's default opener even for a rejected URL.
		return true
	}
	markdown.View(notes.Get, &markdown.Options{WrapCode: true, PreserveLineBreaks: true, CodeBlock: v.notesCode,
		OnLink: openLink,
		Block: func(d *parser.Document, i int) bool {
			block := d.Block(i)
			if standaloneNotesBlock(d, i) {
				// Give the native table its intrinsic width so the outer
				// viewport owns horizontal scrolling even for tall tables.
				horizontalScroll(ui.Column()).Style(s.Align(s.Start)).Children(func() {
					markdown.View(d.Source()[block.Start:block.End], &markdown.Options{
						ShareSelection: true, OnLink: openLink,
					}).Style(s.NoShrink(true))
				})
				return true
			}
			// Release authors often separate translations with invisible HTML comments.
			if block.Kind != parser.HTMLBlock {
				return false
			}
			raw := strings.TrimSpace(d.Lines(i))
			return strings.HasPrefix(raw, commentStart) && strings.HasSuffix(raw, commentEnd)
		}}).Style(s.Width(s.Fill), bodyStyle)
}

func (v *desktopShell) notesCode(block *markdown.CodeBlockView) {
	ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(dip12), s.Background(insetColor)).Children(func() {
		ui.Row().Style(rowStyle, s.Padding(dip6, dip8, dip0, dip12)).Children(func() {
			ui.Text(block.Language).Style(captionStyle, flexible, s.SingleLine(true)).Unselectable()
			v.feedbackButton(v.tr(keyReleaseCopyCode), func(done func(string)) {
				v.window.WriteClipboard(block.Code())
				done(keyCopied)
			}).Style(quietButtonStyle, s.Height(dip26), s.Padding(dip0, dip10), s.FontSize(fontSize12), s.TextColor(accentText)).Disabled(block.Open)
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
			ui.Text(v.tr(keyReleaseNotes)).Style(s.Grow(flexUnit), dialogTitleStyle)
			iconButton(iconClose, v.tr(keyReleaseClose), func() { open.Set(false) })
		})
		scrollView().Style(v.readingBody(dip84)).Children(func() {
			v.markdownNotes(func() string { return v.release.Get().Body })
		})
	})
}

func (v *desktopShell) releasePicker() {
	trigger := ui.Button(emptyString).Label(v.tr(keyReleaseVersions)).Style(quietButtonStyle, s.Height(dip32), s.Background(s.Hex(hex00379499)), s.TextColor(white), s.Hover(s.Background(accentFill)), s.Pressed(s.Background(s.Hex(hex003794))), hairline, s.MinWidth(dip90), s.MaxWidth(dip230), s.Shrink(flexUnit), s.Padding(dip0, dip14), s.Gap(dip8), s.Dynamic(func() s.Attr {
		if v.layout.Get().width < dip960 {
			return s.Width(dip136)
		}
		return s.Width(dip214)
	}))
	trigger.Children(func() {
		ui.Text(func() string {
			return v.release.Get().Tag
		}).Style(versionStyle, s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
		space()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(white))
	})
	v.releaseMenu(trigger, v.release.Get, nil, func() bool {
		return !v.resultMatchesInput() || v.querying.Get() || v.projects.choosing.Get() != unsetID || releaseURL(v.release.Get()) == emptyString
	}, func(item github.Release) {
		v.queryRelease(releaseURL(item))
	}, func(err error) { v.report(err) })
}

const (
	firstMenuPage    = 1
	menuPageStep     = 1
	eventReleaseList = "release_list"
)

func (v *desktopShell) releaseMenu(trigger ui.Element, current func() github.Release, choice *app.SearchSelection, disabled func() bool, choose func(github.Release), failed func(error), placement ...ui.Placement) {
	open := ui.NewSignal(false)
	trigger.Disabled(func() bool { return v.app == nil || disabled() }).OnClick(func() { open.Set(!open.Peek()) })
	// Loading the menu itself may update the tracked tag for this repository.
	ui.Watch(func() string {
		r := current()
		return v.page.Get() + singleSpace + r.Owner + pathSlash + r.Repo
	}, func(_, _ string) { open.Set(false) })
	ui.Popover(trigger, open, func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.Width(dip300))
		r := current()
		page := ui.NewSignal(firstMenuPage)
		shown := ui.NewSignalFunc(github.ReleaseListPage{Size: github.ReleasesPageSize}, nil)
		loading := ui.NewSignal(true)
		items := ui.NewSignalFunc([]github.Release{}, nil)
		ui.Watch(page.Get, func(n, _ int) {
			size := shown.Peek().Size
			ctx, cancel := context.WithCancel(v.ctx)
			ui.OnCleanup(cancel)
			loading.Set(true)
			v.work(func() {
				var list github.ReleaseListPage
				var err error
				if choice != nil {
					list, err = choice.Menu(ctx, n, size)
				} else {
					list, err = v.app.MenuReleases(ctx, r.Owner, r.Repo, r.RepositoryID, n, size)
				}
				if err != nil && ctx.Err() == nil {
					v.app.RecordEvent(eventReleaseList, err)
				}
				v.post(func() {
					if ctx.Err() != nil || choice != nil && v.projects.detail.Peek() != choice {
						return
					}
					if err != nil {
						open.Set(false)
						failed(err)
						return
					}
					if choice != nil && list.ConfirmedEmpty {
						open.Set(false)
						v.projects.detail.Set(nil)
						v.projects.noRelease()
						return
					}
					shown.Set(list)
					items.Set(list.Items)
					loading.Set(false)
				})
			})
		})
		ui.Show(loading, func() {
			line(func() {
				ui.Spinner().Label(v.tr(keyWaitingIo))
				ui.Text(v.tr(keyWorking)).Style(captionStyle, s.Padding(dip12))
			})
		}, func() {
			ui.Show(func() bool { return len(items.Get()) == emptyCount }, func() { ui.Text(v.tr(keyReleaseNoVersions)).Style(captionStyle, s.Padding(dip12)) }, func() {
				count := len(items.Peek())
				scroll := menuScroll(ui.ScrollView()).Style(s.Width(s.Fill), s.Height(float32(min(count, visibleReleaseRows)*dip34)))
				scroll.Children(func() {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.For(items, func(item github.Release) string { return item.Tag }, func(item github.Release) {
							selected := func() bool { return item.Tag == current().Tag }
							ui.Button(emptyString).Label(item.Tag).AccessSelected(selected).
								Style(menuItemStyle, s.Width(s.Fill), s.Height(dip34), s.Background(s.Transparent), s.BorderWidth(dip0), s.Hover(menuHighlight)).
								Disabled(func() bool { return disabled() || releaseURL(item) == emptyString }).OnClick(func() {
								open.Set(false)
								if !selected() {
									choose(item)
								}
							}).Children(func() {
								ui.Text(item.Tag).Style(versionStyle, s.MinWidth(dip0), s.Grow(flexUnit)).TooltipTruncated()
								if assetmatch.IsPreview(item) {
									ui.Text(v.tr(keyReleasePreview)).Style(captionStyle, s.Shrink(dip0))
								}
								ui.Show(selected, menuCheck)
							})
						})
					})
				})
			})
			ui.Show(func() bool { return shown.Get().Number > firstMenuPage || shown.Get().More }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Button(v.tr(keyReleasePrevious)).Style(controlStyle).Disabled(func() bool { return shown.Get().Number == firstMenuPage }).OnClick(func() { page.Set(shown.Peek().Number - menuPageStep) })
					ui.Text(func() string { return fmt.Sprint(shown.Get().Number) }).Style(captionStyle)
					ui.Button(v.tr(keyReleaseNext)).Style(controlStyle).Disabled(func() bool { return !shown.Get().More || shown.Get().Number >= github.MaxPickerPage }).OnClick(func() { page.Set(shown.Peek().Number + menuPageStep) })
				})
			})
		})
	}, placement...)
}

const (
	visibleReleaseRows = 7
)
