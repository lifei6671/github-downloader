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
		ui.Icon(icons.Must(iconStar)).Style(s.Width(20), s.Height(20), s.TextColor(accentText))
		ui.Text(v.tr("stars_import")).Style(dialogTitleStyle)
		ui.Text("@"+d.source).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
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
		ui.Shortcut(0, ui.KeyEscape, func() {
			dismiss()
			d.restoreFocus()
		})
		motion := s.Of()
		if !v.window.Preferences().ReduceMotion {
			motion = addFormMotion
		}
		ui.Row().Style(rowStyle, s.Height(36), motion).OnPressOutside(dismiss).Children(func() {
			ui.Show(d.mine.Get, func() {
				ui.Row().Style(flexible, s.Justify(s.End)).Children(func() {
					ui.Text(func() string { return "@" + a.state.Get().Login }).
						Style(captionStyle, s.Shrink(1), s.SingleLine(true)).TooltipTruncated()
				})
			}, func() {
				ui.TextInput(d.user).Placeholder(v.tr("stars_username")).OnTextKey(formKeys(d.start, nil)).
					OnChange(func() { d.message.Set("") }).Label(v.tr("stars_username")).
					Style(flexible, s.Height(36), bodyStyle).AutoFocus()
				ui.Show(func() bool { return d.message.Get() == "stars_invalid" }, func() {
					ui.Text(v.tr("stars_invalid")).Style(s.Position(s.Absolute), s.Top(38), s.Left(0), s.Width(s.Fill),
						s.Height(18), captionStyle, s.SingleLine(true), s.TextColor(s.Palette.Danger)).TooltipTruncated()
				})
			})
			ui.Show(func() bool { return a.state.Get().Active }, func() {
				ui.Checkbox(d.mine, "").Label(v.tr("stars_mine")).Style(s.Shrink(0), s.Gap(6)).Children(func() {
					ui.Text(v.tr("stars_mine")).Style(labelStyle)
				})
			})
			ui.Show(func() bool { return !a.state.Get().Active && a.state.Get().Status != auth.Unconfigured }, func() {
				ui.Button(v.tr("account_connect")).Style(quietButtonStyle, labelStyle, s.Shrink(0), s.TextColor(accentText)).OnClick(func() {
					dismiss()
					v.openSettings(accountTab)
					if a.state.Peek().PendingLogin == "" {
						v.connectGitHub()
					}
				})
			})
			preview := ui.Button(v.tr("stars_preview")).Style(primaryStyle, s.Height(36), s.Radius(10), s.Shrink(0)).
				Disabled(func() bool { return !d.mine.Get() && strings.TrimSpace(d.user.Get()) == "" }).OnClick(d.start)
			if d.mine.Peek() {
				preview.AutoFocus()
			}
			ui.Button(v.tr(keyCancel)).Style(controlStyle, s.Height(36), s.Radius(10), s.Shrink(0)).OnClick(d.close)
		})
	})
}

