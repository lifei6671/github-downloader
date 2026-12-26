package ui

import (
	"math"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const moveMenuGap = dip7

type moveFlyoutOpener func(ui.Rect, ui.Size, mygo.Placement, func()) func()

type categoryMenuEntry struct {
	row            ui.Element
	name, icon     string
	ink            s.Color
	radio, checked bool
	action         func()
}

func (e categoryMenuEntry) draw(row ui.Element) ui.Element {
	if e.radio {
		row.Role(ui.RoleMenuItemRadio).Checked(e.checked)
	}
	menuRow(row, e.name, e.icon, e.ink)
	if e.checked {
		row.Children(menuCheck)
	}
	return row
}

// Keep MyGo's submenu as the keyboard and accessibility owner. Only move
// its painted rows out of the client area when they actually need scrolling.
func (a *categoryUI) moveFlyout(root *ui.MenuParts, trigger, panel ui.Element, scroll *ui.ScrollState, entries []categoryMenuEntry) {
	ctx := a.v.window
	var closeFlyout func()
	panel.Style(s.Dynamic(func() s.Attr {
		// Keep the layout anchor for submenu aiming, but leave no invisible
		// pointer targets in the client area while the flyout is open.
		if scroll.MaxY() > dip0 {
			return s.Translate(ctx.Size().Get().Width, dip0)
		}
		return s.Translate(dip0, dip0)
	}))
	ui.Watch(scroll.MaxY, func(extra, _ float32) {
		if extra <= dip0 || closeFlyout != nil {
			return
		}
		ctx.Post(func() {
			if !panel.Valid() || closeFlyout != nil || scroll.MaxY() <= dip0 {
				return
			}
			if !ctx.WindowActive().Peek() {
				root.Close()
				return
			}
			// MyGo tests diagonal pointer movement against the untransformed
			// layout box. Follow its side even when the screen has more room.
			box, anchor := panel.LayoutBounds(), trigger.LayoutBounds()
			placement := mygo.PlacementRightStart
			if box.Center().X < anchor.Center().X {
				placement = mygo.PlacementLeftStart
			}
			size := ui.Size{Width: box.W, Height: box.H + scroll.MaxY()}
			closeFlyout = a.openMoveFlyout(trigger.Bounds(), size, placement, func() {
				drawMoveFlyout(ctx, root, entries)
			})
		})
	})
	ui.Watch(ctx.WindowActive().Get, func(active, _ bool) {
		if !active && closeFlyout != nil {
			root.Close()
		}
	})
	ui.Watch(ctx.Size().Get, func(_, _ ui.Size) {
		if closeFlyout != nil {
			root.Close()
		}
	})
	ui.OnCleanup(func() {
		if closeFlyout != nil {
			closeFlyout()
		}
	})
}

func drawMoveFlyout(parent *ui.Context, root *ui.MenuParts, entries []categoryMenuEntry) {
	ctx := ui.Current()
	ctx.SetTheme(parent.Theme())
	ctx.SetZoom(parent.Zoom())
	ctx.Root().Style(s.Background(s.Transparent))
	panel := ui.Column()
	if runtime.GOOS == systemWindows {
		// DWM clips, outlines and shadows the flyout. Fill its entire surface
		// and reclaim the in-window border as padding to keep rows aligned.
		panel.Style(s.Padding(float32(menuPadding+hairlineWidth)), s.Background(menuTint),
			s.When(func() bool {
				pref := ctx.Preferences()
				return ctx.Vibrancy().Get() && !pref.ReduceTransparency && !pref.HighContrast
			}, s.Background(menuTint.Alpha(ratio0p75))))
	} else {
		glassMenuPanel(panel).Style(s.When(func() bool { return !ctx.Vibrancy().Get() }, s.Background(menuTint)))
	}
	menuScroll(panel).AccessHidden(true).Style(s.Height(s.Fill), s.Overflow(s.Scroll)).Children(func() {
		for i, e := range entries {
			if i == len(entries)-singleItem {
				drawMenuDivider(ui.Box())
			}
			row := e.draw(ui.Row()).Style(s.When(e.row.Focused, menuHighlight))
			row.OnHover(func(in bool) {
				if in {
					parent.Post(func() {
						if e.row.Valid() {
							e.row.Focus()
						}
					})
				}
			}).OnClick(func() {
				parent.Post(func() {
					if e.row.Valid() {
						root.Close()
						e.action()
					}
				})
			})
			ui.Watch(e.row.Focused, func(on, _ bool) {
				if on {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
			})
		}
	})
}

func (v *desktopShell) showMoveFlyout(anchor ui.Rect, size ui.Size, placement mygo.Placement, content func()) func() {
	zoom := v.window.Zoom()
	dip := func(x float32) int { return int(math.Round(float64(x * zoom))) }
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Parent:    *v.win,
		Anchor:    mygo.Rectangle{X: dip(anchor.X), Y: dip(anchor.Y), Width: dip(anchor.W), Height: dip(anchor.H)},
		Placement: placement, Gap: dip(moveMenuGap),
		Width: dip(size.Width), Height: dip(size.Height),
		Shadow: true, CornerRadius: dip(menuRadius), Vibrancy: mygo.VibrancyMenu,
		Content: ui.View(content),
	})
	return w.Destroy
}
