package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// Release snapshots outlive rule edits inside this dialog. Recompute only
// the local matches when switching suggestions or editing keywords.
func (v *desktopShell) ruleValidation(parent context.Context, e *subEditor, current github.Release, rules func() []assetmatch.Rule, selected []github.Asset, rows *ui.Signal[[]github.Release], expanded *ui.Signal[bool]) func() bool {
	ctx, cancel := context.WithCancel(parent)
	ui.OnCleanup(cancel)

	total := ui.NewSignal(len(rows.Peek()))
	pending := ui.NewSignal(emptyString)
	openRows := map[int64]*ui.Signal[bool]{}
	running, failed, done := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(len(rows.Peek()) > emptyCount)
	var stop context.CancelFunc
	check := func() {
		if running.Peek() {
			stop()
			return
		}
		child, c := context.WithCancel(ctx)
		stop = c
		rows.Set(nil)
		running.Set(true)
		failed.Set(false)
		done.Set(false)
		total.Set(emptyCount)
		pending.Set(emptyString)
		clear(openRows)
		expanded.Set(true)
		cfg := e.config
		cfg.Channel = e.channel.Peek()
		v.work(func() {
			defer c()
			err := v.app.CheckRuleReleases(child, cfg, current.ID, func(r github.Release, n int, next string) {
				v.post(func() {
					if ctx.Err() == nil {
						total.Set(n)
						pending.Set(next)
						rows.Set(append(slices.Clone(rows.Peek()), r))
					}
				})
			})
			stopped := child.Err() != nil
			v.post(func() {
				if ctx.Err() != nil {
					return
				}
				running.Set(false)
				failed.Set(err != nil && !stopped)
				done.Set(err == nil)
				if err == nil && assetmatch.HistoryChanges(current.Tag, selected, rows.Peek(), rules()) == ruleFirstIndex {
					expanded.Set(false)
				}
			})
		})
	}
	ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(dip10), s.Padding(dip2, dip10)).Children(func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Button(emptyString).Label(v.tr(keyHistoryDetails)).Expanded(expanded.Get).Style(quietButtonStyle, flexible, rowStyle, s.Height(ruleRowHeight), s.Padding(ruleZeroInset, ruleFieldGap)).OnClick(func() {
				if total.Peek() > ruleFirstIndex {
					expanded.Set(!expanded.Peek())
				} else if !running.Peek() {
					check()
				}
			}).Children(func() {
				ui.Show(func() bool { return total.Get() > ruleFirstIndex }, func() { disclosureArrow(expanded.Get) })
				ui.Text(v.tr(keyHistoryDetailsTitle)).Style(labelStyle)
				ui.Text(func() string {
					if !done.Get() || len(rows.Get()) == emptyCount {
						return emptyString
					}
					n, counts := assetmatch.HistorySummary(current.Tag, selected, rows.Get(), rules())
					if n < firstIndex {
						return v.tr(keyInvalidSelection)()
					}
					if n == firstIndex {
						return v.tr(keySubConsistent)()
					}
					if counts.Extra+counts.Missing == ruleFirstIndex {
						if counts.Unavailable > ruleFirstIndex {
							return fmt.Sprintf(v.tr(keyUnavailableCount)(), counts.Unavailable)
						}
						return v.tr(keyNameDifference)()
					}
					return fmt.Sprintf(v.tr(keySubDifference)(), n)
				}).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
				ui.Show(func() bool { return total.Get() > emptyCount }, func() {
					ui.Text(func() string { return fmt.Sprintf(spacedCountFormat, len(rows.Get()), total.Get()) }).Style(captionStyle)
				})
			})
			ui.Button(func() string {
				if running.Get() {
					return v.tr(keySubSkip)()
				}
				if failed.Get() {
					return v.tr(keySubTry)()
				}
				if done.Get() {
					return v.tr(keySubRevalidate)()
				}
				return v.tr(keySubValidate)()
			}).Style(subLink).OnClick(check)
		})
		ui.Show(func() bool { return running.Get() && total.Get() > emptyCount }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(dip3), s.Background(insetColor)).Children(func() {
				ui.Row().Style(s.Height(dip3), s.Background(accentText), s.Dynamic(func() s.Attr {
					return s.Width(s.Percent(float32(percentScale*len(rows.Get())) / float32(max(singleItem, total.Get()))))
				}))
			})
		})
		ui.Show(failed.Get, func() { ui.Text(v.tr(keySubValidationError)).Style(captionStyle, s.TextColor(s.Palette.Warning)) })
		ui.Show(func() bool { return done.Get() && len(rows.Get()) == emptyCount }, func() { ui.Text(v.tr(keySubNoRelease)).Style(captionStyle) })
		disclosure(expanded.Get, s.Gap(dip4), func() {
			ui.Dynamic(func() {
				for _, r := range rows.Get() {
					p, err := assetmatch.ValidateHistory(current.Tag, selected, r, rules())
					if err != nil || p.Overflow {
						ui.Text(v.tr(keyInvalidSelection)).Style(captionStyle)
						return
					}
					open := openRows[r.ID]
					if open == nil {
						open = ui.NewSignal(false)
						openRows[r.ID] = open
					}

					ui.Button(emptyString).Label(r.Tag).Expanded(open.Get).Style(quietButtonStyle, rowStyle, s.Width(s.Fill), s.Height(ruleRowHeight), s.Padding(ruleZeroInset, ruleFieldInset), s.Radius(ruleRadius), s.When(open.Get, s.Background(insetColor)), s.Hover(s.Background(navSelectionColor))).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
						disclosureArrow(open.Get)
						ui.Text(r.Tag).Style(s.Shrink(flexUnit), labelStyle, s.SingleLine(true)).TooltipTruncated()
						ui.Text(r.PublishedAt.Local().Format(time.DateOnly)).Style(captionStyle)
						space()
						ui.Text(func() string { return fmt.Sprintf(v.tr(keySubResult)(), p.Count, size(p.Bytes)) }).Style(captionStyle)
						if len(p.Added) > ruleFirstIndex {
							ui.Text(fmt.Sprintf(v.tr(keyExtraCount)(), len(p.Added))).Style(badgeStyle(accentText, navSelectionColor))
						}
						if len(p.Missing) > ruleFirstIndex {
							ui.Text(fmt.Sprintf(v.tr(keyMissingCount)(), len(p.Missing))).Style(subWarn)
						}
						if len(p.Unavailable) > ruleFirstIndex {
							ui.Text(fmt.Sprintf(v.tr(keyUnavailableCount)(), len(p.Unavailable))).Style(badgeStyle(s.Palette.TextMuted, insetColor))
						}
						if !p.Changed() {
							ui.Text(v.tr(keySameCount)).Style(subSuccess)
						} else if p.TemplateChanges+len(p.Unavailable) == ruleFirstIndex {
							ui.Text(v.tr(keyNameDifference)).Style(captionStyle)
						}
					})
					disclosure(open.Get, s.Of(s.Gap(ruleZeroInset), s.Padding(ruleZeroInset, ruleFieldInset, ruleFieldGap, ruleFileIndent)), func() {
						for _, hit := range p.Matches {
							state := historyMatched
							if len(hit.Conflicts) > ruleFirstIndex {
								state = historyConflict
							} else if p.Added[hit.Asset] {
								state = historyExtra
							} else if p.Renamed[hit.Asset] {
								state = historyRenamed
							}
							v.historyFile(hit.Asset, state)
						}
						for _, a := range p.Missing {
							v.historyFile(a, historyMissing)
						}
						for _, a := range p.Unavailable {
							v.historyFile(a, historyUnavailable)
						}
					})
				}
			})
			ui.Show(func() bool { return running.Get() && pending.Get() != emptyString }, func() {
				ui.Row().Style(rowStyle, listRowStyle, s.Padding(dip8, dip8, dip8, dip38)).Children(func() {
					ui.Text(pending.Get).Style(flexible, bodyStyle, s.SingleLine(true)).TooltipTruncated()
					ui.Text(v.tr(keySubFetchAssets)).Style(captionStyle)
				})
			})
		})
	})
	return func() bool { return done.Get() && len(rows.Get()) > ruleFirstIndex }
}