func (d *starDialog) languagePicker() {
	v := d.v
	open := ui.NewSignal(false)
	name := func(lang string) string {
		if lang == "" {
			return v.tr("stars_no_language")()
		}
		return lang
	}
	label := func() string {
		switch n := d.languages.Len(); n {
		case 0:
			return v.tr("stars_languages")()
		case 1:
			return name(d.languages.PeekKeys()[0])
		default:
			return fmt.Sprintf(v.tr("stars_languages_count")(), n)
		}
	}
	trigger := ui.Button("").Label(v.tr("stars_languages")).Style(controlStyle, hairline, s.Background(panelColor), s.Height(36), s.Radius(10), s.Width(144), s.Padding(0, 12), s.Gap(8)).
		Disabled(func() bool { return len(d.rows.Get()) == 0 || d.saving.Get() }).
		OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		ui.Text(label).Style(flexible, s.FontSize(12), s.SingleLine(true)).TooltipTruncated()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
	})
	ui.Popover(trigger, open, func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.Width(260), s.Gap(4))
		counts := ui.NewMemoFunc(func() map[string]int {
			result := make(map[string]int)
			for _, r := range d.rows.Get() {
				result[r.Language]++
			}
			return result
		}, nil)
		languages := func() []string {
			totals := counts.Get()
			keys := make([]string, 0, len(totals))
			for lang := range totals {
				if lang != "" {
					keys = append(keys, lang)
				}
			}
			slices.SortFunc(keys, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
			if totals[""] > 0 {
				keys = append(keys, "")
			}
			return keys
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(func() float32 { return min(272, 34*float32(len(counts.Get()))) })).Children(func() {
			ui.For(languages, func(lang string) string { return lang }, func(lang string) {
				selected := func() bool { return d.languages.Has(lang) }
				checked := ui.NewSignal(selected())
				ui.Watch(selected, func(on, _ bool) { checked.Set(on) })
				ui.Checkbox(checked, "").Label(func() string { return name(lang) }).
					OnChange(func() { d.languages.Set(lang, checked.Peek()) }).
					Style(menuItemStyle, s.Width(s.Fill), s.Height(34), s.Padding(0, 16, 0, 10), s.Hover(menuHighlight)).Children(func() {
					ui.Text(func() string { return name(lang) }).Style(flexible, s.SingleLine(true)).TooltipTruncated()
					ui.Text(func() string { return fmt.Sprint(counts.Get()[lang]) }).Style(captionStyle)
				})
			})
		})
		preferenceDivider()
		ui.Row().Style(rowStyle, s.Padding(4)).Children(func() {
			ui.Button(v.tr("stars_languages_reset")).Style(quietButtonStyle, labelStyle, s.Padding(6, 8)).Disabled(func() bool { return d.languages.Len() == 0 }).OnClick(func() { d.languages.Clear() })
			space()
			ui.Button(v.tr("stars_pick_matches")).Style(primaryStyle).Disabled(func() bool { return d.languages.Len() == 0 || d.saving.Get() }).OnClick(func() {
				d.selectRows(d.filtered())
				open.Set(false)
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 5})
}

func (d *starDialog) previewForm() {
	v := d.v
	visible := ui.NewMemoFunc(d.filtered, nil)
	line(func() {
		ui.TextInput(d.query).Placeholder(v.tr("stars_search")).Label(v.tr("stars_search")).Style(flexible, bodyStyle, s.Height(36)).AutoFocus()
		v.categories.menuButton(func() string { return v.tr(d.filter.Get())() }, ui.NewSignal(false), func(m *ui.MenuParts) {
			for _, item := range []struct{ key, icon string }{
				{keyAll, iconApps2}, {"stars_new", iconFolderAdd}, {"stars_archived", iconBox3}, {"stars_fork", "git-branch"},
			} {
				menuAction(m, v.tr(item.key)(), item.icon).OnClick(func() { d.filter.Set(item.key) })
			}
		}).Style(s.Width(130))
		ui.Text(v.tr(keyAppCategory)).Style(labelStyle)
		v.categories.picker(d.category.Get, d.category.Set, 180, d.saving.Get, d.edit)
	})
	line(func() {
		ui.Text(func() string {
			return fmt.Sprintf(v.tr("stars_count")(), d.selected.Len(), len(d.rows.Get()), d.page.Get())
		}).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
		action := func(key string, fn func()) {
			ui.Button(v.tr(key)).Style(quietButtonStyle, labelStyle, s.TextColor(accentText), s.Padding(4, 6)).Disabled(d.saving).OnClick(fn)
		}
		action("stars_pick_all", func() { d.selectRows(d.rows.Peek()) })
		action("stars_pick_matches", func() { d.selectRows(visible.Get()) })
		action("stars_clear", func() { d.selectRows(nil) })
	})
	preferenceDivider()
	list := ui.List(visible.Get, func(r library.StarRow) int64 { return r.ID }, func(r library.StarRow, _ ui.ListRow) { d.row(r) }).
		EstimatedRowHeight(48).RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))).
		Style(pageFill, s.Padding(0), s.Background(s.Transparent))
	list.Hidden(func() bool { return len(visible.Get()) == 0 })
	ui.Watch(d.order.Get, func(_, prev string) {
		if prev != "" && len(visible.Get()) > 0 {
			list.ScrollTo(0, s.Start)
		}
	})
	ui.Show(func() bool { return len(visible.Get()) == 0 }, func() {
		ui.Column().Style(pageFill, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(func() string {
				switch {
				case len(d.rows.Get()) > 0:
					return v.tr("stars_no_matches")()
				case d.loading.Get():
					return v.tr("stars_loading")()
				case d.message.Get() != "":
					return ""
				default:
					return v.tr("stars_empty")()
				}
			}).Style(bodyStyle, s.TextColor(s.Palette.TextMuted))
		})
	})
	preferenceDivider()
	d.problem()
	line(func() {
		ui.Show(func() bool { return d.loading.Get() || d.saving.Get() }, func() {
			ui.Button(emptyString).Label(v.tr("stars_stop")).Style(controlStyle, s.Gap(6)).OnClick(d.stop).Children(func() {
				ui.Spinner().AccessHidden(true).Style(s.Width(14), s.Height(14))
				ui.Text(v.tr("stars_stop")).Style(s.SingleLine(true))
			})
		}, func() {
			ui.Button(v.tr("stars_back")).Style(controlStyle).OnClick(d.back)
			ui.Show(d.more.Get, func() {
				ui.Button(v.tr("stars_resume")).Style(controlStyle).Disabled(func() bool { return d.retry.After(v.clock.Get()) }).OnClick(d.fetch)
			})
		})
		space()
		ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(d.saving).OnClick(d.close)
		ui.Button(func() string { return fmt.Sprintf(v.tr("stars_submit")(), d.selected.Len()) }).Style(primaryStyle).Disabled(func() bool { return d.loading.Get() || d.saving.Get() || d.edit.Get() != nil || d.selected.Len() == 0 }).OnClick(d.submit)
	})
}

