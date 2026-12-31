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

func (menuGlass) PaintMaterial(p *ui.Painter, r ui.Rect, radii [cornerCount]float32) {
	tint := p.Theme().Resolve(menuTint)
	if pref := p.Preferences(); !pref.ReduceTransparency && !pref.HighContrast {
		glass.Blur{Radius: dip16}.PaintMaterial(p, r, radii)
		tint = tint.Alpha(ratio0p75)
	}
	p.FillRadii(r, radii, tint)
}

var (
	menuTint    = pair(whiteHex, hex212733)
	menuEdge    = pair(hex15203B24, hexFFFFFF27)
	detailPopup = s.Of(s.BorderWidth(float32(dip0)), s.Background(pair(whiteHex, hex1A1F2C)), s.Radius(dip16),
		s.Shadow(s.BoxShadow{Y: dip2, Blur: dip5, Color: pair(hex0B173111, hex00000034)}, s.BoxShadow{Y: dip9, Blur: dip26, Spread: -dip4, Color: pair(hex0B173118, hex00000050)}))
	menuHighlight = s.Background(pair(hex0000000E, hexFFFFFF16))
	menuPanel     = s.Of(s.MinWidth(dip172), s.MaxWidth(dip360), s.Padding(menuPadding), s.Radius(menuRadius),
		hairline, s.BorderColor(menuEdge),
		s.Shadow(
			s.BoxShadow{Y: dip2, Blur: dip5, Color: pair(hex0B173111, hex00000034)},
			s.BoxShadow{Y: dip9, Blur: dip26, Spread: -dip4, Color: pair(hex0B173118, hex00000050)},
			s.BoxShadow{Inset: true, Y: dip1, Color: pair(hexFFFFFFDF, hexFFFFFF16)}))
	menuItemStyle = s.Of(bodyStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(dip9),
		s.Padding(dip0, dip10), s.MinHeight(dip33), s.Shrink(dip0), s.Radius(dip11), s.TextColor(s.Palette.Text),
		s.Focused(menuHighlight), s.Disabled(s.Opacity(ratio0p5)))
)

func glassMenuPanel(panel ui.Element) ui.Element {
	return panel.Style(menuPanel).Material(menuGlass{})
}

func popupPanel(panel ui.Element, styles ...s.Attr) ui.Element {
	if len(styles) == emptyCount {
		return glassMenuPanel(panel)
	}
	return panel.Style(menuPanel).Style(styles...)
}

func libraryMenu(m *ui.MenuParts, build func(*ui.MenuParts), placement ...ui.Placement) {
	styledMenu(m, nil, build, placement...)
}

func styledMenu(m *ui.MenuParts, popup []s.Attr, build func(*ui.MenuParts), placement ...ui.Placement) {
	m.Popup(func(panel ui.Element) {
		menuScroll(popupPanel(panel, popup...)).Style(s.Overflow(s.Scroll))
		build(m)
	}, placement...)
}

func menuCheck() {
	ui.Text(checkMark).Style(s.TextColor(accentText), s.Shrink(dip0))
}

func selectKey(v *desktopShell, selected *ui.Signal[string], keys []string, label string) {
	choiceSelect(v, selected, keys, label, func(key string) string { return v.tr(key)() })
}

func choiceTrigger[T comparable](v *desktopShell, selected *ui.Signal[T], label string, text func(T) string) *ui.SelectParts[T] {
	sel := ui.SelectBase(selected)
	sel.Trigger.Label(v.tr(label)).Style(controlStyle, hairline, s.Background(panelColor), s.Height(dip36), s.Radius(dip10), s.Padding(dip0, dip12), s.Gap(dip8), s.Shrink(dip0)).Children(func() {
		ui.Text(func() string { return text(selected.Get()) }).Style(s.SingleLine(true), s.FontSize(fontSize12))
		ui.Icon(icons.Must(iconArrowDownS)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(s.Palette.TextMuted))
	})
	return sel
}

func choiceSelect[T comparable](v *desktopShell, selected *ui.Signal[T], keys []T, label string, text func(T) string, popup ...s.Attr) ui.Element {
	sel := choiceTrigger(v, selected, label, text)
	choicePopup(sel, keys, text, selected.Get, popup...)
	return sel.Trigger
}

func choicePopup[T comparable](sel *ui.SelectParts[T], keys []T, text func(T) string, current func() T, popup ...s.Attr) {
	sel.Popup(func(panel ui.Element) {
		menuScroll(popupPanel(panel, popup...)).Style(s.Overflow(s.Scroll))
		for _, key := range keys {
			label := func() string { return text(key) }
			sel.Item(key).Label(label).Style(menuItemStyle).Children(func() {
				ui.Text(label).Style(s.Grow(flexUnit), s.MinWidth(dip0), s.SingleLine(true))
				ui.Show(func() bool { return current() == key }, menuCheck)
			})
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip5})
}

func menuRow(row ui.Element, label, icon string, ink s.Color) ui.Element {
	return row.Label(label).Style(menuItemStyle).Children(func() {
		ui.Icon(icons.Must(icon)).Style(s.Width(dip16), s.Height(dip16), s.Shrink(dip0), s.TextColor(ink))
		ui.Text(label).Style(s.Grow(flexUnit), s.MinWidth(dip0), s.SingleLine(true))
	})
}

func menuAction(m *ui.MenuParts, label, icon string) ui.Element {
	return menuRow(m.Item(), label, icon, s.Palette.TextMuted)
}

const (
	keyOpenGithubRepo     = "open_github_repo"
	keyOpenGithubReleases = "open_github_releases"
	keyCopyRepoName       = "copy_repo_name"
	keyCopyName           = "copy_name"
	keyCopyRepository     = "copy_repository"
)

func (v *desktopShell) menuCopy(value string) func() {
	return func() {
		v.window.WriteClipboard(value)
		v.notice(keyCopied)
	}
}

func (v *desktopShell) copyAppMenu(m *ui.MenuParts, name, repo string) {
	menuAction(m, v.tr(keyCopyName)(), iconClipboard).OnClick(v.menuCopy(name))
	menuAction(m, v.tr(keyCopyRepository)(), iconGitHub).OnClick(v.menuCopy(repo))
}

func menuDelete(m *ui.MenuParts, label string) ui.Element {
	return menuRow(m.Item(), label, iconDeleteBin, s.Palette.Danger).Style(s.TextColor(s.Palette.Danger))
}

func menuDivider(m *ui.MenuParts) {
	drawMenuDivider(m.Separator())
}

func drawMenuDivider(el ui.Element) {
	// Keep the half-DIP stroke visible even when layout snaps to whole pixels.
	el.Style(s.Height(dip1), s.Margin(dip5, dip9), s.Shrink(dip0)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.StrokePath(new(ui.Path).MoveTo(r.X, r.Y+hairlineWidth).LineTo(r.X+r.W, r.Y+hairlineWidth), hairlineWidth, p.Theme().Resolve(menuEdge))
	})
}

const (
	menuPadding = dip6
	menuRadius  = dip17
	checkMark   = "✓"
)
