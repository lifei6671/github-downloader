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
	{iconFileText, keyCatFile}, {iconBookOpen, keyCatBook}, {iconCalendarSchedule, keyCatCalendar}, {iconTime, keyCatClock},
	{iconCodeSSlash, keyCatCode}, {iconTerminal, keyCatTerminal}, {iconGitBranch, keyCatGit}, {iconGitHub, keyCatGitHub},
	{iconBug, keyCatBug}, {iconDatabase2, keyCatDatabase}, {iconServer, keyCatServer}, {iconRobot2, keyCatAI},
	{iconRouter, keyCatRouter}, {iconGlobal, keyCatBrowser}, {iconWifi, keyCatWiFi}, {iconCloud, keyCatCloud},
	{keyDownload, keyCatDownload}, {iconArrowLeftRight, keyCatTransfer}, {iconChat3, keyCatChat}, {iconMail, keyCatMail},
	{iconSettings3, keyCatSettings}, {iconTools, keyCatTools}, {iconComputer, keyCatComputer}, {iconCPU, keyCatCPU},
	{iconHardDrive2, keyCatDisk}, {iconSpeedUp, keyCatPerformance}, {iconShieldCheck, keyCatShield}, {iconKey2, keyCatPassword},
	{iconFocus3, keyCatFocus}, {iconPalette, keyCatPalette}, {iconImage, keyCatImage}, {iconCamera, keyCatCamera},
	{iconMovie2, keyCatMovie}, {iconPlay, keyCatPlay}, {iconMusic2, keyCatMusic}, {iconGamepad, keyCatGames},
	{iconFileZip, keyCatArchive}, {iconFilePDF2, keyCatPDF}, {iconClipboard, keyCatClipboard}, {iconSearch, keyCatSearch},
	{iconWindows, keyCatWindows}, {iconApple, keyCatApple}, {iconAndroid, keyCatAndroid}, {iconUbuntu, keyCatUbuntu},
}

var categoryColors = []struct {
	name, label string
	ink         s.Color
}{
	{emptyString, keyCategoryDefault, s.Palette.TextMuted},
	{colorBlue, keyCategoryBlue, accentText},
	{colorTeal, keyCategoryTeal, pair(tealLightHex, tealDarkHex)},
	{colorGreen, keyCategoryGreen, pair(greenLightHex, greenDarkHex)},
	{colorOrange, keyCategoryOrange, pair(orangeLightHex, orangeDarkHex)},
	{colorPink, keyCategoryPink, pair(pinkLightHex, pinkDarkHex)},
	{colorPurple, keyCategoryPurple, pair(purpleLightHex, purpleDarkHex)},
}

// The two extra preset glyphs are embedded locally with the market artwork.
func categorySymbol(name string) string {
	if name == iconEdit || name == iconFolderTransfer {
		return name
	}
	for _, icon := range categoryIcons {
		if icon.name == name {
			return name
		}
	}
	return iconFolder
}

