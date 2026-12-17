package ui

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	ruleScrollOutset   = 18
	keySmartMerge      = "sub_option_smart"
	keyFewestRules     = "sub_option_fewest"
	keyApproximatePlan = "sub_infer_approx"
	keyReviewSelection = "sub_review_selection"
	keyAddRuleGroup    = "sub_add"
)

func (v *desktopShell) comparisonCounts(c *assetmatch.Comparison) string {
	if c == nil {
		return v.tr(keyInvalidSelection)()
	}
	return fmt.Sprintf(v.tr(keySubCounts)(), c.Match, c.Extra, c.Missing)
}

type ruleRefresh struct {
	feedback   *ui.Signal[string]
	notify     func(string)
	update     func([]assetmatch.RuleSet, int)
	report     *ui.Signal[[]assetmatch.HistoryDelta]
	startIndex int
}

type refreshOutcome string

const (
	refreshUpdated     refreshOutcome = "sub_history_updated"
	refreshUnchanged   refreshOutcome = "sub_history_same"
	refreshFailed      refreshOutcome = "sub_history_failed"
	refreshStale       refreshOutcome = "sub_history_stale"
	historyActionWidth                = 242
	keyHistoryProgress                = "sub_history_progress"
	keyHistoryInfer                   = "sub_infer_history"
)

func refreshResult(old, next []assetmatch.RuleSet) refreshOutcome {
	if len(next) == ruleFirstIndex || next[ruleFirstIndex].Diagnostic != emptyString {
		return refreshFailed
	}
	if slices.EqualFunc(old, next, func(a, b assetmatch.RuleSet) bool { return reflect.DeepEqual(a.Rules, b.Rules) }) {
		return refreshUnchanged
	}
	return refreshUpdated
}

func (v *desktopShell) ruleTabs(count int, tab *ui.Signal[int], compact *ui.Signal[bool]) {
	if count == singleItem {
		ui.Text(v.tr(keySubMatch)).Style(labelStyle, flexible)
		return
	}
	ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(flexible, s.Align(s.Center), s.Gap(dip4), s.Wrap(true)).Children(func() {
		ui.Text(fmt.Sprintf(v.tr(keySubInferCount)(), count)).Style(captionStyle, s.MarginRight(dip4))
		for j := range count {
			on := func() bool { return tab.Get() == j }
			ui.Button(fmt.Sprintf(v.tr(keySubRule)(), j+indexStep)).Role(ui.RoleTab).
				Style(downloadTabStyle, s.Height(dip24), s.FontSize(fontSize12), s.Padding(dip0, dip8), s.Radius(dip7), selectedPill(on)).
				AccessSelected(on).OnClick(func() { tab.Set(j); compact.Set(false) })
		}
	})
}