type historyFileStatus string

const (
	historyMatched         historyFileStatus = emptyString
	historyExtra           historyFileStatus = "sub_extra"
	historyConflict        historyFileStatus = "sub_conflict"
	historyMissing         historyFileStatus = "sub_missing"
	historyUnavailable     historyFileStatus = "sub_history_unavailable"
	historyRenamed         historyFileStatus = "sub_infer_name"
	keyNameDifference                        = string(historyRenamed)
	keyExtraCount                            = "sub_more_files"
	keyMissingCount                          = "sub_less_files"
	keyUnavailableCount                      = "sub_unavailable_count"
	keySameCount                             = "sub_same_count"
	keySmartDelta                            = "sub_history_smart_delta"
	keyFewestDelta                           = "sub_history_fewest_delta"
	keyHistoryDelta                          = "sub_history_file_delta"
	keyCollapsedDelta                        = "sub_history_same_plan"
	historyReportGap                         = 2
	keyHistoryDetailsTitle                   = "sub_validation"
	keyHistoryDetails                        = "sub_validation_details"
)

func (v *desktopShell) historyFile(a github.Asset, state historyFileStatus) {
	ink := s.Palette.TextMuted
	badge := subWarn
	style := s.Of(rowStyle, listRowStyle, s.Height(ruleFileHeight), s.Padding(ruleZeroInset, ruleFieldGap))
	if state == historyExtra {
		ink = accentText
		badge = badgeStyle(accentText, navSelectionColor)
	} else if state == historyUnavailable || state == historyRenamed {
		badge = badgeStyle(ink, insetColor)
	} else if state != historyMatched {
		ink = s.Palette.Warning
	}
	ui.Row().Style(style).Children(func() {
		ui.Icon(icons.Must(iconFileText)).Style(s.Width(ruleIconSize), s.Height(ruleIconSize), s.TextColor(ink))
		ui.Text(a.Name).Style(flexible, bodyStyle, s.SingleLine(true), s.When(func() bool { return state != historyMatched }, s.TextColor(ink))).TooltipTruncated()
		if state != historyMatched {
			ui.Text(v.tr(string(state))).Style(badge)
		}
		if state == historyUnavailable {
			return
		}
		ui.Row().Style(s.Width(ruleSizeWidth), s.Justify(s.End)).Children(func() {
			ui.Text(size(a.Size)).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
		})
	})
}

