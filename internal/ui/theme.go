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
	bodyFontSize      = platformFontSize(fontSize13, fontSize14)
	bodyStyle         = s.Of(s.FontSize(bodyFontSize), s.FontWeight(s.Regular))
	labelStyle        = s.Of(s.FontSize(bodyFontSize), s.FontWeight(s.Medium))
	pageTitleStyle    = s.Of(s.FontSize(platformFontSize(fontSize26, fontSize28)), s.FontWeight(s.Semibold))
	dialogTitleStyle  = s.Of(s.FontSize(fontSize20), s.FontWeight(s.Semibold))
	versionStyle      = s.Of(s.Font(monospaceFont), s.FontSize(fontSize13), s.SingleLine(true))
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
	captionStyle      = s.Of(s.FontFeatures(tabularFigures), s.FontSize(fontSize12), s.FontWeight(s.Regular), s.TextColor(s.Palette.TextMuted))
	headingStyle      = s.Of(s.FontSize(fontSize15), s.FontWeight(s.Semibold), s.SingleLine(true))
	metricStyle       = s.Of(s.FontFeatures(tabularFigures), s.FontSize(fontSize36), s.FontWeight(s.Semibold), s.TextColor(white), s.SingleLine(true))
	hairline          = s.Of(s.BorderWidth(float32(hairlineWidth)), s.BorderColor(separatorColor))
	// MyGo interpolates an unset foreground through transparent on hover
	// exit and deselection. Use the theme's explicit text color as the starting point.
	quietButtonStyle = s.Of(buttonMotion, s.FocusVisible(s.Shadow(s.BoxShadow{Inset: true, Spread: dip1, Color: s.Palette.Focus})), s.TextColor(s.Palette.Text), s.Background(s.Transparent), s.BorderWidth(float32(dip0)), s.Radius(dip8), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	titleButtonStyle = s.Of(quietButtonStyle, s.Hover(s.Background(s.Transparent), s.TextColor(accentText)), s.Pressed(s.Background(s.Transparent), s.TextColor(accentText)))
	// The small contact shadow defines the edge. The broader shadow falls
	// away on press, leaving a recessed top edge without moving the label.
	raised = s.Of(hairline, s.BorderColor(pair(hex15203B24, hexFFFFFF27)),
		s.Shadow(
			s.BoxShadow{Inset: true, Y: dip1, Color: pair(hexFFFFFFDF, hexFFFFFF16)},
			s.BoxShadow{Y: dip1, Blur: dip2, Color: pair(hex0B173118, hex00000050)},
			s.BoxShadow{Y: dip3, Blur: dip6, Spread: -dip1, Color: pair(hex0B173111, hex00000034)}),
		s.Pressed(s.Shadow(s.BoxShadow{Inset: true, Y: dip1, Blur: dip3, Color: s.Hex(hex00000026)})))
	tinted = s.Of(s.BorderColor(s.Hex(hex00000024)), s.Shadow(
		s.BoxShadow{Inset: true, Y: dip1, Color: s.Hex(hexFFFFFF38)},
		s.BoxShadow{Inset: true, Y: -dip2, Blur: dip5, Color: s.Hex(hex00000014)},
		s.BoxShadow{Y: dip1, Blur: dip2, Color: s.Hex(hex00000021)},
		s.BoxShadow{Y: dip3, Blur: dip6, Spread: -dip1, Color: s.Hex(hex00000016)}))
	controlStyle = s.Of(quietButtonStyle, raised, labelStyle, s.Height(dip32), s.Radius(dip9), s.Padding(dip0, dip14), s.Background(pair(hexFDFDFE, hex303643)),
		s.Hover(s.Background(pair(hexF6F8FF, hex3A4152))), s.Pressed(s.Background(pair(hexE9ECF5, hex212733))))
	primaryStyle      = s.Of(controlStyle, tinted, s.Background(s.Hex(hex145DE2)), s.TextColor(white), s.Hover(s.Background(s.Hex(hex1D63ED))), s.Pressed(s.Background(s.Hex(hex003794))))
	inverseStyle      = s.Of(controlStyle, tinted, s.Height(dip36), s.Radius(dip10), s.Padding(dip0, dip18), s.Background(inverse), s.TextColor(onInverse), s.Hover(s.Background(pair(hex424655, hexC3C6D7))), s.Pressed(s.Background(pair(hex191B23, hexCBDCFF))))
	whiteButton       = s.Of(controlStyle, s.Background(white), s.TextColor(accentFill), s.Hover(s.Background(s.Hex(navSelectionColorLightHex))), s.Pressed(s.Background(s.Hex(hexCBDCFF))))
	recessed          = s.Of(hairline, s.Background(pair(hexF5F6FB, hex191B23)), s.Shadow(s.BoxShadow{Inset: true, Y: dip1, Blur: dip2, Color: pair(hex13204412, hex00000040)}))
	searchStyle       = s.Of(recessed, s.Height(dip32), s.MinWidth(dip0), bodyStyle, s.Radius(dip10), s.Padding(dip0, dip14))
	downloadTabsStyle = s.Of(recessed, s.Height(dip38), s.Padding(dip3), s.Gap(dip2), s.Radius(dip10), s.Shrink(flexUnit), s.MinWidth(dip0))
	downloadTabStyle  = s.Of(quietButtonStyle, s.FontSize(fontSize13), s.Height(dip32), s.Shrink(dip0), s.Padding(dip0, dip10), s.TextColor(s.Palette.TextMuted))
	surfaceStyle      = s.Of(hairline, s.Background(panelColor), s.Radius(dip20), s.Shadow(s.BoxShadow{Y: dip10, Blur: dip32, Spread: -dip12, Color: pair(hex004BC315, hex00000040)}))
	panelStyle        = s.Of(s.Width(s.Fill), surfaceStyle)
	blueFill          = ui.GradientFill(ui.LinearGradient{From: s.Hex(hex1D63ED), To: pair(hex1552D1, hex144EC4), Angle: gradientAngle155})
	nightFill         = ui.GradientFill(ui.LinearGradient{From: pair(hex1E242B, hex162023), To: pair(hex0E231D, hex0B201A), Angle: gradientAngle145})
	listRowStyle      = s.Of(s.Width(s.Fill), s.Padding(dip14, dip0), s.BorderWidth(float32(dip0), dip0, hairlineWidth, dip0), s.BorderColor(separatorColor))
	rowStyle          = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(dip8))
	pageFill          = s.Of(s.Width(s.Fill), s.Grow(flexUnit), s.Basis(dip0), s.MinHeight(dip0))
	flexible          = s.Of(s.Grow(flexUnit), s.Basis(dip0), s.MinWidth(dip0), s.MinHeight(dip0))
)

