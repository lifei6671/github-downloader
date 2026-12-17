package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyRuleUnique       = "sub_unique"
	keyRuleUniqueHelp   = "sub_unique_help"
	ruleTagHeight       = 24
	ruleTagMaxWidth     = 212
	ruleTagRemove       = "×"
	ruleTagRemoveSuffix = " " + ruleTagRemove
	ruleTagGap          = 4
	ruleTagShrink       = 1
)

var subSuccess = badgeStyle(s.Palette.Success, pair(hexD8F5E5, hex123C31))
var subWarn = badgeStyle(s.Palette.Warning, pair(hexFFEFD2, hex513917))
var subLink = s.Of(quietButtonStyle, s.TextColor(accentText), s.Padding(dip0, dip6), s.Height(dip28), s.FontSize(fontSize12))
var subDivider = s.Of(s.Width(s.Fill), s.BorderWidth(float32(hairlineWidth), dip0, dip0, dip0), s.BorderColor(separatorColor), s.Padding(dip12, dip0, dip0, dip0))

func (v *desktopShell) ruleList(ctx context.Context, e *subEditor, release func() github.Release) {
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text(v.tr(keySubMatch)).Style(headingStyle)
		ui.Text(func() string {
			if len(e.fields.Get()) > singleItem {
				return fmt.Sprintf(v.tr(keySubRulesCount)(), len(e.fields.Get()))
			}
			return v.tr(keySubOrder)()
		}).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
		add := ui.Button(emptyString).Label(v.tr(keyAddRuleGroup)).Style(controlStyle, s.Direction(s.Horizontal), s.Gap(dip4), s.Align(s.Center)).Disabled(func() bool { return e.busy.Get() || len(e.fields.Get()) >= assetmatch.MaxRules }).Children(func() {
			ui.Icon(icons.Must(iconAdd)).Style(s.Width(dip15), s.Height(dip15), s.TextColor(accentText))
			ui.Text(v.tr(keyAddRuleGroup)).Style(bodyStyle, s.TextColor(accentText))
			ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(accentText))
		})
		libraryMenu(add.MenuBase(ui.NewSignal(false)), func(m *ui.MenuParts) {
			menuAction(m, v.tr(keySubFromAssets)(), iconFileText).Disabled(len(release().Assets) == emptyCount).OnClick(func() { v.prepareRules(ctx, e, release, nil) })
			menuAction(m, v.tr(keySubManual)(), iconEdit).OnClick(func() { e.add(assetmatch.Rule{Enabled: true}) })
		})
	})
	ui.DynamicOn(func() int { return len(e.fields.Get()) }, func(n int) {
		if n == firstIndex {
			ui.Row().Style(rowStyle, s.Wrap(true), s.Background(insetColor), s.Radius(dip12), s.Padding(dip14)).Children(func() {
				ui.Button(v.tr(keySubFromAssets)).Style(controlStyle, s.TextColor(accentText)).Disabled(func() bool { return e.busy.Get() || len(release().Assets) == emptyCount }).OnClick(func() { v.prepareRules(ctx, e, release, nil) })
				ui.Button(v.tr(keySubManual)).Style(controlStyle).Disabled(e.busy.Get).OnClick(func() { e.add(assetmatch.Rule{Enabled: true}) })
			})
		}
		for i, f := range e.fields.Peek() {
			title := func() string { return fmt.Sprintf(v.tr(keySubRule)(), i+indexStep) }
			ui.Column().Style(s.Width(s.Fill), s.Radius(dip12), hairline, s.Padding(dip7, dip12), s.Background(panelColor)).Children(func() {
				ui.Row().Style(rowStyle, s.Gap(dip3), s.When(f.open.Get, s.Padding(dip0, dip0, dip7, dip0))).Children(func() {
					disclosureButton(title, f.open.Get, func() { f.open.Set(!f.open.Peek()) })
					ui.Show(f.open.Get, func() {
						ui.TextInput(f.name).Placeholder(title).Label(v.tr(keySubName)).Style(flexible, labelStyle, rulePlaceholder, s.Height(dip31), s.Padding(dip0, dip5), s.Background(s.Transparent), s.BorderWidth(dip0)).Disabled(e.busy.Get).OnChange(func() { e.message.Set(emptyString) })
					}, func() {
						ui.Button(func() string {
							if name := strings.TrimSpace(f.name.Get()); name != emptyString {
								return name
							}
							return title()
						}).Style(quietButtonStyle, labelStyle, s.MinWidth(dip0), s.Shrink(flexUnit), s.Height(dip28), s.Padding(dip0, dip3)).OnClick(func() { f.open.Set(true) })
						ui.Text(func() string {
							if f.enabled.Get() {
								return v.tr(keySubEnabledTag)()
							}
							return v.tr(keySubOff)()
						}).Style(s.Dynamic(func() s.Attr {
							if f.enabled.Get() {
								return subSuccess
							}
							return badgeStyle(s.Palette.TextMuted, insetColor)
						}))
						space()
					})
					iconButton(iconClipboard, v.tr(keySubDuplicate), func() { e.add(f.value()) }).Disabled(func() bool { return e.busy.Get() || n >= assetmatch.MaxRules })
					iconButton(iconDeleteBin, v.tr(keySubRemove), func() {
						e.message.Set(emptyString)
						e.fields.Set(slices.Delete(slices.Clone(e.fields.Peek()), i, i+indexStep))
					}).Disabled(e.busy.Get)
					preferenceSwitch(f.enabled).Label(v.tr(keySubActive)).Disabled(e.busy.Get).OnChange(func() { e.message.Set(emptyString) })
				})
				ui.Show(func() bool { return !f.open.Get() }, func() {
					ui.Text(func() string {
						var terms []string
						for _, item := range []struct{ k, t string }{{keySubFormat, f.ext.Get()}, {keyRuleOS, v.conditionSummary(f.os.Get())}, {keyRuleArch, v.conditionSummary(f.arch.Get())}, {keyRuleBuild, v.conditionSummary(f.build.Get())}, {keySubPattern, f.pattern.Get()}, {keySubInclude, f.include.Get()}, {keySubExclude, f.exclude.Get()}} {
							if item.t != emptyString {
								terms = append(terms, v.tr(item.k)()+singleSpace+item.t)
							}
						}
						return strings.Join(append([]string{v.keywordMode(f.any.Get())}, terms...), spacedSlash)
					}).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true), s.Padding(dip0, dip4, dip4, dip35)).TooltipTruncated()
				})
				disclosure(f.open.Get, s.Of(subDivider, s.Gap(dip11), s.Padding(dip12, dip3, dip8, dip3)), func() { v.ruleInputs(f, title, false, e.busy.Get, func() { e.message.Set(emptyString) }) })
			})
		}
	})
}