func (d *starDialog) row(r library.StarRow) {
	v := d.v
	chosen := func() bool { return d.selected.Has(r.ID) }
	checked := ui.NewSignal(chosen())
	ui.Watch(chosen, func(value, _ bool) { checked.Set(value) })
	ui.Checkbox(checked, "").Label(r.Name).Disabled(func() bool { return r.Existing || r.Conflict || d.saving.Get() }).
		DimDisabled(false).OnChange(func() { d.selected.Set(r.ID, checked.Peek()) }).
		Style(rowStyle, s.Height(48), s.Padding(0, 18, 0, 8)).Children(func() {
		ui.Column().Style(flexible, s.Gap(2)).Children(func() {
			ui.Text(r.Name).Style(labelStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			if r.Description != "" {
				ui.Text(r.Description).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			}
		})
		if r.Language != "" {
			ui.Text(r.Language).Style(captionStyle, s.MaxWidth(92), s.SingleLine(true)).TooltipTruncated()
		}
		if r.Fork {
			ui.Text(v.tr("stars_fork")).Style(captionStyle)
		}
		if r.Archived {
			ui.Text(v.tr("stars_archived")).Style(captionStyle)
		}
		if r.Existing {
			ui.Text(v.tr("stars_existing")).Style(captionStyle, s.TextColor(accentText))
		}
		if r.Conflict {
			ui.Text(v.tr("stars_conflict")).Style(captionStyle, s.TextColor(s.Palette.Danger))
		}
		count := ui.Row().Style(s.Width(78), s.Shrink(0), s.Align(s.Center), s.Gap(5), s.Padding(0, 0, 0, 8))
		if r.Stars != nil {
			count.Tooltip(func() string { return fmt.Sprintf("%s  %d", v.tr(keyByStars)(), *r.Stars) })
		}
		count.Children(func() {
			ui.Icon(icons.Must(iconStar)).Style(s.Width(14), s.Height(14), s.TextColor(pair(hexA75A00, hexFFCA76)))
			ui.Text(starCount(r.Stars)).Style(captionStyle, s.Font(monospaceFont))
		})
	})
}

func (d *starDialog) problem() {
	v := d.v
	ui.Show(func() bool { return d.message.Get() != "" }, func() {
		ui.Text(func() string {
			message := v.tr(d.message.Get())()
			if !d.retry.IsZero() {
				message += fmt.Sprintf(v.tr("library_retry")(), d.retry.Local().Format("15:04:05"))
			}
			return message
		}).Style(captionStyle, s.Width(s.Fill), s.MaxLines(2), s.TextColor(s.Palette.Danger)).TooltipTruncated()
	})
}