func badgeStyle(ink, fill s.Color) s.Attr {
	return s.Of(s.FontFeatures(tabularFigures), s.FontSize(fontSize12), s.SingleLine(true), s.Shrink(dip0), s.Padding(dip2, dip7), s.Radius(dip6), hairline, s.BorderColor(pair(hex12244517, hexFFFFFF21)), s.FontWeight(s.Medium), s.TextColor(ink), s.Background(fill))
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
	centers := []ui.Point{{X: ratio0p08, Y: ratio0p1}, {X: ratio0p92, Y: ratio0p12}, {X: ratio0p82, Y: ratio0p88}}
	colors := []string{hexDCE4FFDE, hexE0F7EEA8, hexE8E6FFBC}
	if p.Theme().Dark {
		centers = []ui.Point{{X: ratio0p1, Y: ratio0p1}, {X: ratio0p88, Y: ratio0p14}, {X: ratio0p8, Y: ratio0p88}}
		colors = []string{hex22366287, hex16382F55, hex26275A55}
	}
	for i, pt := range centers {
		p.FillRadialGradient(r, ui.RadialGradient{Center: pt, Radius: dip560, Stops: []ui.GradientStop{{Color: s.Hex(colors[i])}, {Color: s.Transparent, At: gradientEnd}}}, firstIndex)
	}
}

func themes() (*ui.Theme, *ui.Theme) {
	l, d := ui.LightTheme(), ui.DarkTheme()
	apply := func(t *ui.Theme, colors []string) {
		t.Background = s.Hex(colors[paletteBackground])
		t.Surface = s.Hex(colors[paletteSurface])
		t.SurfaceHover = s.Hex(colors[paletteHover])
		t.SurfacePressed = s.Hex(colors[palettePressed])
		t.Border = s.Hex(colors[paletteBorder])
		t.BorderStrong = t.Border
		t.Text = s.Hex(colors[paletteText])
		t.TextMuted = s.Hex(colors[paletteMuted])
		t.Accent = s.Hex(colors[paletteAccent])
		t.AccentHover = s.Hex(colors[paletteAccentHover])
		t.AccentPressed = t.AccentHover
		t.AccentText = s.Hex(hexFFFFFFF2)
		t.Focus = s.Hex(colors[paletteFocus])
		t.Selection = s.Hex(colors[paletteSelection])
		t.ScrollbarStyle = scrollbarStyle(t, false)
		t.Scrollbar = t.ScrollbarStyle.Thumb
		t.InactiveAccent = t.Accent
		t.Inverse = t.Text
		t.InverseText = t.Background
		t.Danger = s.Hex(colors[paletteDanger])
		t.Warning = s.Hex(colors[paletteWarning])
		t.Success = s.Hex(colors[paletteSuccess])
		t.FontSize = bodyFontSize
		if runtime.GOOS == systemWindows {
			t.Font = windowsUIFont
		}
		t.Radius = dip12
	}
	apply(l, []string{canvasColorLightHex, whiteHex, hexEDEDF9, hexDCE4FF, hexC3C6D7, hex191B23, hex424655, accentBlueHex, hex1D63ED, hex1D63ED, hexCEE0FF, hexBA1A1A, hex885509, hex087249})
	apply(d, []string{canvasColorDarkHex, hex1A1F2C, hex292E40, hex363D54, hex424655, inverseDarkHex, hexC3C6D7, hex1D63ED, hex1552D1, accentTextDarkHex, hex324678, hexFFB4AB, hexFFCF84, hex84DAAF})
	return l, d
}

type paletteIndex int

const (
	paletteBackground paletteIndex = iota
	paletteSurface
	paletteHover
	palettePressed
	paletteBorder
	paletteText
	paletteMuted
	paletteAccent
	paletteAccentHover
	paletteFocus
	paletteSelection
	paletteDanger
	paletteWarning
	paletteSuccess
)
