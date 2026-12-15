package ui

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func pair(light, dark string) s.Color { return s.LightDark(s.Hex(light), s.Hex(dark)) }

// Keep the native system fonts and tune the type scale in logical pixels.
func platformFontSize(mac, other float32) float32 {
	if runtime.GOOS == systemDarwin {
		return mac
	}
	return other
}

var (
	bodyFontSize      = platformFontSize(13, 14)
	bodyStyle         = s.Of(s.FontSize(bodyFontSize), s.FontWeight(s.Regular))
	labelStyle        = s.Of(s.FontSize(bodyFontSize), s.FontWeight(s.Medium))
	pageTitleStyle    = s.Of(s.FontSize(platformFontSize(26, 28)), s.FontWeight(s.Semibold))
	dialogTitleStyle  = s.Of(s.FontSize(20), s.FontWeight(s.Semibold))
	versionStyle      = s.Of(s.Font(monospaceFont), s.FontSize(13), s.SingleLine(true))
	canvasColor       = pair(canvasColorLightHex, canvasColorDarkHex)
	panelColor        = pair(panelColorLightHex, panelColorDarkHex)
	insetColor        = pair(insetColorLightHex, hex191B23)
	navSelectionColor = pair(navSelectionColorLightHex, navSelectionDarkHex)
	accentText        = pair(accentBlueHex, accentTextDarkHex)
	accentFill        = s.Hex(accentBlueHex)
	white             = s.Hex(whiteHex)
	inverse           = pair(inverseLightHex, inverseDarkHex)
	onInverse         = pair(onInverseLightHex, inverseLightHex)
	separatorColor    = pair(separatorColorLightHex, separatorColorDarkHex)
	captionStyle      = s.Of(s.FontFeatures("tnum"), s.FontSize(12), s.FontWeight(s.Regular), s.TextColor(s.Palette.TextMuted))
	headingStyle      = s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.SingleLine(true))
	metricStyle       = s.Of(s.FontFeatures("tnum"), s.FontSize(36), s.FontWeight(s.Semibold), s.TextColor(white), s.SingleLine(true))
	hairline          = s.Of(s.BorderWidth(float32(.5)), s.BorderColor(separatorColor))
	// MyGo interpolates an unset foreground through transparent on hover
	// exit and deselection. Use the theme's explicit text color as the starting point.
	quietButtonStyle = s.Of(buttonMotion, s.FocusVisible(s.Shadow(s.BoxShadow{Inset: true, Spread: 1, Color: s.Palette.Focus})), s.TextColor(s.Palette.Text), s.Background(s.Transparent), s.BorderWidth(float32(0)), s.Radius(8), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	titleButtonStyle = s.Of(quietButtonStyle, s.Hover(s.Background(s.Transparent), s.TextColor(accentText)), s.Pressed(s.Background(s.Transparent), s.TextColor(accentText)))
	// The small contact shadow defines the edge. The broader shadow falls
	// away on press, leaving a recessed top edge without moving the label.
	raised = s.Of(hairline, s.BorderColor(pair(hex15203B24, hexFFFFFF27)),
		s.Shadow(
			s.BoxShadow{Inset: true, Y: 1, Color: pair(hexFFFFFFDF, hexFFFFFF16)},
			s.BoxShadow{Y: 1, Blur: 2, Color: pair(hex0B173118, hex00000050)},
			s.BoxShadow{Y: 3, Blur: 6, Spread: -1, Color: pair(hex0B173111, hex00000034)}),
		s.Pressed(s.Shadow(s.BoxShadow{Inset: true, Y: 1, Blur: 3, Color: s.Hex(hex00000026)})))
	tinted = s.Of(s.BorderColor(s.Hex(hex00000024)), s.Shadow(
		s.BoxShadow{Inset: true, Y: 1, Color: s.Hex(hexFFFFFF38)},
		s.BoxShadow{Inset: true, Y: -2, Blur: 5, Color: s.Hex(hex00000014)},
		s.BoxShadow{Y: 1, Blur: 2, Color: s.Hex(hex00000021)},
		s.BoxShadow{Y: 3, Blur: 6, Spread: -1, Color: s.Hex(hex00000016)}))
	controlStyle = s.Of(quietButtonStyle, raised, labelStyle, s.Height(32), s.Radius(9), s.Padding(0, 14), s.Background(pair(hexFDFDFE, hex303643)),
		s.Hover(s.Background(pair(hexF6F8FF, hex3A4152))), s.Pressed(s.Background(pair(hexE9ECF5, hex212733))))
	primaryStyle      = s.Of(controlStyle, tinted, s.Background(s.Hex(hex145DE2)), s.TextColor(white), s.Hover(s.Background(s.Hex(hex1D63ED))), s.Pressed(s.Background(s.Hex(hex003794))))
	inverseStyle      = s.Of(controlStyle, tinted, s.Height(36), s.Radius(10), s.Padding(0, 18), s.Background(inverse), s.TextColor(onInverse), s.Hover(s.Background(pair(hex424655, hexC3C6D7))), s.Pressed(s.Background(pair(hex191B23, hexCBDCFF))))
	whiteButton       = s.Of(controlStyle, s.Background(white), s.TextColor(accentFill), s.Hover(s.Background(s.Hex(navSelectionColorLightHex))), s.Pressed(s.Background(s.Hex(hexCBDCFF))))
	recessed          = s.Of(hairline, s.Background(pair(hexF5F6FB, hex191B23)), s.Shadow(s.BoxShadow{Inset: true, Y: 1, Blur: 2, Color: pair(hex13204412, hex00000040)}))
	searchStyle       = s.Of(recessed, s.Height(32), s.MinWidth(0), bodyStyle, s.Radius(10), s.Padding(0, 14))
	downloadTabsStyle = s.Of(recessed, s.Height(38), s.Padding(3), s.Gap(2), s.Radius(10), s.Shrink(1), s.MinWidth(0), s.Overflow(s.ScrollX))
	downloadTabStyle  = s.Of(quietButtonStyle, s.FontSize(13), s.Height(32), s.Shrink(0), s.Padding(0, 10), s.TextColor(s.Palette.TextMuted))
	surfaceStyle      = s.Of(hairline, s.Background(panelColor), s.Radius(20), s.Shadow(s.BoxShadow{Y: 10, Blur: 32, Spread: -12, Color: pair(hex004BC315, hex00000040)}))
	panelStyle        = s.Of(s.Width(s.Fill), surfaceStyle)
	blueFill          = ui.GradientFill(ui.LinearGradient{From: s.Hex(hex1D63ED), To: pair(hex1552D1, hex144EC4), Angle: 155})
	nightFill         = ui.GradientFill(ui.LinearGradient{From: pair(hex1E242B, hex162023), To: pair(hex0E231D, hex0B201A), Angle: 145})
	listRowStyle      = s.Of(s.Width(s.Fill), s.Padding(14, 0), s.BorderWidth(float32(0), 0, .5, 0), s.BorderColor(separatorColor))
	rowStyle          = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))
	pageFill          = s.Of(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0))
	flexible          = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
)

