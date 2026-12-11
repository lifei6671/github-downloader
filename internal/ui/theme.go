package ui

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	canvasColor        = s.LightDark(s.Hex("#f2eff3"), s.Hex("#1a191b")) // mauve3 / mauve2
	shellColor         = s.LightDark(s.Hex("#f2eff3"), s.Hex("#1a191b"))
	panelColor         = s.LightDark(s.Hex("#fdfcfd"), s.Hex("#232225")) // mauve1 / mauve3
	navSelectionColor  = s.LightDark(s.Hex("#e6f4fe"), s.Hex("#0d2847")) // blue3
	accentText         = s.LightDark(s.Hex("#0d74ce"), s.Hex("#70b8ff")) // blue11
	accentFill         = s.LightDark(s.Hex("#0d74ce"), s.Hex("#0090ff"))
	accentForeground   = s.LightDark(s.Hex("#fcfcfd"), s.Hex("#1c2024"))
	separatorColor     = s.LightDark(s.Hex("#d9d9e0"), s.Hex("#363a3f")) // slate6
	selectedColor      = s.LightDark(s.Hex("#e0e1e6"), s.Hex("#2e3135")) // slate5
	sidebarHoverColor  = s.LightDark(s.Hex("#e3dfe6"), s.Hex("#2b292d")) // mauve5 / mauve4
	sidebarChosenColor = s.LightDark(s.Hex("#dbd8e0"), s.Hex("#323035")) // mauve6 / mauve5
	sidebarPressColor  = s.LightDark(s.Hex("#d0cdd7"), s.Hex("#3c393f")) // mauve7 / mauve6
	sidebarItemStyle   = s.Of(s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Radius(6), s.BorderWidth(float32(0)), s.Cursor(s.CursorDefault), s.TextColor(s.Palette.Text), s.Pressed(s.Background(sidebarPressColor)))
	captionStyle       = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	quietButtonStyle   = s.Of(s.Background(s.Transparent), s.BorderWidth(float32(0)), s.Radius(12), s.Cursor(s.CursorDefault), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	controlStyle       = s.Of(s.FontSize(14), s.Height(32), s.Padding(0, 14), s.Radius(16), s.BorderWidth(float32(0)), s.Background(s.Palette.SurfaceHover), s.Cursor(s.CursorDefault))
	downloadTabsStyle  = s.Of(s.Height(36), s.Padding(3), s.Gap(2), s.Radius(8), s.Background(s.Palette.SurfaceHover), s.Shrink(1), s.MinWidth(0), s.Overflow(s.ScrollX))
	downloadTabStyle   = s.Of(s.FontSize(14), s.Height(30), s.Shrink(0), s.Padding(0, 10), s.Radius(5), s.BorderWidth(float32(.5)), s.BorderColor(s.Transparent), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.Cursor(s.CursorDefault), s.Hover(s.Background(s.Palette.SurfacePressed)), s.Pressed(s.Background(selectedColor)))
	downloadBadgeStyle = s.Of(s.MinWidth(18), s.Height(20), s.Padding(0, 4), s.Radius(8), s.Background(selectedColor), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted))
	downloadTabChosen  = s.LightDark(s.Hex("#fcfcfd"), s.Hex("#3c393f")) // slate1 / mauve6
	panelStyle         = s.Of(s.Width(s.Fill), s.Background(panelColor), s.Radius(20), s.BorderWidth(float32(0)), s.Shadow(s.BoxShadow{Y: 3, Blur: 14, Spread: -3, Color: s.Hex("#0000000d")}))
	listRowStyle       = s.Of(s.Width(s.Fill), s.Padding(14, 0), s.BorderWidth(float32(0), 0, .5, 0), s.BorderColor(separatorColor))
	settingsGroupStyle = panelStyle
)

// Primary button pairs meet 4.5:1 for the 14 DIP label in both appearances.
var primaryStyle = s.Of(
	s.Radius(16),
	s.Background(s.LightDark(s.Hex("#0d74ce"), s.Hex("#0090ff"))),
	s.TextColor(s.LightDark(s.Hex("#fcfcfd"), s.Hex("#1c2024"))),
	s.Hover(s.Background(s.LightDark(s.Hex("#113264"), s.Hex("#3b9eff")))),
	s.Pressed(s.Background(s.LightDark(s.Hex("#113264"), s.Hex("#3b9eff")))),
)

// Radix Colors 3.0.0 sRGB scales, https://github.com/radix-ui/colors (MIT).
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
		t.AccentText = s.Hex("#fffffff2")
		t.Focus = s.Hex(colors[9])
		t.Selection = s.Hex(colors[10])
		t.Scrollbar = t.TextMuted
		t.InactiveAccent = t.Accent
		t.Inverse = t.Text
		t.InverseText = t.Background
		t.Danger = s.Hex(colors[11])
		t.Warning = s.Hex(colors[12])
		t.Success = s.Hex(colors[13])
		t.FontSize = 14
		if runtime.GOOS == "windows" {
			t.Font = "Microsoft YaHei UI"
		}
		t.Radius = 6
	}
	apply(l, []string{"#f9f9fb", "#fcfcfd", "#e8e8ec", "#e0e1e6", "#cdced6", "#1c2024", "#60646c", "#0090ff", "#0588f0", "#5eb1ef", "#c2e5ff", "#ce2c31", "#ab6400", "#218358"})
	apply(d, []string{"#111113", "#212225", "#272a2d", "#2e3135", "#43484e", "#edeef0", "#b0b4ba", "#0090ff", "#3b9eff", "#2870bd", "#004074", "#ff9592", "#ffca16", "#3dd68c"})
	return l, d
}