func (v *desktopShell) keywordMode(any bool) string {
	if any {
		return v.tr(keySubAny)()
	}
	return v.tr(keySubAll)()
}

func (v *desktopShell) ruleInputs(f *ruleFields, title func() string, compact bool, busy func() bool, changed func()) {
	ui.Row().Style(rowStyle, s.Wrap(true)).Children(func() {
		if compact {
			ui.Text(v.tr(keySubName)).Style(captionStyle)
			ui.TextInput(f.name).Placeholder(title).Label(v.tr(keySubName)).Style(flexible, searchStyle, rulePlaceholder, s.MinWidth(dip88)).Disabled(busy).OnChange(changed)
		} else {
			ui.Text(v.tr(keySubPolicy)).Style(captionStyle)
			space()
		}
		unique := ui.NewSignal(f.policy.Peek() == assetmatch.Unique)
		ui.Checkbox(unique, emptyString).Label(v.tr(keyRuleUnique)).Tooltip(v.tr(keyRuleUniqueHelp)).Disabled(busy).OnChange(func() {
			if unique.Peek() {
				f.policy.Set(assetmatch.Unique)
			} else {
				f.policy.Set(assetmatch.All)
			}
			changed()
		}).Children(func() { ui.Text(v.tr(keyRuleUnique)).Style(captionStyle) })
		horizontalScroll(ui.Row()).Style(downloadTabsStyle, s.Height(dip31), s.Padding(dip2)).Children(func() {
			for _, any := range []bool{false, true} {
				on := func() bool { return f.any.Get() == any }
				ui.Button(func() string { return v.keywordMode(any) }).Style(downloadTabStyle, s.Height(dip26), selectedPill(on)).AccessSelected(on).Disabled(busy).OnClick(func() { f.any.Set(any); changed() })
			}
		})
	})
	v.ruleConditions(f, busy, changed)
	fields := func() {
		for _, item := range []struct {
			key   string
			field *ui.Signal[string]
		}{{keySubFormat, f.ext}, {keySubInclude, f.include}, {keySubExclude, f.exclude}} {
			body := func() {
				ui.Text(v.tr(item.key)).Style(captionStyle, s.Width(dip86))
				v.ruleTags(item.field, item.key, func() string { return title() + singleSpace + v.tr(item.key)() }, compact, busy, changed)
			}
			if compact {
				column := ui.Column().Style(flexible, s.Gap(dip4))
				if item.key == keySubFormat {
					column.Style(s.When(func() bool { return len(assetmatch.Keywords(f.ext.Get())) >= ruleInputsCount4 }, s.Grow(dip1p2)))
				}
				column.Children(body)
			} else {
				ui.Row().Style(rowStyle).Children(body)
			}
		}
	}
	if compact {
		ui.Row().Style(rowStyle, s.Align(s.Start)).Children(fields)
	} else {
		fields()
	}
	ui.Show(func() bool {
		return slices.Contains(assetmatch.Keywords(strings.ToLower(f.include.Get())), armArchitecture)
	}, func() { ui.Text(v.tr(keySubWide)).Style(captionStyle) })
}