func badgeStyle(ink, fill s.Color) s.Attr {
	return s.Of(s.FontFeatures("tnum"), s.FontSize(12), s.SingleLine(true), s.Shrink(0), s.Padding(2, 7), s.Radius(6), hairline, s.BorderColor(pair(hex12244517, hexFFFFFF21)), s.FontWeight(s.Medium), s.TextColor(ink), s.Background(fill))
}

func selectedPill(active func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		if active() {
			return s.Of(s.Background(inverse), s.TextColor(onInverse), s.Hover(s.Background(inverse)), s.Pressed(s.Background(inverse)))
		}
		return s.Of()
	})
}

func drawCanvas(p *ui.Painter, r ui.Rect) {
	centers := []ui.Point{{X: .08, Y: .1}, {X: .92, Y: .12}, {X: .82, Y: .88}}
	colors := []string{hexDCE4FFDE, hexE0F7EEA8, hexE8E6FFBC}
	if p.Theme().Dark {
		centers = []ui.Point{{X: .1, Y: .1}, {X: .88, Y: .14}, {X: .8, Y: .88}}
		colors = []string{hex22366287, hex16382F55, hex26275A55}
	}
	for i, pt := range centers {
		p.FillRadialGradient(r, ui.RadialGradient{Center: pt, Radius: 560, Stops: []ui.GradientStop{{Color: s.Hex(colors[i])}, {Color: s.Transparent, At: 1}}}, 0)
	}
}

func themes() (*ui.Theme, *ui.Theme) {
	l, d := ui.LightTheme(), ui.DarkTheme()
	apply := func(t *ui.Theme, colors []string) {
		t.Background = s.Hex(colors[0])
		t.Surface = s.Hex(colors[1])
		t.SurfaceHover = s.Hex(colors[2])
		t.SurfacePressed = s.Hex(colors[3])
		t.Border = s.Hex(colors[4])
		t.BorderStrong = t.Border
		t.Text = s.Hex(colors[5])
		t.TextMuted = s.Hex(colors[6])
		t.Accent = s.Hex(colors[7])
		t.AccentHover = s.Hex(colors[8])
		t.AccentPressed = t.AccentHover
		t.AccentText = s.Hex(hexFFFFFFF2)
		t.Focus = s.Hex(colors[9])
		t.Selection = s.Hex(colors[10])
		t.Scrollbar = s.Hex(colors[6] + twoDigitSample)
		t.ScrollbarStyle = ui.ScrollbarStyle{TrackWidth: 12, ThumbWidth: 5, MinLength: 30, Hover: t.TextMuted, Active: t.Accent}
		t.InactiveAccent = t.Accent
		t.Inverse = t.Text
		t.InverseText = t.Background
		t.Danger = s.Hex(colors[11])
		t.Warning = s.Hex(colors[12])
		t.Success = s.Hex(colors[13])
		t.FontSize = bodyFontSize
		if runtime.GOOS == systemWindows {
			t.Font = windowsUIFont
		}
		t.Radius = 12
	}
	apply(l, []string{canvasColorLightHex, whiteHex, hexEDEDF9, hexDCE4FF, hexC3C6D7, hex191B23, hex424655, accentBlueHex, hex1D63ED, hex1D63ED, hexCEE0FF, hexBA1A1A, hex885509, hex087249})
	apply(d, []string{canvasColorDarkHex, hex1A1F2C, hex292E40, hex363D54, hex424655, inverseDarkHex, hexC3C6D7, hex1D63ED, hex1552D1, accentTextDarkHex, hex324678, hexFFB4AB, hexFFCF84, hex84DAAF})
	return l, d
}