func (v *desktopShell) confirmRule(ctx context.Context, e *subEditor, r github.Release, selected []github.Asset, options []assetmatch.RuleSet, back, closeDialog func(), history *ui.Signal[[]github.Release], refresh ruleRefresh) {
	fields := make([]*ui.Signal[[]*ruleFields], len(options))
	suggested := func(i int) []*ruleFields {
		var group []*ruleFields
		for _, opt := range options[i].Rules {
			if opt.Extension == apkFormat && len(opt.OtherExtensions) == emptyCount && opt.Arch == ruleValueARM64 && len(opt.OtherArch) == ruleFirstIndex {
				opt.Name = v.tr(keySubAndroidArm64)()
				if !slices.ContainsFunc(selected, func(a github.Asset) bool { return !strings.Contains(strings.ToLower(a.Name), releaseBuild) }) {
					opt.Name += singleSpace + v.tr(keySubStableSuffix)()
				}
			}
			group = append(group, editRule(opt))
		}
		return group
	}
	for i := range options {
		fields[i] = ui.NewSignalFunc(suggested(i), nil)
	}
	index := ui.NewSignal(refresh.startIndex)
	tab := ui.NewSignal(ruleFirstIndex)
	editing := func() *ruleFields { return fields[index.Get()].Get()[tab.Get()] }

	expanded, others := ui.NewSignal(false), ui.NewSignal(false)
	compact, hideFiles := ui.NewSignal(false), ui.NewSignal(false)
	trial := ui.NewSignal[*assetmatch.Rule](nil)
	base := func() assetmatch.Rule { return editing().value() }
	current := func() assetmatch.Rule {
		if p := trial.Get(); p != nil {
			return *p
		}
		return base()
	}
	// The comparison and history depend on the whole plan, not the tab
	// being edited. Adjustment previews only apply to single-rule plans.
	rules := func() []assetmatch.Rule {
		if p := trial.Get(); p != nil {
			return []assetmatch.Rule{*p}
		}
		var group []assetmatch.Rule
		for _, f := range fields[index.Get()].Get() {
			group = append(group, f.value())
		}
		return group
	}
	edited := func(i int) bool {
		for j, f := range fields[i].Get() {
			a, b := f.value(), options[i].Rules[j]
			a.Name = b.Name
			if !reflect.DeepEqual(a, b) {
				return true
			}
		}
		return false
	}
	custom := func() bool { return edited(index.Get()) }
	anyEdited := func() bool {
		for i := range fields {
			if edited(i) {
				return true
			}
		}
		return false
	}
	summary := func() bool { return compact.Get() || trial.Get() != nil }
	restore := func() {
		trial.Set(nil)
		i := index.Peek()
		old := fields[i].Peek()
		group := suggested(i)
		for j, f := range group {
			f.name.Set(old[j].name.Peek())
		}
		fields[i].Set(group)
		tab.Set(ruleFirstIndex)
		compact.Set(false)
		hideFiles.Set(false)
	}
	v.ruleDialogHeader(keySubConfirmRule, r.Tag, closeDialog)
	result := ui.NewMemoFunc(func() *assetmatch.Comparison { return assetmatch.Compare(r, selected, rules(), true) }, nil)
	var ready func() bool
	// Extend only the scroll track into the dialog padding. Keep the cards aligned.
	scrollView().Style(flexible, s.AlignSelf(s.Stretch), s.MarginRight(-ruleScrollOutset), s.PaddingRight(ruleScrollOutset)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(dip10)).Children(func() {
			ui.Show(func() bool { return trial.Get() == nil }, func() {
				ui.Row().Style(rowStyle).Children(func() {
					for i, opt := range options {
						active := func() bool { return i == index.Get() }
						label := func() string {
							if opt.Diagnostic != emptyString {
								return v.tr(keyApproximatePlan)()
							}
							key := keySmartMerge
							if opt.ID == assetmatch.FewestRules {
								key = keyFewestRules
							}
							return fmt.Sprintf(v.tr(key)(), len(opt.Rules))
						}
						counts := v.comparisonCounts(assetmatch.Compare(r, selected, opt.Rules, true))
						ui.Button(emptyString).Label(label).AccessSelected(active).Style(quietButtonStyle, flexible, hairline, s.Radius(dip12), s.Padding(dip8, dip12), s.Direction(s.Vertical), s.Gap(dip4), s.When(active, s.Background(navSelectionColor), s.BorderColor(accentText))).OnClick(func() {
							trial.Set(nil)
							index.Set(i)
							tab.Set(ruleFirstIndex)
							others.Set(false)
							compact.Set(false)
							hideFiles.Set(false)
						}).Children(func() {
							line(func() {
								ui.Text(label).Style(flexible, labelStyle, s.SingleLine(true), s.When(active, s.TextColor(accentText))).TooltipTruncated()
								if opt.ID == assetmatch.SmartMerge && opt.Diagnostic == emptyString {
									ui.Text(v.tr(keySubRecommended)).Style(subSuccess)
								}
							})
							ui.Text(counts).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
						})
					}
				})
			})
			ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(dip12), s.Padding(dip8, dip12), s.Gap(dip6)).Children(func() {
				line(func() {
					open := func() bool { return !summary() }
					label := func() string {
						if open() {
							return v.tr(keySubFold)()
						}
						return v.tr(keySubExpand)()
					}
					toggle := func() {
						if compact.Peek() {
							hideFiles.Set(false)
						}
						compact.Set(!compact.Peek())
					}
					width := func() float32 {
						if v.language.Get() == languageEnglish {
							return dip84
						}
						return dip56
					}
					ui.Button(emptyString).Label(label).Expanded(open).Style(subLink, s.Height(dip24), s.Width(width), s.Justify(s.Start), s.Gap(dip4)).
						Disabled(func() bool { return trial.Get() != nil }).OnClick(toggle).Children(func() {
						disclosureArrow(open)
						ui.Text(label)
					})
					ui.DynamicOn(index.Get, func(i int) { v.ruleTabs(len(options[i].Rules), tab, compact) })
					// Reserve the action width before the first edit so a long
					// list of tabs keeps the same wrapping and field positions.
					ui.Row().Style(s.Align(s.Center), s.Justify(s.End), s.Gap(dip8), s.Shrink(dip0), s.Width(func() float32 {
						if v.language.Get() == languageEnglish {
							return dip232
						}
						return dip170
					})).Children(func() {
						ui.Show(custom, func() {
							ui.Text(v.tr(keySubCustom)).Style(subWarn)
							ui.Button(v.tr(keySubRestoreSuggestion)).Style(subLink, s.Height(dip24)).OnClick(restore)
						})
					})
				})
				ui.Show(summary, func() {
					ui.Row().Style(rowStyle, s.Wrap(true), s.Gap(dip5)).Children(func() {
						ui.Dynamic(func() {
							a := current()
							for _, group := range []struct {
								key   string
								words []string
							}{{keyRuleOS, v.conditionNames(a.Values(assetmatch.OperatingSystem))}, {keyRuleArch, v.conditionNames(a.Values(assetmatch.Architecture))}, {keyRuleBuild, v.conditionNames(a.Values(assetmatch.BuildType))}, {keySubPattern, []string{a.Pattern}}, {keySubInclude, a.Include}, {keySubExclude, a.Exclude}, {keySubFormat, append([]string{a.Extension}, a.OtherExtensions...)}} {
								if len(group.words) == emptyCount || group.words[firstIndex] == emptyString {
									continue
								}
								ui.Text(v.tr(group.key)).Style(captionStyle)
								for _, w := range group.words {
									style := badgeStyle(accentText, navSelectionColor)
									if group.key == keySubExclude {
										style = badgeStyle(s.Palette.Danger, insetColor)
									}
									ui.Text(w).Style(style, s.SingleLine(true), s.MaxWidth(dip140)).TooltipTruncated()
								}
							}
							ui.Text(v.keywordMode(a.AnyKeyword)).Style(captionStyle)
						})
					})
				}, func() {
					ui.DynamicOn(editing, func(field *ruleFields) {
						v.ruleInputs(field, v.tr(keySubName), true, e.busy.Get, func() {
							if len(history.Peek()) > emptyCount {
								expanded.Set(true)
							}
						})
					})
				})
				ui.Show(func() bool { return options[index.Get()].Diagnostic != emptyString && !custom() }, func() {
					ui.Text(func() string { return v.tr(keySubInferPrefix + string(options[index.Get()].Diagnostic))() }).Style(captionStyle, s.TextColor(s.Palette.Warning))
				})
			})
			ui.DynamicOn(result.Get, func(c *assetmatch.Comparison) {
				if c == nil {
					ui.Text(v.tr(keyInvalidSelection)).Style(captionStyle)
					return
				}
				v.comparisonFiles(r, selected, rules(), c, hideFiles, others)
			})
			ui.Show(func() bool {
				return len(options[index.Get()].Rules) == singleItem && custom() && len(history.Get()) > emptyCount
			}, func() {
				v.adjustment(r, selected, history.Get, base, trial, func(rule assetmatch.Rule) {
					i := index.Peek()
					fields[i].Set([]*ruleFields{editRule(rule)})
					trial.Set(nil)
					compact.Set(true)
				})
			})
			ready = v.ruleValidation(ctx, e, r, rules, selected, history, expanded)
		})
	})
	ui.Show(func() bool {
		return len(refresh.report.Get()) > ruleFirstIndex && ready() && !anyEdited() && trial.Get() == nil
	}, func() { v.historyReport(refresh.report) })
	ui.Row().Style(rowStyle, subDivider).Children(func() {
		overflow := func() bool { return len(e.fields.Get())+len(options[index.Get()].Rules) > assetmatch.MaxRules }
		exact := func() bool {
			c := result.Get()
			return c != nil && c.Match == len(selected) && c.Extra == ruleFirstIndex && c.Missing == ruleFirstIndex
		}
		ui.Button(v.tr(keySubReselect)).Style(controlStyle).OnClick(func() {
			if !ready() {
				history.Set(nil)
			}
			back()
		})
		ui.Text(func() string {
			if overflow() {
				return v.tr(keySubInferOverflow)()
			}
			if !exact() {
				return v.tr(keyReviewSelection)()
			}
			return v.tr(keySubDraftHint)()
		}).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
		pending := ui.NewSignal(false)
		ui.Show(func() bool {
			return ready() && (!anyEdited() && trial.Get() == nil || pending.Get() || refresh.feedback.Get() == string(refreshStale))
		}, func() {
			ui.Button(func() string {
				if pending.Get() {
					return v.tr(keyHistoryProgress)()
				}
				if key := refresh.feedback.Get(); key != emptyString {
					return v.tr(key)()
				}
				return v.tr(keyHistoryInfer)()
			}).Label(v.tr(keyHistoryInfer)).Style(subLink, s.Width(historyActionWidth), s.When(func() bool { return refresh.feedback.Get() == string(refreshFailed) }, s.TextColor(s.Palette.Warning))).Disabled(func() bool { return pending.Get() || anyEdited() || trial.Get() != nil }).OnClick(func() {
				rows := history.Peek()
				pending.Set(true)
				refresh.report.Set(nil)
				refresh.notify(emptyString)
				v.work(func() {
					plans, report, err := assetmatch.OptimizeHistory(r, selected, rows, options)
					v.post(func() {
						if ctx.Err() != nil {
							return
						}
						pending.Set(false)
						if !ready() || anyEdited() || trial.Peek() != nil || !slices.EqualFunc(rows, history.Peek(), func(a, b github.Release) bool { return a.ID == b.ID && a.FetchedAt.Equal(b.FetchedAt) }) {
							refresh.notify(string(refreshStale))
							return
						}
						if err != nil {
							refresh.notify(string(refreshFailed))
							return
						}
						outcome := refreshResult(options, plans)
						refresh.notify(string(outcome))
						refresh.report.Set(report)
						if outcome == refreshUpdated {
							refresh.update(plans, index.Peek())
						}
					})
				})
			})
		})
		ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(closeDialog)
		ui.Button(v.tr(keyAddRuleGroup)).Style(primaryStyle).Disabled(func() bool { return pending.Get() || overflow() || !exact() || trial.Get() != nil }).OnClick(func() {
			if e.addSelection(r, rules()) {
				closeDialog()
			}
		})
	})
}

