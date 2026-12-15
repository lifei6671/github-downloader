package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

var categoryIcons = []struct{ name, label string }{
	{iconFolder, keyCatFolder}, {iconStar, keyCatStar}, {iconBox3, keyCatBox}, {iconCheckboxCircle, keyCatCheck},
	{iconFileText, keyCatFile}, {"book-open", keyCatBook}, {"calendar-schedule", keyCatCalendar}, {iconTime, keyCatClock},
	{iconCodeSSlash, keyCatCode}, {iconTerminal, keyCatTerminal}, {"git-branch", keyCatGit}, {"github", keyCatGitHub},
	{"bug", keyCatBug}, {"database-2", keyCatDatabase}, {iconServer, keyCatServer}, {"robot-2", keyCatAI},
	{iconRouter, keyCatRouter}, {"global", keyCatBrowser}, {"wifi", keyCatWiFi}, {"cloud", keyCatCloud},
	{keyDownload, keyCatDownload}, {"arrow-left-right", keyCatTransfer}, {"chat-3", keyCatChat}, {"mail", keyCatMail},
	{iconSettings3, keyCatSettings}, {"tools", keyCatTools}, {"computer", keyCatComputer}, {"cpu", keyCatCPU},
	{"hard-drive-2", keyCatDisk}, {"speed-up", keyCatPerformance}, {iconShieldCheck, keyCatShield}, {"key-2", keyCatPassword},
	{iconFocus3, keyCatFocus}, {iconPalette, keyCatPalette}, {"image", keyCatImage}, {"camera", keyCatCamera},
	{"movie-2", keyCatMovie}, {iconPlay, keyCatPlay}, {"music-2", keyCatMusic}, {"gamepad", keyCatGames},
	{"file-zip", keyCatArchive}, {"file-pdf-2", keyCatPDF}, {iconClipboard, keyCatClipboard}, {iconSearch, keyCatSearch},
	{"windows", keyCatWindows}, {"apple", keyCatApple}, {"android", keyCatAndroid}, {"ubuntu", keyCatUbuntu},
}

var categoryColors = []struct {
	name, label string
	ink         s.Color
}{
	{"", keyCategoryDefault, s.Palette.TextMuted},
	{"blue", keyCategoryBlue, accentText},
	{"teal", keyCategoryTeal, pair("#0D8D82", "#0BD8B6")},
	{"green", keyCategoryGreen, pair("#218358", "#3DD68C")},
	{"orange", keyCategoryOrange, pair("#C24E00", "#FFA057")},
	{"pink", keyCategoryPink, pair("#CD1D8D", "#FF8DCC")},
	{"purple", keyCategoryPurple, pair("#8145B5", "#D19DFF")},
}

// Only resolve local assets that the picker offers, even for older databases.
func categorySymbol(name string) string {
	for _, icon := range categoryIcons {
		if icon.name == name {
			return name
		}
	}
	return iconFolder
}

func categoryInk(name string) s.Color {
	if strings.HasPrefix(name, "#") {
		if ink, err := s.ParseHex(name); err == nil && ink.A > 0 {
			return ink
		}
	}
	for _, color := range categoryColors {
		if color.name == name {
			return color.ink
		}
	}
	return s.Palette.TextMuted
}

// The selected and pressed surfaces are the closest to the foreground.
// Adjust the displayed glyph only, keeping the user's swatch and saved value.
func categoryGlyph(t *ui.Theme, color s.Color) s.Color {
	ink := t.Resolve(color)
	alpha := float32(ink.A) / 255
	ink.A = 255
	if alpha < 1 {
		ink = t.Surface.Mix(ink, alpha)
	}
	pressed, selected := categoryLuminance(t.SurfacePressed), categoryLuminance(t.Resolve(navSelectionColor))
	base := min(pressed, selected) + .05
	if t.Dark {
		base = max(pressed, selected) + .05
	}
	for i := 0; i < 10; i++ {
		candidate := ink.Mix(t.Text, float32(i)/10)
		ratio := (categoryLuminance(candidate) + .05) / base
		if ratio >= 3 || ratio <= 1.0/3 {
			return candidate
		}
	}
	return t.Text
}

func categoryLuminance(color s.Color) float64 {
	linear := func(n uint8) float64 {
		c := float64(n) / 255
		if c <= .04045 {
			return c / 12.92
		}
		return math.Pow((c+.055)/1.055, 2.4)
	}
	return .2126*linear(color.R) + .7152*linear(color.G) + .0722*linear(color.B)
}

func (a *categoryUI) iconInk(ink s.Color) s.Attr {
	return s.TextColor(categoryGlyph(a.v.window.Theme(), ink))
}

