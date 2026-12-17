package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

// Only explicit generation reads official pages. Manual edits reuse the
// immutable verified snapshot for this release.
func (v *desktopShell) prepareRules(ctx context.Context, e *subEditor, source func() github.Release, one *github.Asset) {
	if e.busy.Peek() {
		return
	}
	original, cfg := source(), e.config
	e.busy.Set(true)
	e.message.Set(keySubInferReview)
	v.work(func() {
		full, err := v.app.RuleRelease(ctx, cfg, original)
		var plans []assetmatch.RuleSet
		if err == nil && one != nil {
			for _, a := range full.Assets {
				if a.Name == one.Name && (one.ID <= unsetID || one.ID == a.ID) {
					plans = assetmatch.InferRules(full, []github.Asset{a}, nil)
					break
				}
			}
		}
		v.post(func() {
			if ctx.Err() != nil {
				return
			}
			e.busy.Set(false)
			if err != nil {
				e.message.Set(keySubInferUnverified)
				v.report(err)
				return
			}
			if now := source(); now.Tag != original.Tag || now.ID != original.ID || len(full.Assets) == emptyCount || one != nil && len(plans) == emptyCount {
				e.message.Set(keySubInferSelection)
				return
			}
			e.message.Set(emptyString)
			e.verified.Set(&full)
			if len(plans) > emptyCount && plans[firstIndex].Diagnostic == emptyString {
				e.addSelection(full, plans[ruleFirstIndex].Rules)
				return
			}
			e.generate.Set(true)
		})
	})
}

func (v *desktopShell) ruleDialogHeader(title, tag string, closeDialog func()) {
	line(func() {
		ui.Text(v.tr(title)).Style(dialogTitleStyle, s.SingleLine(true)).TooltipTruncated()
		ui.Text(tag).Style(badgeStyle(accentText, navSelectionColor), s.SingleLine(true), s.MaxWidth(dip200)).TooltipTruncated()
		space()
		iconButton(iconClose, v.tr(keyDismiss), closeDialog)
	})
}

