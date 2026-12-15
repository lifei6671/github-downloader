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

func speedValue(n int64) string {
	if n == 0 {
		return emptyString
	}
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(float64(n)/(1<<20), 'f', 3, 64), zeroText), dot)
}

func parseSpeed(input string) (int64, bool) {
	raw := strings.TrimSpace(input)
	_, fraction, _ := strings.Cut(raw, dot)
	if len(fraction) > 3 || strings.Trim(raw, decimalChars) != emptyString {
		return 0, false
	}
	mib, err := strconv.ParseFloat(raw, 64)
	n := math.Round(mib * (1 << 20))
	if err != nil || n < 1024 || n >= 1<<63 {
		return 0, false
	}
	return int64(n), true
}

func (v *desktopShell) speedLimitRow() {
	const custom int64 = -1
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
		case 0:
			return v.tr(keyUnlimited)()
		case custom:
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
			if limit() == 0 {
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
		presets := []int64{0, 2 << 20, 5 << 20, 10 << 20}
		sel := choiceTrigger(v, selected, keySpeedLimit, label)
		// Keep the actual rate in the trigger so choosing Custom again reopens the editor.
		choicePopup(sel, append(presets, custom), label, func() int64 {
			if n := limit(); slices.Contains(presets, n) {
				return n
			}
			return custom
		})
		picker := sel.Trigger.Style(s.Background(insetColor)).Hidden(editing).Disabled(v.saving)
		picker.OnChange(func() {
			n := selected.Peek()
			selected.Set(limit())
			if n == custom {
				input.Set(speedValue(limit()))
				editing.Set(true)
				return
			}
			apply(n)
		})
		ui.Show(editing.Get, func() {
			cancel := func() { editing.Set(false); picker.Focus() }
			ui.Shortcut(0, ui.KeyEscape, cancel)
			save := func() {
				if n, ok := parseSpeed(input.Peek()); ok && !v.saving.Peek() {
					apply(n)
				}
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Shrink(0)).Children(func() {
				ui.Row().Style(searchStyle, s.Width(144), s.Align(s.Center), s.Gap(4), s.Dynamic(func() s.Attr {
					if invalid() {
						return s.BorderColor(s.Palette.Danger)
					}
					return s.BorderColor(accentText)
				})).Children(func() {
					field := ui.TextInput(input).Placeholder(v.tr(keySpeedPlaceholder)).OnTextKey(formKeys(save, nil))
					field.SetTextSelection(0, len(input.Peek())).Label(v.tr(keySpeedCustom)).Disabled(v.saving).Style(flexible, s.FontSize(12), s.Height(28), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(float32(0))).AutoFocus()
					ui.Text(v.tr(keySpeedUnit)).Style(captionStyle)
				})
				v.ioButton(v.tr(keySpeedApply), save).Style(primaryStyle, s.FontSize(12)).Disabled(func() bool { return v.saving.Get() || input.Get() == emptyString || invalid() })
				ui.Button(v.tr(keyCancel)).Style(settingsAction).Disabled(v.saving).OnClick(cancel)
			})
		})
	})
}