func (v *desktopShell) ruleTags(field *ui.Signal[string], key string, label func() string, compact bool, busy func() bool, changed func()) {
	tags := ui.NewSignalFunc(assetmatch.Keywords(field.Peek()), slices.Equal[[]string])
	draft := ui.NewSignal(emptyString)
	sync := func() {
		words := slices.Clone(tags.Peek())
		if draft.Peek() != emptyString {
			words = append(words, draft.Peek())
		}
		field.Set(strings.Join(words, ruleValueSeparator))
		changed()
	}
	commit := func() {
		words := slices.Clone(tags.Peek())
		for _, word := range assetmatch.Keywords(draft.Peek()) {
			if !slices.Contains(words, word) {
				words = append(words, word)
			}
		}
		tags.Set(words)
		draft.Set(emptyString)
		sync()
	}
	width := flexible
	if compact {
		width = s.Width(s.Fill)
	}
	ui.Row().Style(width, s.Gap(dip4), s.Align(s.Center), s.Wrap(true), recessed, s.Padding(dip4, dip6), s.Radius(dip9)).Children(func() {
		ui.DynamicOn(func() string { return strings.Join(tags.Get(), comma) }, func(_ string) {
			for j, t := range tags.Peek() {
				style := badgeStyle(accentText, navSelectionColor)
				if key == keySubExclude {
					style = badgeStyle(s.Palette.Danger, panelColor)
				}
				ui.Button(emptyString).Label(t+ruleTagRemoveSuffix).Style(quietButtonStyle, style, s.Height(ruleTagHeight), s.MaxWidth(ruleTagMaxWidth), s.Shrink(ruleTagShrink), s.Gap(ruleTagGap)).Tooltip(t).Disabled(busy).OnClick(func() {
					tags.Set(slices.Delete(slices.Clone(tags.Peek()), j, j+ruleSingleChoice))
					sync()
				}).Children(func() {
					ui.Text(t).Style(s.MinWidth(ruleZeroInset), s.Shrink(ruleTagShrink), s.SingleLine(true))
					ui.Text(ruleTagRemove)
				})
			}
		})
		ui.TextInput(draft).Placeholder(func() string {
			if len(tags.Get()) > emptyCount {
				if compact {
					return emptyString
				}
				if key == keySubFormat {
					return v.tr(keySubMoreFormats)()
				}
				return v.tr(keySubKeyword)()
			}
			if compact && key != keySubFormat {
				return v.tr(keySubKeyword)()
			}
			return v.tr(key + suffixHint)()
		}).OnSubmit(commit).Label(label).Style(flexible, s.MinWidth(dip38), s.Height(dip24), s.BorderWidth(dip0), s.Background(s.Transparent), s.Padding(dip0, dip4), bodyStyle, rulePlaceholder).Disabled(busy).OnChange(func() {
			if strings.HasSuffix(draft.Peek(), comma) || strings.HasSuffix(draft.Peek(), wideComma) {
				commit()
			} else {
				sync()
			}
		})
	})
}

func subscriptionOption[T ~string](v *desktopShell, e *subEditor, changed func(), field *ui.Signal[T], label string, keys ...T) {
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text(v.tr(label)).Style(bodyStyle, flexible)
		choiceSelect(v, field, keys, label, func(value T) string {
			k := string(value)
			switch any(value) {
			case app.ChannelAll:
				k = prereleaseSuffix
			case app.ModeAll:
				k = archiveSuffix
			}
			return v.tr(historyKeyPrefix + k)()
		}).Style(s.Height(dip32)).Disabled(e.busy.Get).OnChange(changed)
	})
}

