package ui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

func (d *starDialog) render(panel ui.Element) {
	v := d.v
	motion := s.Of()
	if !v.window.Preferences().ReduceMotion {
		motion = detailMotion
	}
	panel.Style(v.readingDialog(motion), s.Height(func() float32 { return readingHeight(v.viewport.Get()) }))
	line(func() {
		ui.Icon(icons.Must(iconStar)).Style(s.Width(dip20), s.Height(dip20), s.TextColor(accentText))
		ui.Text(v.tr(keyStarsImport)).Style(dialogTitleStyle)
		ui.Text(atSign+d.source).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
		d.languagePicker()
		selectKey(v, d.order, []string{starsRecent, starsDescending, starsAscending}, keySortOrder)
	})
	d.previewForm()
}

func (v *desktopShell) starSourceForm(page string) {
	a := &v.account
	ui.DynamicOn(a.source.Get, func(d *starDialog) {
		if d == nil || d.origin != page {
			return
		}
		dismiss := func() {
			if a.source.Peek() == d {
				a.draft = d.user.Peek()
				a.source.Set(nil)
			}
		}
		ui.Shortcut(noModifiers, ui.KeyEscape, func() {
			dismiss()
			d.restoreFocus()
		})
		motion := s.Of()
		if !v.window.Preferences().ReduceMotion {
			motion = addFormMotion
		}
		ui.Row().Style(rowStyle, s.Height(dip36), motion).OnPressOutside(dismiss).Children(func() {
			ui.Show(d.mine.Get, func() {
				ui.Row().Style(flexible, s.Justify(s.End)).Children(func() {
					ui.Text(func() string { return atSign + a.state.Get().Login }).
						Style(captionStyle, s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
				})
			}, func() {
				ui.TextInput(d.user).Placeholder(v.tr(keyStarsUsername)).OnTextKey(formKeys(d.start, nil)).
					OnChange(func() { d.message.Set(emptyString) }).Label(v.tr(keyStarsUsername)).
					Style(flexible, s.Height(dip36), bodyStyle).AutoFocus()
				ui.Show(func() bool { return d.message.Get() == keyStarsInvalid }, func() {
					ui.Text(v.tr(keyStarsInvalid)).Style(s.Position(s.Absolute), s.Top(dip38), s.Left(dip0), s.Width(s.Fill),
						s.Height(dip18), captionStyle, s.SingleLine(true), s.TextColor(s.Palette.Danger)).TooltipTruncated()
				})
			})
			ui.Show(func() bool { return a.state.Get().Active }, func() {
				ui.Checkbox(d.mine, emptyString).Label(v.tr(keyStarsMine)).Style(s.Shrink(dip0), s.Gap(dip6)).Children(func() {
					ui.Text(v.tr(keyStarsMine)).Style(labelStyle)
				})
			})
			ui.Show(func() bool { return !a.state.Get().Active && a.state.Get().Status != auth.Unconfigured }, func() {
				ui.Button(v.tr(keyAccountConnect)).Style(quietButtonStyle, labelStyle, s.Shrink(dip0), s.TextColor(accentText)).OnClick(func() {
					dismiss()
					v.openSettings(accountTab)
					if a.state.Peek().PendingLogin == emptyString {
						v.connectGitHub()
					}
				})
			})
			preview := ui.Button(v.tr(keyStarsPreview)).Style(primaryStyle, s.Height(dip36), s.Radius(dip10), s.Shrink(dip0)).
				Disabled(func() bool { return !d.mine.Get() && strings.TrimSpace(d.user.Get()) == emptyString }).OnClick(d.start)
			if d.mine.Peek() {
				preview.AutoFocus()
			}
			ui.Button(v.tr(keyCancel)).Style(controlStyle, s.Height(dip36), s.Radius(dip10), s.Shrink(dip0)).OnClick(d.close)
		})
	})
}

func (d *starDialog) languagePicker() {
	v := d.v
	open := ui.NewSignal(false)
	name := func(lang string) string {
		if lang == emptyString {
			return v.tr(keyStarsNoLanguage)()
		}
		return lang
	}
	label := func() string {
		switch n := d.languages.Len(); n {
		case emptyCount:
			return v.tr(keyStarsLanguages)()
		case singleItem:
			return name(d.languages.PeekKeys()[firstIndex])
		default:
			return fmt.Sprintf(v.tr(keyStarsLanguagesCount)(), n)
		}
	}
	trigger := ui.Button(emptyString).Label(v.tr(keyStarsLanguages)).Style(controlStyle, hairline, s.Background(panelColor), s.Height(dip36), s.Radius(dip10), s.Width(dip144), s.Padding(dip0, dip12), s.Gap(dip8)).
		Disabled(func() bool { return len(d.rows.Get()) == emptyCount || d.saving.Get() }).
		OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		ui.Text(label).Style(flexible, s.FontSize(fontSize12), s.SingleLine(true)).TooltipTruncated()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(s.Palette.TextMuted))
	})
	ui.Popover(trigger, open, func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.Width(dip260), s.Gap(dip4))
		counts := ui.NewMemoFunc(func() map[string]int {
			result := make(map[string]int)
			for _, r := range d.rows.Get() {
				result[r.Language]++
			}
			return result
		}, nil)
		languages := func() []string {
			totals := counts.Get()
			keys := make([]string, emptyCount, len(totals))
			for lang := range totals {
				if lang != emptyString {
					keys = append(keys, lang)
				}
			}
			slices.SortFunc(keys, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
			if totals[emptyString] > emptyCount {
				keys = append(keys, emptyString)
			}
			return keys
		}
		menuScroll(ui.ScrollView()).Style(s.Width(s.Fill), s.Height(func() float32 { return min(dip272, dip34*float32(len(counts.Get()))) })).Children(func() {
			ui.For(languages, func(lang string) string { return lang }, func(lang string) {
				selected := func() bool { return d.languages.Has(lang) }
				checked := ui.NewSignal(selected())
				ui.Watch(selected, func(on, _ bool) { checked.Set(on) })
				ui.Checkbox(checked, emptyString).Label(func() string { return name(lang) }).
					OnChange(func() { d.languages.Set(lang, checked.Peek()) }).
					Style(menuItemStyle, s.Width(s.Fill), s.Height(dip34), s.Padding(dip0, dip16, dip0, dip10), s.Hover(menuHighlight)).Children(func() {
					ui.Text(func() string { return name(lang) }).Style(flexible, s.SingleLine(true)).TooltipTruncated()
					ui.Text(func() string { return fmt.Sprint(counts.Get()[lang]) }).Style(captionStyle)
				})
			})
		})
		preferenceDivider()
		ui.Row().Style(rowStyle, s.Padding(dip4)).Children(func() {
			ui.Button(v.tr(keyStarsLanguagesReset)).Style(quietButtonStyle, labelStyle, s.Padding(dip6, dip8)).Disabled(func() bool { return d.languages.Len() == emptyCount }).OnClick(func() { d.languages.Clear() })
			space()
			ui.Button(v.tr(keyStarsPickMatches)).Style(primaryStyle).Disabled(func() bool { return d.languages.Len() == emptyCount || d.saving.Get() }).OnClick(func() {
				d.selectRows(d.filtered())
				open.Set(false)
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip5})
}

func (d *starDialog) previewForm() {
	v := d.v
	visible := ui.NewMemoFunc(d.filtered, nil)
	line(func() {
		ui.TextInput(d.query).Placeholder(v.tr(keyStarsSearch)).Label(v.tr(keyStarsSearch)).Style(flexible, bodyStyle, s.Height(dip36)).AutoFocus()
		v.categories.menuButton(func() string { return v.tr(d.filter.Get())() }, ui.NewSignal(false), func(m *ui.MenuParts) {
			for _, item := range []struct{ key, icon string }{
				{keyAll, iconApps2}, {keyStarsNew, iconFolderAdd}, {keyStarsArchived, iconBox3}, {keyStarsFork, iconGitBranch},
			} {
				menuAction(m, v.tr(item.key)(), item.icon).OnClick(func() { d.filter.Set(item.key) })
			}
		}).Style(s.Width(dip130))
		ui.Text(v.tr(keyAppCategory)).Style(labelStyle)
		v.categories.picker(d.category.Get, d.category.Set, dip180, d.saving.Get, d.edit)
	})
	line(func() {
		ui.Text(func() string {
			return fmt.Sprintf(v.tr(keyStarsCount)(), d.selected.Len(), len(d.rows.Get()), d.page.Get())
		}).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
		action := func(key string, fn func()) {
			ui.Button(v.tr(key)).Style(quietButtonStyle, labelStyle, s.TextColor(accentText), s.Padding(dip4, dip6)).Disabled(d.saving).OnClick(fn)
		}
		action(keyStarsPickAll, func() { d.selectRows(d.rows.Peek()) })
		action(keyStarsPickMatches, func() { d.selectRows(visible.Get()) })
		action(keyStarsClear, func() { d.selectRows(nil) })
	})
	preferenceDivider()
	list := ui.List(visible.Get, func(r library.StarRow) int64 { return r.ID }, func(r library.StarRow, _ ui.ListRow) { d.row(r) }).
		EstimatedRowHeight(dip48).RowStyle(s.Of(s.Padding(dip0), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))).
		Style(pageFill, s.Padding(dip0), s.Background(s.Transparent))
	verticalScroll(list.Element)
	list.Hidden(func() bool { return len(visible.Get()) == emptyCount })
	ui.Watch(d.order.Get, func(_, prev string) {
		if prev != emptyString && len(visible.Get()) > emptyCount {
			list.ScrollTo(dip0, s.Start)
		}
	})
	ui.Show(func() bool { return len(visible.Get()) == emptyCount }, func() {
		ui.Column().Style(pageFill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(func() string {
				switch {
				case len(d.rows.Get()) > emptyCount:
					return v.tr(keyStarsNoMatches)()
				case d.loading.Get():
					return v.tr(keyStarsLoading)()
				case d.message.Get() != emptyString:
					return emptyString
				default:
					return v.tr(keyStarsEmpty)()
				}
			}).Style(bodyStyle, s.TextColor(s.Palette.TextMuted))
		})
	})
	preferenceDivider()
	d.problem()
	line(func() {
		ui.Show(func() bool { return d.loading.Get() || d.saving.Get() }, func() {
			ui.Button(emptyString).Label(v.tr(keyStarsStop)).Style(controlStyle, s.Gap(dip6)).OnClick(d.stop).Children(func() {
				ui.Spinner().AccessHidden(true).Style(s.Width(dip14), s.Height(dip14))
				ui.Text(v.tr(keyStarsStop)).Style(s.SingleLine(true))
			})
		}, func() {
			ui.Button(v.tr(keyStarsBack)).Style(controlStyle).OnClick(d.back)
			ui.Show(d.more.Get, func() {
				ui.Button(v.tr(keyStarsResume)).Style(controlStyle).Disabled(func() bool { return d.retry.After(v.clock.Get()) }).OnClick(d.fetch)
			})
		})
		space()
		ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(d.saving).OnClick(d.close)
		ui.Button(func() string { return fmt.Sprintf(v.tr(keyStarsSubmit)(), d.selected.Len()) }).Style(primaryStyle).Disabled(func() bool {
			return d.loading.Get() || d.saving.Get() || d.edit.Get() != nil || d.selected.Len() == emptyCount
		}).OnClick(d.submit)
	})
}

