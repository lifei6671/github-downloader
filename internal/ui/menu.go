package ui

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// Blur only what is behind the menu. The tint keeps text legible over both
// artwork and the darker card actions.
type menuGlass struct{}

func (menuGlass) PaintMaterial(p *ui.Painter, r ui.Rect, radii [4]float32) {
	tint := p.Theme().Resolve(menuTint)
	if pref := p.Preferences(); !pref.ReduceTransparency && !pref.HighContrast {
		glass.Blur{Radius: 16}.PaintMaterial(p, r, radii)
		tint = tint.Alpha(.75)
	}
	p.FillRadii(r, radii, tint)
}

var (
	menuTint      = pair(whiteHex, hex212733)
	menuEdge      = pair(hex15203B24, hexFFFFFF27)
	menuHighlight = s.Background(pair(hex0000000E, hexFFFFFF16))
	menuPanel     = s.Of(s.MinWidth(172), s.MaxWidth(360), s.Padding(6), s.Radius(17),
		hairline, s.BorderColor(menuEdge),
		s.Shadow(
			s.BoxShadow{Y: 2, Blur: 5, Color: pair(hex0B173111, hex00000034)},
			s.BoxShadow{Y: 9, Blur: 26, Spread: -4, Color: pair(hex0B173118, hex00000050)},
			s.BoxShadow{Inset: true, Y: 1, Color: pair(hexFFFFFFDF, hexFFFFFF16)}))
	menuItemStyle = s.Of(bodyStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(0, 10), s.MinHeight(33), s.Shrink(0), s.Radius(11), s.TextColor(s.Palette.Text),
		s.Focused(menuHighlight), s.Disabled(s.Opacity(.5)))
)

func glassMenuPanel(panel ui.Element) ui.Element {
	return panel.Style(menuPanel).Material(menuGlass{})
}

func libraryMenu(m *ui.MenuParts, build func(*ui.MenuParts), placement ...ui.Placement) {
	m.Popup(func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.Overflow(s.Scroll))
		build(m)
	}, placement...)
}

func menuCheck() {
	ui.Text("✓").Style(s.TextColor(accentText), s.Shrink(0))
}

func selectKey(v *desktopShell, selected *ui.Signal[string], keys []string, label string) {
	choiceSelect(v, selected, keys, label, func(key string) string { return v.tr(key)() })
}

func choiceTrigger[T comparable](v *desktopShell, selected *ui.Signal[T], label string, text func(T) string) *ui.SelectParts[T] {
	sel := ui.SelectBase(selected)
	sel.Trigger.Label(v.tr(label)).Style(controlStyle, hairline, s.Background(panelColor), s.Height(36), s.Radius(10), s.Padding(0, 12), s.Gap(8), s.Shrink(0)).Children(func() {
		ui.Text(func() string { return text(selected.Get()) }).Style(s.SingleLine(true), s.FontSize(12))
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
	})
	return sel
}

func choiceSelect[T comparable](v *desktopShell, selected *ui.Signal[T], keys []T, label string, text func(T) string) ui.Element {
	sel := choiceTrigger(v, selected, label, text)
	choicePopup(sel, keys, text, selected.Get)
	return sel.Trigger
}

func choicePopup[T comparable](sel *ui.SelectParts[T], keys []T, text func(T) string, current func() T) {
	sel.Popup(func(panel ui.Element) {
		glassMenuPanel(panel).Style(s.Overflow(s.Scroll))
		for _, key := range keys {
			label := func() string { return text(key) }
			sel.Item(key).Label(label).Style(menuItemStyle).Children(func() {
				ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Show(func() bool { return current() == key }, menuCheck)
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 5})
}

func menuRow(row ui.Element, label, icon string, ink s.Color) ui.Element {
	return row.Label(label).Style(menuItemStyle).Children(func() {
		ui.Icon(icons.Must(icon)).Style(s.Width(16), s.Height(16), s.Shrink(0), s.TextColor(ink))
		ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
	})
}

func menuAction(m *ui.MenuParts, label, icon string) ui.Element {
	return menuRow(m.Item(), label, icon, s.Palette.TextMuted)
}

func menuDelete(m *ui.MenuParts, label string) ui.Element {
	return menuRow(m.Item(), label, iconDeleteBin, s.Palette.Danger).Style(s.TextColor(s.Palette.Danger))
}

func menuDivider(m *ui.MenuParts) {
	// Keep the half-DIP stroke visible even when layout snaps to whole pixels.
	m.Separator().Style(s.Height(1), s.Margin(5, 9), s.Shrink(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.StrokePath(new(ui.Path).MoveTo(r.X, r.Y+.5).LineTo(r.X+r.W, r.Y+.5), .5, p.Theme().Resolve(menuEdge))
	})
}