func (v *desktopShell) subscriptionOptions(ctx context.Context, e *subEditor, release func() github.Release, canRematch func() bool) {
	changed := func() { e.message.Set(emptyString) }
	input := func(field *ui.Signal[string], key string) {
		ui.TextInput(field).Placeholder(v.tr(key)).Label(v.tr(key)).Style(flexible, searchStyle).Disabled(e.busy.Get).OnChange(changed)
	}

	ui.Column().Style(subDivider, s.Gap(dip14)).Children(func() {
		ui.Text(v.tr(keySubMode)).Style(headingStyle)
		pairRow := func(first, second func()) {
			ui.Row().Style(rowStyle, s.Gap(dip22), s.Dynamic(func() s.Attr {
				if v.viewport.Get().Width < dip930 {
					return s.Direction(s.Vertical)
				}
				return s.Of()
			})).Children(func() {
				for _, fn := range []func(){first, second} {
					ui.Column().Style(s.Dynamic(func() s.Attr {
						if v.viewport.Get().Width < dip930 {
							return s.Width(s.Fill)
						}
						return flexible
					})).Children(fn)
				}
			})
		}
		pairRow(func() {
			subscriptionOption(v, e, changed, e.channel, keySubChannel, app.ChannelGlobal, app.ChannelStable, app.ChannelAll)
		}, func() { subscriptionOption(v, e, changed, e.mode, keySubStrategy, app.ModeLatest, app.ModeAll) })
		pairRow(func() {
			ui.DynamicOn(e.mode.Get, func(mode app.SubscriptionMode) {
				if mode == app.ModeLatest {
					subscriptionOption(v, e, changed, e.start, keySubStart, app.StartFuture, app.StartCurrent)
				} else {
					subscriptionOption(v, e, changed, e.start, keySubStart, app.StartFuture, app.StartCurrent, app.StartHistory)
				}
			})
		}, func() {
			ui.Show(canRematch, func() {
				ui.Row().Style(rowStyle).Children(func() {
					ui.Text(v.tr(keySubRematch)).Style(flexible, bodyStyle)
					preferenceSwitch(e.rematch).Label(v.tr(keySubRematch)).Disabled(e.busy.Get).OnChange(changed)
				})
			})
		})
		ui.Show(func() bool {
			e.saved.Get()
			return e.mode.Get() == app.ModeAll && e.config.Mode == app.ModeLatest && !e.config.Activated.IsZero()
		}, func() {
			ui.Checkbox(e.backfill, emptyString).Label(v.tr(keySubBackfill)).Disabled(e.busy.Get).OnChange(changed).Children(func() { ui.Text(v.tr(keySubBackfill)).Style(bodyStyle) })
		})
		ui.Show(func() bool { return e.start.Get() == app.StartHistory }, func() {
			ui.Row().Style(rowStyle).Children(func() {
				ui.Button(func() string { return fmt.Sprintf(v.tr(keySubFromTag)(), release().Tag) }).Style(controlStyle).Disabled(func() bool { return e.busy.Get() || release().ID <= unsetID }).OnClick(func() { e.anchor.Set(release().ID); changed() })
				ui.Text(func() string {
					if id := e.anchor.Get(); id > unsetID {
						return fmt.Sprintf(releaseNumberFormat, id)
					}
					return v.tr(keySubWait)()
				}).Style(captionStyle)
			})
		})
	})
	ui.Column().Style(subDivider).Children(func() {
		ui.Button(emptyString).Label(v.tr(keySubAdvanced)).Style(quietButtonStyle, s.Width(s.Fill), s.Height(dip32), s.Padding(dip0, dip4), s.Gap(dip8)).Expanded(e.advanced.Get).OnClick(func() { e.advanced.Set(!e.advanced.Peek()) }).Children(func() {
			disclosureArrow(e.advanced.Get)
			ui.Text(v.tr(keySubAdvanced)).Style(labelStyle)
			ui.Text(v.tr(keySubAdvancedSummary)).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
			ui.Text(func() string {
				if e.advanced.Get() {
					return v.tr(keySubFold)()
				}
				return v.tr(keySubExpand)()
			}).Style(captionStyle, s.TextColor(accentText))
		})
	})
	disclosure(e.advanced.Get, s.Gap(dip8), func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(v.tr(keyDirectory)).Style(captionStyle)
			input(e.dir, keySubDir)
			iconButton(iconFolder, v.tr(keySubPickDir), func() {
				preferred, title := e.dir.Peek(), v.tr(keyDirectory)()
				e.busy.Set(true)
				v.work(func() {
					dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{DefaultPath: pickerDirectory(preferred, systemDownloads), Directory: true, CreateDirectories: true, Title: title, Parent: *v.win})
					v.post(func() {
						if ctx.Err() != nil {
							return
						}
						e.busy.Set(false)
						if err != nil {
							v.report(err)
						} else if len(dirs) > emptyCount {
							e.dir.Set(dirs[firstIndex])
							changed()
						}
					})
				})
			}).Disabled(e.busy.Get)
		})
		subscriptionOption(v, e, changed, e.layout, keySubLayout, app.LayoutFlat, app.LayoutRepository, app.LayoutRepositoryRelease)

		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(v.tr(keySubCount)).Style(captionStyle)
			input(e.count, keySubCount)
			ui.Text(v.tr(keySubMib)).Style(captionStyle)
			input(e.mib, keySubMib)
		})
	})
}

const (
	archiveSuffix       = "archive"
	armArchitecture     = "arm"
	comma               = ","
	prereleaseSuffix    = "prerelease"
	releaseNumberFormat = "#%d"
	ruleInputsCount4    = 4
	wideComma           = "，"
)
