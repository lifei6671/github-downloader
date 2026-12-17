package ui

import (
	"math"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/library"
)

const dragOpacity = .9

const desktopCardDrag = runtime.GOOS == systemWindows || runtime.GOOS == systemDarwin

// Both the cursor and the native window use screen DIPs. Only the panel's
// layout coordinates need the view zoom, not the monitor's scale factor.
func cardDragBounds(parent mygo.Rectangle, panel ui.Rect, zoom float32, press, cursor mygo.Point) mygo.Rectangle {
	dip := func(x float32) int { return int(math.Round(float64(x * zoom))) }
	w, h := dip(panel.W), dip(panel.H)
	x := min(w, max(dip0, press.X-parent.X-dip(panel.X)))
	y := min(h, max(dip0, press.Y-parent.Y-dip(panel.Y)))
	return mygo.Rectangle{X: cursor.X - x, Y: cursor.Y - y, Width: w, Height: h}
}

// Keep the typed drag, pointer capture and drop handling in the main window.
// Only its visual copy crosses the window edge. No data leaves the app.
func (a *categoryUI) previewCardDrag(c library.Card, panel ui.Rect, press mygo.Point, opacity *ui.Signal[float32], ready *ui.Signal[bool]) {
	v := a.v
	parent := *v.win
	if panel.Empty() || parent.IsDestroyed() {
		return
	}
	client, zoom := parent.ContentBounds(), v.window.Zoom()
	cursor := mygo.Screen.CursorScreenPoint()
	box := cardDragBounds(client, panel, zoom, press, cursor)
	all := a.active.Peek() == allCategories && a.status.Peek() == keyLibraryAll
	m := movingCard{card: c}
	if lease := v.artUsers[c.ID]; lease != nil {
		m.icon = lease.image.Peek()
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Parent: parent, Hidden: true, Frameless: true, Transparent: true,
		DisableFocus: true, DisableResize: true, DisableShadow: true, IgnoreMouseEvents: true,
		SkipTaskbar: true, AlwaysOnTop: true, Opacity: dragOpacity,
		Position: &mygo.Point{X: box.X, Y: box.Y}, Width: box.Width, Height: box.Height,
		Content: ui.View(func() { v.drawDragCard(m, all, zoom) }),
	})
	// Leave MyGo's in-window copy in place until the first frame is ready.
	w.OnReadyToShow(func() {
		w.ShowInactive()
		ready.Set(true)
	})
	ui.OnCleanup(func() {
		ready.Set(false)
		w.Destroy()
	})
	lastAlpha := float64(dragOpacity)
	ui.OnFrame(func(ui.Frame) bool {
		if w.IsDestroyed() {
			ready.Set(false)
			return false
		}
		pt := mygo.Screen.CursorScreenPoint()
		if pt != cursor {
			cursor = pt
			w.SetBounds(cardDragBounds(client, panel, zoom, press, pt))
		}
		// DragMove stops firing outside the client. Do not carry the rail's
		// reduced opacity onto the desktop.
		next := float64(dragOpacity)
		if pt.X >= client.X && pt.X < client.X+client.Width && pt.Y >= client.Y && pt.Y < client.Y+client.Height {
			next *= float64(opacity.Peek())
		}
		if next != lastAlpha {
			w.SetOpacity(next)
			lastAlpha = next
		}
		return true
	})
}

func (v *desktopShell) drawDragCard(m movingCard, all bool, zoom float32) {
	ctx := ui.Current()
	ctx.SetTheme(v.window.Theme())
	ctx.SetZoom(zoom)
	// Let the card alone define the outline. MyGo otherwise paints the theme
	// background behind its rounded corners, even in a transparent window.
	ctx.Root().Style(s.Background(s.Transparent))
	ui.Box().IgnoreInput(true).AccessHidden(true).Style(panelStyle, s.Height(s.Fill), s.Shadow(s.BoxShadow{}),
		s.Background(navSelectionColor), s.BorderColor(accentText)).Children(func() {
		v.cardContent(m.card, func() bool { return all }, s.Of(), &m)
	})
}
