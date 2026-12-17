package ui

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	ruleValueSeparator = ", "
	ruleFieldGap       = 6
	ruleGroupGap       = 12
	ruleFieldHeight    = 34
	ruleFieldInset     = 10
	ruleMenuWidth      = 208
	ruleMenuHeight     = 316
	ruleIconSize       = 16
	ruleRowHeight      = 38
	ruleFileHeight     = 32
	ruleSizeWidth      = 80
	ruleFileIndent     = 32
	ruleRadius         = 8
	ruleZeroInset      = 0
	ruleFirstIndex     = 0
	ruleSingleChoice   = 1
	ruleValuePrefix    = "sub_value_"
	ruleValueAMD64     = "amd64"
	ruleValueARM64     = "arm64"
	keyRuleOS          = "sub_os"
	keyRuleArch        = "sub_arch"
	keyRuleBuild       = "sub_build"
	keyRuleFeatures    = "sub_features"
	keyRuleAny         = "sub_infer_any"
	keyRulePattern     = "sub_pattern_optional"
	keyRulePatternHint = "sub_pattern_hint"
	keyRulePatternHelp = "sub_pattern_help"
)

var rulePlaceholder = s.PlaceholderColor(pair(hex858DA4, hexA3ABC0))

func (v *desktopShell) conditionName(value string) string {
	switch value {
	case systemLinux, systemWindows, systemDarwin, ruleValueAMD64, ruleValueARM64:
		return v.tr(prefixRelease + value)()
	}
	return v.tr(ruleValuePrefix + value)()
}

func (v *desktopShell) conditionNames(values []string) []string {
	labels := make([]string, len(values))
	for i, value := range values {
		labels[i] = v.conditionName(value)
	}
	return labels
}

func (v *desktopShell) conditionSummary(value string) string {
	return strings.Join(v.conditionNames(assetmatch.Keywords(value)), ruleValueSeparator)
}

func (v *desktopShell) ruleConditions(f *ruleFields, busy func() bool, changed func()) {
	show := f.conditionsOpen
	ui.Button(emptyString).Label(v.tr(keyRuleFeatures)).Expanded(show.Get).Style(quietButtonStyle, rowStyle, s.Width(s.Fill), s.Padding(ruleFieldGap)).OnClick(func() { show.Set(!show.Peek()) }).Children(func() {
		disclosureArrow(show.Get)
		ui.Text(v.tr(keyRuleFeatures)).Style(captionStyle, s.TextColor(accentText))
		ui.Show(func() bool { return !show.Get() }, func() {
			ui.Text(func() string {
				var labels []string
				for _, field := range []*ui.Signal[string]{f.os, f.arch, f.build} {
					if field.Get() != emptyString {
						labels = append(labels, v.conditionSummary(field.Get()))
					}
				}
				if f.pattern.Get() != emptyString {
					labels = append(labels, f.pattern.Get())
				}
				return strings.Join(labels, spacedSlash)
			}).Style(flexible, captionStyle, s.SingleLine(true)).TooltipTruncated()
		})
		space()
	})
	// Animate an explicit toggle, never the initial layout of a selected tab.
	ui.Column().Style(s.Width(s.Fill), s.Shrink(dip0), foldTransition, s.Collapse(func() bool { return !show.Get() }),
		s.Gap(ruleGroupGap), s.Padding(ruleFieldGap, ruleZeroInset)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(ruleGroupGap)).Children(func() {
			for _, item := range []struct {
				label string
				d     assetmatch.Dimension
				field *ui.Signal[string]
			}{
				{keyRuleOS, assetmatch.OperatingSystem, f.os}, {keyRuleArch, assetmatch.Architecture, f.arch}, {keyRuleBuild, assetmatch.BuildType, f.build},
			} {
				ui.Column().Style(flexible, s.Gap(ruleFieldGap)).Children(func() {
					ui.Text(v.tr(item.label)).Style(captionStyle)
					v.conditionPicker(item.label, item.field, item.d.Choices(), busy, changed)
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(ruleFieldGap)).Children(func() {
			ui.Text(v.tr(keyRulePattern)).Style(captionStyle).Tooltip(v.tr(keyRulePatternHelp))
			ui.TextInput(f.pattern).Placeholder(v.tr(keyRulePatternHint)).Label(v.tr(keyRulePattern)).Tooltip(v.tr(keyRulePatternHelp)).Style(searchStyle, s.Width(s.Fill), s.Height(ruleFieldHeight), rulePlaceholder).Disabled(busy).OnChange(changed)
		})
	})
}

func (v *desktopShell) conditionPicker(label string, field *ui.Signal[string], choices []string, busy func() bool, changed func()) {
	open := ui.NewSignal(false)
	summary := func() string {
		if field.Get() == emptyString {
			return v.tr(keyRuleAny)()
		}
		return v.conditionSummary(field.Get())
	}
	trigger := ui.Button(emptyString).Label(v.tr(label)).Expanded(open.Get).Disabled(busy).Style(
		quietButtonStyle, rowStyle, recessed, s.Width(s.Fill), s.Height(ruleFieldHeight), s.Padding(ruleZeroInset, ruleFieldInset), s.Radius(ruleRadius), s.When(open.Get, s.BorderColor(accentText)),
	).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		ui.Text(summary).Style(flexible, bodyStyle, s.SingleLine(true), s.When(func() bool { return field.Get() == emptyString }, s.TextColor(s.Palette.TextMuted))).TooltipTruncated()
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(ruleIconSize), s.Height(ruleIconSize), s.TextColor(s.Palette.TextMuted))
	})
	ui.Popover(trigger, open, func(panel ui.Element) {
		menuScroll(glassMenuPanel(panel)).Style(s.Width(ruleMenuWidth), s.MaxHeight(ruleMenuHeight), s.Overflow(s.Scroll))
		for _, value := range append([]string{emptyString}, choices...) {
			title := func() string {
				if value == emptyString {
					return v.tr(keyRuleAny)()
				}
				return v.conditionName(value)
			}
			selected := func() bool {
				if value == emptyString {
					return field.Get() == emptyString
				}
				return slices.Contains(assetmatch.Keywords(field.Get()), value)
			}
			ui.Button(emptyString).Label(title).AccessSelected(selected).Style(quietButtonStyle, menuItemStyle, s.Width(s.Fill), s.When(selected, s.Background(navSelectionColor))).OnClick(func() {
				words := assetmatch.Keywords(field.Peek())
				if value == emptyString {
					words = nil
				} else if i := slices.Index(words, value); i >= ruleFirstIndex {
					words = slices.Delete(words, i, i+ruleSingleChoice)
				} else {
					words = append(words, value)
				}
				field.Set(strings.Join(words, ruleValueSeparator))
				changed()
			}).Children(func() {
				ui.Text(title).Style(flexible, bodyStyle, s.When(selected, s.TextColor(accentText)))
				ui.Show(selected, menuCheck)
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: ruleFieldGap})
}