func (d *starDialog) row(r library.StarRow) {
	v := d.v
	chosen := func() bool { return d.selected.Has(r.ID) }
	checked := ui.NewSignal(chosen())
	ui.Watch(chosen, func(value, _ bool) { checked.Set(value) })
	ui.Checkbox(checked, emptyString).Label(r.Name).Disabled(func() bool { return r.Existing || r.Conflict || d.saving.Get() }).
		DimDisabled(false).OnChange(func() { d.selected.Set(r.ID, checked.Peek()) }).
		Style(rowStyle, s.Height(dip48), s.Padding(dip0, dip18, dip0, dip8)).Children(func() {
		ui.Column().Style(flexible, s.Gap(dip2)).Children(func() {
			ui.Text(r.Name).Style(labelStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			if r.Description != emptyString {
				ui.Text(r.Description).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			}
		})
		if r.Language != emptyString {
			ui.Text(r.Language).Style(captionStyle, s.MaxWidth(dip92), s.SingleLine(true)).TooltipTruncated()
		}
		if r.Fork {
			ui.Text(v.tr(keyStarsFork)).Style(captionStyle)
		}
		if r.Archived {
			ui.Text(v.tr(keyStarsArchived)).Style(captionStyle)
		}
		if r.Existing {
			ui.Text(v.tr(keyStarsExisting)).Style(captionStyle, s.TextColor(accentText))
		}
		if r.Conflict {
			ui.Text(v.tr(keyStarsConflict)).Style(captionStyle, s.TextColor(s.Palette.Danger))
		}
		count := ui.Row().Style(s.Width(dip78), s.Shrink(dip0), s.Align(s.Center), s.Gap(dip5), s.Padding(dip0, dip0, dip0, dip8))
		if r.Stars != nil {
			count.Tooltip(func() string { return fmt.Sprintf(starCountFormat, v.tr(keyByStars)(), *r.Stars) })
		}
		count.Children(func() {
			ui.Icon(icons.Must(iconStar)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(pair(hexA75A00, hexFFCA76)))
			ui.Text(starCount(r.Stars)).Style(captionStyle, s.Font(monospaceFont))
		})
	})
}

func (d *starDialog) problem() {
	v := d.v
	ui.Show(func() bool { return d.message.Get() != emptyString }, func() {
		ui.Text(func() string {
			message := v.tr(d.message.Get())()
			if !d.retry.IsZero() {
				message += fmt.Sprintf(v.tr(keyLibraryRetry)(), d.retry.Local().Format(clockSecondsLayout))
			}
			return message
		}).Style(captionStyle, s.Width(s.Fill), s.MaxLines(dip2), s.TextColor(s.Palette.Danger)).TooltipTruncated()
	})
}

const (
	starCountFormat = "%s  %d"
)