func (v *desktopShell) historyReport(report *ui.Signal[[]assetmatch.HistoryDelta]) {
	ui.Row().Style(rowStyle, s.Background(insetColor), s.Padding(ruleFieldGap, ruleFieldInset), s.Radius(ruleRadius)).Children(func() {
		ui.Dynamic(func() {
			rows := report.Get()
			for _, d := range rows {
				key := keySmartDelta
				if d.Plan == assetmatch.FewestRules {
					key = keyFewestDelta
					if d.AfterRules == rows[ruleFirstIndex].AfterRules {
						key = keyCollapsedDelta
					}
				}
				ui.Column().Style(flexible, s.Gap(historyReportGap)).Children(func() {
					ui.Text(func() string { return fmt.Sprintf(v.tr(key)(), d.BeforeRules, d.AfterRules) }).Style(labelStyle, s.SingleLine(true)).TooltipTruncated()
					ui.Text(func() string {
						return fmt.Sprintf(v.tr(keyHistoryDelta)(), d.Before.Extra, d.After.Extra, d.Before.Missing, d.After.Missing)
					}).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
				})
			}
		})
	})
}

func (v *desktopShell) adjustment(r github.Release, selected []github.Asset, rows func() []github.Release, base func() assetmatch.Rule, trial *ui.Signal[*assetmatch.Rule], apply func(assetmatch.Rule)) {
	ui.Dynamic(func() {
		rule := base()
		opt, removed := assetmatch.SuggestAdjustment(r, selected, rows(), rule)
		if trial.Get() == nil && len(removed) == emptyCount {
			return
		}
		ui.Row().Style(rowStyle, s.Padding(dip8, dip12), s.Radius(dip10), s.Background(pair(hexFFEFD2, hex513917))).Children(func() {
			ui.Column().Style(flexible, s.Gap(dip3)).Children(func() {
				ui.Text(v.tr(keySubNameDelta)).Style(labelStyle)
				if trial.Get() == nil {
					message := fmt.Sprintf(v.tr(keySubAdjustWords)(), strings.Join(removed, ruleValueSeparator))
					for _, release := range rows() {
						p, _ := assetmatch.MatchSubscription(release, []assetmatch.Rule{rule}, true)
						if p.Count == emptyCount {
							message = fmt.Sprintf(v.tr(keySubAdjustVersion)(), release.Tag, strings.Join(removed, ruleValueSeparator))
							break
						}
					}
					ui.Text(message).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
				} else {
					ui.Text(fmt.Sprintf(v.tr(keySubAdjustDelta)(), v.comparisonCounts(assetmatch.Compare(r, selected, []assetmatch.Rule{rule}, true)), v.comparisonCounts(assetmatch.Compare(r, selected, []assetmatch.Rule{*trial.Get()}, true)))).Style(captionStyle)
				}
			})
			if p := trial.Get(); p != nil {
				ui.Button(v.tr(keySubAdjustCancel)).Style(subLink).OnClick(func() { trial.Set(nil) })
				ui.Button(v.tr(keySubAdjustApply)).Style(controlStyle).OnClick(func() { apply(*p) })
			} else {
				ui.Button(v.tr(keySubAdjustPreview)).Style(controlStyle).OnClick(func() { trial.Set(&opt) })
			}
		})
	})
}