// The icon is the anchor both in the navigation and in a name editor.
// Draft changes stay local until the user confirms the category name.
func (a *categoryUI) appearanceButton(open *ui.Signal[bool], current func() store.Category, draft *ui.Signal[store.Category]) {
	v := a.v
	label := func() string {
		if draft != nil {
			return v.tr(keyCategoryAppearance)()
		}
		return fmt.Sprintf(v.tr(keyCategoryEditIcon)(), current().Name)
	}
	anchor := iconControl(label, func() { open.Set(!open.Peek()) }).Style(s.Width(28), s.Height(28), s.Radius(8), s.Padding(5), s.Dynamic(func() s.Attr {
		style := a.iconInk(categoryInk(current().Color))
		if open.Get() {
			return s.Of(s.Background(navSelectionColor), style)
		}
		return style
	})).Children(func() {
		ui.Icon(func() *ui.SVG { return icons.Must(categorySymbol(current().Icon)) }).Style(s.Width(17), s.Height(17))
	})
	ui.Popover(anchor, open, func(panel ui.Element) {
		panel.Style(s.Width(309), s.Padding(10, 12), s.Gap(4), hairline, s.Radius(14), s.Background(s.Palette.Surface))
		failed := ui.NewSignal(false)
		apply := func(c store.Category) {
			if draft != nil {
				draft.Set(c)
				return
			}
			failed.Set(false)
			a.save(c, func(store.Category) {}, func(error) {
				if open.Peek() {
					failed.Set(true)
				} else {
					v.alert(v.tr(keyCategoryFailed)())
				}
			})
		}
		selected := func(on func() bool) s.Attr {
			return s.Dynamic(func() s.Attr {
				if on() {
					return s.Of(s.Background(navSelectionColor), hairline, s.BorderColor(accentText))
				}
				return s.Of()
			})
		}
		symbol := ui.NewMemo(func() string { return categorySymbol(current().Icon) })
		ui.Text(v.tr(keyCategoryIcon)).Style(captionStyle, s.Margin(0, 4))
		for row := range slices.Chunk(categoryIcons, 8) {
			ui.Row().Style(rowStyle, s.Gap(4)).Children(func() {
				for _, icon := range row {
					active := func() bool { return symbol.Get() == icon.name }
					iconButton(icon.name, v.tr(icon.label), func() {
						if active() {
							return
						}
						c := current()
						c.Icon = icon.name
						apply(c)
					}).Style(s.Width(32), s.Height(30), s.Padding(6), s.Radius(8), selected(active), s.Dynamic(func() s.Attr {
						if !active() {
							return s.TextColor(s.Palette.TextMuted)
						}
						return a.iconInk(categoryInk(current().Color))
					})).Disabled(a.busy)
				}
			})
		}
		ui.Text(v.tr(keyCategoryColor)).Style(captionStyle, s.Margin(4, 4, 0))
		ui.Row().Style(rowStyle, s.Gap(4)).Children(func() {
			for _, opt := range categoryColors {
				active := func() bool { return current().Color == opt.name }
				iconControl(v.tr(opt.label), func() {
					if active() {
						return
					}
					c := current()
					c.Color = opt.name
					apply(c)
				}).Style(s.Width(32), s.Height(30), s.Padding(5), s.Radius(8), selected(active)).Disabled(a.busy).Children(func() {
					ui.Box().Style(s.Width(17), s.Height(17), s.Radius(9), s.Background(opt.ink))
				})
			}
			a.customColor(current, apply, selected(func() bool { return strings.HasPrefix(current().Color, "#") }))
		})
		ui.Show(failed.Get, func() { ui.Text(v.tr(keyCategoryFailed)).Style(captionStyle, s.TextColor(s.Palette.Danger)) })
	}, ui.Placement{Side: ui.SideBottom, Offset: 5})
}

// The picker edits a temporary color. Only Apply writes to the category,
// so moving the hue or opacity slider never streams writes to SQLite.
func (a *categoryUI) customColor(current func() store.Category, apply func(store.Category), selected s.Attr) {
	v := a.v
	open := ui.NewSignal(false)
	trigger := iconControl(v.tr(keyCategoryCustomColor), func() { open.Set(!open.Peek()) }).Style(
		s.Width(32), s.Height(30), s.Padding(4), s.Radius(8), selected,
	).Disabled(a.busy).Children(func() {
		ui.Box().Style(s.Width(20), s.Height(20), s.Radius(10), ui.GradientFill(categoryColorWheel), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Box().Style(s.Width(14), s.Height(14), s.Radius(7), s.Background(s.Palette.Surface), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Show(func() bool { return strings.HasPrefix(current().Color, "#") }, func() {
					ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Dynamic(func() s.Attr { return s.Background(categoryInk(current().Color)) }))
				}, func() { ui.Icon(icons.Must(iconAdd)).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Text)) })
			})
		})
	})
	ui.Popover(trigger, open, func(panel ui.Element) {
		panel.Style(s.Width(265), s.Padding(12), s.Gap(10), hairline, s.Radius(14), s.Background(s.Palette.Surface))
		color := ui.NewSignal(v.window.Theme().Resolve(categoryInk(current().Color)))
		line(func() {
			ui.Icon(icons.Must(categorySymbol(current().Icon))).Style(s.Width(20), s.Height(20), s.Radius(4), s.Dynamic(func() s.Attr { return a.iconInk(color.Get()) }))
			ui.Text(v.tr(keyCategoryCustomColor)).Style(labelStyle)
		})
		ui.ColorPicker(color)
		line(func() {
			space()
			dialogActions(func() {
				ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { open.Set(false) })
			}, func() {
				ui.Button(v.tr(keyCategoryApplyColor)).Style(primaryStyle).Disabled(func() bool { return a.busy.Get() || color.Get().A == 0 }).OnClick(func() {
					c := current()
					ink := color.Peek()
					c.Color = fmt.Sprintf("#%02X%02X%02X", ink.R, ink.G, ink.B)
					if ink.A != 255 {
						c.Color += fmt.Sprintf("%02X", ink.A)
					}
					open.Set(false)
					if c.Color != current().Color {
						apply(c)
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 20})
}

var categoryColorWheel = ui.ConicGradient{Stops: []ui.GradientStop{
	{Color: s.Hex("#E5484D"), At: 0}, {Color: s.Hex("#F76B15"), At: .13},
	{Color: s.Hex("#FFE629"), At: .25}, {Color: s.Hex("#30A46C"), At: .4},
	{Color: s.Hex("#00A2C7"), At: .55}, {Color: s.Hex("#0090FF"), At: .65},
	{Color: s.Hex("#8E4EC6"), At: .8}, {Color: s.Hex("#D6409F"), At: .9},
	{Color: s.Hex("#E5484D"), At: 1},
}}