func categoryInk(name string) s.Color {
	if ink, ok := marketInks[marketHue(name)]; ok {
		return ink
	}
	if strings.HasPrefix(name, hashSign) {
		if ink, err := s.ParseHex(name); err == nil && ink.A > transparentAlpha {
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
	alpha := float32(ink.A) / colorChannelMax
	ink.A = colorChannelMax
	if alpha < fullOpacity {
		ink = t.Surface.Mix(ink, alpha)
	}
	pressed, selected := categoryLuminance(t.SurfacePressed), categoryLuminance(t.Resolve(navSelectionColor))
	base := min(pressed, selected) + contrastOffset
	if t.Dark {
		base = max(pressed, selected) + contrastOffset
	}
	for i := firstIndex; i < contrastSteps; i++ {
		candidate := ink.Mix(t.Text, float32(i)/contrastSteps)
		ratio := (categoryLuminance(candidate) + contrastOffset) / base
		if ratio >= minimumContrast || ratio <= fullLuminance/minimumContrast {
			return candidate
		}
	}
	return t.Text
}

func categoryLuminance(color s.Color) float64 {
	linear := func(n uint8) float64 {
		c := float64(n) / colorChannelMax
		if c <= srgbThreshold {
			return c / srgbLinearScale
		}
		return math.Pow((c+srgbOffset)/srgbScale, srgbExponent)
	}
	return redWeight*linear(color.R) + greenWeight*linear(color.G) + blueWeight*linear(color.B)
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
	anchor := iconControl(label, func() { open.Set(!open.Peek()) }).Style(s.Width(dip28), s.Height(dip28), s.Radius(dip8), s.Padding(dip5), s.Dynamic(func() s.Attr {
		style := a.iconInk(categoryInk(current().Color))
		if open.Get() {
			return s.Of(s.Background(navSelectionColor), style)
		}
		return style
	})).Children(func() {
		ui.Icon(func() *ui.SVG { return icons.Must(categorySymbol(current().Icon)) }).Style(s.Width(dip17), s.Height(dip17))
	})
	ui.Popover(anchor, open, func(panel ui.Element) {
		panel.Style(s.Width(dip309), s.Padding(dip10, dip12), s.Gap(dip4), hairline, s.Radius(dip14), s.Background(s.Palette.Surface))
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
		ui.Text(v.tr(keyCategoryIcon)).Style(captionStyle, s.Margin(dip0, dip4))
		for row := range slices.Chunk(categoryIcons, dip8) {
			ui.Row().Style(rowStyle, s.Gap(dip4)).Children(func() {
				for _, icon := range row {
					active := func() bool { return symbol.Get() == icon.name }
					iconButton(icon.name, v.tr(icon.label), func() {
						if active() {
							return
						}
						c := current()
						c.Icon = icon.name
						apply(c)
					}).Style(s.Width(dip32), s.Height(dip30), s.Padding(dip6), s.Radius(dip8), selected(active), s.Dynamic(func() s.Attr {
						if !active() {
							return s.TextColor(s.Palette.TextMuted)
						}
						return a.iconInk(categoryInk(current().Color))
					})).Disabled(a.busy)
				}
			})
		}
		ui.Text(v.tr(keyCategoryColor)).Style(captionStyle, s.Margin(dip4, dip4, dip0))
		ui.Row().Style(rowStyle, s.Gap(dip4)).Children(func() {
			for _, opt := range categoryColors {
				active := func() bool { return current().Color == opt.name }
				iconControl(v.tr(opt.label), func() {
					if active() {
						return
					}
					c := current()
					c.Color = opt.name
					apply(c)
				}).Style(s.Width(dip32), s.Height(dip30), s.Padding(dip5), s.Radius(dip8), selected(active)).Disabled(a.busy).Children(func() {
					ui.Box().Style(s.Width(dip17), s.Height(dip17), s.Radius(dip9), s.Background(opt.ink))
				})
			}
			a.customColor(current, apply, selected(func() bool { return strings.HasPrefix(current().Color, hashSign) }))
		})
		ui.Show(failed.Get, func() { ui.Text(v.tr(keyCategoryFailed)).Style(captionStyle, s.TextColor(s.Palette.Danger)) })
	}, ui.Placement{Side: ui.SideBottom, Offset: dip5})
}

// The picker edits a temporary color. Only Apply writes to the category,
// so moving the hue or opacity slider never streams writes to SQLite.
func (a *categoryUI) customColor(current func() store.Category, apply func(store.Category), selected s.Attr) {
	v := a.v
	open := ui.NewSignal(false)
	trigger := iconControl(v.tr(keyCategoryCustomColor), func() { open.Set(!open.Peek()) }).Style(
		s.Width(dip32), s.Height(dip30), s.Padding(dip4), s.Radius(dip8), selected,
	).Disabled(a.busy).Children(func() {
		ui.Box().Style(s.Width(dip20), s.Height(dip20), s.Radius(dip10), ui.GradientFill(categoryColorWheel), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Box().Style(s.Width(dip14), s.Height(dip14), s.Radius(dip7), s.Background(s.Palette.Surface), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Show(func() bool { return strings.HasPrefix(current().Color, hashSign) }, func() {
					ui.Box().Style(s.Width(dip12), s.Height(dip12), s.Radius(dip6), s.Dynamic(func() s.Attr { return s.Background(categoryInk(current().Color)) }))
				}, func() {
					ui.Icon(icons.Must(iconAdd)).Style(s.Width(dip12), s.Height(dip12), s.TextColor(s.Palette.Text))
				})
			})
		})
	})
	ui.Popover(trigger, open, func(panel ui.Element) {
		panel.Style(s.Width(dip265), s.Padding(dip12), s.Gap(dip10), hairline, s.Radius(dip14), s.Background(s.Palette.Surface))
		color := ui.NewSignal(v.window.Theme().Resolve(categoryInk(current().Color)))
		line(func() {
			ui.Icon(icons.Must(categorySymbol(current().Icon))).Style(s.Width(dip20), s.Height(dip20), s.Radius(dip4), s.Dynamic(func() s.Attr { return a.iconInk(color.Get()) }))
			ui.Text(v.tr(keyCategoryCustomColor)).Style(labelStyle)
		})
		ui.ColorPicker(color)
		line(func() {
			space()
			dialogActions(func() {
				ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { open.Set(false) })
			}, func() {
				ui.Button(v.tr(keyCategoryApplyColor)).Style(primaryStyle).Disabled(func() bool { return a.busy.Get() || color.Get().A == transparentAlpha }).OnClick(func() {
					c := current()
					ink := color.Peek()
					c.Color = fmt.Sprintf(rgbFormat, ink.R, ink.G, ink.B)
					if ink.A != colorChannelMax {
						c.Color += fmt.Sprintf(hexByteFormat, ink.A)
					}
					open.Set(false)
					if c.Color != current().Color {
						apply(c)
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: dip20})
}

var categoryColorWheel = ui.ConicGradient{Stops: []ui.GradientStop{
	{Color: s.Hex(hueRedHex), At: gradientStart}, {Color: s.Hex(hueOrangeHex), At: ratio0p13},
	{Color: s.Hex(hueYellowHex), At: ratio0p25}, {Color: s.Hex(hueGreenHex), At: ratio0p4},
	{Color: s.Hex(hueCyanHex), At: ratio0p55}, {Color: s.Hex(hueBlueHex), At: ratio0p65},
	{Color: s.Hex(hueVioletHex), At: ratio0p8}, {Color: s.Hex(huePinkHex), At: ratio0p9},
	{Color: s.Hex(hueRedHex), At: gradientEnd},
}}

const (
	blueWeight           = .0722
	colorBlue            = "blue"
	colorChannelMax      = 255
	colorGreen           = "green"
	colorOrange          = "orange"
	colorPink            = "pink"
	colorPurple          = "purple"
	colorTeal            = "teal"
	contrastOffset       = .05
	contrastSteps        = 10
	fullLuminance        = 1.0
	gradientEnd          = 1
	gradientStart        = 0
	greenDarkHex         = "#3DD68C"
	greenLightHex        = "#218358"
	greenWeight          = .7152
	hexByteFormat        = "%02X"
	hueBlueHex           = "#0090FF"
	hueCyanHex           = "#00A2C7"
	hueGreenHex          = "#30A46C"
	hueOrangeHex         = "#F76B15"
	huePinkHex           = "#D6409F"
	hueRedHex            = "#E5484D"
	hueVioletHex         = "#8E4EC6"
	hueYellowHex         = "#FFE629"
	iconAndroid          = "android"
	iconApple            = "apple"
	iconArrowLeftRight   = "arrow-left-right"
	iconBookOpen         = "book-open"
	iconBug              = "bug"
	iconCPU              = "cpu"
	iconCalendarSchedule = "calendar-schedule"
	iconCamera           = "camera"
	iconChat3            = "chat-3"
	iconCloud            = "cloud"
	iconComputer         = "computer"
	iconDatabase2        = "database-2"
	iconFilePDF2         = "file-pdf-2"
	iconFileZip          = "file-zip"
	iconGamepad          = "gamepad"
	iconGitBranch        = "git-branch"
	iconGlobal           = "global"
	iconHardDrive2       = "hard-drive-2"
	iconImage            = "image"
	iconKey2             = "key-2"
	iconMail             = "mail"
	iconMovie2           = "movie-2"
	iconMusic2           = "music-2"
	iconRobot2           = "robot-2"
	iconSpeedUp          = "speed-up"
	iconTools            = "tools"
	iconUbuntu           = "ubuntu"
	iconWifi             = "wifi"
	iconWindows          = "windows"
	minimumContrast      = 3
	orangeDarkHex        = "#FFA057"
	orangeLightHex       = "#C24E00"
	pinkDarkHex          = "#FF8DCC"
	pinkLightHex         = "#CD1D8D"
	purpleDarkHex        = "#D19DFF"
	purpleLightHex       = "#8145B5"
	redWeight            = .2126
	rgbFormat            = "#%02X%02X%02X"
	srgbExponent         = 2.4
	srgbLinearScale      = 12.92
	srgbOffset           = .055
	srgbScale            = 1.055
	srgbThreshold        = .04045
	tealDarkHex          = "#0BD8B6"
	tealLightHex         = "#0D8D82"
)