func (v *desktopShell) ruleGenerator(ctx context.Context, panel ui.Element, e *subEditor, r github.Release) {
	ctx, cancel := context.WithCancel(ctx)
	ui.OnCleanup(cancel)
	options := ui.NewSignalFunc([]assetmatch.RuleSet(nil), nil)
	feedback, notify := v.buttonResult()
	history := ui.NewSignalFunc([]github.Release(nil), nil)
	report := ui.NewSignalFunc([]assetmatch.HistoryDelta(nil), nil)
	startIndex := ruleFirstIndex
	ui.Watch(func() bool { return len(history.Get()) == ruleFirstIndex }, func(empty, _ bool) {
		if empty {
			report.Set(nil)
			notify(emptyString)
		}
	})
	chosen := map[github.Asset]*ui.Signal[bool]{}
	type assetRow struct {
		github.Asset
		arch, format string
	}
	rows := make([]assetRow, emptyCount, len(r.Assets))
	for _, a := range r.Assets {
		f := assetmatch.ParseFeatures(a.Name, r.Tag)
		rows = append(rows, assetRow{a, f.Arch, f.Format})
	}
	for _, a := range r.Assets {
		chosen[a] = ui.NewSignal(false)
	}
	closeDialog := func() { e.generate.Set(false) }
	selected := func() []github.Asset {
		var list []github.Asset
		for _, a := range r.Assets {
			if chosen[a].Get() {
				list = append(list, a)
			}
		}
		return list
	}
	panel.Style(v.readingDialog(detailMotion), s.Dynamic(func() s.Attr {
		size := v.viewport.Get()
		w, h := float32(dip820), float32(dip630)
		if len(options.Get()) == emptyCount {
			w, h = dip670, dip254+float32(min(len(r.Assets), generatorVisibleFiles))*dip42
		} else {
			// Leave room for the selected files and wrapped format tags.
			h += dip35 * float32(min(generatorExtraRows, max(emptyCount, len(selected())-generatorBaseSelection)))
		}
		w = min(w, size.Width-dip60)
		h = min(h, size.Height-dip64)
		return s.Of(s.Width(w), s.MaxWidth(w), s.Height(h), s.MaxHeight(h))
	}))
	search, ext, arch, only := ui.NewSignal(emptyString), ui.NewSignal(emptyString), ui.NewSignal(emptyString), ui.NewSignal(false)
	ui.DynamicOn(func() *assetmatch.RuleSet {
		if len(options.Get()) == emptyCount {
			return nil
		}
		return &options.Get()[firstIndex]
	}, func(preview *assetmatch.RuleSet) {
		if preview != nil {
			ctx, cancel := context.WithCancel(ctx)
			ui.OnCleanup(cancel)
			refresh := ruleRefresh{feedback: feedback, notify: notify, report: report, startIndex: startIndex, update: func(plans []assetmatch.RuleSet, active int) {
				startIndex = min(active, len(plans)-ruleSingleChoice)
				options.Set(plans)
			}}
			v.confirmRule(ctx, e, r, selected(), options.Peek(), func() {
				notify(emptyString)
				startIndex = ruleFirstIndex
				report.Set(nil)
				options.Set(nil)
			}, closeDialog, history, refresh)
			return
		}
		v.ruleDialogHeader(keySubFromAssets, r.Tag, closeDialog)
		visible := func(m assetRow) bool {
			return (!only.Get() || chosen[m.Asset].Get()) && (ext.Get() == emptyString || m.format == ext.Get()) && (arch.Get() == emptyString || arch.Get() == m.arch) && strings.Contains(strings.ToLower(m.Name), strings.ToLower(strings.TrimSpace(search.Get())))
		}
		ui.Row().Style(rowStyle, s.Gap(dip5), s.Wrap(true), subDivider).Children(func() {
			ui.TextInput(search).Placeholder(v.tr(keySubSearch)).Label(v.tr(keySubSearch)).Style(flexible, searchStyle, rulePlaceholder, s.MinWidth(dip90))
			for _, filter := range []struct {
				field *ui.Signal[string]
				label string
				value func(assetRow) string
			}{
				{ext, keySubFormats, func(m assetRow) string { return m.format }},
				{arch, keySubArches, func(m assetRow) string { return m.arch }},
			} {
				keys := []string{emptyString}
				for _, m := range rows {
					if k := filter.value(m); k != emptyString && len(k) <= ruleGeneratorCount20 && !slices.Contains(keys, k) {
						keys = append(keys, k)
					}
				}
				slices.Sort(keys)
				choiceSelect(v, filter.field, keys, filter.label, func(k string) string {
					if k == emptyString {
						return v.tr(filter.label)()
					}

					return k
				}).Style(s.Height(dip32))
			}
			ui.Checkbox(only, emptyString).Label(v.tr(keySubSelectedOnly)).Children(func() { ui.Text(v.tr(keySubSelectedOnly)).Style(captionStyle) })
			ui.Button(v.tr(keySubSelectVisible)).Style(subLink).OnClick(func() {
				for _, m := range rows {
					if visible(m) {
						chosen[m.Asset].Set(true)
					}
				}
			})
			ui.Button(v.tr(keySubClear)).Style(subLink).OnClick(func() {
				for _, flag := range chosen {
					flag.Set(false)
				}
			})
		})
		scrollView().Style(pageFill).Children(func() {
			ui.Column().Style(s.Width(s.Fill), hairline, s.Radius(dip10)).Children(func() {
				for _, m := range rows {
					ui.Row().Hidden(func() bool { return !visible(m) }).Style(rowStyle, listRowStyle, s.Height(dip41), s.Padding(dip0, dip10), s.When(chosen[m.Asset].Get, s.Background(navSelectionColor))).Children(func() {
						ui.Checkbox(chosen[m.Asset], emptyString).Label(m.Name).Style(flexible, s.Padding(dip4, dip0)).Children(func() {
							ui.Text(m.Name).Style(flexible, bodyStyle, s.SingleLine(true)).TooltipTruncated()
						})
						label := m.arch
						if label == emptyString {
							label = m.format
						}
						if label != emptyString {
							ui.Text(label).Style(badgeStyle(s.Palette.TextMuted, insetColor), s.MaxWidth(dip116)).TooltipTruncated()
						}
						ui.Text(size(m.Size)).Style(captionStyle, s.Width(dip68))
					})
				}
			})
		})
		running := ui.NewSignal(false)
		ui.Row().Style(rowStyle, s.Background(navSelectionColor), s.Padding(dip8, dip12), s.Radius(dip9)).Children(func() {
			ui.Text(func() string {
				list := selected()
				if running.Get() {
					return v.tr(keySubInferring)()
				}
				var total int64
				for _, a := range list {
					total += a.Size
				}
				return fmt.Sprintf(v.tr(keySubSelection)(), len(list), len(rows), size(total))
			}).Style(flexible, labelStyle, s.TextColor(accentText))
		})
		ui.Row().Style(rowStyle, subDivider).Children(func() {
			space()
			ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(closeDialog)
			ui.Button(v.tr(keySubGenerate)).Style(primaryStyle).Disabled(func() bool { return running.Get() || len(selected()) == emptyCount }).OnClick(func() {
				list := selected()
				running.Set(true)
				v.work(func() {
					// Preserve the original proposals as the baseline when reselecting.
					// Cached releases remain available to the explicit history action.
					generated := assetmatch.InferRules(r, list, nil)
					v.post(func() {
						if ctx.Err() != nil || !e.generate.Peek() {
							return
						}
						running.Set(false)
						if slices.Equal(selected(), list) {
							options.Set(generated)
						}
					})
				})
			})
		})
	})
}

const (
	generatorBaseSelection = 2
	generatorExtraRows     = 8
	generatorVisibleFiles  = 12
	ruleGeneratorCount20   = 20
)