func (v *desktopShell) comparisonFiles(r github.Release, selected []github.Asset, rules []assetmatch.Rule, c *assetmatch.Comparison, hide, others *ui.Signal[bool]) {
	norm, _ := assetmatch.NormalizeRules(rules)
	var unmatched []github.Asset
	for _, a := range r.Assets {
		if len(c.Sources[a]) == emptyCount && !slices.Contains(selected, a) {
			unmatched = append(unmatched, a)
		}
	}
	ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(dip10)).Children(func() {
		ui.Row().Style(rowStyle, s.Background(insetColor), s.Padding(dip4, dip10), s.Radius(dip9)).Children(func() {
			disclosureButton(v.tr(keySubCurrentResult), func() bool { return !hide.Get() }, func() { hide.Set(!hide.Peek()) })
			ui.Text(v.tr(keySubCurrentResult)).Style(labelStyle)
			ui.Text(v.comparisonCounts(c)).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
			ui.Text(size(c.Bytes)).Style(captionStyle)
			if len(unmatched) > emptyCount {
				ui.Button(fmt.Sprintf(v.tr(keySubOtherFiles)(), len(unmatched))).Style(subLink).Expanded(others.Get).OnClick(func() { others.Set(!others.Peek()); hide.Set(false) })
			}
		})
		row := func(a github.Asset, key string) {
			style := subSuccess
			if key == keySubMissing {
				style = subWarn
			} else if key != keySubExpected {
				style = badgeStyle(accentText, navSelectionColor)
			}
			ui.Row().Style(rowStyle, listRowStyle, s.Padding(dip6, dip10), s.When(func() bool { return key == keySubMissing }, s.Background(pair(hexFFEFD2, hex513917)))).Children(func() {
				ui.Text(v.tr(key)).Style(style)
				ui.Text(a.Name).Style(flexible, bodyStyle, s.SingleLine(true)).TooltipTruncated()
				if len(c.Sources[a]) == emptyCount {
					reason := v.tr(keySubConflict)()
					var reasons []string
					for i, rule := range norm {
						if k, w := rule.MismatchAt(a.Name, r.Tag); k != emptyString {
							why := fmt.Sprintf(v.tr(keySubMissPrefix+string(k))(), w)
							if len(norm) > singleItem {
								why = fmt.Sprintf(v.tr(keySubRule)(), i+indexStep) + singleSpace + why
							}
							reasons = append(reasons, why)
						}
					}
					if len(reasons) > emptyCount {
						reason = strings.Join(reasons, spacedSlash)
					}
					ui.Text(reason).Style(captionStyle, s.MaxWidth(dip245), s.SingleLine(true)).TooltipTruncated()
				} else {
					if len(norm) > singleItem {
						var labels []string
						for i, rule := range norm {
							if slices.Contains(c.Sources[a], rule.ID) {
								labels = append(labels, fmt.Sprintf(v.tr(keySubRule)(), i+indexStep))
							}
						}
						ui.Text(strings.Join(labels, ruleValueSeparator)).Style(captionStyle, s.SingleLine(true), s.MaxWidth(dip140)).TooltipTruncated()
					}
					ui.Text(size(a.Size)).Style(captionStyle)
				}
			})
		}
		disclosure(func() bool { return !hide.Get() }, s.Gap(dip0), func() {
			for _, a := range selected {
				if len(c.Sources[a]) != emptyCount {
					row(a, keySubExpected)
				} else {
					row(a, keySubMissing)
				}
			}
			for _, a := range r.Assets {
				if len(c.Sources[a]) != emptyCount && !slices.Contains(selected, a) {
					row(a, keySubExtra)
				}
			}
			disclosure(others.Get, s.Gap(dip0), func() {
				for _, a := range unmatched {
					row(a, keySubUnmatched)
				}
			})
		})
	})
}

const (
	apkFormat    = "apk"
	releaseBuild = "release"
)
