package ui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const customSpeedLimit int64 = -1

func speedValue(n int64) string {
	if n == firstIndex {
		return emptyString
	}
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(float64(n)/(bitUnit<<mibShift), fixedPointFormat, speedPrecision, floatBits), zeroText), dot)
}

func parseSpeed(input string) (int64, bool) {
	raw := strings.TrimSpace(input)
	_, fraction, _ := strings.Cut(raw, dot)
	if len(fraction) > speedPrecision || strings.Trim(raw, decimalChars) != emptyString {
		return unlimitedSpeed, false
	}
	mib, err := strconv.ParseFloat(raw, floatBits)
	n := math.Round(mib * (bitUnit << mibShift))
	if err != nil || n < minSpeedBytes || n >= bitUnit<<signedMagnitudeBits {
		return unlimitedSpeed, false
	}
	return int64(n), true
}

func (v *desktopShell) speedLimitRow() {
	limit := func() int64 { return v.prefs.Get().MaxBytesPerSecond }
	selected := ui.NewSignal(limit())
	editing := ui.NewSignal(false)
	input := ui.NewSignal(emptyString)
	ui.Watch(limit, func(n, _ int64) {
		selected.Set(n)
		editing.Set(false)
	})
	ui.Watch(func() bool { return v.page.Get() == pageSettings && v.settingsTab.Get() == keyDownloadPrefs }, func(visible, _ bool) {
		if !visible {
			editing.Set(false)
		}
	})
	label := func(n int64) string {
		switch n {
		case unlimitedSpeed:
			return v.tr(keyUnlimited)()
		case customSpeedLimit:
			return v.tr(keySpeedCustom)()
		default:
			return speedValue(n) + singleSpace + v.tr(keySpeedUnit)()
		}
	}
	invalid := func() bool {
		raw := input.Get()
		_, ok := parseSpeed(raw)
		return raw != emptyString && !ok
	}
	hint := func() string {
		if editing.Get() {
			if invalid() {
				return v.tr(keySpeedInvalid)()
			}
			if limit() == unlimitedSpeed {
				return v.tr(keySpeedNoLimit)()
			}
			return fmt.Sprintf(v.tr(keySpeedCurrent)(), label(limit()))
		}
		return v.tr(keySpeedHint)()
	}
	apply := func(n int64) {
		p := v.prefs.Peek()
		if p.MaxBytesPerSecond == n {
			editing.Set(false)
			return
		}
		p.MaxBytesPerSecond = n
		v.savePreferences(p)
	}
	v.preferenceRow(keySpeedLimit, hint, func() {
		presets := []int64{unlimitedSpeed, lowPresetMiB << mibShift, midPresetMiB << mibShift, highPresetMiB << mibShift}
		sel := choiceTrigger(v, selected, keySpeedLimit, label)
		// Keep the actual rate in the trigger so choosing Custom again reopens the editor.
		choicePopup(sel, append(presets, customSpeedLimit), label, func() int64 {
			if n := limit(); slices.Contains(presets, n) {
				return n
			}
			return customSpeedLimit
		})
		picker := sel.Trigger.Style(s.Background(insetColor)).Hidden(editing).Disabled(v.saving)
		picker.OnChange(func() {
			n := selected.Peek()
			selected.Set(limit())
			if n == customSpeedLimit {
				input.Set(speedValue(limit()))
				editing.Set(true)
				return
			}
			apply(n)
		})
		ui.Show(editing.Get, func() {
			cancel := func() { editing.Set(false); picker.Focus() }
			ui.Shortcut(noModifiers, ui.KeyEscape, cancel)
			save := func() {
				if n, ok := parseSpeed(input.Peek()); ok && !v.saving.Peek() {
					apply(n)
				}
			}
			ui.Row().Style(s.Gap(speedFieldGap), s.Align(s.Center), s.Shrink(dip0)).Children(func() {
				ui.Row().Style(searchStyle, s.Width(speedInputWidth), s.Align(s.Center), s.Gap(speedFieldPadding), s.Dynamic(func() s.Attr {
					if invalid() {
						return s.BorderColor(s.Palette.Danger)
					}
					return s.BorderColor(accentText)
				})).Children(func() {
					field := ui.TextInput(input).Placeholder(v.tr(keySpeedPlaceholder)).OnTextKey(formKeys(save, nil))
					field.SetTextSelection(firstIndex, len(input.Peek())).Label(v.tr(keySpeedCustom)).Disabled(v.saving).Style(flexible, s.FontSize(speedLabelSize), s.Height(speedRowHeight), s.Padding(dip0), s.Background(s.Transparent), s.BorderWidth(float32(dip0))).AutoFocus()
					ui.Text(v.tr(keySpeedUnit)).Style(captionStyle)
				})
				v.ioButton(v.tr(keySpeedApply), save).Style(primaryStyle, s.FontSize(speedFontSize)).Disabled(func() bool { return v.saving.Get() || input.Get() == emptyString || invalid() })
				ui.Button(v.tr(keyCancel)).Style(settingsAction).Disabled(v.saving).OnClick(cancel)
			})
		})
	})
}

const (
	fixedPointFormat    = 'f'
	floatBits           = 64
	highPresetMiB       = 10
	lowPresetMiB        = 2
	midPresetMiB        = 5
	minSpeedBytes       = 1024
	signedMagnitudeBits = 63
	speedFieldGap       = 6
	speedFieldPadding   = 4
	speedFontSize       = 12
	speedInputWidth     = 144
	speedLabelSize      = 12
	speedPrecision      = 3
	speedRowHeight      = 28
)
